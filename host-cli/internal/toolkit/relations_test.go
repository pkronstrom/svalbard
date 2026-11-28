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
