package commands

import (
	"slices"
	"sort"
	"strings"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
)

// Suggestion is a recipe worth adding because of something just added: a
// tool that opens it ("opens") or a companion ("companion").
type Suggestion struct {
	Kind string // "opens" or "companion"
	ID   string // the suggested recipe
	For  string // the added recipe it relates to
}

// Suggestions returns the tools that open an added recipe's type and the
// companions of added recipes that desired does not already hold, sorted by
// kind and id, each id once.
func Suggestions(cat *catalog.Catalog, desired, added []string) []Suggestion {
	have := make(map[string]bool, len(desired))
	for _, id := range desired {
		have[id] = true
	}
	seen := make(map[string]bool)
	var out []Suggestion
	add := func(kind, id, forID string) {
		if have[id] || seen[kind+"\x00"+id] {
			return
		}
		seen[kind+"\x00"+id] = true
		out = append(out, Suggestion{Kind: kind, ID: id, For: forID})
	}
	for _, id := range added {
		item, ok := cat.RecipeByID(id)
		if !ok {
			continue
		}
		for _, tool := range cat.ToolsFor(item.Type) {
			add("opens", tool, id)
		}
		for _, companion := range cat.Companions(id) {
			add("companion", companion, id)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// RelationLines describes a recipe's relations, one line per kind, leaving
// out kinds it has none of.
func RelationLines(cat *catalog.Catalog, id string) []string {
	item, ok := cat.RecipeByID(id)
	if !ok {
		return nil
	}
	var lines []string
	line := func(label string, ids []string) {
		if len(ids) > 0 {
			lines = append(lines, label+": "+strings.Join(ids, ", "))
		}
	}
	line("Needs", item.Deps)
	if engine, ok := cat.EngineFor(item.Type); ok && engine != id {
		line("Engine", []string{engine})
	}
	line("Serves", item.Serves)
	var opens []string
	for _, open := range item.Opens {
		opens = append(opens, open.Type)
	}
	line("Opens", opens)
	line("Opened with", cat.ToolsFor(item.Type))
	line("Goes with", cat.Companions(id))
	return lines
}

// EngineLabel names the types id serves that another desired recipe has,
// as "engine for zim, pmtiles", or "" when it serves none of them. It
// describes the recipe's role, not how it was picked.
func EngineLabel(cat *catalog.Catalog, id string, desired []string) string {
	item, ok := cat.RecipeByID(id)
	if !ok || len(item.Serves) == 0 {
		return ""
	}
	var types []string
	for _, other := range desired {
		if other == id {
			continue
		}
		o, ok := cat.RecipeByID(other)
		if ok && slices.Contains(item.Serves, o.Type) && !slices.Contains(types, o.Type) {
			types = append(types, o.Type)
		}
	}
	if len(types) == 0 {
		return ""
	}
	sort.Strings(types)
	return "engine for " + strings.Join(types, ", ")
}
