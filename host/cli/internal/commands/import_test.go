package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

func TestImportAndMaybeAddWithoutAdd(t *testing.T) {
	workspace := t.TempDir()
	vaultRoot := t.TempDir()

	// Create a manifest in the vault root.
	m := manifest.New("test")
	mPath := filepath.Join(vaultRoot, "manifest.yaml")
	if err := manifest.Save(mPath, m); err != nil {
		t.Fatal(err)
	}

	// Create a source file.
	srcPath := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(srcPath, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	id, err := ImportAndMaybeAdd(context.Background(), workspace, srcPath, "", false, vaultRoot)
	if err != nil {
		t.Fatalf("ImportAndMaybeAdd returned error: %v", err)
	}
	if id == "" {
		t.Fatal("expected non-empty id")
	}

	// Manifest should NOT have been modified.
	reloaded, err := manifest.Load(mPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Desired.Items) != 0 {
		t.Errorf("expected 0 items in manifest, got %d: %v", len(reloaded.Desired.Items), reloaded.Desired.Items)
	}
}

func TestImportAndMaybeAddWithAdd(t *testing.T) {
	workspace := t.TempDir()
	vaultRoot := t.TempDir()

	// Create a manifest in the vault root.
	m := manifest.New("test")
	mPath := filepath.Join(vaultRoot, "manifest.yaml")
	if err := manifest.Save(mPath, m); err != nil {
		t.Fatal(err)
	}

	// Create a source file.
	srcPath := filepath.Join(t.TempDir(), "guide.pdf")
	if err := os.WriteFile(srcPath, []byte("pdf-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	id, err := ImportAndMaybeAdd(context.Background(), workspace, srcPath, "", true, vaultRoot)
	if err != nil {
		t.Fatalf("ImportAndMaybeAdd returned error: %v", err)
	}
	if id != "local:guide" {
		t.Errorf("expected id %q, got %q", "local:guide", id)
	}

	// Manifest SHOULD contain the new id.
	reloaded, err := manifest.Load(mPath)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range reloaded.Desired.Items {
		if item == "local:guide" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected manifest items to contain %q, got %v", "local:guide", reloaded.Desired.Items)
	}

	// The import must also be realized, otherwise plan keeps it in ToDownload
	// and every apply fails with "recipe not found".
	if len(reloaded.Realized.Entries) != 1 {
		t.Fatalf("expected 1 realized entry, got %d", len(reloaded.Realized.Entries))
	}
	e := reloaded.Realized.Entries[0]
	if e.ID != "local:guide" || e.Type != "pdf" || e.RelativePath != filepath.Join("library", "guide.pdf") {
		t.Errorf("unexpected realized entry: %+v", e)
	}
	if e.SizeBytes != int64(len("pdf-data")) || e.SourceStrategy != "local" {
		t.Errorf("unexpected realized entry metadata: %+v", e)
	}
}

func TestImportAndAddZIMUsesSearchableArchiveDirectory(t *testing.T) {
	root := t.TempDir()
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), manifest.New("test")); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "videos.zim")
	if err := os.WriteFile(source, []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportAndMaybeAdd(context.Background(), root, source, "", true, root); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Realized.Entries) != 1 || m.Realized.Entries[0].RelativePath != "zim/videos.zim" {
		t.Fatalf("realized import = %+v", m.Realized.Entries)
	}
	if data, err := os.ReadFile(filepath.Join(root, "zim", "videos.zim")); err != nil || string(data) != "fixture" {
		t.Fatalf("installed archive = %q, %v", data, err)
	}
}

// An imported model goes where the drive's chat and agents look for models.
func TestImportAndAddModelUsesTheModelsDirectory(t *testing.T) {
	root := t.TempDir()
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), manifest.New("test")); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "tiny-4B.gguf")
	if err := os.WriteFile(source, []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportAndMaybeAdd(context.Background(), root, source, "", true, root); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Realized.Entries) != 1 || m.Realized.Entries[0].RelativePath != "models/tiny-4B.gguf" || m.Realized.Entries[0].Type != "gguf" {
		t.Fatalf("realized import = %+v", m.Realized.Entries)
	}
}

// An import never replaces a file another installed item holds.
func TestImportRefusesAFileAnotherItemHolds(t *testing.T) {
	vault := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vault, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(vault, "zim", "x.zim")
	if err := os.WriteFile(installed, []byte("catalog copy"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := manifest.New("vault")
	m.Realized.Entries = []manifest.RealizedEntry{{ID: "x", Type: "zim", Filename: "x.zim", RelativePath: "zim/x.zim"}}
	if err := manifest.Save(filepath.Join(vault, "manifest.yaml"), m); err != nil {
		t.Fatal(err)
	}
	// exFAT and a default macOS volume ignore letter case: X.ZIM is x.zim.
	for _, name := range []string{"x.zim", "X.ZIM"} {
		src := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(src, []byte("my own"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ImportAndMaybeAdd(context.Background(), vault, src, "", true, vault)
		if err == nil || !strings.Contains(err.Error(), "--name") {
			t.Fatalf("import %s = %v, want a refusal suggesting --name", name, err)
		}
	}
	if got, _ := os.ReadFile(installed); string(got) != "catalog copy" {
		t.Errorf("installed file = %q, want it untouched", got)
	}
}
