package frontpage

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkronstrom/svalbard/drive/internal/config"
)

// listing is what the atlas lists and can start, read from the drive's
// metadata. An apply rewrites that metadata while the atlas runs; the next
// check sees it and builds a new listing.
type listing struct {
	inv            inventory
	specs          map[string]serviceSpec
	previews       map[string]bool
	archives       map[string]string // installed ZIM filename to its dashboard service key
	resourceLabels map[string][]string
	// keys holds every service key handed out, so a key started under one
	// listing names the same service in the next.
	keys  map[serviceSpec]string
	stamp string
}

// metadataFiles are what an apply rewrites and the listing is read from.
var metadataFiles = []string{".svalbard/actions.json", ".svalbard/recipes.json", "manifest.yaml"}

// metadataStamp records the size and time of each metadata file: three stats.
func metadataStamp(root string) string {
	var b strings.Builder
	for _, name := range metadataFiles {
		if info, err := os.Stat(filepath.Join(root, name)); err == nil {
			fmt.Fprintf(&b, "%d.%d;", info.Size(), info.ModTime().UnixNano())
		} else {
			b.WriteString("-;")
		}
	}
	return b.String()
}

func newListing(root string, cfg config.RuntimeConfig, mapsView bool, keys map[serviceSpec]string, stamp string) *listing {
	keys = maps.Clone(keys)
	inv, specs := buildInventoryKeyed(root, cfg, keys)
	if !mapsView {
		withoutMapsView(&inv)
	}
	l := &listing{inv: inv, specs: specs, previews: installedPreviewFiles(inv), archives: map[string]string{},
		resourceLabels: map[string][]string{}, keys: keys, stamp: stamp}
	for _, group := range inv.Groups {
		for _, item := range group.Items {
			if item.Service != "" {
				l.resourceLabels[item.Service] = appendUnique(l.resourceLabels[item.Service], item.Label)
			}
		}
	}
	for key, spec := range specs {
		if spec.name == "browse" && spec.target != "" {
			l.archives[spec.target] = key
		}
	}
	if inv.HasSearch {
		l.specs["search-documents"] = serviceSpec{name: "documents", target: "."}
	}
	return l
}

// list is the current listing; empty before the first is built.
func (d *dashboard) list() *listing {
	if l := d.listing.Load(); l != nil {
		return l
	}
	return &listing{}
}

// refreshListing rebuilds the listing when the drive's metadata changed
// since it was built. Unchanged, it costs the three stats of metadataStamp.
func (d *dashboard) refreshListing() *listing {
	current := d.list()
	stamp := metadataStamp(d.root)
	if stamp == current.stamp {
		return current
	}
	d.listingMu.Lock()
	defer d.listingMu.Unlock()
	if current = d.list(); stamp == current.stamp {
		return current
	}
	cfg, err := config.Load(filepath.Join(d.root, ".svalbard", "actions.json"))
	if err != nil {
		// Half written or gone: keep what is listed and look again next time.
		return current
	}
	next := newListing(d.root, cfg, d.mapsView, current.keys, stamp)
	next.inv.Generation = current.inv.Generation + 1
	d.listing.Store(next)
	return next
}
