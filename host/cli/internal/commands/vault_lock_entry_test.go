package commands

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// TestEntryPointsHonourVaultLock calls each command that changes a vault
// while another holder has its change lock, then again with that holder's
// context, which may proceed.
func TestEntryPointsHonourVaultLock(t *testing.T) {
	cat := catalog.NewTestCatalog(t)
	source := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(source, []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		run  func(ctx context.Context, root string) error
	}{
		{"apply", func(ctx context.Context, root string) error { return ApplyVault(ctx, root, cat) }},
		{"update", func(ctx context.Context, root string) error {
			return UpdateVault(ctx, root, cat, []string{"missing"}, false)
		}},
		{"mark current", func(ctx context.Context, root string) error {
			_, _, err := MarkCurrent(ctx, root, cat, nil)
			return err
		}},
		{"import", func(ctx context.Context, root string) error {
			_, err := ImportAndMaybeAdd(ctx, root, source, "", true, root)
			return err
		}},
		{"zim", func(ctx context.Context, root string) error {
			_, err := BuildZim(ctx, root, "https://example.invalid/", ZimOptions{Name: "example"}, nil)
			return err
		}},
		{"keyword index", func(ctx context.Context, root string) error {
			return index.IndexVaultContext(ctx, root, false, io.Discard, nil)
		}},
		{"semantic index", func(ctx context.Context, root string) error {
			return index.IndexSemanticSelected(ctx, root, false, io.Discard, nil, nil, "")
		}},
		{"configured index", func(ctx context.Context, root string) error {
			return index.RunConfiguredIndex(ctx, root, "keyword", io.Discard, nil, nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := manifest.Save(filepath.Join(root, "manifest.yaml"), manifest.New("vault")); err != nil {
				t.Fatal(err)
			}
			holder, release, err := vaultlock.Lock(context.Background(), root)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			if err := tc.run(context.Background(), root); !errors.Is(err, vaultlock.ErrBusy) {
				t.Fatalf("while locked elsewhere: got %v, want vaultlock.ErrBusy", err)
			}
			ctx, cancel := context.WithCancel(holder)
			cancel() // the holder may proceed; stop long work before it starts
			if err := tc.run(ctx, root); errors.Is(err, vaultlock.ErrBusy) {
				t.Fatalf("with the holder's context: %v", err)
			}
		})
	}
}

func TestInitHonoursVaultLock(t *testing.T) {
	path := t.TempDir()
	_, release, err := vaultlock.Lock(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	err = InitVaultWithOptions(context.Background(), path, []string{"a"}, "", "", nil)
	if !errors.Is(err, vaultlock.ErrBusy) {
		t.Fatalf("init while locked: got %v, want vaultlock.ErrBusy", err)
	}
	if _, statErr := os.Stat(filepath.Join(path, "manifest.yaml")); !os.IsNotExist(statErr) {
		t.Fatal("init wrote a manifest while the vault was locked")
	}
}
