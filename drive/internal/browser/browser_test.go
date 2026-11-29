package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recordingBrowser is a BROWSER program that writes what it was asked to
// open into a file.
func recordingBrowser(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "opened")
	script := filepath.Join(dir, "browser")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" >> '"+record+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BROWSER", script)
	return record
}

func waitFor(t *testing.T, record, want string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if data, _ := os.ReadFile(record); strings.Contains(string(data), want) {
			return
		}
	}
	data, _ := os.ReadFile(record)
	t.Fatalf("BROWSER opened %q, want %q", data, want)
}

// BROWSER names the program that opens pages, as on most Unix systems.
func TestOpenUsesBROWSER(t *testing.T) {
	record := recordingBrowser(t)
	if err := Open("http://127.0.0.1:1/"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, record, "http://127.0.0.1:1/")
	if err := OpenFile("/tmp/handoff.html"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, record, "/tmp/handoff.html")
}
