package builder

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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

// Sheet names follow the TM35 grid; the expected names are the sheets whose
// extents MML's files report (L4111L is E 308–320 km, N 6666–6678 km).
func TestTM35SheetsMatchMMLsGrid(t *testing.T) {
	for _, c := range []struct {
		e, n float64
		want string
	}{
		{310000, 6667000, "L4111L"}, {325000, 6667000, "L4111R"}, {310000, 6680000, "L4112L"},
		{335000, 6667000, "L4113L"}, {310000, 6692000, "L4121L"}, {310000, 6716000, "L4211L"},
	} {
		if got := tm35Sheet(c.e, c.n); got != c.want {
			t.Errorf("tm35Sheet(%v, %v) = %s, want %s", c.e, c.n, got, c.want)
		}
	}
	// Reference points from GDAL (EPSG:4326 to EPSG:3067): Helsinki and Lapland.
	for _, c := range [][4]float64{{24.95205, 60.17046, 386370.46, 6672157.16}, {27.5, 68.5, 520450.36, 7598694.57}} {
		if e, n := tm35(c[0], c[1]); math.Abs(e-c[2]) > 1 || math.Abs(n-c[3]) > 1 {
			t.Errorf("tm35(%v, %v) = %.2f, %.2f, want %.2f, %.2f", c[0], c[1], e, n, c[2], c[3])
		}
	}
	sheets := topoSheets([4]float64{24.9, 60.15, 25.0, 60.2})
	// The box straddles the K and L rows: open sea sheets to the south, the
	// city's sheet to the north.
	if len(sheets) != 4 || !slices.Contains(sheets, "L4131R") {
		t.Errorf("Helsinki sheets = %v", sheets)
	}
}

// Features go to map layers by class code, each with the zoom it starts at;
// text layers become labels and unknown classes are left out.
func TestRouteSheetSortsFeaturesByClass(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, lines ...string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	square := `{"type":"Polygon","coordinates":[[[24,60],[24.1,60],[24.1,60.1],[24,60]]]}`
	line := `{"type":"LineString","coordinates":[[24,60],[24.1,60.1]]}`
	write("m_L4111L_p.geojsonl",
		`{"type":"Feature","properties":{"LUOKKA":36200},"geometry":`+square+`}`,
		`{"type":"Feature","properties":{"LUOKKA":35412},"geometry":`+square+`}`,
		`{"type":"Feature","properties":{"LUOKKA":99999},"geometry":`+square+`}`)
	write("k_L4111L_v.geojsonl", `{"type":"Feature","properties":{"LUOKKA":52100,"KORARV":40.0},"geometry":`+line+`}`)
	write("m_L4111L_t.geojsonl", `{"type":"Feature","properties":{"LUOKKA":48111,"TEKSTI":"Nuuksio"},"geometry":{"type":"Point","coordinates":[24.5,60.3]}}`)
	classes := map[string]struct{ FI, EN string }{"52100": {"Korkeuskäyrä", "Contour line"}}
	layers, err := routeSheet(dir, classes)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, layer := range layers {
		names = append(names, strings.SplitN(layer, ":", 2)[0])
	}
	if strings.Join(names, ",") != "contour,label,mire,water" {
		t.Fatalf("layers = %v", names)
	}
	contour, _ := os.ReadFile(filepath.Join(dir, "contour.json"))
	if !strings.Contains(string(contour), `"tippecanoe":{"minzoom":11}`) || !strings.Contains(string(contour), `"elevation_m":40`) {
		t.Errorf("contour = %s", contour)
	}
	label, _ := os.ReadFile(filepath.Join(dir, "label.json"))
	if !strings.Contains(string(label), `"name":"Nuuksio"`) {
		t.Errorf("label = %s", label)
	}
}
