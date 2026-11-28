package configurator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Store keeps drafts and recently opened vaults on this computer, one JSON
// file per draft, so staged changes outlive the server.
type Store struct {
	Dir string
	now func() time.Time
}

// NewStore keeps its files under dir.
func NewStore(dir string) *Store { return &Store{Dir: dir, now: time.Now} }

// DefaultStoreDir is the store's directory in the user's config directory.
func DefaultStoreDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "svalbard", "configurator"), nil
}

// storedDraft is a draft as written to disk; sets are sorted lists.
type storedDraft struct {
	ID        string     `json:"id"`
	Root      string     `json:"root"`
	New       bool       `json:"new"`
	Rev       int        `json:"rev"`
	Base      []string   `json:"base"`
	Explicit  []string   `json:"explicit"`
	Auto      []string   `json:"auto"`
	Missing   []string   `json:"missing"`
	Updates   []string   `json:"updates"`
	Platforms []string   `json:"platforms"`
	Region    string     `json:"region"`
	Preset    string     `json:"preset"`
	Label     string     `json:"label"`
	Stage     string     `json:"stage"`
	Identity  [2]uint64  `json:"identity"`
	Target    targetInfo `json:"target"`
	Edited    bool       `json:"edited"`
}

func (s *Store) draftPath(id string) string {
	return filepath.Join(s.Dir, "drafts", id+".json")
}

// SaveDraft writes d atomically, readable only by this user.
func (s *Store) SaveDraft(d *draft) error {
	data, err := json.MarshalIndent(storedDraft{
		ID: d.ID, Root: d.Root, New: d.New, Rev: d.Rev, Base: d.Base,
		Explicit: sortedKeys(d.Explicit), Auto: sortedKeys(d.Auto), Missing: d.Missing,
		Updates: sortedKeys(d.Updates), Platforms: d.Platforms, Region: d.Region,
		Preset: d.Preset, Label: d.Label, Stage: d.Stage,
		Identity: [2]uint64{d.Identity.dev, d.Identity.ino}, Target: d.Target, Edited: d.Edited,
	}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.draftPath(d.ID), data)
}

// LoadDrafts reads every stored draft. A file that cannot be read is
// skipped and reported in the error; the readable drafts are still returned.
func (s *Store) LoadDrafts() ([]*draft, error) {
	paths, _ := filepath.Glob(filepath.Join(s.Dir, "drafts", "*.json"))
	slices.Sort(paths)
	var drafts []*draft
	var problems []error
	for _, path := range paths {
		data, err := os.ReadFile(path)
		var sd storedDraft
		if err == nil {
			err = json.Unmarshal(data, &sd)
		}
		if err == nil && sd.ID == "" {
			err = errors.New("no id")
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", filepath.Base(path), err))
			continue
		}
		drafts = append(drafts, &draft{
			ID: sd.ID, Root: sd.Root, New: sd.New, Rev: sd.Rev, Base: sd.Base,
			Explicit: setOf(sd.Explicit), Auto: setOf(sd.Auto), Missing: sd.Missing,
			Updates: setOf(sd.Updates), Platforms: sd.Platforms, Region: sd.Region,
			Preset: sd.Preset, Label: sd.Label, Stage: sd.Stage,
			Identity: vaultID{sd.Identity[0], sd.Identity[1]}, Target: sd.Target, Edited: sd.Edited,
		})
	}
	return drafts, errors.Join(problems...)
}

// DeleteDraft removes a stored draft; removing one that is not there is fine.
func (s *Store) DeleteDraft(id string) error {
	if err := os.Remove(s.draftPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Recent is a vault this computer opened.
type Recent struct {
	Root   string    `json:"root"`
	Label  string    `json:"label"`
	Opened time.Time `json:"opened"`
}

const recentLimit = 8

// TouchRecent records that root was opened now, under label.
func (s *Store) TouchRecent(root, label string) error {
	recents, _ := s.Recents()
	recents = slices.DeleteFunc(recents, func(r Recent) bool { return r.Root == root })
	recents = append([]Recent{{Root: root, Label: label, Opened: s.now().UTC()}}, recents...)
	if len(recents) > recentLimit {
		recents = recents[:recentLimit]
	}
	data, err := json.MarshalIndent(recents, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(s.Dir, "recent.json"), data)
}

// Recents lists recently opened vaults, newest first.
func (s *Store) Recents() ([]Recent, error) {
	data, err := os.ReadFile(filepath.Join(s.Dir, "recent.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var recents []Recent
	if err := json.Unmarshal(data, &recents); err != nil {
		return nil, err
	}
	slices.SortStableFunc(recents, func(a, b Recent) int { return b.Opened.Compare(a.Opened) })
	return recents, nil
}

func setOf(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// writeFileAtomic replaces path with data through a temporary file in the
// same directory, mode 0600.
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+strings.TrimSuffix(filepath.Base(path), ".json")+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
