package routing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/lib/routegraph"
)

// writeGraph writes a one-street graph, 60 N 24 E to 60 N 24.002 E (about
// 111 m), at maps/file, open to every profile or not to cars.
func writeGraph(t *testing.T, root, file string, cars bool) {
	t.Helper()
	car := uint8(0)
	if cars {
		car = 40
	}
	g := &routegraph.Graph{
		BuildID: "test", Bounds: [4]int32{23_900_000, 59_900_000, 24_100_000, 60_100_000},
		NodeLat: []int32{60_000_000, 60_000_000}, NodeLon: []int32{24_000_000, 24_002_000},
		FirstEdge: []uint32{0, 1, 2}, Target: []uint32{1, 0}, Length: []uint32{1112, 1112},
		Speed: [routegraph.Profiles][]uint8{{5, 5}, {18, 18}, {car, car}},
		Class: []uint8{routegraph.ClassResidential, routegraph.ClassResidential},
		Name:  []uint32{1, 1}, Segment: []uint32{0, routegraph.Reversed},
		ShapeStart: []uint32{0, 0}, ShapeLat: []int32{}, ShapeLon: []int32{},
		Names: []string{"", "Katu"},
	}
	if err := os.MkdirAll(filepath.Join(root, "maps"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(filepath.Join(root, "maps", file))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := g.Write(out); err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, root, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".svalbard"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".svalbard", "maps.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRouteSaysWhatIsMissing(t *testing.T) {
	root := t.TempDir()
	s := NewService(root)
	a, b := routegraph.Point{Lat: 60, Lon: 24.0002}, routegraph.Point{Lat: 60, Lon: 24.0018}
	if _, err := s.Route("foot", []routegraph.Point{a, b}); err == nil || !strings.Contains(err.Error(), "svalbard add osm-routing-uusimaa") {
		t.Fatalf("no graph: %v", err)
	}
	writeGraph(t, root, "routing-test.graph", false)
	list(t, root, `{"version":1,"layers":[],"routing":[{"id":"osm-routing-test","name":"Routes, test","path":"maps/routing-test.graph"}]}`)
	if _, err := s.Route("walk", []routegraph.Point{a, b}); err == nil || !strings.Contains(err.Error(), "foot, bike or car") {
		t.Fatalf("bad profile: %v", err)
	}
	result, err := s.Route("foot", []routegraph.Point{a, b})
	if err != nil || result.Source != "Routes, test" || result.Length < 80 || result.Length > 95 || result.Steps[0].Name != "Katu" {
		t.Fatalf("foot = %+v %v", result, err)
	}
	if _, err := s.Route("car", []routegraph.Point{a, b}); err == nil || !strings.Contains(err.Error(), "point 1 is more than 3 km from a road you can use by car") {
		t.Fatalf("no car road: %v", err)
	}
	if _, err := s.Route("foot", []routegraph.Point{a, {Lat: 61.5, Lon: 25}}); err == nil || !strings.Contains(err.Error(), "covers all these points") {
		t.Fatalf("outside: %v", err)
	}

	// An update replaces the graph; the next route uses the new one.
	writeGraph(t, root, "routing-test.graph", true)
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(root, "maps", "routing-test.graph"), later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Route("car", []routegraph.Point{a, b}); err != nil {
		t.Fatalf("after update: %v", err)
	}
}

func TestListedIgnoresFilesOutsideMaps(t *testing.T) {
	root := t.TempDir()
	writeGraph(t, root, "g.graph", true)
	list(t, root, `{"routing":[{"id":"a","name":"A","path":"maps/g.graph"},{"id":"b","name":"B","path":"../g.graph"},{"id":"c","name":"C","path":"maps/missing.graph"}]}`)
	if graphs := Listed(root); len(graphs) != 1 || graphs[0].ID != "a" {
		t.Fatalf("listed = %+v", graphs)
	}
}
