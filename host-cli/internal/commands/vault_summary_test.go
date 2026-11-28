package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

func summaryVault(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	m := manifest.New("field-kit")
	m.Desired.Presets = []string{"default-32", "extra"}
	m.Desired.Items = []string{"ifixit", "wikipedia-en-nopic", "gone-item"}
	m.Desired.Options.HostPlatforms = []string{"macos-arm64"}
	m.Desired.Options.IndexStrategy = "semantic"
	m.Realized.AppliedAt = "2026-11-28T10:00:00Z"
	m.Realized.Entries = []manifest.RealizedEntry{
		{ID: "ifixit", RelativePath: "zim/ifixit.zim", SizeBytes: 2 << 30},
		{ID: "gone-item", RelativePath: "zim/gone.zim", SizeBytes: 1 << 30},
	}
	if err := manifest.Save(filepath.Join(root, "manifest.yaml"), m); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSummarizeVaultRawFigures(t *testing.T) {
	root := summaryVault(t)
	s, err := SummarizeVault(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Root != root || s.Name != "field-kit" || s.Preset != "default-32" {
		t.Fatalf("identity: %+v", s)
	}
	if s.Desired != 3 || s.Realized != 2 || s.Pending != 1 {
		t.Fatalf("counts: desired %d realized %d pending %d", s.Desired, s.Realized, s.Pending)
	}
	if s.UsedGB != 3 || s.LastApplied != "2026-11-28T10:00:00Z" {
		t.Fatalf("usage: %v GB, applied %q", s.UsedGB, s.LastApplied)
	}
	if !slices.Equal(s.Platforms, []string{"macos-arm64"}) || s.IndexStrategy != "semantic" {
		t.Fatalf("options: %v %q", s.Platforms, s.IndexStrategy)
	}
}

func TestSummarizeVaultCatalogCounts(t *testing.T) {
	root := summaryVault(t)
	cat := catalog.NewTestCatalog(t)
	s, err := SummarizeVault(root, cat)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	report := BuildStatus(cat, m)
	if s.Withdrawn != len(report.Withdrawn) || s.Withdrawn == 0 {
		t.Fatalf("withdrawn %d, report %v", s.Withdrawn, report.Withdrawn)
	}
	if s.Pending != report.Pending {
		t.Fatalf("pending %d, report %d", s.Pending, report.Pending)
	}
	if want := 3 - len(report.OtherPlatform) - len(report.Unavailable); s.Desired != want {
		t.Fatalf("desired %d, want %d without items that cannot install here", s.Desired, want)
	}
}

func TestReadIndexStateNoDB(t *testing.T) {
	s, err := ReadIndexState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.Keyword || s.Semantic || s.SemanticNote != "model not installed" {
		t.Fatalf("%+v", s)
	}
}

func TestReadIndexStateWithModel(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "models", "embed")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "embed.gguf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ReadIndexState(root)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Semantic || s.SemanticNote != "" {
		t.Fatalf("%+v", s)
	}
}
