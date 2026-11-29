package frontpage

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func collectionServer(t *testing.T) (string, *httptest.Server) {
	t.Helper()
	root := t.TempDir()
	d := &dashboard{root: root, ui: fstest.MapFS{"index.html": {Data: []byte("atlas")}}}
	server := httptest.NewServer(d.handler("atlas.test"))
	t.Cleanup(server.Close)
	return root, server
}

func call(t *testing.T, server *httptest.Server, method, path string, body any) (int, map[string]any, string) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = strings.NewReader(string(data))
	}
	req, _ := http.NewRequest(method, server.URL+path, reader)
	req.Host = "atlas.test"
	if method == "POST" {
		req.Header.Set("Origin", "http://atlas.test")
		req.Header.Set("X-Svalbard-Request", "1")
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return res.StatusCode, decoded, string(raw)
}

const trip = `{"type":"FeatureCollection","note":"kept","features":[{"type":"Feature","id":"a","geometry":{"type":"Point","coordinates":[24.5,60.3]},"properties":{"name":"Camp","kind":"pin","qgis_style":7}}]}`

func TestCollectionsSaveOnlyOverTheVersionTheyStartedFrom(t *testing.T) {
	root, server := collectionServer(t)
	code, saved, raw := call(t, server, "POST", "/api/maps/collections/Nuuksio%20trip", map[string]any{"version": "", "collection": json.RawMessage(trip)})
	if code != 200 || saved["version"] == "" {
		t.Fatalf("create = %d %s", code, raw)
	}
	version := saved["version"].(string)
	file := filepath.Join(root, "workspace", "maps", "Nuuksio trip.geojson")
	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(data), `"qgis_style": 7`) || !strings.Contains(string(data), `"note": "kept"`) {
		t.Fatalf("file = %s %v", data, err)
	}
	// Creating a name that exists is a stale save too.
	if code, _, _ := call(t, server, "POST", "/api/maps/collections/Nuuksio%20trip", map[string]any{"version": "", "collection": json.RawMessage(trip)}); code != http.StatusConflict {
		t.Fatalf("second create = %d", code)
	}
	code, read, _ := call(t, server, "GET", "/api/maps/collections/Nuuksio%20trip", nil)
	if code != 200 || read["version"] != version {
		t.Fatalf("read = %d %v", code, read)
	}
	// Another tool edits the file; a save from the old version is refused.
	if err := os.WriteFile(file, []byte(strings.Replace(trip, "Camp", "Camp (edited)", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	code, conflict, _ := call(t, server, "POST", "/api/maps/collections/Nuuksio%20trip", map[string]any{"version": version, "collection": json.RawMessage(trip)})
	if code != http.StatusConflict || !strings.Contains(conflict["error"].(string), "changed elsewhere") || conflict["version"] == version {
		t.Fatalf("stale save = %d %v", code, conflict)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "Camp (edited)") {
		t.Fatal("the other tool's edit was overwritten")
	}

	code, list, raw := call(t, server, "GET", "/api/maps/collections", nil)
	_ = list
	if code != 200 || !strings.Contains(raw, `"name":"Nuuksio trip"`) || !strings.Contains(raw, `"features":1`) {
		t.Fatalf("list = %d %s", code, raw)
	}
}

func TestCollectionsLeaveFilesTheyCannotOpenAlone(t *testing.T) {
	root, server := collectionServer(t)
	dir := filepath.Join(root, "workspace", "maps")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.geojson")
	if err := os.WriteFile(broken, []byte(`{"type":"Feature`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, raw := call(t, server, "GET", "/api/maps/collections", nil)
	if !strings.Contains(raw, `"name":"broken"`) || !strings.Contains(raw, "cannot be opened here") {
		t.Fatalf("list = %s", raw)
	}
	_, _, listed := call(t, server, "GET", "/api/maps/collections", nil)
	var entries []collectionSummary
	_ = json.Unmarshal([]byte(listed), &entries)
	if code, _, _ := call(t, server, "POST", "/api/maps/collections/broken", map[string]any{"version": entries[0].Version, "collection": json.RawMessage(trip)}); code != http.StatusConflict {
		t.Fatalf("save over an unreadable file = %d", code)
	}
	if data, _ := os.ReadFile(broken); string(data) != `{"type":"Feature` {
		t.Fatal("an unreadable collection was overwritten")
	}
}

func TestCollectionsRefuseBadNamesAndContent(t *testing.T) {
	_, server := collectionServer(t)
	for _, name := range []string{"..%2Fescape", ".hidden", "a%2Fb", "trailing.", strings.Repeat("x", 70)} {
		if code, _, _ := call(t, server, "POST", "/api/maps/collections/"+name, map[string]any{"collection": json.RawMessage(trip)}); code == 200 {
			t.Errorf("%s accepted", name)
		}
	}
	for _, body := range []string{`{"type":"Feature"}`, `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":null}]}`,
		`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Circle"}}]}`} {
		if code, _, _ := call(t, server, "POST", "/api/maps/collections/ok", map[string]any{"collection": json.RawMessage(body)}); code != http.StatusBadRequest {
			t.Errorf("%s = %d", body, code)
		}
	}
	// A page on another origin cannot save.
	req, _ := http.NewRequest("POST", server.URL+"/api/maps/collections/ok", strings.NewReader(`{"collection":`+trip+`}`))
	req.Host = "atlas.test"
	req.Header.Set("Origin", "http://localhost:9999")
	req.Header.Set("X-Svalbard-Request", "1")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: %v %v", res, err)
	}
}

func TestCollectionsDeleteSetsTheFileAsideAndRenameKeepsIt(t *testing.T) {
	root, server := collectionServer(t)
	_, saved, _ := call(t, server, "POST", "/api/maps/collections/one", map[string]any{"collection": json.RawMessage(trip)})
	code, renamed, raw := call(t, server, "POST", "/api/maps/collections/one", map[string]any{"version": saved["version"], "renameTo": "two"})
	if code != 200 || renamed["name"] != "two" {
		t.Fatalf("rename = %d %s", code, raw)
	}
	if code, _, _ := call(t, server, "POST", "/api/maps/collections/two", map[string]any{"version": "stale", "delete": true}); code != http.StatusConflict {
		t.Fatalf("stale delete = %d", code)
	}
	if code, _, _ := call(t, server, "POST", "/api/maps/collections/two", map[string]any{"version": saved["version"], "delete": true}); code != 200 {
		t.Fatalf("delete = %d", code)
	}
	aside, _ := filepath.Glob(filepath.Join(root, "workspace", "maps", ".deleted", "two-*.geojson"))
	if len(aside) != 1 {
		t.Fatalf("deleted collection not set aside: %v", aside)
	}
	if _, _, raw := call(t, server, "GET", "/api/maps/collections", nil); raw != "[]\n" {
		t.Fatalf("list after delete = %q", raw)
	}
}

// A route or a day's pins is far larger than an ordinary request.
func TestCollectionsSaveLargeCollections(t *testing.T) {
	root, server := collectionServer(t)
	var line strings.Builder
	line.WriteString(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString","coordinates":[`)
	for i := 0; i < 20000; i++ {
		if i > 0 {
			line.WriteString(",")
		}
		line.WriteString("[24.512345,60.312345]")
	}
	line.WriteString(`]},"properties":{"name":"Long walk","kind":"route"}}]}`)
	code, _, raw := call(t, server, "POST", "/api/maps/collections/route", map[string]any{"collection": json.RawMessage(line.String())})
	if code != 200 {
		t.Fatalf("large save = %d %s", code, raw[:min(len(raw), 200)])
	}
	if info, err := os.Stat(filepath.Join(root, "workspace", "maps", "route.geojson")); err != nil || info.Size() < 400_000 {
		t.Fatalf("saved = %v %v", info, err)
	}
}

// Opening Maps lists the collections; on a drive without any that writes
// nothing.
func TestListingCollectionsCreatesNothing(t *testing.T) {
	root, server := collectionServer(t)
	if code, _, raw := call(t, server, "GET", "/api/maps/collections", nil); code != 200 || raw != "[]\n" {
		t.Fatalf("list = %d %q", code, raw)
	}
	if code, _, _ := call(t, server, "GET", "/api/maps/collections/trip", nil); code != http.StatusNotFound {
		t.Fatalf("read = %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace")); !os.IsNotExist(err) {
		t.Fatalf("browsing created the workspace: %v", err)
	}
}
