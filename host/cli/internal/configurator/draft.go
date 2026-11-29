package configurator

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

// draft is a staged change to one vault, shared by every tab and kept on
// this computer until Synchronize writes it. Explicit items are the ones a
// person picked; automatic ones are what they need. The vault's desired
// items become the effective set, both together.
type draft struct {
	ID        string
	Root      string // empty for a new vault whose target is chosen later
	New       bool   // the vault does not exist yet; Synchronize creates it
	Rev       int
	Base      []string // the saved desired items the draft started from
	Explicit  map[string]bool
	Auto      map[string]bool
	Missing   []string
	Updates   map[string]bool // installed items to acquire again
	Platforms []string
	Region    string
	Preset    string
	Label     string // the edition's name, or the vault's
	Stage     string // the screen a new draft was last on, for Resume
	// Vault names the vault the draft was opened on, from its manifest:
	// another stick at the same path is another vault. Empty until known.
	Vault string
	// Target is where a new vault will be created, once chosen.
	Target targetInfo
	// Edited is set by a person's changes and cleared when they are written.
	Edited bool
	// Index is a staged change to the vault's opt-in indexing, nil when
	// there is none. IndexModel is the embedding model the draft added for
	// meaning search, which goes again if meaning search is unticked.
	Index      *manifest.IndexSettings
	IndexModel string
}

// targetInfo is a new vault's chosen directory and the filesystem it is on.
// MountPoint is where that filesystem was mounted, so an unplugged drive,
// whose path then falls through to another disk, is noticed before
// anything is written.
type targetInfo struct {
	Path       string `json:"path"`
	MountPoint string `json:"mount_point"`
	Volume     string `json:"volume"`
	FSType     string `json:"fs_type"`
	FreeBytes  int64  `json:"free_bytes"`
	FSID       string `json:"fsid"`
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
		var missing []string
		d.Auto, missing = resolveDeps(d.Explicit)
		// Files imported from this computer are never in the catalogue.
		for _, id := range missing {
			if !strings.HasPrefix(id, "local:") {
				d.Missing = append(d.Missing, id)
			}
		}
	}
	// An item no longer chosen is removed, not updated.
	for id := range d.Updates {
		if !d.Explicit[id] && !d.Auto[id] {
			delete(d.Updates, id)
		}
	}
}

// splitSaved separates saved items into explicit ones and the ones the rest
// of the selection requires, which are shown as automatic. Items are
// dropped from the explicit set one at a time, each only while what is
// still explicit requires it, so items that require each other keep one
// of them chosen and every saved item stays selected.
func splitSaved(items []string, resolveDeps func(map[string]bool) (map[string]bool, []string)) map[string]bool {
	explicit := map[string]bool{}
	for _, id := range items {
		explicit[id] = true
	}
	if resolveDeps == nil {
		return explicit
	}
	for _, id := range items {
		delete(explicit, id)
		if auto, _ := resolveDeps(explicit); !auto[id] {
			explicit[id] = true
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

// DraftView is a draft as the page shows it: the selection, what
// Synchronize would do to each item, and the plan.
type DraftView struct {
	ID        string               `json:"id"`
	Root      string               `json:"root"`
	New       bool                 `json:"new"`
	Rev       int                  `json:"rev"`
	Items     []string             `json:"items"`
	Explicit  []string             `json:"explicit"`
	Auto      []string             `json:"auto"`
	Missing   []string             `json:"missing"`
	Updates   []string             `json:"updates"`
	Available []commands.PlanItem  `json:"available"`
	States    map[string]ItemState `json:"states"`
	Changes   int                  `json:"changes"`
	Unsaved   bool                 `json:"unsaved"` // the selection differs from the vault's saved one
	Platforms []string             `json:"platforms"`
	Region    string               `json:"region"`
	Preset    string               `json:"preset"`
	Label     string               `json:"label"`
	Stage     string               `json:"stage"`
	Target    targetInfo           `json:"target"`
	Plan      commands.DraftPlan   `json:"plan"`
	// Index is the indexing the vault will have: the staged change, or the
	// saved choice. IndexStaged says it is a change.
	Index       manifest.IndexSettings `json:"index"`
	IndexStaged bool                   `json:"index_staged"`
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
