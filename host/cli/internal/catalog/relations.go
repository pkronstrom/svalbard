package catalog

import (
	"bytes"
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// OpenSpec is one type a tool opens. Launch, when set, is the path and query
// the tool opens at, with {item_url} standing for the item's URL.
type OpenSpec struct {
	Type   string `yaml:"type" json:"type"`
	Launch string `yaml:"launch,omitempty" json:"launch,omitempty"`
}

// UnmarshalYAML accepts a bare type ("sqlite") or a mapping with type and launch.
func (o *OpenSpec) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*o = OpenSpec{Type: node.Value}
		return nil
	}
	type plain OpenSpec
	var p plain
	// Decode through a decoder that rejects unknown keys, so a misspelled
	// "launch" fails instead of silently opening at the item's root.
	data, err := yaml.Marshal(node)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return err
	}
	*o = OpenSpec(p)
	return nil
}

// validateRelations checks serves, opens and companions and builds the
// engine index: one engine per type, every opens entry names a type and
// every companion exists.
func (c *Catalog) validateRelations() error {
	c.engines = make(map[string]string)
	ids := make([]string, 0, len(c.recipes))
	for id := range c.recipes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		item := c.recipes[id]
		seenTypes := make(map[string]bool)
		for _, typ := range item.Serves {
			if seenTypes[typ] {
				return fmt.Errorf("recipe %s lists %s twice in serves", id, typ)
			}
			seenTypes[typ] = true
			if other, ok := c.engines[typ]; ok {
				return fmt.Errorf("recipes %s and %s both serve type %q; a type has one engine", other, id, typ)
			}
			c.engines[typ] = id
		}
		for i, open := range item.Opens {
			if strings.TrimSpace(open.Type) == "" {
				return fmt.Errorf("recipe %s: opens[%d] needs a type", id, i)
			}
		}
		for _, companion := range item.Companions {
			if _, ok := c.recipes[companion]; !ok {
				return fmt.Errorf("recipe %s: companion %q not found", id, companion)
			}
		}
	}
	return nil
}

// dropUnknownCompanions removes the user recipes among ids whose companions
// the catalog lacks, until none is left, and returns them as skipped. A
// companion may be another user recipe, so this runs after every user
// directory has loaded.
func (c *Catalog) dropUnknownCompanions(ids []string) []SkippedRecipe {
	var skipped []SkippedRecipe
	for changed := true; changed; {
		changed = false
		for _, id := range ids {
			item, ok := c.recipes[id]
			if !ok {
				continue
			}
			for _, companion := range item.Companions {
				if _, known := c.recipes[companion]; known {
					continue
				}
				delete(c.recipes, id)
				skipped = append(skipped, SkippedRecipe{ID: id, Path: item.Path, Reason: fmt.Sprintf("companion %q not found", companion)})
				changed = true
				break
			}
		}
	}
	return skipped
}

// EngineFor returns the recipe that serves typ.
func (c *Catalog) EngineFor(typ string) (string, bool) {
	id, ok := c.engines[typ]
	return id, ok
}

// Companions returns the sorted IDs that go with id: those it declares and
// those that declare it, limited to recipes the catalog has.
func (c *Catalog) Companions(id string) []string {
	set := make(map[string]bool)
	if item, ok := c.recipes[id]; ok {
		for _, companion := range item.Companions {
			set[companion] = true
		}
	}
	for other, item := range c.recipes {
		for _, companion := range item.Companions {
			if companion == id {
				set[other] = true
			}
		}
	}
	var out []string
	for companion := range set {
		if _, ok := c.recipes[companion]; ok && companion != id {
			out = append(out, companion)
		}
	}
	sort.Strings(out)
	return out
}

// ToolsFor returns the sorted IDs of recipes that open typ.
func (c *Catalog) ToolsFor(typ string) []string {
	return toolsFor(c.recipes, typ)
}

func toolsFor(recipes map[string]Item, typ string) []string {
	var out []string
	for id, item := range recipes {
		for _, open := range item.Opens {
			if open.Type == typ {
				out = append(out, id)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// Relations are one realized recipe's links to other realized recipes, as
// written to the vault for the drive menu and web page. Every list is sorted
// and non-nil.
type Relations struct {
	Needs      []string   `json:"needs"`
	Serves     []string   `json:"serves"`
	Opens      []OpenSpec `json:"opens"`
	ServedBy   []string   `json:"served_by"`
	OpenedBy   []string   `json:"opened_by"`
	Companions []string   `json:"companions"`
}

// ResolveRelations returns the relations of each realized recipe, limited to
// other realized recipes, with both directions filled in. Engines come from
// the recipes' serves fields, so no catalog is needed.
func ResolveRelations(recipes map[string]Item, realized []string) map[string]Relations {
	present := make(map[string]bool, len(realized))
	for _, id := range realized {
		if _, ok := recipes[id]; ok {
			present[id] = true
		}
	}
	engines := make(map[string]string)
	for id, item := range recipes {
		for _, typ := range item.Serves {
			engines[typ] = id
		}
	}
	keep := func(ids []string) []string {
		out := []string{}
		seen := map[string]bool{}
		for _, id := range ids {
			if present[id] && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		sort.Strings(out)
		return out
	}

	out := make(map[string]Relations, len(present))
	for id := range present {
		item := recipes[id]
		var partners []string
		partners = append(partners, item.Companions...)
		for other, o := range recipes {
			if slices.Contains(o.Companions, id) {
				partners = append(partners, other)
			}
		}
		var servedBy []string
		if engine, ok := engines[item.Type]; ok && engine != id {
			servedBy = append(servedBy, engine)
		}
		// A tool whose own type it opens does not open itself.
		openedBy := slices.DeleteFunc(toolsFor(recipes, item.Type), func(tool string) bool { return tool == id })
		serves := append([]string{}, item.Serves...)
		sort.Strings(serves)
		opens := append([]OpenSpec{}, item.Opens...)
		sort.Slice(opens, func(i, j int) bool { return opens[i].Type < opens[j].Type })
		out[id] = Relations{
			Needs:      keep(item.Deps),
			Serves:     serves,
			Opens:      opens,
			ServedBy:   keep(servedBy),
			OpenedBy:   keep(openedBy),
			Companions: keep(partners),
		}
	}
	return out
}
