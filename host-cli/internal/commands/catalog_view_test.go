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

func TestPresetViewPairsRegionalEditions(t *testing.T) {
	view := BuildCatalogView(catalog.NewTestCatalog(t), nil)
	got := map[string]PresetView{}
	for _, p := range view.Presets {
		got[p.Name] = p
	}
	if got["default-32"].Regional["finland"] != "finland-32" {
		t.Errorf("default-32 pairs with %v, want finland-32", got["default-32"].Regional)
	}
	if len(got["finland-32"].Regional) != 0 || len(got["default-128"].Regional) != 0 {
		t.Errorf("unexpected pairs: finland-32 %v, default-128 %v", got["finland-32"].Regional, got["default-128"].Regional)
	}
	if got["default-32"].Label != "Expedition" {
		t.Errorf("default-32 label %q, want Expedition", got["default-32"].Label)
	}
	if _, listed := got["finland"]; listed {
		t.Error("the finland region file is listed as a preset")
	}
	want := []RegionView{{Name: "finland", Label: "Finnish material", Description: "Finnish encyclopedias, guides and maps on top of the edition"}}
	if !slices.Equal(view.RegionInfo, want) {
		t.Errorf("region info %+v, want %+v", view.RegionInfo, want)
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
