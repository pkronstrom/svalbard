package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/searchdb"
)

func TestPlanIndexGroupsByRecipeAndHonoursExclusions(t *testing.T) {
	root := t.TempDir()
	m := manifest.New("v")
	m.Realized.Entries = []manifest.RealizedEntry{
		{ID: "wikipedia-en", RelativePath: "zim/wikipedia_en.zim"},
		{ID: "wikibooks-en", RelativePath: "zim/wikibooks_en.zim"},
		{ID: "hazmat", RelativePath: "books/hazmat/erg.pdf"},
		{ID: "embeddinggemma-2", Type: "gguf-embed", Filename: "embeddinggemma-2-Q8_0.gguf"},
	}
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), m); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := searchdb.Open(filepath.Join(root, "data", "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, src := range []struct {
		name, title string
		articles    int
	}{
		{"wikipedia_en.zim", "Wikipedia", 0},
		{"wikipedia_en.zim/files/scan.pdf", "Scan", 2},
		{"wikibooks_en.zim", "Wikibooks", 3},
		{"books/hazmat/erg.pdf", "ERG", 1},
	} {
		var articles []searchdb.Article
		for i := 0; i < src.articles; i++ {
			articles = append(articles, searchdb.Article{Path: string(rune('a' + i)), Title: "t", Body: "body"})
		}
		if err := db.ReplaceSource(ctx, searchdb.Source{Filename: src.name, Title: src.title, UUID: src.name, Size: 1, ModTimeNS: 1}, articles); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	old := speechCheck
	speechCheck = func(context.Context) error { return errors.New("no docker") }
	t.Cleanup(func() { speechCheck = old })

	gone, err := PlanIndex(ctx, root, nil, manifest.IndexSettings{Meaning: true}, nil, []string{"wikibooks-en"})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range gone.Archives {
		if a.Item == "wikibooks-en" {
			t.Fatal("an archive being removed is still planned")
		}
	}
	p, err := PlanIndex(ctx, root, nil, manifest.IndexSettings{Meaning: true, Exclude: []string{"hazmat"}}, []string{"new-item", "hazmat"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Meaning.ModelOnVault || p.Meaning.Model != DefaultEmbeddingModel || p.Meaning.Rebuild {
		t.Fatalf("model = %+v", p.Meaning)
	}
	if p.Meaning.Pending != 5 || p.Meaning.Passages != 6 {
		t.Fatalf("passages pending %d of %d, want 5 of 6 (ERG left out)", p.Meaning.Pending, p.Meaning.Passages)
	}
	if p.Speech.Blocked == "" || p.Speech.Pending != 0 {
		t.Fatalf("speech without Docker = %+v", p.Speech)
	}
	byItem := map[string]IndexArchive{}
	for _, a := range p.Archives {
		byItem[a.Item] = a
	}
	wp := byItem["wikipedia-en"]
	if !wp.BuiltinKeyword || len(wp.Sources) != 1 || wp.Sources[0].Selector != "wikipedia-en/files/scan.pdf" || !wp.Meaning {
		t.Fatalf("a built-in-index archive must still offer its documents: %+v", wp)
	}
	if wb := byItem["wikibooks-en"]; len(wb.Sources) != 1 || wb.Sources[0].Selector != "wikibooks-en/" || wb.Label != "Wikibooks" {
		t.Fatalf("an archive's own pages: %+v", wb)
	}
	if hz := byItem["hazmat"]; hz.Meaning || hz.Sources[0].Selector != "books/hazmat/erg.pdf" {
		t.Fatalf("excluded collection: %+v", hz)
	}
	if len(p.Pending) != 1 || p.Pending[0] != "new-item" {
		t.Fatalf("items counted after download = %q", p.Pending)
	}
}
