package commands

import (
	"context"
	"errors"
	"slices"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
	"github.com/pkronstrom/svalbard/host/cli/internal/volumes"
)

// DraftPlan is what saving a selection would make apply do.
type DraftPlan struct {
	Detail    PlanDetail
	Documents []DocumentPlan
	FreeGB    float64
}

// DescribeDraft plans m as if its desired items and platforms were items and
// platforms, without writing anything. For a new vault, root is the target
// path and m a fresh manifest; free space is measured at root or its nearest
// existing parent.
func DescribeDraft(root string, cat *catalog.Catalog, m manifest.Manifest, items, platforms []string) DraftPlan {
	m.Desired.Items = slices.Clone(items)
	m.Desired.Options.HostPlatforms = slices.Clone(platforms)
	_, documents := BuildPlan(m, cat)
	return DraftPlan{
		Detail:    DescribeVaultPlan(root, cat, m),
		Documents: documents,
		FreeGB:    volumes.FreeSpaceGB(root),
	}
}

// PlatformUpdates lists the installed items whose payload depends on the
// platform, which must be acquired again when the vault's platforms change
// to platforms. The manifest does not record which platforms an entry was
// installed for, so any change of the platform set includes them all.
func PlatformUpdates(cat *catalog.Catalog, m manifest.Manifest, platforms []string) []string {
	current := slices.Sorted(slices.Values(vaultPlatforms(m)))
	next := slices.Sorted(slices.Values(platforms))
	if slices.Equal(current, next) {
		return nil
	}
	installed := realizedByID(m)
	var ids []string
	for _, id := range m.Desired.Items {
		recipe, ok := cat.RecipeByID(id)
		if !ok || !recipe.PerPlatform() || len(installed[id]) == 0 {
			continue
		}
		// An item with nothing for any of the new platforms cannot be
		// acquired again; apply skips it as made for other platforms.
		if len(recipe.Platforms) > 0 && !slices.ContainsFunc(platforms, recipe.SupportsPlatform) {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// updateVault is UpdateVault, replaceable in tests.
var updateVault = UpdateVault

// SetPlatforms saves the vault's target platforms and acquires again every
// installed item whose payload depends on them, under one change lock. When
// a platform is dropped, the installed copies are replaced so that its
// payloads go.
func SetPlatforms(ctx context.Context, root string, cat *catalog.Catalog, platforms []string, onProgress apply.ProgressFunc) error {
	ctx, release, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return err
	}
	defer release()
	var ids, previous []string
	replace := false
	if _, err := EditDesired(ctx, root, func(m *manifest.Manifest) error {
		ids = PlatformUpdates(cat, *m, platforms)
		previous = slices.Clone(m.Desired.Options.HostPlatforms)
		for _, p := range vaultPlatforms(*m) {
			replace = replace || !slices.Contains(platforms, p)
		}
		m.Desired.Options.HostPlatforms = slices.Clone(platforms)
		return nil
	}); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	var progress []apply.ProgressFunc
	if onProgress != nil {
		progress = append(progress, onProgress)
	}
	if err := updateVault(ctx, root, cat, ids, replace, progress...); err != nil {
		// Put the previous platforms back, so the change is still pending
		// and running it again acquires the items once more.
		if _, restoreErr := EditDesired(ctx, root, func(m *manifest.Manifest) error {
			m.Desired.Options.HostPlatforms = previous
			return nil
		}); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return err
	}
	return nil
}
