package configurator

import (
	"reflect"
	"testing"
)

func stateDraft(explicit, auto, updates []string) *draft {
	return &draft{Explicit: setOf(explicit), Auto: setOf(auto), Updates: setOf(updates)}
}

func TestStateOfSelectedInstalledItem(t *testing.T) {
	got := itemStates(stateDraft([]string{"zim-wikem"}, nil, nil), setOf([]string{"zim-wikem"}), nil, nil, nil)
	if got["zim-wikem"].State != "installed" {
		t.Fatalf("got %+v", got)
	}
}

func TestStateOfNewSelection(t *testing.T) {
	got := itemStates(stateDraft([]string{"zim-nhs"}, nil, nil), nil, nil, nil, nil)
	if got["zim-nhs"].State != "add" {
		t.Fatalf("got %+v", got)
	}
}

func TestStateNamesWhatNeedsAnAutoItem(t *testing.T) {
	needs := map[string][]string{"kiwix-serve": {"zim-wikem"}}
	got := itemStates(stateDraft([]string{"zim-wikem"}, []string{"kiwix-serve"}, nil), nil, nil, needs, nil)
	want := ItemState{State: "auto", NeededBy: []string{"zim-wikem"}}
	if !reflect.DeepEqual(got["kiwix-serve"], want) {
		t.Fatalf("got %+v, want %+v", got["kiwix-serve"], want)
	}
	// Already on the drive, it is installed, still naming what needs it.
	got = itemStates(stateDraft([]string{"zim-wikem"}, []string{"kiwix-serve"}, nil), setOf([]string{"kiwix-serve"}), nil, needs, nil)
	want = ItemState{State: "installed", NeededBy: []string{"zim-wikem"}}
	if !reflect.DeepEqual(got["kiwix-serve"], want) {
		t.Fatalf("installed auto item: got %+v, want %+v", got["kiwix-serve"], want)
	}
}

func TestStateOfDroppedInstalledItem(t *testing.T) {
	got := itemStates(stateDraft(nil, nil, nil), setOf([]string{"old-model"}), nil, nil, nil)
	if got["old-model"].State != "remove" {
		t.Fatalf("got %+v", got)
	}
}

func TestStagedUpdate(t *testing.T) {
	got := itemStates(stateDraft([]string{"kiwix-serve"}, nil, []string{"kiwix-serve"}), setOf([]string{"kiwix-serve"}), []string{"kiwix-serve"}, nil, nil)
	if got["kiwix-serve"].State != "update" {
		t.Fatalf("got %+v", got)
	}
}

func TestUnstagedUpdate(t *testing.T) {
	got := itemStates(stateDraft([]string{"kiwix-serve"}, nil, nil), setOf([]string{"kiwix-serve"}), []string{"kiwix-serve"}, nil, nil)
	if got["kiwix-serve"].State != "update-available" {
		t.Fatalf("got %+v", got)
	}
}

func TestUnselectedUninstalledItemsHaveNoState(t *testing.T) {
	got := itemStates(stateDraft([]string{"a"}, nil, nil), nil, nil, nil, nil)
	if len(got) != 1 {
		t.Fatalf("got %+v, want only the selected item", got)
	}
}

func TestChangesCountAddsRemovesAndUpdates(t *testing.T) {
	states := map[string]ItemState{
		"a": {State: "add"}, "b": {State: "auto"}, "c": {State: "remove"},
		"d": {State: "update"}, "e": {State: "installed"}, "f": {State: "update-available"},
	}
	if got := changeCount(states); got != 4 {
		t.Fatalf("changes %d, want 4", got)
	}
}

func TestLocalItemsAreNeverMissing(t *testing.T) {
	d := &draft{Explicit: setOf([]string{"local:manual.pdf", "gone"})}
	d.resolve(func(map[string]bool) (map[string]bool, []string) { return nil, []string{"gone", "local:manual.pdf"} })
	if len(d.Missing) != 1 || d.Missing[0] != "gone" {
		t.Fatalf("missing %v", d.Missing)
	}
}

func TestSavedItemsThatNeedEachOtherStayChosen(t *testing.T) {
	needs := map[string][]string{"a": {"b"}, "b": {"a"}, "c": {"d"}}
	resolve := func(explicit map[string]bool) (map[string]bool, []string) {
		auto := map[string]bool{}
		var walk func(string)
		walk = func(id string) {
			for _, dep := range needs[id] {
				if !explicit[dep] && !auto[dep] {
					auto[dep] = true
					walk(dep)
				}
			}
		}
		for id := range explicit {
			walk(id)
		}
		return auto, nil
	}
	explicit := splitSaved([]string{"a", "b", "c", "d"}, resolve)
	auto, _ := resolve(explicit)
	for _, id := range []string{"a", "b", "c", "d"} {
		if !explicit[id] && !auto[id] {
			t.Fatalf("saved %s is neither chosen nor needed: explicit %v auto %v", id, explicit, auto)
		}
	}
	if explicit["d"] || !explicit["c"] {
		t.Fatalf("explicit %v, want c chosen and d needed by it", explicit)
	}
}
