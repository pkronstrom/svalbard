package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

func TestDescribeDraftDoesNotTouchDisk(t *testing.T) {
	root := desiredVault(t, "ifixit")
	path := filepath.Join(root, "manifest.yaml")
	before, _ := os.ReadFile(path)
	m, _ := manifest.Load(path)
	d := DescribeDraft(root, catalog.NewTestCatalog(t), m, []string{"ifixit", "wikipedia-en-nopic"}, nil)
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("describing a draft changed the manifest")
	}
	if len(d.Detail.Download) != 2 {
		t.Fatalf("download %v, want both items", d.Detail.Download)
	}
}

func TestDescribeDraftNewVault(t *testing.T) {
	target := filepath.Join(t.TempDir(), "not-yet")
	d := DescribeDraft(target, catalog.NewTestCatalog(t), manifest.New("not-yet"), []string{"ifixit"}, []string{"macos-arm64"})
	if len(d.Detail.Download) != 1 || d.Detail.Download[0].ID != "ifixit" {
		t.Fatalf("download %v", d.Detail.Download)
	}
	if d.FreeGB <= 0 {
		t.Fatalf("free space %v, want the target's nearest existing parent measured", d.FreeGB)
	}
}

func TestDraftMatchesSavedPlan(t *testing.T) {
	root := desiredVault(t, "ifixit")
	cat := catalog.NewTestCatalog(t)
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	items := []string{"wikipedia-en-nopic"}
	draft := DescribeDraft(root, cat, m, items, nil)
	saved, err := EditDesired(context.Background(), root, func(m *manifest.Manifest) error {
		m.Desired.Items = items
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := DescribeVaultPlan(root, cat, saved); !reflect.DeepEqual(draft.Detail, want) {
		t.Fatalf("draft plan %+v\nsaved plan %+v", draft.Detail, want)
	}
}

func platformVault(t *testing.T, platforms ...string) (string, *catalog.Catalog) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cat, err := catalog.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	root := desiredVault(t)
	_, err = EditDesired(context.Background(), root, func(m *manifest.Manifest) error {
		m.Desired.Items = []string{"kiwix-serve", "wikiciv"}
		m.Desired.Options.HostPlatforms = platforms
		m.Realized.Entries = []manifest.RealizedEntry{
			{ID: "kiwix-serve", RelativePath: "bin/kiwix-serve"},
			{ID: "wikiciv", RelativePath: "zim/wikiciv.zim"},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return root, cat
}

func TestPlatformUpdatesFindsPerPlatformRecipe(t *testing.T) {
	root, cat := platformVault(t, "macos-arm64")
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if got := PlatformUpdates(cat, m, []string{"macos-arm64", "linux-x86_64"}); !slices.Equal(got, []string{"kiwix-serve"}) {
		t.Fatalf("adding Linux: got %v, want [kiwix-serve]", got)
	}
	if got := PlatformUpdates(cat, m, []string{"macos-arm64"}); len(got) != 0 {
		t.Fatalf("same platforms: got %v, want none", got)
	}
}

func TestSetPlatformsRemovalReplaces(t *testing.T) {
	root, cat := platformVault(t, "macos-arm64", "linux-x86_64")
	var gotIDs []string
	var gotReplace bool
	old := updateVault
	updateVault = func(ctx context.Context, root string, cat *catalog.Catalog, ids []string, replace bool, _ ...apply.ProgressFunc) error {
		gotIDs, gotReplace = ids, replace
		if _, _, err := vaultlock.Lock(context.Background(), root); err == nil {
			t.Error("update ran outside the platform change's lock span")
		}
		return nil
	}
	t.Cleanup(func() { updateVault = old })
	if err := SetPlatforms(context.Background(), root, cat, []string{"macos-arm64"}, nil); err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if !slices.Equal(m.Desired.Options.HostPlatforms, []string{"macos-arm64"}) {
		t.Fatalf("saved platforms %v", m.Desired.Options.HostPlatforms)
	}
	if !slices.Equal(gotIDs, []string{"kiwix-serve"}) || !gotReplace {
		t.Fatalf("update %v replace=%v, want [kiwix-serve] replace=true", gotIDs, gotReplace)
	}
}

func TestPlatformUpdatesSkipItemsWithNothingForTheNewPlatforms(t *testing.T) {
	root, cat := platformVault(t, "macos-arm64", "linux-x86_64")
	_, err := EditDesired(context.Background(), root, func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "nmap-static")
		m.Realized.Entries = append(m.Realized.Entries, manifest.RealizedEntry{ID: "nmap-static", RelativePath: "bin/linux-x86_64/nmap"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if got := PlatformUpdates(cat, m, []string{"macos-arm64"}); !slices.Equal(got, []string{"kiwix-serve"}) {
		t.Fatalf("dropping Linux: got %v, want [kiwix-serve] without the Linux-only nmap-static", got)
	}
}

func TestSetPlatformsRestoresThePlatformsWhenTheUpdateFails(t *testing.T) {
	root, cat := platformVault(t, "macos-arm64")
	calls := 0
	old := updateVault
	updateVault = func(context.Context, string, *catalog.Catalog, []string, bool, ...apply.ProgressFunc) error {
		calls++
		return context.Canceled
	}
	t.Cleanup(func() { updateVault = old })
	if err := SetPlatforms(context.Background(), root, cat, []string{"macos-arm64", "linux-arm64"}, nil); err == nil {
		t.Fatal("a failed update reported success")
	}
	m, _ := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if !slices.Equal(m.Desired.Options.HostPlatforms, []string{"macos-arm64"}) {
		t.Fatalf("platforms after a failed change: %v, want the previous ones", m.Desired.Options.HostPlatforms)
	}
	SetPlatforms(context.Background(), root, cat, []string{"macos-arm64", "linux-arm64"}, nil)
	if calls != 2 {
		t.Fatalf("retry ran the update %d times in total, want 2", calls)
	}
}
