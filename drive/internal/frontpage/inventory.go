package frontpage

import (
	"cmp"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/drive/internal/apps"
	"github.com/pkronstrom/svalbard/drive/internal/config"
	"github.com/pkronstrom/svalbard/drive/internal/inspect"
	"github.com/pkronstrom/svalbard/drive/internal/llamaserve"
	"github.com/pkronstrom/svalbard/drive/internal/mcp"
	"github.com/pkronstrom/svalbard/drive/internal/workspace"
)

type inventory struct {
	Drive     string  `json:"drive"`
	Preset    string  `json:"preset,omitempty"`
	Groups    []group `json:"groups"`
	Models    []model `json:"models,omitempty"`
	Workspace string  `json:"workspace"`
	HasSearch bool    `json:"hasSearch"`
	// HasMaps puts Maps in the rail: the drive lists map layers.
	HasMaps bool `json:"hasMaps"`
	// Generation counts rebuilds, so the page knows when to fetch it again.
	Generation int `json:"generation"`
}

type group struct {
	ID    string  `json:"id,omitempty"`
	Label string  `json:"label"`
	Items []entry `json:"items"`
}

type entry struct {
	ID           string        `json:"id,omitempty"`
	Source       string        `json:"source,omitempty"`
	Download     string        `json:"-"`
	Missing      bool          `json:"missing,omitempty"`
	Parts        []sourcePart  `json:"parts,omitempty"`
	Format       string        `json:"format,omitempty"`
	Bytes        int64         `json:"bytes,omitempty"`
	Label        string        `json:"label"`
	Description  string        `json:"description,omitempty"`
	Subheader    string        `json:"subheader,omitempty"`
	Note         string        `json:"note,omitempty"`
	Kind         string        `json:"kind"`
	Icon         string        `json:"icon"`
	Service      string        `json:"service,omitempty"`
	Command      string        `json:"command,omitempty"`
	Terminal     bool          `json:"terminal,omitempty"`
	TerminalMode string        `json:"terminalMode,omitempty"`
	RecipeID     string        `json:"recipeId,omitempty"`
	Summary      string        `json:"summary,omitempty"`
	Tags         []string      `json:"tags,omitempty"`
	Image        *previewImage `json:"image,omitempty"`
	Actions      []entryAction `json:"actions,omitempty"`
	View         string        `json:"view,omitempty"`
	// LaunchPath opens an app's service at a path inside the app, such as
	// a dataset loaded in SQLiteViz. The page joins it to the service's link.
	LaunchPath string `json:"launchPath,omitempty"`
	// Relations names the recipes this entry's recipe needs, goes with or
	// opens in; the page shows them on the entry's page.
	Relations *mcp.Relations `json:"relations,omitempty"`
}

type model struct {
	Label string `json:"label"`
	File  string `json:"file"`
}

type serviceSpec struct {
	name   string
	target string
}

type savedPage struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func buildInventory(root string, cfg config.RuntimeConfig) (inventory, map[string]serviceSpec) {
	return buildInventoryKeyed(root, cfg, map[serviceSpec]string{})
}

// buildInventoryKeyed builds the inventory, reusing a service's key from keys
// and adding new ones there, so a rebuild never moves a key to another service.
func buildInventoryKeyed(root string, cfg config.RuntimeConfig, keys map[serviceSpec]string) (inventory, map[string]serviceSpec) {
	inv := inventory{
		Drive: filepath.Base(root), Preset: cfg.Preset,
		Groups: []group{},
	}
	services := make(map[string]serviceSpec)
	keyFor := func(spec serviceSpec) string {
		if key := keys[spec]; key != "" {
			services[key] = spec
			return key
		}
		key := strconv.Itoa(len(keys) + 1)
		keys[spec], services[key] = key, spec
		return key
	}
	inv.Workspace = keyFor(serviceSpec{name: "workspace"})
	metadata, _ := mcp.LoadMetadata(root)
	var usesModels bool
	modelLabels := make(map[string]string)

	// A model can be chatted with in the browser when the drive has Open WebUI.
	var openWebUI string
	for _, g := range cfg.Groups {
		for _, item := range g.Items {
			if action, err := item.Action.DecodeBuiltin(); err == nil && item.Action.Type == "builtin" && action.Name == "open-webui" {
				openWebUI = keyFor(specFor(action))
			}
		}
	}

	groups := slices.Clone(cfg.Groups)
	slices.SortStableFunc(groups, func(a, b config.MenuGroup) int { return cmp.Compare(a.Order, b.Order) })
	for _, g := range groups {
		section := group{ID: g.ID, Label: g.Label}
		items := slices.Clone(g.Items)
		slices.SortStableFunc(items, func(a, b config.MenuItem) int { return cmp.Compare(a.Order, b.Order) })
		for _, item := range items {
			view := terminalEntry(item)
			addRecipePreview(&view, item.ID, metadata.Recipes)
			if item.Action.Type != "" && item.Action.Type != "builtin" {
				describeAction(&view, "", nil)
				section.Items = append(section.Items, view)
				continue
			}
			action, err := item.Action.DecodeBuiltin()
			if err != nil {
				describeAction(&view, "", nil)
				section.Items = append(section.Items, view)
				continue
			}
			view.Icon = actionIcon(action.Name)
			switch action.Name {
			case "web":
				continue
			case "search":
				view.Kind = "search"
				inv.HasSearch = true
			case "settings":
				view.Command = "./run settings"
				view.Terminal = true
			case "activate-shell":
				view.Command = ""
				view.Terminal = true
				view.TerminalMode = "sb"
			case "chat":
				modelLabels[filepath.Base(action.Args["model"])] = item.Label
			case "maps":
				// A map layer opens in the atlas's own Maps view.
				view.Kind = "map"
				inv.HasMaps = true
			case "open-webui":
				usesModels = true
				fallthrough
			case "browse", "apps", "documents", "wiki", "workspace", "inspect", "serve-all", "share", "mcp-serve":
				view.Kind = "launch"
				spec := specFor(action)
				view.Service = keyFor(spec)
				// An app's launch path rides on the entry, not the service, so
				// every dataset opened in one app shares its server and origin.
				// A path that could leave the app is dropped.
				if launch := action.Args["path"]; spec.name == "apps" && launch != "" {
					if _, err := apps.LaunchURL("", spec.target, launch); err == nil {
						view.LaunchPath = launch
					}
				}
				dir := map[string]string{"browse": "zim", "documents": "books"}[spec.name]
				if dir != "" && spec.target != "" && filepath.IsLocal(spec.target) {
					view.Source = spec.target
					if dir == "books" {
						view.Source = path.Join(dir, spec.target)
						view.Download = view.Source
						if strings.EqualFold(filepath.Ext(spec.target), ".md") {
							view.Parts = []sourcePart{{Label: "Document", Path: view.Source}}
						}
					}
					if info, err := os.Stat(filepath.Join(root, dir, spec.target)); err == nil && info.Mode().IsRegular() {
						view.Format = strings.ToUpper(strings.TrimPrefix(filepath.Ext(spec.target), "."))
						view.Bytes = info.Size()
					} else if os.IsNotExist(err) {
						view.Missing = true
					}
				}
			}
			if view.Kind != "terminal" {
				view.Command = ""
			} else if view.Command != "" {
				view.Terminal = true
			}
			describeAction(&view, action.Name, action.Args)
			if action.Name == "chat" && action.Args["model"] != "" && openWebUI != "" {
				view.Actions = append(view.Actions, entryAction{Kind: "open", Label: "Chat in browser", Service: openWebUI, Model: filepath.Base(action.Args["model"])})
			}
			section.Items = append(section.Items, view)
		}
		if len(section.Items) > 0 {
			inv.Groups = append(inv.Groups, section)
		}
	}
	if usesModels {
		files, _ := llamaserve.ChatModels(root)
		for _, file := range files {
			label := modelLabels[file]
			if label == "" {
				label = strings.TrimSuffix(file, filepath.Ext(file))
			}
			inv.Models = append(inv.Models, model{Label: label, File: file})
		}
	}
	inv.Groups = append(inv.Groups, sourceGroups(root)...)
	if datasets := datasetGroup(root, metadata); len(datasets.Items) > 0 {
		mergeDatasetEntries(&inv, datasets.Items)
		inv.Groups = append(inv.Groups, datasets)
	}
	addRecipeSizes(root, inv.Groups)
	return inv, services
}

// mergeDatasetEntries folds a menu entry that opens a dataset's recipe, such as
// a registry opened in SQLiteViz, into the dataset, so the catalogue lists the
// data once: under the menu entry's name, with its app as an action.
func mergeDatasetEntries(inv *inventory, datasets []entry) {
	for i := range datasets {
		d := &datasets[i]
		for g := range inv.Groups {
			items := inv.Groups[g].Items
			at := slices.IndexFunc(items, func(e entry) bool { return e.ID != "" && e.ID == d.RecipeID && e.Kind == "launch" })
			if at < 0 {
				continue
			}
			menu := items[at]
			d.Label, d.Subheader = menu.Label, cmp.Or(menu.Subheader, d.Subheader)
			if menu.Service != "" {
				d.Actions = append([]entryAction{{Kind: "open", Label: "Open in " + serviceOwner(inv, menu), Service: menu.Service, LaunchPath: menu.LaunchPath}}, d.Actions...)
			}
			inv.Groups[g].Items = slices.Delete(items, at, at+1)
			break
		}
	}
}

// serviceOwner names the entry that owns a menu entry's service, such as
// SQLiteViz for a database opened in it. Other datasets opened in the same
// app share its service, so only an entry without a launch path, the app
// itself, names it.
func serviceOwner(inv *inventory, menu entry) string {
	for _, g := range inv.Groups {
		for _, e := range g.Items {
			if e.Service == menu.Service && e.ID != menu.ID && e.LaunchPath == "" {
				return e.Label
			}
		}
	}
	return "app"
}

// addRecipeSizes gives a resource without its own file the size its recipe
// installed, as the realized manifest records it. A map tileset named after
// its recipe stands in on a vault without a manifest.
func addRecipeSizes(root string, groups []group) {
	sizes, _ := inspect.ReadManifestSizes(filepath.Join(root, "manifest.yaml"))
	for g := range groups {
		for i := range groups[g].Items {
			e := &groups[g].Items[i]
			if e.Bytes > 0 || e.ID == "" || e.Kind == "source" {
				continue
			}
			if n := sizes[e.ID]; n > 0 {
				e.Bytes = n
			} else if e.Icon == "maps" && filepath.IsLocal(e.ID) {
				if info, err := os.Stat(filepath.Join(root, "maps", e.ID+".pmtiles")); err == nil && info.Mode().IsRegular() {
					e.Bytes = info.Size()
				}
			}
		}
	}
}

func specFor(action config.BuiltinActionConfig) serviceSpec {
	spec := serviceSpec{name: action.Name}
	switch spec.name {
	case "browse":
		spec.target = action.Args["zim"]
	case "apps":
		spec.target = action.Args["app"]
	case "documents":
		spec.target = action.Args["path"]
	}
	return spec
}

func actionIcon(name string) string {
	switch name {
	case "browse", "documents", "search":
		return name
	case "maps", "wiki", "workspace":
		return name
	case "open-webui":
		return "chat"
	case "apps":
		return "apps"
	case "share", "serve-all", "mcp-serve":
		return "share"
	case "inspect", "verify", "settings":
		return "settings"
	default:
		return "terminal"
	}
}

func terminalEntry(item config.MenuItem) entry {
	view := entry{
		ID: item.ID, Label: item.Label, Description: item.Description, Subheader: item.Subheader,
		Note: item.Note, Kind: "terminal", Icon: "terminal", Command: "./run",
	}
	if len(item.Aliases) > 0 {
		alias := item.Aliases[0]
		if strings.ContainsFunc(alias, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_:.+", r))
		}) {
			alias = "'" + strings.ReplaceAll(alias, "'", "'\"'\"'") + "'"
		}
		view.Command += " " + alias
	} else if item.ID != "" && !strings.ContainsFunc(item.ID, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_:.", r))
	}) {
		view.Command += " " + item.ID
	}
	return view
}

func savedPages(root string) ([]savedPage, error) {
	pages := []savedPage{}
	folder, err := os.OpenRoot(filepath.Join(root, workspace.DirName))
	if os.IsNotExist(err) {
		return pages, nil
	}
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	err = fs.WalkDir(folder.FS(), ".", func(rel string, file fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel != "." && strings.HasPrefix(file.Name(), ".") {
			if file.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(path.Ext(rel))
		if file.Type().IsRegular() && (ext == ".html" || ext == ".htm") {
			label := strings.TrimSuffix(file.Name(), path.Ext(rel))
			if strings.EqualFold(label, "index") && path.Dir(rel) != "." {
				label = path.Base(path.Dir(rel))
			}
			label = strings.NewReplacer("-", " ", "_", " ").Replace(label)
			pages = append(pages, savedPage{Name: label, Path: rel})
		}
		return nil
	})
	return pages, err
}
