# Bring back the foraging layer and the retired Finland map layers

Size: L for the foraging layer (a new build family and a 5.3 GB source), then
separate work for the vector topo. Nothing stored on a drive changes shape.

## Where the layers went

| Layer | State | Why it is not on drives |
|---|---|---|
| `foraging-habitats-fi` (berries, mushrooms, herbs by forest type) | Recipe kept, removed from `fi-maps` in `635c75d` | No URL; the Python builder (`recipes/builders/foraging-habitats-fi-pmtiles.py`) was never wired into the Go pipeline, so every apply failed on it |
| `mml-topo-uusimaa` (MML vector topo, 133 feature classes) | In `fi-maps`, never builds | Family `mml-topo` has no Go handler; source is a 22.8 GB national zip, and MML's KMTK replaces Maastotietokanta from autumn 2026 (tracked: source contract, then build family) |
| `kasviatlas` (plant distribution grid) | Recipe deleted in `12ddf13` | FinBIF API needs a personal token |
| Forest structures (`metsa-structures`) | Never existed | Referenced by the builders README only; Metsäkeskus forest GeoPackage was the intended input |

## Foraging layer: port to a Go build family

Source: LUKE MS-NFI 2023, CC BY 4.0, EPSG:3067, 16 m cells, all six rasters
still published at `https://www.nic.funet.fi/index/geodata/luke/vmi/2023/`
(5.3 GB: kasvupaikka 453 MB, paatyyppi 267 MB, maaluokka 207 MB, manty
1.7 GB, kuusi 1.4 GB, koivu 1.3 GB). 2023 is the latest cycle.

The tools image (`ghcr.io/pkronstrom/svalbard-tools`) has GDAL 3.13 with
`gdal raster resize`, `reclassify`, `calc` and `polygonize`, and tippecanoe.
That covers the old script's rasterio and numpy work, so the family runs in
the existing image with no Python:

1. Download the six rasters with pinned sha256 (resumable; reuse
   `SVALBARD_CACHE_DIRS` like other downloads).
2. Resample to 500 m: `mode` for the class rasters, `average` for the volumes.
3. `gdal raster calc`: forest mask (maaluokka = 1), habitat class from
   kasvupaikka × paatyyppi, dominant tree from the three volumes (mixed when
   within 20 %), combined into one class code per cell.
4. `gdal raster polygonize` the class raster; dissolve per class.
5. Join each class code to its attributes (habitat name in Finnish and
   English, berries, herbs, mushrooms with seasons, cautions). The table lives
   in the recipe YAML, not in Go, so the content is data.
6. tippecanoe to `maps/foraging-habitats-fi.pmtiles` (layer `foraging`), with
   the existing `viewer:` style by class.

Verify: class areas against LUKE's published forest-type statistics within a
tolerance, a spot check of known places (Nuuksio herb-rich spruce, Kauhaneva
bog), and the output size (target well under 100 MB at 500 m).

Re-add to `presets/packs/fi-maps.yaml`; drives get it on the next apply.

## Map viewer: tap a feature to read it

The viewer has no feature popups, so the per-area species list would be
invisible. Add a small details panel: tap or click a feature in any overlay
to see its recipe-defined properties (for foraging: habitat, species by
season, cautions; for LIPAS and water posts: name, type, address). This also
serves the layer descriptions in the map-layers task.

## The others

- **Vector topo:** keep on the existing source-contract and build-family
  tasks; decide KMTK versus Maastotietokanta first. The drive already has the
  MML raster topo for Uusimaa, so this is lower priority.
- **Kasviatlas:** needs a FinBIF token in the build environment. Revisit
  when builds can read a secret, as the MML WMTS key would.
- **Forest structures:** no source yet; drop the README reference.

## Order

1. Feature details panel in the viewer (S).
2. Foraging build family, recipe pin, verification on the shared test vault (L).
3. Re-add to `fi-maps`; apply to the main vault.

## Outcome (2026-11-28)

Built as the `forest-habitats` family (`host-cli/internal/builder/foresthabitats.go`)
with GDAL 3.13 and tippecanoe from the tools image. Two departures from the
old builder, both from the data: open bogs and fells sit mostly on scrub and
unproductive land (land classes 2 and 3), so all forestry land counts; and
fertility classes 8–10 form their own fell class instead of joining dry
heath. Class resampling counts "not forestry land" in the majority vote so
forest does not spread over lakes and fields.

A full build from cached rasters takes about 5 minutes and gives a 50 MB
layer; the work folder stays on the host (`~/Library/Caches/svalbard/build`).
At 500 m, herb-rich forest nearly disappears (rare, small patches); a finer
cell would keep it at a larger file size.
