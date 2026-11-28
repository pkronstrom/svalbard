package tui

import "sort"

// CompanionTicks returns the IDs to tick in addition to after: companions of
// IDs newly selected (in after but not in before) that are neither selected
// nor declined. The result is sorted.
func CompanionTicks(before, after map[string]bool, companions func(string) []string, declined map[string]bool) []string {
	if companions == nil {
		return nil
	}
	add := make(map[string]bool)
	for id, on := range after {
		if !on || before[id] {
			continue
		}
		for _, companion := range companions(id) {
			if !after[companion] && !declined[companion] {
				add[companion] = true
			}
		}
	}
	out := make([]string, 0, len(add))
	for id := range add {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// CompanionTicker pre-ticks the companions of what the user ticks in a
// TreePicker, and remembers the pre-ticked ones the user unticked so they
// are not forced back on. Pre-ticked IDs join the user's selection, so once
// saved they are ordinary picks.
type CompanionTicker struct {
	companions func(string) []string
	preticked  map[string]bool
	declined   map[string]bool
}

// NewCompanionTicker returns a ticker; a nil companions function ticks nothing.
func NewCompanionTicker(companions func(string) []string) *CompanionTicker {
	return &CompanionTicker{companions: companions, preticked: map[string]bool{}, declined: map[string]bool{}}
}

// Apply runs after a toggle: before is the user selection from just before
// it. It returns the IDs it pre-ticked.
func (c *CompanionTicker) Apply(tp *TreePicker, before map[string]bool) []string {
	if c == nil || c.companions == nil {
		return nil
	}
	after := tp.UserSelection()
	for id := range c.preticked {
		if before[id] && !after[id] {
			c.declined[id] = true
			delete(c.preticked, id)
		}
	}
	add := CompanionTicks(before, after, c.companions, c.declined)
	if len(add) == 0 {
		return nil
	}
	ids := make([]string, 0, len(after)+len(add))
	for id, on := range after {
		if on {
			ids = append(ids, id)
		}
	}
	for _, id := range add {
		ids = append(ids, id)
		c.preticked[id] = true
	}
	sort.Strings(ids)
	tp.ReplaceUserSelection(ids)
	return add
}
