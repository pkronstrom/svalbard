package configurator

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func sampleDraft() *draft {
	return &draft{
		ID: "n-0123456789abcdef", Root: "/Volumes/KINGSTON/svalbard", New: true, Rev: 7,
		Base:      []string{"kiwix-serve", "zim-wikem"},
		Explicit:  map[string]bool{"zim-wikem": true, "zim-nhs": true},
		Auto:      map[string]bool{"kiwix-serve": true},
		Missing:   []string{"gone"},
		Updates:   map[string]bool{"kiwix-serve": true},
		Platforms: []string{"macos-arm64"}, Region: "finland", Preset: "finland-128", Label: "Scholar",
		Stage:    "edition",
		Identity: vaultID{dev: 3, ino: 99},
		Target:   targetInfo{Path: "/Volumes/KINGSTON/svalbard", Volume: "KINGSTON", FSType: "exfat", FreeBytes: 1 << 30, FSID: "ab12"},
		Edited:   true,
	}
}

func TestStoreRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir())
	want := sampleDraft()
	if err := store.SaveDraft(want); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadDrafts()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("loaded %+v\nwant   %+v", got, want)
	}
	info, err := os.Stat(filepath.Join(store.Dir, "drafts", want.ID+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("draft file: %v %v", info, err)
	}
}

func TestStoreSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	if err := NewStore(dir).SaveDraft(sampleDraft()); err != nil {
		t.Fatal(err)
	}
	got, err := NewStore(dir).LoadDrafts()
	if err != nil || len(got) != 1 || got[0].ID != sampleDraft().ID {
		t.Fatalf("after restart: %v %v", got, err)
	}
}

func TestStoreDeletesADraft(t *testing.T) {
	store := NewStore(t.TempDir())
	d := sampleDraft()
	store.SaveDraft(d)
	if err := store.DeleteDraft(d.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LoadDrafts(); len(got) != 0 {
		t.Fatalf("still stored: %v", got)
	}
}

func TestStoreSkipsCorruptFile(t *testing.T) {
	store := NewStore(t.TempDir())
	store.SaveDraft(sampleDraft())
	os.WriteFile(filepath.Join(store.Dir, "drafts", "n-broken.json"), []byte("{not json"), 0o600)
	got, err := store.LoadDrafts()
	if len(got) != 1 {
		t.Fatalf("loaded %d drafts, want the one readable draft", len(got))
	}
	if err == nil {
		t.Fatal("the unreadable draft was not reported")
	}
}

func TestRecentsNewestFirstAndCapped(t *testing.T) {
	store := NewStore(t.TempDir())
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for i := range 10 {
		store.now = func() time.Time { return now.Add(time.Duration(i) * time.Minute) }
		if err := store.TouchRecent("/v"+string(rune('a'+i)), "Vault"); err != nil {
			t.Fatal(err)
		}
	}
	store.now = func() time.Time { return now.Add(time.Hour) }
	store.TouchRecent("/va", "Again")
	got, err := store.Recents()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 8 || got[0].Root != "/va" || got[0].Label != "Again" || got[1].Root != "/vj" {
		t.Fatalf("recents %+v", got)
	}
}
