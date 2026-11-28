package catalog

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/auto-deps.golden.json")

type goldenAutoDeps struct {
	Auto    []string `json:"auto"`
	Missing []string `json:"missing"`
}

// goldenResolve is the one place the golden test calls the resolver, so a
// resolver change shows up as a golden difference, not a test edit.
func goldenResolve(cat *Catalog, selected map[string]bool) (map[string]bool, []string) {
	defaults, err := LoadDepDefaultsAuto()
	if err != nil {
		panic(err)
	}
	return cat.ResolveDepsChecked(selected, defaults)
}

// Every built-in preset, pack and recipe keeps the automatic selection it had before
// engines moved from dep-defaults.yaml into the recipes.
func TestAutoDepsMatchGolden(t *testing.T) {
	cat, err := NewEmbeddedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]goldenAutoDeps)
	for _, name := range cat.PresetNames() {
		preset, err := cat.ResolvePreset(name)
		if err != nil {
			t.Fatalf("ResolvePreset(%s): %v", name, err)
		}
		selected := make(map[string]bool, len(preset.Items))
		for _, item := range preset.Items {
			selected[item.ID] = true
		}
		auto, missing := goldenResolve(cat, selected)
		entry := goldenAutoDeps{Auto: []string{}, Missing: []string{}}
		for id := range auto {
			entry.Auto = append(entry.Auto, id)
		}
		sort.Strings(entry.Auto)
		if missing != nil {
			entry.Missing = append(entry.Missing, missing...)
		}
		got[name] = entry
	}
	// Presets list their engines explicitly, so each recipe is also resolved
	// alone; that exercises every recipe's engine lookup.
	for _, item := range cat.AllRecipes() {
		auto, missing := goldenResolve(cat, map[string]bool{item.ID: true})
		entry := goldenAutoDeps{Auto: []string{}, Missing: []string{}}
		for id := range auto {
			entry.Auto = append(entry.Auto, id)
		}
		sort.Strings(entry.Auto)
		if missing != nil {
			entry.Missing = append(entry.Missing, missing...)
		}
		got["recipe:"+item.ID] = entry
	}

	path := filepath.Join("testdata", "auto-deps.golden.json")
	if *updateGolden {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden file (run with -update to create it): %v", err)
	}
	var want map[string]goldenAutoDeps
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	for name := range want {
		if _, ok := got[name]; !ok {
			t.Errorf("preset %s is in the golden file but not in the catalog", name)
		}
	}
	for name, entry := range got {
		if w, ok := want[name]; !ok {
			t.Errorf("preset %s is missing from the golden file", name)
		} else if !reflect.DeepEqual(entry, w) {
			t.Errorf("preset %s automatic selection changed:\n got  %+v\n want %+v", name, entry, w)
		}
	}
}
