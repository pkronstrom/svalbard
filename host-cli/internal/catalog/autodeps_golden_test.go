package catalog

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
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
	return cat.ResolveDepsChecked(selected)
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
	errs, notes := compareGolden(got, want)
	for _, note := range notes {
		t.Log(note)
	}
	for _, e := range errs {
		t.Error(e)
	}
}

func TestCompareGoldenToleratesNewEntriesAndExplainsChanges(t *testing.T) {
	want := map[string]goldenAutoDeps{
		"default-32":  {Auto: []string{}, Missing: []string{}},
		"recipe:wiki": {Auto: []string{"kiwix-serve"}, Missing: []string{}},
		"recipe:old":  {Auto: []string{}, Missing: []string{}},
	}
	got := map[string]goldenAutoDeps{
		"default-32":  {Auto: []string{}, Missing: []string{}},
		"recipe:wiki": {Auto: []string{}, Missing: []string{}},
		"recipe:new":  {Auto: []string{"kiwix-serve"}, Missing: []string{}},
	}
	errs, notes := compareGolden(got, want)
	if len(errs) != 1 || !strings.Contains(errs[0], "recipe:wiki") || !strings.Contains(errs[0], "-update") {
		t.Errorf("errs = %v, want one for recipe:wiki naming -update", errs)
	}
	if len(notes) != 2 {
		t.Errorf("notes = %v, want recipe:new and recipe:old noted, not failed", notes)
	}
}

// compareGolden reports changed automatic selections as errors and entries
// present on only one side (a recipe or preset added or removed since the
// golden file was written) as notes.
func compareGolden(got, want map[string]goldenAutoDeps) (errs, notes []string) {
	names := make([]string, 0, len(got)+len(want))
	for name := range got {
		names = append(names, name)
	}
	for name := range want {
		if _, ok := got[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		g, inGot := got[name]
		w, inWant := want[name]
		switch {
		case !inWant:
			notes = append(notes, name+" is new since the golden file was written")
		case !inGot:
			notes = append(notes, name+" is gone since the golden file was written")
		case !reflect.DeepEqual(g, w):
			errs = append(errs, fmt.Sprintf("%s automatic selection changed:\n got  %+v\n want %+v\nif the change is deliberate, run: go test ./internal/catalog -run TestAutoDepsMatchGolden -update", name, g, w))
		}
	}
	return errs, notes
}
