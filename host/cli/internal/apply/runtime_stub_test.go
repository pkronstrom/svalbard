package apply

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/downloader"
	"github.com/pkronstrom/svalbard/host/cli/internal/toolkit"
)

// TestMain gives every apply in this package stub drive runtimes, instead of
// compiling the real one for four platforms each time (minutes on CI). A
// failed download fails at once, as the tests that make one fail expect.
func TestMain(m *testing.M) {
	downloader.RetryDelays = nil
	dir, err := os.MkdirTemp("", "svalbard-runtime-stub-")
	if err != nil {
		panic(err)
	}
	for _, platform := range toolkit.SupportedPlatforms() {
		path := filepath.Join(dir, platform, "svalbard-drive")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			panic(err)
		}
	}
	os.Setenv("SVALBARD_DRIVE_RUNTIME_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
