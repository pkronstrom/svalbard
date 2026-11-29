package builder

import (
	"bytes"
	"testing"

	"github.com/paulmach/osm"

	"github.com/pkronstrom/svalbard/lib/routegraph"
)

func tags(pairs ...string) osm.Tags {
	var t osm.Tags
	for i := 0; i < len(pairs); i += 2 {
		t = append(t, osm.Tag{Key: pairs[i], Value: pairs[i+1]})
	}
	return t
}

func TestWaySpeedsFollowAccessAndOneWays(t *testing.T) {
	const f, b, c = routegraph.Foot, routegraph.Bike, routegraph.Car
	cases := []struct {
		name     string
		tags     osm.Tags
		forward  [3]uint8
		backward [3]uint8
		ok       bool
	}{
		{"motorway", tags("highway", "motorway"), [3]uint8{0, 0, 110}, [3]uint8{0, 0, 0}, true},
		{"one-way street", tags("highway", "residential", "oneway", "yes"), [3]uint8{5, 18, 40}, [3]uint8{5, 0, 0}, true},
		{"contraflow cycling", tags("highway", "residential", "oneway", "yes", "oneway:bicycle", "no"), [3]uint8{5, 18, 40}, [3]uint8{5, 18, 0}, true},
		{"signed speed", tags("highway", "secondary", "maxspeed", "60"), [3]uint8{5, 18, 60}, [3]uint8{5, 18, 60}, true},
		{"footway", tags("highway", "footway"), [3]uint8{5, 0, 0}, [3]uint8{5, 0, 0}, true},
		{"shared footway", tags("highway", "footway", "bicycle", "designated"), [3]uint8{5, 14, 0}, [3]uint8{5, 14, 0}, true},
		{"rough trail", tags("highway", "path", "sac_scale", "demanding_mountain_hiking"), [3]uint8{1, 10, 0}, [3]uint8{1, 10, 0}, true},
		{"gravel road", tags("highway", "unclassified", "surface", "gravel"), [3]uint8{5, 12, 40}, [3]uint8{5, 12, 40}, true},
		{"private road", tags("highway", "service", "access", "private"), [3]uint8{}, [3]uint8{}, false},
		{"private, walkers welcome", tags("highway", "track", "access", "private", "foot", "yes"), [3]uint8{5, 0, 0}, [3]uint8{5, 0, 0}, true},
		{"motor road", tags("highway", "trunk", "motorroad", "yes"), [3]uint8{0, 0, 90}, [3]uint8{0, 0, 90}, true},
		{"ferry", tags("route", "ferry"), [3]uint8{10, 10, 10}, [3]uint8{10, 10, 10}, true},
		{"ice road", tags("highway", "unclassified", "ice_road", "yes"), [3]uint8{}, [3]uint8{}, false},
		{"building", tags("building", "yes"), [3]uint8{}, [3]uint8{}, false},
	}
	for _, tc := range cases {
		speed, _, ok := waySpeeds(tc.tags)
		if ok != tc.ok || speed[0] != tc.forward || speed[1] != tc.backward {
			t.Errorf("%s: forward %v backward %v ok %v; want %v %v %v", tc.name, speed[0], speed[1], ok, tc.forward, tc.backward, tc.ok)
		}
	}
	_, _, _ = f, b, c
}

// A T junction: way 10 runs 1-2-3-4 with node 2 as a bend and node 3 where
// way 11 (3-5) leaves it. No right turn from 10 onto 11 at 3.
func TestBuildRouteGraphSplitsWaysAtJunctions(t *testing.T) {
	coords := map[int64][2]int32{
		1: {60_000_000, 24_000_000}, 2: {60_001_000, 24_000_000}, 3: {60_002_000, 24_000_000},
		4: {60_003_000, 24_000_000}, 5: {60_002_000, 24_002_000},
	}
	coord := func(id int64) (int32, int32, bool) { c, ok := coords[id]; return c[0], c[1], ok }
	street, _, _ := waySpeeds(tags("highway", "residential", "name", "Kuja"))
	oneway, _, _ := waySpeeds(tags("highway", "residential", "oneway", "yes"))
	ways := []routeWay{
		{id: 10, nodes: []int64{1, 2, 3, 4}, speed: street, class: routegraph.ClassResidential, name: "Kuja"},
		{id: 11, nodes: []int64{3, 5}, speed: oneway, class: routegraph.ClassResidential, name: "Polku"},
	}
	g := buildRouteGraph(ways, coord, []routeRestriction{{from: 10, via: 3, to: 11}}, [4]float64{23, 59, 25, 61})
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
	// Junctions 1, 3, 4, 5; node 2 is a shape point of segment 1-3.
	if g.Nodes() != 4 {
		t.Fatalf("nodes = %d", g.Nodes())
	}
	// 1-3 and 3-4 both ways, 3-5 one way only for cars but both for walkers.
	if g.Edges() != 6 {
		t.Fatalf("edges = %d", g.Edges())
	}
	if len(g.ShapeLat) != 1 || g.ShapeLat[0] != 60_001_000 {
		t.Fatalf("shape = %v", g.ShapeLat)
	}
	var lengths []uint32
	for e := range g.Target {
		if g.Segment[e]&^routegraph.Reversed == 0 {
			lengths = append(lengths, g.Length[e])
		}
	}
	// Two thousandths of a degree north is about 222.6 m.
	if len(lengths) != 2 || lengths[0] < 2220 || lengths[0] > 2230 {
		t.Fatalf("segment 1-3 lengths = %v dm", lengths)
	}
	if len(g.Restrictions) != 1 || g.Restrictions[0].Only {
		t.Fatalf("restrictions = %+v", g.Restrictions)
	}
	if g.Names[g.Name[0]] == "" {
		t.Fatalf("names = %v", g.Names)
	}
	var file bytes.Buffer
	if err := g.Write(&file); err != nil {
		t.Fatal(err)
	}
	read, err := routegraph.Read(&file)
	if err != nil {
		t.Fatal(err)
	}
	if read.Nodes() != 4 || read.Edges() != 6 || len(read.Restrictions) != 1 || read.Names[2] != g.Names[2] {
		t.Fatalf("round trip = %d nodes, %d edges, %v", read.Nodes(), read.Edges(), read.Names)
	}
}

func TestPlacesFromTags(t *testing.T) {
	if place, ok := placeFromTags(tags("amenity", "shelter", "name", "Haukkalammen laavu")); !ok || place.name != "Haukkalammen laavu" || place.kind != "amenity=shelter" {
		t.Fatalf("shelter = %+v", place)
	}
	if place, ok := placeFromTags(tags("amenity", "drinking_water")); !ok || place.name != "Drinking water" {
		t.Fatalf("unnamed water = %+v", place)
	}
	if place, ok := placeFromTags(tags("addr:street", "Mannerheimintie", "addr:housenumber", "1", "addr:city", "Helsinki")); !ok || place.name != "Mannerheimintie 1" || place.area != "Helsinki" {
		t.Fatalf("address = %+v", place)
	}
	if _, ok := placeFromTags(tags("building", "yes")); ok {
		t.Fatal("a building without an address is not a place")
	}
}
