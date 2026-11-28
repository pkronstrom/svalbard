package commands

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/apply"
	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

func syncVault(t *testing.T) (string, *catalog.Catalog) {
	t.Helper()
	root, cat := platformVault(t, "macos-arm64")
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	m.Desired.Options.IndexStrategy = "keyword"
	manifest.Save(filepath.Join(root, "manifest.yaml"), m)
	os.MkdirAll(filepath.Join(root, "zim"), 0o755)
	return root, cat
}

func TestSyncVaultHoldsOneLockSpan(t *testing.T) {
	root, cat := syncVault(t)
	var updated []string
	old := updateVault
	updateVault = func(ctx context.Context, root string, _ *catalog.Catalog, ids []string, _ bool, _ ...apply.ProgressFunc) error {
		if _, _, err := LockVault(context.Background(), root); !errors.Is(err, ErrVaultBusy) {
			t.Errorf("update ran without the vault lock: %v", err)
		}
		updated = ids
		return nil
	}
	t.Cleanup(func() { updateVault = old })
	indexed := false
	withConfiguredIndexSeams(t, func(ctx context.Context, root string, _ bool, _ io.Writer, _ func(IndexProgress)) error {
		indexed = true
		if _, _, err := LockVault(context.Background(), root); !errors.Is(err, ErrVaultBusy) {
			t.Errorf("indexing ran without the vault lock: %v", err)
		}
		return nil
	}, nil)
	if err := SyncVault(context.Background(), root, cat, []string{"kiwix-serve"}, nil, IndexReport{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(updated, []string{"kiwix-serve"}) || !indexed {
		t.Fatalf("updated %v indexed %v", updated, indexed)
	}
}

func TestSyncVaultSkipsUpdateWithoutIds(t *testing.T) {
	root, cat := syncVault(t)
	old := updateVault
	updateVault = func(context.Context, string, *catalog.Catalog, []string, bool, ...apply.ProgressFunc) error {
		t.Error("update ran with nothing staged")
		return nil
	}
	t.Cleanup(func() { updateVault = old })
	withConfiguredIndexSeams(t, func(context.Context, string, bool, io.Writer, func(IndexProgress)) error { return nil }, nil)
	if err := SyncVault(context.Background(), root, cat, nil, nil, IndexReport{}); err != nil {
		t.Fatal(err)
	}
}
