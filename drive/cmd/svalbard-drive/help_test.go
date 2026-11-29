package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpListsCommandsAndEntriesByTheNameThatOpensThem(t *testing.T) {
	root := t.TempDir()
	actions := `{"version": 2, "groups": [
  {"id": "local-ai", "label": "Local AI", "items": [
    {"id": "opencode", "label": "OpenCode", "action": {"type": "builtin", "config": {"name": "agent"}}},
    {"id": "qwen-4b", "label": "Qwen3.5 4B — small model", "action": {"type": "builtin", "config": {"name": "chat"}}}]},
  {"id": "apps", "label": "Apps", "items": [
    {"id": "drawio", "label": "draw.io", "aliases": ["diagrams"], "action": {"type": "builtin", "config": {"name": "apps"}}}]}]}`
	if err := os.MkdirAll(filepath.Join(root, ".svalbard"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".svalbard", "actions.json"), []byte(actions), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := printHelp(&out, root, nil); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"Usage: ./run", "launch [--no-open", "Local AI:", "opencode", "qwen-4b", "Qwen3.5 4B\n", "diagrams", "draw.io"} {
		if !strings.Contains(text, want) {
			t.Errorf("help lacks %q:\n%s", want, text)
		}
	}
	out.Reset()
	if err := printHelp(&out, root, []string{"apps"}); err != nil || strings.Contains(out.String(), "Usage") || !strings.Contains(out.String(), "diagrams") {
		t.Errorf("help apps = %q, %v; want only the Apps entries", out.String(), err)
	}
	if err := printHelp(&out, root, []string{"nothing"}); err == nil {
		t.Error("help for an unknown group did not fail")
	}
}
