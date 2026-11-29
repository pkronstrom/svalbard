package bintree

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNormalizePlatformUsesTheDriveNames(t *testing.T) {
	for in, want := range map[string]string{
		"darwin-arm64":  "macos-arm64",
		"darwin-amd64":  "macos-x86_64",
		"linux-arm64":   "linux-arm64",
		"linux-amd64":   "linux-x86_64",
		"macos-aarch64": "macos-arm64",
		"linux-aarch64": "linux-arm64",
		"macos-x86_64":  "macos-x86_64",
		"linux-x86_64":  "linux-x86_64",
		"windows-amd64": "windows-x86_64",
		"wasm":          "wasm",
	} {
		if got := NormalizePlatform(in); got != want {
			t.Errorf("NormalizePlatform(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlatformNamesThisMachine(t *testing.T) {
	want := NormalizePlatform(runtime.GOOS + "-" + runtime.GOARCH)
	if got := Platform(); got != want {
		t.Fatalf("Platform() = %q, want %q", got, want)
	}
}

func TestSupportedListsTheFourDrivePlatforms(t *testing.T) {
	for _, p := range []string{"macos-arm64", "macos-x86_64", "linux-arm64", "linux-x86_64"} {
		if !Supported(p) {
			t.Errorf("Supported(%q) = false", p)
		}
	}
	for _, p := range []string{"windows-x86_64", "darwin-arm64", "linux-386", ""} {
		if Supported(p) {
			t.Errorf("Supported(%q) = true", p)
		}
	}
}

func TestResolvePrefersTheDriveThenPATH(t *testing.T) {
	if !Supported(Platform()) {
		t.Skip("no drive binaries for this platform")
	}
	root := t.TempDir()
	onDrive := filepath.Join(root, "bin", Platform(), "tool")
	writeExecutable(t, onDrive)
	pathDir := t.TempDir()
	onPath := filepath.Join(pathDir, "tool")
	writeExecutable(t, onPath)
	t.Setenv("PATH", pathDir)

	if got, err := Resolve(root, "tool"); err != nil || got != onDrive {
		t.Fatalf("Resolve(drive) = %q, %v; want %q", got, err, onDrive)
	}
	if got, err := Resolve(t.TempDir(), "tool"); err != nil || got != onPath {
		t.Fatalf("Resolve(empty drive) = %q, %v; want %q", got, err, onPath)
	}
	if got, err := Resolve("", "tool"); err != nil || got != onPath {
		t.Fatalf("Resolve(no drive) = %q, %v; want %q", got, err, onPath)
	}
	if _, err := Resolve(t.TempDir(), "missing-tool"); err == nil {
		t.Fatal("Resolve found a program that is nowhere")
	}
}

func writeExecutable(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}
