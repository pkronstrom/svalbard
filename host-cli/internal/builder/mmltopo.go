package builder

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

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

// buildMMLTopo builds a recipe's area from the topographic database's
// 12 × 12 km map sheets: each sheet that covers the area is fetched (about
// 8 MB, all themes), converted, routed into map layers by class code, tiled
// and deleted, and the sheet tiles are joined. Little is kept on the host,
// and build time grows with the area, not with the national files.
func buildMMLTopo(root string, recipe catalog.Item, _ *catalog.Catalog, opts Options) ([]manifest.RealizedEntry, error) {
	b := recipe.Build
	if b != nil && b.Config["series"] != "" {
		return buildMMLTopoSeries(root, recipe, opts)
	}
	if b == nil || b.Config["source"] == "" {
		return nil, fmt.Errorf("mml-topo %s: source required", recipe.ID)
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
	maxZoom := configInt(b.Config, "max_zoom", 15)
	sheets := topoSheets(area)
	// Sheets are independent, so three are fetched and tiled at once.
	var (
		mu       sync.Mutex
		tiles    []string
		firstErr error
		wg       sync.WaitGroup
	)
	queue := make(chan int)
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range queue {
				tile, err := buildTopoSheet(ctx, root, workdir, b.Config["source"], sheets[n], maxZoom, classes)
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = fmt.Errorf("mml-topo %s: %s: %w", recipe.ID, sheets[n], err)
				}
				if tile != "" {
					tiles = append(tiles, tile)
				}
				done := len(tiles)
				mu.Unlock()
				slog.Info("tiled sheet", "sheet", sheets[n], "tiled", done, "of", len(sheets))
			}
		}()
	}
	for n := range sheets {
		mu.Lock()
		failed := firstErr != nil
		mu.Unlock()
		if failed || ctx.Err() != nil {
			break
		}
		queue <- n
	}
	close(queue)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slices.Sort(tiles)
	return joinTopoTiles(ctx, root, recipe, workdir, tiles)
}

// buildTopoSheet fetches one sheet, routes its features into map layers and
// tiles them; an empty result means open sea.
func buildTopoSheet(ctx context.Context, root, workdir, source, sheet string, maxZoom int, classes map[string]struct{ FI, EN string }) (string, error) {
	archive := filepath.Join(workdir, sheet+".zip")
	url := strings.TrimSuffix(source, "/") + "/" + sheet[:2] + "/" + sheet[:3] + "/" + sheet + ".shp.zip"
	if err := stepDownload(ctx, url, archive); err != nil {
		// Open sea has no sheet.
		if strings.Contains(err.Error(), "404") {
			_ = os.Remove(archive)
			return "", nil
		}
		return "", err
	}
	dir := filepath.Join(workdir, sheet)
	defer os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// One container per sheet converts every theme layer; the names say
	// the theme (m terrain, k height, l transport, n names, r buildings,
	// j lines, s protection) and the geometry.
	script := "cd /work/" + sheet + " && for l in $(ogrinfo -ro -q /vsizip//work/" + sheet + ".zip | cut -d' ' -f2); do case $l in [mklnrjs]_*) " +
		"ogr2ogr -f GeoJSONSeq -s_srs EPSG:3067 -t_srs EPSG:4326 -lco RS=NO $l.geojsonl /vsizip//work/" + sheet + ".zip $l || exit 1;; esac; done"
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "sh", []string{"-c", script}); err != nil {
		return "", err
	}
	_ = os.Remove(archive)
	layers, err := routeSheet(dir, classes)
	if err != nil || len(layers) == 0 {
		return "", err
	}
	tile := filepath.Join(workdir, sheet+".pmtiles")
	args := []string{"-q", "-o", tile, "--force", "-Z", "5", "-z", strconv.Itoa(maxZoom), "--drop-densest-as-needed"}
	for _, layer := range layers {
		args = append(args, "-L", layer)
	}
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "tippecanoe", args); err != nil {
		return "", err
	}
	return tile, nil
}

func joinTopoTiles(ctx context.Context, root string, recipe catalog.Item, workdir string, tiles []string) ([]manifest.RealizedEntry, error) {
	if len(tiles) == 0 {
		return nil, fmt.Errorf("mml-topo %s: no features in the area", recipe.ID)
	}
	output := filepath.Join(root, toolkit.TypeDirs[recipe.Type], recipe.ID+".pmtiles")
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return nil, err
	}
	// Sheets meet at their edges, so tiles along a seam hold features from
	// both; the join has no tile size limit.
	args := append([]string{"-q", "-o", output, "--force", "-pk"}, tiles...)
	if _, err := runToolCommand(ctx, root, workdir, BaseToolsImage, "tile-join", args); err != nil {
		return nil, err
	}
	_ = os.RemoveAll(workdir)
	return realizedPMTiles(recipe, output)
}

// topoArea reads "west,south,east,north" in degrees.
func topoArea(value string) ([4]float64, error) {
	var area [4]float64
	parts := strings.Split(value, ",")
	if len(parts) != 4 {
		return area, fmt.Errorf("area %q: want west,south,east,north", value)
	}
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return area, fmt.Errorf("area %q: %w", value, err)
		}
		area[i] = v
	}
	return area, nil
}

// TM35 map sheets: a 1:200 000 sheet is 192 × 96 km, named by a row letter
// (J, K, L… from northing 6 474 000, without O) and a column (2–6 from
// easting −76 000). Each level below halves both sides, numbered 1 south-
// west, 2 north-west, 3 south-east, 4 north-east, down to the 1:25 000
// sheet (24 × 12 km), whose L and R halves are the 12 × 12 km files.
const tm35Rows = "JKLMNPQRSTUVWX"

func topoSheets(area [4]float64) []string {
	west, south := tm35(area[0], area[1])
	east, north := tm35(area[2], area[3])
	// The projection bends lines of longitude, so take the corners' extremes.
	for _, corner := range [][2]float64{{area[0], area[3]}, {area[2], area[1]}} {
		e, n := tm35(corner[0], corner[1])
		west, east = math.Min(west, e), math.Max(east, e)
		south, north = math.Min(south, n), math.Max(north, n)
	}
	var sheets []string
	for n := math.Floor(south/12000) * 12000; n < north; n += 12000 {
		for e := math.Floor(west/12000) * 12000; e < east; e += 12000 {
			if name := tm35Sheet(e+1, n+1); name != "" {
				sheets = append(sheets, name)
			}
		}
	}
	return sheets
}

func tm35Sheet(e, n float64) string {
	row := int(math.Floor((n - 6474000) / 96000))
	col := int(math.Floor((e+76000)/192000)) + 2
	if row < 0 || row >= len(tm35Rows) || col < 2 || col > 6 {
		return ""
	}
	name := string(tm35Rows[row]) + strconv.Itoa(col)
	dx := e - (float64(col-2)*192000 - 76000)
	dy := n - (6474000 + float64(row)*96000)
	width, height := 192000.0, 96000.0
	for level := 0; level < 3; level++ {
		width, height = width/2, height/2
		digit := 1
		if dx >= width {
			digit += 2
			dx -= width
		}
		if dy >= height {
			digit++
			dy -= height
		}
		name += strconv.Itoa(digit)
	}
	if dx >= width/2 {
		return name + "R"
	}
	return name + "L"
}

// tm35 projects degrees to ETRS-TM35FIN (UTM zone 35 on GRS80).
func tm35(lon, lat float64) (float64, float64) {
	const a, f, k0 = 6378137.0, 1 / 298.257222101, 0.9996
	e2 := f * (2 - f)
	ep2 := e2 / (1 - e2)
	phi, lambda := lat*math.Pi/180, (lon-27)*math.Pi/180
	sin, cos, tan := math.Sin(phi), math.Cos(phi), math.Tan(phi)
	nu := a / math.Sqrt(1-e2*sin*sin)
	t, c, A := tan*tan, ep2*cos*cos, cos*lambda
	m := a * ((1-e2/4-3*e2*e2/64-5*e2*e2*e2/256)*phi - (3*e2/8+3*e2*e2/32+45*e2*e2*e2/1024)*math.Sin(2*phi) +
		(15*e2*e2/256+45*e2*e2*e2/1024)*math.Sin(4*phi) - (35*e2*e2*e2/3072)*math.Sin(6*phi))
	easting := 500000 + k0*nu*(A+(1-t+c)*A*A*A/6+(5-18*t+t*t+72*c-58*ep2)*A*A*A*A*A/120)
	northing := k0 * (m + nu*tan*(A*A/2+(5-t+9*c+4*c*c)*A*A*A*A/24+(61-58*t+t*t+600*c-330*ep2)*A*A*A*A*A*A/720))
	return easting, northing
}

// mtkRoute places a class in a map layer and gives the zoom it starts at.
func mtkRoute(code int, geometry string) (string, int, bool) {
	area, line, point := strings.Contains(geometry, "Polygon"), strings.Contains(geometry, "LineString"), strings.Contains(geometry, "Point")
	switch {
	case area && (code == 36200 || code == 36211 || code == 36313):
		return "water", 6, true
	case line && code == 36312:
		return "stream", 10, true
	case line && code == 36311:
		return "stream", 11, true
	case area && code >= 35411 && code <= 35422:
		return "mire", 9, true
	case area && code == 35300:
		return "mire", 11, true
	case area && code == 34100:
		return "rock", 11, true
	case area && (code == 34700 || code == 34300):
		return "rock", 12, true
	case line && code == 34400:
		return "cliff", 12, true
	case area && (code == 32611 || code == 32612):
		return "farmland", 10, true
	case area && code == 32800:
		return "meadow", 12, true
	case area && code == 40200:
		return "built_up", 8, true
	case area && code >= 72100 && code < 72900:
		return "protected", 8, true
	case line && code == 52100:
		return "contour", 11, true
	case line && (code >= 12111 && code <= 12132):
		return "road", 6, true
	case line && (code == 12151 || code == 12152):
		return "road", 8, true
	case line && code == 12141:
		return "road", 10, true
	case line && (code == 12312 || code == 12313 || code == 12314 || code == 12316):
		return "path", 12, true
	case line && code >= 14110 && code <= 14121:
		return "railway", 7, true
	case line && (code == 22311 || code == 22312):
		return "powerline", 12, true
	case area && code >= 42000 && code < 43000:
		return "building", 13, true
	case point && (code == 45710 || code == 45000 || code == 36100):
		return "outdoor", 12, true
	}
	return "", 0, false
}

// routeSheet sorts a converted sheet's features into map layers and returns
// tippecanoe -L arguments (layer:file). Names come from the text layers.
func routeSheet(dir string, classes map[string]struct{ FI, EN string }) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.geojsonl"))
	if err != nil {
		return nil, err
	}
	outputs := map[string]*bufio.Writer{}
	var closers []*os.File
	defer func() {
		for _, f := range closers {
			f.Close()
		}
	}()
	writer := func(layer string) (*bufio.Writer, error) {
		if w, ok := outputs[layer]; ok {
			return w, nil
		}
		f, err := os.Create(filepath.Join(dir, layer+".json"))
		if err != nil {
			return nil, err
		}
		closers = append(closers, f)
		outputs[layer] = bufio.NewWriter(f)
		return outputs[layer], nil
	}
	for _, file := range files {
		// Every theme keeps its names in a text layer (_t): water names with
		// water, place and terrain names with terrain, and so on.
		names := strings.HasSuffix(filepath.Base(file), "_t.geojsonl")
		in, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		scanner := bufio.NewScanner(in)
		scanner.Buffer(make([]byte, 1<<20), 256<<20)
		for scanner.Scan() {
			var feature struct {
				Properties map[string]any  `json:"properties"`
				Geometry   json.RawMessage `json:"geometry"`
			}
			if err := json.Unmarshal(scanner.Bytes(), &feature); err != nil {
				in.Close()
				return nil, err
			}
			code, _ := feature.Properties["LUOKKA"].(float64)
			var geometry struct{ Type string }
			_ = json.Unmarshal(feature.Geometry, &geometry)
			layer, zoom, ok := mtkRoute(int(code), geometry.Type)
			if names && feature.Properties["TEKSTI"] != nil {
				layer, zoom, ok = "label", 10, true
			}
			if !ok {
				continue
			}
			w, err := writer(layer)
			if err != nil {
				in.Close()
				return nil, err
			}
			fmt.Fprintf(w, `{"type":"Feature","tippecanoe":{"minzoom":%d},"properties":`, zoom)
			w.Write(orderedJSON(topoProperties(feature.Properties, classes)))
			w.WriteString(`,"geometry":`)
			w.Write(feature.Geometry)
			w.WriteString("}\n")
		}
		in.Close()
		if err := scanner.Err(); err != nil {
			return nil, err
		}
	}
	var layers []string
	for layer, w := range outputs {
		if err := w.Flush(); err != nil {
			return nil, err
		}
		layers = append(layers, layer+":"+filepath.Join(dir, layer+".json"))
	}
	slices.Sort(layers)
	return layers, nil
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
	// The sheet shapefiles use upper-case LUOKKA, TEKSTI and KORARV.
	for long, short := range map[string]string{"kohdeluokka": "Kohdeluokk", "teksti": "text", "kirjasinkoko": "textsize", "tienumero": "Tienumero"} {
		if source[long] == nil && source[short] != nil {
			source[long] = source[short]
		}
	}
	if source["kohdeluokka"] == nil && source["LUOKKA"] != nil {
		source["kohdeluokka"] = source["LUOKKA"]
	}
	if text, ok := source["TEKSTI"].(string); ok && text != "" && source["teksti"] == nil {
		source["teksti"] = text
	}
	for _, field := range []string{"Korkeus", "KORARV"} {
		if metres, ok := source[field].(float64); ok && source["korkeusarvo"] == nil && metres > -1000 && metres != 0 {
			source["korkeusarvo"] = metres * 1000
		}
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
	return joinTopoTiles(ctx, root, recipe, workdir, tiles)
}
