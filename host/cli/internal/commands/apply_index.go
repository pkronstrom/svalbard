package commands

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// IndexReport says where the indexing that follows a change reports: text
// to Out, and progress to the callbacks, any of which may be nil.
type IndexReport struct {
	Out      io.Writer
	Keyword  func(index.IndexProgress)
	Semantic func(index.SemanticProgress)
	Videos   index.VideoIndexOptions
}

// ApplyAndIndex reconciles the vault and then runs its configured indexing,
// holding the vault's change lock across both.
func ApplyAndIndex(ctx context.Context, root string, cat *catalog.Catalog, onApply apply.ProgressFunc, idx IndexReport) error {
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
	return IndexAfter(ctx, root, "Apply", idx)
}

// UpdateAndIndex acquires the installed items ids again and then runs the
// vault's configured indexing, holding the vault's change lock across both.
func UpdateAndIndex(ctx context.Context, root string, cat *catalog.Catalog, ids []string, replace bool, onApply apply.ProgressFunc, idx IndexReport) error {
	ctx, release, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return err
	}
	defer release()
	var progress []apply.ProgressFunc
	if onApply != nil {
		progress = append(progress, onApply)
	}
	if err := updateVault(ctx, root, cat, ids, replace, progress...); err != nil {
		return err
	}
	return IndexAfter(ctx, root, "Update", idx)
}

// runConfiguredIndex is the indexer; tests replace it.
var runConfiguredIndex = index.RunConfiguredIndexWithVideos

// IndexAfter runs the vault's configured indexing after a completed apply or
// update, named by what, and reports the whole operation done.
func IndexAfter(ctx context.Context, root, what string, idx IndexReport) error {
	out := idx.Out
	if out == nil {
		out = io.Discard
	}
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		return fmt.Errorf("loading applied manifest: %w", err)
	}
	if err := runConfiguredIndex(ctx, root, m.Desired.Options.IndexStrategy, out, idx.Keyword, idx.Semantic, idx.Videos); err != nil {
		return fmt.Errorf("%s completed but indexing failed: %w", strings.ToLower(what), err)
	}
	fmt.Fprintln(out, what+" complete")
	return nil
}
