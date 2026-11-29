package builder

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/downloader"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

// The mml-places family turns the National Land Survey's place-name register
// (Paikannimet, one GeoPackage of about 800 000 places) into the place index
// the drive's Maps view searches. The index schema is shared with other place
// sources, such as addresses from OpenStreetMap:
//
//	meta(key, value)            schema = 1, build_id, source, attribution
//	kinds(code, fi, en)         what a place is
//	areas(code, fi, sv)         the municipality it is in
//	places(id, name, names, kind, area, lat, lon, rank, elevation)
//	places_fts                  FTS5 over name and names, external content
//
// name is the place's majority-language spelling and names its other
// spellings, " · " separated. rank grows with the map scale a name is shown
// at, so towns and big lakes sort before ponds.
const placesSchema = 1

//go:embed mml_places_codes.json
var mmlPlacesCodes []byte

// Scale relevance (the smallest map scale a name belongs on) as a rank.
var placeRanks = map[int]int{25000: 1, 50000: 2, 100000: 3, 250000: 4, 500000: 5, 1000000: 6, 2000000: 7, 4500000: 8, 8000000: 9}

func buildMMLPlaces(root string, recipe catalog.Item, _ *catalog.Catalog, opts Options) ([]manifest.RealizedEntry, error) {
	b := recipe.Build
	if b == nil || len(b.Assets) != 1 {
		return nil, fmt.Errorf("mml-places %s: one GeoPackage asset required", recipe.ID)
	}
	ctx := builderContext(opts)
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	workdir := filepath.Join(cache, "svalbard", "build", recipe.ID)
	if err := os.MkdirAll(filepath.Join(workdir, "sources"), 0o755); err != nil {
		return nil, err
	}
	asset := b.Assets[0]
	source := filepath.Join(workdir, "sources", path.Base(asset.URL))
	if err := fetchForestRaster(ctx, asset, source); err != nil {
		return nil, fmt.Errorf("mml-places %s: %w", recipe.ID, err)
	}
	output := filepath.Join(root, catalog.TypeDirs[recipe.Type], recipe.ID+".db")
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return nil, err
	}
	staging := filepath.Join(workdir, recipe.ID+".db")
	_ = os.Remove(staging)
	buildID := asset.SHA256
	if len(buildID) > 16 {
		buildID = buildID[:16]
	}
	attribution := ""
	if recipe.License != nil {
		attribution = recipe.License.Attribution
	}
	count, err := writePlaceIndex(ctx, source, staging, buildID+"-"+strconv.Itoa(placesSchema), attribution)
	if err != nil {
		_ = os.Remove(staging)
		return nil, fmt.Errorf("mml-places %s: %w", recipe.ID, err)
	}
	slog.Info("place index written", "places", count)
	// The index reaches the drive whole: a copy beside it, then a rename.
	temp := filepath.Join(filepath.Dir(output), "."+filepath.Base(output)+".tmp")
	if err := copyFile(staging, temp); err != nil {
		_ = os.Remove(temp)
		return nil, err
	}
	if err := os.Rename(temp, output); err != nil {
		_ = os.Remove(temp)
		return nil, err
	}
	_ = os.Remove(staging)
	info, err := os.Stat(output)
	if err != nil {
		return nil, err
	}
	checksum, _ := downloader.ComputeSHA256(output)
	return []manifest.RealizedEntry{{
		ID: recipe.ID, Type: recipe.Type, Filename: filepath.Base(output),
		RelativePath: filepath.Join(catalog.TypeDirs[recipe.Type], filepath.Base(output)),
		SizeBytes:    info.Size(), ChecksumSHA256: checksum, SourceStrategy: "build",
	}}, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

type placeRow struct {
	id, kind, area, rank, elevation int
	lat, lon                        float64
	name                            string
	names                           []string
}

// writePlaceIndex reads the register's Paikannimi table and writes the index
// at output, returning the number of places.
func writePlaceIndex(ctx context.Context, gpkg, output, buildID, attribution string) (int, error) {
	var codes struct {
		Kinds map[string][2]string `json:"kinds"`
		Areas map[string][2]string `json:"areas"`
	}
	if err := json.Unmarshal(mmlPlacesCodes, &codes); err != nil {
		return 0, err
	}
	in, err := sql.Open("sqlite3", (&url.URL{Scheme: "file", Path: filepath.ToSlash(gpkg), RawQuery: "mode=ro"}).String())
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := sql.Open("sqlite3", output)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	out.SetMaxOpenConns(1)
	for _, statement := range []string{
		"PRAGMA journal_mode=OFF", "PRAGMA synchronous=OFF", "PRAGMA page_size=4096",
		"CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)",
		"CREATE TABLE kinds(code INTEGER PRIMARY KEY, fi TEXT NOT NULL, en TEXT NOT NULL)",
		"CREATE TABLE areas(code INTEGER PRIMARY KEY, fi TEXT NOT NULL, sv TEXT NOT NULL)",
		"CREATE TABLE places(id INTEGER PRIMARY KEY, name TEXT NOT NULL, names TEXT NOT NULL, kind INTEGER, area INTEGER, lat REAL NOT NULL, lon REAL NOT NULL, rank INTEGER NOT NULL, elevation INTEGER)",
		`CREATE VIRTUAL TABLE places_fts USING fts5(name, names, content='places', content_rowid='id', tokenize='unicode61 remove_diacritics 2', prefix='2 3 4')`,
	} {
		if _, err := out.ExecContext(ctx, statement); err != nil {
			return 0, fmt.Errorf("%s: %w", statement, err)
		}
	}
	tx, err := out.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for key, value := range map[string]string{"schema": strconv.Itoa(placesSchema), "build_id": buildID, "source": "Maanmittauslaitos Paikannimet", "attribution": attribution} {
		if _, err := tx.ExecContext(ctx, "INSERT INTO meta VALUES (?, ?)", key, value); err != nil {
			return 0, err
		}
	}
	for code, names := range codes.Kinds {
		n, _ := strconv.Atoi(code)
		if _, err := tx.ExecContext(ctx, "INSERT INTO kinds VALUES (?, ?, ?)", n, names[0], names[1]); err != nil {
			return 0, err
		}
	}
	for code, names := range codes.Areas {
		n, _ := strconv.Atoi(code)
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO areas VALUES (?, ?, ?)", n, names[0], names[1]); err != nil {
			return 0, err
		}
	}
	// One row per spelling; the majority-language spelling of each place
	// comes first and names it.
	rows, err := in.QueryContext(ctx, `SELECT paikkaID, geom, kirjoitusasu, paikkatyyppiKoodi, kuntaKoodi, mittakaavarelevanssiKoodi, paikkaKorkeus
		FROM Paikannimi ORDER BY paikkaID, kieliEnemmistoKoodi, kieliKoodi <> 'fin', kieliVirallisuusKoodi`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	insert, err := tx.PrepareContext(ctx, "INSERT INTO places VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	count := 0
	var current *placeRow
	flush := func() error {
		if current == nil {
			return nil
		}
		count++
		var elevation any
		if current.elevation > -1000 {
			elevation = current.elevation
		}
		_, err := insert.ExecContext(ctx, current.id, current.name, strings.Join(current.names, " · "), current.kind, current.area,
			math.Round(current.lat*1e6)/1e6, math.Round(current.lon*1e6)/1e6, current.rank, elevation)
		return err
	}
	for rows.Next() {
		var (
			id                    int
			geom                  []byte
			spelling              string
			kind, area, relevance sql.NullInt64
			elevation             sql.NullInt64
		)
		if err := rows.Scan(&id, &geom, &spelling, &kind, &area, &relevance, &elevation); err != nil {
			return 0, err
		}
		if current != nil && current.id == id {
			if spelling != current.name && !contains(current.names, spelling) {
				current.names = append(current.names, spelling)
			}
			continue
		}
		if err := flush(); err != nil {
			return 0, err
		}
		easting, northing, err := gpkgPoint(geom)
		if err != nil {
			current = nil
			continue
		}
		lon, lat := tm35Inverse(easting, northing)
		current = &placeRow{id: id, name: spelling, kind: int(kind.Int64), area: int(area.Int64), rank: placeRanks[int(relevance.Int64)],
			lat: lat, lon: lon, elevation: -1000}
		if elevation.Valid {
			current.elevation = int(elevation.Int64)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := flush(); err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, errors.New("the register holds no places")
	}
	for _, statement := range []string{
		"INSERT INTO places_fts(places_fts) VALUES('rebuild')",
		"INSERT INTO places_fts(places_fts) VALUES('optimize')",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if _, err := out.ExecContext(ctx, "VACUUM"); err != nil {
		return 0, err
	}
	return count, nil
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// gpkgPoint reads a GeoPackage point: the GP header with its optional
// envelope, then a WKB point.
func gpkgPoint(blob []byte) (float64, float64, error) {
	if len(blob) < 8 || blob[0] != 'G' || blob[1] != 'P' {
		return 0, 0, errors.New("not a GeoPackage geometry")
	}
	flags := blob[3]
	envelope := map[byte]int{0: 0, 1: 32, 2: 48, 3: 48, 4: 64}[(flags>>1)&7]
	wkb := blob[8+envelope:]
	if len(wkb) < 21 {
		return 0, 0, errors.New("short point")
	}
	var order binary.ByteOrder = binary.BigEndian
	if wkb[0] == 1 {
		order = binary.LittleEndian
	}
	if order.Uint32(wkb[1:5])&0xffff != 1 {
		return 0, 0, errors.New("not a point")
	}
	return math.Float64frombits(order.Uint64(wkb[5:13])), math.Float64frombits(order.Uint64(wkb[13:21])), nil
}

// tm35Inverse turns ETRS-TM35FIN metres into WGS84 degrees with the Krüger
// series of JHS 154, within a millimetre in Finland.
func tm35Inverse(easting, northing float64) (lon, lat float64) {
	const a, f, k0, e0 = 6378137.0, 1 / 298.257222101, 0.9996, 500000.0
	n := f / (2 - f)
	e := math.Sqrt(f * (2 - f))
	a1 := a / (1 + n) * (1 + n*n/4 + n*n*n*n/64)
	h := []float64{n/2 - 2*n*n/3 + 37*n*n*n/96 - n*n*n*n/360, n*n/48 + n*n*n/15 - 437*n*n*n*n/1440, 17*n*n*n/480 - 37*n*n*n*n/840, 4397 * n * n * n * n / 161280}
	zeta, eta := northing/(a1*k0), (easting-e0)/(a1*k0)
	zeta1, eta1 := zeta, eta
	for i, hi := range h {
		k := float64(2 * (i + 1))
		zeta1 -= hi * math.Sin(k*zeta) * math.Cosh(k*eta)
		eta1 -= hi * math.Cos(k*zeta) * math.Sinh(k*eta)
	}
	beta := math.Asin(math.Sin(zeta1) / math.Cosh(eta1))
	l := math.Asin(math.Tanh(eta1) / math.Cos(beta))
	q := math.Asinh(math.Tan(beta))
	q1 := q
	for i := 0; i < 6; i++ {
		q1 = q + e*math.Atanh(e*math.Tanh(q1))
	}
	return l*180/math.Pi + 27, math.Atan(math.Sinh(q1)) * 180 / math.Pi
}
