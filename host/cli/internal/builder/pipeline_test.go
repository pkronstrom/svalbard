package builder

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
)

func TestToolsImageRoutesNodeTools(t *testing.T) {
	cases := map[string]string{
		"npm":        NodeToolsImage,
		"npx":        NodeToolsImage,
		"node":       NodeToolsImage,
		"zimit":      BrowserToolsImage,
		"tippecanoe": BaseToolsImage,
	}
	for tool, want := range cases {
		if got, err := toolsImage(tool, ""); err != nil || got != want {
			t.Errorf("toolsImage(%q) = %q, %v; want %q", tool, got, err, want)
		}
	}
	if got, err := toolsImage("npm", NodeToolsImage); err != nil || got != NodeToolsImage {
		t.Errorf("requested node image = %q, %v; want %q", got, err, NodeToolsImage)
	}
}

func TestNodeToolsNeverRunFromHostPath(t *testing.T) {
	for _, tool := range []string{"npm", "npx", "node", "zimit", "warc2zim", "browsertrix-crawler"} {
		if hostToolAllowed(tool) {
			t.Errorf("hostToolAllowed(%q) = true, want false", tool)
		}
	}
	if !hostToolAllowed("tippecanoe") {
		t.Error("hostToolAllowed(\"tippecanoe\") = false, want true")
	}
}

func TestPipelineStagesBuilderBeforeSteps(t *testing.T) {
	script, err := catalog.BuilderScript("web-video-zim.py")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workdir := filepath.Join(root, ".staging", "build", "sample")
	// A stale file from an earlier run must not survive restaging.
	if err := os.MkdirAll(filepath.Join(workdir, "builder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "builder", "stale.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	recipe := catalog.Item{
		ID:       "sample",
		Type:     "zim",
		Strategy: "build",
		Build: &catalog.BuildSpec{
			Family:  "pipeline",
			Builder: "web-video-zim.py",
			Output:  "sample.zim",
			Steps: []catalog.BuildStep{
				{Exec: "cp", Args: []string{"{builder}/web-video-zim.py", "{output}"}},
				{Verify: "{output}", MinSize: 1},
			},
		},
	}

	vars := buildTemplateVars(root, recipe, workdir, filepath.Join(root, "zim", "sample"), filepath.Join(root, "zim", "sample.zim"))
	procedures, err := CompileProcedures(recipe.Build.Steps, vars)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := procedures[0].Args[0], filepath.Join(workdir, "builder", "web-video-zim.py"); got != want {
		t.Errorf("resolved {builder} arg = %q, want %q", got, want)
	}

	if _, err := buildPipeline(root, recipe, nil, Options{}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "zim", "sample.zim"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(script) {
		t.Error("step 1 did not see the staged builder file")
	}
	if _, err := os.Stat(filepath.Join(workdir, "builder", "stale.txt")); !os.IsNotExist(err) {
		t.Errorf("stale builder file survived restaging: %v", err)
	}
}

func TestPipelineUnknownBuilderFailsBeforeSteps(t *testing.T) {
	root := t.TempDir()
	recipe := catalog.Item{
		ID: "sample", Type: "zim", Strategy: "build",
		Build: &catalog.BuildSpec{
			Family: "pipeline", Builder: "nope", Output: "sample.zim",
			Steps: []catalog.BuildStep{{Exec: "touch", Args: []string{"{output}"}}},
		},
	}
	_, err := buildPipeline(root, recipe, nil, Options{})
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v, want one naming the builder", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "zim", "sample.zim")); !os.IsNotExist(statErr) {
		t.Errorf("a step ran despite the missing builder: %v", statErr)
	}
}

func TestDockerStepsSeeBuilderAndOutputDir(t *testing.T) {
	root := "/vaults/v"
	workdir := filepath.Join(root, ".staging", "build", "editor")
	recipe := catalog.Item{ID: "editor", Type: "app", Build: &catalog.BuildSpec{Builder: "editor"}}
	vars := buildTemplateVars(root, recipe, workdir, filepath.Join(root, "apps", "editor"), filepath.Join(root, "apps", "editor.app"))
	args := []string{
		resolve("{builder}", vars),
		resolve("{builder}/build.mjs", vars),
		resolve("{output_dir}", vars),
		"--no-audit",
	}
	got := containerArgs(root, workdir, args)
	want := []string{"/work/builder", "/work/builder/build.mjs", "/vault/apps/editor", "--no-audit"}
	if !slices.Equal(got, want) {
		t.Errorf("container args = %v, want %v", got, want)
	}
}

func shPipelineRecipe(script string) catalog.Item {
	return catalog.Item{
		ID:       "sample",
		Type:     "zim",
		Strategy: "build",
		Build: &catalog.BuildSpec{
			Family: "pipeline",
			Output: "sample.zim",
			Steps: []catalog.BuildStep{
				{Exec: "sh", Args: []string{"-c", script, "sh", "{output}"}},
				{Verify: "{output}", MinSize: 1000},
			},
		},
	}
}

// Output that fails verification is not left for the next run to take as
// a finished build.
func TestPipelineRemovesOutputWhenVerifyFails(t *testing.T) {
	root := t.TempDir()
	if _, err := buildPipeline(root, shPipelineRecipe(`printf small > "$1"`), nil, Options{}); err == nil {
		t.Fatal("build with too small an output succeeded")
	}
	if _, err := os.Stat(filepath.Join(root, "zim", "sample.zim")); !os.IsNotExist(err) {
		t.Errorf("output left after a failed verify: %v", err)
	}
}

// Output left by an earlier failed or cancelled run is verified before it is
// taken as the build.
func TestPipelineRebuildsLeftoverOutputThatFailsVerify(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zim", "sample.zim"), []byte("small"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := buildPipeline(root, shPipelineRecipe(`head -c 2000 /dev/zero > "$1"`), nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].SizeBytes != 2000 {
		t.Fatalf("entries = %+v, want the rebuilt 2000-byte output", entries)
	}
}

// With no verify step nothing vouches for output a killed run left behind,
// so it is rebuilt rather than taken as the build.
func TestPipelineRebuildsLeftoverOutputWithoutVerifySteps(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zim", "sample.zim"), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	recipe := shPipelineRecipe(`printf complete > "$1"`)
	recipe.Build.Steps = recipe.Build.Steps[:1]
	entries, err := buildPipeline(root, recipe, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].SizeBytes != int64(len("complete")) {
		t.Fatalf("entries = %+v, want the rebuilt output", entries)
	}
}
