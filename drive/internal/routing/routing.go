// Package routing answers routes on the drive's routing graphs, listed in
// .svalbard/maps.json and built by the host's osm-routing family.
package routing

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkronstrom/svalbard/lib/routegraph"
)

// Graph is one routing graph the host listed.
type Graph struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Listed reads the routing graphs in root's maps.json whose files are
// present directly under maps/.
func Listed(root string) []Graph {
	data, err := os.ReadFile(filepath.Join(root, ".svalbard", "maps.json"))
	if err != nil || len(data) > 4<<20 {
		return nil
	}
	var list struct {
		Routing []Graph `json:"routing"`
	}
	if json.Unmarshal(data, &list) != nil {
		return nil
	}
	var present []Graph
	for _, graph := range list.Routing {
		dir, file := path.Split(graph.Path)
		if dir != "maps/" || file == "" || strings.HasPrefix(file, ".") || !filepath.IsLocal(file) {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, "maps", file)); err == nil && info.Mode().IsRegular() {
			present = append(present, graph)
		}
	}
	return present
}

// Profiles by name.
var Profiles = map[string]int{"foot": routegraph.Foot, "bike": routegraph.Bike, "car": routegraph.Car}

var travel = map[int]string{routegraph.Foot: "on foot", routegraph.Bike: "by bike", routegraph.Car: "by car"}

// Result is a route and the graph that answered it.
type Result struct {
	*routegraph.Route
	Profile string `json:"profile"`
	Source  string `json:"source"`
}

// Service keeps graphs loaded between routes and loads one again when its
// file changes, so an update or removal takes effect without a restart.
type Service struct {
	root   string
	mu     sync.Mutex
	loaded map[string]*loadedGraph
}

type loadedGraph struct {
	router  *routegraph.Router
	bounds  [4]int32
	size    int64
	modTime time.Time
}

func NewService(root string) *Service {
	return &Service{root: root, loaded: map[string]*loadedGraph{}}
}

func (s *Service) load(graph Graph) (*loadedGraph, error) {
	file := filepath.Join(s.root, "maps", path.Base(graph.Path))
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.loaded[file]; current != nil && current.size == info.Size() && current.modTime.Equal(info.ModTime()) {
		return current, nil
	}
	delete(s.loaded, file)
	g, err := routegraph.Open(file)
	if errors.Is(err, routegraph.ErrVersion) {
		return nil, fmt.Errorf("%s was built by a newer Svalbard. Update Svalbard on this drive to route with it", graph.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", graph.Name, err)
	}
	loaded := &loadedGraph{router: routegraph.NewRouter(g), bounds: g.Bounds, size: info.Size(), modTime: info.ModTime()}
	s.loaded[file] = loaded
	return loaded, nil
}

func covers(bounds [4]int32, p routegraph.Point) bool {
	lat, lon := int32(p.Lat*1e6), int32(p.Lon*1e6)
	return lon >= bounds[0] && lon <= bounds[2] && lat >= bounds[1] && lat <= bounds[3]
}

// Route finds the fastest route through points with the named profile, on
// the smallest listed graph that covers them all. Its errors are sentences
// for the person routing.
func (s *Service) Route(profile string, points []routegraph.Point) (*Result, error) {
	p, ok := Profiles[profile]
	if !ok {
		return nil, fmt.Errorf("choose foot, bike or car")
	}
	if len(points) < 2 || len(points) > 25 {
		return nil, fmt.Errorf("a route goes through 2 to 25 points")
	}
	graphs := Listed(s.root)
	if len(graphs) == 0 {
		return nil, fmt.Errorf("no routing data on this drive. Add routes with the Svalbard host: svalbard add osm-routing-uusimaa")
	}
	// Choose by the files' headers; load only the chosen graph.
	var chosenGraph *Graph
	area := int64(-1)
	var problems []string
	for i, graph := range graphs {
		info, err := routegraph.ReadInfo(filepath.Join(s.root, "maps", path.Base(graph.Path)))
		if errors.Is(err, routegraph.ErrVersion) {
			problems = append(problems, graph.Name+" was built by a newer Svalbard. Update Svalbard on this drive to route with it")
			continue
		}
		if err != nil {
			problems = append(problems, graph.Name+" cannot be read: "+err.Error())
			continue
		}
		all := true
		for _, point := range points {
			all = all && covers(info.Bounds, point)
		}
		size := int64(info.Bounds[2]-info.Bounds[0]) * int64(info.Bounds[3]-info.Bounds[1])
		if all && (area < 0 || size < area) {
			chosenGraph, area = &graphs[i], size
		}
	}
	if chosenGraph == nil {
		if len(problems) > 0 {
			return nil, errors.New(strings.Join(problems, "; "))
		}
		names := make([]string, len(graphs))
		for i, graph := range graphs {
			names[i] = graph.Name
		}
		return nil, fmt.Errorf("no routing data covers all these points (this drive has %s). Add osm-routing-finland with the Svalbard host for the whole country", strings.Join(names, ", "))
	}
	chosen, err := s.load(*chosenGraph)
	if err != nil {
		return nil, err
	}
	source := chosenGraph.Name
	route, err := chosen.router.Route(points, p)
	switch {
	case errors.Is(err, routegraph.ErrNoRoad):
		// Say which point: the first one the router could not place.
		for i, point := range points {
			if _, snapErr := chosen.router.Snap(point, p); snapErr != nil {
				return nil, fmt.Errorf("point %d is more than %d km from a road you can use %s", i+1, routegraph.SnapRadius/1000, travel[p])
			}
		}
		return nil, fmt.Errorf("a point is too far from a road you can use %s", travel[p])
	case errors.Is(err, routegraph.ErrNoPath):
		return nil, fmt.Errorf("no path between these points %s", travel[p])
	case err != nil:
		return nil, err
	}
	return &Result{Route: route, Profile: profile, Source: source}, nil
}
