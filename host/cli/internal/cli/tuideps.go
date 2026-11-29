package cli

// The TUI's wiring: the wizard's configuration and the callbacks that let
// host/tui reach the CLI's business logic without importing host/cli.

import (
	"context"
	"io"
	"path/filepath"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/volumes"
	hosttui "github.com/pkronstrom/svalbard/host/tui"
	"github.com/pkronstrom/svalbard/lib/tui"
)

func mapSemanticIndexEvent(p index.SemanticProgress, fullIndex bool) hosttui.IndexEvent {
	ev := hosttui.IndexEvent{
		Status: p.Status,
		Detail: p.Detail,
	}
	if p.File == "" {
		return ev
	}

	if fullIndex {
		ev.File = "embed: " + p.File
		if p.Detail != "" {
			ev.Detail = p.File + "  " + p.Detail
		} else {
			ev.Detail = p.File
		}
		return ev
	}

	ev.File = p.File
	if ev.Detail == "" {
		ev.Detail = p.File
	}
	return ev
}

// buildWizardConfig loads the catalog and detected volumes to prepare
// a WizardConfig for the interactive init wizard. Skipped user presets are
// reported to warn before the TUI takes over the terminal.
func buildWizardConfig(prefillPath string, warn io.Writer) (hosttui.WizardConfig, error) {
	cat, err := commands.LoadCatalog(warn)
	if err != nil {
		return hosttui.WizardConfig{}, err
	}

	// Detect volumes
	vols := volumes.Detect()
	var wizVols []hosttui.Volume
	for _, v := range vols {
		wizVols = append(wizVols, hosttui.Volume{
			Path:    v.Path,
			Name:    v.Name,
			TotalGB: v.TotalGB,
			FreeGB:  v.FreeGB,
			Network: v.Network,
		})
	}

	home := volumes.HomeSvalbardVolume()
	homeVol := hosttui.Volume{
		Path:    home.Path,
		Name:    home.Name,
		TotalGB: home.TotalGB,
		FreeGB:  home.FreeGB,
	}

	presetOpts, packGroups := wizardCatalog(cat, nil)

	return hosttui.WizardConfig{
		Volumes:     wizVols,
		HomeVolume:  homeVol,
		Presets:     presetOpts,
		Regions:     cat.Regions(),
		PackGroups:  packGroups,
		PrefillPath: prefillPath,
		FreeSpace:   volumes.FreeSpaceGB,
		ResolveDeps: func(selectedIDs map[string]bool) (map[string]bool, []string) {
			return cat.ResolveDepsChecked(selectedIDs)
		},
		Companions: cat.Companions,
		ForPlatforms: func(platforms []string) ([]hosttui.PresetOption, []hosttui.PackGroup) {
			return wizardCatalog(cat, platforms)
		},
		StorageNote: func(path string, ids, platforms []string) string {
			cluster, err := commands.ClusterSize(path)
			if err != nil {
				return ""
			}
			var note strings.Builder
			commands.WriteClusterWarning(&note, commands.EstimateSpace(cat, ids, platforms, cluster))
			return strings.TrimRight(note.String(), "\n")
		},
	}, nil
}

// wizardCatalog lists the presets and pack groups the wizard and browse
// screens offer, with sizes estimated for a vault that targets platforms.
func wizardCatalog(cat *catalog.Catalog, platforms []string) ([]hosttui.PresetOption, []hosttui.PackGroup) {
	view := commands.BuildCatalogView(cat, platforms)
	var presetOpts []hosttui.PresetOption
	for _, p := range view.Presets {
		presetOpts = append(presetOpts, hosttui.PresetOption{
			Name: p.Name, Description: p.Description, ContentGB: p.ContentGB,
			TargetSizeGB: p.TargetGB, Region: p.Region, SourceIDs: p.Items, Custom: p.Custom,
		})
	}
	var packGroups []hosttui.PackGroup
	for _, g := range view.Groups {
		group := hosttui.PackGroup{Name: g.Name}
		for _, p := range g.Packs {
			pack := hosttui.Pack{Name: p.Name, Description: p.Description}
			for _, id := range p.Items {
				item := view.Items[id]
				pack.Sources = append(pack.Sources, hosttui.PackSource{
					ID: item.ID, Type: item.Type, Strategy: item.Strategy,
					Description: item.Description, SizeGB: item.SizeGB, Notes: item.Relations,
				})
			}
			group.Packs = append(group.Packs, pack)
		}
		packGroups = append(packGroups, group)
	}
	return presetOpts, packGroups
}

// buildDashboardDeps constructs callback closures that bridge host/cli
// business logic into the TUI screens without the TUI importing host/cli.
func buildDashboardDeps(vaultFlag string, wizConfig *hosttui.WizardConfig) *hosttui.DashboardDeps {
	deps := &hosttui.DashboardDeps{}

	if wizConfig != nil {
		deps.PackGroups = wizConfig.PackGroups
		deps.Presets = wizConfig.Presets
		deps.ResolveDeps = wizConfig.ResolveDeps
		deps.Companions = wizConfig.Companions
		if wizConfig.ForPlatforms != nil {
			// Browse estimates sizes for the open vault's platforms.
			if root, err := ResolveVaultRoot(vaultFlag); err == nil {
				if m, err := manifest.Load(filepath.Join(root, "manifest.yaml")); err == nil {
					deps.Presets, deps.PackGroups = wizConfig.ForPlatforms(m.Desired.Options.HostPlatforms)
				}
			}
		}
	}

	deps.RebuildForVault = func(vaultPath string) *hosttui.DashboardDeps {
		return buildDashboardDeps(vaultPath, wizConfig)
	}

	deps.LoadStatus = func() (hosttui.VaultStatus, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return hosttui.VaultStatus{}, err
		}
		cat, catErr := commands.LoadVaultCatalog(io.Discard, root)
		if catErr != nil {
			cat = nil
		}
		s, err := commands.SummarizeVault(root, cat)
		if err != nil {
			return hosttui.VaultStatus{}, err
		}
		return hosttui.VaultStatus{
			VaultPath: s.Root, VaultName: s.Name, PresetName: s.Preset,
			DesiredCount: s.Desired, RealizedCount: s.Realized, PendingCount: s.Pending,
			UpdateCount: s.Updates, WithdrawnCount: s.Withdrawn,
			DiskUsedGB: s.UsedGB, DiskFreeGB: s.FreeGB, LastApplied: s.LastApplied,
		}, nil
	}

	deps.LoadUpdates = func() (hosttui.PlanSummary, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return hosttui.PlanSummary{}, err
		}
		m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
		if err != nil {
			return hosttui.PlanSummary{}, err
		}
		cat, err := commands.LoadVaultCatalog(io.Discard, root)
		if err != nil {
			return hosttui.PlanSummary{}, err
		}
		var summary hosttui.PlanSummary
		for _, it := range commands.AvailableUpdates(cat, m) {
			summary.ToDownload = append(summary.ToDownload, hosttui.PlanItem{
				ID: it.ID, Action: it.Action, Type: it.Type, SizeGB: it.SizeGB, Description: it.Description,
			})
			summary.DownloadGB += it.SizeGB
		}
		summary.FreeGB = volumes.FreeSpaceGB(root)
		return summary, nil
	}

	deps.RunUpdate = func(ctx context.Context, ids []string, replace bool, onProgress func(hosttui.ApplyEvent)) error {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return err
		}
		cat, err := commands.LoadVaultCatalog(io.Discard, root)
		if err != nil {
			return err
		}
		return commands.UpdateVault(ctx, root, cat, ids, replace, func(ev apply.ProgressEvent) {
			onProgress(hosttui.ApplyEvent{
				ID: ev.ID, Procedure: ev.Procedure, State: ev.State,
				Status: ev.Status, Step: ev.Step, Message: ev.Message,
				Downloaded: ev.Downloaded, Total: ev.Total, Error: ev.Error,
			})
		})
	}

	deps.LoadDesiredItems = func() ([]string, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return nil, err
		}
		mPath := filepath.Join(root, "manifest.yaml")
		m, err := manifest.Load(mPath)
		if err != nil {
			return nil, err
		}
		return m.Desired.Items, nil
	}

	deps.LoadPlan = func() (hosttui.PlanSummary, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return hosttui.PlanSummary{}, err
		}
		mPath := filepath.Join(root, "manifest.yaml")
		m, err := manifest.Load(mPath)
		if err != nil {
			return hosttui.PlanSummary{}, err
		}
		cat, err := commands.LoadVaultCatalog(io.Discard, root)
		if err != nil {
			return hosttui.PlanSummary{}, err
		}
		detail := commands.DescribePlan(cat, m)
		planItems := func(items []commands.PlanItem) []hosttui.PlanItem {
			var mapped []hosttui.PlanItem
			for _, it := range items {
				mapped = append(mapped, hosttui.PlanItem{
					ID: it.ID, Action: it.Action, Type: it.Type, SizeGB: it.SizeGB,
					Description: it.Description, Network: it.Network,
					BuildDownloadGB: it.BuildDownloadGB, BuildWorkGB: it.BuildWorkGB,
					Requires: it.Requires,
				})
			}
			return mapped
		}
		summary := hosttui.PlanSummary{
			ToDownload: planItems(detail.Download), ToRemove: planItems(detail.Remove),
			DownloadGB: detail.DownloadGB, RemoveGB: detail.RemoveGB,
			BuildDownloadGB: detail.BuildDownloadGB, BuildWorkGB: detail.BuildWorkGB,
			ToolsRequired: detail.ToolsRequired,
		}
		summary.FreeGB = volumes.FreeSpaceGB(root)
		summary.FreeAfterGB = summary.FreeGB - detail.DownloadGB + detail.RemoveGB
		return summary, nil
	}

	deps.SaveDesiredItems = func(ids []string) error {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return err
		}
		_, err = commands.EditDesired(context.Background(), root, func(m *manifest.Manifest) error {
			m.Desired.Items = ids
			return nil
		})
		return err
	}

	deps.InitVault = func(path string, items []string, presetName, region string, platforms []string) error {
		return commands.InitVaultWithOptions(context.Background(), path, items, presetName, region, platforms)
	}

	deps.RunApply = func(ctx context.Context, onProgress func(hosttui.ApplyEvent)) error {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return err
		}
		cat, err := commands.LoadVaultCatalog(io.Discard, root)
		if err != nil {
			return err
		}
		progress := apply.ProgressFunc(func(ev apply.ProgressEvent) {
			onProgress(hosttui.ApplyEvent{
				ID: ev.ID, Procedure: ev.Procedure, State: ev.State,
				Status: ev.Status, Step: ev.Step, Message: ev.Message,
				Downloaded: ev.Downloaded, Total: ev.Total, Error: ev.Error,
			})
		})
		return commands.ApplyVault(ctx, root, cat, progress)
	}

	deps.RunImport = func(ctx context.Context, source string) (hosttui.ImportResult, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return hosttui.ImportResult{}, err
		}
		abs, err := filepath.Abs(source)
		if err != nil {
			return hosttui.ImportResult{}, err
		}
		id, err := commands.ImportAndMaybeAdd(ctx, root, abs, "", true, root)
		if err != nil {
			return hosttui.ImportResult{}, err
		}
		return hosttui.ImportResult{ID: id}, nil
	}

	deps.LoadIndexStatus = func() (hosttui.IndexStatus, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return hosttui.IndexStatus{}, err
		}
		s, err := commands.ReadIndexState(root)
		if err != nil {
			return hosttui.IndexStatus{}, err
		}
		return hosttui.IndexStatus{
			KeywordEnabled: s.Keyword, KeywordSources: s.Sources, KeywordArticles: s.Articles,
			KeywordLastBuilt: s.LastBuilt, SemanticEnabled: s.Semantic, SemanticStatus: s.SemanticNote,
			EmbeddingModel: s.Model, EmbeddingDims: s.Dims,
		}, nil
	}

	deps.RunIndex = func(ctx context.Context, indexType string, onProgress func(hosttui.IndexEvent)) error {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return err
		}

		statusMap := map[string]string{
			"extracting": tui.StatusIndexing,
			"embedding":  tui.StatusIndexing,
			"skip":       tui.StatusSkip,
			"done":       tui.StatusDone,
			"failed":     tui.StatusFailed,
			"starting":   tui.StatusIndexing,
			"queued":     tui.StatusQueued,
		}
		mapStatus := func(s string) string {
			if v, ok := statusMap[s]; ok {
				return v
			}
			return tui.StatusIndexing
		}

		keywordCb := func(p index.IndexProgress) {
			onProgress(hosttui.IndexEvent{
				File:   p.File,
				Status: mapStatus(p.Status),
				Detail: p.Detail,
			})
		}
		semanticCb := func(p index.SemanticProgress) {
			ev := mapSemanticIndexEvent(p, false)
			ev.Status = mapStatus(p.Status)
			onProgress(ev)
		}

		if indexType == "configured" {
			return runConfiguredIndex(ctx, root, onProgress)
		}

		if indexType == "full" {
			fullSemanticCb := func(p index.SemanticProgress) {
				ev := mapSemanticIndexEvent(p, true)
				ev.Status = mapStatus(p.Status)
				onProgress(ev)
			}
			return index.RunConfiguredIndex(ctx, root, "full", io.Discard, keywordCb, fullSemanticCb)
		}

		if indexType == "semantic" {
			return index.IndexSemantic(ctx, root, false, io.Discard, semanticCb)
		}

		return index.IndexVaultContext(ctx, root, false, io.Discard, keywordCb)
	}

	deps.RunConfiguredIndex = runConfiguredIndex

	deps.LoadIndexSettings = func() (hosttui.IndexSettings, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return hosttui.IndexSettings{}, err
		}
		m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
		if err != nil {
			return hosttui.IndexSettings{}, err
		}
		return hosttui.IndexSettings(m.Desired.Options.IndexSettings()), nil
	}

	deps.LoadIndexPlan = func(settings hosttui.IndexSettings) (hosttui.IndexPlan, error) {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return hosttui.IndexPlan{}, err
		}
		// Without the catalog the plan only lacks the model choices.
		cat, catErr := commands.LoadVaultCatalog(io.Discard, root)
		if catErr != nil {
			cat = nil
		}
		p, err := commands.PlanIndex(context.Background(), root, cat, manifest.IndexSettings(settings), nil, nil)
		if err != nil {
			return hosttui.IndexPlan{}, err
		}
		return tuiIndexPlan(p), nil
	}

	deps.SaveIndexSettings = func(settings hosttui.IndexSettings) error {
		root, err := ResolveVaultRoot(vaultFlag)
		if err != nil {
			return err
		}
		return commands.SetIndexSettings(context.Background(), root, manifest.IndexSettings(settings))
	}

	deps.ShouldIndex = func(vaultPath string) bool {
		m, err := manifest.Load(filepath.Join(vaultPath, "manifest.yaml"))
		// Let the configured runner report load errors in the progress screen.
		return err != nil || !m.Desired.Options.KeywordOff()
	}
	return deps
}

// runConfiguredIndex runs the indexing the vault's manifest asks for.
func runConfiguredIndex(ctx context.Context, vaultPath string, onProgress func(hosttui.IndexEvent)) error {
	m, err := manifest.Load(filepath.Join(vaultPath, "manifest.yaml"))
	if err != nil {
		return err
	}
	statusMap := map[string]string{"extracting": tui.StatusIndexing, "embedding": tui.StatusIndexing, "skip": tui.StatusSkip, "done": tui.StatusDone, "failed": tui.StatusFailed, "starting": tui.StatusIndexing, "queued": tui.StatusQueued}
	mapStatus := func(status string) string {
		if mapped, ok := statusMap[status]; ok {
			return mapped
		}
		return tui.StatusIndexing
	}
	return index.RunConfigured(ctx, vaultPath, index.ConfiguredFrom(m), io.Discard,
		func(p index.IndexProgress) {
			onProgress(hosttui.IndexEvent{File: p.File, Status: mapStatus(p.Status), Detail: p.Detail})
		},
		func(p index.SemanticProgress) {
			ev := mapSemanticIndexEvent(p, true)
			ev.Status = mapStatus(p.Status)
			onProgress(ev)
		},
		index.VideoIndexOptions{},
	)
}

// tuiIndexPlan mirrors an IndexPlan for the TUI, with its durations written
// out.
func tuiIndexPlan(p commands.IndexPlan) hosttui.IndexPlan {
	out := hosttui.IndexPlan{
		KeywordOff: p.Keyword.Off, KeywordSources: p.Keyword.Sources, KeywordArticles: p.Keyword.Articles,
		Meaning: hosttui.IndexMeaningPlan{
			Model: p.Meaning.Model, ModelOnVault: p.Meaning.ModelOnVault, ModelGB: p.Meaning.ModelGB,
			Rebuild: p.Meaning.Rebuild, State: p.Meaning.State,
			Passages: p.Meaning.Passages, Embedded: p.Meaning.Embedded, Pending: p.Meaning.Pending,
			Duration: commands.Duration(p.Meaning.Seconds, p.Meaning.Measured),
		},
		Speech: hosttui.IndexSpeechPlan{
			Blocked: p.Speech.Blocked, Videos: p.Speech.Videos, Transcribed: p.Speech.Transcribed, Pending: p.Speech.Pending,
			Duration: commands.Duration(p.Speech.Seconds, p.Speech.Measured),
		},
	}
	for _, a := range p.Archives {
		ta := hosttui.IndexArchive{
			Item: a.Item, Label: a.Label, Passages: a.Passages, Pending: a.Pending,
			Videos: a.Videos, Transcribed: a.Transcribed,
		}
		if a.Seconds > 0 {
			// An archive's time mixes embedding and speech; the embedding
			// rate's measure stands for both, as the CLI's plan does.
			ta.Duration = commands.Duration(a.Seconds, p.Meaning.Measured)
		}
		for _, s := range a.Sources {
			ta.Selectors = append(ta.Selectors, s.Selector)
		}
		out.Archives = append(out.Archives, ta)
	}
	return out
}
