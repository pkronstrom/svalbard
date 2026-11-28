package commands

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

func suggestCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	fsys := fstest.MapFS{}
	for id, body := range map[string]string{
		"kiwix":     "type: binary\nserves: [zim]\n",
		"docs":      "type: zim\ncompanions: [editor]\n",
		"editor":    "type: app\n",
		"sqliteviz": "type: app\nopens: [sqlite]\n",
		"fimea":     "type: sqlite\n",
		"7z":        "type: binary\n",
		"archive":   "type: zim\ndeps: [7z]\n",
	} {
		fsys[id+".yaml"] = &fstest.MapFile{Data: []byte("id: " + id + "\n" + body)}
	}
	cat, err := catalog.LoadFromFS(fsys, fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestSuggestionsListToolsAndCompanionsNotYetSelected(t *testing.T) {
	got := Suggestions(suggestCatalog(t), []string{"fimea", "docs"}, []string{"fimea", "docs"})
	want := []Suggestion{{Kind: "companion", ID: "editor", For: "docs"}, {Kind: "opens", ID: "sqliteviz", For: "fimea"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Suggestions = %+v, want %+v", got, want)
	}
}

func TestSuggestionsSkipAlreadySelected(t *testing.T) {
	got := Suggestions(suggestCatalog(t), []string{"fimea", "sqliteviz", "docs", "editor"}, []string{"fimea", "docs"})
	if len(got) != 0 {
		t.Errorf("Suggestions = %+v, want none", got)
	}
}

func TestRelationLinesOrderAndOmission(t *testing.T) {
	cat := suggestCatalog(t)
	if got, want := RelationLines(cat, "archive"), []string{"Needs: 7z", "Engine: kiwix"}; !reflect.DeepEqual(got, want) {
		t.Errorf("archive lines = %v, want %v", got, want)
	}
	if got, want := RelationLines(cat, "docs"), []string{"Engine: kiwix", "Goes with: editor"}; !reflect.DeepEqual(got, want) {
		t.Errorf("docs lines = %v, want %v", got, want)
	}
	if got, want := RelationLines(cat, "fimea"), []string{"Opened with: sqliteviz"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fimea lines = %v, want %v", got, want)
	}
	if got, want := RelationLines(cat, "sqliteviz"), []string{"Opens: sqlite"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sqliteviz lines = %v, want %v", got, want)
	}
	if got, want := RelationLines(cat, "kiwix"), []string{"Serves: zim"}; !reflect.DeepEqual(got, want) {
		t.Errorf("kiwix lines = %v, want %v", got, want)
	}
}

func TestEngineLabelOnlyForServedTypesPresent(t *testing.T) {
	cat := suggestCatalog(t)
	if got := EngineLabel(cat, "kiwix", []string{"kiwix", "docs"}); got != "engine for zim" {
		t.Errorf("EngineLabel with a zim = %q", got)
	}
	if got := EngineLabel(cat, "kiwix", []string{"kiwix", "fimea"}); got != "" {
		t.Errorf("EngineLabel without a zim = %q, want empty", got)
	}
}

func TestPlanLabelsEngineRows(t *testing.T) {
	cat := suggestCatalog(t)
	m := manifest.Manifest{Desired: manifest.DesiredState{Items: []string{"docs", "kiwix"}}}
	d := DescribePlan(cat, m)
	var out strings.Builder
	if err := WritePlanDetail(&out, d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "+ kiwix  (engine for zim)") {
		t.Errorf("plan output = %q, want the kiwix row labelled as the zim engine", out.String())
	}
	if strings.Contains(out.String(), "+ docs  (") {
		t.Errorf("plan output = %q, docs is not an engine", out.String())
	}
}
