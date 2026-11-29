package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportLocalFileCopiesIntoWorkspaceLibrary(t *testing.T) {
	workspace := t.TempDir()

	// Create a source file outside the workspace.
	srcDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "my-notes.pdf")
	if err := os.WriteFile(srcPath, []byte("pdf-content"), 0o644); err != nil {
		t.Fatal(err)
	}

	id, dest, err := ImportLocalFile(workspace, srcPath, "")
	if err != nil {
		t.Fatalf("ImportLocalFile returned error: %v", err)
	}

	if !strings.HasPrefix(id, "local:") {
		t.Errorf("expected id to start with %q, got %q", "local:", id)
	}

	destPath := filepath.Join(workspace, "library", "my-notes.pdf")
	if dest != destPath {
		t.Errorf("expected returned dest %q, got %q", destPath, dest)
	}
	if _, err := os.Stat(destPath); os.IsNotExist(err) {
		t.Fatalf("expected file at %s but it does not exist", destPath)
	}

	data, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "pdf-content" {
		t.Errorf("expected file content %q, got %q", "pdf-content", string(data))
	}
}

func TestImportLocalFileUsesCustomName(t *testing.T) {
	workspace := t.TempDir()

	srcDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "original.txt")
	if err := os.WriteFile(srcPath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	id, _, err := ImportLocalFile(workspace, srcPath, "my-doc")
	if err != nil {
		t.Fatalf("ImportLocalFile returned error: %v", err)
	}

	if id != "local:my-doc" {
		t.Errorf("expected id %q, got %q", "local:my-doc", id)
	}
}

// Two files of one name imported under two names stay two files.
func TestImportWithNameNamesTheFile(t *testing.T) {
	workspace := t.TempDir()
	for name, content := range map[string]string{"first": "a", "second": "b"} {
		src := filepath.Join(t.TempDir(), "guide.pdf")
		if err := os.WriteFile(src, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		id, dest, err := ImportLocalFile(workspace, src, name)
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(workspace, "library", name+".pdf"); id != "local:"+name || dest != want {
			t.Fatalf("import as %s = %s at %s, want local:%s at %s", name, id, dest, name, want)
		}
	}
	for name, want := range map[string]string{"first": "a", "second": "b"} {
		got, err := os.ReadFile(filepath.Join(workspace, "library", name+".pdf"))
		if err != nil || string(got) != want {
			t.Errorf("%s.pdf = %q (%v), want %q", name, got, err, want)
		}
	}
}

func TestImportRefusesANameThatIsAPath(t *testing.T) {
	vault := t.TempDir()
	manifestPath := filepath.Join(vault, "manifest.yaml")
	if err := os.WriteFile(manifestPath, []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "notes.yaml")
	if err := os.WriteFile(src, []byte("imported"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../manifest", "../../outside", "sub/name", `sub\name`, "..", "."} {
		if _, _, err := ImportZIM(vault, src, name); err == nil {
			t.Errorf("import --name %q succeeded, want a refusal", name)
		}
	}
	if got, _ := os.ReadFile(manifestPath); string(got) != "kept" {
		t.Fatalf("manifest.yaml = %q, want it untouched", got)
	}
}
