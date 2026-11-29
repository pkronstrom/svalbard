package configurator

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/buildinfo"
	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/volumes"
	"github.com/pkronstrom/svalbard/lib/bintree"
)

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/catalog", s.catalog)
	mux.HandleFunc("GET /api/vault", s.vault)
	mux.HandleFunc("POST /api/vault/index-strategy", s.indexStrategy)
	mux.HandleFunc("POST /api/vault/atlas", s.atlas)
	mux.HandleFunc("POST /api/vault/label", s.setLabel)
	mux.HandleFunc("POST /api/vault/reveal", s.reveal)
	mux.HandleFunc("POST /api/quit", s.close)
	mux.HandleFunc("POST /api/pick-file", s.pickFile)
	mux.HandleFunc("GET /api/vaults/ready", s.ready)
	mux.HandleFunc("POST /api/vaults/eject", s.eject)
	mux.HandleFunc("POST /api/drafts/open", s.openVault)
	mux.HandleFunc("POST /api/drafts/new", s.newDraft)
	mux.HandleFunc("GET /api/drafts/{id}", s.getDraft)
	mux.HandleFunc("POST /api/drafts/{id}/items", s.changeItems)
	mux.HandleFunc("POST /api/drafts/{id}/updates", s.changeUpdates)
	mux.HandleFunc("POST /api/drafts/{id}/index", s.changeIndex)
	mux.HandleFunc("GET /api/drafts/{id}/index-plan", s.indexPlan)
	mux.HandleFunc("POST /api/drafts/{id}/edition", s.changeEdition)
	mux.HandleFunc("POST /api/drafts/{id}/target", s.changeTarget)
	mux.HandleFunc("POST /api/drafts/{id}/stage", s.changeStage)
	mux.HandleFunc("POST /api/drafts/{id}/rebase", s.rebaseDraft)
	mux.HandleFunc("POST /api/drafts/{id}/discard", s.discardDraft)
	mux.HandleFunc("GET /api/items/{id}/preview", s.preview)
	mux.HandleFunc("GET /api/browse", s.browse)
	s.jobRoutes(mux)
	s.uiRoutes(mux)
}

// vaultDraftID names the draft of the vault at root; one vault has one draft.
func vaultDraftID(root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return "v-" + hex.EncodeToString(sum[:8])
}

// newDraftID names the draft of a vault not created yet.
func newDraftID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "n-" + hex.EncodeToString(b)
}

// vaultInfo is a vault the cover lists.
type vaultInfo struct {
	Root      string  `json:"root"`
	Volume    string  `json:"volume"`
	Name      string  `json:"name"`
	Preset    string  `json:"preset"`
	Items     int     `json:"items"`     // chosen
	Installed int     `json:"installed"` // on the drive
	Updates   int     `json:"updates"`
	UsedGB    float64 `json:"used_gb"` // what the vault takes on its drive
	FreeGB    float64 `json:"free_gb"`
	Error     string  `json:"error,omitempty"`
}

type volumeInfo struct {
	Path    string  `json:"path"`
	Name    string  `json:"name"`
	TotalGB float64 `json:"total_gb"`
	FreeGB  float64 `json:"free_gb"`
	Network bool    `json:"network"`
	FSType  string  `json:"fs_type"`
	Vault   string  `json:"vault,omitempty"` // the vault already there, if any
}

// recentInfo is a recently opened vault, whether it can be opened now and,
// when it can, what it holds.
type recentInfo struct {
	Recent
	Available bool    `json:"available"`
	Name      string  `json:"name,omitempty"`
	Items     int     `json:"items"`     // chosen
	Installed int     `json:"installed"` // on the drive
	UsedGB    float64 `json:"used_gb"`
	Error     string  `json:"error,omitempty"` // why a vault that is there cannot be read
}

// resumable is a new vault's draft the cover offers to resume.
type resumable struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Preset string `json:"preset"`
	Stage  string `json:"stage"`
	Root   string `json:"root"`
	Items  int    `json:"items"`
}

// state lists detected volumes and the vaults on them, recently opened
// vaults, and drafts of vaults not created yet.
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	var vols []volumeInfo
	roots := map[string]string{}
	if s.deps.Volumes != nil {
		for _, v := range s.deps.Volumes() {
			info := volumeInfo{Path: v.Path, Name: v.Name, TotalGB: v.TotalGB, FreeGB: v.FreeGB, Network: v.Network, FSType: v.FSType}
			for _, candidate := range []string{v.Path, filepath.Join(v.Path, "svalbard")} {
				if _, err := os.Stat(filepath.Join(candidate, "manifest.yaml")); err == nil {
					roots[candidate] = v.Name
					info.Vault = candidate
				}
			}
			vols = append(vols, info)
		}
	}
	drafts := []resumable{}
	s.mu.Lock()
	for _, d := range s.drafts {
		if d.New {
			drafts = append(drafts, resumable{d.ID, d.Label, d.Preset, d.Stage, d.Root, len(d.items())})
		}
	}
	s.mu.Unlock()
	slices.SortFunc(drafts, func(a, b resumable) int { return strings.Compare(a.ID, b.ID) })
	vaults := []vaultInfo{}
	for root, volume := range roots {
		info := vaultInfo{Root: root, Volume: volume}
		if s.deps.Summary != nil {
			if sum, err := s.deps.Summary(root); err != nil {
				info.Error = err.Error()
			} else {
				info.Name, info.Preset, info.Items, info.Installed, info.Updates, info.UsedGB, info.FreeGB = cmp.Or(sum.Label, sum.Name), sum.Preset, sum.Desired, sum.Realized, sum.Updates, sum.UsedGB, sum.FreeGB
			}
		}
		vaults = append(vaults, info)
	}
	slices.SortFunc(vaults, func(a, b vaultInfo) int { return strings.Compare(a.Root, b.Root) })
	recents := []recentInfo{}
	if s.store != nil {
		list, _ := s.store.Recents()
		for _, rec := range list {
			_, err := s.deps.Load(rec.Root)
			info := recentInfo{Recent: rec, Available: err == nil}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				info.Error = err.Error()
			}
			if info.Available && s.deps.Summary != nil {
				if sum, err := s.deps.Summary(rec.Root); err == nil {
					info.Name, info.Items, info.Installed, info.UsedGB = cmp.Or(sum.Label, sum.Name), sum.Desired, sum.Realized, sum.UsedGB
				}
			}
			recents = append(recents, info)
		}
	}
	writeJSON(w, 200, map[string]any{"volumes": vols, "vaults": vaults, "recents": recents, "drafts": drafts, "host_platform": bintree.Platform(),
		"version": buildinfo.Version, "latest": s.latest.get(buildinfo.Version)})
}

// close stops the Assembly Room. Work still running stops with it, so that
// is said first and needs the page to ask again with force.
func (s *Server) close(w http.ResponseWriter, r *http.Request) {
	var req struct{ Force bool }
	if !readJSON(w, r, &req) {
		return
	}
	if s.quit == nil {
		writeError(w, errUnsupported)
		return
	}
	if running := s.jobs.Summary(); running != "Nothing running" && !req.Force {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "Work is still running: " + running + ".", "running": running})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"closing": true})
	// The server waits for this reply before it shuts down.
	s.quit()
}

func (s *Server) catalog(w http.ResponseWriter, r *http.Request) {
	if s.deps.Catalog == nil {
		writeError(w, errUnsupported)
		return
	}
	var platforms []string
	if p := r.URL.Query().Get("platforms"); p != "" {
		platforms = strings.Split(p, ",")
	}
	view, err := s.deps.Catalog(platforms)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, view)
}

// vault reports an open vault's summary, updates and index state.
func (s *Server) vault(w http.ResponseWriter, r *http.Request) {
	root := r.URL.Query().Get("root")
	// This computer's version, for the overview's Svalbard line: a vault page
	// opened directly has no /api/state to read it from.
	out := map[string]any{"version": buildinfo.Version}
	if s.deps.Summary != nil {
		sum, err := s.deps.Summary(root)
		if err != nil {
			writeError(w, err)
			return
		}
		out["summary"] = sum
	}
	if s.deps.Updates != nil {
		if updates, err := s.deps.Updates(root); err == nil {
			out["updates"] = updates
		}
	}
	if s.deps.IndexState != nil {
		if state, err := s.deps.IndexState(root); err == nil {
			out["index"] = state
		}
	}
	if fs, err := volumes.Inspect(root); err == nil {
		out["total_gb"] = float64(fs.TotalBytes) / (1 << 30)
		out["disk"] = diskOf(fs)
	}
	writeJSON(w, 200, out)
}

// openVault returns the vault's draft, starting one from its saved
// selection when it has none.
func (s *Server) openVault(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root string }
	if !readJSON(w, r, &req) {
		return
	}
	root := filepath.Clean(req.Root)
	id := vaultDraftID(root)
	s.mu.Lock()
	d, ok := s.drafts[id]
	s.mu.Unlock()
	if ok {
		if err := s.checkIdentity(root); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "draft": id})
			return
		}
		s.refreshDraft(id)
	} else {
		m, err := s.deps.Load(root)
		if err != nil {
			writeError(w, err)
			return
		}
		d = &draft{
			ID: id, Root: root, Rev: 1, Base: slices.Clone(m.Desired.Items), Vault: vaultKey(m),
			Explicit:  splitSaved(m.Desired.Items, s.deps.Resolve),
			Updates:   map[string]bool{},
			Platforms: m.Desired.Options.HostPlatforms, Region: m.Desired.Options.Region,
			Label: cmp.Or(m.Vault.Label, m.Vault.Name),
		}
		if len(m.Desired.Presets) > 0 {
			d.Preset = m.Desired.Presets[0]
		}
		d.resolve(s.deps.Resolve)
		s.mu.Lock()
		s.drafts[id] = d
		s.mu.Unlock()
		s.save(d)
	}
	if s.store != nil {
		_ = s.store.TouchRecent(root, d.Label)
	}
	s.reply(w, d)
}

// newDraft starts the draft of a vault not created yet, from a preset. Its
// target is chosen later.
func (s *Server) newDraft(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset, Region string
		Platforms      []string
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.Platforms) == 0 {
		req.Platforms = []string{bintree.Platform()}
	}
	if req.Region == "" {
		req.Region = "default"
	}
	d := &draft{ID: newDraftID(), New: true, Rev: 1, Explicit: map[string]bool{}, Updates: map[string]bool{},
		Platforms: req.Platforms, Region: req.Region, Stage: "target"}
	if err := s.setEdition(d, req.Preset); err != nil {
		writeError(w, err)
		return
	}
	s.mu.Lock()
	s.drafts[d.ID] = d
	s.mu.Unlock()
	s.save(d)
	s.reply(w, d)
}

// setEdition replaces d's explicit items with preset's.
func (s *Server) setEdition(d *draft, preset string) error {
	d.Explicit = map[string]bool{}
	d.Preset = preset
	if preset != "" && s.deps.Preset != nil {
		items, err := s.deps.Preset(preset)
		if err != nil {
			return err
		}
		for _, id := range items {
			d.Explicit[id] = true
		}
	}
	d.resolve(s.deps.Resolve)
	return nil
}

func (s *Server) getDraft(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.refreshDraft(id)
	s.mu.Lock()
	d, ok := s.drafts[id]
	s.mu.Unlock()
	if !ok {
		writeError(w, errNoDraft)
		return
	}
	s.reply(w, d)
}

// draftRequest is a change to a draft made against revision Rev.
type draftRequest struct {
	Rev       int
	IDs       []string
	On        bool
	Platforms []string
	Preset    string
	Target    string
	Stage     string
}

// withDraft runs change on draft id if rev is current, then advances the
// revision and stores the draft.
func (s *Server) withDraft(id string, rev int, change func(d *draft) error) (*draft, error) {
	s.mu.Lock()
	d, ok := s.drafts[id]
	if !ok {
		s.mu.Unlock()
		return nil, errNoDraft
	}
	if rev != d.Rev {
		s.mu.Unlock()
		return d, errStaleDraft
	}
	if err := change(d); err != nil {
		s.mu.Unlock()
		return d, err
	}
	d.Rev++
	s.mu.Unlock()
	s.save(d)
	return d, nil
}

// changeRoute decodes a draft change and replies with the changed draft.
func (s *Server) changeRoute(w http.ResponseWriter, r *http.Request, change func(d *draft, req draftRequest) error) {
	var req draftRequest
	if !readJSON(w, r, &req) {
		return
	}
	d, err := s.withDraft(r.PathValue("id"), req.Rev, func(d *draft) error { return change(d, req) })
	if err != nil {
		writeError(w, err)
		return
	}
	s.reply(w, d)
}

// changeItems ticks or unticks items, or a whole pack's items. Unticking an
// item another selected item needs leaves it in as automatic.
func (s *Server) changeItems(w http.ResponseWriter, r *http.Request) {
	s.changeRoute(w, r, func(d *draft, req draftRequest) error {
		for _, id := range req.IDs {
			if req.On {
				d.Explicit[id] = true
			} else {
				delete(d.Explicit, id)
			}
		}
		if req.Platforms != nil && d.New {
			d.Platforms = req.Platforms
		}
		d.resolve(s.deps.Resolve)
		d.Edited = true
		return nil
	})
}

// changeUpdates stages or unstages installed items to acquire again.
func (s *Server) changeUpdates(w http.ResponseWriter, r *http.Request) {
	s.changeRoute(w, r, func(d *draft, req draftRequest) error {
		if d.Updates == nil {
			d.Updates = map[string]bool{}
		}
		for _, id := range req.IDs {
			if req.On {
				d.Updates[id] = true
			} else {
				delete(d.Updates, id)
			}
		}
		d.Edited = true
		return nil
	})
}

// changeEdition starts a new vault's selection over from another preset.
func (s *Server) changeEdition(w http.ResponseWriter, r *http.Request) {
	s.changeRoute(w, r, func(d *draft, req draftRequest) error {
		if !d.New {
			return errEditionOfExisting
		}
		return s.setEdition(d, req.Preset)
	})
}

// changeTarget sets where a new vault will be created.
func (s *Server) changeTarget(w http.ResponseWriter, r *http.Request) {
	s.changeRoute(w, r, func(d *draft, req draftRequest) error {
		if !d.New {
			return errEditionOfExisting
		}
		target, err := inspectTarget(req.Target)
		if err != nil {
			return err
		}
		d.Root, d.Target = target.Path, target
		return nil
	})
}

// changeStage records the screen a new draft is on, for Resume. It is not
// a change to the vault, so it does not advance the revision.
func (s *Server) changeStage(w http.ResponseWriter, r *http.Request) {
	var req draftRequest
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	d, ok := s.drafts[r.PathValue("id")]
	if ok {
		d.Stage = req.Stage
	}
	s.mu.Unlock()
	if !ok {
		writeError(w, errNoDraft)
		return
	}
	s.save(d)
	writeJSON(w, 200, map[string]string{"stage": req.Stage})
}

// rebaseDraft carries the draft's own changes over onto the selection as it
// is saved now.
func (s *Server) rebaseDraft(w http.ResponseWriter, r *http.Request) {
	s.changeRoute(w, r, func(d *draft, req draftRequest) error {
		if d.New {
			return errNotCreated
		}
		m, err := s.deps.Load(d.Root)
		if err != nil {
			return err
		}
		d.rebase(m.Desired.Items)
		d.Edited = true
		d.Explicit = splitSaved(sortedKeys(d.Explicit), s.deps.Resolve)
		d.resolve(s.deps.Resolve)
		return nil
	})
}

// discardDraft drops a draft and everything it staged.
func (s *Server) discardDraft(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	_, ok := s.drafts[id]
	delete(s.drafts, id)
	s.mu.Unlock()
	if !ok {
		writeError(w, errNoDraft)
		return
	}
	s.forget(id)
	writeJSON(w, 200, map[string]string{"discarded": id})
}

func (s *Server) indexStrategy(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root, Strategy string }
	if !readJSON(w, r, &req) {
		return
	}
	if s.deps.SetIndexStrategy == nil {
		writeError(w, errUnsupported)
		return
	}
	if !s.openRoot(filepath.Clean(req.Root)) {
		writeError(w, errNoDraft)
		return
	}
	if s.jobs.Running(filepath.Clean(req.Root)) {
		writeError(w, ErrJobRunning)
		return
	}
	if err := s.deps.SetIndexStrategy(r.Context(), filepath.Clean(req.Root), req.Strategy); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"strategy": req.Strategy})
}

func (s *Server) atlas(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root string }
	if !readJSON(w, r, &req) {
		return
	}
	if s.deps.OpenAtlas == nil {
		writeError(w, errUnsupported)
		return
	}
	if !s.openRoot(filepath.Clean(req.Root)) {
		writeError(w, errNoDraft)
		return
	}
	if err := s.deps.OpenAtlas(filepath.Clean(req.Root)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"opened": req.Root})
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	if s.deps.Preview == nil {
		writeError(w, errNoPreview)
		return
	}
	path, err := s.deps.Preview(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, errNoPreview)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=86400")
	http.ServeFile(w, r, path)
}

// reply sends the draft with its plan and item states. They are computed
// outside the server lock, from a snapshot of the draft.
func (s *Server) reply(w http.ResponseWriter, d *draft) {
	s.mu.Lock()
	snap := &draft{Explicit: maps.Clone(d.Explicit), Auto: maps.Clone(d.Auto), Updates: maps.Clone(d.Updates)}
	view := DraftView{
		ID: d.ID, Root: d.Root, New: d.New, Rev: d.Rev, Items: d.items(),
		Explicit: sortedKeys(d.Explicit), Missing: d.Missing, Updates: sortedKeys(d.Updates),
		Platforms: d.Platforms, Region: d.Region, Preset: d.Preset, Label: d.Label,
		Stage: d.Stage, Target: d.Target, Available: []commands.PlanItem{},
	}
	staged := d.Index
	view.Unsaved = !d.New && (!sameSet(view.Items, d.Base) || staged != nil)
	for _, id := range sortedKeys(d.Auto) {
		if !d.Explicit[id] {
			view.Auto = append(view.Auto, id)
		}
	}
	s.mu.Unlock()
	var m manifest.Manifest
	installed := map[string]bool{}
	var available []string
	if !view.New && s.deps.Load != nil {
		m, _ = s.deps.Load(view.Root)
		if s.deps.Installed != nil {
			installed, _ = s.deps.Installed(view.Root)
		}
		if s.deps.Updates != nil {
			if updates, err := s.deps.Updates(view.Root); err == nil {
				view.Available = updates
				for _, u := range updates {
					available = append(available, u.ID)
				}
			}
		}
	} else {
		m = manifest.New(filepath.Base(view.Root))
	}
	var needs map[string][]string
	if s.deps.Needs != nil {
		needs = s.deps.Needs(view.Explicit)
	}
	var other []string
	if s.deps.OtherPlatform != nil {
		other = s.deps.OtherPlatform(view.Root, view.Items, view.Platforms)
	}
	view.States = itemStates(snap, installed, available, needs, other)
	view.Changes = changeCount(view.States)
	view.Index = m.Desired.Options.IndexSettings()
	if staged != nil {
		view.Index, view.IndexStaged = *staged, true
		view.Changes++
	}
	if s.deps.Draft != nil {
		if view.Root != "" {
			view.Plan = s.deps.Draft(view.Root, m, view.Items, view.Platforms)
		} else {
			// Without a target the plan still says what would be downloaded;
			// it is made against a folder that holds nothing, and free space
			// is unknown until a target is chosen.
			view.Plan = s.deps.Draft(filepath.Join(os.TempDir(), "svalbard-no-target"), m, view.Items, view.Platforms)
			view.Plan.FreeGB = 0
		}
	}
	writeJSON(w, 200, view)
}

// save stores d while it is still a live draft; the store is optional.
func (s *Server) save(d *draft) {
	if s.store == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drafts[d.ID] != d {
		return // discarded or replaced meanwhile
	}
	_ = s.store.SaveDraft(d)
}

// vaultKey names the vault m describes: two vaults differ in when they
// were created even when their name and path are the same.
func vaultKey(m manifest.Manifest) string {
	return m.Vault.CreatedAt + "|" + m.Vault.Name
}

// forget removes draft id from the store.
func (s *Server) forget(id string) {
	if s.store != nil {
		_ = s.store.DeleteDraft(id)
	}
}

var errEditionOfExisting = errors.New("an existing vault keeps its edition; change its recipes instead")

// diskInfo is the disk a vault is on. Shared is set for this computer's own
// disk, where most of the space belongs to other files.
type diskInfo struct {
	Name       string  `json:"name"`
	MountPoint string  `json:"mount_point"`
	TotalGB    float64 `json:"total_gb"`
	FreeGB     float64 `json:"free_gb"`
	Shared     bool    `json:"shared"`
}

func diskOf(fs volumes.Info) diskInfo {
	shared := fs.MountPoint == "/" || fs.MountPoint == "/System/Volumes/Data" || fs.MountPoint == "/home"
	name := filepath.Base(fs.MountPoint)
	if shared {
		name = "This computer's disk"
	}
	return diskInfo{Name: name, MountPoint: fs.MountPoint, TotalGB: float64(fs.TotalBytes) / (1 << 30), FreeGB: float64(fs.FreeBytes) / (1 << 30), Shared: shared}
}

// openRoot reports whether root is a vault open in the page: only those are
// renamed or shown in the file manager.
func (s *Server) openRoot(root string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[vaultDraftID(root)]
	return ok && !d.New
}

func (s *Server) setLabel(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root, Label string }
	if !readJSON(w, r, &req) {
		return
	}
	root := filepath.Clean(req.Root)
	if s.deps.SetLabel == nil {
		writeError(w, errUnsupported)
		return
	}
	if !s.openRoot(root) {
		writeError(w, errNoDraft)
		return
	}
	if err := s.deps.SetLabel(r.Context(), root, req.Label); err != nil {
		writeError(w, err)
		return
	}
	s.mu.Lock()
	if d, ok := s.drafts[vaultDraftID(root)]; ok {
		d.Label = strings.TrimSpace(req.Label)
	}
	s.mu.Unlock()
	if s.store != nil {
		_ = s.store.TouchRecent(root, strings.TrimSpace(req.Label))
	}
	writeJSON(w, 200, map[string]string{"label": strings.TrimSpace(req.Label)})
}

func (s *Server) reveal(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root string }
	if !readJSON(w, r, &req) {
		return
	}
	root := filepath.Clean(req.Root)
	if s.deps.Reveal == nil {
		writeError(w, errUnsupported)
		return
	}
	if !s.openRoot(root) {
		writeError(w, errNoDraft)
		return
	}
	if err := s.deps.Reveal(root); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"shown": root})
}

// pickFile shows the system's open-file dialog on this computer and answers
// with the chosen path, or "" when cancelled. The request waits while the
// dialog is open; leaving the page closes the dialog with it.
func (s *Server) pickFile(w http.ResponseWriter, r *http.Request) {
	var req struct{ Prompt string }
	if !readJSON(w, r, &req) {
		return
	}
	if s.deps.PickFile == nil {
		writeError(w, errUnsupported)
		return
	}
	if req.Prompt == "" {
		req.Prompt = "Choose a file to copy onto the vault"
	}
	path, err := s.deps.PickFile(r.Context(), req.Prompt)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"path": path})
}
