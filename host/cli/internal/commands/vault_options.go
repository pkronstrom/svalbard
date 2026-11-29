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

// SetIndexSettings saves which opt-in indexing runs after each change. The
// older index_strategy keeps only its keyword switch, which the drive reads.
func SetIndexSettings(ctx context.Context, root string, settings manifest.IndexSettings) error {
	settings = CleanIndexSettings(settings)
	_, err := EditDesired(ctx, root, func(m *manifest.Manifest) error {
		ApplyIndexSettings(&m.Desired.Options, settings)
		return nil
	})
	return err
}

// ApplyIndexSettings writes settings into a vault's options.
func ApplyIndexSettings(o *manifest.DesiredOptions, settings manifest.IndexSettings) {
	settings = CleanIndexSettings(settings)
	o.Index = &settings
	if s := strings.ToLower(strings.TrimSpace(o.IndexStrategy)); s == "semantic" || s == "full" {
		o.IndexStrategy = "keyword"
	}
}

// CleanIndexSettings sorts and deduplicates the exclusions and drops the
// default model's name, so equal choices compare and save equal.
func CleanIndexSettings(s manifest.IndexSettings) manifest.IndexSettings {
	clean := func(list []string) []string {
		var out []string
		for _, v := range list {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	s.Exclude, s.SpeechExclude = clean(s.Exclude), clean(s.SpeechExclude)
	if s.Model == DefaultEmbeddingModel {
		s.Model = ""
	}
	return s
}
