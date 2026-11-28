package builder

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type toolCommandFunc func(ctx context.Context, root, workdir, image, tool string, args []string) (string, error)

var runToolCommand toolCommandFunc = executeToolCommand

// dockerClient is the docker command; tests replace it.
var dockerClient = "docker"

func executeToolCommand(ctx context.Context, root, workdir, image, tool string, args []string) (string, error) {
	translate := func(arg string) string {
		switch {
		case pathWithin(arg, workdir):
			return translatePath(arg, workdir, "/work")
		case pathWithin(arg, root):
			return translatePath(arg, root, "/vault")
		}
		return arg
	}
	translated := make([]string, len(args))
	for index, arg := range args {
		translated[index] = translate(arg)
		// A named input such as gdal raster calc's A=/path/file.tif or
		// tippecanoe's -L layer:/path/file.json.
		// GDAL's archive paths, such as /vsizip//path/file.zip.
		for _, prefix := range []string{"/vsizip/", "/vsitar/", "/vsigzip/"} {
			if value, ok := strings.CutPrefix(arg, prefix); ok && translated[index] == arg {
				translated[index] = prefix + translate(value)
			}
		}
		for _, separator := range []string{"=", ":"} {
			if name, value, ok := strings.Cut(arg, separator); ok && translated[index] == arg && isIdentifier(name) {
				translated[index] = name + separator + translate(value)
			}
		}
	}
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	name := "svalbard-tool-" + hex.EncodeToString(suffix)
	dockerArgs := []string{"run", "--rm", "--name", name}
	dockerArgs = append(dockerArgs, ContainerUserArgs(image)...)
	dockerArgs = append(dockerArgs, "-v", root+":/vault", "-v", workdir+":/work", image)
	dockerArgs = append(dockerArgs, ContainerCommand(image, tool, translated, append([]string{"/work"}, vaultPaths(translated)...))...)
	cmd := exec.CommandContext(ctx, dockerClient, dockerArgs...)
	// Cancelling kills the docker client, not the container, which would go
	// on writing to the vault after the build gave up on it.
	cmd.Cancel = func() error {
		_ = exec.Command(dockerClient, "kill", name).Run()
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = 10 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%s: %w\n%s", tool, err, tailOf(stderr.String(), 500))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func toolArg(path string) string { return filepath.Clean(path) }

func isIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
