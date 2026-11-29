package routegraph

import (
	"container/heap"
	"errors"
	"math"
)

// Point is a WGS84 position in degrees.
type Point struct{ Lat, Lon float64 }

// Snap is where a point meets the nearest road a profile may use.
type Snap struct {
	Edge     int     // the directed edge the point lies on
	Along    float64 // metres from the edge's source node
	At       Point   // the point on the road
	Distance float64 // metres from the given point to At
}

// Step is one stretch of a route along the same road.
type Step struct {
	Name     string  `json:"name"`
	Class    string  `json:"class"`
	Turn     string  `json:"turn"`
	Length   float64 `json:"length"`
	Duration float64 `json:"duration"`
	At       Point   `json:"at"`
}

// Route is the way from the first point to the last through the others.
type Route struct {
	Geometry [][2]float64 `json:"geometry"` // longitude, latitude
	Length   float64      `json:"length"`   // metres
	Duration float64      `json:"duration"` // seconds
	Steps    []Step       `json:"steps"`
	// Snaps are the metres from each given point to the road it joined.
	Snaps []float64 `json:"snaps"`
	// Climb and Descent are the metres up and down, and Profile the height
	// along the route as [metres from the start, metres above the sea], when
	// the graph has heights.
	Climb   float64      `json:"climb,omitempty"`
	Descent float64      `json:"descent,omitempty"`
	Profile [][2]float64 `json:"profile,omitempty"`
	// track keeps the hysteresis reference for climb and descent.
	track *heightTrack
}

// heightTrack counts climb and descent with a 3 m hysteresis, so the height
// model's noise along a flat road does not add up.
type heightTrack struct {
	ref    float64
	set    bool
	metres float64
}

const heightHysteresis = 3

func (r *Route) addHeight(along, z float64) {
	if r.track == nil {
		r.track = &heightTrack{}
	}
	t := r.track
	if !t.set {
		t.ref, t.set = z, true
	} else if z-t.ref >= heightHysteresis {
		r.Climb += z - t.ref
		t.ref = z
	} else if t.ref-z >= heightHysteresis {
		r.Descent += t.ref - z
		t.ref = z
	}
	if n := len(r.Profile); n == 0 || along-r.Profile[n-1][0] >= 10 {
		r.Profile = append(r.Profile, [2]float64{math.Round(along), math.Round(z)})
	}
}

var (
	ErrNoRoad = errors.New("no road for this way of travel near the point")
	ErrNoPath = errors.New("no path between the points for this way of travel")
)

// SnapRadius is how far from a road a point may be, in metres.
const SnapRadius = 3000

// Router answers routes on one graph.
type Router struct {
	g        *Graph
	cell     float64 // grid cell size in degrees of latitude
	grid     map[[2]int32][]uint32
	restrict map[uint32][]Restriction
	reverse  []int32 // each edge's opposite edge, or -1
	// fastest is each profile's top speed in the graph, in metres a second:
	// the A* estimate divides distance by it, so it never overestimates.
	fastest [Profiles]float64
}

// NewRouter indexes g for snapping and turn restrictions.
func NewRouter(g *Graph) *Router {
	r := &Router{g: g, cell: 0.01, grid: map[[2]int32][]uint32{}, restrict: map[uint32][]Restriction{}}
	for _, rule := range g.Restrictions {
		r.restrict[rule.Via] = append(r.restrict[rule.Via], rule)
	}
	for p := 0; p < Profiles; p++ {
		top := uint8(1)
		for _, speed := range g.Speed[p] {
			top = max(top, speed)
		}
		r.fastest[p] = float64(top) / 3.6
	}
	r.reverse = make([]int32, g.Edges())
	for e := range r.reverse {
		r.reverse[e] = -1
	}
	for u := 0; u < g.Nodes(); u++ {
		for e := g.FirstEdge[u]; e < g.FirstEdge[u+1]; e++ {
			v := g.Target[e]
			for back := g.FirstEdge[v]; back < g.FirstEdge[v+1]; back++ {
				if g.Target[back] == uint32(u) && g.Segment[back]&^Reversed == g.Segment[e]&^Reversed && back != e {
					r.reverse[e] = int32(back)
				}
			}
		}
	}
	// Each segment is indexed once, by its first edge, in every cell its
	// points touch.
	seen := make(map[uint32]bool)
	for e := 0; e < g.Edges(); e++ {
		segment := g.Segment[e] &^ Reversed
		if seen[segment] {
			continue
		}
		seen[segment] = true
		// Every cell the polyline crosses, not only those holding its
		// points: a long straight ferry line has none in between.
		cells := map[[2]int32]bool{}
		points := r.polyline(e)
		for i, p := range points {
			cells[r.cellOf(p)] = true
			if i == 0 {
				continue
			}
			q := points[i-1]
			steps := int(math.Ceil(math.Max(math.Abs(p.Lat-q.Lat)/r.cell, math.Abs(p.Lon-q.Lon)/(2*r.cell)) * 2))
			for k := 1; k < steps; k++ {
				t := float64(k) / float64(steps)
				cells[r.cellOf(Point{q.Lat + (p.Lat-q.Lat)*t, q.Lon + (p.Lon-q.Lon)*t})] = true
			}
		}
		for c := range cells {
			r.grid[c] = append(r.grid[c], uint32(e))
		}
	}
	return r
}

func (r *Router) cellOf(p Point) [2]int32 {
	return [2]int32{int32(math.Floor(p.Lat / r.cell)), int32(math.Floor(p.Lon / r.cell / 2))}
}

func micro(v int32) float64 { return float64(v) / 1e6 }

// heights are the elevations of edge e's polyline points, or nil when the
// graph has none.
func (r *Router) heights(e int) []float64 {
	g := r.g
	if len(g.Elevation) == 0 {
		return nil
	}
	z := []float64{float64(g.Elevation[r.source(e)])}
	segment := g.Segment[e] &^ Reversed
	from, to := int(g.ShapeStart[segment]), int(g.ShapeStart[segment+1])
	shape := func(i int) float64 {
		if len(g.ShapeElevation) == 0 {
			return math.NaN()
		}
		return float64(g.ShapeElevation[i])
	}
	if g.Segment[e]&Reversed == 0 {
		for i := from; i < to; i++ {
			z = append(z, shape(i))
		}
	} else {
		for i := to - 1; i >= from; i-- {
			z = append(z, shape(i))
		}
	}
	return append(z, float64(g.Elevation[g.Target[e]]))
}

// polyline is edge e's points from its source to its target.
func (r *Router) polyline(e int) []Point {
	g := r.g
	source := r.source(e)
	points := []Point{{micro(g.NodeLat[source]), micro(g.NodeLon[source])}}
	segment := g.Segment[e] &^ Reversed
	from, to := int(g.ShapeStart[segment]), int(g.ShapeStart[segment+1])
	if g.Segment[e]&Reversed == 0 {
		for i := from; i < to; i++ {
			points = append(points, Point{micro(g.ShapeLat[i]), micro(g.ShapeLon[i])})
		}
	} else {
		for i := to - 1; i >= from; i-- {
			points = append(points, Point{micro(g.ShapeLat[i]), micro(g.ShapeLon[i])})
		}
	}
	target := g.Target[e]
	return append(points, Point{micro(g.NodeLat[target]), micro(g.NodeLon[target])})
}

// source finds edge e's source node by its position in the edge rows.
func (r *Router) source(e int) int {
	lo, hi := 0, r.g.Nodes()-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if int(r.g.FirstEdge[mid]) <= e {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

// Distance is the great-circle distance in metres.
func Distance(a, b Point) float64 {
	const radius = 6371008.8
	lat1, lat2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dLat, dLon := lat2-lat1, (b.Lon-a.Lon)*math.Pi/180
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * radius * math.Asin(math.Sqrt(math.Min(1, h)))
}

// closest is the point on segment a-b nearest p, as a fraction along it.
func closest(p, a, b Point) (Point, float64) {
	k := math.Cos(p.Lat * math.Pi / 180)
	ax, ay, bx, by, px, py := a.Lon*k, a.Lat, b.Lon*k, b.Lat, p.Lon*k, p.Lat
	dx, dy := bx-ax, by-ay
	t := 0.0
	if d := dx*dx + dy*dy; d > 0 {
		t = math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/d))
	}
	return Point{a.Lat + (b.Lat-a.Lat)*t, a.Lon + (b.Lon-a.Lon)*t}, t
}

// Snap finds the nearest road profile may use, in either direction.
func (r *Router) Snap(p Point, profile int) (Snap, error) {
	best := Snap{Edge: -1, Distance: math.Inf(1)}
	center := r.cellOf(p)
	reach := int32(math.Ceil(SnapRadius / 111000.0 / r.cell))
	for ring := int32(0); ring <= reach; ring++ {
		for dy := -ring; dy <= ring; dy++ {
			for dx := -ring; dx <= ring; dx++ {
				if max(abs(dx), abs(dy)) != ring {
					continue
				}
				for _, edge := range r.grid[[2]int32{center[0] + dy, center[1] + dx}] {
					r.consider(p, int(edge), profile, &best)
				}
			}
		}
		// A cell ring further out cannot hold anything nearer than this.
		if best.Edge >= 0 && best.Distance < float64(ring)*r.cell*111000*0.5 {
			break
		}
	}
	if best.Edge < 0 || best.Distance > SnapRadius {
		return Snap{}, ErrNoRoad
	}
	return best, nil
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (r *Router) consider(p Point, e, profile int, best *Snap) {
	usable := r.g.Speed[profile][e] > 0
	if back := r.reverse[e]; !usable && back >= 0 && r.g.Speed[profile][back] > 0 {
		usable = true
	}
	if !usable {
		return
	}
	points := r.polyline(e)
	along := 0.0
	for i := 1; i < len(points); i++ {
		at, t := closest(p, points[i-1], points[i])
		part := Distance(points[i-1], points[i])
		if d := Distance(p, at); d < best.Distance {
			*best = Snap{Edge: e, Along: along + part*t, At: at, Distance: d}
		}
		along += part
	}
}

// edgeLength is edge e's length in metres.
func (r *Router) edgeLength(e int) float64 { return float64(r.g.Length[e]) / 10 }

// cost is the time in seconds to travel metres along edge e.
func (r *Router) cost(e int, profile int, metres float64) float64 {
	speed := float64(r.g.Speed[profile][e])
	if speed == 0 {
		return math.Inf(1)
	}
	return metres / (speed / 3.6)
}

type entry struct {
	node     int
	priority float64
	index    int
}
type queue []*entry

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i].priority < q[j].priority }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i]; q[i].index, q[j].index = i, j }
func (q *queue) Push(x any)        { e := x.(*entry); e.index = len(*q); *q = append(*q, e) }
func (q *queue) Pop() any          { old := *q; e := old[len(old)-1]; *q = old[:len(old)-1]; return e }

// leg finds the fastest way from snap a to snap b: a list of whole edges,
// with how the route enters a's edge and leaves along b's.
type leg struct {
	edges        []int
	startEdge    int     // the edge the route starts on (a's edge or its reverse)
	startAlong   float64 // metres into startEdge where it starts
	endEdge      int
	endAlong     float64
	direct       bool // a and b are on the same edge, b ahead of a
	cost, metres float64
}

func (r *Router) leg(a, b Snap, profile int) (leg, error) {
	g := r.g
	// The ways out of a: along its edge to the edge's target, or along the
	// reverse edge back to its source.
	type start struct {
		edge  int
		along float64
	}
	var starts []start
	if g.Speed[profile][a.Edge] > 0 {
		starts = append(starts, start{a.Edge, a.Along})
	}
	if back := r.reverse[a.Edge]; back >= 0 && g.Speed[profile][back] > 0 {
		starts = append(starts, start{int(back), r.edgeLength(a.Edge) - a.Along})
	}
	// The ways into b: from its edge's source along the edge, or from its
	// target along the reverse edge.
	type finish struct {
		edge  int
		along float64
	}
	var finishes []finish
	if g.Speed[profile][b.Edge] > 0 {
		finishes = append(finishes, finish{b.Edge, b.Along})
	}
	if back := r.reverse[b.Edge]; back >= 0 && g.Speed[profile][back] > 0 {
		finishes = append(finishes, finish{int(back), r.edgeLength(b.Edge) - b.Along})
	}
	best := leg{cost: math.Inf(1)}
	// On the same road, going straight there may be fastest.
	for _, s := range starts {
		for _, f := range finishes {
			if s.edge == f.edge && f.along >= s.along {
				metres := f.along - s.along
				if c := r.cost(s.edge, profile, metres); c < best.cost {
					best = leg{startEdge: s.edge, startAlong: s.along, endEdge: f.edge, endAlong: f.along, direct: true, cost: c, metres: metres}
				}
			}
		}
	}
	target := Point{b.At.Lat, b.At.Lon}
	estimate := func(n int) float64 {
		return Distance(Point{micro(g.NodeLat[n]), micro(g.NodeLon[n])}, target) / r.fastest[profile]
	}
	// The search runs over directed edges, not junctions: which turns are
	// allowed at a junction depends on the edge the route arrived by, so a
	// slower arrival must not be discarded for a faster one that may not
	// turn where the route needs to. A state is "at the end of edge e".
	dist := map[int]float64{}
	prev := map[int]int{} // edge -> the edge before it (-1 for a start)
	alongOf := map[int]float64{}
	q := &queue{}
	for _, s := range starts {
		c := r.cost(s.edge, profile, r.edgeLength(s.edge)-s.along)
		if old, ok := dist[s.edge]; !ok || c < old {
			dist[s.edge], prev[s.edge], alongOf[s.edge] = c, -1, s.along
			heap.Push(q, &entry{node: s.edge, priority: c + estimate(int(g.Target[s.edge]))})
		}
	}
	ends := map[int][]finish{}
	for _, f := range finishes {
		ends[r.source(f.edge)] = append(ends[r.source(f.edge)], f)
	}
	lastEdge, endEdge := -1, -1
	done := map[int]bool{}
	for q.Len() > 0 {
		top := heap.Pop(q).(*entry)
		e := top.node
		if done[e] {
			continue
		}
		if top.priority >= best.cost {
			break
		}
		done[e] = true
		u := int(g.Target[e])
		rules := r.rules(u, profile)
		for _, f := range ends[u] {
			if !r.turnAllowed(rules, e, f.edge) {
				continue
			}
			if c := dist[e] + r.cost(f.edge, profile, f.along); c < best.cost {
				best.cost, lastEdge, endEdge = c, e, f.edge
				best.endEdge, best.endAlong, best.direct = f.edge, f.along, false
			}
		}
		for next := int(g.FirstEdge[u]); next < int(g.FirstEdge[u+1]); next++ {
			if g.Speed[profile][next] == 0 || !r.turnAllowed(rules, e, next) {
				continue
			}
			c := dist[e] + r.cost(next, profile, r.edgeLength(next))
			if old, ok := dist[next]; !ok || c < old {
				dist[next], prev[next] = c, e
				heap.Push(q, &entry{node: next, priority: c + estimate(int(g.Target[next]))})
			}
		}
	}
	if math.IsInf(best.cost, 1) {
		return leg{}, ErrNoPath
	}
	if best.direct {
		return best, nil
	}
	// Walk back from the last edge to the start edge; the edges between are
	// travelled whole.
	var path []int
	for e := lastEdge; e >= 0; e = prev[e] {
		path = append(path, e)
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	best.startEdge = path[0]
	best.startAlong = alongOf[path[0]]
	best.edges = path[1:]
	best.endEdge = endEdge
	best.metres = r.edgeLength(best.startEdge) - best.startAlong + best.endAlong
	for _, e := range best.edges {
		best.metres += r.edgeLength(e)
	}
	return best, nil
}

// rules are the turn restrictions at junction u that bind profile: they
// bind vehicles; people on foot may turn anywhere.
func (r *Router) rules(u, profile int) []Restriction {
	if profile == Foot {
		return nil
	}
	return r.restrict[uint32(u)]
}

// turnAllowed applies the turn restrictions at a junction to leaving by
// edge next after arriving by edge from.
func (r *Router) turnAllowed(rules []Restriction, from, next int) bool {
	if len(rules) == 0 {
		return true
	}
	in, out := r.g.Segment[from]&^Reversed, r.g.Segment[next]&^Reversed
	for _, rule := range rules {
		if rule.From != in {
			continue
		}
		if rule.Only && rule.To != out {
			return false
		}
		if !rule.Only && rule.To == out {
			return false
		}
	}
	return true
}

// Route finds the fastest way through points for profile.
func (r *Router) Route(points []Point, profile int) (*Route, error) {
	if len(points) < 2 {
		return nil, errors.New("a route needs a start and an end")
	}
	if profile < 0 || profile >= Profiles {
		return nil, errors.New("unknown way of travel")
	}
	snaps := make([]Snap, len(points))
	route := &Route{}
	for i, p := range points {
		s, err := r.Snap(p, profile)
		if err != nil {
			return nil, err
		}
		snaps[i] = s
		route.Snaps = append(route.Snaps, math.Round(s.Distance))
	}
	for i := 1; i < len(snaps); i++ {
		l, err := r.leg(snaps[i-1], snaps[i], profile)
		if err != nil {
			return nil, err
		}
		r.append(route, l, profile)
	}
	route.Length = math.Round(route.Length)
	route.Duration = math.Round(route.Duration)
	route.Climb = math.Round(route.Climb)
	route.Descent = math.Round(route.Descent)
	route.Profile = thin(route.Profile, 400)
	route.track = nil
	return route, nil
}

// append adds a leg's geometry, length, time and steps to route.
func (r *Router) append(route *Route, l leg, profile int) {
	type piece struct {
		edge     int
		from, to float64 // metres along the edge
	}
	var pieces []piece
	if l.direct {
		pieces = []piece{{l.startEdge, l.startAlong, l.endAlong}}
	} else {
		pieces = append(pieces, piece{l.startEdge, l.startAlong, r.edgeLength(l.startEdge)})
		for _, e := range l.edges {
			pieces = append(pieces, piece{e, 0, r.edgeLength(e)})
		}
		pieces = append(pieces, piece{l.endEdge, 0, l.endAlong})
	}
	for _, p := range pieces {
		// A start or end exactly at a junction leaves a piece of nothing.
		metres := p.to - p.from
		if metres < 0.5 {
			continue
		}
		line, heights := cutHeights(r.polyline(p.edge), r.heights(p.edge), p.from, p.to)
		duration := r.cost(p.edge, profile, metres)
		if heights != nil {
			along := route.Length
			for i, z := range heights {
				if i > 0 {
					along += Distance(line[i-1], line[i])
				}
				if !math.IsNaN(z) {
					route.addHeight(along, z)
				}
			}
		}
		name := r.g.Names[r.g.Name[p.edge]]
		class := ClassNames[r.g.Class[p.edge]]
		last := len(route.Steps) - 1
		if last >= 0 && route.Steps[last].Name == name && route.Steps[last].Class == class {
			route.Steps[last].Length += metres
			route.Steps[last].Duration += duration
		} else {
			turn := "depart"
			if len(route.Geometry) > 1 && len(line) > 1 {
				turn = turnName(route.Geometry[len(route.Geometry)-2], route.Geometry[len(route.Geometry)-1], [2]float64{line[1].Lon, line[1].Lat})
			}
			route.Steps = append(route.Steps, Step{Name: name, Class: class, Turn: turn, Length: metres, Duration: duration, At: line[0]})
		}
		for i, p := range line {
			if i == 0 && len(route.Geometry) > 0 {
				continue
			}
			route.Geometry = append(route.Geometry, [2]float64{round6(p.Lon), round6(p.Lat)})
		}
		route.Length += metres
		route.Duration += duration
	}
	for i := range route.Steps {
		route.Steps[i].Length = math.Round(route.Steps[i].Length)
		route.Steps[i].Duration = math.Round(route.Steps[i].Duration)
	}
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// cut is the part of a polyline between from and to metres along it.
func cut(points []Point, from, to float64) []Point {
	var out []Point
	along := 0.0
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		part := Distance(a, b)
		next := along + part
		at := func(m float64) Point {
			if part == 0 {
				return a
			}
			t := (m - along) / part
			return Point{a.Lat + (b.Lat-a.Lat)*t, a.Lon + (b.Lon-a.Lon)*t}
		}
		if next >= from && along <= to {
			if len(out) == 0 {
				out = append(out, at(math.Max(from, along)))
			}
			if next <= to {
				out = append(out, b)
			} else {
				out = append(out, at(to))
				break
			}
		}
		along = next
	}
	if len(out) == 0 {
		out = []Point{points[0], points[len(points)-1]}
	}
	return out
}

// cutHeights cuts a polyline like cut and interpolates its heights, which
// may be nil.
func cutHeights(points []Point, heights []float64, from, to float64) ([]Point, []float64) {
	line := cut(points, from, to)
	if heights == nil {
		return line, nil
	}
	// The height at a distance along the full polyline.
	at := func(m float64) float64 {
		along := 0.0
		for i := 1; i < len(points); i++ {
			part := Distance(points[i-1], points[i])
			if along+part >= m || i == len(points)-1 {
				t := 0.0
				if part > 0 {
					t = math.Max(0, math.Min(1, (m-along)/part))
				}
				a, b := heights[i-1], heights[i]
				if math.IsNaN(a) {
					return b
				}
				if math.IsNaN(b) {
					return a
				}
				return a + (b-a)*t
			}
			along += part
		}
		return heights[0]
	}
	z := make([]float64, len(line))
	along := from
	for i := range line {
		if i > 0 {
			along += Distance(line[i-1], line[i])
		}
		z[i] = at(along)
	}
	return line, z
}

// thin keeps at most n points of a profile, evenly spread.
func thin(profile [][2]float64, n int) [][2]float64 {
	if len(profile) <= n {
		return profile
	}
	out := make([][2]float64, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, profile[i*(len(profile)-1)/(n-1)])
	}
	return out
}

// turnName says how the route turns at b, coming from a and going to c.
func turnName(a, b, c [2]float64) string {
	bearing := func(p, q [2]float64) float64 {
		k := math.Cos(p[1] * math.Pi / 180)
		return math.Atan2((q[0]-p[0])*k, q[1]-p[1]) * 180 / math.Pi
	}
	delta := math.Mod(bearing(b, c)-bearing(a, b)+540, 360) - 180
	switch {
	case math.Abs(delta) < 20:
		return "straight"
	case delta >= 20 && delta < 60:
		return "slight right"
	case delta >= 60 && delta < 140:
		return "right"
	case delta >= 140:
		return "sharp right"
	case delta <= -20 && delta > -60:
		return "slight left"
	case delta <= -60 && delta > -140:
		return "left"
	default:
		return "sharp left"
	}
}

// ClassNames name the road classes for directions.
var ClassNames = map[uint8]string{
	ClassOther: "road", ClassMotorway: "motorway", ClassTrunk: "trunk road", ClassPrimary: "main road",
	ClassSecondary: "regional road", ClassTertiary: "local road", ClassResidential: "street", ClassService: "service road",
	ClassTrack: "track", ClassPath: "path", ClassCycleway: "cycleway", ClassFootway: "footway", ClassSteps: "steps", ClassFerry: "ferry",
}
