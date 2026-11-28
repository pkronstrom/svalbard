# Finnish vector topo maps and an offline navigator

Sizes: the topo family and its recipes are an L; the navigator is an XL in
four stages. Nothing here changes how drives store data; each layer is a
PMTiles file like the others.

## Decisions

- **Vectors only.** The raster topographic map (`mml-maastokartta`, whose
  kapsi source is gone) and the PNG map sheets (`mml-map-sheets`) leave the
  presets once the vector topo lands. Hillshade, a raster, stays parked.
- **Source: MML Maastotietokanta now, KMTK later.** The national topographic
  database is open (CC BY 4.0) as yearly per-theme GeoPackages on the funet
  mirror (`https://www.nic.funet.fi/index/geodata/mml/maastotietokanta/2025/gpkg/`,
  snapshot 2025-04-03). MML's national topographic database KMTK replaces it
  (files and API from autumn 2026, a vector map product in 2027); the family
  switches source when KMTK files are published.
- **Regional builds read only their area.** GeoPackages carry a spatial
  index, so `ogr2ogr /vsicurl/… -spat` fetches a region over HTTP range
  requests: roads and paths for 300 km² around Nuuksio took 45 s. A
  whole-Finland build downloads the themes once into the host cache instead.
- **The 70 GB is input, not drive size.** Themes: roads 5.3 GB, lakes 2.9 GB,
  mires 18.8 GB, rock 4.7 GB, buildings and structures 4.4 GB, other features
  5.7 GB, contours 34 GB; terrain-type edges (29 GB) are not needed. The drive
  gets tiles, sized by area and zoom.

## Recipes, most useful first

| Recipe | Area and detail | What it holds | Presets |
|---|---|---|---|
| `mml-place-names` | All Finland | Place names (MML Paikannimet GeoPackage, 267 MB source) as a label layer and the map search index | Every Finland preset |
| `mml-topo-uusimaa` (rework) | Uusimaa, z8–15 | Roads and paths, water, mires, rock, contours (5 m), buildings, cliffs, springs, fireplaces, lookout towers, national parks | finland-32 and up |
| `mml-topo-finland-overview` | All Finland, z5–11 | Water, mires, roads down to connecting roads, railways, national parks, major names; no contours or buildings | finland-64 and up |
| `mml-topo-finland` | All Finland, z5–15, full detail | Everything in the Uusimaa layer, nationwide | finland-512 and finland-1tb |
| `mml-topo-park-<name>` | One national park plus a margin, z8–16 | Full detail, plus park boundary, huts, lean-tos, fireplaces and marked trails; a routing graph for walking | Hiking parks in a Finland outdoors pack (Nuuksio, Repovesi, Koli, Oulanka, Pallas-Yllästunturi, Urho Kekkonen, Lemmenjoki first); any park added by name |
| Custom area | Any bbox or park name, the owner's choice | Same as Uusimaa | A local recipe in `~/.config/svalbard/recipes/` copied from a template with its own `area:`; the wizard can offer it later |

Measure the output sizes first (stage T1); they set the preset tiers.
Estimates to check: Uusimaa 0.5–1 GB, overview 1–2 GB, full Finland 8–15 GB.

## Topo stages

**T1. `mtk-topo` build family (L).** A recipe lists the MTK theme files
(pinned by snapshot path and sha256), a bbox or `finland`, and per class the
source layer, a `kohdeluokka` filter if any, and the zoom range. The family
extracts each class (range requests for a region, cached downloads for
Finland), reprojects to WGS84, tiles each class with tippecanoe at its zoom
range, and joins them into one PMTiles file. Reuses the forest-habitats
pattern: work on the host, sources in the host cache and
`SVALBARD_CACHE_DIRS`.

**T2. Map style (M).** A maastokartta-like style in the viewer, keyed by the
recipe's `tile_type: mtk`, in the atlas palette: water, mires with their
stipple, contours, roads and paths by class, symbols for springs, fireplaces,
lean-tos and towers. Tap details come from the existing panel.

**T3. Place names (M).** `mml-place-names` builds a label layer and a name
index for the map search task (shared with the navigator).

**T4. Presets (S).** Add the topo recipes by tier, drop the two raster
recipes from `fi-maps` and the Finland presets.

**T4b. Parks and custom areas (S per park, M for the template).** Park
recipes take their area from the park polygon in MTK's `kansallispuisto`
layer (the bbox plus a margin), so a recipe names the park instead of
coordinates. A custom area is a local recipe that names a park or gives a
bbox; the family needs nothing extra.

**T5. KMTK (M, later).** Switch the family to KMTK files when MML publishes
them; its data model changes, so the class table changes too.

## Offline navigator

A router in the drive runtime, so it works on every platform the drive
already supports, with no extra native program and no network.

**N1. Routing graph (L).** At apply time, build a compact graph for the
preset's area from OpenStreetMap (Geofabrik Finland PBF, pinned), whose
trails and paths in Finland are good. Profiles: walk and hike (paths, tracks,
forest roads; trail difficulty from `sac_scale`), bike, car. Merging MTK
paths where OSM lacks them is a later step; it needs conflation.

**N2. Router (L).** `drive-runtime` serves `/api/route` over the graph:
bidirectional A* (with landmarks for country-length car routes), returning
the line, distance and time. Measure graph size and route time on Uusimaa
first, then Finland; that decides whether contraction is needed.

**N3. Navigator UI (M).** In the map viewer: start and end by tapping, place
search or "locate me"; profile choice; the route drawn over the topo; distance
and time; GPX export. Depends on place search and locate-me.

**N4. Along the route (M, later).** Water posts, fireplaces, lean-tos,
foraging habitats and shops near the route; turn-by-turn text.

Tiering: small Finland presets route within Uusimaa (walk, bike, car);
larger ones get the national graph.

## Order

T1 with `mml-topo-uusimaa`, measured; T2; T3; T4. Then N1 and N2 on Uusimaa,
measured; N3; then national graphs and the overview and full topo layers by
tier. T5 when KMTK ships.
