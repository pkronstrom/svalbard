package builder

import (
	"context"
	"database/sql"
	"encoding/binary"
	"math"
	"path/filepath"
	"testing"
)

// gpkgBlob is a GeoPackage point as the register stores it: the GP header
// without an envelope, then a little-endian WKB point.
func gpkgBlob(x, y float64) []byte {
	blob := []byte{'G', 'P', 0, 1, 0, 0, 0, 0, 1, 1, 0, 0, 0}
	blob = binary.LittleEndian.AppendUint64(blob, math.Float64bits(x))
	return binary.LittleEndian.AppendUint64(blob, math.Float64bits(y))
}

func TestWritePlaceIndexGroupsSpellingsAndRanksByScale(t *testing.T) {
	dir := t.TempDir()
	gpkg := filepath.Join(dir, "Paikannimet.gpkg")
	db, err := sql.Open("sqlite3", gpkg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE Paikannimi (fid INTEGER PRIMARY KEY, geom BLOB, paikkaID INTEGER, kirjoitusasu TEXT, kieliKoodi TEXT,
		kieliEnemmistoKoodi INTEGER, kieliVirallisuusKoodi INTEGER, paikkatyyppiKoodi INTEGER, kuntaKoodi INTEGER, mittakaavarelevanssiKoodi INTEGER, paikkaKorkeus INTEGER)`); err != nil {
		t.Fatal(err)
	}
	// Helsinki in Finnish and Swedish, a pond in Espoo, and a fell.
	rows := [][]any{
		{gpkgBlob(385611.317, 6672118.380), 1, "Helsingfors", "swe", 2, 1, 540, 91, 8000000, 20},
		{gpkgBlob(385611.317, 6672118.380), 1, "Helsinki", "fin", 1, 1, 540, 91, 8000000, 20},
		{gpkgBlob(373987, 6690118), 2, "Haukkalampi", "fin", 1, 1, 410, 49, 25000, 60},
		{gpkgBlob(500000, 7208454.582), 3, "Äkäslompolo", "fin", 1, 1, 540, 273, 250000, nil},
	}
	for _, row := range rows {
		if _, err := db.Exec("INSERT INTO Paikannimi (geom, paikkaID, kirjoitusasu, kieliKoodi, kieliEnemmistoKoodi, kieliVirallisuusKoodi, paikkatyyppiKoodi, kuntaKoodi, mittakaavarelevanssiKoodi, paikkaKorkeus) VALUES (?,?,?,?,?,?,?,?,?,?)", row...); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	output := filepath.Join(dir, "places.db")
	count, err := writePlaceIndex(context.Background(), gpkg, output, "test-1", "NLS")
	if err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
	index, err := sql.Open("sqlite3", output)
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	var name, names, kind, area string
	var lat, lon float64
	var rank int
	if err := index.QueryRow(`SELECT p.name, p.names, k.en, a.fi, p.lat, p.lon, p.rank FROM places_fts f JOIN places p ON p.id = f.rowid
		JOIN kinds k ON k.code = p.kind JOIN areas a ON a.code = p.area WHERE places_fts MATCH '"helsingf"*'`).Scan(&name, &names, &kind, &area, &lat, &lon, &rank); err != nil {
		t.Fatal(err)
	}
	if name != "Helsinki" || names != "Helsingfors" || area != "Helsinki" || rank != 9 || math.Abs(lat-60.1699) > 1e-5 || math.Abs(lon-24.9384) > 1e-5 {
		t.Fatalf("Helsinki = %q %q %q %q %f %f %d", name, names, kind, area, lat, lon, rank)
	}
	// Diacritics fold, so a keyboard without ä still finds Äkäslompolo.
	var found string
	if err := index.QueryRow(`SELECT p.name FROM places_fts f JOIN places p ON p.id = f.rowid WHERE places_fts MATCH '"akaslo"*'`).Scan(&found); err != nil || found != "Äkäslompolo" {
		t.Fatalf("folded search = %q %v", found, err)
	}
	var schema string
	if err := index.QueryRow("SELECT value FROM meta WHERE key = 'schema'").Scan(&schema); err != nil || schema != "1" {
		t.Fatalf("schema = %q %v", schema, err)
	}
}

func TestTM35InverseMatchesGDAL(t *testing.T) {
	// Reference points from gdaltransform EPSG:4326 → EPSG:3067.
	for _, c := range []struct{ e, n, lon, lat float64 }{
		{385611.316684942, 6672118.38020209, 24.9384, 60.1699},
		{241042.564216005, 7673673.74248044, 20.5, 69.05},
		{586368.095240428, 6770525.89135014, 28.6, 61.06},
	} {
		lon, lat := tm35Inverse(c.e, c.n)
		if math.Abs(lon-c.lon) > 1e-8 || math.Abs(lat-c.lat) > 1e-8 {
			t.Errorf("tm35Inverse(%f, %f) = %f, %f; want %f, %f", c.e, c.n, lon, lat, c.lon, c.lat)
		}
	}
}
