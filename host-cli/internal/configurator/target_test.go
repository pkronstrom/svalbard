package configurator

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/volumes"
)

func TestTargetRules(t *testing.T) {
	if _, err := inspectTarget("relative/dir"); !errors.Is(err, errBadTarget) {
		t.Fatalf("relative: %v", err)
	}
	vault := t.TempDir()
	os.WriteFile(filepath.Join(vault, "manifest.yaml"), []byte("version: 2\n"), 0o644)
	if _, err := inspectTarget(vault); !errors.Is(err, errVaultAtTarget) {
		t.Fatalf("existing vault: %v", err)
	}
	fresh := filepath.Join(t.TempDir(), "svalbard")
	got, err := inspectTarget(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != fresh || got.FreeBytes <= 0 || got.FSID == "" || got.FSType == "" {
		t.Fatalf("target %+v", got)
	}
}

func TestTargetReplacedIsRefused(t *testing.T) {
	fresh := filepath.Join(t.TempDir(), "svalbard")
	target, err := inspectTarget(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if err := target.stillSame(); err != nil {
		t.Fatalf("unchanged target: %v", err)
	}
	old := inspectFS
	t.Cleanup(func() { inspectFS = old })
	// The same stick plugged in again gets a new filesystem id.
	inspectFS = func(path string) (volumes.Info, error) {
		info, err := old(path)
		info.FSID = "replugged"
		return info, err
	}
	if err := target.stillSame(); err != nil {
		t.Fatalf("the replugged stick: %v", err)
	}
	// Unplugged, the path falls through to another filesystem.
	inspectFS = func(path string) (volumes.Info, error) {
		info, err := old(path)
		info.MountPoint = "/elsewhere"
		return info, err
	}
	if err := target.stillSame(); !errors.Is(err, ErrVaultReplaced) {
		t.Fatalf("another disk at the path: %v", err)
	}
}

func TestTargetThatGainedAVaultIsRefused(t *testing.T) {
	fresh := filepath.Join(t.TempDir(), "svalbard")
	target, _ := inspectTarget(fresh)
	os.MkdirAll(fresh, 0o755)
	os.WriteFile(filepath.Join(fresh, "manifest.yaml"), []byte("version: 2\n"), 0o644)
	if err := target.stillSame(); !errors.Is(err, errVaultAtTarget) {
		t.Fatalf("got %v", err)
	}
}
