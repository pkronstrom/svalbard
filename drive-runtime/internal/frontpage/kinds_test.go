package frontpage

import (
	"slices"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/drive-runtime/internal/config"
)

func findEntry(t *testing.T, inv inventory, id string) entry {
	t.Helper()
	for _, g := range inv.Groups {
		if i := slices.IndexFunc(g.Items, func(e entry) bool { return e.ID == id }); i >= 0 {
			return g.Items[i]
		}
	}
	t.Fatalf("no entry %q in %+v", id, inv.Groups)
	return entry{}
}

func actionKinds(e entry) []string {
	var kinds []string
	for _, a := range e.Actions {
		kinds = append(kinds, a.Kind+":"+a.Label)
	}
	return kinds
}

// Every entry says what it is and what can be done with it, from its menu
// action and the drive's recipes; the page decides nothing from icons.
func TestInventoryDescribesEntriesFromTheirActions(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "manifest.yaml", "realized:\n  - id: fimea\n    relative_path: data/fimea.sqlite\n")
	writeFile(t, root, ".svalbard/recipes.json", `{"fimea": {"id": "fimea", "type": "sqlite", "description": "Medicines registry"}}`)
	writeFile(t, root, "data/fimea.sqlite", "")
	writeFile(t, root, "skills/skills-core/diagram/SKILL.md", "---\nname: diagram\ndescription: Draw flowcharts from text.\n---\n\n## Steps\n")
	cfg := config.RuntimeConfig{Groups: []config.MenuGroup{
		{ID: "local-ai", Label: "Local AI", Items: []config.MenuItem{
			{ID: "open-webui", Label: "Open WebUI", Action: config.BuiltinAction("open-webui", nil)},
			{ID: "opencode", Label: "OpenCode", Action: config.BuiltinAction("agent", map[string]string{"client": "opencode"})},
			{ID: "qwen-4b", Label: "Qwen3.5 4B", Action: config.BuiltinAction("chat", map[string]string{"model": "Qwen-4B.gguf"})},
		}},
		{ID: "tools", Label: "Tools", Items: []config.MenuItem{
			{ID: "sqliteviz", Label: "SQLiteViz", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz"})},
			{ID: "fimea", Label: "Finnish pharmaceutical registry", Subheader: "Data", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz"})},
			{ID: "share-files", Label: "Share on local network", Action: config.BuiltinAction("share", nil)},
		}},
	}}
	inv, _ := buildInventory(root, cfg)

	webUI := findEntry(t, inv, "open-webui")
	if webUI.Format != "APP" || !slices.Equal(actionKinds(webUI), []string{"serve:Start Open WebUI"}) {
		t.Errorf("Open WebUI = %s %v", webUI.Format, actionKinds(webUI))
	}
	agent := findEntry(t, inv, "opencode")
	if agent.Format != "CLI" || agent.Command != "./run opencode" || !agent.Terminal {
		t.Errorf("OpenCode = %s %q terminal=%v; want a CLI that runs ./run opencode", agent.Format, agent.Command, agent.Terminal)
	}
	model := findEntry(t, inv, "qwen-4b")
	if model.Format != "MODEL" || model.Command != "./run qwen-4b" ||
		!slices.Equal(actionKinds(model), []string{"terminal:Chat in terminal", "open:Chat in browser"}) ||
		model.Actions[1].Service != webUI.Service || model.Actions[1].Model != "Qwen-4B.gguf" {
		t.Errorf("model = %s %q %+v", model.Format, model.Command, model.Actions)
	}
	if share := findEntry(t, inv, "share-files"); share.Format != "SERVICE" || share.Actions[0].Label != "Share drive" {
		t.Errorf("share = %s %+v", share.Format, share.Actions)
	}

	// The registry is listed once: as its data, named by its menu entry,
	// opened in the app its menu entry used.
	data := findEntry(t, inv, "data/fimea.sqlite")
	viewer := findEntry(t, inv, "sqliteviz")
	if data.Label != "Finnish pharmaceutical registry" || data.View != viewDataset ||
		!slices.Equal(actionKinds(data), []string{"open:Open in SQLiteViz", "download:Download original"}) || data.Actions[0].Service != viewer.Service {
		t.Errorf("dataset = %+v", data)
	}
	for _, g := range inv.Groups {
		for _, e := range g.Items {
			if e.ID == "fimea" {
				t.Errorf("the registry's menu entry is still listed in %s", g.Label)
			}
		}
	}

	skill := findEntry(t, inv, "skills/skills-core/diagram/SKILL.md")
	if skill.Format != "SKILL" || skill.Description != "Draw flowcharts from text." {
		t.Errorf("skill = %s %q", skill.Format, skill.Description)
	}
}

func TestFrontMatterReadsQuotedFields(t *testing.T) {
	fields := frontMatter(strings.NewReader("---\nname: \"p5\"\ndescription: 'Sketches on a canvas, it''s quick'\nrequires: [js-media]\n---\n# p5\n"))
	if fields["name"] != "p5" || fields["description"] != "Sketches on a canvas, it's quick" {
		t.Fatalf("front matter = %v", fields)
	}
	if len(frontMatter(strings.NewReader("# No front matter\nname: x\n"))) != 0 {
		t.Fatal("read fields from a file without front matter")
	}
}

// A dataset's menu entry that opens its app at a launch path runs its own
// app server, and its page still names the app it opens in.
func TestAppLaunchPathIsItsOwnService(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "manifest.yaml", "realized:\n  - id: fimea\n    relative_path: data/fimea.sqlite\n")
	writeFile(t, root, ".svalbard/recipes.json", `{"fimea": {"id": "fimea", "type": "sqlite"}}`)
	writeFile(t, root, "data/fimea.sqlite", "")
	launch := "index.html#/load?data_url=%2Fdata%2Ffimea.sqlite&data_format=sqlite"
	cfg := config.RuntimeConfig{Groups: []config.MenuGroup{
		{ID: "tools", Label: "Tools", Items: []config.MenuItem{
			{ID: "sqliteviz", Label: "SQLiteViz", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz"})},
			{ID: "fimea", Label: "Fimea", Subheader: "Data", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz", "path": launch})},
		}},
	}}
	inv, specs := buildInventory(root, cfg)
	data := findEntry(t, inv, "data/fimea.sqlite")
	viewer := findEntry(t, inv, "sqliteviz")
	if len(data.Actions) == 0 || data.Actions[0].Label != "Open in SQLiteViz" {
		t.Fatalf("dataset actions = %+v", data.Actions)
	}
	key := data.Actions[0].Service
	if key == viewer.Service {
		t.Errorf("the launch path shares the plain app's service %s", key)
	}
	if spec := specs[key]; spec.name != "apps" || spec.target != "sqliteviz" || spec.path != launch {
		t.Errorf("spec = %+v", spec)
	}
}
