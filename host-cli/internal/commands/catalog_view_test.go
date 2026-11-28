package commands

import (
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
)

func TestCatalogViewGroupsLikeTheWizard(t *testing.T) {
	view := BuildCatalogView(catalog.NewTestCatalog(t), nil)
	var got []string
	for _, g := range view.Groups {
		for _, p := range g.Packs {
			for _, id := range p.Items {
				got = append(got, g.Name+"/"+p.Name+"/"+id)
			}
		}
	}
	want := []string{"Other/individual-items/wikipedia-en-nopic", "Tools/test-pack/ifixit"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, ok := view.Items["ifixit"]; !ok {
		t.Fatal("items lack ifixit")
	}
	if !slices.Equal(view.Regions, []string{"default", "finland"}) {
		t.Fatalf("regions %v", view.Regions)
	}
}

func TestItemViewDetails(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cat, err := catalog.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	item := BuildCatalogView(cat, nil).Items["wikiciv"]
	if item.License == "" || item.Summary == "" || len(item.Tags) == 0 {
		t.Fatalf("details missing: %+v", item)
	}
	if !slices.Contains(item.InPresets, "default-32") {
		t.Fatalf("in presets %v, want default-32", item.InPresets)
	}
	if !slices.Contains(item.Requires, "kiwix-serve") {
		t.Fatalf("requires %v, want kiwix-serve for a ZIM", item.Requires)
	}
}

func TestPresetViewPairsFinnishEdition(t *testing.T) {
	view := BuildCatalogView(catalog.NewTestCatalog(t), nil)
	got := map[string]PresetView{}
	for _, p := range view.Presets {
		got[p.Name] = p
	}
	if got["default-32"].Finnish != "finland-32" {
		t.Errorf("default-32 pairs with %q, want finland-32", got["default-32"].Finnish)
	}
	if got["finland-32"].Finnish != "" || got["default-128"].Finnish != "" {
		t.Errorf("unexpected pairs: finland-32 %q, default-128 %q", got["finland-32"].Finnish, got["default-128"].Finnish)
	}
	if got["default-32"].Label != "Expedition" {
		t.Errorf("default-32 label %q, want Expedition", got["default-32"].Label)
	}
}

func TestItemViewCarriesTheMenuLabel(t *testing.T) {
	view := BuildCatalogView(catalog.NewTestCatalog(t), nil)
	if got := view.Items["ifixit"].Label; got != "iFixit" {
		t.Fatalf("label %q, want iFixit", got)
	}
	if got := view.Items["wikipedia-en-nopic"].Label; got != "" {
		t.Fatalf("a recipe without a menu label got %q", got)
	}
}
