package builder

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A cancelled tool command stops its container, not only the docker client.
func TestExecuteToolCommandKillsTheContainerOnCancel(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "docker")
	script := "#!/bin/sh\necho \"$@\" >> '" + record + "'\nif [ \"$1\" = run ]; then exec sleep 30; fi\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	previous := dockerClient
	dockerClient = fake
	t.Cleanup(func() { dockerClient = previous })

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	if _, err := executeToolCommand(ctx, dir, dir, "image", "python3", nil); err == nil {
		t.Fatal("cancelled command succeeded")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("cancel took %v", elapsed)
	}
	data, _ := os.ReadFile(record)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "run --rm --name svalbard-tool-") || !strings.HasPrefix(lines[1], "kill svalbard-tool-") {
		t.Fatalf("docker calls = %q, want run then kill", lines)
	}
	name := strings.Fields(lines[0])[3]
	if lines[1] != "kill "+name {
		t.Errorf("killed %q, want %s", lines[1], name)
	}
}

// Paths reach the container as its mounts, including named inputs such as
// gdal raster calc's L=/path; other key=value options are left alone.
func TestExecuteToolCommandTranslatesNamedPaths(t *testing.T) {
	dir := t.TempDir()
	root, work := filepath.Join(dir, "vault"), filepath.Join(dir, "work")
	record := filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "docker")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" > '"+record+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	previous := dockerClient
	dockerClient = fake
	t.Cleanup(func() { dockerClient = previous })
	args := []string{"-i", "L=" + filepath.Join(work, "a.tif"), "-L", "water:" + filepath.Join(work, "w.json"), "/vsizip/" + filepath.Join(work, "s.zip"), filepath.Join(root, "maps", "out.pmtiles"), "-wo", "INIT_DEST=0", "--opt=" + work}
	if _, err := executeToolCommand(context.Background(), root, work, "image", "gdal", args); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(record)
	if !strings.HasSuffix(strings.TrimSpace(string(data)), "image gdal -i L=/work/a.tif -L water:/work/w.json /vsizip//work/s.zip /vault/maps/out.pmtiles -wo INIT_DEST=0 --opt="+work) {
		t.Fatalf("docker args = %s", data)
	}
}

// Pipeline steps and tool blocks that run in Docker stop their container on
// cancel too, so nothing goes on writing to the vault after apply gave up.
func TestDockerStepsKillTheContainerOnCancel(t *testing.T) {
	for name, run := range map[string]func(ctx context.Context, dir string) error{
		"pipeline step": func(ctx context.Context, dir string) error {
			return stepExec(ctx, dir, filepath.Join(dir, "work"), "zimit", nil, "")
		},
		"tool block": func(ctx context.Context, dir string) error {
			return stepExecBlock(ctx, dir, filepath.Join(dir, "work"), Procedure{ID: "b", Tool: "gdal", Outputs: []string{filepath.Join(dir, "out")}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			record := filepath.Join(dir, "calls")
			fake := filepath.Join(dir, "docker")
			script := "#!/bin/sh\necho \"$@\" >> '" + record + "'\nif [ \"$1\" = run ]; then exec sleep 30; fi\n"
			if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			previous := dockerClient
			dockerClient = fake
			t.Cleanup(func() { dockerClient = previous })

			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(300*time.Millisecond, cancel)
			start := time.Now()
			if err := run(ctx, dir); err == nil {
				t.Fatal("cancelled step succeeded")
			}
			if elapsed := time.Since(start); elapsed > 10*time.Second {
				t.Errorf("cancel took %v", elapsed)
			}
			data, _ := os.ReadFile(record)
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) != 2 || !strings.HasPrefix(lines[0], "run --rm --name svalbard-tool-") || !strings.HasPrefix(lines[1], "kill svalbard-tool-") {
				t.Fatalf("docker calls = %q, want run then kill", lines)
			}
			if lines[1] != "kill "+strings.Fields(lines[0])[3] {
				t.Errorf("killed %q, want the container started", lines[1])
			}
		})
	}
}
