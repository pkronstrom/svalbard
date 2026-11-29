package configurator

import "slices"

// ItemState is what Synchronize will do to one item, or what it is now.
// State is installed, add, auto, remove, update, update-available or
// other-platform (selected, with nothing for the vault's computers);
// NeededBy names the selected items an automatic item is there for.
type ItemState struct {
	State    string   `json:"state"`
	NeededBy []string `json:"needed_by,omitempty"`
}

// itemStates derives each item's state from the draft, the items installed
// on the drive, the installed items with updates available, and, for each
// automatic item, the selected items that need it. Items neither selected
// nor installed have no state, and a selected item with nothing for the
// vault's computers (other) is no change: the plan skips it.
func itemStates(d *draft, installed map[string]bool, available []string, needs map[string][]string, other []string) map[string]ItemState {
	states := map[string]ItemState{}
	for _, id := range d.items() {
		var st ItemState
		switch {
		case installed[id] && slices.Contains(available, id) && d.Updates[id]:
			st.State = "update"
		case installed[id] && slices.Contains(available, id):
			st.State = "update-available"
		case installed[id]:
			st.State = "installed"
		case slices.Contains(other, id):
			st.State = "other-platform"
		case d.Explicit[id]:
			st.State = "add"
		default:
			st.State = "auto"
		}
		if !d.Explicit[id] {
			st.NeededBy = needs[id]
		}
		states[id] = st
	}
	for id := range installed {
		if _, selected := states[id]; !selected {
			states[id] = ItemState{State: "remove"}
		}
	}
	return states
}

// changeCount is how many items Synchronize would add, remove or update.
func changeCount(states map[string]ItemState) int {
	n := 0
	for _, st := range states {
		switch st.State {
		case "add", "auto", "remove", "update":
			n++
		}
	}
	return n
}
