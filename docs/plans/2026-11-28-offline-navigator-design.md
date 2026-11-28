# Offline navigator

Size: XL, in four stages that each ship something usable. It routes on the
drive with no network: walking and hiking, cycling and driving, drawn over
the vector topo maps.

## What a person does

1. Opens a map from the dashboard and taps "Route".
2. Sets start and end by tapping the map, searching a place name, or "my
   location"; adds stops if needed.
3. Picks how they travel: on foot (roads, paths and trails), by bike, by car.
4. Sees the route drawn, its length and time, and the steps along it; can
   export it as GPX for a phone or GPS device.
5. Later: sees water posts, fireplaces, lean-tos and foraging ground near the
   route, and an elevation profile.

## Where it runs

In `drive-runtime`, as `/api/route` on the dashboard and a `./run route`
command. The runtime already ships for every platform the drive supports, so
routing adds no native program, no Java and no second server. The map viewer
calls the API; the command serves scripts and AI clients (an MCP tool can
follow).

Rejected: Valhalla and OSRM (C++ binaries and their dependencies per
platform), GraphHopper and BRouter (a JVM on the drive). They route better
out of the box, but a Go router over a compact graph covers what an offline
drive needs and keeps one runtime.

## Data

**Source:** OpenStreetMap, from Geofabrik's Finland extract (779 MB,
updated daily), pinned by date and checksum like other recipes. OSM's paths,
tracks and trails in Finland are good, and it carries what routing needs:
access, one-way, surface, `sac_scale` for trail difficulty, speed limits.
MTK paths missing from OSM can be merged later; that needs conflation and is
not in the first stages.

**Graph, built at apply time on the host:**

- Routable ways only, split at junctions, nodes renumbered spatially so
  nearby nodes sit together on disk.
- Compressed sparse rows: per node its coordinates (int32 microdegrees) and
  first edge; per edge its target, length in decimetres, and a byte of flags
  per profile (allowed, one-way, road class, surface, trail grade).
- Ways' names and refs in a side table for directions.
- One file per recipe area, mapped into memory by the runtime.

Estimates to measure in N1: Finland has about 5–7 million routable nodes,
so the graph is roughly 150–250 MB; Uusimaa about 15–25 MB.

**Recipes:** `osm-routing-uusimaa` for small presets and
`osm-routing-finland` for larger ones, built by an `osm-routing` family. The
area matches the topo recipes so routes and maps agree.

## Routing

- Snap start and end to the nearest allowed edge with a spatial grid index.
- Bidirectional A* with a straight-line estimate, cost = time from the
  profile's speeds and penalties (steep or difficult trails slow walking,
  unpaved roads slow cycling).
- Measure on Uusimaa and Finland. Walking and cycling routes are mostly
  local and should be fast as they are. If country-length car routes are too
  slow, add contraction hierarchies for the car profile at build time.
- Directions: turns at junctions where the road name or class changes,
  merged into readable steps; distances and times per step.

## Viewer

- A "Route" panel in the map viewer: start, stops, end; profile buttons;
  the result's length, time and steps; GPX export.
- Place search (shared with the map search task) and "locate me" feed the
  start and end.
- The route draws over whichever basemap is on, topo or OpenStreetMap.

## Stages

| Stage | Size | Ships |
|---|---|---|
| N1 Graph | L | `osm-routing` family, Uusimaa recipe, graph size measured |
| N2 Router | L | `/api/route` and `./run route`: walk, bike, car; times measured on Uusimaa and Finland |
| N3 Viewer | M | Route panel, tap to set points, GPX export; place search and locate-me when they land |
| N4 Along the route | M | Nearby features from the overlays, elevation profile from MTK contours or a DEM, turn-by-turn text |

## Risks

- **Graph build memory.** Parsing the Finland PBF in Go needs care (a node
  location index of tens of millions of entries); measure in N1, spill to
  disk if needed.
- **Snapping in the wild.** Off-trail start points snap to the nearest path,
  which can be far; show the snap distance and allow a straight walk-in.
- **Ferries and winter roads.** Ferries need their schedules ignored but
  their links kept; winter roads (`12312` in MTK, `ice_road` in OSM) are off
  by default.

## Open questions

- Should "on foot" allow cross-country segments over open terrain? That needs
  a terrain cost surface (mires, rock, slope), a separate and larger piece.
- Turn-by-turn voice, or text only?
