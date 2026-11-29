package routegraph

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// The atlas e2e suite routes on a 3 × 3 street grid near 60.200 N
// 24.940 E: rows Rantakatu, Keskikatu and Puistokatu, columns Länsitie,
// Kirkkotie and Itätie, open to every way of travel. Regenerate it with
// ROUTEGRAPH_WRITE_FIXTURE=1 go test -run TestE2EGridFixture.
var e2eFixture = filepath.Join("..", "..", "e2e", "launcher", "fixtures", "routing-grid.graph")

func e2eGrid() *Graph {
	g := &Graph{BuildID: "e2e-grid", Bounds: [4]int32{24_930_000, 60_195_000, 24_960_000, 60_210_000},
		Names: []string{"", "Rantakatu", "Keskikatu", "Puistokatu", "Länsitie", "Kirkkotie", "Itätie"}}
	node := func(r, c int) int { return r*3 + c }
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			g.NodeLat = append(g.NodeLat, int32(60_200_000+r*1000))
			g.NodeLon = append(g.NodeLon, int32(24_940_000+c*2000))
		}
	}
	type edge struct{ from, to, name, segment uint32 }
	var out [9][]edge
	segment := uint32(0)
	link := func(a, b int, name uint32) {
		out[a] = append(out[a], edge{uint32(a), uint32(b), name, segment})
		out[b] = append(out[b], edge{uint32(b), uint32(a), name, segment | Reversed})
		segment++
	}
	for r := 0; r < 3; r++ {
		for c := 0; c < 2; c++ {
			link(node(r, c), node(r, c+1), uint32(1+r))
		}
	}
	for c := 0; c < 3; c++ {
		for r := 0; r < 2; r++ {
			link(node(r, c), node(r+1, c), uint32(4+c))
		}
	}
	g.FirstEdge = []uint32{0}
	for n := 0; n < 9; n++ {
		for _, e := range out[n] {
			g.Target = append(g.Target, e.to)
			a := Point{micro(g.NodeLat[e.from]), micro(g.NodeLon[e.from])}
			b := Point{micro(g.NodeLat[e.to]), micro(g.NodeLon[e.to])}
			g.Length = append(g.Length, uint32(math.Round(Distance(a, b)*10)))
			g.Speed[Foot] = append(g.Speed[Foot], 5)
			g.Speed[Bike] = append(g.Speed[Bike], 18)
			g.Speed[Car] = append(g.Speed[Car], 40)
			g.Class = append(g.Class, ClassResidential)
			g.Name = append(g.Name, e.name)
			g.Segment = append(g.Segment, e.segment)
		}
		g.FirstEdge = append(g.FirstEdge, uint32(len(g.Target)))
	}
	g.ShapeStart = make([]uint32, segment+1)
	g.ShapeLat, g.ShapeLon = []int32{}, []int32{}
	return g
}

// The committed fixture must still read with this version of the format.
func TestE2EGridFixture(t *testing.T) {
	if os.Getenv("ROUTEGRAPH_WRITE_FIXTURE") != "" {
		file, err := os.Create(e2eFixture)
		if err != nil {
			t.Fatal(err)
		}
		if err := e2eGrid().Write(file); err != nil {
			t.Fatal(err)
		}
		file.Close()
	}
	g, err := Open(e2eFixture)
	if err != nil {
		t.Fatalf("the e2e routing fixture no longer reads; regenerate it: %v", err)
	}
	route, err := NewRouter(g).Route([]Point{{60.2000, 24.9400}, {60.2020, 24.9440}}, Car)
	if err != nil || route.Length < 440 || route.Length > 460 {
		t.Fatalf("route = %+v %v", route, err)
	}
}
