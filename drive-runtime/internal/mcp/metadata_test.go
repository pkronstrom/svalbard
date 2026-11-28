package mcp_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/drive-runtime/internal/mcp"
)

func TestLoadMetadataWithManifestAndRecipes(t *testing.T) {
	dir := t.TempDir()

	// Write a manifest.yaml
	manifest := "preset: survival\nregion: finland\ncreated: 2025-01-01\n"
	if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	// Write recipes.json
	recipes := []mcp.RecipeMeta{
		{
			ID:          "wiki-fi",
			Type:        "zim",
			Description: "Finnish Wikipedia",
			Tags:        []string{"reference", "finnish"},
		},
		{
			ID:          "osm-fi",
			Type:        "map",
			Description: "OpenStreetMap Finland",
			Tags:        []string{"maps"},
		},
	}
	recipesData, _ := json.Marshal(recipes)
	svalbardDir := filepath.Join(dir, ".svalbard")
	if err := os.Mkdir(svalbardDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svalbardDir, "recipes.json"), recipesData, 0644); err != nil {
		t.Fatal(err)
	}

	dm, err := mcp.LoadMetadata(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Check manifest
	if dm.Manifest["preset"] != "survival" {
		t.Errorf("expected preset 'survival', got %q", dm.Manifest["preset"])
	}
	if dm.Manifest["region"] != "finland" {
		t.Errorf("expected region 'finland', got %q", dm.Manifest["region"])
	}
	if dm.Manifest["created"] != "2025-01-01" {
		t.Errorf("expected created '2025-01-01', got %q", dm.Manifest["created"])
	}

	// Check recipes
	if len(dm.Recipes) != 2 {
		t.Fatalf("expected 2 recipes, got %d", len(dm.Recipes))
	}
	wiki, ok := dm.Recipes["wiki-fi"]
	if !ok {
		t.Fatal("expected recipe 'wiki-fi'")
	}
	if wiki.Description != "Finnish Wikipedia" {
		t.Errorf("expected description 'Finnish Wikipedia', got %q", wiki.Description)
	}
	if len(wiki.Tags) != 2 {
		t.Errorf("expected 2 tags, got %d", len(wiki.Tags))
	}
}

func TestLoadMetadataMissingFiles(t *testing.T) {
	dir := t.TempDir()

	dm, err := mcp.LoadMetadata(dir)
	if err != nil {
		t.Fatalf("expected no error for missing files, got: %v", err)
	}
	if len(dm.Manifest) != 0 {
		t.Errorf("expected empty manifest, got %v", dm.Manifest)
	}
	if len(dm.Recipes) != 0 {
		t.Errorf("expected empty recipes, got %v", dm.Recipes)
	}
}

func TestLoadMetadataManifestOnly(t *testing.T) {
	dir := t.TempDir()

	manifest := "preset: offline-kit\n# comment line\n\nregion: nordic\n"
	if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	dm, err := mcp.LoadMetadata(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if dm.Manifest["preset"] != "offline-kit" {
		t.Errorf("expected preset 'offline-kit', got %q", dm.Manifest["preset"])
	}
	if dm.Manifest["region"] != "nordic" {
		t.Errorf("expected region 'nordic', got %q", dm.Manifest["region"])
	}
	if len(dm.Recipes) != 0 {
		t.Errorf("expected empty recipes, got %v", dm.Recipes)
	}
}

func TestLoadMetadataInvalidRecipesJSON(t *testing.T) {
	dir := t.TempDir()

	svalbardDir := filepath.Join(dir, ".svalbard")
	if err := os.Mkdir(svalbardDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svalbardDir, "recipes.json"), []byte("{not valid"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := mcp.LoadMetadata(dir)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

// TestLoadMetadataReadsHostGeneratedRecipes uses the exact shape that
// host-cli's toolkit.writeRecipesMetadata produces during apply.
func TestLoadMetadataReadsHostGeneratedRecipes(t *testing.T) {
	dir := t.TempDir()
	svalbardDir := filepath.Join(dir, ".svalbard")
	if err := os.MkdirAll(svalbardDir, 0o755); err != nil {
		t.Fatal(err)
	}
	generated := `{
  "ifixit": {
    "id": "ifixit",
    "type": "zim",
    "description": "Repair guides",
    "tags": [
      "repair"
    ]
  },
  "osm-finland": {
    "id": "osm-finland",
    "type": "pmtiles",
    "description": "Finland basemap",
    "tags": [],
    "viewer": {
      "category": "basemap",
      "name": "OSM Finland"
    }
  }
}
`
	if err := os.WriteFile(filepath.Join(svalbardDir, "recipes.json"), []byte(generated), 0o644); err != nil {
		t.Fatal(err)
	}
	dm, err := mcp.LoadMetadata(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r := dm.Recipes["ifixit"]; r.Description != "Repair guides" || len(r.Tags) != 1 || r.Tags[0] != "repair" {
		t.Errorf("ifixit = %+v", r)
	}
	if category, _ := dm.Recipes["osm-finland"].Viewer["category"].(string); category != "basemap" {
		t.Errorf("osm-finland viewer = %+v", dm.Recipes["osm-finland"].Viewer)
	}
}

// TestLoadMetadataReadsRelations reads the relations host-cli writes with
// each recipe; a recipes.json from before relations loads with none.
func TestLoadMetadataReadsRelations(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".svalbard"), 0o755); err != nil {
		t.Fatal(err)
	}
	generated := `{
  "fimea": {"id": "fimea", "type": "sqlite", "tags": [],
    "relations": {"needs": [], "serves": [], "opens": [], "served_by": [], "opened_by": ["sqliteviz"], "companions": []}},
  "sqliteviz": {"id": "sqliteviz", "type": "app", "tags": [],
    "relations": {"needs": [], "serves": [], "opens": [{"type": "sqlite", "launch": "index.html#/load?data_url={item_url}"}], "served_by": [], "opened_by": [], "companions": []}},
  "freesewing-docs": {"id": "freesewing-docs", "type": "zim", "tags": [],
    "relations": {"needs": ["kiwix-serve"], "serves": [], "opens": [], "served_by": ["kiwix-serve"], "opened_by": [], "companions": ["freesewing-editor"]}},
  "old": {"id": "old", "type": "zim", "tags": []}
}`
	if err := os.WriteFile(filepath.Join(dir, ".svalbard", "recipes.json"), []byte(generated), 0o644); err != nil {
		t.Fatal(err)
	}
	dm, err := mcp.LoadMetadata(dir)
	if err != nil {
		t.Fatal(err)
	}
	docs := dm.Recipes["freesewing-docs"].Relations
	if docs == nil || len(docs.Companions) != 1 || docs.Companions[0] != "freesewing-editor" || len(docs.ServedBy) != 1 || docs.ServedBy[0] != "kiwix-serve" || len(docs.Needs) != 1 {
		t.Errorf("freesewing-docs relations = %+v", docs)
	}
	if fimea := dm.Recipes["fimea"].Relations; fimea == nil || len(fimea.OpenedBy) != 1 || fimea.OpenedBy[0] != "sqliteviz" {
		t.Errorf("fimea relations = %+v", fimea)
	}
	if viewer := dm.Recipes["sqliteviz"].Relations; viewer == nil || len(viewer.Opens) != 1 || viewer.Opens[0] != (mcp.OpenSpec{Type: "sqlite", Launch: "index.html#/load?data_url={item_url}"}) {
		t.Errorf("sqliteviz relations = %+v", viewer)
	}
	if old := dm.Recipes["old"]; old.ID != "old" || old.Relations != nil {
		t.Errorf("recipe without relations = %+v", old)
	}
}
