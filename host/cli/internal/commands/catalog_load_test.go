package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
)

func TestLoadVaultCatalogNotesVaultCopy(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	dir := catalog.VaultRecipeDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	recipe := "type: zim\nurl_pattern: https://mirror.example/wiki_{date}.zim\n"
	if err := os.WriteFile(filepath.Join(dir, "mirror-copy.yaml"), []byte(recipe), 0o644); err != nil {
		t.Fatal(err)
	}
	var notes bytes.Buffer
	cat, err := LoadVaultCatalog(&notes, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cat.RecipeByID("mirror-copy"); !ok {
		t.Fatal("the vault's recipe copy was not loaded")
	}
	if !strings.Contains(notes.String(), "mirror-copy is not defined on this computer") {
		t.Fatalf("notes %q lack the vault-copy note", notes.String())
	}
}
