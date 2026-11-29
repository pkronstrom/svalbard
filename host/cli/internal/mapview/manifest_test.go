package mapview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeVendorBundle(t *testing.T, root string) {
	t.Helper()
	// The layout the maplibre-vendor app-bundle recipe actually installs.
	for _, rel := range vendorFiles {
		writeFile(t, filepath.Join(root, rel), "test asset")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readManifest(t *testing.T, root string) manifest {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, ManifestPath))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSyncWritesTheLayerManifest(t *testing.T) {
	root := t.TempDir()
	writeVendorBundle(t, root)
	layers := []Layer{
		{ID: "osm-finland", Name: "OSM Finland", Category: "basemap", Path: "maps/osm-finland.pmtiles", SizeBytes: 42},
		{ID: "water", Name: "Water posts", Category: "water", Path: "maps/water.pmtiles", Description: "Public water posts.",
			Style: map[string]map[string]any{"points": {"circle-color": "#1f78b4"}}, Attribution: "HSY", LicenseURL: "https://www.hsy.fi/avoindata"},
	}
	if err := Sync(root, layers, nil, nil); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, root)
	if m.Version != ManifestVersion || len(m.Layers) != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	water := m.Layers[1]
	if water.ID != "water" || water.Description != "Public water posts." || water.Style["points"]["circle-color"] != "#1f78b4" || water.LicenseURL != "https://www.hsy.fi/avoindata" {
		t.Fatalf("water layer = %+v", water)
	}
	if m.Layers[0].SizeBytes != 42 || m.Layers[0].Path != "maps/osm-finland.pmtiles" {
		t.Fatalf("basemap = %+v", m.Layers[0])
	}
}

func TestSyncLeavesAnUnchangedManifestAlone(t *testing.T) {
	root := t.TempDir()
	writeVendorBundle(t, root)
	layers := []Layer{{ID: "osm", Name: "OSM", Category: "basemap", Path: "maps/osm.pmtiles"}}
	if err := Sync(root, layers, nil, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ManifestPath)
	past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	if err := Sync(root, layers, nil, nil); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(past) {
		t.Errorf("unchanged manifest rewritten: %v", err)
	}
}

func TestSyncRemovesTheManifestWithoutLayers(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ManifestPath), "{}")
	if err := Sync(root, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ManifestPath)); !os.IsNotExist(err) {
		t.Fatalf("manifest kept: %v", err)
	}
}

func TestSyncRequiresTheVendorBundle(t *testing.T) {
	if err := Sync(t.TempDir(), []Layer{{ID: "osm", Name: "OSM", Path: "maps/osm.pmtiles"}}, nil, nil); err == nil {
		t.Fatal("expected an error when the MapLibre bundle is missing")
	}
}

// Earlier versions generated a page with its typefaces at apps/map/. Those
// exact files go; anything the owner put there stays.
func TestSyncRemovesTheOldGeneratedViewer(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "apps", "map")
	for _, rel := range []string{"index.html", "fonts/eb.woff2", "fonts/ebgaramond-LICENSE", "glyphs/ibmplexmono-LICENSE",
		"glyphs/EB Garamond Regular/0-255.pbf", "glyphs/Plex Mono Regular/8192-8447.pbf"} {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), "old")
	}
	writeFile(t, filepath.Join(dir, "notes.txt"), "mine")
	writeFile(t, filepath.Join(dir, "glyphs", "EB Garamond Regular", "mine.txt"), "mine")
	if err := Sync(root, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"index.html", "fonts", "glyphs/EB Garamond Regular/0-255.pbf", "glyphs/Plex Mono Regular"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s kept: %v", rel, err)
		}
	}
	for _, rel := range []string{"notes.txt", "glyphs/EB Garamond Regular/mine.txt"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s removed: %v", rel, err)
		}
	}
}

func TestSyncRemovesTheEmptiedViewerFolder(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "apps", "map", "index.html"), "old")
	writeFile(t, filepath.Join(root, "apps", "map", "glyphs", "EB Garamond Italic", "256-511.pbf"), "old")
	if err := Sync(root, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "apps", "map")); !os.IsNotExist(err) {
		t.Fatalf("apps/map kept: %v", err)
	}
}

func TestSyncListsPlaceIndexes(t *testing.T) {
	root := t.TempDir()
	places := []Index{{ID: "mml-places-fi", Name: "Place names (MML)", Path: "maps/mml-places-fi.db"}}
	if err := Sync(root, nil, places, nil); err != nil {
		t.Fatalf("a place index alone needs no map library: %v", err)
	}
	m := readManifest(t, root)
	if len(m.Places) != 1 || m.Places[0].Path != "maps/mml-places-fi.db" || m.Layers == nil {
		t.Fatalf("manifest = %+v", m)
	}
}
