// Package routegraph is the drive's offline routing graph: its file format,
// shared by the host that builds it from OpenStreetMap and the drive that
// routes on it, and the router.
//
// A graph holds junctions as nodes and the road between two junctions as a
// pair of directed edges. Each edge has a travel speed per profile (0 where
// the profile may not use it, which also makes one-way streets one-way), a
// road class and a name for directions, and the segment whose shape points
// draw it. Turn restrictions are rules at a via node between two segments.
//
// The file is little-endian: a header, then each array in the order of the
// Graph fields, each prefixed by its element count.
package routegraph

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// Magic and Version identify the file. A reader refuses another version.
const (
	Magic   = "SVROUTE\x00"
	Version = 1
)

// Profiles, in the order of Graph.Speed.
const (
	Foot = iota
	Bike
	Car
	Profiles
)

var ProfileNames = [Profiles]string{"foot", "bike", "car"}

// Road classes for directions.
const (
	ClassOther uint8 = iota
	ClassMotorway
	ClassTrunk
	ClassPrimary
	ClassSecondary
	ClassTertiary
	ClassResidential
	ClassService
	ClassTrack
	ClassPath
	ClassCycleway
	ClassFootway
	ClassSteps
	ClassFerry
)

// Restriction forbids, or with Only requires, turning at Via from segment
// From onto segment To.
type Restriction struct {
	Via, From, To uint32
	Only          bool
}

// Graph is a routing graph in memory: compressed sparse rows of directed
// edges by source node.
type Graph struct {
	BuildID string
	// Bounds is west, south, east, north in microdegrees.
	Bounds [4]int32

	NodeLat, NodeLon []int32  // microdegrees
	FirstEdge        []uint32 // len nodes+1: node n's edges are FirstEdge[n]..FirstEdge[n+1]

	Target  []uint32
	Length  []uint32 // decimetres
	Speed   [Profiles][]uint8
	Class   []uint8
	Name    []uint32 // index into Names; 0 is no name
	Segment []uint32 // segment index; the top bit marks an edge that runs against the segment's shape

	// Segments' intermediate points, between their two junctions.
	ShapeStart         []uint32 // len segments+1
	ShapeLat, ShapeLon []int32

	Names        []string // Names[0] is ""
	Restrictions []Restriction

	// Elevation in metres per node and per shape point, when the build
	// sampled a height model; empty otherwise.
	Elevation      []int16
	ShapeElevation []int16
}

// Reversed is the top bit of an edge's Segment.
const Reversed = 1 << 31

// Nodes and Edges count the graph.
func (g *Graph) Nodes() int { return len(g.NodeLat) }
func (g *Graph) Edges() int { return len(g.Target) }

// Validate checks that every index points inside its array.
func (g *Graph) Validate() error {
	n, m := g.Nodes(), g.Edges()
	switch {
	case len(g.NodeLon) != n || len(g.FirstEdge) != n+1:
		return errors.New("node arrays differ in length")
	case len(g.FirstEdge) > 0 && (g.FirstEdge[0] != 0 || int(g.FirstEdge[n]) != m):
		return errors.New("edge offsets do not cover the edges")
	case len(g.Length) != m || len(g.Class) != m || len(g.Name) != m || len(g.Segment) != m:
		return errors.New("edge arrays differ in length")
	case len(g.ShapeLat) != len(g.ShapeLon) || len(g.ShapeStart) == 0 || int(g.ShapeStart[len(g.ShapeStart)-1]) != len(g.ShapeLat):
		return errors.New("shape arrays do not match")
	case len(g.Names) == 0 || g.Names[0] != "":
		return errors.New("names must start with the empty name")
	case len(g.Elevation) != 0 && len(g.Elevation) != n,
		len(g.ShapeElevation) != 0 && (len(g.ShapeElevation) != len(g.ShapeLat) || len(g.Elevation) == 0):
		return errors.New("elevations do not match the nodes and shapes")
	}
	for p := range g.Speed {
		if len(g.Speed[p]) != m {
			return errors.New("speed arrays differ in length")
		}
	}
	for i := 0; i < n; i++ {
		if g.FirstEdge[i] > g.FirstEdge[i+1] {
			return errors.New("edge offsets go backwards")
		}
	}
	segments := uint32(len(g.ShapeStart) - 1)
	for e := 0; e < m; e++ {
		if int(g.Target[e]) >= n || int(g.Name[e]) >= len(g.Names) || g.Segment[e]&^Reversed >= segments {
			return fmt.Errorf("edge %d points outside the graph", e)
		}
	}
	for _, r := range g.Restrictions {
		if int(r.Via) >= n || r.From >= segments || r.To >= segments {
			return errors.New("a restriction points outside the graph")
		}
	}
	return nil
}

type header struct {
	Magic   [8]byte
	Version uint32
	BuildID [32]byte
	Bounds  [4]int32
}

// Write stores g in w.
func (g *Graph) Write(w io.Writer) error {
	if err := g.Validate(); err != nil {
		return err
	}
	out := bufio.NewWriterSize(w, 1<<20)
	h := header{Version: Version, Bounds: g.Bounds}
	copy(h.Magic[:], Magic)
	copy(h.BuildID[:], g.BuildID)
	if err := binary.Write(out, binary.LittleEndian, h); err != nil {
		return err
	}
	arrays := []any{g.NodeLat, g.NodeLon, g.FirstEdge, g.Target, g.Length,
		g.Speed[Foot], g.Speed[Bike], g.Speed[Car], g.Class, g.Name, g.Segment,
		g.ShapeStart, g.ShapeLat, g.ShapeLon, g.Elevation, g.ShapeElevation}
	for _, array := range arrays {
		if err := writeArray(out, array); err != nil {
			return err
		}
	}
	if err := binary.Write(out, binary.LittleEndian, uint32(len(g.Names))); err != nil {
		return err
	}
	for _, name := range g.Names {
		if len(name) > 0xffff {
			name = name[:0xffff]
		}
		if err := binary.Write(out, binary.LittleEndian, uint16(len(name))); err != nil {
			return err
		}
		if _, err := out.WriteString(name); err != nil {
			return err
		}
	}
	if err := binary.Write(out, binary.LittleEndian, uint32(len(g.Restrictions))); err != nil {
		return err
	}
	for _, r := range g.Restrictions {
		only := uint32(0)
		if r.Only {
			only = 1
		}
		if err := binary.Write(out, binary.LittleEndian, [4]uint32{r.Via, r.From, r.To, only}); err != nil {
			return err
		}
	}
	return out.Flush()
}

func writeArray(w io.Writer, array any) error {
	length := 0
	switch a := array.(type) {
	case []int32:
		length = len(a)
	case []uint32:
		length = len(a)
	case []uint8:
		length = len(a)
	case []int16:
		length = len(a)
	}
	if err := binary.Write(w, binary.LittleEndian, uint32(length)); err != nil {
		return err
	}
	if length == 0 {
		return nil
	}
	return binary.Write(w, binary.LittleEndian, array)
}

// ErrVersion is returned for a graph built for another version of the format.
var ErrVersion = errors.New("the routing graph was built by a newer Svalbard")

// Read loads a graph written by Write.
func Read(r io.Reader) (*Graph, error) {
	in := bufio.NewReaderSize(r, 1<<20)
	var h header
	if err := binary.Read(in, binary.LittleEndian, &h); err != nil {
		return nil, fmt.Errorf("not a routing graph: %w", err)
	}
	if string(h.Magic[:]) != Magic {
		return nil, errors.New("not a routing graph")
	}
	if h.Version != Version {
		return nil, ErrVersion
	}
	g := &Graph{Bounds: h.Bounds, BuildID: string(trimZero(h.BuildID[:]))}
	var err error
	read32 := func() []int32 {
		var a []int32
		if err == nil {
			a, err = readArray[int32](in)
		}
		return a
	}
	readU32 := func() []uint32 {
		var a []uint32
		if err == nil {
			a, err = readArray[uint32](in)
		}
		return a
	}
	readU8 := func() []uint8 {
		var a []uint8
		if err == nil {
			a, err = readArray[uint8](in)
		}
		return a
	}
	g.NodeLat, g.NodeLon, g.FirstEdge = read32(), read32(), readU32()
	g.Target, g.Length = readU32(), readU32()
	g.Speed[Foot], g.Speed[Bike], g.Speed[Car] = readU8(), readU8(), readU8()
	g.Class, g.Name, g.Segment = readU8(), readU32(), readU32()
	g.ShapeStart, g.ShapeLat, g.ShapeLon = readU32(), read32(), read32()
	if err == nil {
		g.Elevation, err = readArray[int16](in)
	}
	if err == nil {
		g.ShapeElevation, err = readArray[int16](in)
	}
	if err != nil {
		return nil, err
	}
	var count uint32
	if err := binary.Read(in, binary.LittleEndian, &count); err != nil {
		return nil, err
	}
	g.Names = make([]string, count)
	for i := range g.Names {
		var length uint16
		if err := binary.Read(in, binary.LittleEndian, &length); err != nil {
			return nil, err
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(in, buf); err != nil {
			return nil, err
		}
		g.Names[i] = string(buf)
	}
	if err := binary.Read(in, binary.LittleEndian, &count); err != nil {
		return nil, err
	}
	g.Restrictions = make([]Restriction, count)
	for i := range g.Restrictions {
		var r [4]uint32
		if err := binary.Read(in, binary.LittleEndian, &r); err != nil {
			return nil, err
		}
		g.Restrictions[i] = Restriction{Via: r[0], From: r[1], To: r[2], Only: r[3] == 1}
	}
	if err := g.Validate(); err != nil {
		return nil, fmt.Errorf("damaged routing graph: %w", err)
	}
	return g, nil
}

func readArray[T int32 | uint32 | uint8 | int16](r io.Reader) ([]T, error) {
	var length uint32
	if err := binary.Read(r, binary.LittleEndian, &length); err != nil {
		return nil, err
	}
	if length > 1<<30 {
		return nil, errors.New("array too large")
	}
	a := make([]T, length)
	if length > 0 {
		if err := binary.Read(r, binary.LittleEndian, a); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func trimZero(b []byte) []byte {
	for i, c := range b {
		if c == 0 {
			return b[:i]
		}
	}
	return b
}

// Open reads the graph file at path.
func Open(path string) (*Graph, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return Read(file)
}

// Info is a graph file's header: what it covers and which build made it.
type Info struct {
	BuildID string
	Bounds  [4]int32
}

// ReadInfo reads only the header of the graph file at path.
func ReadInfo(path string) (Info, error) {
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer file.Close()
	var h header
	if err := binary.Read(file, binary.LittleEndian, &h); err != nil || string(h.Magic[:]) != Magic {
		return Info{}, errors.New("not a routing graph")
	}
	if h.Version != Version {
		return Info{}, ErrVersion
	}
	return Info{BuildID: string(trimZero(h.BuildID[:])), Bounds: h.Bounds}, nil
}
