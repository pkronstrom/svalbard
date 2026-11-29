package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
)

// TestWizardCatalogShape pins the groups, packs, sources and presets the
// wizard and browse screens list for the small test catalog.
func TestWizardCatalogShape(t *testing.T) {
	presets, groups := wizardCatalog(catalog.NewTestCatalog(t), nil)
	var got []string
	for _, g := range groups {
		for _, p := range g.Packs {
			var ids []string
			for _, s := range p.Sources {
				ids = append(ids, s.ID+":"+s.Type)
			}
			got = append(got, fmt.Sprintf("%s/%s=%s", g.Name, p.Name, strings.Join(ids, ",")))
		}
	}
	want := []string{
		"Other/individual-items=wikipedia-en-nopic:zim",
		"Tools/test-pack=ifixit:zim",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("groups\n got %v\nwant %v", got, want)
	}
	var names []string
	for _, p := range presets {
		names = append(names, fmt.Sprintf("%s@%s=%s", p.Name, p.Region, strings.Join(p.SourceIDs, ",")))
	}
	wantPresets := []string{
		"default-32@default=ifixit,wikipedia-en-nopic",
		"default-128@default=ifixit,wikipedia-en-nopic",
		"finland-32@finland=ifixit,wikipedia-en-nopic",
	}
	if !slices.Equal(names, wantPresets) {
		t.Fatalf("presets\n got %v\nwant %v", names, wantPresets)
	}
}
