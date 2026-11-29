package frontpage

import (
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pkronstrom/svalbard/drive/internal/config"
)

func writeMapDrive(t *testing.T, root string) {
	t.Helper()
	for name := range mapVendorFiles {
		writeFile(t, root, "apps/maplibre-vendor/vendor/"+name, "// "+name)
	}
	writeFile(t, root, "maps/water.pmtiles", "PMTiles\x03 water tiles")
	writeFile(t, root, ".svalbard/maps.json", `{"version":1,"layers":[
		{"id":"water","name":"Water posts","category":"water","path":"maps/water.pmtiles","description":"Public water posts.","style":{"points":{"circle-color":"#1f78b4"}}},
		{"id":"gone","name":"Removed","path":"maps/gone.pmtiles"},
		{"id":"escape","name":"Escape","path":"../manifest.yaml"},
		{"id":"nested","name":"Nested","path":"maps/sub/x.pmtiles"}
	]}`)
}

func TestMapLayersListsInstalledLayersWithTheirTileAddress(t *testing.T) {
	root := t.TempDir()
	writeMapDrive(t, root)
	reply := readMapLayers(root)
	if reply.Problem != "" || !reply.Vendor {
		t.Fatalf("reply = %+v", reply)
	}
	if len(reply.Layers) != 1 || reply.Layers[0].ID != "water" || reply.Layers[0].URL != "/map-tiles/water.pmtiles" ||
		reply.Layers[0].Style["points"]["circle-color"] != "#1f78b4" || reply.Layers[0].Description != "Public water posts." {
		t.Fatalf("layers = %+v", reply.Layers)
	}
	// A listed file that is not there is named; paths outside maps/ are dropped.
	if !slices.Equal(reply.Missing, []string{"gone"}) {
		t.Fatalf("missing = %v", reply.Missing)
	}
}

func TestMapLayersSayWhatIsWrong(t *testing.T) {
	cases := map[string]func(root string){
		"no layer list":  func(root string) {},
		"newer Svalbard": func(root string) { writeFile(t, root, ".svalbard/maps.json", `{"version":99,"layers":[]}`) },
		"damaged":        func(root string) { writeFile(t, root, ".svalbard/maps.json", `{"version":`) },
		"library":        func(root string) { writeFile(t, root, ".svalbard/maps.json", `{"version":1,"layers":[]}`) },
	}
	want := map[string]string{"no layer list": "no map layer list", "newer Svalbard": "newer Svalbard", "damaged": "damaged", "library": "maplibre-vendor"}
	for name, setup := range cases {
		root := t.TempDir()
		setup(root)
		if reply := readMapLayers(root); !strings.Contains(reply.Problem, want[name]) || reply.Layers == nil {
			t.Errorf("%s: %+v", name, reply)
		}
	}
}

func mapServer(t *testing.T, root string) *httptest.Server {
	t.Helper()
	d := &dashboard{root: root, ui: fstest.MapFS{"index.html": {Data: []byte("atlas")}}}
	server := httptest.NewServer(d.handler("placeholder"))
	t.Cleanup(server.Close)
	return server
}

func get(t *testing.T, server *httptest.Server, path string, header map[string]string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest("GET", server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "placeholder"
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body), res.Header
}

func TestMapTilesServeByteRangesFromMapsOnly(t *testing.T) {
	root := t.TempDir()
	writeMapDrive(t, root)
	writeFile(t, root, "maps/.hidden.pmtiles", "secret")
	writeFile(t, root, "maps/notes.txt", "notes")
	writeFile(t, root, "zim/other.pmtiles", "elsewhere")
	server := mapServer(t, root)

	code, body, header := get(t, server, "/map-tiles/water.pmtiles", map[string]string{"Range": "bytes=0-6"})
	if code != http.StatusPartialContent || body != "PMTiles" || header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("range read = %d %q %v", code, body, header)
	}
	for _, path := range []string{"/map-tiles/.hidden.pmtiles", "/map-tiles/notes.txt", "/map-tiles/..%2Fzim%2Fother.pmtiles",
		"/map-tiles/%2e%2e%2fmanifest.yaml", "/map-tiles/missing.pmtiles", "/map-vendor/other.js", "/map-vendor/..%2F..%2F..%2Fmanifest.yaml"} {
		if code, body, _ := get(t, server, path, nil); code == http.StatusOK || strings.Contains(body, "elsewhere") || strings.Contains(body, "secret") {
			t.Errorf("%s = %d %q", path, code, body)
		}
	}
	code, body, header = get(t, server, "/map-vendor/maplibre-gl.js", nil)
	if code != http.StatusOK || body != "// maplibre-gl.js" || !strings.HasPrefix(header.Get("Content-Type"), "text/javascript") {
		t.Fatalf("vendor = %d %q %v", code, body, header)
	}
	// MapLibre starts its workers from blob: URLs and decodes images from data: and blob:.
	if csp := header.Get("Content-Security-Policy"); !strings.Contains(csp, "worker-src 'self' blob:") || !strings.Contains(csp, "img-src 'self' data: blob:") {
		t.Fatalf("csp = %q", csp)
	}
	if !strings.HasPrefix(mime.TypeByExtension(".pbf"), "application/x-protobuf") {
		t.Fatal("glyph ranges need a known type: the atlas's zip cannot seek to sniff one")
	}
	if code, body, _ := get(t, server, "/api/maps", nil); code != http.StatusOK || !strings.Contains(body, `"url":"/map-tiles/water.pmtiles"`) {
		t.Fatalf("/api/maps = %d %s", code, body)
	}
}

func TestMapEntriesOpenTheMapsView(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "maps/water.pmtiles", "tiles")
	cfg := config.RuntimeConfig{Groups: []config.MenuGroup{{ID: "maps", Label: "Maps", Items: []config.MenuItem{
		{ID: "water", Label: "Water posts", Action: config.BuiltinAction("maps", nil)},
	}}}}
	inv, specs := buildInventory(root, cfg)
	water := findEntry(t, inv, "water")
	if !inv.HasMaps || water.Kind != "map" || water.View != viewMap || water.Service != "" ||
		!slices.Equal(actionKinds(water), []string{"map:Open in Maps"}) || water.Bytes != 5 {
		t.Fatalf("water = %+v hasMaps=%v", water, inv.HasMaps)
	}
	for _, spec := range specs {
		if spec.name == "maps" {
			t.Fatal("maps no longer start a server")
		}
	}
	// An atlas page from before the Maps view says how to get it.
	withoutMapsView(&inv)
	water = findEntry(t, inv, "water")
	if inv.HasMaps || len(water.Actions) != 0 || !strings.Contains(water.Summary, "svalbard update web-launcher") {
		t.Fatalf("old page: %+v", water)
	}
}
