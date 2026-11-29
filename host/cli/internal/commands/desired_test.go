package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

func desiredVault(t *testing.T, items ...string) string {
	t.Helper()
	root := t.TempDir()
	m := manifest.New("vault")
	m.Desired.Items = items
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), m); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestEditDesiredSavesUnderLock(t *testing.T) {
	root := desiredVault(t, "a")
	saved, err := EditDesired(context.Background(), root, func(m *manifest.Manifest) error {
		if _, _, err := vaultlock.Lock(context.Background(), root); !errors.Is(err, vaultlock.ErrBusy) {
			t.Errorf("edit ran without the vault lock: %v", err)
		}
		m.Desired.Items = append(m.Desired.Items, "b")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reloaded.Desired.Items, []string{"a", "b"}) || !slices.Equal(saved.Desired.Items, reloaded.Desired.Items) {
		t.Fatalf("saved %v, on disk %v", saved.Desired.Items, reloaded.Desired.Items)
	}
}

func TestEditDesiredBusy(t *testing.T) {
	root := desiredVault(t, "a")
	_, release, err := vaultlock.Lock(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = EditDesired(context.Background(), root, func(m *manifest.Manifest) error {
		t.Error("edit ran while another holder had the lock")
		return nil
	})
	if !errors.Is(err, vaultlock.ErrBusy) {
		t.Fatalf("got %v, want vaultlock.ErrBusy", err)
	}
}

func TestEditDesiredNoChange(t *testing.T) {
	root := desiredVault(t, "a")
	path := filepath.Join(root, "manifest.yaml")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	loaded, err := EditDesired(context.Background(), root, func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "ignored")
		return ErrNoChange
	})
	if !errors.Is(err, ErrNoChange) {
		t.Fatalf("got %v, want ErrNoChange", err)
	}
	if !slices.Equal(loaded.Desired.Items, []string{"a"}) {
		t.Fatalf("returned %v, want the manifest as loaded", loaded.Desired.Items)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(old) {
		t.Fatal("manifest was written despite ErrNoChange")
	}
}
