package builder

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/downloader"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/lib/routegraph"
)

// The osm-routing family builds the drive's routing graph and its address
// and point-of-interest index from an OpenStreetMap extract, clipped to the
// recipe's bbox. Two passes keep memory bounded: ways and relations first,
// then the coordinates of only the nodes those ways use.

type routeWay struct {
	id    int64
	nodes []int64
	speed [2][routegraph.Profiles]uint8 // forward, backward
	class uint8
	name  string
}

type routeRestriction struct {
	from, to int64 // way ids
	via      int64 // node id
	only     bool
}

func buildOSMRouting(root string, recipe catalog.Item, _ *catalog.Catalog, opts Options) ([]manifest.RealizedEntry, error) {
	b := recipe.Build
	if b == nil || len(b.Assets) != 1 {
		return nil, fmt.Errorf("osm-routing %s: one OpenStreetMap extract asset required", recipe.ID)
	}
	bbox, err := parseBBox(b.Config["bbox"])
	if err != nil {
		return nil, fmt.Errorf("osm-routing %s: %w", recipe.ID, err)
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
		return nil, fmt.Errorf("osm-routing %s: %w", recipe.ID, err)
	}
	buildID := asset.SHA256
	if len(buildID) > 16 {
		buildID = buildID[:16]
	}
	buildID += "-" + strings.ReplaceAll(b.Config["bbox"], ",", "_")
	extract, err := readOSMExtract(ctx, source, bbox)
	if err != nil {
		return nil, fmt.Errorf("osm-routing %s: %w", recipe.ID, err)
	}
	graph := buildRouteGraph(extract.ways, extract.coord, extract.restrictions, bbox)
	graph.BuildID = buildID
	if err := sampleHeights(ctx, root, workdir, b, bbox, graph); err != nil {
		return nil, fmt.Errorf("osm-routing %s: heights: %w", recipe.ID, err)
	}
	slog.Info("routing graph built", "nodes", graph.Nodes(), "edges", graph.Edges(), "restrictions", len(graph.Restrictions), "places", len(extract.places))

	dir := filepath.Join(root, catalog.TypeDirs[recipe.Type])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	graphFile := filepath.Join(dir, "routing-"+strings.TrimPrefix(recipe.ID, "osm-routing-")+".graph")
	placesFile := filepath.Join(dir, "places-osm-"+strings.TrimPrefix(recipe.ID, "osm-routing-")+".db")
	staging := filepath.Join(workdir, "places.db")
	_ = os.Remove(staging)
	attribution := ""
	if recipe.License != nil {
		attribution = recipe.License.Attribution
	}
	if err := writeOSMPlaces(ctx, staging, buildID, attribution, extract.places); err != nil {
		return nil, fmt.Errorf("osm-routing %s: %w", recipe.ID, err)
	}
	if err := publish(staging, placesFile); err != nil {
		return nil, err
	}
	temp := filepath.Join(dir, "."+filepath.Base(graphFile)+".tmp")
	file, err := os.Create(temp)
	if err != nil {
		return nil, err
	}
	if err := graph.Write(file); err != nil {
		file.Close()
		os.Remove(temp)
		return nil, err
	}
	if err := file.Close(); err != nil {
		os.Remove(temp)
		return nil, err
	}
	if err := os.Rename(temp, graphFile); err != nil {
		os.Remove(temp)
		return nil, err
	}
	var entries []manifest.RealizedEntry
	for _, output := range []string{graphFile, placesFile} {
		info, err := os.Stat(output)
		if err != nil {
			return nil, err
		}
		checksum, _ := downloader.ComputeSHA256(output)
		entries = append(entries, manifest.RealizedEntry{ID: recipe.ID, Type: recipe.Type, Filename: filepath.Base(output),
			RelativePath: filepath.Join(catalog.TypeDirs[recipe.Type], filepath.Base(output)),
			SizeBytes:    info.Size(), ChecksumSHA256: checksum, SourceStrategy: "build"})
	}
	return entries, nil
}

// publish copies a file built on this computer onto the vault whole.
func publish(staging, output string) error {
	temp := filepath.Join(filepath.Dir(output), "."+filepath.Base(output)+".tmp")
	if err := copyFile(staging, temp); err != nil {
		os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, output); err != nil {
		os.Remove(temp)
		return err
	}
	return os.Remove(staging)
}

// ── Tags to speeds ─────────────────────────────────────────────────────

var highwayClass = map[string]uint8{
	"motorway": routegraph.ClassMotorway, "motorway_link": routegraph.ClassMotorway,
	"trunk": routegraph.ClassTrunk, "trunk_link": routegraph.ClassTrunk,
	"primary": routegraph.ClassPrimary, "primary_link": routegraph.ClassPrimary,
	"secondary": routegraph.ClassSecondary, "secondary_link": routegraph.ClassSecondary,
	"tertiary": routegraph.ClassTertiary, "tertiary_link": routegraph.ClassTertiary,
	"unclassified": routegraph.ClassResidential, "residential": routegraph.ClassResidential, "living_street": routegraph.ClassResidential, "road": routegraph.ClassResidential,
	"service": routegraph.ClassService, "track": routegraph.ClassTrack,
	"path": routegraph.ClassPath, "bridleway": routegraph.ClassPath,
	"cycleway": routegraph.ClassCycleway, "footway": routegraph.ClassFootway, "pedestrian": routegraph.ClassFootway,
	"steps": routegraph.ClassSteps,
}

// Car speeds in km/h where the way gives no maxspeed.
var carSpeed = map[string]float64{
	"motorway": 110, "motorway_link": 60, "trunk": 90, "trunk_link": 50, "primary": 80, "primary_link": 50,
	"secondary": 70, "secondary_link": 40, "tertiary": 60, "tertiary_link": 40, "unclassified": 50, "road": 40,
	"residential": 40, "living_street": 15, "service": 20, "track": 20,
}

var unpaved = map[string]bool{"unpaved": true, "gravel": true, "fine_gravel": true, "compacted": true, "dirt": true, "earth": true,
	"ground": true, "grass": true, "sand": true, "mud": true, "pebblestone": true, "rock": true, "woodchips": true}

func denied(value string) bool {
	return value == "no" || value == "private" || value == "agricultural" || value == "forestry" || value == "military" || value == "discouraged"
}

func allowedValue(value string) bool {
	return value == "yes" || value == "designated" || value == "permissive" || value == "destination" || value == "official"
}

// waySpeeds gives a way's speed in km/h for each profile and direction, 0
// where the profile may not use it, and its class. ok is false for ways that
// are not part of the network.
func waySpeeds(tags osm.Tags) (speed [2][routegraph.Profiles]uint8, class uint8, ok bool) {
	get := tags.Find
	if get("area") == "yes" || get("ice_road") == "yes" || get("winter_road") == "yes" || get("seasonal") == "winter" {
		return speed, 0, false
	}
	highway := get("highway")
	ferry := get("route") == "ferry"
	if ferry {
		class = routegraph.ClassFerry
	} else if c, known := highwayClass[highway]; known {
		class = c
	} else {
		return speed, 0, false
	}
	if highway == "construction" || get("construction") != "" && highway == "" {
		return speed, 0, false
	}
	access := get("access")
	motorroad := get("motorroad") == "yes"
	surface := get("surface")
	rough := unpaved[surface] || ((highway == "track" || highway == "path") && surface == "")

	var foot, bike, car float64
	switch {
	case ferry:
		foot, bike, car = 10, 10, 10
		if denied(get("motorcar")) || denied(get("motor_vehicle")) {
			car = 0
		}
	default:
		// On foot: everything but motorways and motor roads.
		if highway != "motorway" && highway != "motorway_link" && !motorroad {
			foot = 5
			switch highway {
			case "steps":
				foot = 2
			case "path", "track", "bridleway":
				switch get("sac_scale") {
				case "mountain_hiking":
					foot = 3
				case "demanding_mountain_hiking", "alpine_hiking", "demanding_alpine_hiking", "difficult_alpine_hiking":
					foot = 1.5
				default:
					foot = 4.5
				}
			}
		}
		// By bike: roads and cycleways; footways only where signed, paths
		// unless they say no. Finnish footways are not for bikes.
		switch highway {
		case "motorway", "motorway_link", "steps":
		case "footway", "pedestrian":
			if allowedValue(get("bicycle")) {
				bike = 14
			}
		case "path", "bridleway":
			bike = 10
		case "track":
			bike = 12
		case "cycleway":
			bike = 18
		case "primary", "trunk", "primary_link", "trunk_link":
			if !motorroad {
				bike = 16
			}
		default:
			bike = 18
		}
		if bike > 0 && rough {
			bike = math.Min(bike, 12)
		}
		if s, known := carSpeed[highway]; known {
			car = s
			if max := parseSpeed(get("maxspeed")); max > 0 {
				car = max
			}
			if rough {
				car = math.Min(car, 40)
			}
		}
	}
	if denied(access) {
		foot, bike, car = 0, 0, 0
		if allowedValue(get("foot")) {
			foot = 5
		}
		if allowedValue(get("bicycle")) {
			bike = 16
		}
	}
	if denied(get("foot")) {
		foot = 0
	}
	if denied(get("bicycle")) {
		bike = 0
	}
	for _, key := range []string{"vehicle", "motor_vehicle", "motorcar"} {
		if denied(get(key)) {
			car = 0
		}
	}
	if allowedValue(get("motorcar")) || allowedValue(get("motor_vehicle")) {
		if car == 0 && carSpeed[highway] > 0 && !denied(get("motorcar")) {
			car = carSpeed[highway]
		}
	}
	forward := [routegraph.Profiles]float64{foot, bike, car}
	backward := forward
	// One-way roads are one-way for vehicles; people walk both ways.
	oneway := get("oneway")
	if oneway == "" && (get("junction") == "roundabout" || highway == "motorway") {
		oneway = "yes"
	}
	switch oneway {
	case "yes", "1", "true":
		backward[routegraph.Car] = 0
		if get("oneway:bicycle") != "no" && !strings.HasPrefix(get("cycleway"), "opposite") {
			backward[routegraph.Bike] = 0
		}
	case "-1", "reverse":
		forward[routegraph.Car] = 0
		if get("oneway:bicycle") != "no" {
			forward[routegraph.Bike] = 0
		}
	}
	if get("oneway:bicycle") == "yes" {
		backward[routegraph.Bike] = 0
	}
	any := false
	for p := 0; p < routegraph.Profiles; p++ {
		speed[0][p] = uint8(math.Min(forward[p], 250))
		speed[1][p] = uint8(math.Min(backward[p], 250))
		any = any || speed[0][p] > 0 || speed[1][p] > 0
	}
	return speed, class, any
}

func parseSpeed(value string) float64 {
	value = strings.TrimSpace(value)
	switch value {
	case "FI:urban":
		return 50
	case "FI:rural":
		return 80
	case "walk", "FI:walk":
		return 7
	}
	mph := strings.HasSuffix(value, "mph")
	number, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(value, "mph")), 64)
	if err != nil || number <= 0 {
		return 0
	}
	if mph {
		number *= 1.609
	}
	return number
}

// ── Reading the extract ────────────────────────────────────────────────

type osmPlace struct {
	name, kind, area string
	lat, lon         float64
	rank             int
	ref              int64 // node whose coordinates place a way's address
}

type osmExtract struct {
	ways         []routeWay
	restrictions []routeRestriction
	places       []osmPlace
	needed       []int64 // sorted node ids
	lat, lon     []int32 // coordinates of needed, in microdegrees
	found        []bool
}

func (x *osmExtract) coord(id int64) (int32, int32, bool) {
	i, ok := slices.BinarySearch(x.needed, id)
	if !ok || !x.found[i] {
		return 0, 0, false
	}
	return x.lat[i], x.lon[i], true
}

func scanner(ctx context.Context, file *os.File) *osmpbf.Scanner {
	s := osmpbf.New(ctx, file, runtime.GOMAXPROCS(0))
	return s
}

func readOSMExtract(ctx context.Context, source string, bbox [4]float64) (*osmExtract, error) {
	x := &osmExtract{}
	file, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	// Pass 1: routable ways, the ways and relations that carry addresses or
	// points of interest, and turn restrictions.
	pass := scanner(ctx, file)
	pass.SkipNodes = true
	for pass.Scan() {
		switch o := pass.Object().(type) {
		case *osm.Way:
			if speed, class, ok := waySpeeds(o.Tags); ok && len(o.Nodes) > 1 {
				name := o.Tags.Find("name")
				if name == "" {
					name = o.Tags.Find("ref")
				}
				way := routeWay{id: int64(o.ID), nodes: make([]int64, len(o.Nodes)), speed: speed, class: class, name: name}
				for i, n := range o.Nodes {
					way.nodes[i] = int64(n.ID)
				}
				x.ways = append(x.ways, way)
				x.needed = append(x.needed, way.nodes...)
			} else if place, ok := placeFromTags(o.Tags); ok && len(o.Nodes) > 0 {
				place.ref = int64(o.Nodes[len(o.Nodes)/2].ID)
				x.places = append(x.places, place)
				x.needed = append(x.needed, place.ref)
			}
		case *osm.Relation:
			if o.Tags.Find("type") != "restriction" {
				continue
			}
			kind := o.Tags.Find("restriction")
			if kind == "" {
				kind = o.Tags.Find("restriction:motorcar")
			}
			if !strings.HasPrefix(kind, "no_") && !strings.HasPrefix(kind, "only_") {
				continue
			}
			r := routeRestriction{only: strings.HasPrefix(kind, "only_")}
			for _, m := range o.Members {
				switch {
				case m.Role == "from" && m.Type == osm.TypeWay:
					r.from = m.Ref
				case m.Role == "to" && m.Type == osm.TypeWay:
					r.to = m.Ref
				case m.Role == "via" && m.Type == osm.TypeNode:
					r.via = m.Ref
				}
			}
			if r.from != 0 && r.to != 0 && r.via != 0 {
				x.restrictions = append(x.restrictions, r)
			}
		}
	}
	if err := pass.Err(); err != nil {
		pass.Close()
		return nil, err
	}
	pass.Close()
	slices.Sort(x.needed)
	x.needed = slices.Compact(x.needed)
	x.lat = make([]int32, len(x.needed))
	x.lon = make([]int32, len(x.needed))
	x.found = make([]bool, len(x.needed))
	slog.Info("ways read", "routable", len(x.ways), "nodes needed", len(x.needed), "restrictions", len(x.restrictions))

	// Pass 2: the needed nodes' coordinates, and nodes that are places.
	if _, err := file.Seek(0, 0); err != nil {
		return nil, err
	}
	pass = scanner(ctx, file)
	pass.SkipWays = true
	pass.SkipRelations = true
	inside := func(lat, lon float64) bool {
		return lon >= bbox[0] && lon <= bbox[2] && lat >= bbox[1] && lat <= bbox[3]
	}
	for pass.Scan() {
		node, ok := pass.Object().(*osm.Node)
		if !ok {
			continue
		}
		if i, ok := slices.BinarySearch(x.needed, int64(node.ID)); ok {
			x.lat[i], x.lon[i], x.found[i] = micro(node.Lat), micro(node.Lon), true
		}
		if len(node.Tags) > 0 && inside(node.Lat, node.Lon) {
			if place, ok := placeFromTags(node.Tags); ok {
				place.lat, place.lon = node.Lat, node.Lon
				x.places = append(x.places, place)
			}
		}
	}
	if err := pass.Err(); err != nil {
		pass.Close()
		return nil, err
	}
	pass.Close()

	// Ways keep only those with a node inside the area; places from ways
	// take their middle node's position.
	kept := x.ways[:0]
	for _, way := range x.ways {
		for _, n := range way.nodes {
			if lat, lon, ok := x.coord(n); ok && inside(float64(lat)/1e6, float64(lon)/1e6) {
				kept = append(kept, way)
				break
			}
		}
	}
	x.ways = kept
	places := x.places[:0]
	for _, place := range x.places {
		if place.ref != 0 {
			lat, lon, ok := x.coord(place.ref)
			if !ok || !inside(float64(lat)/1e6, float64(lon)/1e6) {
				continue
			}
			place.lat, place.lon = float64(lat)/1e6, float64(lon)/1e6
		}
		places = append(places, place)
	}
	x.places = places
	return x, nil
}

func micro(degrees float64) int32 { return int32(math.Round(degrees * 1e6)) }

// ── Building the graph ─────────────────────────────────────────────────

// buildRouteGraph splits ways at junctions (nodes two ways share, and way
// ends), numbers junctions by location so neighbours sit together in the
// file, and makes a directed edge for each direction a profile may use.
func buildRouteGraph(ways []routeWay, coord func(int64) (int32, int32, bool), restrictions []routeRestriction, bbox [4]float64) *routegraph.Graph {
	// How many times each node is used, way ends counting twice: sorted ids
	// and a parallel count, which for a country is far smaller than a map.
	var all []int64
	for _, way := range ways {
		all = append(all, way.nodes...)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	uses := make([]uint8, len(all))
	use := func(id int64) *uint8 { i, _ := slices.BinarySearch(all, id); return &uses[i] }
	for _, way := range ways {
		for i, n := range way.nodes {
			count := use(n)
			*count = min(*count+1, 9)
			if i == 0 || i == len(way.nodes)-1 {
				*count = min(*count+1, 9)
			}
		}
	}
	type segment struct {
		from, to int64
		shape    [][2]int32
		length   float64
		way      int
	}
	var segments []segment
	waySegments := make([][]int, len(ways))
	for w, way := range ways {
		var current *segment
		var prev [2]int32
		for i, n := range way.nodes {
			lat, lon, ok := coord(n)
			if !ok {
				current = nil // a gap in the data breaks the way
				continue
			}
			here := [2]int32{lat, lon}
			switch {
			case current == nil:
				current = &segment{from: n, way: w}
			case *use(n) >= 2 || i == len(way.nodes)-1:
				current.length += distance(prev, here)
				current.to = n
				segments = append(segments, *current)
				waySegments[w] = append(waySegments[w], len(segments)-1)
				current = &segment{from: n, way: w}
			default:
				current.length += distance(prev, here)
				current.shape = append(current.shape, here)
			}
			prev = here
		}
	}
	// Junctions, numbered along a Z curve so neighbours sit together.
	var ids []int64
	for _, s := range segments {
		ids = append(ids, s.from, s.to)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	keys := make([]uint64, len(ids))
	order := make([]uint32, len(ids))
	for i, id := range ids {
		lat, lon, _ := coord(id)
		keys[i] = interleave(uint32(int64(lat)+90_000_000)>>4, uint32(int64(lon)+180_000_000)>>4)
		order[i] = uint32(i)
	}
	sort.Slice(order, func(a, b int) bool { return keys[order[a]] < keys[order[b]] })
	position := make([]uint32, len(ids))
	for rank, i := range order {
		position[i] = uint32(rank)
	}
	junction := func(id int64) (uint32, bool) {
		i, ok := slices.BinarySearch(ids, id)
		if !ok {
			return 0, false
		}
		return position[i], true
	}
	g := &routegraph.Graph{Names: []string{""}}
	g.Bounds = [4]int32{micro(bbox[0]), micro(bbox[1]), micro(bbox[2]), micro(bbox[3])}
	g.NodeLat = make([]int32, len(ids))
	g.NodeLon = make([]int32, len(ids))
	for i, id := range ids {
		lat, lon, _ := coord(id)
		g.NodeLat[position[i]], g.NodeLon[position[i]] = lat, lon
	}
	names := map[string]uint32{"": 0}
	nameOf := func(name string) uint32 {
		if index, ok := names[name]; ok {
			return index
		}
		names[name] = uint32(len(g.Names))
		g.Names = append(g.Names, name)
		return names[name]
	}
	type edge struct {
		source, target uint32
		length         uint32
		speed          [routegraph.Profiles]uint8
		class          uint8
		name, segment  uint32
	}
	var edges []edge
	g.ShapeStart = []uint32{0}
	for index, s := range segments {
		way := ways[s.way]
		for _, point := range s.shape {
			g.ShapeLat = append(g.ShapeLat, point[0])
			g.ShapeLon = append(g.ShapeLon, point[1])
		}
		g.ShapeStart = append(g.ShapeStart, uint32(len(g.ShapeLat)))
		length := uint32(math.Max(1, math.Round(s.length*10)))
		name := nameOf(way.name)
		a, _ := junction(s.from)
		b, _ := junction(s.to)
		if way.speed[0] != ([routegraph.Profiles]uint8{}) {
			edges = append(edges, edge{a, b, length, way.speed[0], way.class, name, uint32(index)})
		}
		if way.speed[1] != ([routegraph.Profiles]uint8{}) {
			edges = append(edges, edge{b, a, length, way.speed[1], way.class, name, uint32(index) | routegraph.Reversed})
		}
	}
	sort.SliceStable(edges, func(i, j int) bool { return edges[i].source < edges[j].source })
	g.FirstEdge = make([]uint32, len(ids)+1)
	for _, e := range edges {
		g.FirstEdge[e.source+1]++
		g.Target = append(g.Target, e.target)
		g.Length = append(g.Length, e.length)
		for p := 0; p < routegraph.Profiles; p++ {
			g.Speed[p] = append(g.Speed[p], e.speed[p])
		}
		g.Class = append(g.Class, e.class)
		g.Name = append(g.Name, e.name)
		g.Segment = append(g.Segment, e.segment)
	}
	for i := 1; i < len(g.FirstEdge); i++ {
		g.FirstEdge[i] += g.FirstEdge[i-1]
	}
	for p := range g.Speed {
		if g.Speed[p] == nil {
			g.Speed[p] = []uint8{}
		}
	}
	if g.Target == nil {
		g.Target, g.Length, g.Class, g.Name, g.Segment = []uint32{}, []uint32{}, []uint8{}, []uint32{}, []uint32{}
	}
	// Restrictions name ways; the graph names the segments that touch the
	// via junction.
	wayIndex := make(map[int64]int, len(ways))
	for i, way := range ways {
		wayIndex[way.id] = i
	}
	touching := func(way int64, via int64) (uint32, bool) {
		w, ok := wayIndex[way]
		if !ok {
			return 0, false
		}
		for _, s := range waySegments[w] {
			if segments[s].from == via || segments[s].to == via {
				return uint32(s), true
			}
		}
		return 0, false
	}
	for _, r := range restrictions {
		via, ok := junction(r.via)
		if !ok {
			continue
		}
		from, okFrom := touching(r.from, r.via)
		to, okTo := touching(r.to, r.via)
		if okFrom && okTo {
			g.Restrictions = append(g.Restrictions, routegraph.Restriction{Via: via, From: from, To: to, Only: r.only})
		}
	}
	return g
}

// interleave makes a Z-order key from two coordinates.
func interleave(a, b uint32) uint64 {
	var key uint64
	for i := 0; i < 32; i++ {
		key |= uint64(a>>i&1)<<(2*i+1) | uint64(b>>i&1)<<(2*i)
	}
	return key
}

// distance is the great-circle distance in metres between two points in
// microdegrees.
func distance(a, b [2]int32) float64 {
	const r = 6371008.8
	lat1, lat2 := float64(a[0])/1e6*math.Pi/180, float64(b[0])/1e6*math.Pi/180
	dLat, dLon := lat2-lat1, float64(b[1]-a[1])/1e6*math.Pi/180
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

// ── Addresses and points of interest ───────────────────────────────────

// osmKinds are the points of interest the index keeps, by tag, with their
// Finnish and English names and a rank.
var osmKinds = []struct {
	key, value, fi, en string
	rank               int
}{
	{"amenity", "shelter", "Laavu tai kota", "Shelter", 3},
	{"tourism", "wilderness_hut", "Autiotupa", "Wilderness hut", 3},
	{"tourism", "alpine_hut", "Tupa", "Hut", 3},
	{"tourism", "camp_site", "Leirintäalue", "Camp site", 3},
	{"leisure", "firepit", "Tulentekopaikka", "Fireplace", 2},
	{"amenity", "drinking_water", "Juomavesi", "Drinking water", 2},
	{"natural", "spring", "Lähde", "Spring", 2},
	{"amenity", "toilets", "WC", "Toilets", 1},
	{"tourism", "viewpoint", "Näköalapaikka", "Viewpoint", 2},
	{"natural", "peak", "Huippu", "Peak", 2},
	{"amenity", "hospital", "Sairaala", "Hospital", 5},
	{"amenity", "clinic", "Terveysasema", "Clinic", 4},
	{"amenity", "doctors", "Lääkäri", "Doctor", 3},
	{"amenity", "pharmacy", "Apteekki", "Pharmacy", 4},
	{"amenity", "fire_station", "Paloasema", "Fire station", 4},
	{"amenity", "police", "Poliisi", "Police", 4},
	{"amenity", "fuel", "Polttoaineasema", "Fuel station", 3},
	{"amenity", "charging_station", "Latausasema", "Charging station", 2},
	{"shop", "supermarket", "Ruokakauppa", "Supermarket", 3},
	{"shop", "convenience", "Lähikauppa", "Convenience store", 2},
	{"shop", "hardware", "Rautakauppa", "Hardware store", 2},
	{"shop", "doityourself", "Rautakauppa", "Hardware store", 2},
	{"amenity", "restaurant", "Ravintola", "Restaurant", 2},
	{"amenity", "cafe", "Kahvila", "Café", 2},
	{"amenity", "school", "Koulu", "School", 3},
	{"amenity", "library", "Kirjasto", "Library", 3},
	{"amenity", "place_of_worship", "Kirkko tai rukoushuone", "Place of worship", 3},
	{"amenity", "townhall", "Kunnantalo", "Town hall", 4},
	{"amenity", "bus_station", "Linja-autoasema", "Bus station", 4},
	{"railway", "station", "Rautatieasema", "Railway station", 5},
	{"amenity", "parking", "Pysäköinti", "Parking", 1},
	{"tourism", "hotel", "Hotelli", "Hotel", 2},
	{"tourism", "museum", "Museo", "Museum", 3},
	{"emergency", "defibrillator", "Sydäniskuri", "Defibrillator", 2},
	{"emergency", "assembly_point", "Kokoontumispaikka", "Assembly point", 2},
	{"amenity", "shelter_emergency", "Väestönsuoja", "Civil defence shelter", 3},
}

const addressKind = "address"

func placeFromTags(tags osm.Tags) (osmPlace, bool) {
	name := tags.Find("name")
	for _, kind := range osmKinds {
		if tags.Find(kind.key) == kind.value {
			if name == "" {
				name = kind.en
			}
			return osmPlace{name: name, kind: kind.key + "=" + kind.value, area: tags.Find("addr:city"), rank: kind.rank}, true
		}
	}
	street, number := tags.Find("addr:street"), tags.Find("addr:housenumber")
	if street != "" && number != "" {
		return osmPlace{name: street + " " + number, kind: addressKind, area: tags.Find("addr:city")}, true
	}
	return osmPlace{}, false
}

// writeOSMPlaces writes the addresses and points of interest in the place
// index schema of the mml-places family.
func writeOSMPlaces(ctx context.Context, output, buildID, attribution string, places []osmPlace) error {
	out, err := sql.Open("sqlite3", output)
	if err != nil {
		return err
	}
	defer out.Close()
	out.SetMaxOpenConns(1)
	for _, statement := range []string{
		"PRAGMA journal_mode=OFF", "PRAGMA synchronous=OFF",
		"CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)",
		"CREATE TABLE kinds(code INTEGER PRIMARY KEY, fi TEXT NOT NULL, en TEXT NOT NULL)",
		"CREATE TABLE areas(code INTEGER PRIMARY KEY, fi TEXT NOT NULL, sv TEXT NOT NULL)",
		"CREATE TABLE places(id INTEGER PRIMARY KEY, name TEXT NOT NULL, names TEXT NOT NULL, kind INTEGER, area INTEGER, lat REAL NOT NULL, lon REAL NOT NULL, rank INTEGER NOT NULL, elevation INTEGER)",
		`CREATE VIRTUAL TABLE places_fts USING fts5(name, names, content='places', content_rowid='id', tokenize='unicode61 remove_diacritics 2', prefix='2 3 4')`,
	} {
		if _, err := out.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	tx, err := out.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for key, value := range map[string]string{"schema": strconv.Itoa(placesSchema), "build_id": buildID, "source": "OpenStreetMap", "attribution": attribution} {
		if _, err := tx.ExecContext(ctx, "INSERT INTO meta VALUES (?, ?)", key, value); err != nil {
			return err
		}
	}
	kinds := map[string]int{addressKind: 1}
	if _, err := tx.ExecContext(ctx, "INSERT INTO kinds VALUES (1, 'Osoite', 'Address')"); err != nil {
		return err
	}
	for i, kind := range osmKinds {
		code := i + 2
		if _, seen := kinds[kind.key+"="+kind.value]; seen {
			continue
		}
		kinds[kind.key+"="+kind.value] = code
		if _, err := tx.ExecContext(ctx, "INSERT INTO kinds VALUES (?, ?, ?)", code, kind.fi, kind.en); err != nil {
			return err
		}
	}
	areas := map[string]int{}
	insert, err := tx.PrepareContext(ctx, "INSERT INTO places VALUES (?, ?, '', ?, ?, ?, ?, ?, NULL)")
	if err != nil {
		return err
	}
	defer insert.Close()
	for i, place := range places {
		var area any
		if place.area != "" {
			code, ok := areas[place.area]
			if !ok {
				code = len(areas) + 1
				areas[place.area] = code
				if _, err := tx.ExecContext(ctx, "INSERT INTO areas VALUES (?, ?, ?)", code, place.area, place.area); err != nil {
					return err
				}
			}
			area = code
		}
		if _, err := insert.ExecContext(ctx, i+1, place.name, kinds[place.kind], area, math.Round(place.lat*1e6)/1e6, math.Round(place.lon*1e6)/1e6, place.rank); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO places_fts(places_fts) VALUES('rebuild')"); err != nil {
		return err
	}
	// Points of interest along a route are found by rank and latitude.
	if _, err := tx.ExecContext(ctx, "CREATE INDEX places_rank_lat ON places(rank, lat)"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = out.ExecContext(ctx, "VACUUM")
	return err
}

// ── Heights ────────────────────────────────────────────────────────────

// sampleHeights gives every junction and shape point of g a height from the
// recipe's height model: GDAL warps the model's tiles over the bbox to a
// WGS84 grid, read here and sampled bilinearly. The National Land Survey's
// model holds decimetres. Sea and gaps are 0 m.
func sampleHeights(ctx context.Context, root, workdir string, b *catalog.BuildSpec, bbox [4]float64, g *routegraph.Graph) error {
	base, tiles := strings.TrimSuffix(b.Config["dem"], "/"), strings.Split(b.Config["dem_tiles"], ",")
	if base == "" || len(tiles) == 0 || tiles[0] == "" {
		return nil
	}
	// About 28 m cells for a region, 55 m for the whole country.
	latStep := 0.00025
	if (bbox[2]-bbox[0])*(bbox[3]-bbox[1]) > 10 {
		latStep = 0.0005
	}
	lonStep := latStep * 2
	// GDAL_DISABLE_READDIR_ON_OPEN must stay unset: with it the warp of the
	// tile mosaic silently writes nothing.
	config := []string{"--config", "VSI_CACHE", "TRUE", "--config", "CPL_VSIL_CURL_CHUNK_SIZE", "1048576", "--config", "GDAL_HTTP_MAX_RETRY", "4"}
	vrt, grid := filepath.Join(workdir, "dem.vrt"), filepath.Join(workdir, "dem.bil")
	args := append([]string{"-q", "-overwrite"}, config...)
	args = append(args, vrt)
	for _, tile := range tiles {
		args = append(args, "/vsicurl/"+base+"/"+strings.TrimSpace(tile)+"_DEM2.TIF")
	}
	slog.Info("height model: listing tiles", "tiles", len(tiles))
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "gdalbuildvrt", args); err != nil {
		return err
	}
	slog.Info("height model: warping", "cell_degrees", latStep)
	args = append([]string{"-q", "-overwrite"}, config...)
	args = append(args, "-t_srs", "EPSG:4326", "-te", fmt.Sprint(bbox[0]), fmt.Sprint(bbox[1]), fmt.Sprint(bbox[2]), fmt.Sprint(bbox[3]),
		"-tr", fmt.Sprint(lonStep), fmt.Sprint(latStep), "-r", "bilinear", "-ot", "Int16", "-dstnodata", "-32768",
		"-wo", "NUM_THREADS=ALL_CPUS", "-multi", "-of", "EHdr", vrt, grid)
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "gdalwarp", args); err != nil {
		return err
	}
	defer func() {
		for _, name := range []string{"dem.vrt", "dem.bil", "dem.hdr", "dem.prj", "dem.bil.aux.xml"} {
			_ = os.Remove(filepath.Join(workdir, name))
		}
	}()
	data, err := os.ReadFile(grid)
	if err != nil {
		return err
	}
	// The grid's size and byte order are in GDAL's header beside it.
	header, err := os.ReadFile(filepath.Join(workdir, "dem.hdr"))
	if err != nil {
		return err
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(header), "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			fields[strings.ToUpper(key)] = strings.TrimSpace(value)
		}
	}
	rows, _ := strconv.Atoi(fields["NROWS"])
	cols, _ := strconv.Atoi(fields["NCOLS"])
	if fields["BYTEORDER"] != "I" || rows == 0 || cols == 0 || len(data) != rows*cols*2 {
		return fmt.Errorf("height grid is %d bytes, want %d × %d cells", len(data), rows, cols)
	}
	cell := func(r, c int) (float64, bool) {
		if r < 0 || c < 0 || r >= rows || c >= cols {
			return 0, false
		}
		v := int16(uint16(data[2*(r*cols+c)]) | uint16(data[2*(r*cols+c)+1])<<8)
		return float64(v), v != -32768
	}
	sample := func(lat, lon int32) int16 {
		x := (float64(lon)/1e6-bbox[0])/lonStep - 0.5
		y := (bbox[3]-float64(lat)/1e6)/latStep - 0.5
		c0, r0 := int(math.Floor(x)), int(math.Floor(y))
		fx, fy := x-float64(c0), y-float64(r0)
		var sum, weight float64
		for _, k := range [4][3]float64{{0, 0, (1 - fx) * (1 - fy)}, {0, 1, fx * (1 - fy)}, {1, 0, (1 - fx) * fy}, {1, 1, fx * fy}} {
			if v, ok := cell(r0+int(k[0]), c0+int(k[1])); ok && k[2] > 0 {
				sum += v * k[2]
				weight += k[2]
			}
		}
		if weight == 0 {
			return 0
		}
		return int16(math.Round(sum / weight / 10))
	}
	g.Elevation = make([]int16, g.Nodes())
	for i := range g.Elevation {
		g.Elevation[i] = sample(g.NodeLat[i], g.NodeLon[i])
	}
	g.ShapeElevation = make([]int16, len(g.ShapeLat))
	for i := range g.ShapeElevation {
		g.ShapeElevation[i] = sample(g.ShapeLat[i], g.ShapeLon[i])
	}
	return nil
}
