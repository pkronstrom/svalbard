package frontpage

import (
	"slices"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/drive/internal/config"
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
		!slices.Equal(actionKinds(model), []string{"terminal:Start chat", "open:Chat in browser"}) ||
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

// Datasets opened in one app at their own launch paths share the app's
// service, so one server and one origin serve them all. Each open action
// carries its launch path and names the app, not another dataset's row.
func TestAppLaunchPathsShareTheAppService(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "manifest.yaml", "realized:\n  - id: fimea\n    relative_path: data/fimea.sqlite\n  - id: other\n    relative_path: data/other.sqlite\n")
	writeFile(t, root, ".svalbard/recipes.json", `{"fimea": {"id": "fimea", "type": "sqlite"}, "other": {"id": "other", "type": "sqlite"}}`)
	writeFile(t, root, "data/fimea.sqlite", "")
	writeFile(t, root, "data/other.sqlite", "")
	inv, specs := buildInventory(root, twoDatasetsMenu())
	viewer := findEntry(t, inv, "sqliteviz")
	for rel, launch := range map[string]string{"data/fimea.sqlite": fimeaLaunch, "data/other.sqlite": otherLaunch} {
		data := findEntry(t, inv, rel)
		if len(data.Actions) == 0 || data.Actions[0].Label != "Open in SQLiteViz" {
			t.Errorf("%s actions = %+v", rel, data.Actions)
			continue
		}
		if open := data.Actions[0]; open.Service != viewer.Service || open.LaunchPath != launch {
			t.Errorf("%s opens service %s at %q; want %s at %q", rel, open.Service, open.LaunchPath, viewer.Service, launch)
		}
	}
	if spec := specs[viewer.Service]; spec != (serviceSpec{name: "apps", target: "sqliteviz"}) {
		t.Errorf("spec = %+v", spec)
	}
}

// A launch row that is not folded into a dataset keeps its launch path; one
// that could leave the app is dropped and opens the app itself.
func TestAppLaunchRowKeepsOnlyASafePath(t *testing.T) {
	cfg := config.RuntimeConfig{Groups: []config.MenuGroup{{ID: "tools", Label: "Tools", Items: []config.MenuItem{
		{ID: "a@sqliteviz", Label: "A", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz", "path": fimeaLaunch})},
		{ID: "b@sqliteviz", Label: "B", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz", "path": "../../.svalbard/recipes.json"})},
	}}}}
	inv, _ := buildInventory(t.TempDir(), cfg)
	if a := findEntry(t, inv, "a@sqliteviz"); a.LaunchPath != fimeaLaunch {
		t.Errorf("a launch path = %q", a.LaunchPath)
	}
	if b := findEntry(t, inv, "b@sqliteviz"); b.LaunchPath != "" {
		t.Errorf("b launch path = %q; want none", b.LaunchPath)
	}
}

const (
	fimeaLaunch = "index.html#/load?data_url=%2Fdata%2Ffimea.sqlite&data_format=sqlite"
	otherLaunch = "index.html#/load?data_url=%2Fdata%2Fother.sqlite&data_format=sqlite"
)

// twoDatasetsMenu lists the datasets before the app, so a dataset's row is
// still in the menu while the other dataset is labelled.
func twoDatasetsMenu() config.RuntimeConfig {
	return config.RuntimeConfig{Groups: []config.MenuGroup{
		{ID: "data", Label: "Data", Items: []config.MenuItem{
			{ID: "fimea", Label: "Fimea", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz", "path": fimeaLaunch})},
			{ID: "other", Label: "Other", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz", "path": otherLaunch})},
		}},
		{ID: "tools", Label: "Tools", Items: []config.MenuItem{
			{ID: "sqliteviz", Label: "SQLiteViz", Action: config.BuiltinAction("apps", map[string]string{"app": "sqliteviz"})},
		}},
	}}
}

// An imported item's id carries a colon (local:notes), which ./run accepts and
// a shell passes through unquoted.
func TestTerminalEntryRunsAnImportedItem(t *testing.T) {
	view := terminalEntry(config.MenuItem{ID: "local:mock-chat-4b", Label: "Mock chat"})
	if view.Command != "./run local:mock-chat-4b" {
		t.Fatalf("command = %q", view.Command)
	}
	if odd := terminalEntry(config.MenuItem{ID: "a b"}); odd.Command != "./run" {
		t.Fatalf("an id a shell would split got command %q", odd.Command)
	}
}
