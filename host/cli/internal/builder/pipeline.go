package builder

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/downloader"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/lib/bintree"
)

// buildPipeline executes a sequence of build steps defined in recipe.Build.Steps.
// Template variables in step fields are resolved against the recipe and runtime context.
func buildPipeline(root string, recipe catalog.Item, _ *catalog.Catalog, opts Options) ([]manifest.RealizedEntry, error) {
	ctx := opts.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if recipe.Build == nil || len(recipe.Build.Steps) == 0 {
		return nil, fmt.Errorf("pipeline %s: no build steps defined", recipe.ID)
	}

	typeDir := catalog.TypeDirs[recipe.Type]

	// Compute output path.
	outputDir := filepath.Join(root, typeDir, recipe.ID)
	outputFile := filepath.Join(root, typeDir, recipe.ID+"."+recipe.Type)
	if recipe.Build.Output != "" {
		outputFile = filepath.Join(root, typeDir, recipe.Build.Output)
	}

	workdir := filepath.Join(root, ".staging", "build", recipe.ID)
	vars := buildTemplateVars(root, recipe, workdir, outputDir, outputFile)
	procedures, err := CompileProcedures(recipe.Build.Steps, vars)
	if err != nil {
		return nil, fmt.Errorf("pipeline %s: %w", recipe.ID, err)
	}

	// Cache check: an output already there is the build if it passes the
	// recipe's checks. One left by a failed or cancelled run is rebuilt, and
	// so is any output of a recipe with no checks to vouch for it.
	hasVerify := slices.ContainsFunc(procedures, func(p Procedure) bool { return p.Kind == ProcedureVerify })
	if info, err := os.Stat(outputFile); err == nil && info.Size() > 0 && hasVerify {
		if err := verifyOutput(procedures); err != nil {
			slog.Info("build output fails its checks; rebuilding", "id", recipe.ID, "path", outputFile, "err", err)
		} else {
			slog.Info("build cache hit", "id", recipe.ID, "path", outputFile)
			entry, err := recordOutput(root, recipe, typeDir, outputDir, outputFile)
			if err == nil {
				return []manifest.RealizedEntry{entry}, nil
			}
			// Cache entry invalid — rebuild.
		}
	}

	// Create the output directory up front — tools like zimit write temp state
	// into it and fail if it does not already exist.
	if err := os.MkdirAll(filepath.Dir(outputFile), 0o755); err != nil {
		return nil, err
	}

	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, err
	}

	if recipe.Build.Builder != "" {
		if err := stageBuilder(workdir, recipe.Build.Builder); err != nil {
			return nil, fmt.Errorf("pipeline %s: %w", recipe.ID, err)
		}
	}

	if err := RunLinear(ctx, root, workdir, recipe.ID, procedures, opts); err != nil {
		// What a failed run wrote is not the build; left in place, the next
		// run would find it. An update moved the installed copy aside first.
		if rmErr := os.Remove(outputFile); rmErr != nil && !os.IsNotExist(rmErr) {
			slog.Warn("pipeline: could not remove the failed build's output", "id", recipe.ID, "path", outputFile, "err", rmErr)
		}
		return nil, fmt.Errorf("pipeline %s: %w", recipe.ID, err)
	}

	// Determine what was produced and record it.
	entry, err := recordOutput(root, recipe, typeDir, outputDir, outputFile)
	if err != nil {
		return nil, err
	}
	// The output is in place, so the build files (an npm builder's
	// node_modules alone can be hundreds of MB) leave the stick. A failed
	// build returns above and keeps them for a look or a resumed retry.
	if !removableWorkdir(root, recipe.ID, workdir) {
		slog.Warn("pipeline: not removing build files outside the recipe's own staging folder", "id", recipe.ID, "dir", workdir)
	} else {
		if err := removeBuildFiles(workdir); err != nil {
			slog.Warn("pipeline: could not remove build files", "id", recipe.ID, "err", err)
			emit(opts, BuildEvent{RecipeID: recipe.ID, State: EventLog, Message: err.Error()})
		}
		_ = os.Remove(filepath.Dir(workdir))
	}
	return []manifest.RealizedEntry{entry}, nil
}

// verifyOutput runs the recipe's verify procedures, the checks a finished
// output passes.
func verifyOutput(procedures []Procedure) error {
	for _, procedure := range procedures {
		if procedure.Kind != ProcedureVerify {
			continue
		}
		if err := stepVerify(procedure.Source, procedure.NotEmpty, procedure.MinSize); err != nil {
			return err
		}
	}
	return nil
}

// buildTemplateVars creates the variable map for template resolution.
func buildTemplateVars(root string, recipe catalog.Item, workdir, outputDir, outputFile string) map[string]string {
	vars := map[string]string{
		"vault":      root,
		"workdir":    workdir,
		"output":     outputFile,
		"output_dir": outputDir,
		"id":         recipe.ID,
		"type":       recipe.Type,
	}
	if recipe.Build != nil {
		vars["source_url"] = recipe.Build.SourceURL
		if recipe.Build.Builder != "" {
			vars["builder"] = builderDir(workdir)
		}
		// Inject arbitrary build config values (bbox, maxzoom, etc.)
		for k, v := range recipe.Build.Config {
			vars[k] = v
		}
	}
	return vars
}

// builderDir is where a recipe's builder files are staged. It sits inside the
// workdir, so Docker steps see it as /work/builder.
func builderDir(workdir string) string {
	return filepath.Join(workdir, "builder")
}

// stageBuilder replaces <workdir>/builder with a fresh copy of the named
// builder from the embedded catalog, so no file from an earlier run survives.
func stageBuilder(workdir, name string) error {
	files, err := catalog.BuilderFiles(name)
	if err != nil {
		return err
	}
	dir := builderDir(workdir)
	if err := removeBuildFiles(dir); err != nil {
		return fmt.Errorf("builder %q: %w", name, err)
	}
	if err := os.CopyFS(dir, files); err != nil {
		return fmt.Errorf("builder %q: %w", name, err)
	}
	return nil
}

// resolve replaces {var} placeholders in s with values from vars.
func resolve(s string, vars map[string]string) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

// stepDownload fetches a URL to a local path.
func stepDownload(ctx context.Context, url, dest string) error {
	if url == "" {
		return fmt.Errorf("empty download URL")
	}
	if dest == "" {
		return fmt.Errorf("empty download destination")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	slog.Info("downloading", "file", filepath.Base(dest))
	_, err := downloader.Download(ctx, url, dest, "")
	return err
}

// stepExtract unpacks an archive to a destination directory.
func stepExtract(archivePath, destDir string) error {
	if archivePath == "" {
		return fmt.Errorf("empty archive path")
	}
	if destDir == "" {
		return fmt.Errorf("empty extract destination")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	slog.Info("extracting", "file", filepath.Base(archivePath))
	switch format := bintree.Format(archivePath); format {
	case "zip", "tar.gz":
		return bintree.Extract(archivePath, format, destDir)
	}
	// Downloads such as app-bundle's {workdir}/archive have no extension, and
	// sources such as draw.war use one that names no format, so sniff it.
	magic, err := readMagic(archivePath)
	if err != nil {
		return err
	}
	switch {
	case bytes.HasPrefix(magic, []byte("PK\x03\x04")):
		return bintree.Extract(archivePath, "zip", destDir)
	case bytes.HasPrefix(magic, []byte{0x1f, 0x8b}):
		return bintree.Extract(archivePath, "tar.gz", destDir)
	default:
		return fmt.Errorf("unsupported archive format: %s", filepath.Base(archivePath))
	}
}

func readMagic(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	magic := make([]byte, 4)
	n, err := io.ReadFull(file, magic)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	return magic[:n], nil
}

// stepExec finds a tool and runs it with args.
// Resolution order: drive bin/<platform>/ → PATH → Docker. Tools that
// hostToolAllowed rejects always run in Docker.
// dockerImage overrides the default svalbard-tools container when non-empty.
// workdir is the build temp directory, mounted into Docker as /work.
func stepExec(ctx context.Context, root, workdir, tool string, args []string, dockerImage string) error {
	toolPath := ""
	if hostToolAllowed(tool) {
		toolPath = findTool(root, tool)
	}
	slog.Info("exec", "tool", tool, "args", args)

	if toolPath != "" {
		cmd := exec.CommandContext(ctx, toolPath, args...)
		var buf bytes.Buffer
		cmd.Stderr = &buf
		cmd.Stdout = &buf
		if err := cmd.Run(); err != nil {
			if wgetNonFatal(tool, err) {
				slog.Info("wget mirror completed with partial errors (non-fatal)", "tool", tool)
			} else {
				slog.Warn("exec failed", "tool", tool, "output", truncate(buf.String(), 200))
				return err
			}
		}
		return nil
	}

	image, err := toolsImage(tool, dockerImage)
	if err != nil {
		return err
	}
	translated := containerArgs(root, workdir, args)
	slog.Info("exec via docker", "tool", tool, "image", image)
	dockerArgs := ContainerUserArgs(image)
	dockerArgs = append(dockerArgs, "-v", root+":/vault")
	written := vaultPaths(translated)
	if workdir != "" {
		dockerArgs = append(dockerArgs, "-v", workdir+":/work")
		written = append([]string{"/work"}, written...)
	}
	dockerArgs = append(dockerArgs, image)
	dockerArgs = append(dockerArgs, ContainerCommand(image, tool, translated, written)...)
	cmd, err := DockerRun(ctx, dockerArgs...)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	cmd.Stderr = &buf
	cmd.Stdout = &buf
	if err := RunDocker(cmd); err != nil {
		slog.Warn("docker exec failed", "tool", tool, "image", image, "output", tailOf(buf.String(), 2000))
		return fmt.Errorf("%w\n%s", err, tailOf(buf.String(), 500))
	}
	return nil
}

// containerArgs translates host paths in args to the container mounts:
//
//	vault root → /vault
//	workdir    → /work
func containerArgs(root, workdir string, args []string) []string {
	translated := make([]string, len(args))
	for i, arg := range args {
		if workdir != "" && strings.HasPrefix(arg, workdir+string(filepath.Separator)) {
			if rel, err := filepath.Rel(workdir, arg); err == nil {
				translated[i] = "/work/" + filepath.ToSlash(rel)
				continue
			}
		}
		if strings.HasPrefix(arg, root+string(filepath.Separator)) {
			if rel, err := filepath.Rel(root, arg); err == nil {
				translated[i] = "/vault/" + filepath.ToSlash(rel)
				continue
			}
		}
		translated[i] = arg
	}
	return translated
}

// vaultPaths are the args that name a path under the /vault mount.
func vaultPaths(args []string) []string {
	var paths []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "/vault/") {
			paths = append(paths, arg)
		}
	}
	return paths
}

// tailOf returns the last n characters of s.
func tailOf(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}

// stepVerify checks that a path exists and optionally validates size/contents.
func stepVerify(path string, notEmpty bool, minSize int64) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("output not found: %s", path)
	}
	if info.IsDir() {
		if notEmpty {
			entries, _ := os.ReadDir(path)
			if len(entries) == 0 {
				return fmt.Errorf("output directory is empty: %s", path)
			}
		}
	} else {
		if minSize > 0 && info.Size() < minSize {
			return fmt.Errorf("output too small: %d bytes (min %d): %s", info.Size(), minSize, path)
		}
	}
	return nil
}

func toolsImage(tool, requested string) (string, error) {
	if requested != "" && requested != BaseToolsImage && requested != BrowserToolsImage && requested != NodeToolsImage {
		return "", fmt.Errorf("tool %s requests unsupported image %s", tool, requested)
	}
	if requested != "" {
		return requested, nil
	}
	switch tool {
	case "zimit", "warc2zim", "browsertrix-crawler":
		return BrowserToolsImage, nil
	case "npm", "npx", "node":
		return NodeToolsImage, nil
	default:
		return BaseToolsImage, nil
	}
}

// hostToolAllowed reports whether a tool may run from the drive or the host
// PATH. Node and browser tools always run in their pinned container, so a
// host install never changes what gets built.
func hostToolAllowed(tool string) bool {
	switch tool {
	case "npm", "npx", "node", "zimit", "warc2zim", "browsertrix-crawler":
		return false
	default:
		return true
	}
}

// findTool looks for a tool binary on the drive, then on PATH.
func findTool(root, name string) string {
	platform := bintree.Platform()
	// Check drive bin directory.
	drivePath := filepath.Join(root, "bin", platform, name)
	if _, err := os.Stat(drivePath); err == nil {
		return drivePath
	}
	// Check drive bin/<tool>/<tool> (nested dir pattern).
	nestedPath := filepath.Join(root, "bin", platform, name, name)
	if _, err := os.Stat(nestedPath); err == nil {
		return nestedPath
	}
	// Check system PATH.
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return ""
}

// recordOutput determines what the pipeline produced and creates a RealizedEntry.
func recordOutput(root string, recipe catalog.Item, typeDir, outputDir, outputFile string) (manifest.RealizedEntry, error) {
	// Check for directory output first (app-bundle style).
	if info, err := os.Stat(outputDir); err == nil && info.IsDir() {
		entries, _ := os.ReadDir(outputDir)
		if len(entries) > 0 {
			size := dirSize(outputDir)
			return manifest.RealizedEntry{
				ID:             recipe.ID,
				Type:           recipe.Type,
				Filename:       recipe.ID,
				RelativePath:   filepath.Join(typeDir, recipe.ID),
				SizeBytes:      size,
				SourceStrategy: "build",
			}, nil
		}
	}

	// Check for file output.
	if info, err := os.Stat(outputFile); err == nil && !info.IsDir() {
		sha256, _ := downloader.ComputeSHA256(outputFile)
		return manifest.RealizedEntry{
			ID:             recipe.ID,
			Type:           recipe.Type,
			Filename:       filepath.Base(outputFile),
			RelativePath:   filepath.Join(typeDir, filepath.Base(outputFile)),
			SizeBytes:      info.Size(),
			ChecksumSHA256: sha256,
			SourceStrategy: "build",
		}, nil
	}

	return manifest.RealizedEntry{}, fmt.Errorf("pipeline %s: no output produced at %s or %s", recipe.ID, outputDir, outputFile)
}

// wgetNonFatal returns true if the tool is wget and the error is a non-fatal
// exit code (4-8: network/server errors during mirror are expected).
func wgetNonFatal(tool string, err error) bool {
	if tool != "wget" {
		return false
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		return code >= 4 && code <= 8
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
