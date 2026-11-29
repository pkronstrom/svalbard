// Package places searches the drive's place-name indexes: SQLite files the
// host builds (schema 1: places, kinds, areas and an FTS5 table over the
// names), listed in .svalbard/maps.json.
package places

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/pkronstrom/svalbard/drive/internal/sqlitefts"
)

// Schema is the newest index layout this runtime reads.
const Schema = 1

// Index is one place-search file the host listed.
type Index struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Place is one search result.
type Place struct {
	Name      string  `json:"name"`
	Names     string  `json:"names,omitempty"`
	Kind      string  `json:"kind,omitempty"`
	KindEn    string  `json:"kindEn,omitempty"`
	Area      string  `json:"area,omitempty"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Rank      int     `json:"rank"`
	Elevation *int    `json:"elevation,omitempty"`
	Source    string  `json:"source"`
	exact     bool
	distance  float64
}

// Listed reads the place indexes in root's .svalbard/maps.json whose files
// are present: each a file directly under maps/.
func Listed(root string) []Index {
	data, err := os.ReadFile(filepath.Join(root, ".svalbard", "maps.json"))
	if err != nil || len(data) > 4<<20 {
		return nil
	}
	var list struct {
		Places []Index `json:"places"`
	}
	if json.Unmarshal(data, &list) != nil {
		return nil
	}
	var present []Index
	for _, index := range list.Places {
		dir, file := path.Split(index.Path)
		if dir != "maps/" || file == "" || strings.HasPrefix(file, ".") || !filepath.IsLocal(file) {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, "maps", file)); err == nil && info.Mode().IsRegular() {
			present = append(present, index)
		}
	}
	return present
}

// Searcher keeps the indexes open between searches and reopens one whose
// file changed, so an update or removal takes effect without a restart.
type Searcher struct {
	root string
	mu   sync.Mutex
	open map[string]*openIndex
}

type openIndex struct {
	db      *sql.DB
	size    int64
	modTime time.Time
}

func NewSearcher(root string) *Searcher {
	return &Searcher{root: root, open: map[string]*openIndex{}}
}

func (s *Searcher) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, index := range s.open {
		index.db.Close()
		delete(s.open, key)
	}
}

func (s *Searcher) database(index Index) (*sql.DB, error) {
	file := filepath.Join(s.root, "maps", path.Base(index.Path))
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.open[file]; current != nil {
		if current.size == info.Size() && current.modTime.Equal(info.ModTime()) {
			return current.db, nil
		}
		current.db.Close()
		delete(s.open, file)
	}
	db, err := sql.Open("sqlite3", sqlitefts.ReadOnlyDSN(file))
	if err != nil {
		return nil, err
	}
	var schema string
	if err := db.QueryRow("SELECT value FROM meta WHERE key = 'schema'").Scan(&schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s is not a place index", index.Name)
	}
	if schema != fmt.Sprint(Schema) {
		db.Close()
		return nil, fmt.Errorf("%s was built by a newer Svalbard; update Svalbard on this drive to search it", index.Name)
	}
	s.open[file] = &openIndex{db: db, size: info.Size(), modTime: info.ModTime()}
	return db, nil
}

// matchQuery turns typed words into an FTS5 query: every word, each as a
// prefix. It returns "" when nothing searchable is left.
func matchQuery(query string) string {
	var terms []string
	for _, word := range strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if len([]rune(word)) >= 2 || len(terms) > 0 {
			terms = append(terms, `"`+strings.ReplaceAll(word, `"`, `""`)+`"*`)
		}
	}
	return strings.Join(terms, " ")
}

// Search finds places whose names start with the typed words, exact names
// first, then by rank and by distance from near when given.
func (s *Searcher) Search(ctx context.Context, indexes []Index, query string, near *[2]float64, limit int) ([]Place, error) {
	match := matchQuery(query)
	if match == "" {
		return []Place{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var results []Place
	var problems []error
	for _, index := range indexes {
		db, err := s.database(index)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		rows, err := db.QueryContext(ctx, `SELECT p.name, p.names, coalesce(k.fi, ''), coalesce(k.en, ''), coalesce(a.fi, ''), p.lat, p.lon, p.rank, p.elevation
			FROM places_fts f JOIN places p ON p.id = f.rowid
			LEFT JOIN kinds k ON k.code = p.kind LEFT JOIN areas a ON a.code = p.area
			WHERE places_fts MATCH ? ORDER BY p.rank DESC LIMIT 2000`, match)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		folded := strings.ToLower(strings.TrimSpace(query))
		for rows.Next() {
			var place Place
			var elevation sql.NullInt64
			if err := rows.Scan(&place.Name, &place.Names, &place.Kind, &place.KindEn, &place.Area, &place.Lat, &place.Lon, &place.Rank, &elevation); err != nil {
				rows.Close()
				return nil, err
			}
			if elevation.Valid {
				value := int(elevation.Int64)
				place.Elevation = &value
			}
			place.Source = index.Name
			place.exact = strings.ToLower(place.Name) == folded
			if near != nil {
				dLat, dLon := place.Lat-near[0], (place.Lon-near[1])*math.Cos(near[0]*math.Pi/180)
				place.distance = dLat*dLat + dLon*dLon
			}
			results = append(results, place)
		}
		rows.Close()
	}
	if len(results) == 0 && len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	// Exact names first, then by score: the name's rank (the map scale it
	// belongs on) less a penalty that grows with distance, so a pond nearby
	// comes before a pond of the same name across the country, but a town
	// still comes before a pond.
	score := func(p Place) float64 {
		km := math.Sqrt(p.distance) * 111
		return float64(p.Rank) - 1.5*math.Log10(1+km/5)
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].exact != results[j].exact {
			return results[i].exact
		}
		return score(results[i]) > score(results[j])
	})
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

// Nearby is a point of interest beside a route: Off metres from it, Along
// metres from its start.
type Nearby struct {
	Place
	Off   float64 `json:"off"`
	Along float64 `json:"along"`
}

// Along lists the points of interest (OpenStreetMap shelters, water, huts,
// shops and the like; not addresses or map names) within corridor metres of
// line, a route's [longitude, latitude] points, in the order the route
// passes them.
func (s *Searcher) Along(ctx context.Context, indexes []Index, line [][2]float64, corridor float64, limit int) ([]Nearby, error) {
	if len(line) < 2 {
		return []Nearby{}, nil
	}
	south, north, west, east := 90.0, -90.0, 180.0, -180.0
	for _, p := range line {
		west, east = math.Min(west, p[0]), math.Max(east, p[0])
		south, north = math.Min(south, p[1]), math.Max(north, p[1])
	}
	pad := corridor / 111000
	padLon := pad / math.Cos((south+north)/2*math.Pi/180)
	var found []Nearby
	for _, index := range indexes {
		db, err := s.database(index)
		if err != nil {
			continue
		}
		var source string
		if db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'source'").Scan(&source); source != "OpenStreetMap" {
			continue
		}
		rows, err := db.QueryContext(ctx, `SELECT p.name, coalesce(k.fi, ''), coalesce(k.en, ''), p.lat, p.lon, p.rank
			FROM places p LEFT JOIN kinds k ON k.code = p.kind
			WHERE p.rank >= 1 AND p.lat BETWEEN ? AND ? AND p.lon BETWEEN ? AND ?`, south-pad, north+pad, west-padLon, east+padLon)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var n Nearby
			if err := rows.Scan(&n.Name, &n.Kind, &n.KindEn, &n.Lat, &n.Lon, &n.Rank); err != nil {
				rows.Close()
				return nil, err
			}
			n.Source = index.Name
			n.Off, n.Along = offRoute(line, n.Lat, n.Lon)
			if n.Off <= corridor {
				found = append(found, n)
			}
		}
		rows.Close()
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Along < found[j].Along })
	if limit > 0 && len(found) > limit {
		found = found[:limit]
	}
	if found == nil {
		found = []Nearby{}
	}
	return found, nil
}

// offRoute is how far a point lies from a line and how far along the line
// its nearest point is, in metres, on a local flat projection.
func offRoute(line [][2]float64, lat, lon float64) (off, along float64) {
	k := math.Cos(lat * math.Pi / 180)
	const metres = 111320.0
	off = math.Inf(1)
	walked := 0.0
	for i := 1; i < len(line); i++ {
		ax, ay := line[i-1][0]*k*metres, line[i-1][1]*metres
		bx, by := line[i][0]*k*metres, line[i][1]*metres
		px, py := lon*k*metres, lat*metres
		dx, dy := bx-ax, by-ay
		length := math.Hypot(dx, dy)
		t := 0.0
		if length > 0 {
			t = math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/(length*length)))
		}
		if d := math.Hypot(px-(ax+t*dx), py-(ay+t*dy)); d < off {
			off, along = d, walked+t*length
		}
		walked += length
	}
	return math.Round(off), math.Round(along)
}
