package toolkit

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

func readRecipesJSON(t *testing.T, root string) map[string]map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, svalbardDir, recipesFile))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func compactJSON(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestRecipesMetadataIncludesRelations(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, svalbardDir), 0o755); err != nil {
		t.Fatal(err)
	}
	entries := []manifest.RealizedEntry{{ID: "docs", Type: "zim"}, {ID: "kiwix-serve", Type: "binary"}}
	recipes := map[string]catalog.Item{
		"docs":        {ID: "docs", Type: "zim", Description: "Docs", Tags: []string{"sewing"}},
		"kiwix-serve": {ID: "kiwix-serve", Type: "binary", Serves: []string{"zim"}},
	}
	if err := writeRecipesMetadata(context.Background(), root, entries, recipes, nil); err != nil {
		t.Fatal(err)
	}
	got := readRecipesJSON(t, root)
	var rel catalog.Relations
	if err := json.Unmarshal(got["docs"]["relations"], &rel); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rel.ServedBy, []string{"kiwix-serve"}) {
		t.Errorf("docs served_by = %v", rel.ServedBy)
	}
	if string(got["docs"]["description"]) != `"Docs"` || compactJSON(t, got["docs"]["tags"]) != `["sewing"]` {
		t.Errorf("existing fields changed: %s %s", got["docs"]["description"], got["docs"]["tags"])
	}
}

func TestRecipesMetadataRelationsAreEmptyListsNotNull(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, svalbardDir), 0o755); err != nil {
		t.Fatal(err)
	}
	entries := []manifest.RealizedEntry{{ID: "docs", Type: "zim"}}
	if err := writeRecipesMetadata(context.Background(), root, entries, map[string]catalog.Item{"docs": {ID: "docs", Type: "zim"}}, nil); err != nil {
		t.Fatal(err)
	}
	raw := compactJSON(t, readRecipesJSON(t, root)["docs"]["relations"])
	if strings.Contains(raw, "null") || !strings.Contains(raw, `"companions":[]`) {
		t.Errorf("relations = %s, want empty lists, no null", raw)
	}
}

func TestSqliteOpensWithItsTool(t *testing.T) {
	entries := []manifest.RealizedEntry{
		{ID: "fimea", Type: "sqlite", Filename: "fimea.sqlite", RelativePath: "data/fimea.sqlite"},
		{ID: "datasette-lite", Type: "app", RelativePath: "apps/datasette-lite"},
	}
	recipes := map[string]catalog.Item{
		"fimea":          {ID: "fimea", Type: "sqlite"},
		"datasette-lite": {ID: "datasette-lite", Type: "app", Opens: []catalog.OpenSpec{{Type: "sqlite"}}},
	}
	if db := oneRow(t, generatedMenu(t, entries, recipes), "fimea"); db.Action != "apps" || db.Args["app"] != "datasette-lite" {
		t.Errorf("database row = %+v, want it to open in the tool that opens sqlite", db)
	}
}

func TestSqliteWithoutToolHasNoEntry(t *testing.T) {
	entries := []manifest.RealizedEntry{{ID: "fimea", Type: "sqlite", Filename: "fimea.sqlite", RelativePath: "data/fimea.sqlite"}}
	recipes := map[string]catalog.Item{"fimea": {ID: "fimea", Type: "sqlite"}}
	if found := rowsByID(generatedMenu(t, entries, recipes), "fimea"); len(found) != 0 {
		t.Errorf("fimea row without a tool: %+v", found)
	}
}

func TestOpenWithSkipsNonAppTools(t *testing.T) {
	entries := []manifest.RealizedEntry{
		{ID: "fimea", Type: "sqlite", Filename: "fimea.sqlite", RelativePath: "data/fimea.sqlite"},
		{ID: "sqlite3", Type: "binary", RelativePath: "bin/sqlite3"},
		{ID: "sqliteviz", Type: "app", RelativePath: "apps/sqliteviz"},
	}
	recipes := map[string]catalog.Item{
		"fimea":     {ID: "fimea", Type: "sqlite"},
		"sqlite3":   {ID: "sqlite3", Type: "binary", Opens: []catalog.OpenSpec{{Type: "sqlite"}}},
		"sqliteviz": {ID: "sqliteviz", Type: "app", Opens: []catalog.OpenSpec{{Type: "sqlite"}}},
	}
	rows := generatedMenu(t, entries, recipes)
	if db := oneRow(t, rows, "fimea"); db.Action != "apps" || db.Args["app"] != "sqliteviz" {
		t.Errorf("database row = %+v, want it to open in sqliteviz", db)
	}
	if found := rowsByID(rows, "fimea@sqlite3"); len(found) != 0 {
		t.Errorf("rows for a command-line tool: %+v", found)
	}
}

func TestOpenWithSkipsDataWithOnlyNonAppTools(t *testing.T) {
	entries := []manifest.RealizedEntry{
		{ID: "fimea", Type: "sqlite", Filename: "fimea.sqlite", RelativePath: "data/fimea.sqlite"},
		{ID: "sqlite3", Type: "binary", RelativePath: "bin/sqlite3"},
	}
	recipes := map[string]catalog.Item{
		"fimea":   {ID: "fimea", Type: "sqlite"},
		"sqlite3": {ID: "sqlite3", Type: "binary", Opens: []catalog.OpenSpec{{Type: "sqlite"}}},
	}
	if found := rowsByID(generatedMenu(t, entries, recipes), "fimea"); len(found) != 0 {
		t.Errorf("fimea row with only a command-line tool: %+v", found)
	}
}

func TestOpenWithAddsRowPerExtraTool(t *testing.T) {
	entries := []manifest.RealizedEntry{
		{ID: "fimea", Type: "sqlite", Filename: "fimea.sqlite", RelativePath: "data/fimea.sqlite"},
		{ID: "datasette-lite", Type: "app", RelativePath: "apps/datasette-lite"},
		{ID: "sqliteviz", Type: "app", RelativePath: "apps/sqliteviz"},
	}
	recipes := map[string]catalog.Item{
		"fimea":          {ID: "fimea", Type: "sqlite"},
		"datasette-lite": {ID: "datasette-lite", Type: "app", Opens: []catalog.OpenSpec{{Type: "sqlite"}}},
		"sqliteviz": {ID: "sqliteviz", Type: "app", Opens: []catalog.OpenSpec{{Type: "sqlite"}},
			Menu: &catalog.MenuSpec{Label: "SQLiteViz"}},
	}
	rows := generatedMenu(t, entries, recipes)
	if db := oneRow(t, rows, "fimea"); db.Args["app"] != "datasette-lite" {
		t.Errorf("item row = %+v, want it to open in the first tool", db)
	}
	extra := oneRow(t, rows, "fimea@sqliteviz")
	if extra.Action != "apps" || extra.Args["app"] != "sqliteviz" {
		t.Errorf("extra row = %+v, want it to open in sqliteviz", extra)
	}
	if extra.Label != "Fimea — open with SQLiteViz" {
		t.Errorf("extra row label = %q", extra.Label)
	}
	if found := rowsByID(rows, "fimea@datasette-lite"); len(found) != 0 {
		t.Errorf("the first tool got an extra row too: %+v", found)
	}
}

func TestCompanionNoteOnMenuRows(t *testing.T) {
	entries := []manifest.RealizedEntry{
		{ID: "freesewing-docs", Type: "zim", Filename: "freesewing-docs.zim", RelativePath: "zim/freesewing-docs.zim"},
		{ID: "freesewing-editor", Type: "app", RelativePath: "apps/freesewing-editor"},
	}
	recipes := map[string]catalog.Item{
		"freesewing-docs": {ID: "freesewing-docs", Type: "zim"},
		"freesewing-editor": {ID: "freesewing-editor", Type: "app", Companions: []string{"freesewing-docs"},
			Menu: &catalog.MenuSpec{Label: "FreeSewing pattern editor"}},
	}
	rows := generatedMenu(t, entries, recipes)
	if docs := oneRow(t, rows, "freesewing-docs"); docs.Note != "goes with FreeSewing pattern editor" {
		t.Errorf("docs note = %q", docs.Note)
	}
	if editor := oneRow(t, rows, "freesewing-editor"); editor.Note != "goes with Freesewing Docs" {
		t.Errorf("editor note = %q", editor.Note)
	}
}

func TestCompanionNoteNeedsRealizedPartner(t *testing.T) {
	entries := []manifest.RealizedEntry{{ID: "freesewing-editor", Type: "app", RelativePath: "apps/freesewing-editor"}}
	recipes := map[string]catalog.Item{
		"freesewing-docs":   {ID: "freesewing-docs", Type: "zim"},
		"freesewing-editor": {ID: "freesewing-editor", Type: "app", Companions: []string{"freesewing-docs"}},
	}
	if editor := oneRow(t, generatedMenu(t, entries, recipes), "freesewing-editor"); editor.Note != "" {
		t.Errorf("editor note without docs = %q", editor.Note)
	}
}

const sqlitevizLaunch = "index.html#/load?data_url={item_url}&data_format=sqlite"

func launchPathFor(t *testing.T, relativePath string) string {
	t.Helper()
	entries := []manifest.RealizedEntry{
		{ID: "fimea", Type: "sqlite", Filename: filepath.Base(relativePath), RelativePath: relativePath},
		{ID: "sqliteviz", Type: "app", RelativePath: "apps/sqliteviz"},
	}
	recipes := map[string]catalog.Item{
		"fimea":     {ID: "fimea", Type: "sqlite"},
		"sqliteviz": {ID: "sqliteviz", Type: "app", Opens: []catalog.OpenSpec{{Type: "sqlite", Launch: sqlitevizLaunch}}},
	}
	db := oneRow(t, generatedMenu(t, entries, recipes), "fimea")
	if db.Action != "apps" || db.Args["app"] != "sqliteviz" {
		t.Fatalf("database row = %+v, want it to open in sqliteviz", db)
	}
	return db.Args["path"]
}

// The drive puts the app server's escaped origin in place of {origin}, so
// sqliteviz gets an absolute URL; it decodes the query once and fetches
// the result, so the path inside is escaped again.
func TestOpenWithRowCarriesLaunchPath(t *testing.T) {
	want := "index.html#/load?data_url={origin}%2Fdata%2Ffimea.sqlite&data_format=sqlite"
	if got := launchPathFor(t, "data/fimea.sqlite"); got != want {
		t.Errorf("launch path = %q, want %q", got, want)
	}
}

func TestOpenWithEncodesSpacesAndHashes(t *testing.T) {
	got := launchPathFor(t, "data/my data#1.sqlite")
	if !strings.Contains(got, "data_url={origin}%2Fdata%2Fmy%2520data%25231.sqlite&") {
		t.Errorf("launch path = %q, want the path escaped twice after {origin}", got)
	}
	// sqliteviz's router reads + as a space and & as the next parameter.
	if got := launchPathFor(t, "data/a+b&c.sqlite"); !strings.Contains(got, "data_url={origin}%2Fdata%2Fa%2Bb%26c.sqlite&") {
		t.Errorf("launch path = %q, want + and & escaped", got)
	}
}
