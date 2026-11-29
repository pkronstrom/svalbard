package places

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/pkronstrom/svalbard/drive/internal/sqlitefts"
)

// writeIndex builds a schema-1 place index the way the host's mml-places
// family does, with a handful of places.
func writeIndex(t *testing.T, root, file string, schema string, places [][]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "maps"), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", filepath.Join(root, "maps", file))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		"CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)",
		"INSERT INTO meta VALUES ('schema', '" + schema + "')",
		"CREATE TABLE kinds(code INTEGER PRIMARY KEY, fi TEXT NOT NULL, en TEXT NOT NULL)",
		"INSERT INTO kinds VALUES (410, 'Lampi', 'Pond'), (540, 'Kunta, kaupunki', 'Municipality, town')",
		"CREATE TABLE areas(code INTEGER PRIMARY KEY, fi TEXT NOT NULL, sv TEXT NOT NULL)",
		"INSERT INTO areas VALUES (49, 'Espoo', 'Esbo'), (91, 'Helsinki', 'Helsingfors'), (837, 'Tampere', 'Tammerfors')",
		"CREATE TABLE places(id INTEGER PRIMARY KEY, name TEXT NOT NULL, names TEXT NOT NULL, kind INTEGER, area INTEGER, lat REAL NOT NULL, lon REAL NOT NULL, rank INTEGER NOT NULL, elevation INTEGER)",
		`CREATE VIRTUAL TABLE places_fts USING fts5(name, names, content='places', content_rowid='id', tokenize='unicode61 remove_diacritics 2', prefix='2 3 4')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, place := range places {
		if _, err := db.Exec("INSERT INTO places VALUES (?,?,?,?,?,?,?,?,?)", place...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO places_fts(places_fts) VALUES('rebuild')"); err != nil {
		t.Fatal(err)
	}
}

func writeList(t *testing.T, root, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".svalbard"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".svalbard", "maps.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

var finnishPlaces = [][]any{
	{1, "Helsinki", "Helsingfors", 540, 91, 60.1699, 24.9384, 9, 20},
	{2, "Haukkalampi", "", 410, 49, 60.3108, 24.5017, 1, 60},
	{3, "Haukkalampi", "", 410, 837, 61.4978, 23.7610, 1, 110},
	{4, "Haukilahti", "Gäddvik", 540, 49, 60.1580, 24.7800, 3, nil},
}

func TestSearchFindsPrefixesNearestFirst(t *testing.T) {
	root := t.TempDir()
	writeIndex(t, root, "mml-places-fi.db", "1", finnishPlaces)
	writeList(t, root, `{"version":1,"layers":[],"places":[{"id":"mml-places-fi","name":"Place names (MML)","path":"maps/mml-places-fi.db"},{"id":"gone","name":"Gone","path":"maps/gone.db"},{"id":"x","name":"X","path":"../x.db"}]}`)
	indexes := Listed(root)
	if len(indexes) != 1 || indexes[0].ID != "mml-places-fi" {
		t.Fatalf("listed = %+v", indexes)
	}
	searcher := NewSearcher(root)
	defer searcher.Close()

	// Near Tampere, Tampere's pond comes first; near Espoo, Espoo's.
	for _, c := range []struct {
		near [2]float64
		area string
	}{{[2]float64{61.5, 23.76}, "Tampere"}, {[2]float64{60.3, 24.5}, "Espoo"}} {
		found, err := searcher.Search(context.Background(), indexes, "haukkal", &c.near, 10)
		if err != nil || len(found) != 2 || found[0].Area != c.area || found[0].KindEn != "Pond" || found[0].Source != "Place names (MML)" {
			t.Fatalf("near %v: %+v %v", c.near, found, err)
		}
	}
	// Other spellings are searched, and words narrow the match.
	found, _ := searcher.Search(context.Background(), indexes, "gäddv", nil, 10)
	if len(found) != 1 || found[0].Name != "Haukilahti" || found[0].Elevation != nil {
		t.Fatalf("Gäddvik = %+v", found)
	}
	found, _ = searcher.Search(context.Background(), indexes, "hauk", nil, 10)
	if len(found) != 3 || found[0].Name != "Haukilahti" {
		t.Fatalf("by rank = %+v", found)
	}
	// One letter is not searched; quotes and operators are only text.
	for _, query := range []string{"h", `"`, "NEAR(", "*"} {
		if found, err := searcher.Search(context.Background(), indexes, query, nil, 10); err != nil || len(found) != 0 {
			t.Fatalf("%q = %+v %v", query, found, err)
		}
	}
}

func TestSearchRefusesANewerIndexAndReopensAChangedOne(t *testing.T) {
	root := t.TempDir()
	writeIndex(t, root, "p.db", "2", finnishPlaces)
	writeList(t, root, `{"version":1,"layers":[],"places":[{"id":"p","name":"Places","path":"maps/p.db"}]}`)
	searcher := NewSearcher(root)
	defer searcher.Close()
	if _, err := searcher.Search(context.Background(), Listed(root), "helsinki", nil, 5); err == nil {
		t.Fatal("a newer index was read")
	}
	// The update replaces the file; the next search reads the new one.
	if err := os.Remove(filepath.Join(root, "maps", "p.db")); err != nil {
		t.Fatal(err)
	}
	writeIndex(t, root, "p.db", "1", finnishPlaces[:1])
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(root, "maps", "p.db"), later, later); err != nil {
		t.Fatal(err)
	}
	found, err := searcher.Search(context.Background(), Listed(root), "helsinki", nil, 5)
	if err != nil || len(found) != 1 {
		t.Fatalf("after update: %+v %v", found, err)
	}
}

// Along a route: OpenStreetMap points of interest within the corridor, in
// the order the route passes them; addresses and map names are not listed.
func TestAlongListsPointsOfInterestInRouteOrder(t *testing.T) {
	root := t.TempDir()
	writeIndex(t, root, "places-osm-test.db", "1", [][]any{
		{1, "Laavu", "", 410, 49, 60.2005, 24.9450, 3, nil},  // 55 m north of the route, half way
		{2, "Lähde", "", 410, 49, 60.2000, 24.9410, 2, nil},  // on the route, near its start
		{3, "Kauppa", "", 410, 49, 60.2100, 24.9450, 2, nil}, // 1.1 km away
		{4, "Katu 1", "", 410, 49, 60.2001, 24.9460, 0, nil}, // an address
	})
	writeIndex(t, root, "mml.db", "1", finnishPlaces)
	db, err := sql.Open("sqlite3", filepath.Join(root, "maps", "places-osm-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO meta VALUES ('source', 'OpenStreetMap')"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	writeList(t, root, `{"places":[{"id":"o","name":"OSM","path":"maps/places-osm-test.db"},{"id":"m","name":"MML","path":"maps/mml.db"}]}`)
	searcher := NewSearcher(root)
	defer searcher.Close()
	line := [][2]float64{{24.9400, 60.2000}, {24.9500, 60.2000}}
	found, err := searcher.Along(context.Background(), Listed(root), line, 300, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 || found[0].Name != "Lähde" || found[1].Name != "Laavu" || found[1].Off < 50 || found[1].Off > 60 || found[1].Along < 270 || found[1].Along > 290 {
		t.Fatalf("along = %+v", found)
	}
}
