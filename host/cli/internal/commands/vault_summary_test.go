package commands

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/searchdb"
)

func summaryVault(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	m := manifest.New("field-kit")
	m.Desired.Presets = []string{"default-32", "extra"}
	m.Desired.Items = []string{"ifixit", "wikipedia-en-nopic", "gone-item"}
	m.Desired.Options.HostPlatforms = []string{"macos-arm64"}
	m.Desired.Options.IndexStrategy = "semantic"
	m.Realized.AppliedAt = "2026-11-28T10:00:00Z"
	m.Realized.Entries = []manifest.RealizedEntry{
		{ID: "ifixit", RelativePath: "zim/ifixit.zim", SizeBytes: 2 << 30},
		{ID: "gone-item", RelativePath: "zim/gone.zim", SizeBytes: 1 << 30},
	}
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), m); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSummarizeVaultRawFigures(t *testing.T) {
	root := summaryVault(t)
	s, err := SummarizeVault(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Root != root || s.Name != "field-kit" || s.Preset != "default-32" {
		t.Fatalf("identity: %+v", s)
	}
	if s.Desired != 3 || s.Realized != 2 || s.Pending != 1 {
		t.Fatalf("counts: desired %d realized %d pending %d", s.Desired, s.Realized, s.Pending)
	}
	if s.UsedGB != 3 || s.LastApplied != "2026-11-28T10:00:00Z" {
		t.Fatalf("usage: %v GB, applied %q", s.UsedGB, s.LastApplied)
	}
	if !slices.Equal(s.Platforms, []string{"macos-arm64"}) || s.IndexStrategy != "semantic" {
		t.Fatalf("options: %v %q", s.Platforms, s.IndexStrategy)
	}
}

func TestSummarizeVaultCatalogCounts(t *testing.T) {
	root := summaryVault(t)
	cat := catalog.NewTestCatalog(t)
	s, err := SummarizeVault(root, cat)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	report := BuildStatus(cat, m)
	if s.Withdrawn != len(report.Withdrawn) || s.Withdrawn == 0 {
		t.Fatalf("withdrawn %d, report %v", s.Withdrawn, report.Withdrawn)
	}
	if s.Pending != report.Pending {
		t.Fatalf("pending %d, report %d", s.Pending, report.Pending)
	}
	if want := 3 - len(report.OtherPlatform) - len(report.Unavailable); s.Desired != want {
		t.Fatalf("desired %d, want %d without items that cannot install here", s.Desired, want)
	}
}

func TestReadIndexStateNoDB(t *testing.T) {
	s, err := ReadIndexState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.Keyword || s.Semantic || s.SemanticNote != "model not installed" {
		t.Fatalf("%+v", s)
	}
}

func TestReadIndexStateWithModel(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "models", "embed")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "embed.gguf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ReadIndexState(root)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Semantic || s.SemanticNote != "" {
		t.Fatalf("%+v", s)
	}
}

func TestReadingIndexStateLeavesTheDatabaseAlone(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "data", "search.db")
	os.MkdirAll(filepath.Dir(dbPath), 0o755)
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// An older index: no WAL, and none of the columns later versions add.
	if _, err := db.Exec(`
		CREATE TABLE sources (id INTEGER PRIMARY KEY, filename TEXT NOT NULL);
		CREATE TABLE articles (id INTEGER PRIMARY KEY, source_id INTEGER, path TEXT, title TEXT, body TEXT);
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		INSERT INTO sources VALUES (1, 'zim/a.zim');
		INSERT INTO articles VALUES (1, 1, 'A/x', 'X', 'x'), (2, 1, 'A/y', 'Y', 'y');
		INSERT INTO meta VALUES ('indexed_at', '2026-11-01T00:00:00Z');
	`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(dbPath)

	s, err := ReadIndexState(root)
	if err != nil || !s.Keyword || s.Sources != 1 || s.Articles != 2 || s.LastBuilt != "2026-11-01T00:00:00Z" {
		t.Fatalf("state %+v %v", s, err)
	}
	after, _ := os.ReadFile(dbPath)
	if !bytes.Equal(before, after) {
		t.Fatal("reading the index state changed search.db")
	}
	if entries, _ := os.ReadDir(filepath.Dir(dbPath)); len(entries) != 1 {
		t.Fatalf("reading the index state left %v beside search.db", entries)
	}
}

func TestReadingIndexStateOfAWALIndex(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "data", "search.db")
	os.MkdirAll(filepath.Dir(dbPath), 0o755)
	db, err := searchdb.Open(dbPath) // as the indexer leaves it, in WAL mode
	if err != nil {
		t.Fatal(err)
	}
	db.SetMetaContext(context.Background(), "indexed_at", "2026-11-02T00:00:00Z")
	db.Close()
	s, err := ReadIndexState(root)
	if err != nil || !s.Keyword || s.LastBuilt != "2026-11-02T00:00:00Z" {
		t.Fatalf("state %+v %v", s, err)
	}
}

func TestIndexStateSaysWhenThereIsNothingToIndex(t *testing.T) {
	root := t.TempDir()
	m := manifest.New("tools")
	m.Realized.Entries = []manifest.RealizedEntry{{ID: "ripgrep", Type: "binary", RelativePath: "bin/macos-arm64/rg"}}
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), m); err != nil {
		t.Fatal(err)
	}
	if s, _ := ReadIndexState(root); !s.NothingToIndex {
		t.Fatalf("a vault of tools only: %+v", s)
	}
	os.Mkdir(filepath.Join(root, "zim"), 0o755)
	if s, _ := ReadIndexState(root); s.NothingToIndex {
		t.Fatalf("a vault with a zim folder: %+v", s)
	}
}
