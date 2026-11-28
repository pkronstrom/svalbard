package commands

import (
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
)

func TestCatalogViewGroupsLikeTheWizard(t *testing.T) {
	view := BuildCatalogView(catalog.NewTestCatalog(t), nil, nil)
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
	defaults, err := catalog.LoadDepDefaultsAuto()
	if err != nil {
		t.Fatal(err)
	}
	item := BuildCatalogView(cat, defaults, nil).Items["wikiciv"]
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
