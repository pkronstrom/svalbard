package frontpage

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/drive/internal/config"
)

// An apply while the atlas runs adds an item; the atlas lists it without a
// restart, and a service started before keeps its key.
func TestAtlasListsWhatAnApplyAddsWhileItRuns(t *testing.T) {
	root := t.TempDir()
	guide := config.MenuItem{ID: "guide", Label: "Field guide", Action: config.BuiltinAction("browse", map[string]string{"zim": "guide.zim"})}
	writeFile(t, root, "zim/guide.zim", "zim")
	cfg := config.RuntimeConfig{Groups: []config.MenuGroup{{ID: "library", Label: "Library", Items: []config.MenuItem{guide}}}}
	writeActions(t, root, cfg)
	client, origin, stop := startDashboard(t, root, cfg)
	defer stop()

	var before inventory
	readResponse(t, requestBody(t, client, origin+"/api/inventory", http.StatusOK), &before)
	key := findEntry(t, before, "guide").Service

	writeFile(t, root, "zim/factbook.zim", "zim")
	cfg.Groups[0].Items = append(cfg.Groups[0].Items, config.MenuItem{ID: "factbook", Label: "World Factbook", Action: config.BuiltinAction("browse", map[string]string{"zim": "factbook.zim"})})
	writeActions(t, root, cfg)

	var registry registrySnapshot
	readResponse(t, requestBody(t, client, origin+"/api/registry", http.StatusOK), &registry)
	if registry.Inventory != before.Generation+1 {
		t.Fatalf("registry generation = %d, want %d", registry.Inventory, before.Generation+1)
	}
	var after inventory
	readResponse(t, requestBody(t, client, origin+"/api/inventory", http.StatusOK), &after)
	if after.Generation != registry.Inventory {
		t.Fatalf("inventory generation = %d, registry says %d", after.Generation, registry.Inventory)
	}
	if got := findEntry(t, after, "guide").Service; got != key {
		t.Fatalf("guide's service key moved from %s to %s", key, got)
	}
	if findEntry(t, after, "factbook").Service == key {
		t.Fatal("the new archive shares the guide's service key")
	}

	// Nothing changed since: the same listing, not another rebuild.
	readResponse(t, requestBody(t, client, origin+"/api/registry", http.StatusOK), &registry)
	if registry.Inventory != after.Generation {
		t.Fatalf("an unchanged drive rebuilt the listing: generation %d", registry.Inventory)
	}
}

// writeActions writes the drive's menu as an apply does, with a new
// modification time so a rewrite within the clock's step still shows.
func writeActions(t *testing.T, root string, cfg config.RuntimeConfig) {
	t.Helper()
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, ".svalbard/actions.json", string(data))
	path := filepath.Join(root, ".svalbard", "actions.json")
	stamp := time.Now().Add(time.Duration(len(data)) * time.Second)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}
