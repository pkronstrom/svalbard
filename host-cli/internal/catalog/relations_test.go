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
