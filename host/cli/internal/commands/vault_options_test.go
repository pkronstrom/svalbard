package commands

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

func TestSetIndexStrategySaves(t *testing.T) {
	root := desiredVault(t)
	if err := SetIndexStrategy(context.Background(), root, "semantic"); err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if m.Desired.Options.IndexStrategy != "semantic" {
		t.Fatalf("saved %q", m.Desired.Options.IndexStrategy)
	}
}

func TestSetIndexStrategyRejectsUnknown(t *testing.T) {
	root := desiredVault(t)
	if err := SetIndexStrategy(context.Background(), root, "fuzzy"); err == nil {
		t.Fatal("unknown strategy accepted")
	}
}

func TestSetVaultLabelNamesTheVault(t *testing.T) {
	root := t.TempDir()
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), manifest.New("svalbard")); err != nil {
		t.Fatal(err)
	}
	if err := SetVaultLabel(context.Background(), root, "  Field kit  "); err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if m.Vault.Label != "Field kit" || m.Vault.Name != "svalbard" {
		t.Fatalf("vault %+v, want the label set and the name kept", m.Vault)
	}
	sum, _ := SummarizeVault(root, nil)
	if sum.Label != "Field kit" {
		t.Fatalf("summary label %q", sum.Label)
	}
	if err := SetVaultLabel(context.Background(), root, ""); err != nil {
		t.Fatal(err)
	}
	m, _ = manifest.Load(filepath.Join(root, "manifest.yaml"))
	if m.Vault.Label != "" {
		t.Fatalf("an empty label kept %q", m.Vault.Label)
	}
}

func TestSetIndexSettingsKeepsTheKeywordSwitchForTheDrive(t *testing.T) {
	root := desiredVault(t)
	if err := SetIndexStrategy(context.Background(), root, "full"); err != nil {
		t.Fatal(err)
	}
	if err := SetIndexSettings(context.Background(), root, manifest.IndexSettings{Meaning: true, Model: DefaultEmbeddingModel, Exclude: []string{"b", "a", "a", " "}}); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Desired.Options.IndexStrategy != "keyword" {
		t.Fatalf("index_strategy = %q, want keyword", m.Desired.Options.IndexStrategy)
	}
	got := m.Desired.Options.IndexSettings()
	if !got.Meaning || got.Model != "" || strings.Join(got.Exclude, ",") != "a,b" {
		t.Fatalf("saved settings = %+v", got)
	}
}
