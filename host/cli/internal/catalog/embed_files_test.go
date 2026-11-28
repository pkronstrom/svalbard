package catalog

import (
	"io/fs"
	"os/exec"
	"path"
	"slices"
	"strings"
	"testing"
)

// The binary embeds catalog/recipes and catalog/presets as they are on disk.
// They must be the files git tracks there and nothing else: a personal
// *.local.* recipe or a builder's node_modules would otherwise ship inside a
// local build. Embedding already leaves out names that start with "." or "_".
func TestEmbeddedCatalogIsTheTrackedCatalog(t *testing.T) {
	root, err := devRepoRoot()
	if err != nil {
		t.Skip(err)
	}
	out, err := exec.Command("git", "-C", root, "ls-files", "catalog/recipes", "catalog/presets").Output()
	if err != nil {
		t.Skipf("git ls-files: %v", err)
	}
	var tracked []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		rel := strings.TrimPrefix(line, "catalog/")
		hidden := slices.ContainsFunc(strings.Split(rel, "/"), func(part string) bool {
			return strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_")
		})
		if !hidden {
			tracked = append(tracked, rel)
		}
	}
	var embedded []string
	if err := fs.WalkDir(embeddedData, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			embedded = append(embedded, p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(tracked)
	slices.Sort(embedded)
	for _, p := range embedded {
		if _, found := slices.BinarySearch(tracked, p); !found {
			t.Errorf("embedded but not tracked: catalog/%s (remove it or move it to local/)", p)
		}
	}
	for _, p := range tracked {
		if _, found := slices.BinarySearch(embedded, p); !found {
			t.Errorf("tracked but not embedded: catalog/%s", path.Clean(p))
		}
	}
}
