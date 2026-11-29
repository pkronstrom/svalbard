package catalog

import (
	"reflect"
	"testing"
)

// depCatalog builds a catalog from recipes keyed by id, with the engine
// index LoadFromFS would build.
func depCatalog(t *testing.T, recipes map[string]Item) *Catalog {
	t.Helper()
	c := &Catalog{recipes: make(map[string]Item, len(recipes))}
	for id, item := range recipes {
		item.ID = id
		c.recipes[id] = item
	}
	if err := c.validateRelations(); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestResolveDepsAddsEngineForType(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"wiki":  {Type: "zim"},
		"kiwix": {Type: "binary", Serves: []string{"zim"}},
	})
	auto := c.ResolveDeps(map[string]bool{"wiki": true})
	if !reflect.DeepEqual(auto, map[string]bool{"kiwix": true}) {
		t.Errorf("auto = %v, want kiwix", auto)
	}
}

func TestResolveDepsCombinesExplicitDepsWithEngine(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"archive": {Type: "zim", Deps: []string{"7z"}},
		"kiwix":   {Type: "binary", Serves: []string{"zim"}},
		"7z":      {Type: "binary"},
	})
	auto := c.ResolveDeps(map[string]bool{"archive": true})
	if !reflect.DeepEqual(auto, map[string]bool{"kiwix": true, "7z": true}) {
		t.Errorf("auto = %v, want kiwix and 7z", auto)
	}
}

func TestResolveDepsEmptyDepsStillGetEngine(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"standalone": {Type: "gguf", Deps: []string{}},
		"llama":      {Type: "binary", Serves: []string{"gguf"}},
	})
	auto := c.ResolveDeps(map[string]bool{"standalone": true})
	if !auto["llama"] {
		t.Errorf("auto = %v, want llama: deps: [] no longer opts out of the engine", auto)
	}
}

func TestResolveDepsEngineOfOwnTypeIsNotSelfDep(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"python": {Type: "python-venv", Serves: []string{"python-package", "python-venv"}},
	})
	auto, missing := c.ResolveDepsChecked(map[string]bool{"python": true})
	if len(auto) != 0 || len(missing) != 0 {
		t.Errorf("auto = %v, missing = %v, want none", auto, missing)
	}
}

func TestResolveDepsTransitiveThroughEngineDeps(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"osm":        {Type: "pmtiles"},
		"maplibre":   {Type: "app", Serves: []string{"pmtiles"}, Deps: []string{"go-pmtiles", "dufs"}},
		"go-pmtiles": {Type: "binary"},
		"dufs":       {Type: "binary"},
	})
	auto := c.ResolveDeps(map[string]bool{"osm": true})
	want := map[string]bool{"maplibre": true, "go-pmtiles": true, "dufs": true}
	if !reflect.DeepEqual(auto, want) {
		t.Errorf("auto = %v, want %v", auto, want)
	}
}

func TestResolveDepsCheckedReportsMissingEngineDep(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"wiki":  {Type: "zim"},
		"kiwix": {Type: "binary", Serves: []string{"zim"}, Deps: []string{"ghost"}},
	})
	auto, missing := c.ResolveDepsChecked(map[string]bool{"wiki": true})
	if !auto["kiwix"] || !reflect.DeepEqual(missing, []string{"ghost"}) {
		t.Errorf("auto = %v, missing = %v, want kiwix and [ghost]", auto, missing)
	}
}

func TestResolveDepsCycle(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"my-model": {Type: "gguf"},
		"llama":    {Type: "binary", Serves: []string{"gguf"}, Deps: []string{"my-model"}},
	})
	auto := c.ResolveDeps(map[string]bool{"my-model": true})
	if !auto["llama"] {
		t.Error("llama should be auto-dep despite cycle")
	}
}

func TestResolveDepsUserSelectedNotAuto(t *testing.T) {
	c := depCatalog(t, map[string]Item{
		"my-model": {Type: "gguf"},
		"llama":    {Type: "binary", Serves: []string{"gguf"}},
	})
	auto := c.ResolveDeps(map[string]bool{"my-model": true, "llama": true})
	if auto["llama"] {
		t.Error("user-selected should not be auto-dep")
	}
}

func TestResolveDepsCheckedReportsMissingExplicitAndTransitiveIDs(t *testing.T) {
	c := &Catalog{recipes: map[string]Item{
		"app":   {Type: "app", Deps: []string{"known", "missing-direct", "missing-explicit"}},
		"known": {Type: "tool", Deps: []string{"missing-transitive"}},
	}}

	auto, missing := c.ResolveDepsChecked(map[string]bool{
		"app":              true,
		"missing-explicit": true,
	})

	if !reflect.DeepEqual(auto, map[string]bool{"known": true}) {
		t.Errorf("auto deps = %v, want known", auto)
	}
	if want := []string{"missing-direct", "missing-explicit", "missing-transitive"}; !reflect.DeepEqual(missing, want) {
		t.Errorf("missing IDs = %v, want %v", missing, want)
	}
}

func TestResolveDepsCheckedDeduplicatesMissingIDsAndIgnoresFalseSelections(t *testing.T) {
	c := &Catalog{recipes: map[string]Item{
		"one": {Deps: []string{"missing"}},
		"two": {Deps: []string{"missing"}},
	}}

	auto, missing := c.ResolveDepsChecked(map[string]bool{
		"one":         true,
		"two":         true,
		"false-entry": false,
		"missing":     false,
	})

	if len(auto) != 0 {
		t.Errorf("auto deps = %v, want none", auto)
	}
	if want := []string{"missing"}; !reflect.DeepEqual(missing, want) {
		t.Errorf("missing IDs = %v, want %v", missing, want)
	}
}

func TestResolveDepsCheckedTerminatesCycleAndKeepsExplicitIDsNonAutomatic(t *testing.T) {
	c := &Catalog{recipes: map[string]Item{
		"app":  {Deps: []string{"tool"}},
		"tool": {Deps: []string{"app", "missing"}},
	}}

	auto, missing := c.ResolveDepsChecked(map[string]bool{"app": true, "tool": true})

	if len(auto) != 0 {
		t.Errorf("auto deps = %v, want none", auto)
	}
	if want := []string{"missing"}; !reflect.DeepEqual(missing, want) {
		t.Errorf("missing IDs = %v, want %v", missing, want)
	}
}

func TestResolveDepsRemainsTolerantOfMissingIDs(t *testing.T) {
	c := &Catalog{recipes: map[string]Item{
		"app": {Deps: []string{"missing"}},
	}}

	auto := c.ResolveDeps(map[string]bool{"app": true, "missing-explicit": true})

	if len(auto) != 0 {
		t.Errorf("auto deps = %v, want none", auto)
	}
}
