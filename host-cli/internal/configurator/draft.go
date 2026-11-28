package configurator

import (
	"fmt"
	"slices"
	"sort"

	"github.com/pkronstrom/svalbard/host-cli/internal/commands"
)

// draft is the selection being edited for one vault, shared by every tab.
// Explicit items are the ones a person picked; automatic ones are what they
// need. The saved desired items are the effective set, both together.
type draft struct {
	Root      string
	New       bool // the vault does not exist yet; Create makes it
	Rev       int
	Base      []string // the saved desired items the draft started from
	Explicit  map[string]bool
	Auto      map[string]bool
	Missing   []string
	Platforms []string
	Region    string
	Preset    string
	// Identity is the vault directory's device and inode when it opened;
	// zero for a vault Create has not made yet.
	Identity vaultID
	// Edited is set by a person's changes and cleared when they are saved.
	Edited bool
}

// items returns the effective selection, sorted.
func (d *draft) items() []string {
	ids := make([]string, 0, len(d.Explicit)+len(d.Auto))
	for id := range d.Explicit {
		ids = append(ids, id)
	}
	for id := range d.Auto {
		if !d.Explicit[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// resolve recomputes the automatic items from the explicit ones.
func (d *draft) resolve(resolveDeps func(map[string]bool) (map[string]bool, []string)) {
	d.Auto, d.Missing = map[string]bool{}, nil
	if resolveDeps != nil {
		d.Auto, d.Missing = resolveDeps(d.Explicit)
	}
}

// splitSaved separates saved items into explicit ones and the ones the rest
// of the selection requires, which are shown as automatic.
func splitSaved(items []string, resolveDeps func(map[string]bool) (map[string]bool, []string)) map[string]bool {
	explicit := map[string]bool{}
	for _, id := range items {
		explicit[id] = true
	}
	if resolveDeps == nil {
		return explicit
	}
	for _, id := range items {
		rest := make(map[string]bool, len(items))
		for _, other := range items {
			if other != id {
				rest[other] = true
			}
		}
		if auto, _ := resolveDeps(rest); auto[id] {
			delete(explicit, id)
		}
	}
	return explicit
}

// rebase carries the draft's own additions and removals over onto current,
// the desired items as saved now.
func (d *draft) rebase(current []string) {
	effective := d.items()
	added := difference(effective, d.Base)
	removed := difference(d.Base, effective)
	next := map[string]bool{}
	for _, id := range current {
		next[id] = true
	}
	for _, id := range added {
		next[id] = true
	}
	for _, id := range removed {
		delete(next, id)
	}
	d.Explicit = next
	d.Base = slices.Clone(current)
}

// difference lists the items of a that b lacks, sorted.
func difference(a, b []string) []string {
	var out []string
	for _, id := range a {
		if !slices.Contains(b, id) {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func sameSet(a, b []string) bool {
	return len(difference(a, b)) == 0 && len(difference(b, a)) == 0
}

// conflictError reports desired items changed outside the draft since it
// began: the items added or removed elsewhere.
type conflictError struct{ Outside []string }

func (e conflictError) Error() string {
	return fmt.Sprintf("the selection changed elsewhere: %v", e.Outside)
}

// DraftView is a draft as the page shows it.
type DraftView struct {
	Root      string             `json:"root"`
	New       bool               `json:"new"`
	Rev       int                `json:"rev"`
	Items     []string           `json:"items"`
	Explicit  []string           `json:"explicit"`
	Auto      []string           `json:"auto"`
	Missing   []string           `json:"missing"`
	Platforms []string           `json:"platforms"`
	Region    string             `json:"region"`
	Preset    string             `json:"preset"`
	Unsaved   bool               `json:"unsaved"`
	Plan      commands.DraftPlan `json:"plan"`
}

func sortedKeys(set map[string]bool) []string {
	ids := make([]string, 0, len(set))
	for id, on := range set {
		if on {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
