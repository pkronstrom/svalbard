package commands

import (
	"context"
	"fmt"
	"slices"

	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

// IndexStrategies are the values a vault's index strategy may take.
var IndexStrategies = []string{"keyword", "semantic", "full", "none"}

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
