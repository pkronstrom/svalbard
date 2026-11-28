package tui

import (
	"reflect"
	"strings"
	"testing"
)

func companionsOf(pairs map[string][]string) func(string) []string {
	return func(id string) []string { return pairs[id] }
}

func TestCompanionTicksAddsPartnerOfNewlySelected(t *testing.T) {
	got := CompanionTicks(map[string]bool{}, map[string]bool{"docs": true}, companionsOf(map[string][]string{"docs": {"editor"}}), nil)
	if !reflect.DeepEqual(got, []string{"editor"}) {
		t.Errorf("CompanionTicks = %v, want [editor]", got)
	}
}

func TestCompanionTicksSkipsDeclinedAndSelected(t *testing.T) {
	companions := companionsOf(map[string][]string{"docs": {"editor", "guide", "tool"}})
	got := CompanionTicks(map[string]bool{"tool": true}, map[string]bool{"docs": true, "tool": true}, companions, map[string]bool{"guide": true})
	if !reflect.DeepEqual(got, []string{"editor"}) {
		t.Errorf("CompanionTicks = %v, want [editor]", got)
	}
}

func TestCompanionTicksNoLoopForMutualPairs(t *testing.T) {
	got := CompanionTicks(map[string]bool{}, map[string]bool{"a": true}, companionsOf(map[string][]string{"a": {"b"}, "b": {"a"}}), nil)
	if !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("CompanionTicks = %v, want [b]", got)
	}
}

func TestRenderDetailShowsNotes(t *testing.T) {
	picker := NewTreePicker(TreePickerConfig{Groups: []PackGroup{{Name: "g", Packs: []Pack{{Name: "p", Sources: []PackSource{
		{ID: "docs", Type: "zim", Description: "FreeSewing docs", Notes: []string{"Engine: kiwix-serve", "Goes with: freesewing-editor"}},
	}}}}}})
	picker.CollapsedGroups = map[string]bool{}
	picker.CollapsedPacks = map[string]bool{}
	picker.RebuildRows()
	for i, row := range picker.Rows {
		if row.Kind == RowItem {
			picker.Cursor = i
		}
	}
	detail := picker.RenderDetail()
	if !strings.Contains(detail, "Engine: kiwix-serve") || !strings.Contains(detail, "Goes with: freesewing-editor") {
		t.Errorf("RenderDetail = %q, want the notes", detail)
	}
}

func tickerPicker() TreePicker {
	return NewTreePicker(TreePickerConfig{Groups: []PackGroup{{Name: "g", Packs: []Pack{{Name: "p", Sources: []PackSource{{ID: "docs"}, {ID: "editor"}, {ID: "other"}}}}}}})
}

func toggleTo(tp *TreePicker, tk *CompanionTicker, ids ...string) {
	before := tp.UserSelection()
	tp.ReplaceUserSelection(ids)
	tk.Apply(tp, before)
}

func TestCompanionTickerPreticksAndRemembersDeclined(t *testing.T) {
	tp := tickerPicker()
	tk := NewCompanionTicker(companionsOf(map[string][]string{"docs": {"editor"}, "editor": {"docs"}}))

	toggleTo(&tp, tk, "docs")
	if got := tp.UserSelection(); !got["docs"] || !got["editor"] {
		t.Fatalf("after ticking docs: %v, want docs and editor", got)
	}
	toggleTo(&tp, tk, "docs") // the user unticks the pre-ticked editor
	toggleTo(&tp, tk)         // and docs
	toggleTo(&tp, tk, "docs") // then ticks docs again
	if got := tp.UserSelection(); got["editor"] {
		t.Errorf("declined editor came back: %v", got)
	}
}

func TestCompanionTickerUntickingCompanionKeepsPartner(t *testing.T) {
	tp := tickerPicker()
	tk := NewCompanionTicker(companionsOf(map[string][]string{"docs": {"editor"}, "editor": {"docs"}}))
	toggleTo(&tp, tk, "docs")
	toggleTo(&tp, tk, "docs")
	if got := tp.UserSelection(); !got["docs"] || got["editor"] {
		t.Errorf("selection = %v, want docs only", got)
	}
}
