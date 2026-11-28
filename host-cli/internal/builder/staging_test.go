package builder

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
)

func TestPipelineRemovesItsBuildFilesAfterSuccess(t *testing.T) {
	root := t.TempDir()
	recipe := catalog.Item{
		ID: "sample", Type: "zim", Strategy: "build",
		Build: &catalog.BuildSpec{
			Family: "pipeline", Output: "sample.zim",
			Steps: []catalog.BuildStep{
				{Exec: "touch", Args: []string{"{workdir}/intermediate"}},
				{Exec: "cp", Args: []string{"{workdir}/intermediate", "{output}"}},
				{Verify: "{output}"},
			},
		},
	}
	if _, err := buildPipeline(root, recipe, nil, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "zim", "sample.zim")); err != nil {
		t.Fatalf("output missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".staging", "build", "sample")); !os.IsNotExist(err) {
		t.Errorf("build files left on the vault: %v", err)
	}
}

func TestPipelineKeepsItsBuildFilesAfterFailure(t *testing.T) {
	root := t.TempDir()
	recipe := catalog.Item{
		ID: "sample", Type: "zim", Strategy: "build",
		Build: &catalog.BuildSpec{
			Family: "pipeline", Output: "sample.zim",
			Steps: []catalog.BuildStep{
				{Exec: "touch", Args: []string{"{workdir}/intermediate"}},
				{Verify: "{output}"},
			},
		},
	}
	if _, err := buildPipeline(root, recipe, nil, Options{}); err == nil {
		t.Fatal("build without output succeeded")
	}
	if _, err := os.Stat(filepath.Join(root, ".staging", "build", "sample", "intermediate")); err != nil {
		t.Errorf("failed build's files were removed: %v", err)
	}
}

func TestRemoveBuildFilesExplainsFilesItCannotDelete(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root deletes anything")
	}
	dir := filepath.Join(t.TempDir(), "build")
	locked := filepath.Join(dir, "node_modules")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "index.js"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	err := removeBuildFiles(dir)
	if err == nil {
		t.Fatal("removing a read-only tree succeeded")
	}
	for _, want := range []string{dir, "sudo rm -rf", "root"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestDockerUserArgs(t *testing.T) {
	linux := []string{"--user", "1000:1001", "-e", "HOME=/tmp"}
	cases := []struct {
		goos  string
		image string
		uid   int
		want  []string
	}{
		{"linux", NodeToolsImage, 1000, linux},
		{"linux", BaseToolsImage, 1000, linux},
		{"darwin", NodeToolsImage, 501, nil},
		{"windows", BaseToolsImage, -1, nil},
		// The zimit image appends its blocklist to /etc/hosts and runs Chromium as root.
		{"linux", BrowserToolsImage, 1000, nil},
		{"linux", NodeToolsImage, 0, nil},
	}
	for _, c := range cases {
		got := dockerUserArgs(c.goos, c.image, c.uid, 1001)
		if !slices.Equal(got, c.want) {
			t.Errorf("dockerUserArgs(%s, %s, %d) = %q, want %q", c.goos, c.image, c.uid, got, c.want)
		}
	}
}

// Every Docker path that writes into the vault runs as the invoking user on Linux.
func TestDockerStepsRunAsTheInvokingUserOnLinux(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "docker")
	script := "#!/bin/sh\necho \"$@\" >> '" + record + "'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	previousClient, previousOS := dockerClient, hostOS
	dockerClient, hostOS = fake, "linux"
	t.Cleanup(func() { dockerClient, hostOS = previousClient, previousOS })

	root := filepath.Join(dir, "vault")
	workdir := filepath.Join(root, ".staging", "build", "sample")
	output := filepath.Join(workdir, "out")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := stepExec(ctx, root, workdir, "npm", []string{"ci"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := stepExecBlock(ctx, root, workdir, Procedure{ID: "block", Tool: "sh", Outputs: []string{output}}); err != nil {
		t.Fatal(err)
	}
	if _, err := executeToolCommand(ctx, root, workdir, BaseToolsImage, "pmtiles", nil); err != nil {
		t.Fatal(err)
	}
	if err := stepExec(ctx, root, workdir, "zimit", nil, ""); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(calls) != 4 {
		t.Fatalf("docker calls = %q", calls)
	}
	user := fmt.Sprintf("--user %d:%d -e HOME=/tmp ", os.Getuid(), os.Getgid())
	for _, call := range calls[:3] {
		if !strings.Contains(call, user) {
			t.Errorf("docker call %q does not run as the invoking user", call)
		}
	}
	if strings.Contains(calls[3], "--user") {
		t.Errorf("browser image call %q dropped root", calls[3])
	}
}
