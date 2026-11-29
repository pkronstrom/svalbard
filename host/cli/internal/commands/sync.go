package commands

import (
	"context"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// SyncVault reconciles the vault with its desired items, acquires the
// installed items updates names again, and runs the vault's configured
// indexing, all under one hold of the vault's change lock.
func SyncVault(ctx context.Context, root string, cat *catalog.Catalog, updates []string, onApply apply.ProgressFunc, idx IndexReport) error {
	ctx, release, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return err
	}
	defer release()
	var progress []apply.ProgressFunc
	if onApply != nil {
		progress = append(progress, onApply)
	}
	if err := ApplyVault(ctx, root, cat, progress...); err != nil {
		return err
	}
	if len(updates) > 0 {
		if err := updateVault(ctx, root, cat, updates, false, progress...); err != nil {
			return err
		}
	}
	return IndexAfter(ctx, root, "Synchronize", idx)
}
