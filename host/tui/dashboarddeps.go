package hosttui

import "context"

// DashboardDeps holds callback functions that dashboard screens use to
// interact with CLI business logic. Built by host-cli, passed to RunInteractive.
// This bridges the module boundary (host-tui cannot import host-cli).
type DashboardDeps struct {
	// Read-only queries
	LoadStatus       func() (VaultStatus, error)
	LoadDesiredItems func() ([]string, error)
	LoadPlan         func() (PlanSummary, error)
	// LoadUpdates lists installed items whose recipe changed, as ToDownload
	// items with Action "update".
	LoadUpdates     func() (PlanSummary, error)
	LoadIndexStatus func() (IndexStatus, error)

	// State mutation
	SaveDesiredItems func(ids []string) error
	InitVault        func(path string, items []string, presetName, region string, platforms []string) error

	// Long-running operations (run in goroutines, report progress via callback)
	RunApply func(ctx context.Context, onProgress func(ApplyEvent)) error
	// RunUpdate reacquires the given installed items, keeping each installed
	// copy until its new one is in place, or deleting it first with replace.
	RunUpdate          func(ctx context.Context, ids []string, replace bool, onProgress func(ApplyEvent)) error
	RunImport          func(ctx context.Context, source string) (ImportResult, error)
	RunIndex           func(ctx context.Context, indexType string, onProgress func(IndexEvent)) error
	RunConfiguredIndex func(ctx context.Context, vaultPath string, onProgress func(IndexEvent)) error
	// ShouldIndex reports whether the manifest enables automatic indexing.
	// Nil preserves the historical behavior of running indexing after apply.
	ShouldIndex func(vaultPath string) bool

	// Static catalog data (for Browse)
	PackGroups []PackGroup
	Presets    []PresetOption
	// ResolveDeps returns the dependencies a selection requires and the ones
	// the catalog lacks, as the wizard's resolver does.
	ResolveDeps func(selectedIDs map[string]bool) (autoDeps map[string]bool, missingIDs []string)
	// Companions returns the recipes that go with id, for Browse to pre-tick.
	Companions func(id string) []string

	// RebuildForVault returns a new DashboardDeps targeting a different vault path.
	// Used when the user opens a different vault via the Open Vault screen.
	RebuildForVault func(vaultPath string) *DashboardDeps
}

// VaultStatus summarizes the current vault state for the Status right-pane preview.
type VaultStatus struct {
	VaultPath      string
	VaultName      string
	PresetName     string
	DesiredCount   int
	RealizedCount  int
	PendingCount   int
	UpdateCount    int // installed items whose recipe changed
	WithdrawnCount int // installed items the catalog no longer has
	DiskUsedGB     float64
	DiskFreeGB     float64
	LastApplied    string // RFC3339 timestamp or empty
}

// PlanSummary describes pending reconciliation changes for the Plan screen.
type PlanSummary struct {
	ToDownload      []PlanItem
	ToRemove        []PlanItem
	DownloadGB      float64
	RemoveGB        float64
	BuildDownloadGB float64
	BuildWorkGB     float64
	ToolsRequired   bool
	FreeGB          float64 // free on the vault's disk now; 0 = not measured
	FreeAfterGB     float64
}

// PlanItem is a single entry in a reconciliation plan.
type PlanItem struct {
	ID              string
	Type            string
	SizeGB          float64
	Description     string
	Action          string
	Network         bool
	BuildDownloadGB float64
	BuildWorkGB     float64
	Requires        []string
}

// ApplyEvent reports progress of a single item during apply.
type ApplyEvent struct {
	ID         string
	Procedure  string
	State      string
	Status     string
	Step       string
	Message    string
	Downloaded int64
	Total      int64
	Error      string
}

// ImportResult is returned after a successful import.
type ImportResult struct {
	ID     string
	SizeGB float64
}

// IndexStatus describes the state of search indexes.
type IndexStatus struct {
	KeywordEnabled   bool
	KeywordSources   int64
	KeywordArticles  int64
	KeywordLastBuilt string
	SemanticEnabled  bool
	SemanticStatus   string // e.g. "model not installed"
	EmbeddingModel   string // model ID last used to embed, empty if never
	EmbeddingDims    int    // effective dims of stored embeddings, 0 if unknown
}

// IndexEvent reports progress during index rebuild.
type IndexEvent struct {
	File   string
	Status string // tui.StatusIndexing, tui.StatusSkip, tui.StatusDone, tui.StatusFailed
	Detail string // optional detail text (e.g. "Embedded 128/3864 articles")
}
