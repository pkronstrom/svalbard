package builder

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/downloader"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host-cli/internal/toolkit"
)

// The forest-habitats family classifies LUKE's multi-source national forest
// inventory (MS-NFI) rasters into foraging habitats and tiles them as a vector
// layer. Each source is a 16 m national grid; assets name them by role.
var forestRasters = []struct {
	role, resample string
	classes        bool
}{
	{"maaluokka", "mode", true},   // land class: 1 forest, 2 scrub, 3 unproductive
	{"paatyyppi", "mode", true},   // site main class: 1 mineral, 2 spruce mire, 3 pine mire, 4 open bog
	{"kasvupaikka", "mode", true}, // site fertility: 1 herb-rich … 6 barren, 7 rocky, 8–10 fell
	{"manty", "average", false},   // pine volume, m³/ha
	{"kuusi", "average", false},   // spruce volume
	{"koivu", "average", false},   // birch volume
}

// Habitat codes: 1 herb-rich, 2 mixed berry, 3 bilberry, 4 lingonberry,
// 5 dry or rocky heath, 6 mire forest, 7 open bog, 8 fell. Mineral-soil
// classes 1–5 add the dominant tree as the ones digit (1 pine, 2 spruce,
// 3 birch). Every class of forestry land counts, because open bogs and fells
// are mostly scrub or unproductive land, not forest land.
const habitatClass = `((L>=1 && L<=3) ? (P==4 ? 7 : ((P==2 || P==3) ? 6 : (P==1 ? (K==1 ? 1 : (K==2 ? 2 : (K==3 ? 3 : (K==4 ? 4 : ((K>=5 && K<=7) ? 5 : ((K>=8 && K<=10) ? 8 : 0)))))) : 0))) : 0)`
const dominantTree = `((M>0 && M>=S && M>=B) ? 1 : ((S>0 && S>M && S>=B) ? 2 : ((B>0 && B>M && B>S) ? 3 : 0)))`

func habitatExpression() string {
	return habitatClass + "*10 + (((" + habitatClass + ")>=1 && (" + habitatClass + ")<=5) ? " + dominantTree + " : 0)"
}

var treeNames = map[int]struct{ key, label string }{
	1: {"pine", "Mänty / Pine"},
	2: {"spruce", "Kuusi / Spruce"},
	3: {"birch", "Koivu / Birch"},
}

func buildForestHabitats(root string, recipe catalog.Item, _ *catalog.Catalog, opts Options) ([]manifest.RealizedEntry, error) {
	b := recipe.Build
	if b == nil || len(b.Habitats) == 0 {
		return nil, fmt.Errorf("forest-habitats %s: habitats required", recipe.ID)
	}
	sources := make(map[string]catalog.BuildAsset)
	for _, asset := range b.Assets {
		sources[strings.TrimSuffix(asset.Dest, path.Ext(asset.Dest))] = asset
	}
	for _, raster := range forestRasters {
		if sources[raster.role].URL == "" {
			return nil, fmt.Errorf("forest-habitats %s: asset %s.tif required", recipe.ID, raster.role)
		}
	}
	ctx := builderContext(opts)
	// The inputs are 5 GB and the intermediates more, so the work stays on
	// this computer, not on the vault's drive. Sources are kept for the next
	// vault; everything else is replaced on each build.
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	workdir := filepath.Join(cache, "svalbard", "build", recipe.ID)
	if err := os.MkdirAll(filepath.Join(workdir, "sources"), 0o755); err != nil {
		return nil, err
	}
	cell := configInt(b.Config, "cell_size", 500)
	for _, raster := range forestRasters {
		asset := sources[raster.role]
		source := filepath.Join(workdir, "sources", path.Base(asset.URL))
		if err := fetchForestRaster(ctx, asset, source); err != nil {
			return nil, fmt.Errorf("forest-habitats %s: %w", recipe.ID, err)
		}
		// Class rasters take the majority class, counting "not forestry land"
		// as a class so forest does not spread over lakes and fields. Volumes
		// average the forest cells only.
		args := []string{"-q", "-overwrite", "-ovr", "NONE", "-tr", strconv.Itoa(cell), strconv.Itoa(cell), "-tap",
			"-r", raster.resample, "-dstnodata", "None", "-wo", "INIT_DEST=0", "-wo", "NUM_THREADS=ALL_CPUS", "-multi"}
		if raster.classes {
			args = append(args, "-srcnodata", "None")
		} else {
			args = append(args, "-srcnodata", "32767")
		}
		args = append(args, "-co", "COMPRESS=DEFLATE", source, filepath.Join(workdir, raster.role+".tif"))
		slog.Info("resampling", "raster", raster.role, "cell", cell)
		if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "gdalwarp", args); err != nil {
			return nil, err
		}
	}
	at := func(name string) string { return filepath.Join(workdir, name) }
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "gdal", []string{"raster", "calc", "-q", "--overwrite",
		"-i", "L=" + at("maaluokka.tif"), "-i", "P=" + at("paatyyppi.tif"), "-i", "K=" + at("kasvupaikka.tif"),
		"-i", "M=" + at("manty.tif"), "-i", "S=" + at("kuusi.tif"), "-i", "B=" + at("koivu.tif"),
		"--calc", habitatExpression(), "--ot", "UInt8", "--nodata", "0", "--co", "COMPRESS=DEFLATE", "-o", at("habitat.tif")}); err != nil {
		return nil, err
	}
	_ = os.Remove(at("habitat.gpkg"))
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "gdal", []string{"raster", "polygonize", "-q",
		"-i", at("habitat.tif"), "-o", at("habitat.gpkg"), "--attribute-name", "code", "--output-layer", "habitats"}); err != nil {
		return nil, err
	}
	_ = os.Remove(at("habitat.geojsonl"))
	simplify := b.Config["simplify"]
	if simplify == "" {
		simplify = "150"
	}
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "ogr2ogr", []string{"-f", "GeoJSONSeq", "-t_srs", "EPSG:4326",
		"-simplify", simplify, "-lco", "RS=NO", at("habitat.geojsonl"), at("habitat.gpkg"), "habitats"}); err != nil {
		return nil, err
	}
	if err := describeHabitats(at("habitat.geojsonl"), at("foraging.geojsonl"), b); err != nil {
		return nil, fmt.Errorf("forest-habitats %s: %w", recipe.ID, err)
	}

	output := filepath.Join(root, toolkit.TypeDirs[recipe.Type], recipe.ID+".pmtiles")
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return nil, err
	}
	layer := b.Config["layer_name"]
	if layer == "" {
		layer = recipe.ID
	}
	args := []string{"-q", "-o", output, "--force", "-l", layer,
		"-Z", strconv.Itoa(configInt(b.Config, "min_zoom", 5)), "-z", strconv.Itoa(configInt(b.Config, "max_zoom", 12)),
		"--coalesce-densest-as-needed", "--extend-zooms-if-still-dropping"}
	if note := b.Config["note"]; note != "" {
		args = append(args, "-A", note)
	}
	args = append(args, at("foraging.geojsonl"))
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "tippecanoe", args); err != nil {
		return nil, err
	}
	for _, name := range []string{"habitat.tif", "habitat.gpkg", "habitat.geojsonl", "foraging.geojsonl"} {
		_ = os.Remove(at(name))
	}
	for _, raster := range forestRasters {
		_ = os.Remove(at(raster.role + ".tif"))
	}
	return realizedPMTiles(recipe, output)
}

// fetchForestRaster puts one source raster in place: already there, a
// clone from SVALBARD_CACHE_DIRS, or a download, each checked against the
// pinned sha256.
func fetchForestRaster(ctx context.Context, asset catalog.BuildAsset, dest string) error {
	if info, err := os.Stat(dest); err == nil && info.Size() > 0 {
		if asset.SHA256 == "" {
			return nil
		}
		if sum, err := downloader.ComputeSHA256(dest); err == nil && sum == asset.SHA256 {
			return nil
		}
		_ = os.Remove(dest)
	}
	if dirs := downloader.CacheDirs(); len(dirs) > 0 {
		if cached, ok := downloader.FindInCache(dirs, filepath.Base(dest)); ok {
			if _, used, err := downloader.ReuseFromCacheWithSHA256(ctx, cached, asset.URL, dest, asset.SHA256); err != nil {
				return err
			} else if used {
				slog.Info("reused from cache", "file", filepath.Base(dest), "src", cached)
				return nil
			}
		}
	}
	slog.Info("downloading", "file", filepath.Base(dest))
	_, err := downloader.Download(ctx, asset.URL, dest, asset.SHA256)
	return err
}

// describeHabitats replaces each polygon's class code with what a forager
// finds there, from the recipe's habitats table. _habitat keeps the class for
// styling; the popup leaves underscored keys out.
func describeHabitats(input, output string, b *catalog.BuildSpec) error {
	byCode := make(map[int]catalog.BuildHabitat, len(b.Habitats))
	for _, habitat := range b.Habitats {
		byCode[habitat.Code] = habitat
	}
	in, err := os.Open(input)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(output)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(out)
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	written := 0
	for scanner.Scan() {
		var feature struct {
			Properties map[string]any  `json:"properties"`
			Geometry   json.RawMessage `json:"geometry"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &feature); err != nil {
			out.Close()
			return err
		}
		code, _ := feature.Properties["code"].(float64)
		habitat, ok := byCode[int(code)/10]
		if !ok {
			continue
		}
		writer.WriteString(`{"type":"Feature","properties":`)
		writer.Write(orderedJSON(habitatProperties(habitat, int(code)%10, b.Config)))
		writer.WriteString(`,"geometry":`)
		writer.Write(feature.Geometry)
		writer.WriteString("}\n")
		written++
	}
	if err := scanner.Err(); err != nil {
		out.Close()
		return err
	}
	if err := writer.Flush(); err != nil {
		out.Close()
		return err
	}
	if written == 0 {
		out.Close()
		return fmt.Errorf("no habitat polygons")
	}
	return out.Close()
}

type property struct {
	key   string
	value any
}

// habitatProperties lists a polygon's attributes in reading order: habitat,
// tree, berries, mushrooms, herbs, cautions, then the general note.
func habitatProperties(habitat catalog.BuildHabitat, tree int, config map[string]string) []property {
	properties := []property{{"_habitat", habitat.Code}, {"name", habitat.Name}}
	cautions := []string{}
	if habitat.Caution != "" {
		cautions = append(cautions, habitat.Caution)
	}
	var mushrooms string
	if name, ok := treeNames[tree]; ok {
		properties = append(properties, property{"tree", name.label})
		mushrooms = habitat.Mushrooms[name.key]
		if caution := config["caution_"+name.key]; caution != "" {
			cautions = append(cautions, caution)
		}
	}
	for _, field := range []property{{"berries", habitat.Berries}, {"mushrooms", mushrooms}, {"herbs", habitat.Herbs},
		{"caution", strings.Join(cautions, "; ")}, {"note", config["note"]}} {
		if field.value != "" {
			properties = append(properties, field)
		}
	}
	return properties
}

func orderedJSON(properties []property) json.RawMessage {
	var builder strings.Builder
	builder.WriteByte('{')
	for i, field := range properties {
		if i > 0 {
			builder.WriteByte(',')
		}
		key, _ := json.Marshal(field.key)
		value, _ := json.Marshal(field.value)
		builder.Write(key)
		builder.WriteByte(':')
		builder.Write(value)
	}
	builder.WriteByte('}')
	return json.RawMessage(builder.String())
}
