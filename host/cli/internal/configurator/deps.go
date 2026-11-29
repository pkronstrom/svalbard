// Package configurator serves the local web page that creates and manages
// vaults. It changes vaults only through the commands package, the same
// functions the CLI uses.
package configurator

import (
	"context"
	"io"
	"path/filepath"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
	"github.com/pkronstrom/svalbard/host/cli/internal/volumes"
)

// Deps are the vault operations the server calls. NewDeps wires the real
// commands functions; tests pass fakes. A nil function disables its routes.
type Deps struct {
	Catalog          func(platforms []string) (commands.CatalogView, error)
	Volumes          func() []volumes.Volume
	Summary          func(root string) (commands.VaultSummary, error)
	Load             func(root string) (manifest.Manifest, error)
	Draft            func(root string, m manifest.Manifest, items, platforms []string) commands.DraftPlan
	Resolve          func(ids map[string]bool) (auto map[string]bool, missing []string)
	Needs            func(ids []string) map[string][]string              // for each dependency, the ids that need it
	OtherPlatform    func(root string, ids, platforms []string) []string // the ids with nothing for those computers
	Installed        func(root string) (map[string]bool, error)
	Preset           func(name string) ([]string, error)
	Edit             func(ctx context.Context, root string, edit func(*manifest.Manifest) error) (manifest.Manifest, error)
	Lock             func(ctx context.Context, root string) (context.Context, func(), error)
	Init             func(ctx context.Context, path string, items []string, preset, region string, platforms []string) error
	Sync             func(ctx context.Context, root string, updates []string, onApply apply.ProgressFunc, idx commands.IndexReport) error
	Updates          func(root string) ([]commands.PlanItem, error)
	Import           func(ctx context.Context, root, source string) (string, error)
	SetPlatforms     func(ctx context.Context, root string, platforms []string, onApply apply.ProgressFunc, idx commands.IndexReport) error
	SetIndexStrategy func(ctx context.Context, root, strategy string) error
	SetLabel         func(ctx context.Context, root, label string) error
	Reveal           func(path string) error                                  // shows a folder in Finder or the desktop's file manager
	PickFile         func(ctx context.Context, prompt string) (string, error) // the system's open-file dialog; "" when cancelled, nil when there is none
	Index            func(ctx context.Context, root string, idx commands.IndexReport) error
	IndexState       func(root string) (commands.IndexState, error)
	// IndexPlan says what indexing under settings would do on the vault at
	// root, or on a vault not yet created when root holds none.
	IndexPlan func(ctx context.Context, root string, settings manifest.IndexSettings, adding, removing []string) (commands.IndexPlan, error)
	Preview   func(ctx context.Context, id string) (string, error)
	OpenAtlas func(root string) error
}

// NewDeps wires the commands functions. Operations on a vault load the
// catalog with that vault's own recipe copies.
func NewDeps() (Deps, error) {
	base, err := commands.LoadCatalog(io.Discard)
	if err != nil {
		return Deps{}, err
	}
	vaultCatalog := func(root string) (*catalog.Catalog, error) {
		return commands.LoadVaultCatalog(io.Discard, root)
	}
	withCatalog := func(root string) *catalog.Catalog {
		if cat, err := vaultCatalog(root); err == nil {
			return cat
		}
		return base
	}
	return Deps{
		Catalog: func(platforms []string) (commands.CatalogView, error) {
			return commands.BuildCatalogView(base, platforms), nil
		},
		Volumes: func() []volumes.Volume {
			return append(volumes.Detect(), volumes.HomeSvalbardVolume())
		},
		Summary: func(root string) (commands.VaultSummary, error) {
			return commands.SummarizeVault(root, withCatalog(root))
		},
		Load: func(root string) (manifest.Manifest, error) {
			return manifest.Load(filepath.Join(root, "manifest.yaml"))
		},
		Draft: func(root string, m manifest.Manifest, items, platforms []string) commands.DraftPlan {
			return commands.DescribeDraft(root, withCatalog(root), m, items, platforms)
		},
		Resolve: func(ids map[string]bool) (map[string]bool, []string) {
			return base.ResolveDepsChecked(ids)
		},
		Needs: func(ids []string) map[string][]string {
			needs := map[string][]string{}
			for _, id := range ids {
				deps, _ := commands.RequiredDependencies(base, []string{id})
				for _, dep := range deps {
					needs[dep] = append(needs[dep], id)
				}
			}
			return needs
		},
		OtherPlatform: func(root string, ids, platforms []string) []string {
			m := manifest.New("")
			m.Desired.Items = ids
			m.Desired.Options.HostPlatforms = platforms
			return commands.OtherPlatformItems(withCatalog(root), m)
		},
		Installed: func(root string) (map[string]bool, error) {
			m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
			if err != nil {
				return nil, err
			}
			installed := map[string]bool{}
			for _, e := range m.Realized.Entries {
				installed[e.ID] = true
			}
			return installed, nil
		},
		Preset: func(name string) ([]string, error) {
			p, err := base.ResolvePreset(name)
			if err != nil {
				return nil, err
			}
			return p.Sources, nil
		},
		Edit: commands.EditDesired,
		Lock: vaultlock.Lock,
		Init: commands.InitVaultWithOptions,
		Sync: func(ctx context.Context, root string, updates []string, onApply apply.ProgressFunc, idx commands.IndexReport) error {
			cat, err := vaultCatalog(root)
			if err != nil {
				return err
			}
			return commands.SyncVault(ctx, root, cat, updates, onApply, idx)
		},
		Updates: func(root string) ([]commands.PlanItem, error) {
			cat, err := vaultCatalog(root)
			if err != nil {
				return nil, err
			}
			m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
			if err != nil {
				return nil, err
			}
			return commands.AvailableUpdates(cat, m), nil
		},
		Import: func(ctx context.Context, root, source string) (string, error) {
			return commands.ImportAndMaybeAdd(ctx, root, source, "", true, root)
		},
		SetPlatforms: func(ctx context.Context, root string, platforms []string, onApply apply.ProgressFunc, idx commands.IndexReport) error {
			cat, err := vaultCatalog(root)
			if err != nil {
				return err
			}
			ctx, release, err := vaultlock.Lock(ctx, root)
			if err != nil {
				return err
			}
			defer release()
			if err := commands.SetPlatforms(ctx, root, cat, platforms, onApply); err != nil {
				return err
			}
			return commands.IndexAfter(ctx, root, "Update", idx)
		},
		SetIndexStrategy: commands.SetIndexStrategy,
		SetLabel:         commands.SetVaultLabel,
		Reveal:           OpenBrowser, // open and xdg-open show a folder as readily as a page
		PickFile:         systemFilePicker(),
		Index: func(ctx context.Context, root string, idx commands.IndexReport) error {
			return commands.IndexAfter(ctx, root, "Indexing", idx)
		},
		IndexState: commands.ReadIndexState,
		IndexPlan: func(ctx context.Context, root string, settings manifest.IndexSettings, adding, removing []string) (commands.IndexPlan, error) {
			return commands.PlanIndex(ctx, root, withCatalog(root), settings, adding, removing)
		},
		Preview: func(ctx context.Context, id string) (string, error) {
			recipe, ok := base.RecipeByID(id)
			if !ok {
				return "", errNoPreview
			}
			return cachedPreview(ctx, recipe)
		},
		OpenAtlas: openAtlas,
	}, nil
}
