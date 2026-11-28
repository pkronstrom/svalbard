package configurator

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/catalog", s.catalog)
	mux.HandleFunc("POST /api/vaults/open", s.openVault)
	mux.HandleFunc("POST /api/vaults/new", s.newVault)
	mux.HandleFunc("GET /api/vault", s.vault)
	mux.HandleFunc("POST /api/vault/index-strategy", s.indexStrategy)
	mux.HandleFunc("POST /api/vault/atlas", s.atlas)
	mux.HandleFunc("GET /api/draft", s.getDraft)
	mux.HandleFunc("POST /api/draft", s.changeDraft)
	mux.HandleFunc("POST /api/draft/save", s.saveDraft)
	mux.HandleFunc("POST /api/draft/rebase", s.rebaseDraft)
	mux.HandleFunc("GET /api/items/{id}/preview", s.preview)
	s.jobRoutes(mux)
	s.uiRoutes(mux)
}

// vaultInfo is a vault the welcome screen lists.
type vaultInfo struct {
	Root    string  `json:"root"`
	Volume  string  `json:"volume"`
	Name    string  `json:"name"`
	Preset  string  `json:"preset"`
	Items   int     `json:"items"`
	Updates int     `json:"updates"`
	FreeGB  float64 `json:"free_gb"`
	Error   string  `json:"error,omitempty"`
}

type volumeInfo struct {
	Path    string  `json:"path"`
	Name    string  `json:"name"`
	TotalGB float64 `json:"total_gb"`
	FreeGB  float64 `json:"free_gb"`
	Network bool    `json:"network"`
}

// state lists detected volumes, the vaults on them and the vaults this
// server has opened.
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	var vols []volumeInfo
	roots := map[string]string{}
	if s.deps.Volumes != nil {
		for _, v := range s.deps.Volumes() {
			vols = append(vols, volumeInfo{v.Path, v.Name, v.TotalGB, v.FreeGB, v.Network})
			for _, candidate := range []string{v.Path, filepath.Join(v.Path, "svalbard")} {
				if _, err := os.Stat(filepath.Join(candidate, "manifest.yaml")); err == nil {
					roots[candidate] = v.Name
				}
			}
		}
	}
	s.mu.Lock()
	for root, d := range s.drafts {
		if _, seen := roots[root]; !seen && !d.New {
			roots[root] = ""
		}
	}
	s.mu.Unlock()
	vaults := []vaultInfo{}
	for root, volume := range roots {
		info := vaultInfo{Root: root, Volume: volume}
		if s.deps.Summary != nil {
			if sum, err := s.deps.Summary(root); err != nil {
				info.Error = err.Error()
			} else {
				info.Name, info.Preset, info.Items, info.Updates, info.FreeGB = sum.Name, sum.Preset, sum.Desired, sum.Updates, sum.FreeGB
			}
		}
		vaults = append(vaults, info)
	}
	slices.SortFunc(vaults, func(a, b vaultInfo) int { return strings.Compare(a.Root, b.Root) })
	writeJSON(w, 200, map[string]any{"volumes": vols, "vaults": vaults})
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
	out := map[string]any{}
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
	writeJSON(w, 200, out)
}

// openVault starts a draft from the vault's saved selection, or returns the
// draft already open for it.
func (s *Server) openVault(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root string }
	if !readJSON(w, r, &req) {
		return
	}
	root := filepath.Clean(req.Root)
	s.mu.Lock()
	d, ok := s.drafts[root]
	isNew := ok && d.New
	s.mu.Unlock()
	if ok && !isNew {
		s.refreshDraft(root)
	}
	if !ok || isNew {
		m, err := s.deps.Load(root)
		if err != nil {
			writeError(w, err)
			return
		}
		identity, _ := identityOf(root)
		d = &draft{
			Root: root, Rev: 1, Base: slices.Clone(m.Desired.Items), Identity: identity,
			Explicit:  splitSaved(m.Desired.Items, s.deps.Resolve),
			Platforms: m.Desired.Options.HostPlatforms, Region: m.Desired.Options.Region,
		}
		if len(m.Desired.Presets) > 0 {
			d.Preset = m.Desired.Presets[0]
		}
		d.resolve(s.deps.Resolve)
		s.mu.Lock()
		s.drafts[root] = d
		s.mu.Unlock()
	}
	s.reply(w, d)
}

// newVault starts a draft for a vault that Create will make at target.
func (s *Server) newVault(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target, Preset, Region string
		Platforms, Items       []string
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !filepath.IsAbs(req.Target) {
		http.Error(w, "Choose a full path for the new vault.", http.StatusBadRequest)
		return
	}
	root := filepath.Clean(req.Target)
	if _, err := os.Stat(filepath.Join(root, "manifest.yaml")); err == nil {
		http.Error(w, "A vault already exists there; open it instead.", http.StatusConflict)
		return
	}
	d := &draft{Root: root, New: true, Rev: 1, Explicit: map[string]bool{},
		Platforms: req.Platforms, Region: req.Region, Preset: req.Preset}
	for _, id := range req.Items {
		d.Explicit[id] = true
	}
	d.resolve(s.deps.Resolve)
	s.mu.Lock()
	s.drafts[root] = d
	s.mu.Unlock()
	s.reply(w, d)
}

func (s *Server) getDraft(w http.ResponseWriter, r *http.Request) {
	root := filepath.Clean(r.URL.Query().Get("root"))
	s.refreshDraft(root)
	s.mu.Lock()
	d, ok := s.drafts[root]
	s.mu.Unlock()
	if !ok {
		writeError(w, errNoDraft)
		return
	}
	s.reply(w, d)
}

// draftRequest names a draft and the revision a change was made against.
type draftRequest struct {
	Root      string
	Rev       int
	IDs       []string
	On        bool
	Platforms []string
}

// withDraft runs change on the named draft if req.Rev is current, then
// advances the revision.
func (s *Server) withDraft(req draftRequest, change func(d *draft) error) (*draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[filepath.Clean(req.Root)]
	if !ok {
		return nil, errNoDraft
	}
	if req.Rev != d.Rev {
		return d, errStaleDraft
	}
	if err := change(d); err != nil {
		return d, err
	}
	d.Rev++
	return d, nil
}

// changeDraft ticks or unticks items, or a whole pack's items. Unticking an
// item another selected item needs leaves it in as automatic.
func (s *Server) changeDraft(w http.ResponseWriter, r *http.Request) {
	var req draftRequest
	if !readJSON(w, r, &req) {
		return
	}
	d, err := s.withDraft(req, func(d *draft) error {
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
	if err != nil {
		writeError(w, err)
		return
	}
	s.reply(w, d)
}

// saveDraft writes the draft's effective selection, unless the saved one
// changed since the draft began.
func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request) {
	var req draftRequest
	if !readJSON(w, r, &req) {
		return
	}
	d, err := s.withDraft(req, func(d *draft) error {
		if d.New {
			return errNotCreated
		}
		items := d.items()
		_, err := s.deps.Edit(r.Context(), d.Root, func(m *manifest.Manifest) error {
			if !sameSet(m.Desired.Items, d.Base) {
				outside := append(difference(m.Desired.Items, d.Base), difference(d.Base, m.Desired.Items)...)
				return conflictError{Outside: outside}
			}
			m.Desired.Items = items
			return nil
		})
		if err != nil {
			return err
		}
		d.Base = items
		d.Edited = false
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	s.reply(w, d)
}

// rebaseDraft carries the draft's own changes over onto the selection as it
// is saved now.
func (s *Server) rebaseDraft(w http.ResponseWriter, r *http.Request) {
	var req draftRequest
	if !readJSON(w, r, &req) {
		return
	}
	d, err := s.withDraft(req, func(d *draft) error {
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
	if err != nil {
		writeError(w, err)
		return
	}
	s.reply(w, d)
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

// reply sends the draft with its plan. The plan is computed outside the
// server lock, from a snapshot of the draft.
func (s *Server) reply(w http.ResponseWriter, d *draft) {
	s.mu.Lock()
	view := DraftView{
		Root: d.Root, New: d.New, Rev: d.Rev, Items: d.items(),
		Explicit: sortedKeys(d.Explicit), Missing: d.Missing,
		Platforms: d.Platforms, Region: d.Region, Preset: d.Preset,
	}
	for _, id := range sortedKeys(d.Auto) {
		if !d.Explicit[id] {
			view.Auto = append(view.Auto, id)
		}
	}
	view.Unsaved = !d.New && d.Edited
	s.mu.Unlock()
	if s.deps.Draft != nil {
		var m manifest.Manifest
		if !d.New && s.deps.Load != nil {
			m, _ = s.deps.Load(d.Root)
		} else {
			m = manifest.New(filepath.Base(d.Root))
		}
		view.Plan = s.deps.Draft(d.Root, m, view.Items, view.Platforms)
	}
	writeJSON(w, 200, view)
}
