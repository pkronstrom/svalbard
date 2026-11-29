package commands

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/searchdb"
	"github.com/pkronstrom/svalbard/host/cli/internal/toolkit"
	"github.com/pkronstrom/svalbard/host/cli/internal/volumes"
)

// VaultSummary is a vault's state at a glance: what it holds, what is
// pending, and the options it was made with.
type VaultSummary struct {
	Root, Name, Label, Preset string
	// Desired leaves out items with nothing to install on the vault's
	// platforms when a catalog was given, so a synced vault reads as synced.
	Desired, Realized, Pending, Updates, Withdrawn int
	UsedGB, FreeGB                                 float64
	LastApplied                                    string
	Platforms                                      []string
	IndexStrategy                                  string
	// Runtime is the drive's own Svalbard against this computer's, for a
	// vault that has been applied.
	Runtime toolkit.RuntimeState
}

// SummarizeVault reads the vault at root. With a nil catalog the counts are
// the manifest's own, and updates and withdrawn items are not counted.
func SummarizeVault(root string, cat *catalog.Catalog) (VaultSummary, error) {
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		return VaultSummary{}, err
	}
	realizedByID := make(map[string]bool, len(m.Realized.Entries))
	s := VaultSummary{
		Root:          root,
		Name:          m.Vault.Name,
		Label:         m.Vault.Label,
		LastApplied:   m.Realized.AppliedAt,
		FreeGB:        volumes.FreeSpaceGB(root),
		Platforms:     m.Desired.Options.HostPlatforms,
		IndexStrategy: m.Desired.Options.IndexStrategy,
	}
	for _, e := range m.Realized.Entries {
		realizedByID[e.ID] = true
		s.UsedGB += float64(e.SizeBytes) / (1 << 30)
	}
	for _, id := range m.Desired.Items {
		if realizedByID[id] {
			s.Realized++
		}
	}
	if len(m.Desired.Presets) > 0 {
		s.Preset = m.Desired.Presets[0]
	}
	if s.LastApplied != "" {
		s.Runtime = toolkit.RuntimeStatus(root)
	}
	s.Desired = len(m.Desired.Items)
	s.Pending = s.Desired - s.Realized
	if cat != nil {
		report := BuildStatus(cat, m)
		s.Updates = len(report.Updates)
		s.Withdrawn = len(report.Withdrawn)
		s.Desired -= len(report.OtherPlatform) + len(report.Unavailable)
		s.Pending = report.Pending
	}
	return s, nil
}

// IndexState describes a vault's search indexes.
type IndexState struct {
	Keyword           bool
	Sources, Articles int64
	LastBuilt         string
	Semantic          bool
	SemanticNote      string // why semantic search is unavailable, e.g. "model not installed"
	Model             string // model ID last used to embed, empty if never
	Dims              int    // effective dims of stored embeddings, 0 if unknown
	NothingToIndex    bool   // no index, and nothing on the vault to build one from
}

// ReadIndexState reads the vault's search database and embedding models.
func ReadIndexState(root string) (IndexState, error) {
	var s IndexState
	dbPath := filepath.Join(root, "data", "search.db")
	if _, err := os.Stat(dbPath); err == nil {
		s.Keyword = true
		if db, err := searchdb.OpenReadOnly(dbPath); err == nil {
			defer db.Close()
			s.Sources, s.Articles, _ = db.Stats()
			if ts, err := db.GetMeta("indexed_at"); err == nil {
				s.LastBuilt = ts
			}
			if model, err := db.GetMeta("embedding_model"); err == nil {
				s.Model = model
			}
			if dims, err := db.GetMeta("embedding_dims"); err == nil && dims != "" {
				if d, convErr := strconv.Atoi(dims); convErr == nil {
					s.Dims = d
				}
			}
		}
	}
	s.NothingToIndex = !s.Keyword && !index.HasSearchSources(root)
	if entries, err := os.ReadDir(filepath.Join(root, "models", "embed")); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".gguf") {
				s.Semantic = true
				break
			}
		}
	}
	if !s.Semantic {
		s.SemanticNote = "model not installed"
	}
	return s, nil
}
