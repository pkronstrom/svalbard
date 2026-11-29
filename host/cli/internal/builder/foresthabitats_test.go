package builder

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
)

func foragingSpec() *catalog.BuildSpec {
	return &catalog.BuildSpec{
		Family: "forest-habitats",
		Config: map[string]string{"layer_name": "foraging", "note": "Indicative only", "caution_pine": "False morel: toxic raw"},
		Habitats: []catalog.BuildHabitat{
			{Code: 3, Name: "Bilberry forest", Berries: "Bilberry", Mushrooms: map[string]string{"pine": "Pine bolete", "spruce": "Cep"}},
			{Code: 7, Name: "Open bog", Berries: "Cloudberry", Caution: "Water hemlock"},
		},
	}
}

// Each polygon carries what grows there, in reading order, with the
// mushrooms and cautions of its dominant tree; unknown codes are dropped.
func TestDescribeHabitatsJoinsTheRecipesTable(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "in.geojsonl")
	square := `{"type":"Polygon","coordinates":[[[24,60],[24.1,60],[24.1,60.1],[24,60]]]}`
	lines := []string{
		`{"type":"Feature","properties":{"code":31},"geometry":` + square + `}`,
		`{"type":"Feature","properties":{"code":70},"geometry":` + square + `}`,
		`{"type":"Feature","properties":{"code":90},"geometry":` + square + `}`,
	}
	if err := os.WriteFile(input, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "out.geojsonl")
	if err := describeHabitats(input, output, foragingSpec()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(got) != 2 {
		t.Fatalf("features = %d, want 2 (the unknown class dropped):\n%s", len(got), data)
	}
	want := `{"_habitat":3,"name":"Bilberry forest","tree":"Mänty / Pine","berries":"Bilberry","mushrooms":"Pine bolete","caution":"False morel: toxic raw","note":"Indicative only"}`
	if !strings.Contains(got[0], `"properties":`+want) {
		t.Errorf("pine bilberry forest = %s\nwant properties %s", got[0], want)
	}
	var bog struct{ Properties map[string]any }
	if err := json.Unmarshal([]byte(got[1]), &bog); err != nil {
		t.Fatal(err)
	}
	if bog.Properties["caution"] != "Water hemlock" || bog.Properties["tree"] != nil || bog.Properties["mushrooms"] != nil {
		t.Errorf("open bog = %v; want its own caution and no tree", bog.Properties)
	}
}

// The family resamples the six rasters, classifies, polygonizes, attributes
// and tiles, and records the PMTiles file as the recipe's entry.
func TestForestHabitatsRunsTheChainIntoTheVault(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SVALBARD_CACHE_DIRS", "")
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	spec := foragingSpec()
	for _, raster := range forestRasters {
		name := raster.role + "_vmi1x_1923.tif"
		spec.Assets = append(spec.Assets, catalog.BuildAsset{URL: "https://example.invalid/" + name, Dest: raster.role + ".tif"})
		source := filepath.Join(cache, "svalbard", "build", "foraging", "sources", name)
		if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte("raster"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var tools []string
	previous := runToolCommand
	runToolCommand = func(_ context.Context, _, _, _, tool string, args []string) (string, error) {
		tools = append(tools, tool+" "+args[0])
		switch {
		case tool == "ogr2ogr":
			line := `{"type":"Feature","properties":{"code":31},"geometry":{"type":"Polygon","coordinates":[[[24,60],[24.1,60],[24.1,60.1],[24,60]]]}}` + "\n"
			return "", os.WriteFile(args[len(args)-3], []byte(line), 0o644)
		case tool == "tippecanoe":
			return "", os.WriteFile(args[2], []byte("pmtiles"), 0o644)
		}
		return "", nil
	}
	t.Cleanup(func() { runToolCommand = previous })

	root := t.TempDir()
	entries, err := buildForestHabitats(root, catalog.Item{ID: "foraging", Type: "pmtiles", Build: spec}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := "gdalwarp -q,gdalwarp -q,gdalwarp -q,gdalwarp -q,gdalwarp -q,gdalwarp -q,gdal raster,gdal raster,ogr2ogr -f,tippecanoe -q"
	if strings.Join(tools, ",") != want {
		t.Errorf("tools = %v", tools)
	}
	if len(entries) != 1 || entries[0].RelativePath != filepath.Join("maps", "foraging.pmtiles") {
		t.Fatalf("entries = %+v", entries)
	}
	if !strings.Contains(habitatExpression(), "P==4 ? 7") {
		t.Error("open bogs are not classified")
	}
}
