package commands

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

func applyIndexVault(t *testing.T, strategy string) string {
	t.Helper()
	root := t.TempDir()
	m := manifest.New("vault")
	m.Desired.Options.IndexStrategy = strategy
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), m); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestApplyAndIndexHoldsOneLockSpan(t *testing.T) {
	root := applyIndexVault(t, "keyword")
	probed := false
	withIndexer(t, func(ctx context.Context, root string) error {
		probed = true
		if _, _, err := vaultlock.Lock(context.Background(), root); !errors.Is(err, vaultlock.ErrBusy) {
			t.Errorf("index phase ran without the vault lock: %v", err)
		}
		return nil
	})
	var out bytes.Buffer
	if err := ApplyAndIndex(context.Background(), root, catalog.NewTestCatalog(t), nil, IndexReport{Out: &out}); err != nil {
		t.Fatal(err)
	}
	if !probed {
		t.Fatal("keyword indexing did not run")
	}
	if !strings.Contains(out.String(), "Apply complete") {
		t.Fatalf("output %q lacks the completion line", out.String())
	}
}

func TestApplyAndIndexSkipsNone(t *testing.T) {
	root := applyIndexVault(t, "none")
	if err := ApplyAndIndex(context.Background(), root, catalog.NewTestCatalog(t), nil, IndexReport{Out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "data", "search.db")); !os.IsNotExist(err) {
		t.Fatalf("strategy none created a search database: %v", err)
	}
}

func TestIndexAfterNamesTheOperationOnFailure(t *testing.T) {
	root := applyIndexVault(t, "keyword")
	withIndexer(t, func(context.Context, string) error {
		return errors.New("boom")
	})
	err := IndexAfter(context.Background(), root, "Update", IndexReport{Out: io.Discard})
	if err == nil || !strings.HasPrefix(err.Error(), "update completed but indexing failed") {
		t.Fatalf("got %v", err)
	}
}

func TestUpdateAndIndexHoldsOneLockSpan(t *testing.T) {
	root, cat := platformVault(t, "macos-arm64")
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	m.Desired.Options.IndexStrategy = "keyword"
	manifest.Save(filepath.Join(root, "manifest.yaml"), m)
	os.MkdirAll(filepath.Join(root, "zim"), 0o755)
	old := updateVault
	updateVault = func(context.Context, string, *catalog.Catalog, []string, bool, ...apply.ProgressFunc) error {
		return nil
	}
	t.Cleanup(func() { updateVault = old })
	probed := false
	withIndexer(t, func(ctx context.Context, root string) error {
		probed = true
		if _, _, err := vaultlock.Lock(context.Background(), root); !errors.Is(err, vaultlock.ErrBusy) {
			t.Errorf("indexing after an update ran without the vault lock: %v", err)
		}
		return nil
	})
	if err := UpdateAndIndex(context.Background(), root, cat, []string{"kiwix-serve"}, false, nil, IndexReport{}); err != nil {
		t.Fatal(err)
	}
	if !probed {
		t.Fatal("no indexing after the update")
	}
}

// withIndexer replaces the indexer that runs after an apply or update.
func withIndexer(t *testing.T, run func(ctx context.Context, root string) error) {
	t.Helper()
	old := runConfiguredIndex
	runConfiguredIndex = func(ctx context.Context, root string, _ index.Configured, _ io.Writer, _ func(index.IndexProgress), _ func(index.SemanticProgress), _ index.VideoIndexOptions) error {
		return run(ctx, root)
	}
	t.Cleanup(func() { runConfiguredIndex = old })
}
