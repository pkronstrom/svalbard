package catalog

import (
	"fmt"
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
	if err := node.Decode(&p); err != nil {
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
		for _, typ := range item.Serves {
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
