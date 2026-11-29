package routegraph

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

// gridGraph builds a small town: four junctions in a square about 111 m a
// side, A(0,0) B(0,1) C(1,1) D(1,0) in thousandths of a degree from
// 60 N 24 E, joined A-B, B-C, C-D and D-A. A-B is a one-way street for cars
// (A to B), D-A is a footpath, and a restriction forbids turning from A-B
// onto B-C.
func gridGraph() *Graph {
	lat := func(i int32) int32 { return 60_000_000 + i*1000 }
	lon := func(i int32) int32 { return 24_000_000 + i*2000 }
	g := &Graph{Names: []string{"", "Katu", "Polku", "Tie"}}
	g.NodeLat = []int32{lat(0), lat(0), lat(1), lat(1)}
	g.NodeLon = []int32{lon(0), lon(1), lon(1), lon(0)}
	type edge struct {
		from, to uint32
		speed    [Profiles]uint8
		class    uint8
		name     uint32
		segment  uint32
	}
	street := [Profiles]uint8{5, 18, 40}
	edges := []edge{
		{0, 1, street, ClassResidential, 1, 0},                               // A-B
		{1, 0, [Profiles]uint8{5, 18, 0}, ClassResidential, 1, 0 | Reversed}, // B-A, not for cars
		{1, 2, street, ClassResidential, 3, 1},
		{2, 1, street, ClassResidential, 3, 1 | Reversed},
		{2, 3, street, ClassResidential, 3, 2},
		{3, 2, street, ClassResidential, 3, 2 | Reversed},
		{3, 0, [Profiles]uint8{5, 10, 0}, ClassPath, 2, 3},
		{0, 3, [Profiles]uint8{5, 10, 0}, ClassPath, 2, 3 | Reversed},
	}
	// Edges sorted by source.
	order := []int{0, 7, 1, 2, 3, 4, 5, 6}
	g.FirstEdge = []uint32{0, 2, 4, 6, 8}
	for p := range g.Speed {
		g.Speed[p] = []uint8{}
	}
	for _, i := range order {
		e := edges[i]
		g.Target = append(g.Target, e.to)
		a, b := g.NodeLat[e.from]-g.NodeLat[e.to], g.NodeLon[e.from]-g.NodeLon[e.to]
		metres := Distance(Point{micro(g.NodeLat[e.from]), micro(g.NodeLon[e.from])}, Point{micro(g.NodeLat[e.to]), micro(g.NodeLon[e.to])})
		_, _ = a, b
		g.Length = append(g.Length, uint32(math.Round(metres*10)))
		for p := range g.Speed {
			g.Speed[p] = append(g.Speed[p], e.speed[p])
		}
		g.Class = append(g.Class, e.class)
		g.Name = append(g.Name, e.name)
		g.Segment = append(g.Segment, e.segment)
	}
	g.ShapeStart = []uint32{0, 0, 0, 0, 0}
	g.ShapeLat, g.ShapeLon = []int32{}, []int32{}
	g.Restrictions = []Restriction{{Via: 1, From: 0, To: 1}}
	return g
}

func TestGraphRoundTripsThroughItsFile(t *testing.T) {
	g := gridGraph()
	g.BuildID = "test-1"
	var file bytes.Buffer
	if err := g.Write(&file); err != nil {
		t.Fatal(err)
	}
	read, err := Read(bytes.NewReader(file.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if read.BuildID != "test-1" || read.Nodes() != 4 || read.Edges() != 8 || len(read.Restrictions) != 1 || read.Names[3] != "Tie" {
		t.Fatalf("read = %+v", read)
	}
	data := file.Bytes()
	data[8] = 2 // version
	if _, err := Read(bytes.NewReader(data)); !errors.Is(err, ErrVersion) {
		t.Fatalf("a newer version: %v", err)
	}
	if _, err := Read(bytes.NewReader([]byte("not a graph at all, sorry"))); err == nil {
		t.Fatal("garbage was read")
	}
}

func TestRouteRespectsOneWaysRestrictionsAndProfiles(t *testing.T) {
	r := NewRouter(gridGraph())
	a := Point{60.0000, 24.0000}
	b := Point{60.0000, 24.0020}
	nearA := Point{60.00001, 24.0003} // on A-B, near A
	nearB := Point{60.00001, 24.0017} // on A-B, near B

	// On foot A to B is the street.
	route, err := r.Route([]Point{nearA, nearB}, Foot)
	if err != nil {
		t.Fatal(err)
	}
	if route.Length < 60 || route.Length > 90 || len(route.Steps) != 1 || route.Steps[0].Name != "Katu" {
		t.Fatalf("foot = %+v", route)
	}
	// A car may not go B to A on the one-way street: it goes round by the
	// streets, but the path D-A is not for cars either, so there is no way.
	if _, err := r.Route([]Point{nearB, nearA}, Car); !errors.Is(err, ErrNoPath) {
		t.Fatalf("car against the one-way: %v", err)
	}
	// A bike from A to C: A-B then B-C is forbidden by the restriction, so it
	// goes by the path A-D and the street D-C.
	c := Point{60.0010, 24.0020}
	route, err = r.Route([]Point{a, c}, Bike)
	if err != nil {
		t.Fatal(err)
	}
	if len(route.Steps) != 2 || route.Steps[0].Name != "Polku" || route.Steps[1].Name != "Tie" || route.Steps[1].Turn == "depart" {
		t.Fatalf("bike = %+v", route.Steps)
	}
	if route.Snaps[0] > 1 || route.Duration <= 0 {
		t.Fatalf("bike = %+v", route)
	}
	_ = b
	// Far from every road.
	if _, err := r.Route([]Point{{61, 25}, a}, Foot); !errors.Is(err, ErrNoRoad) {
		t.Fatalf("far away: %v", err)
	}
}

func TestCutTakesThePartBetweenTwoDistances(t *testing.T) {
	line := []Point{{60, 24}, {60, 24.002}, {60.001, 24.002}}
	part := cut(line, 50, 150)
	first, last := Distance(line[0], part[0]), Distance(line[0], part[len(part)-1])
	if math.Abs(first-50) > 1 || len(part) != 3 || last < 100 {
		t.Fatalf("cut = %v (%f, %f)", part, first, last)
	}
}

// With heights, a route says how far it climbs and descends: A and D lie at
// 10 m, B and C at 30 m.
func TestRouteClimbsWithHeights(t *testing.T) {
	g := gridGraph()
	g.Elevation = []int16{10, 30, 30, 10}
	r := NewRouter(g)
	route, err := r.Route([]Point{{60.00001, 24.0001}, {60.00001, 24.0019}}, Foot)
	if err != nil {
		t.Fatal(err)
	}
	if route.Climb < 15 || route.Climb > 20 || route.Descent != 0 || len(route.Profile) < 2 {
		t.Fatalf("climb %v descent %v profile %v", route.Climb, route.Descent, route.Profile)
	}
	if first, last := route.Profile[0], route.Profile[len(route.Profile)-1]; first[1] > 12 || last[1] < 28 || last[0] < 80 {
		t.Fatalf("profile = %v", route.Profile)
	}
	// Without heights there is no profile.
	if plain, _ := NewRouter(gridGraph()).Route([]Point{{60.00001, 24.0001}, {60.00001, 24.0019}}, Foot); plain.Profile != nil || plain.Climb != 0 {
		t.Fatalf("plain = %+v", plain)
	}
}

// buildGraph makes a graph from undirected streets between points given in
// thousandths of a degree from 60 N 24 E, each with a speed for every
// profile, both ways.
func buildGraph(points [][2]int32, streets [][3]int) *Graph {
	g := &Graph{Names: []string{""}}
	for _, p := range points {
		g.NodeLat = append(g.NodeLat, 60_000_000+p[0]*1000)
		g.NodeLon = append(g.NodeLon, 24_000_000+p[1]*1000)
	}
	type edge struct {
		to      uint32
		speed   uint8
		segment uint32
	}
	out := make([][]edge, len(points))
	for i, s := range streets {
		a, b, speed := s[0], s[1], uint8(s[2])
		out[a] = append(out[a], edge{uint32(b), speed, uint32(i)})
		out[b] = append(out[b], edge{uint32(a), speed, uint32(i) | Reversed})
	}
	g.FirstEdge = []uint32{0}
	for p := range g.Speed {
		g.Speed[p] = []uint8{}
	}
	for n, edges := range out {
		for _, e := range edges {
			g.Target = append(g.Target, e.to)
			from := Point{micro(g.NodeLat[n]), micro(g.NodeLon[n])}
			to := Point{micro(g.NodeLat[e.to]), micro(g.NodeLon[e.to])}
			g.Length = append(g.Length, uint32(math.Round(Distance(from, to)*10)))
			for p := range g.Speed {
				g.Speed[p] = append(g.Speed[p], e.speed)
			}
			g.Class = append(g.Class, ClassResidential)
			g.Name = append(g.Name, 0)
			g.Segment = append(g.Segment, e.segment)
		}
		g.FirstEdge = append(g.FirstEdge, uint32(len(g.Target)))
	}
	g.ShapeStart = make([]uint32, len(streets)+1)
	g.ShapeLat, g.ShapeLon = []int32{}, []int32{}
	return g
}

// S reaches B fast through X and slowly through Y; from X a vehicle may not
// turn at B towards T. The route must arrive by Y, not give up because the
// fastest arrival at B cannot turn.
func TestRouteTakesASlowerArrivalWhenTheFasterMayNotTurn(t *testing.T) {
	g := buildGraph([][2]int32{{0, 0}, {1, 1}, {-1, 1}, {0, 2}, {0, 4}}, [][3]int{
		{0, 1, 40}, // S-X, fast
		{0, 2, 10}, // S-Y, slow
		{1, 3, 40}, // X-B
		{2, 3, 40}, // Y-B
		{3, 4, 40}, // B-T
	})
	g.Restrictions = []Restriction{{Via: 3, From: 2, To: 4}} // no turn from X-B onto B-T
	r := NewRouter(g)
	s, t2 := Point{60, 24}, Point{60, 24.004}
	route, err := r.Route([]Point{s, t2}, Car)
	if err != nil {
		t.Fatalf("car: %v", err)
	}
	// Whatever way it takes, it never turns from X-B straight onto B-T: the
	// point before the last leg is not X (60.001 N).
	geometry := route.Geometry
	if before := geometry[len(geometry)-3]; before[1] > 60.0005 {
		t.Fatalf("car turned from X onto B-T: %v", geometry)
	}
	direct, _ := r.Route([]Point{s, t2}, Foot)
	// On foot the ban does not apply: the walker goes through X.
	if direct.Geometry[1][1] < 60 {
		t.Fatalf("foot = %v", direct.Geometry)
	}
}

// A long straight road with no points between its ends is found from its
// middle.
func TestSnapFindsTheMiddleOfALongStraightRoad(t *testing.T) {
	g := buildGraph([][2]int32{{0, 0}, {0, 200}}, [][3]int{{0, 1, 10}})
	if _, err := NewRouter(g).Snap(Point{60.0001, 24.1}, Foot); err != nil {
		t.Fatal(err)
	}
}
