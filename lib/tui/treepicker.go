package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// PackGroup is a display group containing packs.
type PackGroup struct {
	Name  string // display_group value, e.g. "Maps & Geodata"
	Packs []Pack
}

// Pack is a named bundle of sources.
type Pack struct {
	Name        string
	Description string
	Sources     []PackSource
}

// PackSource is a single recipe inside a pack.
type PackSource struct {
	ID          string
	Type        string // e.g. "zim", "binary", "pmtiles"
	Strategy    string // "download" or "build"
	Description string
	SizeGB      float64
	Unavailable bool // source is selected but absent from the current catalog
	// Notes are short facts shown in the detail pane, such as the recipe's
	// relations to other recipes.
	Notes []string
}

// Row kinds for the flattened tree display.
const (
	RowGroup = iota
	RowPack
	RowItem
	RowAction // optional action row at the bottom
)

// PickerRow is a single row in the flattened tree view.
type PickerRow struct {
	Kind       int
	GroupName  string
	Pack       *Pack
	Source     *PackSource
	GroupPacks []Pack // only set for RowGroup rows
}

// TreePickerConfig configures a TreePicker.
type TreePickerConfig struct {
	Groups      []PackGroup
	CheckedIDs  map[string]bool // initial selection (copied, not mutated)
	FreeGB      float64         // available disk space (0 = unknown)
	ReadOnly    bool            // disable toggling
	ShowAction  bool            // show action row at bottom
	ActionLabel string          // label for action row (default "Continue to review →")
}

// TreePicker is a collapsible tree view with checkboxes for selecting pack sources.
type TreePicker struct {
	Groups          []PackGroup
	checkedIDs      map[string]bool
	autoDepIDs      map[string]bool // IDs auto-included as dependencies
	userCheckedIDs  map[string]bool // IDs explicitly selected by the user
	CollapsedGroups map[string]bool
	CollapsedPacks  map[string]bool
	Rows            []PickerRow
	Cursor          int
	ScrollOffset    int
	FreeGB          float64
	ReadOnly        bool
	ShowAction      bool
	ActionLabel     string
	Width           int
	Height          int
	ReserveLines    int // lines reserved for chrome below tree (default 10)
	Theme           Theme
	Keys            KeyMap
}

// NewTreePicker creates a tree picker from the given configuration.
func NewTreePicker(cfg TreePickerConfig) TreePicker {
	tp := TreePicker{
		Groups:          cfg.Groups,
		checkedIDs:      make(map[string]bool),
		autoDepIDs:      make(map[string]bool),
		userCheckedIDs:  make(map[string]bool),
		CollapsedGroups: make(map[string]bool),
		CollapsedPacks:  make(map[string]bool),
		FreeGB:          cfg.FreeGB,
		ReadOnly:        cfg.ReadOnly,
		ShowAction:      cfg.ShowAction,
		ActionLabel:     cfg.ActionLabel,
		Theme:           DefaultTheme(),
		Keys:            DefaultKeyMap(),
	}

	for id, v := range cfg.CheckedIDs {
		if v {
			tp.checkedIDs[id] = true
			tp.userCheckedIDs[id] = true
		}
	}

	// Groups start expanded.
	for _, g := range tp.Groups {
		tp.CollapsedGroups[g.Name] = false
	}
	// Packs start collapsed.
	for _, g := range tp.Groups {
		for _, p := range g.Packs {
			tp.CollapsedPacks[p.Name] = true
		}
	}

	tp.RebuildRows()
	return tp
}

// RebuildRows flattens the tree respecting collapsed state.
func (tp *TreePicker) RebuildRows() {
	tp.Rows = nil
	for _, g := range tp.Groups {
		tp.Rows = append(tp.Rows, PickerRow{
			Kind:       RowGroup,
			GroupName:  g.Name,
			GroupPacks: g.Packs,
		})
		if tp.CollapsedGroups[g.Name] {
			continue
		}
		for i := range g.Packs {
			p := &g.Packs[i]
			tp.Rows = append(tp.Rows, PickerRow{
				Kind: RowPack,
				Pack: p,
			})
			if tp.CollapsedPacks[p.Name] {
				continue
			}
			for j := range p.Sources {
				s := &p.Sources[j]
				tp.Rows = append(tp.Rows, PickerRow{
					Kind:   RowItem,
					Source: s,
				})
			}
		}
	}
	if tp.ShowAction {
		tp.Rows = append(tp.Rows, PickerRow{Kind: RowAction})
	}
}

// UpdateResult indicates what happened during Update.
type UpdateResult int

const (
	UpdateNone    UpdateResult = iota // key not handled
	UpdateNav                         // navigation only
	UpdateToggled                     // selection changed
)

// Update handles navigation and toggle keys. Returns true if a key was handled.
// Does NOT handle Enter on RowAction or Esc/q — callers handle those.
func (tp *TreePicker) Update(msg tea.KeyMsg) bool {
	return tp.UpdateWithResult(msg) != UpdateNone
}

// UpdateWithResult handles navigation and toggle keys, returning what happened.
// Does NOT handle Enter on RowAction or Esc/q — callers handle those.
func (tp *TreePicker) UpdateWithResult(msg tea.KeyMsg) UpdateResult {
	switch {
	case tp.Keys.MoveUp.Matches(msg):
		if tp.Cursor > 0 {
			tp.Cursor--
		}
		tp.EnsureVisible()
		return UpdateNav

	case tp.Keys.MoveDown.Matches(msg):
		if tp.Cursor < len(tp.Rows)-1 {
			tp.Cursor++
		}
		tp.EnsureVisible()
		return UpdateNav

	case tp.Keys.Toggle.Matches(msg):
		if !tp.ReadOnly {
			tp.ToggleAtCursor()
		}
		return UpdateToggled

	case tp.Keys.Enter.Matches(msg):
		if tp.Cursor >= 0 && tp.Cursor < len(tp.Rows) && tp.Rows[tp.Cursor].Kind == RowAction {
			return UpdateNone // let caller handle action
		}
		tp.ExpandCollapseAtCursor()
		return UpdateNav

	case msg.Type == tea.KeyRight:
		tp.ExpandAtCursor()
		return UpdateNav

	case msg.Type == tea.KeyLeft:
		tp.CollapseAtCursor()
		return UpdateNav
	}
	return UpdateNone
}

// IsAutoDep returns true if the given ID is an auto-included dependency that
// was not explicitly selected by the user.
func (tp *TreePicker) IsAutoDep(id string) bool {
	return tp.autoDepIDs[id] && !tp.userCheckedIDs[id]
}

// ReplaceUserSelection replaces explicit selection and clears automatic
// dependencies left over from the previous selection.
func (tp *TreePicker) ReplaceUserSelection(ids []string) {
	tp.checkedIDs = make(map[string]bool, len(ids))
	tp.userCheckedIDs = make(map[string]bool, len(ids))
	tp.autoDepIDs = make(map[string]bool)
	for _, id := range ids {
		tp.checkedIDs[id] = true
		tp.userCheckedIDs[id] = true
	}
}

// UserSelection returns a copy of the IDs explicitly selected by the user.
func (tp *TreePicker) UserSelection() map[string]bool {
	selection := make(map[string]bool, len(tp.userCheckedIDs))
	for id := range tp.userCheckedIDs {
		selection[id] = true
	}
	return selection
}

// SetAutoDependencies reconciles effective selection with the supplied
// dependency set while preserving explicit user choices.
func (tp *TreePicker) SetAutoDependencies(ids map[string]bool) {
	autoDeps := make(map[string]bool, len(ids))
	for id, selected := range ids {
		if selected {
			autoDeps[id] = true
		}
	}
	for id := range tp.autoDepIDs {
		if !autoDeps[id] && !tp.userCheckedIDs[id] {
			delete(tp.checkedIDs, id)
		}
	}
	tp.autoDepIDs = autoDeps
	for id := range tp.autoDepIDs {
		tp.checkedIDs[id] = true
	}
}

// CheckedCount returns the number of effectively selected IDs.
func (tp *TreePicker) CheckedCount() int {
	return len(tp.checkedIDs)
}

func (tp *TreePicker) setUserChecked(id string, checked bool) {
	if checked {
		tp.userCheckedIDs[id] = true
		tp.checkedIDs[id] = true
		return
	}
	delete(tp.userCheckedIDs, id)
	if !tp.autoDepIDs[id] {
		delete(tp.checkedIDs, id)
	}
}

// CursorRow returns the row at the current cursor, or nil.
func (tp *TreePicker) CursorRow() *PickerRow {
	if tp.Cursor >= 0 && tp.Cursor < len(tp.Rows) {
		return &tp.Rows[tp.Cursor]
	}
	return nil
}

// ToggleAtCursor toggles the selection at the current cursor position.
func (tp *TreePicker) ToggleAtCursor() {
	if tp.Cursor < 0 || tp.Cursor >= len(tp.Rows) {
		return
	}
	row := tp.Rows[tp.Cursor]
	switch row.Kind {
	case RowGroup:
		allChecked := true
		for _, p := range row.GroupPacks {
			for _, s := range p.Sources {
				if !tp.checkedIDs[s.ID] {
					allChecked = false
					break
				}
			}
			if !allChecked {
				break
			}
		}
		for _, p := range row.GroupPacks {
			for _, s := range p.Sources {
				tp.setUserChecked(s.ID, !allChecked)
			}
		}

	case RowPack:
		pack := row.Pack
		checked, total := PackCheckState(pack, tp.checkedIDs)
		for _, s := range pack.Sources {
			tp.setUserChecked(s.ID, checked != total || total == 0)
		}

	case RowItem:
		src := row.Source
		if tp.IsAutoDep(src.ID) {
			return
		}
		tp.setUserChecked(src.ID, !tp.userCheckedIDs[src.ID])
	}
}

// ExpandCollapseAtCursor toggles expand/collapse at the current cursor position.
func (tp *TreePicker) ExpandCollapseAtCursor() {
	if tp.Cursor < 0 || tp.Cursor >= len(tp.Rows) {
		return
	}
	row := tp.Rows[tp.Cursor]
	switch row.Kind {
	case RowGroup:
		tp.CollapsedGroups[row.GroupName] = !tp.CollapsedGroups[row.GroupName]
	case RowPack:
		tp.CollapsedPacks[row.Pack.Name] = !tp.CollapsedPacks[row.Pack.Name]
	}
	tp.RebuildRows()
	if tp.Cursor >= len(tp.Rows) {
		tp.Cursor = len(tp.Rows) - 1
	}
}

// ExpandAtCursor expands the group or pack at the cursor.
func (tp *TreePicker) ExpandAtCursor() {
	if tp.Cursor < 0 || tp.Cursor >= len(tp.Rows) {
		return
	}
	row := tp.Rows[tp.Cursor]
	switch row.Kind {
	case RowGroup:
		if tp.CollapsedGroups[row.GroupName] {
			tp.CollapsedGroups[row.GroupName] = false
			tp.RebuildRows()
		}
	case RowPack:
		if tp.CollapsedPacks[row.Pack.Name] {
			tp.CollapsedPacks[row.Pack.Name] = false
			tp.RebuildRows()
		}
	}
}

// CollapseAtCursor collapses the current level or moves to the parent.
func (tp *TreePicker) CollapseAtCursor() {
	if tp.Cursor < 0 || tp.Cursor >= len(tp.Rows) {
		return
	}
	row := tp.Rows[tp.Cursor]
	switch row.Kind {
	case RowGroup:
		if !tp.CollapsedGroups[row.GroupName] {
			tp.CollapsedGroups[row.GroupName] = true
			tp.RebuildRows()
			if tp.Cursor >= len(tp.Rows) {
				tp.Cursor = len(tp.Rows) - 1
			}
		} else {
			// Already collapsed — collapse all groups.
			for name := range tp.CollapsedGroups {
				tp.CollapsedGroups[name] = true
			}
			tp.RebuildRows()
			if tp.Cursor >= len(tp.Rows) {
				tp.Cursor = len(tp.Rows) - 1
			}
			tp.EnsureVisible()
		}
	case RowPack:
		if !tp.CollapsedPacks[row.Pack.Name] {
			tp.CollapsedPacks[row.Pack.Name] = true
			tp.RebuildRows()
			if tp.Cursor >= len(tp.Rows) {
				tp.Cursor = len(tp.Rows) - 1
			}
		} else {
			// Already collapsed — move to parent group.
			for i := tp.Cursor - 1; i >= 0; i-- {
				if tp.Rows[i].Kind == RowGroup {
					tp.Cursor = i
					tp.EnsureVisible()
					return
				}
			}
		}
	case RowItem:
		// Move to parent pack.
		for i := tp.Cursor - 1; i >= 0; i-- {
			if tp.Rows[i].Kind == RowPack {
				tp.Cursor = i
				tp.EnsureVisible()
				return
			}
		}
	}
}

// MaxVisible returns the number of visible rows based on terminal height.
// ReserveLines controls how many lines are reserved for chrome outside the tree
// (header, detail, summary, footer). Defaults to 10 if not set.
func (tp *TreePicker) MaxVisible() int {
	reserve := tp.ReserveLines
	if reserve == 0 {
		reserve = 10
	}
	return MaxVisibleRows(tp.Height, reserve, 4)
}

// EnsureVisible adjusts ScrollOffset so the cursor stays in view.
func (tp *TreePicker) EnsureVisible() {
	maxVis := tp.MaxVisible()
	if tp.Cursor < tp.ScrollOffset+2 {
		tp.ScrollOffset = tp.Cursor - 2
		if tp.ScrollOffset < 0 {
			tp.ScrollOffset = 0
		}
	}
	if tp.Cursor >= tp.ScrollOffset+maxVis-2 {
		tp.ScrollOffset = tp.Cursor - maxVis + 3
		maxOff := len(tp.Rows) - maxVis
		if maxOff < 0 {
			maxOff = 0
		}
		if tp.ScrollOffset > maxOff {
			tp.ScrollOffset = maxOff
		}
	}
	if tp.ScrollOffset < 0 {
		tp.ScrollOffset = 0
	}
}

// TotalCheckedGB returns the total size of all checked sources.
func (tp *TreePicker) TotalCheckedGB() float64 {
	seen := make(map[string]bool)
	total := 0.0
	for _, g := range tp.Groups {
		for _, p := range g.Packs {
			for _, s := range p.Sources {
				if tp.checkedIDs[s.ID] && !s.Unavailable && !seen[s.ID] {
					seen[s.ID] = true
					total += s.SizeGB
				}
			}
		}
	}
	return total
}

// CheckedIDSlice returns the checked IDs as a slice.
func (tp *TreePicker) CheckedIDSlice() []string {
	ids := make([]string, 0, len(tp.checkedIDs))
	for id := range tp.checkedIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// IsDirty returns true if the checked state differs from the given initial state.
func (tp *TreePicker) IsDirty(initialIDs map[string]bool) bool {
	if len(tp.checkedIDs) != len(initialIDs) {
		return true
	}
	for id := range tp.checkedIDs {
		if !initialIDs[id] {
			return true
		}
	}
	return false
}

// PackCheckState returns the count of checked and total sources for a pack.
func PackCheckState(pack *Pack, checked map[string]bool) (int, int) {
	c := 0
	for _, s := range pack.Sources {
		if checked[s.ID] {
			c++
		}
	}
	return c, len(pack.Sources)
}

// PackCheckedSizeGB returns the total size of checked sources in a pack.
func PackCheckedSizeGB(pack *Pack, checked map[string]bool) float64 {
	total := 0.0
	for _, s := range pack.Sources {
		if checked[s.ID] && !s.Unavailable {
			total += s.SizeGB
		}
	}
	return total
}

// PackTypeSymbol returns the type symbol for a pack.
func PackTypeSymbol(pack *Pack) string {
	if len(pack.Sources) == 0 {
		return "·"
	}
	first := pack.Sources[0].Type
	for _, s := range pack.Sources[1:] {
		if s.Type != first {
			return "+"
		}
	}
	return TypeSymbol(first)
}

// PackHasBuild returns true if any source in the pack uses the "build" strategy.
func PackHasBuild(pack *Pack) bool {
	for _, s := range pack.Sources {
		if s.Strategy == "build" {
			return true
		}
	}
	return false
}

// RenderTree renders the tree rows as a string.
func (tp *TreePicker) RenderTree() string {
	var b strings.Builder

	maxVis := tp.MaxVisible()
	end := tp.ScrollOffset + maxVis
	if end > len(tp.Rows) {
		end = len(tp.Rows)
	}

	for i := tp.ScrollOffset; i < end; i++ {
		row := tp.Rows[i]
		isCursor := i == tp.Cursor
		prefix := "  "
		if isCursor {
			prefix = "> "
		}

		switch row.Kind {
		case RowGroup:
			label := row.GroupName
			if label == "" {
				label = "Other"
			}
			if isCursor {
				b.WriteString(tp.Theme.Selected.Render(prefix + label))
			} else {
				b.WriteString(tp.Theme.Section.Render(prefix + label))
			}

		case RowPack:
			pack := row.Pack
			checked, total := PackCheckState(pack, tp.checkedIDs)
			mark := "·"
			if checked == total && total > 0 {
				mark = "✓"
			} else if checked > 0 {
				mark = "~"
			}
			suffix := fmt.Sprintf("%d/%d", checked, total)
			sym := PackTypeSymbol(pack)
			buildTag := ""
			if PackHasBuild(pack) {
				buildTag = " ⚒"
			}
			label := fmt.Sprintf("    %s%s %s %s%s  %s", prefix, mark, pack.Name, sym, buildTag, suffix)
			if isCursor {
				b.WriteString(tp.Theme.Selected.Render(label))
			} else if checked > 0 {
				b.WriteString(tp.Theme.Base.Render(label))
			} else {
				b.WriteString(tp.Theme.Muted.Render(label))
			}

		case RowItem:
			src := row.Source
			isAutoDep := tp.IsAutoDep(src.ID)
			mark := "·"
			if tp.checkedIDs[src.ID] {
				mark = "✓"
			}
			strat := StrategySymbol(src.Strategy)
			if strat != "" {
				strat = " " + strat
			}
			line := fmt.Sprintf("        %s%s %s %s%s  %s", prefix, mark, src.ID, TypeSymbol(src.Type), strat, sourceSizeLabel(src))
			if isAutoDep {
				line += "  ← dep"
			}
			if isCursor {
				if isAutoDep {
					b.WriteString(tp.Theme.SelectedMuted.Render(line))
				} else {
					b.WriteString(tp.Theme.Selected.Render(line))
				}
			} else if tp.checkedIDs[src.ID] {
				if isAutoDep {
					b.WriteString(tp.Theme.Muted.Render(line))
				} else {
					b.WriteString(tp.Theme.Base.Render(line))
				}
			} else {
				b.WriteString(tp.Theme.Muted.Render(line))
			}

		case RowAction:
			b.WriteString("\n")
			label := tp.ActionLabel
			if label == "" {
				label = "Continue to review →"
			}
			line := prefix + label
			if isCursor {
				b.WriteString(tp.Theme.Success.Render(line))
			} else {
				b.WriteString(tp.Theme.Focus.Render(line))
			}
		}
		b.WriteString("\n")
	}

	return b.String()
}

// RenderDetail renders compact detail lines for the row at the cursor.
func (tp *TreePicker) RenderDetail() string {
	if tp.Cursor < 0 || tp.Cursor >= len(tp.Rows) {
		return ""
	}

	row := tp.Rows[tp.Cursor]

	switch row.Kind {
	case RowGroup:
		packCount := len(row.GroupPacks)
		itemCount := 0
		for _, p := range row.GroupPacks {
			itemCount += len(p.Sources)
		}
		return tp.Theme.Muted.Render(fmt.Sprintf("  %d packs, %d sources", packCount, itemCount))

	case RowPack:
		pack := row.Pack
		checked, total := PackCheckState(pack, tp.checkedIDs)
		size := PackCheckedSizeGB(pack, tp.checkedIDs)
		info := tp.Theme.Muted.Render(fmt.Sprintf("  %d/%d selected · %s", checked, total, FormatSizeGB(size)))
		if pack.Description != "" {
			info += "\n" + tp.Theme.Muted.Render("  "+pack.Description)
		}
		return info

	case RowItem:
		src := row.Source
		stratLabel := "download"
		if src.Strategy == "build" {
			stratLabel = "build ⚒"
		}
		info := tp.Theme.Muted.Render(fmt.Sprintf("  %s · %s · %s", src.Type, stratLabel, sourceSizeLabel(src)))
		if tp.IsAutoDep(src.ID) {
			info += "\n" + tp.Theme.Muted.Render("  auto-included — needed by another recipe")
		}
		if src.Description != "" {
			info += "\n" + tp.Theme.Muted.Render("  "+src.Description)
		}
		if len(src.Notes) > 0 {
			info += "\n" + tp.Theme.Muted.Render("  "+strings.Join(src.Notes, " · "))
		}
		return info
	}

	return ""
}

// RenderSizeSummary renders the total/free size summary line.
func (tp *TreePicker) RenderSizeSummary() string {
	totalGB := tp.TotalCheckedGB()
	label := "Total"
	if tp.hasSelectedUnavailable() {
		label = "Known-size subtotal"
	}
	if tp.FreeGB <= 0 {
		return tp.Theme.Base.Render(fmt.Sprintf("  %s: %.1f GB", label, totalGB))
	}
	if totalGB <= tp.FreeGB {
		return tp.Theme.Base.Render(fmt.Sprintf("  %s: %.1f / %.0f GB  ", label, totalGB, tp.FreeGB)) +
			tp.Theme.Success.Render("fits")
	}
	return tp.Theme.Base.Render(fmt.Sprintf("  %s: %.1f / %.0f GB  ", label, totalGB, tp.FreeGB)) +
		tp.Theme.Danger.Render(fmt.Sprintf("%.1f GB over", totalGB-tp.FreeGB))
}

func (tp *TreePicker) hasSelectedUnavailable() bool {
	for _, group := range tp.Groups {
		for _, pack := range group.Packs {
			for _, source := range pack.Sources {
				if source.Unavailable && tp.checkedIDs[source.ID] {
					return true
				}
			}
		}
	}
	return false
}

func sourceSizeLabel(source *PackSource) string {
	if source.Unavailable {
		return "unknown size"
	}
	return FormatSizeGB(source.SizeGB)
}
