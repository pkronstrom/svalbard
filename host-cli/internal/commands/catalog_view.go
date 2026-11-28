package commands

import (
	"slices"
	"sort"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
)

// ItemView is one recipe as a person choosing a vault's contents reads it.
type ItemView struct {
	ID, Label, Type, Strategy, Description, Summary, License string
	Tags, Requires, InPresets, Relations                     []string
	SizeGB                                                   float64
	PerPlatform                                              bool
	PreviewURL, PreviewAlt                                   string
}

// PackView is a pack and the recipes it brings.
type PackView struct {
	Name, Description string
	Items             []string
}

// GroupView is a display group of packs.
type GroupView struct {
	Name  string
	Packs []PackView
}

// PresetView is a preset a new vault can start from. Label is its edition
// name; Regional names, by region, the preset of that region that extends
// it, such as finland-128 for default-128.
type PresetView struct {
	Name, Label, Description, Region string
	ContentGB, TargetGB              float64
	Items                            []string
	Custom                           bool
	Regional                         map[string]string
}

// RegionView describes a region's editions, from its region file.
type RegionView struct {
	Name, Label, Description string
}

// CatalogView is the catalog arranged for choosing a vault's contents.
type CatalogView struct {
	Items      map[string]ItemView
	Groups     []GroupView
	Presets    []PresetView
	Regions    []string
	RegionInfo []RegionView // the regions other than default, described
}

// BuildCatalogView arranges cat for a vault that targets platforms. Groups
// hold the catalog's packs, with every recipe in no pack under "Other".
// Each item's Requires lists what selecting it alone pulls in, and its
// Relations the tools, engines and companions it goes with.
func BuildCatalogView(cat *catalog.Catalog, platforms []string) CatalogView {
	view := CatalogView{Items: make(map[string]ItemView), Regions: cat.Regions()}
	inPresets := make(map[string][]string)
	for _, region := range view.Regions {
		for _, p := range cat.PresetsForRegion(region) {
			resolved, err := cat.ResolvePreset(p.Name)
			if err != nil {
				continue
			}
			view.Presets = append(view.Presets, PresetView{
				Name: p.Name, Label: p.Label, Description: p.Description, Region: p.Region,
				ContentGB: resolved.ContentSizeGB(platforms), TargetGB: p.TargetSizeGB,
				Items: resolved.Sources, Custom: p.IsUser(),
			})
			for _, id := range resolved.Sources {
				inPresets[id] = append(inPresets[id], p.Name)
			}
		}
	}

	// A preset of another region that extends this one adds that region's
	// material to it.
	for i, p := range view.Presets {
		for _, other := range view.Presets {
			if other.Region != p.Region && other.Region != "default" && slices.Contains(presetExtends(cat, other.Name), p.Name) {
				if view.Presets[i].Regional == nil {
					view.Presets[i].Regional = map[string]string{}
				}
				view.Presets[i].Regional[other.Region] = other.Name
			}
		}
	}
	for _, region := range view.Regions {
		if region == "default" {
			continue
		}
		info := RegionView{Name: region, Label: region}
		if file, ok := cat.RegionInfo(region); ok {
			info.Label, info.Description = file.Label, file.Description
		}
		view.RegionInfo = append(view.RegionInfo, info)
	}

	groups := make(map[string]*GroupView)
	inPack := make(map[string]bool)
	for _, p := range cat.Packs() {
		resolved, err := cat.ResolvePreset(p.Name)
		if err != nil {
			continue
		}
		g, ok := groups[p.DisplayGroup]
		if !ok {
			g = &GroupView{Name: p.DisplayGroup}
			groups[p.DisplayGroup] = g
		}
		pack := PackView{Name: p.Name, Description: p.Description}
		for _, item := range resolved.Items {
			pack.Items = append(pack.Items, item.ID)
			inPack[item.ID] = true
		}
		g.Packs = append(g.Packs, pack)
	}
	var loose []string
	for _, item := range cat.AllRecipes() {
		view.Items[item.ID] = itemView(cat, item, platforms, inPresets[item.ID])
		if !inPack[item.ID] {
			loose = append(loose, item.ID)
		}
	}
	if len(loose) > 0 {
		g, ok := groups["Other"]
		if !ok {
			g = &GroupView{Name: "Other"}
			groups["Other"] = g
		}
		g.Packs = append(g.Packs, PackView{
			Name:        "individual-items",
			Description: "Recipes not included in any pack",
			Items:       loose,
		})
	}
	for _, g := range groups {
		view.Groups = append(view.Groups, *g)
	}
	sort.Slice(view.Groups, func(i, j int) bool { return view.Groups[i].Name < view.Groups[j].Name })
	return view
}

func itemView(cat *catalog.Catalog, item catalog.Item, platforms, presets []string) ItemView {
	v := ItemView{
		ID: item.ID, Type: item.Type, Strategy: item.Strategy, Description: item.Description,
		Tags: item.Tags, InPresets: slices.Clone(presets),
		SizeGB: item.SizeGBFor(platforms), PerPlatform: item.PerPlatform(),
	}
	if item.License != nil {
		v.License = item.License.ID
	}
	if item.Menu != nil {
		v.Label = item.Menu.Label
	}
	if item.Preview != nil {
		v.Summary = item.Preview.Summary
		if item.Preview.Image != nil {
			v.PreviewURL, v.PreviewAlt = item.Preview.Image.URL, item.Preview.Image.Alt
		}
	}
	v.Requires, _ = RequiredDependencies(cat, []string{item.ID})
	v.Relations = RelationLines(cat, item.ID)
	return v
}

func presetExtends(cat *catalog.Catalog, name string) []string {
	p, _ := cat.PresetByName(name)
	return p.Extends
}
