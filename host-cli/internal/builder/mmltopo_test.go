package builder

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
)

// A feature keeps its name, its type in both languages and the attributes a
// map reader uses; MTK's identifiers, accuracy codes and dates are dropped.
func TestTopoPropertiesKeepWhatAReaderUses(t *testing.T) {
	classes := map[string]struct{ FI, EN string }{"12313": {"Polku", "Path"}, "52100": {"Korkeuskäyrä", "Contour line"}}
	path := orderedJSON(topoProperties(map[string]any{"id": 1.0, "mtk_id": 2.0, "gid": "FI.x", "alkupvm": "2024/01/01",
		"kohdeluokka": 12313.0, "nimi_suomi": "Kalliopolku", "nimi_ruotsi": nil}, classes))
	if string(path) != `{"_class":12313,"name":"Kalliopolku","type":"Polku / Path"}` {
		t.Errorf("path = %s", path)
	}
	contour := orderedJSON(topoProperties(map[string]any{"kohdeluokka": 52100.0, "korkeusarvo": 85000.0}, classes))
	if string(contour) != `{"_class":52100,"type":"Korkeuskäyrä / Contour line","elevation_m":85}` {
		t.Errorf("contour = %s", contour)
	}
	label := orderedJSON(topoProperties(map[string]any{"kohdeluokka": 48111.0, "teksti": "Olhavanvuori", "kirjasinkoko": 150.0}, classes))
	if string(label) != `{"_class":48111,"name":"Olhavanvuori","_size":150}` {
		t.Errorf("label = %s", label)
	}
}

// Each class is read for the area from the mirror, tiled at its zoom range,
// and the tiles join into the recipe's one PMTiles file; an overview keeps
// only the overview classes.
func TestMMLTopoReadsTheAreaAndJoinsTheLayers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var calls []string
	previous := runToolCommand
	runToolCommand = func(_ context.Context, _, _, _, tool string, args []string) (string, error) {
		calls = append(calls, tool+" "+strings.Join(args, " "))
		switch tool {
		case "ogr2ogr":
			raw := args[len(args)-3] // output, source, layer
			feature := `{"type":"Feature","properties":{"kohdeluokka":36200},"geometry":{"type":"Point","coordinates":[26.9,61.2]}}` + "\n"
			return "", os.WriteFile(raw, []byte(feature), 0o644)
		case "tippecanoe", "tile-join":
			return "", os.WriteFile(args[2], []byte("tiles"), 0o644)
		}
		return "", nil
	}
	t.Cleanup(func() { runToolCommand = previous })

	root := t.TempDir()
	recipe := catalog.Item{ID: "topo", Type: "pmtiles", Build: &catalog.BuildSpec{Family: "mml-topo", Config: map[string]string{
		"source": "https://mirror.invalid/gpkg/", "snapshot": "25-04-03", "area": "26.7,61.1,27.0,61.2", "detail": "overview"}}}
	entries, err := buildMMLTopo(root, recipe, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].RelativePath != filepath.Join("maps", "topo.pmtiles") {
		t.Fatalf("entries = %+v", entries)
	}
	var extracts int
	for _, call := range calls {
		if strings.HasPrefix(call, "ogr2ogr ") {
			extracts++
			if !strings.Contains(call, "-spat 26.7 61.1 27.0 61.2 -spat_srs EPSG:4326") || !strings.Contains(call, "/vsicurl/https://mirror.invalid/gpkg/MTK-") {
				t.Errorf("extract = %s", call)
			}
		}
		if strings.HasPrefix(call, "tippecanoe ") && !strings.Contains(call, "-z 11") {
			t.Errorf("overview tiles past zoom 11: %s", call)
		}
	}
	overview := 0
	for _, layer := range topoLayers {
		if layer.overview {
			overview++
		}
	}
	if extracts != overview || !strings.HasPrefix(calls[len(calls)-1], "tile-join ") {
		t.Errorf("extracts = %d, want %d overview classes, then a join; last = %s", extracts, overview, calls[len(calls)-1])
	}
}
