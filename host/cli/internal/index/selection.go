package index

import (
	"path"
	"sort"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/searchdb"
)

// Owners maps the vault's paths to the recipes that put them there. A
// selector names an item, not a file, so it survives an update that renames
// an archive by its new date.
type Owners struct {
	zims  map[string]string // ZIM filename → item ID
	paths []ownedPath       // longest prefix first
}

type ownedPath struct {
	path string // the entry's relative path, or an unpacked archive's directory with a trailing "/"
	id   string
}

// OwnersFrom reads the owners from a manifest's realized entries.
func OwnersFrom(entries []manifest.RealizedEntry) Owners {
	o := Owners{zims: map[string]string{}}
	for _, e := range entries {
		rel := path.Clean(strings.TrimPrefix(e.RelativePath, "/"))
		if strings.HasSuffix(strings.ToLower(rel), ".zim") {
			o.zims[path.Base(rel)] = e.ID
			continue
		}
		o.paths = append(o.paths, ownedPath{rel, e.ID}, ownedPath{rel + "/", e.ID})
		if ext := path.Ext(rel); ext != "" {
			// A library archive is read from the tree unpacked beside it.
			o.paths = append(o.paths, ownedPath{strings.TrimSuffix(rel, ext) + "/", e.ID})
		}
	}
	sort.SliceStable(o.paths, func(i, j int) bool { return len(o.paths[i].path) > len(o.paths[j].path) })
	return o
}

// Owner returns the item a search source belongs to and, for a source inside
// a ZIM, its path there. A source no recipe owns is grouped by its top
// directory, or by its own name when it has none.
func (o Owners) Owner(filename string) (item, inner string) {
	if zim, rest, ok := ZIMOf(filename); ok {
		if item = o.zims[zim]; item == "" {
			item = zim
		}
		return item, rest
	}
	for _, p := range o.paths {
		if filename == p.path || strings.HasSuffix(p.path, "/") && strings.HasPrefix(filename, p.path) {
			return p.id, ""
		}
	}
	if top, _, ok := strings.Cut(filename, "/"); ok {
		return top, ""
	}
	return filename, ""
}

// Excluded reports whether a selector list leaves a source out. A selector
// is an item ID, an item ID with the source's path inside its ZIM ("item/"
// for the archive's own pages), or the source's own vault path.
func (o Owners) Excluded(filename string, selectors []string) bool {
	if len(selectors) == 0 {
		return false
	}
	item, inner := o.Owner(filename)
	for _, s := range selectors {
		if s == item || s == filename || s == item+"/"+inner {
			return true
		}
	}
	return false
}

// IncludeList resolves a person's exclusions into the semantic contract's
// source selectors: every source with text that is not excluded. A ZIM whose
// sources are all included is named by the archive and its "/" prefix so
// the list stays short; the rest are named exactly. The list is never empty
// while anything is included, because an empty list switches the drive to
// keyword-led retrieval (see docs/contracts.md, Search).
func IncludeList(sources []searchdb.SourceInfo, exclude []string, o Owners) []string {
	type zimCover struct{ main, children, partial bool }
	zims := map[string]*zimCover{}
	var exact []string
	for _, s := range sources {
		if s.ArticleCount <= 0 {
			continue
		}
		zim, rest, isZIM := ZIMOf(s.Filename)
		excluded := o.Excluded(s.Filename, exclude)
		if !isZIM {
			if !excluded {
				exact = append(exact, s.Filename)
			}
			continue
		}
		c := zims[zim]
		if c == nil {
			c = &zimCover{}
			zims[zim] = c
		}
		if excluded {
			c.partial = true
		} else if rest == "" {
			c.main = true
		} else {
			c.children = true
		}
	}
	var out []string
	for zim, c := range zims {
		if c.partial {
			continue
		}
		if c.main {
			out = append(out, zim)
		}
		if c.children {
			out = append(out, zim+"/")
		}
	}
	for _, s := range sources {
		if s.ArticleCount <= 0 {
			continue
		}
		if zim, _, isZIM := ZIMOf(s.Filename); isZIM && zims[zim].partial && !o.Excluded(s.Filename, exclude) {
			out = append(out, s.Filename)
		}
	}
	out = append(out, exact...)
	sort.Strings(out)
	return out
}

// ZIMOf splits a source name into its ZIM and the path inside it.
func ZIMOf(filename string) (zim, rest string, ok bool) {
	i := strings.Index(filename, ".zim")
	if i < 0 || len(filename) != i+4 && filename[i+4] != '/' {
		return "", "", false
	}
	if len(filename) > i+4 {
		rest = filename[i+5:]
	}
	return filename[:i+4], rest, true
}
