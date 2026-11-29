// Package mapview writes the layer manifest the atlas's Maps view draws from.
package mapview

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/atomicfile"
)

// Layer describes a PMTiles layer for the Maps view.
type Layer struct {
	ID          string                    `json:"id"`
	Name        string                    `json:"name"`
	Category    string                    `json:"category,omitempty"`
	Description string                    `json:"description,omitempty"`
	SizeBytes   int64                     `json:"size_bytes,omitempty"`
	Path        string                    `json:"path"`
	SourceLayer string                    `json:"source_layer,omitempty"`
	Style       map[string]map[string]any `json:"style,omitempty"`
	Attribution string                    `json:"attribution,omitempty"`
	LicenseURL  string                    `json:"license_url,omitempty"`
}

// ManifestVersion changes only when a reader of an older version would draw
// the layers wrongly.
const ManifestVersion = 1

// Index is a place-search index the Maps view queries.
type Index struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type manifest struct {
	Version int     `json:"version"`
	Layers  []Layer `json:"layers"`
	Places  []Index `json:"places,omitempty"`
	Routing []Index `json:"routing,omitempty"`
}

// ManifestPath is where the drive's atlas reads the layer list.
var ManifestPath = filepath.Join(".svalbard", "maps.json")

// The maplibre-vendor app bundle installs MapLibre and PMTiles here; the
// atlas serves them to the Maps view.
var vendorFiles = []string{
	filepath.Join("apps", "maplibre-vendor", "vendor", "maplibre-gl.js"),
	filepath.Join("apps", "maplibre-vendor", "vendor", "maplibre-gl.css"),
	filepath.Join("apps", "maplibre-vendor", "vendor", "pmtiles.js"),
}

// Sync writes root/.svalbard/maps.json for the given layers, or removes it
// when there are none. Unchanged bytes are left alone, so a re-apply does not
// rewrite a removable drive. It also removes the page earlier versions
// generated at apps/map/.
func Sync(root string, layers []Layer, places, routing []Index) error {
	if err := removeGeneratedViewer(root); err != nil {
		return err
	}
	path := filepath.Join(root, ManifestPath)
	if len(layers) == 0 && len(places) == 0 && len(routing) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	for _, rel := range vendorFiles {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil && len(layers) > 0 {
			return err
		}
	}
	if layers == nil {
		layers = []Layer{}
	}
	data, err := json.MarshalIndent(manifest{Version: ManifestVersion, Layers: layers, Places: places, Routing: routing}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o644)
}

var (
	oldFonts  = map[string]bool{"eb.woff2": true, "italic.woff2": true, "mono.woff2": true, "ebgaramond-LICENSE": true, "ibmplexmono-LICENSE": true}
	oldStacks = map[string]bool{"EB Garamond Regular": true, "EB Garamond Italic": true, "Plex Mono Regular": true}
	glyphFile = regexp.MustCompile(`^[0-9]+-[0-9]+\.pbf$`)
)

// removeGeneratedViewer deletes exactly the files the old generated viewer
// wrote (its page, typefaces and glyph ranges) and the folders they leave
// empty. Anything else under apps/map stays.
func removeGeneratedViewer(root string) error {
	dir := filepath.Join(root, "apps", "map")
	var remove []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return filepath.SkipAll
			}
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		switch {
		case len(parts) == 1 && parts[0] == "index.html",
			len(parts) == 2 && parts[0] == "fonts" && oldFonts[parts[1]],
			len(parts) == 2 && parts[0] == "glyphs" && (parts[1] == "ebgaramond-LICENSE" || parts[1] == "ibmplexmono-LICENSE"),
			len(parts) == 3 && parts[0] == "glyphs" && oldStacks[parts[1]] && glyphFile.MatchString(parts[2]):
			remove = append(remove, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, path := range remove {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if len(remove) == 0 {
		return nil
	}
	for stack := range oldStacks {
		_ = os.Remove(filepath.Join(dir, "glyphs", stack))
	}
	for _, sub := range []string{"glyphs", "fonts", ""} {
		_ = os.Remove(filepath.Join(dir, sub))
	}
	return nil
}
