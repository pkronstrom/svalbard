package index

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/pkronstrom/svalbard/lib/tui"

	tea "github.com/charmbracelet/bubbletea"
)

// ---------------------------------------------------------------------------
// Public types — mirrors of hosttui types, defined locally to avoid import cycle.
// ---------------------------------------------------------------------------

// IndexStatus describes the state of search indexes.
type IndexStatus struct {
	KeywordEnabled   bool
	KeywordSources   int64
	KeywordArticles  int64
	KeywordLastBuilt string
	SemanticEnabled  bool
	SemanticStatus   string
	EmbeddingModel   string // model ID last used to embed, empty if never
	EmbeddingDims    int    // effective dims of stored embeddings, 0 if unknown
}

// IndexEvent reports progress during index rebuild.
type IndexEvent struct {
	File   string
	Status string // tui.Status* constants
	Detail string // optional detail text
}

// Settings say which costly indexing runs after each change. Keyword search
// is always built unless the vault turns indexing off.
type Settings struct {
	Meaning       bool     // embed text for meaning search
	Speech        bool     // transcribe video speech
	Model         string   // embedding recipe ID; empty means the default
	Exclude       []string // selectors left out of meaning search
	SpeechExclude []string // selectors whose videos are not transcribed
}

// Plan says what the opt-in indexing would do and how long it takes on this
// computer. Durations come formatted.
type Plan struct {
	KeywordOff      bool
	KeywordSources  int
	KeywordArticles int64
	Meaning         MeaningPlan
	Speech          SpeechPlan
	Archives        []Archive
}

// MeaningPlan is the meaning-search stage.
type MeaningPlan struct {
	Model        string // embedding recipe ID
	ModelOnVault bool   // installed, not only chosen
	ModelGB      float64
	Rebuild      bool   // the chosen model differs from the built one
	State        string // "", "building" or "complete"
	Passages     int64
	Embedded     int64
	Pending      int64
	Duration     string
}

// SpeechPlan is the video-speech stage.
type SpeechPlan struct {
	Blocked     string // why this computer cannot transcribe
	Videos      int
	Transcribed int
	Pending     int
	Duration    string
}

// Archive is one item's sources.
type Archive struct {
	Item        string
	Label       string
	Passages    int64
	Pending     int64
	Videos      int
	Transcribed int
	Duration    string // empty when nothing of it is left
	// Selectors name its sources; an archive with none is searched by
	// keyword only, through its own index.
	Selectors []string
}

// Config holds everything the index screen needs from its parent.
type Config struct {
	Status   IndexStatus
	Settings Settings // the vault's saved indexing choice
	// Plan works out what indexing would do under settings, and
	// SaveSettings saves them. Without SaveSettings the toggles do nothing.
	Plan         func(settings Settings) (Plan, error)
	SaveSettings func(settings Settings) error
	RunIndex     func(ctx context.Context, indexType string, onProgress func(IndexEvent)) error
	AutoStart    bool
}

// ---------------------------------------------------------------------------
// Messages
// ---------------------------------------------------------------------------

// BackMsg signals the parent to navigate back.
type BackMsg struct{}

// Internal messages.
type rebuildStartedMsg struct {
	ch     <-chan IndexEvent
	result <-chan rebuildResultMsg
}
type rebuildTickMsg struct {
	event IndexEvent
	done  bool
}
type rebuildResultMsg struct {
	err       error
	cancelled bool
}
type planMsg struct {
	plan Plan
	err  error
}
type savedMsg struct {
	settings Settings
	err      error
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

// The screen's navigation items, in order.
const (
	navBuild = iota
	navMeaning
	navSpeech
	navSources
	navCount
)

type indexStep struct {
	file   string
	status string
	detail string
}

// Model is the bubbletea model for the Index management screen.
type Model struct {
	status       IndexStatus
	settings     Settings
	planFn       func(settings Settings) (Plan, error)
	saveSettings func(settings Settings) error
	runIndex     func(ctx context.Context, indexType string, onProgress func(IndexEvent)) error
	selected     int // a nav* constant

	// What indexing would do, once worked out.
	plan       Plan
	planLoaded bool
	planErr    string
	saveErr    string

	// Sources sub-state: the archive list has the focus.
	inSources bool
	cursor    int

	// Rebuild sub-state
	rebuilding     bool
	rebuildType    string
	steps          []indexStep
	globalStep     string
	rebuildCh      <-chan IndexEvent
	rebuildResult  <-chan rebuildResultMsg
	rebuildDone    bool
	rebuildCtx     context.Context
	rebuildCancel  context.CancelFunc
	terminal       string
	terminalDetail string
	exitIntent     string

	width, height int
	theme         tui.Theme
	keys          tui.KeyMap
	autoStart     bool
}

// New creates a Model from the given Config.
func New(cfg Config) Model {
	m := Model{
		status:       cfg.Status,
		settings:     cfg.Settings,
		planFn:       cfg.Plan,
		saveSettings: cfg.SaveSettings,
		runIndex:     cfg.RunIndex,
		theme:        tui.DefaultTheme(),
		keys:         tui.DefaultKeyMap(),
		autoStart:    cfg.AutoStart,
	}
	if cfg.AutoStart && cfg.RunIndex != nil {
		m.rebuilding = true
		m.rebuildType = "configured"
	}
	if m.rebuilding {
		m.rebuildCtx, m.rebuildCancel = context.WithCancel(context.Background())
	}
	return m
}

// Init starts the configured rebuild after apply, or works out the plan.
func (m Model) Init() tea.Cmd {
	if m.autoStart && m.runIndex != nil {
		return startRebuild(m.rebuildContext(), m.runIndex, "configured")
	}
	return m.loadPlan()
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

// Update handles messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case planMsg:
		if msg.err != nil {
			m.planErr = msg.err.Error()
			return m, nil
		}
		m.plan, m.planLoaded, m.planErr = msg.plan, true, ""
		if m.cursor >= len(m.plan.Archives) {
			m.cursor = max(len(m.plan.Archives)-1, 0)
		}
		return m, nil

	case savedMsg:
		if msg.err != nil {
			m.saveErr = msg.err.Error()
			return m, nil
		}
		m.settings, m.saveErr = msg.settings, ""
		return m, m.loadPlan()

	case rebuildStartedMsg:
		m.rebuildCh = msg.ch
		m.rebuildResult = msg.result
		return m, waitForRebuildEvent(m.rebuildCh)

	case rebuildTickMsg:
		if msg.done {
			return m, waitForRebuildResult(m.rebuildResult)
		}
		m.updateStep(msg.event)
		return m, waitForRebuildEvent(m.rebuildCh)

	case rebuildResultMsg:
		m.rebuildDone = true
		switch {
		case msg.err == nil:
			m.terminal = "finished"
		case msg.cancelled:
			m.terminal = "cancelled"
		default:
			m.terminal = "failed"
			m.terminalDetail = msg.err.Error()
		}
		if m.exitIntent == "quit" {
			return m, tea.Quit
		}
		return m, nil

	case tea.KeyMsg:
		if m.rebuilding {
			return m.updateRebuilding(msg)
		}
		if m.inSources {
			return m.updateSources(msg)
		}
		return m.updateNormal(msg)
	}

	return m, nil
}

func (m Model) updateNormal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.keys.ForceQuit.Matches(msg):
		return m, tea.Quit

	case m.keys.MoveDown.Matches(msg):
		if m.selected < navCount-1 {
			m.selected++
		}
		return m, nil

	case m.keys.MoveUp.Matches(msg):
		if m.selected > 0 {
			m.selected--
		}
		return m, nil

	case m.keys.Enter.Matches(msg), m.keys.Toggle.Matches(msg):
		switch m.selected {
		case navBuild:
			if m.runIndex == nil || !m.keys.Enter.Matches(msg) {
				return m, nil
			}
			m.rebuilding = true
			m.rebuildType = "configured"
			m.rebuildDone = false
			m.steps = nil
			m.globalStep = ""
			m.terminal = ""
			m.terminalDetail = ""
			m.exitIntent = ""
			m.rebuildCtx, m.rebuildCancel = context.WithCancel(context.Background())
			return m, startRebuild(m.rebuildContext(), m.runIndex, "configured")
		case navMeaning:
			next := m.settings.clone()
			next.Meaning = !next.Meaning
			return m, m.save(next)
		case navSpeech:
			// Speech cannot be switched on where it cannot run; the detail
			// says why. It can always be switched off.
			if !m.settings.Speech && m.plan.Speech.Blocked != "" {
				return m, nil
			}
			next := m.settings.clone()
			next.Speech = !next.Speech
			return m, m.save(next)
		case navSources:
			if len(m.plan.Archives) > 0 {
				m.inSources = true
			}
		}
		return m, nil

	case m.keys.Back.Matches(msg), m.keys.Quit.Matches(msg):
		return m, func() tea.Msg { return BackMsg{} }
	}

	return m, nil
}

// updateSources moves through the archive list and includes or leaves out
// the one under the cursor.
func (m Model) updateSources(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.keys.ForceQuit.Matches(msg):
		return m, tea.Quit

	case m.keys.MoveDown.Matches(msg):
		if m.cursor < len(m.plan.Archives)-1 {
			m.cursor++
		}
		return m, nil

	case m.keys.MoveUp.Matches(msg):
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil

	case m.keys.Toggle.Matches(msg), m.keys.Enter.Matches(msg):
		if m.cursor >= len(m.plan.Archives) {
			return m, nil
		}
		a := m.plan.Archives[m.cursor]
		if len(a.Selectors) == 0 {
			return m, nil
		}
		next := m.settings.clone()
		next.Exclude = toggleArchive(next.Exclude, a)
		return m, m.save(next)

	case m.keys.Back.Matches(msg), m.keys.Quit.Matches(msg):
		m.inSources = false
		return m, nil
	}

	return m, nil
}

func (m Model) updateRebuilding(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.keys.ForceQuit.Matches(msg):
		if !m.rebuildDone {
			m.exitIntent = "quit"
			if m.rebuildCancel != nil {
				m.rebuildCancel()
			}
			return m, nil
		}
		return m, tea.Quit

	case m.keys.Enter.Matches(msg), m.keys.Back.Matches(msg), m.keys.Quit.Matches(msg):
		if m.rebuildDone {
			if m.autoStart {
				return m, func() tea.Msg { return BackMsg{} }
			}
			// The build changed what is left to do.
			m.rebuilding = false
			return m, m.loadPlan()
		}
		if m.keys.Enter.Matches(msg) {
			return m, nil
		}
		m.exitIntent = "back"
		if m.rebuildCancel != nil {
			m.rebuildCancel()
		}
		return m, nil
	}

	return m, nil
}

func (m *Model) updateStep(ev IndexEvent) {
	if ev.File == "" {
		if s := ev.detailOrStatus(); s != "" {
			m.globalStep = s
		}
		return
	}

	// Update existing step or append new one.
	for i := range m.steps {
		if m.steps[i].file == ev.File {
			m.steps[i].status = ev.Status
			m.steps[i].detail = ev.Detail
			return
		}
	}
	m.steps = append(m.steps, indexStep{
		file:   ev.File,
		status: ev.Status,
		detail: ev.Detail,
	})
}

// ---------------------------------------------------------------------------
// Settings helpers
// ---------------------------------------------------------------------------

func (s Settings) clone() Settings {
	s.Exclude = slices.Clone(s.Exclude)
	s.SpeechExclude = slices.Clone(s.SpeechExclude)
	return s
}

// archiveIncluded says whether any of an archive's sources is in meaning
// search, as the web configurator's Search page does.
func archiveIncluded(exclude []string, a Archive) bool {
	if slices.Contains(exclude, a.Item) {
		return false
	}
	for _, sel := range a.Selectors {
		if !slices.Contains(exclude, sel) {
			return true
		}
	}
	return false
}

// toggleArchive leaves an archive out of meaning search by its item ID, or
// brings it back by dropping that ID and the selectors of its sources.
func toggleArchive(exclude []string, a Archive) []string {
	include := !archiveIncluded(exclude, a)
	var rest []string
	for _, v := range exclude {
		if v == a.Item || strings.HasPrefix(v, a.Item+"/") || slices.Contains(a.Selectors, v) {
			continue
		}
		rest = append(rest, v)
	}
	if !include {
		rest = append(rest, a.Item)
	}
	return rest
}

// ---------------------------------------------------------------------------
// Async helpers
// ---------------------------------------------------------------------------

func (m Model) rebuildContext() context.Context {
	// A context/cancel pair is created synchronously with the state transition.
	// This fallback only protects a manually constructed model in tests.
	if m.rebuildCtx == nil {
		return context.Background()
	}
	return m.rebuildCtx
}

func startRebuild(ctx context.Context, runIndex func(ctx context.Context, indexType string, onProgress func(IndexEvent)) error, indexType string) tea.Cmd {
	return func() tea.Msg {
		ch := make(chan IndexEvent, 16)
		result := make(chan rebuildResultMsg, 1)
		go func() {
			defer close(ch)
			err := runIndex(ctx, indexType, func(ev IndexEvent) {
				select {
				case ch <- ev:
				case <-ctx.Done():
				}
			})
			result <- rebuildResultMsg{err: err, cancelled: ctx.Err() != nil}
		}()
		return rebuildStartedMsg{ch: ch, result: result}
	}
}

// loadPlan works out the plan with both stages on, so each toggle can say
// what it costs before it is switched on, as `svalbard index --plan` does.
func (m Model) loadPlan() tea.Cmd {
	if m.planFn == nil {
		return nil
	}
	plan, settings := m.planFn, m.settings.clone()
	settings.Meaning, settings.Speech = true, true
	return func() tea.Msg {
		p, err := plan(settings)
		return planMsg{plan: p, err: err}
	}
}

// save saves next; the model takes it on once it is saved.
func (m Model) save(next Settings) tea.Cmd {
	if m.saveSettings == nil {
		return nil
	}
	save := m.saveSettings
	return func() tea.Msg { return savedMsg{settings: next, err: save(next)} }
}

func waitForRebuildResult(result <-chan rebuildResultMsg) tea.Cmd {
	return func() tea.Msg { return <-result }
}

func waitForRebuildEvent(ch <-chan IndexEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		return rebuildTickMsg{event: ev, done: !ok}
	}
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

// View renders the index management screen.
func (m Model) View() string {
	if m.rebuilding {
		return m.viewRebuilding()
	}
	return m.viewNormal()
}

func (m Model) viewNormal() string {
	// Left pane: navigation list.
	onOff := map[bool]string{true: "on", false: "off"}
	navItems := []tui.NavItem{
		{ID: "build", Label: "Build now"},
		{ID: "meaning", Label: "Meaning search", Description: onOff[m.settings.Meaning]},
		{ID: "speech", Label: "Video speech", Description: onOff[m.settings.Speech]},
		{ID: "sources", Label: "Sources"},
	}
	nav := tui.NavList{
		Items:    navItems,
		Selected: m.selected,
		Theme:    m.theme,
	}

	// Right pane: detail for the selected item.
	right := m.detailForSelected().Render()
	if m.selected == navSources {
		right = m.viewSources()
	}
	if msg := m.problem(); msg != "" {
		right = m.theme.Error.Render(msg) + "\n\n" + right
	}

	// Footer.
	var hints []tui.KeyBinding
	switch {
	case m.inSources:
		hints = []tui.KeyBinding{m.keys.MoveUp, {Key: " ", Label: "Space: include or leave out"}, {Key: "esc", Label: "Esc: done"}}
	case m.selected == navBuild:
		hints = []tui.KeyBinding{m.keys.MoveUp, {Key: "enter", Label: "Enter: build"}, {Key: "q", Label: "q/Esc: back"}}
	case m.selected == navSources:
		hints = []tui.KeyBinding{m.keys.MoveUp, {Key: "enter", Label: "Enter: choose sources"}, {Key: "q", Label: "q/Esc: back"}}
	default:
		hints = []tui.KeyBinding{m.keys.MoveUp, {Key: "enter", Label: "Enter: turn on or off"}, {Key: "q", Label: "q/Esc: back"}}
	}

	shell := tui.ShellLayout{
		Theme:   m.theme,
		AppName: "Svalbard",
		Status:  "index",
		Left:    nav.Render(),
		Right:   right,
		Footer:  m.theme.Help.Render(tui.FooterHints(hints...)),
		Width:   m.width,
		Height:  m.height,
	}
	return shell.Render()
}

// problem is the error a save or the plan left, if any.
func (m Model) problem() string {
	switch {
	case m.saveErr != "":
		return "Could not save: " + m.saveErr
	case m.planErr != "":
		return "Could not work out what indexing does: " + m.planErr
	}
	return ""
}

func (m Model) detailForSelected() tui.DetailPane {
	switch m.selected {
	case navMeaning:
		return m.meaningDetail()
	case navSpeech:
		return m.speechDetail()
	}
	return m.buildDetail()
}

// buildDetail says what Build now runs: keyword search, then each stage
// that is switched on.
func (m Model) buildDetail() tui.DetailPane {
	lastBuilt := m.status.KeywordLastBuilt
	if lastBuilt == "" {
		lastBuilt = "never"
	}
	keyword := fmt.Sprintf("%s sources · %s articles", count(m.status.KeywordSources), count(m.status.KeywordArticles))
	if m.plan.KeywordOff {
		keyword = "off for this vault"
	}

	meaning, speech := "off", "off"
	if m.settings.Meaning {
		meaning = m.meaningWork()
		if m.planLoaded && !m.plan.Meaning.ModelOnVault {
			meaning = "needs the embedding model " + m.plan.Meaning.Model
		}
	}
	if m.settings.Speech {
		speech = m.speechWork()
		if m.plan.Speech.Blocked != "" {
			speech = "cannot run here: " + m.plan.Speech.Blocked
		}
	}

	return tui.DetailPane{
		Theme: m.theme,
		Title: "Build now",
		Fields: []tui.DetailField{
			{Label: "Keyword", Value: keyword},
			{Label: "Last built", Value: lastBuilt},
			{Label: "Meaning", Value: meaning},
			{Label: "Speech", Value: speech},
		},
		Body: "Builds keyword search, then whatever is switched on.\nThe same runs after each change to the vault.",
	}
}

// meaningWork and speechWork say what is left for a stage and how long it
// takes here.
func (m Model) meaningWork() string {
	switch {
	case !m.planLoaded:
		return "working out..."
	case m.plan.Meaning.Pending == 0:
		return "everything chosen is embedded"
	}
	return fmt.Sprintf("%s passages to embed, %s", count(m.plan.Meaning.Pending), m.plan.Meaning.Duration)
}

func (m Model) speechWork() string {
	switch {
	case !m.planLoaded:
		return "working out..."
	case m.plan.Speech.Pending == 0:
		return "every chosen video is transcribed"
	}
	return fmt.Sprintf("%s to transcribe, %s", plural(m.plan.Speech.Pending, "video"), m.plan.Speech.Duration)
}

func (m Model) meaningDetail() tui.DetailPane {
	p := m.plan.Meaning
	status := "off"
	if m.settings.Meaning {
		status = "on"
	}
	fields := []tui.DetailField{{Label: "Status", Value: status}}
	body := "Also finds related articles, not only the ones that\nshare your words."
	if m.planLoaded {
		embedded := "nothing to embed yet"
		if p.Passages > 0 {
			embedded = fmt.Sprintf("%s of about %s passages", count(p.Embedded), count(p.Passages))
		}
		model := p.Model + " · on the vault"
		if !p.ModelOnVault {
			model = p.Model + " · not on the vault"
		}
		fields = append(fields,
			tui.DetailField{Label: "Embedded", Value: embedded},
			tui.DetailField{Label: "Left", Value: m.meaningWork()},
			tui.DetailField{Label: "Model", Value: model},
		)
		if !p.ModelOnVault {
			body += "\n\nNeeds the embedding model " + p.Model + "; add it in\nRecipes or the web configurator."
		}
		if p.Rebuild {
			body += "\n\nThis model differs from the one the passages were\nembedded with, so every passage is embedded again."
		}
	}
	return tui.DetailPane{Theme: m.theme, Title: "Meaning search", Fields: fields, Body: body}
}

func (m Model) speechDetail() tui.DetailPane {
	p := m.plan.Speech
	status := "off"
	if m.settings.Speech {
		status = "on"
	}
	fields := []tui.DetailField{{Label: "Status", Value: status}}
	body := "Makes what is said in the vault's videos searchable.\nParakeet in Docker, about 500 MB once on this computer."
	if m.planLoaded {
		videos := "no videos on the vault"
		if p.Videos > 0 {
			videos = fmt.Sprintf("%d of %s transcribed", p.Transcribed, plural(p.Videos, "video"))
		}
		fields = append(fields, tui.DetailField{Label: "Videos", Value: videos})
		if p.Blocked != "" {
			fields = append(fields, tui.DetailField{Label: "Blocked", Value: p.Blocked})
			body = "Needs Docker running on this computer."
		} else {
			fields = append(fields, tui.DetailField{Label: "Left", Value: m.speechWork()})
		}
	}
	return tui.DetailPane{Theme: m.theme, Title: "Video speech", Fields: fields, Body: body}
}

// viewSources lists the archives, each included in meaning search or left
// out. The cursor shows only while the list has the focus.
func (m Model) viewSources() string {
	var b strings.Builder
	b.WriteString(m.theme.Section.Render("Sources"))
	b.WriteString("\n")
	switch {
	case !m.planLoaded:
		b.WriteString(m.theme.Muted.Render("Working out what the vault holds..."))
		return b.String()
	case len(m.plan.Archives) == 0:
		b.WriteString(m.theme.Muted.Render("Nothing is indexed yet."))
		return b.String()
	case !m.settings.Meaning:
		b.WriteString(m.theme.Muted.Render("Meaning search is off; these apply once it is on."))
		b.WriteString("\n")
	}

	width := 0
	for _, a := range m.plan.Archives {
		width = max(width, len([]rune(a.Label)))
	}
	width = min(width, 32)

	// Show a window of rows that keeps the cursor in view.
	rows := len(m.plan.Archives)
	if m.height > 0 {
		rows = min(rows, max(m.height-8, 3))
	}
	first := 0
	if m.inSources && m.cursor >= rows {
		first = m.cursor - rows + 1
	}
	for i := first; i < first+rows && i < len(m.plan.Archives); i++ {
		a := m.plan.Archives[i]
		box := "[ ]"
		if archiveIncluded(m.settings.Exclude, a) {
			box = "[x]"
		}
		detail := archiveDetail(a)
		if len(a.Selectors) == 0 {
			box, detail = "   ", "keyword only, through its own index"
		}
		line := fmt.Sprintf("%s %s  %s", box, padLabel(a.Label, width), detail)
		switch {
		case m.inSources && i == m.cursor:
			b.WriteString(m.theme.Selected.Render("> " + line))
		default:
			b.WriteString(m.theme.Base.Render("  " + line))
		}
		b.WriteString("\n")
	}
	if more := len(m.plan.Archives) - first - rows; more > 0 {
		b.WriteString(m.theme.Muted.Render(fmt.Sprintf("  %d more", more)))
	}
	return strings.TrimRight(b.String(), "\n")
}

// archiveDetail is an archive's passages and videos, and how long what is
// left of it takes when there is any.
func archiveDetail(a Archive) string {
	var parts []string
	if a.Passages > 0 {
		parts = append(parts, count(a.Passages)+" passages")
	}
	if a.Videos > 0 {
		parts = append(parts, plural(a.Videos, "video"))
	}
	if a.Duration != "" {
		parts = append(parts, a.Duration)
	}
	return strings.Join(parts, " · ")
}

func padLabel(s string, width int) string {
	r := []rune(s)
	if len(r) > width {
		return string(r[:width-1]) + "…"
	}
	return s + strings.Repeat(" ", width-len(r))
}

// count writes n with thousands separators.
func count[T int | int64](n T) string {
	s := fmt.Sprintf("%d", n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%s %ss", count(n), noun)
}

func (m Model) viewRebuilding() string {
	steps := make([]tui.ProgressStep, len(m.steps))
	for i, s := range m.steps {
		label := s.file
		if s.detail != "" {
			label = s.detail
		}
		steps[i] = tui.ProgressStep{
			ID:     s.file,
			Label:  label,
			Status: s.status,
		}
	}

	// ShellLayout gives the body four lines at 80x8. Put a terminal result
	// before progress so it remains visible when that body is clipped.
	var b strings.Builder
	b.WriteString(m.theme.Section.Render("Building the search index"))
	b.WriteString("\n")
	if m.rebuildDone {
		switch m.terminal {
		case "finished":
			b.WriteString(m.theme.Success.Render("Indexing finished"))
		case "cancelled":
			b.WriteString(m.theme.Warning.Render("Indexing cancelled"))
		case "failed":
			message := "Indexing failed"
			if m.terminalDetail != "" {
				message += ": " + m.terminalDetail
			}
			b.WriteString(m.theme.Error.Render(message))
		}
		b.WriteString("\n")
	}

	pv := tui.ProgressView{
		Theme:        m.theme,
		Steps:        steps,
		MaxVisible:   tui.MaxVisibleRows(m.height, 8, 7),
		ScrollToTail: true,
	}
	if m.globalStep != "" {
		b.WriteString(m.theme.Status.Render(m.globalStep))
		b.WriteString("\n")
	}
	if !m.rebuildDone {
		b.WriteString(pv.Render())
		b.WriteString("\n")
		b.WriteString(pv.RenderSummary())
	}

	var footer string
	if m.rebuildDone {
		footer = tui.FooterHints(
			tui.KeyBinding{Key: "enter", Label: terminalEnterLabel(m.autoStart)},
			tui.KeyBinding{Key: "q", Label: terminalBackLabel(m.autoStart)},
		)
	} else {
		footer = m.theme.Status.Render("rebuilding...")
	}

	shell := tui.ShellLayout{
		Theme:   m.theme,
		AppName: "Svalbard",
		Status:  "index",
		Right:   b.String(),
		Footer:  m.theme.Help.Render(footer),
		Width:   m.width,
		Height:  m.height,
	}
	return shell.Render()
}

func terminalEnterLabel(autoStart bool) string {
	if autoStart {
		return "Enter: continue to dashboard"
	}
	return "Enter: done"
}

func terminalBackLabel(autoStart bool) string {
	if autoStart {
		return "q/Esc: dashboard"
	}
	return "q/Esc: back"
}

func (ev IndexEvent) detailOrStatus() string {
	if ev.Detail != "" {
		return ev.Detail
	}
	return ev.Status
}
