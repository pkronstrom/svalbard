package catalog

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func relationCatalog(t *testing.T, recipes map[string]string) (*Catalog, error) {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, body := range recipes {
		fsys[name+".yaml"] = &fstest.MapFile{Data: []byte(body)}
	}
	return LoadFromFS(fsys, fstest.MapFS{})
}

func TestItemParsesRelationFields(t *testing.T) {
	cat, err := relationCatalog(t, map[string]string{
		"a": "id: a\ntype: app\nserves: [zim]\nopens: [sqlite, {type: gpkg, launch: \"view.html?f={item_url}\"}]\ncompanions: [b]\n",
		"b": "id: b\ntype: zim\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	item, _ := cat.RecipeByID("a")
	if !reflect.DeepEqual(item.Serves, []string{"zim"}) {
		t.Errorf("Serves = %v", item.Serves)
	}
	want := []OpenSpec{{Type: "sqlite"}, {Type: "gpkg", Launch: "view.html?f={item_url}"}}
	if !reflect.DeepEqual(item.Opens, want) {
		t.Errorf("Opens = %+v, want %+v", item.Opens, want)
	}
	if !reflect.DeepEqual(item.Companions, []string{"b"}) {
		t.Errorf("Companions = %v", item.Companions)
	}
}

func TestOpensMappingWithoutTypeFails(t *testing.T) {
	_, err := relationCatalog(t, map[string]string{"tool": "id: tool\ntype: app\nopens: [{launch: x}]\n"})
	if err == nil || !strings.Contains(err.Error(), "tool") || !strings.Contains(err.Error(), "opens") {
		t.Fatalf("LoadFromFS() error = %v, want one naming the recipe and opens", err)
	}
}

func TestLoadRejectsTwoEnginesForOneType(t *testing.T) {
	_, err := relationCatalog(t, map[string]string{
		"a": "id: a\ntype: binary\nserves: [zim]\n",
		"b": "id: b\ntype: binary\nserves: [zim]\n",
	})
	if err == nil {
		t.Fatal("LoadFromFS() succeeded with two engines for zim")
	}
	for _, want := range []string{"zim", "a", "b"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

func TestLoadRejectsUnknownCompanion(t *testing.T) {
	_, err := relationCatalog(t, map[string]string{"docs": "id: docs\ntype: zim\ncompanions: [nope]\n"})
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("LoadFromFS() error = %v, want unknown companion nope", err)
	}
}

func TestEngineForAndCompanionsAreSymmetric(t *testing.T) {
	cat, err := relationCatalog(t, map[string]string{
		"kiwix":  "id: kiwix\ntype: binary\nserves: [zim]\n",
		"docs":   "id: docs\ntype: zim\ncompanions: [editor]\n",
		"editor": "id: editor\ntype: app\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := cat.EngineFor("zim"); !ok || id != "kiwix" {
		t.Errorf(`EngineFor("zim") = %q, %v`, id, ok)
	}
	if _, ok := cat.EngineFor("pdf"); ok {
		t.Error(`EngineFor("pdf") found an engine`)
	}
	if got := cat.Companions("docs"); !reflect.DeepEqual(got, []string{"editor"}) {
		t.Errorf(`Companions("docs") = %v`, got)
	}
	if got := cat.Companions("editor"); !reflect.DeepEqual(got, []string{"docs"}) {
		t.Errorf(`Companions("editor") = %v`, got)
	}
}

func TestUserRecipeWithServesIsSkipped(t *testing.T) {
	cat := NewTestCatalog(t)
	dir := t.TempDir()
	writeUserRecipe(t, dir, "reader.yaml", "type: zim\nurl_pattern: https://mirror.example/w_{date}.zim\nserves: [zim]\n")
	skipped := cat.LoadUserRecipes(dir)
	if len(skipped) != 1 || !strings.Contains(skipped[0].Reason, "serves") {
		t.Fatalf("skipped = %v, want reader skipped for serves", skipped)
	}
}

func TestUserRecipeCompanionToUnknownIsSkipped(t *testing.T) {
	cat := NewTestCatalog(t)
	dir := t.TempDir()
	writeUserRecipe(t, dir, "mirror.yaml", "type: zim\nurl_pattern: https://mirror.example/w_{date}.zim\ncompanions: [no-such-recipe]\n")
	skipped := cat.LoadUserRecipes(dir)
	if len(skipped) != 1 || !strings.Contains(skipped[0].Reason, "no-such-recipe") {
		t.Fatalf("skipped = %v, want mirror skipped naming no-such-recipe", skipped)
	}
	if _, ok := cat.RecipeByID("mirror"); ok {
		t.Error("skipped recipe still in the catalog")
	}
}

func TestUserRecipeCompanionToBuiltinLoads(t *testing.T) {
	cat := NewTestCatalog(t)
	dir := t.TempDir()
	writeUserRecipe(t, dir, "notes.yaml", "type: zim\nurl_pattern: https://mirror.example/w_{date}.zim\ncompanions: [ifixit]\n")
	writeUserRecipe(t, dir, "pair.yaml", "type: zim\nurl_pattern: https://mirror.example/p_{date}.zim\ncompanions: [notes]\n")
	if skipped := cat.LoadUserRecipes(dir); len(skipped) > 0 {
		t.Fatalf("LoadUserRecipes skipped %v", skipped)
	}
	if got := cat.Companions("ifixit"); !reflect.DeepEqual(got, []string{"notes"}) {
		t.Errorf(`Companions("ifixit") = %v, want [notes]`, got)
	}
	if got := cat.Companions("notes"); !reflect.DeepEqual(got, []string{"ifixit", "pair"}) {
		t.Errorf(`Companions("notes") = %v, want [ifixit pair]`, got)
	}
}

func relationRecipes() map[string]Item {
	return map[string]Item{
		"kiwix":     {ID: "kiwix", Type: "binary", Serves: []string{"zim"}},
		"docs":      {ID: "docs", Type: "zim", Companions: []string{"editor"}},
		"editor":    {ID: "editor", Type: "app"},
		"sqliteviz": {ID: "sqliteviz", Type: "app", Opens: []OpenSpec{{Type: "sqlite"}}},
		"fimea":     {ID: "fimea", Type: "sqlite"},
		"7z":        {ID: "7z", Type: "binary"},
		"archive":   {ID: "archive", Type: "zim", Deps: []string{"7z"}},
	}
}

func TestResolveRelationsFillsBothDirections(t *testing.T) {
	rel := ResolveRelations(relationRecipes(), []string{"kiwix", "docs", "editor", "sqliteviz", "fimea", "7z", "archive"})
	if got := rel["docs"]; !reflect.DeepEqual(got.ServedBy, []string{"kiwix"}) || !reflect.DeepEqual(got.Companions, []string{"editor"}) {
		t.Errorf("docs = %+v", got)
	}
	if got := rel["editor"].Companions; !reflect.DeepEqual(got, []string{"docs"}) {
		t.Errorf("editor.Companions = %v", got)
	}
	if got := rel["fimea"].OpenedBy; !reflect.DeepEqual(got, []string{"sqliteviz"}) {
		t.Errorf("fimea.OpenedBy = %v", got)
	}
	if got := rel["sqliteviz"].Opens; !reflect.DeepEqual(got, []OpenSpec{{Type: "sqlite"}}) {
		t.Errorf("sqliteviz.Opens = %v", got)
	}
	if got := rel["kiwix"].Serves; !reflect.DeepEqual(got, []string{"zim"}) {
		t.Errorf("kiwix.Serves = %v", got)
	}
	if got := rel["archive"].Needs; !reflect.DeepEqual(got, []string{"7z"}) {
		t.Errorf("archive.Needs = %v", got)
	}
}

func TestResolveRelationsDropsUnrealizedTargets(t *testing.T) {
	rel := ResolveRelations(relationRecipes(), []string{"docs", "fimea"})
	if got := rel["docs"]; len(got.Companions) != 0 || len(got.ServedBy) != 0 || got.Companions == nil {
		t.Errorf("docs = %+v, want empty non-nil lists", got)
	}
	if got := rel["fimea"].OpenedBy; got == nil || len(got) != 0 {
		t.Errorf("fimea.OpenedBy = %#v, want []", got)
	}
}

func TestResolveRelationsToolWithoutDataKeepsOpens(t *testing.T) {
	rel := ResolveRelations(relationRecipes(), []string{"sqliteviz"})
	if _, ok := rel["fimea"]; ok {
		t.Error("unrealized fimea has relations")
	}
	if got := rel["sqliteviz"].Opens; !reflect.DeepEqual(got, []OpenSpec{{Type: "sqlite"}}) {
		t.Errorf("sqliteviz.Opens = %v", got)
	}
}

func TestToolsForSortsAndMatchesType(t *testing.T) {
	cat, err := relationCatalog(t, map[string]string{
		"b-tool": "id: b-tool\ntype: app\nopens: [sqlite]\n",
		"a-tool": "id: a-tool\ntype: app\nopens: [{type: sqlite, launch: x}]\n",
		"other":  "id: other\ntype: app\nopens: [gpkg]\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := cat.ToolsFor("sqlite"); !reflect.DeepEqual(got, []string{"a-tool", "b-tool"}) {
		t.Errorf("ToolsFor(sqlite) = %v", got)
	}
}

func TestOpenedByExcludesSelf(t *testing.T) {
	recipes := map[string]Item{
		"viewer": {ID: "viewer", Type: "sqlite", Opens: []OpenSpec{{Type: "sqlite"}}},
		"fimea":  {ID: "fimea", Type: "sqlite"},
	}
	rel := ResolveRelations(recipes, []string{"viewer", "fimea"})
	if !reflect.DeepEqual(rel["viewer"].OpenedBy, []string{}) {
		t.Errorf("viewer opened_by = %v, want it not to open itself", rel["viewer"].OpenedBy)
	}
	if !reflect.DeepEqual(rel["fimea"].OpenedBy, []string{"viewer"}) {
		t.Errorf("fimea opened_by = %v, want [viewer]", rel["fimea"].OpenedBy)
	}
}

func TestServesDuplicateTypeMessage(t *testing.T) {
	_, err := relationCatalog(t, map[string]string{"kiwix": "id: kiwix\ntype: binary\nserves: [zim, zim]\n"})
	if err == nil || !strings.Contains(err.Error(), "kiwix lists zim twice") {
		t.Fatalf("LoadFromFS() error = %v, want \"recipe kiwix lists zim twice\"", err)
	}
}

func TestOpensMappingUnknownKeyFails(t *testing.T) {
	_, err := relationCatalog(t, map[string]string{"tool": "id: tool\ntype: app\nopens: [{type: sqlite, lunch: x}]\n"})
	if err == nil || !strings.Contains(err.Error(), "lunch") {
		t.Fatalf("LoadFromFS() error = %v, want one naming the unknown key lunch", err)
	}
}

func TestUserCompanionDeclaredBeforeItsTargetLoads(t *testing.T) {
	cat := NewTestCatalog(t)
	dir := t.TempDir()
	// a.yaml sorts first and names z, which has not loaded yet.
	writeUserRecipe(t, dir, "a.yaml", "type: zim\nurl_pattern: https://mirror.example/a_{date}.zim\ncompanions: [z]\n")
	writeUserRecipe(t, dir, "z.yaml", "type: zim\nurl_pattern: https://mirror.example/z_{date}.zim\n")
	if skipped := cat.LoadUserRecipes(dir); len(skipped) > 0 {
		t.Fatalf("LoadUserRecipes skipped %v", skipped)
	}
	if got := cat.Companions("z"); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf(`Companions("z") = %v, want [a]`, got)
	}
}
