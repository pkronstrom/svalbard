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

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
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
	withConfiguredIndexSeams(t, func(ctx context.Context, root string, _ bool, _ io.Writer, _ func(IndexProgress)) error {
		probed = true
		if _, _, err := LockVault(context.Background(), root); !errors.Is(err, ErrVaultBusy) {
			t.Errorf("index phase ran without the vault lock: %v", err)
		}
		return nil
	}, nil)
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
	withConfiguredIndexSeams(t, func(context.Context, string, bool, io.Writer, func(IndexProgress)) error {
		return errors.New("boom")
	}, nil)
	err := IndexAfter(context.Background(), root, "Update", IndexReport{Out: io.Discard})
	if err == nil || !strings.HasPrefix(err.Error(), "update completed but indexing failed") {
		t.Fatalf("got %v", err)
	}
}
