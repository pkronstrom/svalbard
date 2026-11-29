package inspect_test

import (
	"database/sql"
	"github.com/pkronstrom/svalbard/lib/tui"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/pkronstrom/svalbard/drive/internal/inspect"
)

func TestSourcesReturnsZIMAndSQLiteFiles(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "zim", "wikipedia.zim"), []byte("zim-data"))
	mustWriteFile(t, filepath.Join(dir, "data", "library.sqlite"), []byte("db-data"))
	mustWriteFile(t, filepath.Join(dir, "maps", "world.pmtiles"), []byte("map-data"))

	sources, err := inspect.Sources(dir, "")
	if err != nil {
		t.Fatalf("Sources() error = %v", err)
	}

	if len(sources) != 3 {
		t.Fatalf("expected 3 sources, got %d: %+v", len(sources), sources)
	}

	// Check we got one of each type
	typeSet := map[string]bool{}
	for _, s := range sources {
		typeSet[s.Type] = true
		if s.ID == "" {
			t.Errorf("source %q has empty ID", s.Name)
		}
		if s.Size == 0 {
			t.Errorf("source %q has zero size", s.Name)
		}
	}
	for _, wantType := range []string{"zim", "database", "map"} {
		if !typeSet[wantType] {
			t.Errorf("missing source type %q", wantType)
		}
	}
}

func TestSourcesFiltersByType(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "zim", "wikipedia.zim"), []byte("zim"))
	mustWriteFile(t, filepath.Join(dir, "data", "library.sqlite"), []byte("db"))
	mustWriteFile(t, filepath.Join(dir, "maps", "world.pmtiles"), []byte("map"))

	sources, err := inspect.Sources(dir, "zim")
	if err != nil {
		t.Fatalf("Sources(zim) error = %v", err)
	}
	if len(sources) != 1 {
		t.Fatalf("expected 1 source with filter 'zim', got %d", len(sources))
	}
	if sources[0].Type != "zim" {
		t.Errorf("expected type 'zim', got %q", sources[0].Type)
	}
	if sources[0].ID != "wikipedia" {
		t.Errorf("expected ID 'wikipedia', got %q", sources[0].ID)
	}
}

func TestSourcesEmptyDrive(t *testing.T) {
	dir := t.TempDir()
	sources, err := inspect.Sources(dir, "")
	if err != nil {
		t.Fatalf("Sources() error = %v", err)
	}
	if len(sources) != 0 {
		t.Errorf("expected 0 sources, got %d", len(sources))
	}
}

func TestStatsReturnsDriveSummary(t *testing.T) {
	dir := t.TempDir()

	manifest := "preset: survival-32\nregion: finland\ncreated: 2026-01-01\n"
	if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(dir, "zim", "wiki.zim"), []byte("data"))
	mustWriteFile(t, filepath.Join(dir, "zim", "wiki.zim.download.json"), []byte("receipt"))
	mustWriteFile(t, filepath.Join(dir, "data", "db.sqlite"), []byte("db"))

	stats, err := inspect.Stats(dir)
	if err != nil {
		t.Fatalf("Stats() error = %v", err)
	}

	if stats.Preset != "survival-32" {
		t.Errorf("expected preset 'survival-32', got %q", stats.Preset)
	}
	if stats.Region != "finland" {
		t.Errorf("expected region 'finland', got %q", stats.Region)
	}
	if stats.Created != "2026-01-01" {
		t.Errorf("expected created '2026-01-01', got %q", stats.Created)
	}
	if stats.Counts["zim"] != 1 {
		t.Errorf("expected zim count 1, got %d", stats.Counts["zim"])
	}
	if stats.Counts["data"] != 1 {
		t.Errorf("expected data count 1, got %d", stats.Counts["data"])
	}
	if _, ok := stats.Sizes["zim"]; !ok {
		t.Error("expected zim size entry")
	}
	if stats.ReportedSize != tui.FormatBytes(6) {
		t.Errorf("reported size = %q, want six bytes across the listed content directories", stats.ReportedSize)
	}
}

func TestStatsEmptyDrive(t *testing.T) {
	dir := t.TempDir()
	stats, err := inspect.Stats(dir)
	if err != nil {
		t.Fatalf("Stats() error = %v", err)
	}
	if len(stats.Counts) != 0 {
		t.Errorf("expected empty counts, got %v", stats.Counts)
	}
}

func TestDatabasesListsTables(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(dataDir, "test.sqlite")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("sql.Open error = %v", err)
	}
	if _, err := db.Exec("CREATE TABLE articles (id INTEGER PRIMARY KEY, title TEXT)"); err != nil {
		t.Fatalf("CREATE TABLE error = %v", err)
	}
	if _, err := db.Exec("CREATE TABLE authors (id INTEGER PRIMARY KEY, name TEXT)"); err != nil {
		t.Fatalf("CREATE TABLE error = %v", err)
	}
	db.Close()

	dbs, err := inspect.Databases(dir)
	if err != nil {
		t.Fatalf("Databases() error = %v", err)
	}
	if len(dbs) != 1 {
		t.Fatalf("expected 1 database, got %d", len(dbs))
	}

	dbInfo := dbs[0]
	if dbInfo.Name != "test.sqlite" {
		t.Errorf("expected name 'test.sqlite', got %q", dbInfo.Name)
	}
	if dbInfo.Path != "data/test.sqlite" {
		t.Errorf("expected path 'data/test.sqlite', got %q", dbInfo.Path)
	}
	if len(dbInfo.Tables) != 2 {
		t.Fatalf("expected 2 tables, got %d: %v", len(dbInfo.Tables), dbInfo.Tables)
	}

	tableSet := map[string]bool{}
	for _, tbl := range dbInfo.Tables {
		tableSet[tbl] = true
	}
	if !tableSet["articles"] {
		t.Error("missing table 'articles'")
	}
	if !tableSet["authors"] {
		t.Error("missing table 'authors'")
	}
}

func TestDatabasesEmptyDataDir(t *testing.T) {
	dir := t.TempDir()
	dbs, err := inspect.Databases(dir)
	if err != nil {
		t.Fatalf("Databases() error = %v", err)
	}
	if len(dbs) != 0 {
		t.Errorf("expected 0 databases, got %d", len(dbs))
	}
}

func TestMapsListsPMTilesFiles(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "maps", "world.pmtiles"), []byte("tiles-data"))

	maps, err := inspect.Maps(dir)
	if err != nil {
		t.Fatalf("Maps() error = %v", err)
	}
	if len(maps) != 1 {
		t.Fatalf("expected 1 map, got %d", len(maps))
	}
	if maps[0].Name != "world.pmtiles" {
		t.Errorf("expected name 'world.pmtiles', got %q", maps[0].Name)
	}
	if maps[0].Size == 0 {
		t.Error("expected non-zero size")
	}
}

func TestReadManifestRecipesMapsRealizedFilesToRecipeIDs(t *testing.T) {
	dir := t.TempDir()
	// As the host writes it: four-space indentation, ids that differ from
	// file names, and a desired section that must not be read as entries.
	manifest := `version: 1
vault:
    name: test
desired:
    presets: []
    items:
        - wikem
        - id: not-an-entry
    options:
        region: default
realized:
    applied_at: "2026-11-26T13:45:35Z"
    entries:
        - id: wikem
          type: zim
          filename: wikem_en_all_maxi_2026-04.zim
          relative_path: zim/wikem_en_all_maxi_2026-04.zim
          size_bytes: 48676248
        - id: nhs-medicines
          type: zim
          filename: "nhs.uk_en_medicines_2026-09b.zim"
          relative_path: 'zim/nhs.uk_en_medicines_2026-09b.zim'
        - type: zim
          filename: orphan.zim
        - id: empty-name
          filename: ""
trailing:
    - id: after-realized
      filename: later.zim
`
	path := filepath.Join(dir, "manifest.yaml")
	if err := os.WriteFile(path, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := inspect.ReadManifestRecipes(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"wikem_en_all_maxi_2026-04.zim":        "wikem",
		"zim/wikem_en_all_maxi_2026-04.zim":    "wikem",
		"nhs.uk_en_medicines_2026-09b.zim":     "nhs-medicines",
		"zim/nhs.uk_en_medicines_2026-09b.zim": "nhs-medicines",
	}
	if len(got) != len(want) {
		t.Fatalf("ReadManifestRecipes() = %v, want %v", got, want)
	}
	for file, id := range want {
		if got[file] != id {
			t.Errorf("recipe for %q = %q, want %q", file, got[file], id)
		}
	}

	// A hand-written manifest with nothing realized, and a missing one.
	if err := os.WriteFile(path, []byte("version: 1\nrealized:\n  entries: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := inspect.ReadManifestRecipes(path); err != nil || len(got) != 0 {
		t.Errorf("empty manifest: %v, %v", got, err)
	}
	if got, err := inspect.ReadManifestRecipes(filepath.Join(dir, "absent.yaml")); err == nil || got == nil {
		t.Errorf("missing manifest: %v, %v, want an error and an empty map", got, err)
	}
}

// writeGeoPackage writes a GeoPackage shaped like Natural Earth's: feature
// tables listed in gpkg_contents, beside the GeoPackage's own tables and a
// spatial index.
func writeGeoPackage(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		"CREATE TABLE gpkg_spatial_ref_sys (srs_name TEXT, srs_id INTEGER PRIMARY KEY)",
		"CREATE TABLE gpkg_contents (table_name TEXT PRIMARY KEY, data_type TEXT)",
		"CREATE TABLE ne_110m_admin_0_countries (fid INTEGER PRIMARY KEY, geom BLOB, NAME TEXT, POP_EST REAL)",
		"CREATE TABLE ne_10m_lakes (fid INTEGER PRIMARY KEY, geom BLOB, name TEXT)",
		"CREATE TABLE rtree_ne_10m_lakes_geom_node (nodeno INTEGER PRIMARY KEY, data BLOB)",
		"INSERT INTO gpkg_contents VALUES ('ne_110m_admin_0_countries', 'features'), ('ne_10m_lakes', 'features')",
		"INSERT INTO ne_110m_admin_0_countries VALUES (1, X'47500003E6100000', 'Finland', 5520314)",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

func TestDatabasesListsGeoPackages(t *testing.T) {
	dir := t.TempDir()
	writeGeoPackage(t, filepath.Join(dir, "data", "natural_earth_vector.gpkg"))
	mustWriteFile(t, filepath.Join(dir, "natural_earth_vector.gpkg.zip"), []byte("zip at the root is not a database"))

	dbs, err := inspect.Databases(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(dbs) != 1 || dbs[0].Name != "natural_earth_vector.gpkg" || dbs[0].Path != "data/natural_earth_vector.gpkg" {
		t.Fatalf("databases = %+v, want the GeoPackage in data/", dbs)
	}
	// The layers, not the GeoPackage's own tables or its spatial index.
	if got := strings.Join(dbs[0].Tables, ","); got != "ne_10m_lakes,ne_110m_admin_0_countries" {
		t.Errorf("tables = %s, want the two feature tables", got)
	}
	if dbs[0].Note == "" {
		t.Error("a GeoPackage has no note on its geometry column")
	}

	sources, err := inspect.Sources(dir, "database")
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].Name != "natural_earth_vector.gpkg" {
		t.Errorf("database sources = %+v, want the GeoPackage", sources)
	}
}

func TestReadManifestSizesTotalsEachRecipe(t *testing.T) {
	dir := t.TempDir()
	manifest := `version: 2
desired:
    items:
        - id: not-an-entry
          size_bytes: 9
realized:
    entries:
        - id: osm
          size_bytes: 100
        - id: osm
          size_bytes: "20"
        - id: wikem
          relative_path: zim/wikem.zim
          size_bytes: 48676248
        - type: zim
          size_bytes: 5
        - id: unsized
          filename: a.pdf
`
	path := filepath.Join(dir, "manifest.yaml")
	if err := os.WriteFile(path, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := inspect.ReadManifestSizes(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"osm": 120, "wikem": 48676248}
	if len(got) != len(want) || got["osm"] != 120 || got["wikem"] != 48676248 {
		t.Fatalf("ReadManifestSizes() = %v, want %v", got, want)
	}
}
