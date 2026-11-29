package commands

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// ApplyVault loads the manifest, builds a reconciliation plan, executes it,
// and saves the updated manifest back to disk.
func ApplyVault(ctx context.Context, root string, cat *catalog.Catalog, onProgress ...apply.ProgressFunc) error {
	slog.Info("apply vault", "root", root)
	ctx, release, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return err
	}
	defer release()
	mPath := filepath.Join(root, "manifest.yaml")

	m, err := manifest.Load(mPath)
	if err != nil {
		return err
	}

	plan, _ := BuildPlan(m, cat)
	slog.Debug("manifest loaded", "desired", len(m.Desired.Items), "realized", len(m.Realized.Entries))

	return runPlan(ctx, root, &m, plan, cat, onProgress...)
}
