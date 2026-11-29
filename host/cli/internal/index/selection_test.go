package index

import (
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/searchdb"
)

func testOwners() Owners {
	return OwnersFrom([]manifest.RealizedEntry{
		{ID: "wikibooks-en", RelativePath: "zim/wikibooks_en_all_nopic_2026-10.zim"},
		{ID: "wikipedia-en", RelativePath: "zim/wikipedia_en_all_nopic_2026-06.zim"},
		{ID: "hazmat-references", RelativePath: "books/hazmat-references/ERG2024.pdf"},
		{ID: "hazmat-references", RelativePath: "books/hazmat-references/NIOSH.pdf"},
		{ID: "js-3d-cad", RelativePath: "lib/js/js-3d-cad.zip"},
	})
}

func TestOwnerNamesTheRecipeNotTheFile(t *testing.T) {
	o := testOwners()
	for filename, want := range map[string][2]string{
		"wikibooks_en_all_nopic_2026-10.zim":                {"wikibooks-en", ""},
		"wikipedia_en_all_nopic_2026-06.zim/files/scan.pdf": {"wikipedia-en", "files/scan.pdf"},
		"books/hazmat-references/NIOSH.pdf":                 {"hazmat-references", ""},
		"lib/js/js-3d-cad/docs/three.md":                    {"js-3d-cad", ""},
		"skills/knots/SKILL.md":                             {"skills", ""},
		"unknown_2026-01.zim/a.pdf":                         {"unknown_2026-01.zim", "a.pdf"},
	} {
		item, inner := o.Owner(filename)
		if item != want[0] || inner != want[1] {
			t.Errorf("Owner(%q) = %q, %q; want %q, %q", filename, item, inner, want[0], want[1])
		}
	}
}

func TestExclusionSurvivesAnArchiveUpdate(t *testing.T) {
	updated := OwnersFrom([]manifest.RealizedEntry{{ID: "wikibooks-en", RelativePath: "zim/wikibooks_en_all_nopic_2026-11.zim"}})
	if !updated.Excluded("wikibooks_en_all_nopic_2026-11.zim/_assets_/x.pdf", []string{"wikibooks-en"}) {
		t.Fatal("an item exclusion did not follow the archive to its new filename")
	}
	if !updated.Excluded("wikibooks_en_all_nopic_2026-11.zim/_assets_/x.pdf", []string{"wikibooks-en/_assets_/x.pdf"}) {
		t.Fatal("a per-document exclusion did not follow the archive to its new filename")
	}
	if updated.Excluded("wikibooks_en_all_nopic_2026-11.zim/_assets_/y.pdf", []string{"wikibooks-en/_assets_/x.pdf"}) {
		t.Fatal("a per-document exclusion left out its sibling")
	}
}

func TestIncludeListIsNeverEmptyAndNamesWholeArchivesShortly(t *testing.T) {
	o := testOwners()
	sources := []searchdb.SourceInfo{
		{Filename: "wikibooks_en_all_nopic_2026-10.zim/_assets_/a.pdf", ArticleCount: 3},
		{Filename: "wikibooks_en_all_nopic_2026-10.zim/_assets_/b.pdf", ArticleCount: 2},
		{Filename: "wikipedia_en_all_nopic_2026-06.zim", ArticleCount: 0}, // built-in index
		{Filename: "wikipedia_en_all_nopic_2026-06.zim/files/scan.pdf", ArticleCount: 4},
		{Filename: "wikipedia_en_all_nopic_2026-06.zim/files/other.pdf", ArticleCount: 1},
		{Filename: "books/hazmat-references/NIOSH.pdf", ArticleCount: 9},
	}
	got := IncludeList(sources, nil, o)
	want := []string{"books/hazmat-references/NIOSH.pdf", "wikibooks_en_all_nopic_2026-10.zim/", "wikipedia_en_all_nopic_2026-06.zim/"}
	if !slices.Equal(got, want) {
		t.Fatalf("nothing excluded: %q, want %q", got, want)
	}
	got = IncludeList(sources, []string{"wikipedia-en/files/scan.pdf", "hazmat-references"}, o)
	want = []string{"wikibooks_en_all_nopic_2026-10.zim/", "wikipedia_en_all_nopic_2026-06.zim/files/other.pdf"}
	if !slices.Equal(got, want) {
		t.Fatalf("with exclusions: %q, want %q", got, want)
	}
	if got := IncludeList(sources, []string{"wikibooks-en", "wikipedia-en", "hazmat-references"}, o); len(got) != 0 {
		t.Fatalf("everything excluded: %q", got)
	}
}
