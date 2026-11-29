package frontpage

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/drive/internal/places"
	"github.com/pkronstrom/svalbard/drive/internal/routing"
	"github.com/pkronstrom/svalbard/lib/routegraph"
)

// The Maps view draws the layers the host lists in .svalbard/maps.json, with
// MapLibre from the maplibre-vendor bundle, and reads tiles from maps/.
const (
	mapTilesPrefix  = "/map-tiles/"
	mapVendorPrefix = "/map-vendor/"
	// mapsManifestVersion is the newest layer list this runtime reads.
	mapsManifestVersion = 1
	maxMapsManifest     = 4 << 20
)

// Label glyphs are served from the atlas's zip, whose entries cannot seek, so
// their type must be known rather than sniffed from the content.
func init() {
	_ = mime.AddExtensionType(".pbf", "application/x-protobuf")
}

var mapVendorFiles = map[string]string{
	"maplibre-gl.js":  "text/javascript; charset=utf-8",
	"maplibre-gl.css": "text/css; charset=utf-8",
	"pmtiles.js":      "text/javascript; charset=utf-8",
}

type mapLayer struct {
	ID          string                    `json:"id"`
	Name        string                    `json:"name"`
	Category    string                    `json:"category,omitempty"`
	Description string                    `json:"description,omitempty"`
	SizeBytes   int64                     `json:"size_bytes,omitempty"`
	Path        string                    `json:"path"`
	SourceLayer string                    `json:"source_layer,omitempty"`
	Style       map[string]map[string]any `json:"style,omitempty"`
	Attribution string                    `json:"attribution,omitempty"`
	LicenseURL  string                    `json:"license_url,omitempty"`
	// URL is where the page reads the layer's tiles.
	URL string `json:"url"`
}

// mapsReply tells the Maps view what it can draw. Problem, when set, says in
// a sentence what the person should do instead.
type mapsReply struct {
	Layers  []mapLayer `json:"layers"`
	Missing []string   `json:"missing,omitempty"`
	Vendor  bool       `json:"vendor"`
	Problem string     `json:"problem,omitempty"`
}

func (d *dashboard) mapLayers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, readMapLayers(d.root))
}

func readMapLayers(root string) mapsReply {
	reply := mapsReply{Layers: []mapLayer{}, Vendor: true}
	for name := range mapVendorFiles {
		if info, err := os.Stat(filepath.Join(root, "apps", "maplibre-vendor", "vendor", name)); err != nil || !info.Mode().IsRegular() {
			reply.Vendor = false
		}
	}
	data, err := readLimited(filepath.Join(root, ".svalbard", "maps.json"), maxMapsManifest)
	if errors.Is(err, fs.ErrNotExist) {
		reply.Problem = "This drive has no map layer list. Apply it with an updated Svalbard host."
		return reply
	}
	if err != nil {
		reply.Problem = "The map layer list cannot be read: " + err.Error()
		return reply
	}
	var list struct {
		Version int        `json:"version"`
		Layers  []mapLayer `json:"layers"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		reply.Problem = "The map layer list is damaged. Apply the drive again with the Svalbard host."
		return reply
	}
	if list.Version < 1 || list.Version > mapsManifestVersion {
		reply.Problem = "These maps were listed by a newer Svalbard. Update Svalbard on this drive to view them."
		return reply
	}
	if !reply.Vendor {
		reply.Problem = "The map library is missing. Add maplibre-vendor with the Svalbard host."
	}
	for _, layer := range list.Layers {
		file, ok := mapTileFile(layer.Path)
		if !ok || layer.ID == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, "maps", file)); err != nil || !info.Mode().IsRegular() {
			reply.Missing = append(reply.Missing, layer.ID)
			continue
		}
		if layer.Name == "" {
			layer.Name = layer.ID
		}
		layer.URL = mapTilesPrefix + file
		reply.Layers = append(reply.Layers, layer)
	}
	return reply
}

// mapTileFile accepts maps/<name>.pmtiles and returns the file name.
func mapTileFile(rel string) (string, bool) {
	dir, file := path.Split(rel)
	if dir != "maps/" || !validTileName(file) {
		return "", false
	}
	return file, true
}

func validTileName(file string) bool {
	return strings.HasSuffix(file, ".pmtiles") && len(file) > len(".pmtiles") &&
		!strings.HasPrefix(file, ".") && filepath.IsLocal(file) && !strings.ContainsAny(file, `/\`)
}

// serveMapTiles serves a tile archive directly under maps/, with byte ranges.
func (d *dashboard) serveMapTiles(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !validTileName(name) {
		http.NotFound(w, r)
		return
	}
	d.serveConfined(w, r, filepath.Join(d.root, "maps"), name, "application/octet-stream")
}

// serveMapVendor serves MapLibre and PMTiles from the maplibre-vendor bundle.
func (d *dashboard) serveMapVendor(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	kind, ok := mapVendorFiles[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	d.serveConfined(w, r, filepath.Join(d.root, "apps", "maplibre-vendor", "vendor"), name, kind)
}

func (d *dashboard) serveConfined(w http.ResponseWriter, r *http.Request, dir, name, kind string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// withoutMapsView is for an atlas page older than the Maps view: its map
// entries say how to get it instead of offering an action the page lacks.
func withoutMapsView(inv *inventory) {
	inv.HasMaps = false
	for g := range inv.Groups {
		for i := range inv.Groups[g].Items {
			item := &inv.Groups[g].Items[i]
			if item.Kind == "map" {
				// The page shows an entry's summary in its list and on its page.
				item.Actions = nil
				item.Summary = "Update web-launcher to open maps: svalbard update web-launcher"
			}
		}
	}
}

// readLimited reads a file the host wrote, refusing one over limit bytes.
func readLimited(name string, limit int64) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("too large")
	}
	return data, err
}

// searchPlaces answers the Maps view's search box from the drive's place
// indexes. Without one it says which recipe adds them.
func (d *dashboard) searchPlaces(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	if len(q) > 200 {
		http.Error(w, "Search for a shorter name.", http.StatusBadRequest)
		return
	}
	indexes := places.Listed(d.root)
	reply := struct {
		Places  []places.Place `json:"places"`
		Problem string         `json:"problem,omitempty"`
	}{Places: []places.Place{}}
	if len(indexes) == 0 {
		reply.Problem = "No place names on this drive. Add place search with the Svalbard host: svalbard add mml-places-fi"
		writeJSON(w, reply)
		return
	}
	var near *[2]float64
	if lat, lon, ok := strings.Cut(query.Get("near"), ","); ok {
		a, errA := strconv.ParseFloat(lat, 64)
		b, errB := strconv.ParseFloat(lon, 64)
		if errA == nil && errB == nil && math.Abs(a) <= 90 && math.Abs(b) <= 180 {
			near = &[2]float64{a, b}
		}
	}
	d.placesOnce.Do(func() { d.places = places.NewSearcher(d.root) })
	found, err := d.places.Search(r.Context(), indexes, q, near, 20)
	if err != nil {
		reply.Problem = err.Error()
	} else {
		reply.Places = found
	}
	writeJSON(w, reply)
}

// route answers the Maps view's route tab: {profile, points: [[lat, lon]…]}.
// A route that cannot be found is a 422 whose error says why.
func (d *dashboard) route(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Profile string       `json:"profile"`
		Points  [][2]float64 `json:"points"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	points := make([]routegraph.Point, 0, len(input.Points))
	for _, p := range input.Points {
		if math.Abs(p[0]) > 90 || math.Abs(p[1]) > 180 {
			http.Error(w, "A point is not on the map.", http.StatusBadRequest)
			return
		}
		points = append(points, routegraph.Point{Lat: p[0], Lon: p[1]})
	}
	d.routingOnce.Do(func() { d.routing = routing.NewService(d.root) })
	result, err := d.routing.Route(input.Profile, points)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		message := err.Error()
		_ = json.NewEncoder(w).Encode(map[string]string{"error": strings.ToUpper(message[:1]) + message[1:] + "."})
		return
	}
	// What is along the way: shelters, water, huts and shops beside it.
	corridor := 300.0
	if input.Profile == "car" {
		corridor = 500
	}
	d.placesOnce.Do(func() { d.places = places.NewSearcher(d.root) })
	nearby, _ := d.places.Along(r.Context(), places.Listed(d.root), result.Geometry, corridor, 40)
	writeJSON(w, struct {
		*routing.Result
		Nearby []places.Nearby `json:"nearby"`
	}{result, nearby})
}
