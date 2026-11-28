package commands

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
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
