package commands

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// IndexStrategies are the values a vault's index strategy may take.
var IndexStrategies = []string{"keyword", "semantic", "full", "none"}

// SetVaultLabel names the vault for people, under its change lock. An empty
// label clears it, and the vault is shown by its name again.
func SetVaultLabel(ctx context.Context, root, label string) error {
	ctx, release, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return err
	}
	defer release()
	path := filepath.Join(root, "manifest.yaml")
	m, err := manifest.Load(path)
	if err != nil {
		return err
	}
	m.Vault.Label = strings.TrimSpace(label)
	return manifest.Save(path, m)
}

// SetIndexStrategy saves how the vault is indexed after each apply.
func SetIndexStrategy(ctx context.Context, root, strategy string) error {
	if !slices.Contains(IndexStrategies, strategy) {
		return fmt.Errorf("unknown index strategy %q; choose one of %v", strategy, IndexStrategies)
	}
	_, err := EditDesired(ctx, root, func(m *manifest.Manifest) error {
		m.Desired.Options.IndexStrategy = strategy
		return nil
	})
	return err
}
