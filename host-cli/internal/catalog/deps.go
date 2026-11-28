package catalog

import (
	"log/slog"
	"slices"
	"sort"
)

// depsForItem returns the IDs an item needs: its explicit deps plus the
// engine that serves its type, unless the item is that engine.
func depsForItem(c *Catalog, item Item) []string {
	deps := append([]string(nil), item.Deps...)
	if engine, ok := c.EngineFor(item.Type); ok && engine != item.ID && !slices.Contains(deps, engine) {
		deps = append(deps, engine)
	}
	return deps
}

// ResolveDeps takes user-selected IDs and returns the set of auto-dep IDs.
// IDs already in selectedIDs are not returned as auto-deps.
func (c *Catalog) ResolveDeps(selectedIDs map[string]bool) map[string]bool {
	autoDeps := make(map[string]bool)
	visited := make(map[string]bool)

	var visit func(id string, isAuto bool)
	visit = func(id string, isAuto bool) {
		if visited[id] {
			return
		}
		item, ok := c.recipes[id]
		if !ok {
			if isAuto {
				slog.Warn("dep not found in recipe index", "dep", id)
			}
			return
		}
		visited[id] = true
		if isAuto && !selectedIDs[id] {
			autoDeps[id] = true
		}
		for _, depID := range depsForItem(c, item) {
			visit(depID, true)
		}
	}

	for id := range selectedIDs {
		visit(id, false)
	}

	return autoDeps
}

// ResolveDepsChecked takes user-selected IDs and returns known automatic
// dependencies together with sorted IDs that could not be resolved. Unlike
// ResolveDeps, false selectedIDs entries do not seed traversal.
func (c *Catalog) ResolveDepsChecked(selectedIDs map[string]bool) (map[string]bool, []string) {
	autoDeps := make(map[string]bool)
	visited := make(map[string]bool)
	missing := make(map[string]bool)

	var visit func(id string, isAuto bool)
	visit = func(id string, isAuto bool) {
		if visited[id] {
			return
		}
		visited[id] = true

		item, ok := c.recipes[id]
		if !ok {
			missing[id] = true
			return
		}
		if isAuto && !selectedIDs[id] {
			autoDeps[id] = true
		}
		for _, depID := range depsForItem(c, item) {
			visit(depID, true)
		}
	}

	for id, selected := range selectedIDs {
		if selected {
			visit(id, false)
		}
	}

	missingIDs := make([]string, 0, len(missing))
	for id := range missing {
		missingIDs = append(missingIDs, id)
	}
	sort.Strings(missingIDs)

	return autoDeps, missingIDs
}
