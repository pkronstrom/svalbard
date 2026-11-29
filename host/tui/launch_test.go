package hosttui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pkronstrom/svalbard/host/tui/internal/browse"
	"github.com/pkronstrom/svalbard/host/tui/internal/index"
	"github.com/pkronstrom/svalbard/host/tui/internal/plan"
	"github.com/pkronstrom/svalbard/host/tui/internal/wizard"
	"github.com/pkronstrom/svalbard/lib/tui"
)

func TestWizardAdapterForwardsExactContextAndProgress(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rebuilt := false
	target := &DashboardDeps{RunApply: func(got context.Context, progress func(ApplyEvent)) error {
		if got != ctx {
			t.Fatal("wizard context replaced")
		}
		progress(ApplyEvent{ID: "item", Status: "active", Step: "unpack", Downloaded: 5, Total: 10})
		return got.Err()
	}}
	deps := &DashboardDeps{RunApply: target.RunApply, RebuildForVault: func(path string) *DashboardDeps { rebuilt = path == "chosen-vault"; return target }}
	app := newAppModel(nil, nil, deps)
	cfg := app.defaultWizardConfig()
	var event wizard.ApplyEvent
	err := cfg.RunApply(ctx, "chosen-vault", func(ev wizard.ApplyEvent) { event = ev })
	if !rebuilt || !errors.Is(err, context.Canceled) {
		t.Fatalf("adapter did not retain cancellation: %v", err)
	}
	if event.Step != "unpack" || event.Downloaded != 5 || event.Total != 10 {
		t.Fatalf("wizard progress dropped: %+v", event)
	}
}

func TestWizardAdapterUsesRebuiltShouldIndex(t *testing.T) {
	target := &DashboardDeps{ShouldIndex: func(path string) bool { return path != "chosen-vault" }}
	deps := &DashboardDeps{RebuildForVault: func(path string) *DashboardDeps {
		if path != "chosen-vault" {
			t.Fatalf("rebuild path = %q", path)
		}
		return target
	}}
	app := newAppModel(nil, nil, deps)
	if cfg := app.defaultWizardConfig(); cfg.ShouldIndex == nil || cfg.ShouldIndex("chosen-vault") {
		t.Fatal("wizard did not receive rebuilt disabled-index query")
	}
}

func TestApplySuccessTransitionsToConfiguredIndex(t *testing.T) {
	calls := 0
	stopped := make(chan struct{})
	deps := &DashboardDeps{RunConfiguredIndex: func(ctx context.Context, path string, _ func(IndexEvent)) error {
		calls++
		if path != "vault" {
			t.Fatalf("configured index path = %q", path)
		}
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}}
	app := newAppModel(nil, nil, deps)
	app.screen, app.vaultPath = screenPlan, "vault"
	updated, _ := app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	app = updated.(*appModel)
	updated, cmd := app.Update(plan.ApplySucceededMsg{})
	app = updated.(*appModel)
	if app.screen != screenIndex || cmd == nil {
		t.Fatal("apply success did not start configured index screen")
	}
	updated, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	app = updated.(*appModel)
	updated, wait := app.Update(app.indexScr.Init()())
	app = updated.(*appModel)
	if !strings.Contains(app.indexScr.View(), "Building the search index") {
		t.Fatal("configured index did not render progress state")
	}
	updated, _ = app.Update(tea.KeyMsg{Type: tea.KeyEscape})
	app = updated.(*appModel)
	updated, result := app.Update(wait())
	app = updated.(*appModel)
	updated, _ = app.Update(result())
	app = updated.(*appModel)
	<-stopped
	if calls != 1 {
		t.Fatalf("configured runner calls = %d", calls)
	}
}

func TestConfiguredIndexEnterReturnsToDashboard(t *testing.T) {
	calls := 0
	deps := &DashboardDeps{RunConfiguredIndex: func(context.Context, string, func(IndexEvent)) error { calls++; return nil }}
	app := newAppModel(nil, nil, deps)
	app.screen, app.vaultPath = screenPlan, "vault"
	updated, _ := app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	app = updated.(*appModel)
	updated, _ = app.Update(plan.ApplySucceededMsg{})
	app = updated.(*appModel)
	updated, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	app = updated.(*appModel)
	updated, wait := app.Update(app.indexScr.Init()())
	app = updated.(*appModel)
	updated, result := app.Update(wait())
	app = updated.(*appModel)
	updated, _ = app.Update(result())
	app = updated.(*appModel)
	updated, back := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app = updated.(*appModel)
	updated, _ = app.Update(back())
	app = updated.(*appModel)
	if app.screen != screenDashboard || calls != 1 {
		t.Fatalf("configured acknowledgement = screen %d calls %d", app.screen, calls)
	}
}

func TestApplySuccessSkipsDisabledConfiguredIndex(t *testing.T) {
	calls := 0
	deps := &DashboardDeps{
		ShouldIndex: func(path string) bool { return path != "vault" },
		RunConfiguredIndex: func(context.Context, string, func(IndexEvent)) error {
			calls++
			return nil
		},
	}
	app := newAppModel(nil, nil, deps)
	app.screen, app.vaultPath = screenPlan, "vault"
	updated, _ := app.Update(plan.ApplySucceededMsg{})
	app = updated.(*appModel)
	if app.screen != screenDashboard || calls != 0 {
		t.Fatalf("disabled indexing state = screen %d calls %d", app.screen, calls)
	}
}

func TestBackFromBrowseOpenedFromPlanReturnsToDashboard(t *testing.T) {
	app := newAppModel(nil, nil, &DashboardDeps{})
	app.screen, app.vaultPath = screenPlan, "vault"
	updated, _ := app.Update(plan.BrowseMsg{})
	app = updated.(*appModel)
	if app.screen != screenBrowse {
		t.Fatalf("screen = %d, want browse", app.screen)
	}
	updated, _ = app.Update(browse.BackMsg{})
	app = updated.(*appModel)
	if app.screen != screenDashboard {
		t.Fatalf("screen = %d, want the dashboard", app.screen)
	}
}

// runCmd executes cmd and feeds every message it yields, including those of
// a batch, back into app.
func runCmd(t *testing.T, app *appModel, cmd tea.Cmd) *appModel {
	t.Helper()
	if cmd == nil {
		return app
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			app = runCmd(t, app, c)
		}
		return app
	}
	updated, next := app.Update(msg)
	app = updated.(*appModel)
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		return app
	}
	return runCmd(t, app, next)
}

func TestBackFromIndexReloadsDashboardCounts(t *testing.T) {
	updates := 3
	deps := &DashboardDeps{LoadStatus: func() (VaultStatus, error) {
		return VaultStatus{DesiredCount: 4, RealizedCount: 4, UpdateCount: updates}, nil
	}}
	app := newAppModel(nil, nil, deps)
	app.screen, app.vaultPath = screenDashboard, "vault"
	app.dashboard = app.newDashboard("vault")
	updated, _ := app.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	app = runCmd(t, updated.(*appModel), app.dashboard.Init())
	if !strings.Contains(tui.StripAnsi(app.dashboard.View()), "3 available") {
		t.Fatalf("dashboard before update:\n%s", tui.StripAnsi(app.dashboard.View()))
	}

	updates = 1
	app.screen = screenIndex
	updated, cmd := app.Update(index.BackMsg{})
	app = runCmd(t, updated.(*appModel), cmd)
	if out := tui.StripAnsi(app.dashboard.View()); app.screen != screenDashboard || !strings.Contains(out, "1 available") {
		t.Fatalf("dashboard after an update and index run should show fresh counts:\n%s", out)
	}
}

// svalbard init runs the same wizard as the dashboard, with the same deps, so
// the automatic keyword index runs after apply.
func TestInitWizardWiresIndexFromDeps(t *testing.T) {
	indexed := ""
	deps := &DashboardDeps{RunConfiguredIndex: func(_ context.Context, path string, _ func(IndexEvent)) error {
		indexed = path
		return nil
	}}
	app := newInitWizardModel(WizardConfig{}, deps)
	if app.screen != screenWizard || app.deps != deps {
		t.Fatalf("init wizard model = screen %v, deps %p; want the wizard with the given deps", app.screen, app.deps)
	}
	cfg := app.defaultWizardConfig()
	if cfg.RunIndex == nil {
		t.Fatal("init wizard has no index runner")
	}
	if err := cfg.RunIndex(context.Background(), "new-vault", func(string, string, string) {}); err != nil || indexed != "new-vault" {
		t.Fatalf("RunIndex = %v, indexed %q; want the configured index on the new vault", err, indexed)
	}
}

// The Index screen reads the saved indexing choice and its plan through
// deps, and a toggle saves through them.
func TestIndexScreenWiresSettingsAndPlanFromDeps(t *testing.T) {
	var planned, saved []IndexSettings
	deps := &DashboardDeps{
		LoadIndexSettings: func() (IndexSettings, error) { return IndexSettings{Exclude: []string{"khan"}}, nil },
		LoadIndexPlan: func(s IndexSettings) (IndexPlan, error) {
			planned = append(planned, s)
			return IndexPlan{Meaning: IndexMeaningPlan{Model: "embeddinggemma-2", ModelOnVault: true, Passages: 900, Pending: 900, Duration: "under a minute"},
				Archives: []IndexArchive{{Item: "wikem", Label: "WikEM", Passages: 900, Selectors: []string{"wikem/"}}}}, nil
		},
		SaveIndexSettings: func(s IndexSettings) error { saved = append(saved, s); return nil },
	}
	app := newAppModel(nil, nil, deps)
	scr := app.newIndex()
	feed := func(cmd tea.Cmd) {
		for cmd != nil {
			next, more := scr.Update(cmd())
			scr, cmd = next.(index.Model), more
		}
	}
	feed(func() tea.Msg { return tea.WindowSizeMsg{Width: 100, Height: 24} })
	feed(scr.Init())
	if len(planned) != 1 || planned[0].Exclude[0] != "khan" {
		t.Fatalf("planned %+v; want the saved exclusions", planned)
	}
	next, cmd := scr.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	scr = next.(index.Model)
	next, cmd = scr.Update(tea.KeyMsg{Type: tea.KeyEnter})
	scr = next.(index.Model)
	feed(cmd)
	if len(saved) != 1 || !saved[0].Meaning || saved[0].Exclude[0] != "khan" {
		t.Fatalf("saved %+v; want meaning search on with the exclusions kept", saved)
	}
	if out := tui.StripAnsi(scr.View()); !strings.Contains(out, "900 passages to embed, under a minute") {
		t.Fatalf("index screen does not show the plan:\n%s", out)
	}
}
