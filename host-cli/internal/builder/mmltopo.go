package builder

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host-cli/internal/toolkit"
)

// mtkClasses names the topographic database's feature classes in Finnish
// and English, from MML's class model spreadsheets
// (maastotietokanta/2025/*kohdemalli*.xlsx on the funet mirror).
//
//go:embed mtk_classes.json
var mtkClassesJSON []byte

// A topo layer is one MTK class layer, or part of one, and the zoom it starts
// at. Overview builds keep only the layers marked overview, up to zoom 11.
type topoLayer struct {
	theme, layer, out string
	minZoom           int
	where             string
	overview          bool
}

// The map a hiker reads: water, mires, rock, roads and paths, contours,
// buildings and the outdoor features (springs, fireplaces, towers, cliffs).
var topoLayers = []topoLayer{
	{theme: "vakavesi", layer: "jarvi", out: "water", minZoom: 6, overview: true},
	{theme: "vakavesi", layer: "meri", out: "water", minZoom: 6, overview: true},
	{theme: "virtavesi", layer: "virtavesialue", out: "water", minZoom: 8, overview: true},
	{theme: "virtavesi", layer: "virtavesikapea", out: "stream", minZoom: 11},
	{theme: "suo", layer: "suo", out: "mire", minZoom: 9, overview: true},
	{theme: "suo", layer: "soistuma", out: "mire", minZoom: 11},
	{theme: "kallio", layer: "kallioalue", out: "rock", minZoom: 11},
	{theme: "muut", layer: "maatalousmaa", out: "farmland", minZoom: 10},
	{theme: "muut", layer: "niitty", out: "meadow", minZoom: 12},
	{theme: "muut", layer: "taajaanrakennettualue", out: "built_up", minZoom: 8, overview: true},
	{theme: "muut", layer: "kansallispuisto", out: "protected", minZoom: 6, overview: true},
	{theme: "muut", layer: "luonnonsuojelualue", out: "protected", minZoom: 9},
	{theme: "muut", layer: "retkeilyalue", out: "protected", minZoom: 8, overview: true},
	{theme: "korkeussuhteet", layer: "korkeuskayra", out: "contour", minZoom: 11},
	{theme: "tie", layer: "tieviiva", out: "road", minZoom: 6, where: "kohdeluokka < 12141 OR kohdeluokka IN (12151, 12152)", overview: true},
	{theme: "tie", layer: "tieviiva", out: "road", minZoom: 10, where: "kohdeluokka = 12141"},
	{theme: "tie", layer: "tieviiva", out: "path", minZoom: 12, where: "kohdeluokka > 12141 AND kohdeluokka NOT IN (12151, 12152)"},
	{theme: "muut", layer: "rautatie", out: "railway", minZoom: 7, overview: true},
	{theme: "muut", layer: "sahkolinja", out: "powerline", minZoom: 12},
	{theme: "muut", layer: "jyrkanne", out: "cliff", minZoom: 12},
	{theme: "rakennus", layer: "rakennus", out: "building", minZoom: 13},
	{theme: "rakennus", layer: "tulentekopaikka", out: "outdoor", minZoom: 12},
	{theme: "rakennus", layer: "nakotorni", out: "outdoor", minZoom: 12},
	{theme: "muut", layer: "lahde", out: "outdoor", minZoom: 12},
	{theme: "muut", layer: "korkeuspiste", out: "spot_height", minZoom: 12},
	{theme: "muut", layer: "paikannimi", out: "label", minZoom: 8, overview: true},
}

// buildMMLTopo extracts the topographic database's classes for an area and
// tiles them as one vector map. A region is read from the mirror's
// GeoPackages over HTTP range requests, using their spatial index, so only
// the area's data is fetched.
func buildMMLTopo(root string, recipe catalog.Item, _ *catalog.Catalog, opts Options) ([]manifest.RealizedEntry, error) {
	b := recipe.Build
	if b != nil && b.Config["series"] != "" {
		return buildMMLTopoSeries(root, recipe, opts)
	}
	if b == nil || b.Config["source"] == "" || b.Config["snapshot"] == "" {
		return nil, fmt.Errorf("mml-topo %s: source and snapshot required", recipe.ID)
	}
	area, err := topoArea(b.Config["area"])
	if err != nil {
		return nil, fmt.Errorf("mml-topo %s: %w", recipe.ID, err)
	}
	var classes map[string]struct{ FI, EN string }
	if err := json.Unmarshal(mtkClassesJSON, &classes); err != nil {
		return nil, err
	}
	ctx := builderContext(opts)
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	workdir := filepath.Join(cache, "svalbard", "build", recipe.ID)
	_ = os.RemoveAll(workdir)
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, err
	}
	overview := b.Config["detail"] == "overview"
	maxZoom := configInt(b.Config, "max_zoom", 15)
	if overview && maxZoom > 11 {
		maxZoom = 11
	}
	var tiles []string
	for i, layer := range topoLayers {
		if overview && !layer.overview {
			continue
		}
		source := "/vsicurl/" + strings.TrimSuffix(b.Config["source"], "/") + "/MTK-" + layer.theme + "_" + b.Config["snapshot"] + ".gpkg"
		raw := filepath.Join(workdir, fmt.Sprintf("%02d-%s.geojsonl", i, layer.layer))
		// Large chunks and a read cache turn thousands of small range
		// requests into a few: a 300 km² mire extract went from over 15
		// minutes to 30 seconds.
		args := []string{"--config", "CPL_VSIL_CURL_CHUNK_SIZE", "2097152", "--config", "VSI_CACHE", "TRUE", "--config", "VSI_CACHE_SIZE", "268435456",
			"-f", "GeoJSONSeq", "-t_srs", "EPSG:4326", "-dim", "XY", "-lco", "RS=NO"}
		if layer.where != "" {
			args = append(args, "-where", layer.where)
		}
		if area != nil {
			args = append(args, "-spat", area[0], area[1], area[2], area[3], "-spat_srs", "EPSG:4326")
		}
		args = append(args, raw, source, layer.layer)
		slog.Info("extracting", "layer", layer.layer, "out", layer.out)
		if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "ogr2ogr", args); err != nil {
			return nil, err
		}
		described := filepath.Join(workdir, fmt.Sprintf("%02d-%s.json", i, layer.out))
		count, err := describeTopo(raw, described, classes, 0)
		if err != nil {
			return nil, fmt.Errorf("mml-topo %s: %s: %w", recipe.ID, layer.layer, err)
		}
		_ = os.Remove(raw)
		if count == 0 {
			continue
		}
		tile := filepath.Join(workdir, fmt.Sprintf("%02d-%s.pmtiles", i, layer.out))
		args = []string{"-q", "-o", tile, "--force", "-l", layer.out, "-Z", strconv.Itoa(min(layer.minZoom, maxZoom)), "-z", strconv.Itoa(maxZoom),
			"--drop-densest-as-needed", "--extend-zooms-if-still-dropping", described}
		if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "tippecanoe", args); err != nil {
			return nil, err
		}
		_ = os.Remove(described)
		tiles = append(tiles, tile)
	}
	if len(tiles) == 0 {
		return nil, fmt.Errorf("mml-topo %s: no features in the area", recipe.ID)
	}
	output := filepath.Join(root, toolkit.TypeDirs[recipe.Type], recipe.ID+".pmtiles")
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return nil, err
	}
	// Several classes share an output layer (lakes, sea and rivers are
	// water), so the tiles join with no size limit.
	args := append([]string{"-q", "-o", output, "--force", "-pk"}, tiles...)
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "tile-join", args); err != nil {
		return nil, err
	}
	_ = os.RemoveAll(workdir)
	return realizedPMTiles(recipe, output)
}

// topoArea reads "west,south,east,north" in degrees; empty means Finland.
func topoArea(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parts := strings.Split(value, ",")
	if len(parts) != 4 {
		return nil, fmt.Errorf("area %q: want west,south,east,north", value)
	}
	for i, part := range parts {
		parts[i] = strings.TrimSpace(part)
		if _, err := strconv.ParseFloat(parts[i], 64); err != nil {
			return nil, fmt.Errorf("area %q: %w", value, err)
		}
	}
	return parts, nil
}

// describeTopo keeps the attributes a map reader uses: the name, the
// feature's type in Finnish and English, and per class its elevation,
// passability or road number. _class keeps the code for styling.
func describeTopo(input, output string, classes map[string]struct{ FI, EN string }, minZoom int) (int, error) {
	in, err := os.Open(input)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.Create(output)
	if err != nil {
		return 0, err
	}
	writer := bufio.NewWriter(out)
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1<<20), 256<<20)
	count := 0
	for scanner.Scan() {
		var feature struct {
			Properties map[string]any  `json:"properties"`
			Geometry   json.RawMessage `json:"geometry"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &feature); err != nil {
			out.Close()
			return 0, err
		}
		writer.WriteString(`{"type":"Feature",`)
		// A feature's own starting zoom lets one tippecanoe run tile classes
		// that start at different zooms; names start by their map scale.
		if zoom := labelZoom(feature.Properties, minZoom); zoom > 0 {
			fmt.Fprintf(writer, `"tippecanoe":{"minzoom":%d},`, zoom)
		}
		writer.WriteString(`"properties":`)
		writer.Write(orderedJSON(topoProperties(feature.Properties, classes)))
		writer.WriteString(`,"geometry":`)
		writer.Write(feature.Geometry)
		writer.WriteString("}\n")
		count++
	}
	if err := scanner.Err(); err != nil {
		out.Close()
		return 0, err
	}
	if err := writer.Flush(); err != nil {
		out.Close()
		return 0, err
	}
	return count, out.Close()
}

func topoProperties(source map[string]any, classes map[string]struct{ FI, EN string }) []property {
	var properties []property
	add := func(key string, value any) {
		if value != nil && value != "" {
			properties = append(properties, property{key, value})
		}
	}
	// The map series shortens field names to ten characters (Kohdeluokk)
	// and gives heights in metres; the database gives millimetres.
	for long, short := range map[string]string{"kohdeluokka": "Kohdeluokk", "teksti": "text", "kirjasinkoko": "textsize", "tienumero": "Tienumero"} {
		if source[long] == nil && source[short] != nil {
			source[long] = source[short]
		}
	}
	if metres, ok := source["Korkeus"].(float64); ok && source["korkeusarvo"] == nil && metres > -1000 {
		source["korkeusarvo"] = metres * 1000
	}
	code, _ := source["kohdeluokka"].(float64)
	add("_class", int(code))
	// Place names carry their text and a font size, which ranks labels.
	if source["teksti"] != nil {
		add("name", source["teksti"])
	} else {
		add("name", source["nimi_suomi"])
	}
	add("name_sv", source["nimi_ruotsi"])
	if class, ok := classes[strconv.Itoa(int(code))]; ok && source["teksti"] == nil {
		add("type", strings.Trim(class.FI+" / "+class.EN, " /"))
	}
	if size, ok := source["kirjasinkoko"].(float64); ok {
		add("_size", int(size))
	}
	if road, ok := source["tienumero"].(float64); ok {
		add("road", int(road))
	}
	// Elevations are stored in millimetres.
	if height, ok := source["korkeusarvo"].(float64); ok {
		add("elevation_m", int(height/1000))
	}
	return properties
}

// labelZoom is a feature's starting zoom: the class's own, or for a map
// series name the zoom that matches its map scale.
func labelZoom(source map[string]any, minZoom int) int {
	scale, _ := source["scaleclass"].(float64)
	switch {
	case scale >= 1000000:
		return 5
	case scale >= 500000:
		return 7
	case scale >= 250000:
		return 8
	case scale > 0:
		return 10
	}
	return minZoom
}

// The 1:100 000 topographic map series: generalized vectors for all of
// Finland, in sheets of about 12 MB. Sheets are fetched, tiled and deleted
// one at a time, then joined, so little is kept on the host.
var seriesLayers = []struct {
	name, out string
	minZoom   int
	where     string
}{
	{"VesiAlue", "water", 5, ""},
	{"VesiViiva", "stream", 9, ""},
	{"MaaAlue", "mire", 8, "Kohdeluokk >= 35300 AND Kohdeluokk < 35500"},
	{"MaaAlue", "rock", 10, "Kohdeluokk >= 34000 AND Kohdeluokk < 35000"},
	{"PeltoAlue", "farmland", 9, ""},
	{"TaajamaAlue", "built_up", 7, ""},
	{"SuojeluAlue", "protected", 7, ""},
	{"KorkeusViiva", "contour", 10, ""},
	{"TieViiva", "road", 6, "Kohdeluokk < 12141 OR Kohdeluokk IN (12151, 12152)"},
	{"TieViiva", "road", 9, "Kohdeluokk >= 12141 AND Kohdeluokk NOT IN (12151, 12152)"},
	{"RautatieViiva", "railway", 6, ""},
	{"SahkoLinja", "powerline", 11, ""},
	{"KarttanimiPiste", "label", 6, ""},
}

func buildMMLTopoSeries(root string, recipe catalog.Item, opts Options) ([]manifest.RealizedEntry, error) {
	b := recipe.Build
	sheets := strings.FieldsFunc(b.Config["sheets"], func(r rune) bool { return r == ',' || r == ' ' })
	if b.Config["source"] == "" || len(sheets) == 0 {
		return nil, fmt.Errorf("mml-topo %s: source and sheets required", recipe.ID)
	}
	var classes map[string]struct{ FI, EN string }
	if err := json.Unmarshal(mtkClassesJSON, &classes); err != nil {
		return nil, err
	}
	ctx := builderContext(opts)
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	workdir := filepath.Join(cache, "svalbard", "build", recipe.ID)
	_ = os.RemoveAll(workdir)
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, err
	}
	maxZoom := configInt(b.Config, "max_zoom", 13)
	var tiles []string
	for _, sheet := range sheets {
		if len(sheet) < 3 {
			return nil, fmt.Errorf("mml-topo %s: sheet %q", recipe.ID, sheet)
		}
		archive := filepath.Join(workdir, sheet+".zip")
		url := strings.TrimSuffix(b.Config["source"], "/") + "/" + sheet[:2] + "/" + sheet + ".zip"
		if err := stepDownload(ctx, url, archive); err != nil {
			return nil, err
		}
		var inputs []string
		for i, layer := range seriesLayers {
			raw := filepath.Join(workdir, fmt.Sprintf("%s-%02d.geojsonl", sheet, i))
			args := []string{"-f", "GeoJSONSeq", "-s_srs", "EPSG:3067", "-t_srs", "EPSG:4326", "-lco", "RS=NO"}
			if layer.where != "" {
				args = append(args, "-where", layer.where)
			}
			args = append(args, raw, "/vsizip/"+archive, sheet+"_"+layer.name)
			if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "ogr2ogr", args); err != nil {
				// A sheet without a layer (no railway at sea) has nothing to add.
				if strings.Contains(err.Error(), "Couldn't fetch requested layer") {
					continue
				}
				return nil, err
			}
			described := filepath.Join(workdir, fmt.Sprintf("%s-%02d-%s.json", sheet, i, layer.out))
			count, err := describeTopo(raw, described, classes, layer.minZoom)
			if err != nil {
				return nil, fmt.Errorf("mml-topo %s: %s %s: %w", recipe.ID, sheet, layer.name, err)
			}
			_ = os.Remove(raw)
			if count > 0 {
				inputs = append(inputs, "-L", layer.out+":"+described)
			}
		}
		_ = os.Remove(archive)
		if len(inputs) == 0 {
			continue
		}
		tile := filepath.Join(workdir, sheet+".pmtiles")
		args := append([]string{"-q", "-o", tile, "--force", "-Z", "5", "-z", strconv.Itoa(maxZoom), "--drop-densest-as-needed"}, inputs...)
		slog.Info("tiling sheet", "sheet", sheet)
		if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "tippecanoe", args); err != nil {
			return nil, err
		}
		for i := 1; i < len(inputs); i += 2 {
			_ = os.Remove(strings.SplitN(inputs[i], ":", 2)[1])
		}
		tiles = append(tiles, tile)
	}
	if len(tiles) == 0 {
		return nil, fmt.Errorf("mml-topo %s: no features in the sheets", recipe.ID)
	}
	output := filepath.Join(root, toolkit.TypeDirs[recipe.Type], recipe.ID+".pmtiles")
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return nil, err
	}
	args := append([]string{"-q", "-o", output, "--force", "-pk"}, tiles...)
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "tile-join", args); err != nil {
		return nil, err
	}
	_ = os.RemoveAll(workdir)
	return realizedPMTiles(recipe, output)
}
