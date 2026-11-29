package index

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pkronstrom/svalbard/lib/tui"
)

// stripAnsi removes ANSI escape sequences for plain-text assertions.
func stripAnsi(s string) string { return tui.StripAnsi(s) }

func TestIndexShowsBuildAndToggles(t *testing.T) {
	m := New(Config{
		Status:   IndexStatus{KeywordEnabled: true},
		Settings: Settings{Meaning: true},
	})
	m.width = 80
	m.height = 24

	out := stripAnsi(m.View())

	for _, want := range []string{"Build now", "Meaning search", "Video speech", "Sources"} {
		if !strings.Contains(out, want) {
			t.Errorf("View() should contain %q, got:\n%s", want, out)
		}
	}
}

func TestIndexNavigate(t *testing.T) {
	m := New(Config{
		Status: IndexStatus{
			KeywordEnabled:  true,
			SemanticEnabled: true,
		},
	})
	m.width = 80
	m.height = 24

	// Start at keyword (selected=0)
	if m.selected != 0 {
		t.Fatalf("expected initial selected=0, got %d", m.selected)
	}

	downMsg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}
	upMsg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}}

	// Move down to Meaning search
	result, _ := m.Update(downMsg)
	m = result.(Model)
	if m.selected != navMeaning {
		t.Errorf("after j, expected selected=%d (meaning), got %d", navMeaning, m.selected)
	}

	// Clamp at bottom
	for range 5 {
		result, _ = m.Update(downMsg)
		m = result.(Model)
	}
	if m.selected != navSources {
		t.Errorf("should clamp at %d, got %d", navSources, m.selected)
	}

	// Move back up to Build now
	for range 3 {
		result, _ = m.Update(upMsg)
		m = result.(Model)
	}
	if m.selected != 0 {
		t.Errorf("after k, expected selected=0 (build), got %d", m.selected)
	}

	// Clamp at top
	result, _ = m.Update(upMsg)
	m = result.(Model)
	if m.selected != 0 {
		t.Errorf("should clamp at 0, got %d", m.selected)
	}
}

func TestIndexEscEmitsBack(t *testing.T) {
	m := New(Config{})
	m.width = 80
	m.height = 24

	escMsg := tea.KeyMsg{Type: tea.KeyEscape}
	_, cmd := m.Update(escMsg)
	if cmd == nil {
		t.Fatal("pressing Esc should produce a command")
	}

	msg := cmd()
	if _, ok := msg.(BackMsg); !ok {
		t.Errorf("expected BackMsg, got %T", msg)
	}
}

func TestIndexShowsStatus(t *testing.T) {
	m := New(Config{
		Status: IndexStatus{
			KeywordEnabled:  true,
			KeywordSources:  5,
			KeywordArticles: 1200,
		},
	})
	m.width = 80
	m.height = 24

	out := stripAnsi(m.View())

	if !strings.Contains(out, "1,200") {
		t.Errorf("View() should show article count 1,200, got:\n%s", out)
	}
	if !strings.Contains(out, "5") {
		t.Errorf("View() should show source count 5, got:\n%s", out)
	}
}

func TestIndexFailureRemainsVisibleInShellAt80x8(t *testing.T) {
	m := New(Config{})
	m.width, m.height = 80, 8
	m.rebuilding, m.rebuildDone, m.rebuildType = true, true, "configured"
	m.terminal, m.terminalDetail = "failed", "model unavailable"
	if got := m.View(); !strings.Contains(got, "model unavailable") {
		t.Fatalf("80x8 shell hid failure: %q", got)
	}
}

func TestGlobalProgressEventDoesNotCreateStep(t *testing.T) {
	m := New(Config{})
	m.width = 80
	m.height = 24
	m.rebuilding = true
	m.rebuildType = "full"

	m.updateStep(IndexEvent{
		File:   "",
		Status: "indexing",
		Detail: "Starting embedding server...",
	})

	if len(m.steps) != 0 {
		t.Fatalf("global progress event created %d step(s), want 0", len(m.steps))
	}

	out := stripAnsi(m.View())
	if !strings.Contains(out, "Starting embedding server...") {
		t.Fatalf("View() should show global status, got:\n%s", out)
	}
}

func TestIndexBuildNowRunsConfiguredIndexing(t *testing.T) {
	var got string
	m := New(Config{RunIndex: func(_ context.Context, indexType string, _ func(IndexEvent)) error { got = indexType; return nil }})
	next, start := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, wait := m.Update(start())
	m = next.(Model)
	next, result := m.Update(wait())
	m = next.(Model)
	next, _ = m.Update(result())
	m = next.(Model)
	if got != "configured" || m.terminal != "finished" {
		t.Fatalf("Build now ran %q, terminal %q; want the configured indexing to finish", got, m.terminal)
	}
}

func TestIndexFailureAfterProgressCloseUsesTerminalResult(t *testing.T) {
	m := New(Config{RunIndex: func(context.Context, string, func(IndexEvent)) error { return errors.New("model unavailable") }})
	next, start := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, wait := m.Update(start())
	m = next.(Model)
	next, result := m.Update(wait()) // progress closes before the buffered result is consumed
	m = next.(Model)
	next, _ = m.Update(result())
	m = next.(Model)
	if !m.rebuildDone || m.terminal != "failed" || !strings.Contains(m.terminalDetail, "unavailable") {
		t.Fatalf("terminal result lost after close: %+v", m)
	}
}

func TestIndexCancelAfterProducerCloseKeepsSuccessfulOutcome(t *testing.T) {
	m := New(Config{RunIndex: func(context.Context, string, func(IndexEvent)) error { return nil }})
	next, start := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, wait := m.Update(start())
	m = next.(Model)
	next, result := m.Update(wait())
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEscape})
	m = next.(Model)
	next, _ = m.Update(result())
	m = next.(Model)
	if m.terminal != "finished" {
		t.Fatalf("late Esc relabelled completed index: %q", m.terminal)
	}
}

func TestIndexFailureBeforeLateEscRemainsFailure(t *testing.T) {
	m := New(Config{RunIndex: func(context.Context, string, func(IndexEvent)) error { return errors.New("model unavailable") }})
	next, start := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, wait := m.Update(start())
	m = next.(Model)
	next, result := m.Update(wait())
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEscape})
	m = next.(Model)
	next, _ = m.Update(result())
	m = next.(Model)
	if m.terminal != "failed" {
		t.Fatalf("late Esc relabelled failure: %q", m.terminal)
	}
}

func TestIndexAutoStartEscBeforeStartedCancelsProducer(t *testing.T) {
	exited := make(chan struct{})
	m := New(Config{AutoStart: true, RunIndex: func(ctx context.Context, _ string, _ func(IndexEvent)) error {
		<-ctx.Done()
		close(exited)
		return ctx.Err()
	}})
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEscape})
	m = next.(Model)
	started := m.Init()()
	next, wait := m.Update(started)
	m = next.(Model)
	next, result := m.Update(wait())
	m = next.(Model)
	next, _ = m.Update(result())
	m = next.(Model)
	<-exited
	if m.terminal != "cancelled" {
		t.Fatalf("terminal = %q", m.terminal)
	}
}

// fakeVault records saved settings and answers plans with a fixed plan,
// noting the settings each plan was asked for.
type fakeVault struct {
	saved   []Settings
	planned []Settings
	plan    Plan
	saveErr error
}

func (f *fakeVault) config(settings Settings) Config {
	return Config{
		Settings:     settings,
		Plan:         func(s Settings) (Plan, error) { f.planned = append(f.planned, s); return f.plan, nil },
		SaveSettings: func(s Settings) error { f.saved = append(f.saved, s); return f.saveErr },
	}
}

// run feeds cmd's message, and those the messages lead to, back into m.
func run(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for cmd != nil {
		next, more := m.Update(cmd())
		m, cmd = next.(Model), more
	}
	return m
}

func press(t *testing.T, m Model, keys ...tea.KeyMsg) Model {
	t.Helper()
	for _, k := range keys {
		next, cmd := m.Update(k)
		m = run(t, next.(Model), cmd)
	}
	return m
}

var (
	keyDown  = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}
	keyEnter = tea.KeyMsg{Type: tea.KeyEnter}
	keySpace = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	keyEsc   = tea.KeyMsg{Type: tea.KeyEscape}
)

func samplePlan() Plan {
	return Plan{
		KeywordSources: 3, KeywordArticles: 52000,
		Meaning: MeaningPlan{Model: "embeddinggemma-2", Passages: 120000, Embedded: 20000, Pending: 100000, Duration: "about 1 h 10 min (estimate)"},
		Speech:  SpeechPlan{Videos: 12, Transcribed: 2, Pending: 10, Duration: "about 40 min"},
		Archives: []Archive{
			{Item: "wikem", Label: "WikEM", Passages: 90000, Pending: 90000, Duration: "about 1 h", Selectors: []string{"wikem/", "wikem/docs/a.pdf"}},
			{Item: "khan", Label: "Khan Academy", Videos: 12, Transcribed: 2, Duration: "about 40 min", Selectors: []string{"khan/v1.webm"}},
			{Item: "wikipedia-en", Label: "Wikipedia"},
		},
	}
}

func TestIndexInitWorksOutPlanWithBothStagesOn(t *testing.T) {
	f := &fakeVault{plan: samplePlan()}
	m := New(f.config(Settings{Exclude: []string{"khan"}}))
	m = run(t, m, m.Init())
	if !m.planLoaded {
		t.Fatal("Init did not load the plan")
	}
	if len(f.planned) != 1 || !f.planned[0].Meaning || !f.planned[0].Speech || f.planned[0].Exclude[0] != "khan" {
		t.Fatalf("planned %+v; want the saved exclusions with both stages on", f.planned)
	}
	if m.settings.Meaning || m.settings.Speech {
		t.Fatalf("forcing the plan's stages changed the settings: %+v", m.settings)
	}
}

func TestIndexMeaningToggleSavesAndReplans(t *testing.T) {
	f := &fakeVault{plan: samplePlan()}
	m := New(f.config(Settings{}))
	m.width, m.height = 100, 24
	m = run(t, m, m.Init())
	m = press(t, m, keyDown, keyEnter)
	if len(f.saved) != 1 || !f.saved[0].Meaning || !m.settings.Meaning {
		t.Fatalf("saved %+v, settings %+v; want meaning search on", f.saved, m.settings)
	}
	if len(f.planned) != 2 {
		t.Fatalf("plan worked out %d times; want again after the save", len(f.planned))
	}
	out := stripAnsi(m.View())
	for _, want := range []string{"Status    on", "20,000 of about 120,000 passages", "100,000 passages to embed, about 1 h 10 min (estimate)",
		"Needs the embedding model embeddinggemma-2", "Recipes or the web configurator"} {
		if !strings.Contains(out, want) {
			t.Errorf("meaning detail lacks %q:\n%s", want, out)
		}
	}
	m = press(t, m, keySpace)
	if m.settings.Meaning {
		t.Fatal("Space did not turn meaning search off")
	}
}

func TestIndexSaveFailureKeepsSettings(t *testing.T) {
	f := &fakeVault{plan: samplePlan(), saveErr: errors.New("manifest locked")}
	m := New(f.config(Settings{}))
	m.width, m.height = 100, 24
	m = press(t, m, keyDown, keyEnter)
	if m.settings.Meaning {
		t.Fatal("a failed save changed the settings")
	}
	if out := stripAnsi(m.View()); !strings.Contains(out, "Could not save: manifest locked") {
		t.Fatalf("save failure not shown:\n%s", out)
	}
}

func TestIndexSpeechBlockedCannotBeSwitchedOn(t *testing.T) {
	plan := samplePlan()
	plan.Speech.Blocked = "Docker is not running"
	f := &fakeVault{plan: plan}
	m := New(f.config(Settings{}))
	m.width, m.height = 100, 24
	m = run(t, m, m.Init())
	m = press(t, m, keyDown, keyDown, keyEnter)
	if len(f.saved) != 0 {
		t.Fatalf("saved %+v; speech should not switch on where it cannot run", f.saved)
	}
	out := stripAnsi(m.View())
	if !strings.Contains(out, "Docker is not running") || !strings.Contains(out, "2 of 12 videos transcribed") {
		t.Fatalf("speech detail lacks the blocker or counts:\n%s", out)
	}

	// A vault that has it on can still switch it off.
	f = &fakeVault{plan: plan}
	m = New(f.config(Settings{Speech: true}))
	m = run(t, m, m.Init())
	m = press(t, m, keyDown, keyDown, keyEnter)
	if len(f.saved) != 1 || f.saved[0].Speech {
		t.Fatalf("saved %+v; want speech off", f.saved)
	}
}

func TestIndexSourcesToggleExcludesAndIncludesArchive(t *testing.T) {
	f := &fakeVault{plan: samplePlan()}
	m := New(f.config(Settings{Meaning: true, Exclude: []string{"wikem/docs/a.pdf", "other"}}))
	m.width, m.height = 100, 24
	m = run(t, m, m.Init())
	m = press(t, m, keyDown, keyDown, keyDown, keyEnter)
	if !m.inSources {
		t.Fatal("Enter on Sources did not focus the archive list")
	}
	out := stripAnsi(m.View())
	for _, want := range []string{"> [x] WikEM", "90,000 passages", "[x] Khan Academy", "12 videos", "Wikipedia     keyword only, through its own index"} {
		if !strings.Contains(out, want) {
			t.Errorf("sources lack %q:\n%s", want, out)
		}
	}

	// Leaving WikEM out adds its item ID; bringing it back drops the ID and
	// its sources' selectors.
	m = press(t, m, keySpace)
	if got := strings.Join(m.settings.Exclude, ","); got != "other,wikem" {
		t.Fatalf("Exclude = %q; want other,wikem", got)
	}
	m = press(t, m, keySpace)
	if got := strings.Join(m.settings.Exclude, ","); got != "other" {
		t.Fatalf("Exclude = %q; want other", got)
	}

	// A keyword-only archive has nothing to include.
	m = press(t, m, keyDown, keyDown, keySpace)
	if len(f.saved) != 2 {
		t.Fatalf("saved %d times; a keyword-only archive should not save", len(f.saved))
	}
	m = press(t, m, keyEsc)
	if m.inSources {
		t.Fatal("Esc did not leave the archive list")
	}
}

func TestIndexBuildNowSaysWhatRuns(t *testing.T) {
	plan := samplePlan()
	plan.Meaning.ModelOnVault = true
	f := &fakeVault{plan: plan}
	m := New(f.config(Settings{Meaning: true}))
	m.status = IndexStatus{KeywordSources: 3, KeywordArticles: 52000, KeywordLastBuilt: "2026-11-28"}
	m.width, m.height = 100, 24
	m = run(t, m, m.Init())
	out := stripAnsi(m.View())
	t.Logf("\n%s", out)
	for _, want := range []string{"3 sources · 52,000 articles", "100,000 passages to embed", "Speech      off"} {
		if !strings.Contains(out, want) {
			t.Errorf("Build now lacks %q:\n%s", want, out)
		}
	}
}
