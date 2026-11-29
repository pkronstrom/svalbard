package configurator

import (
	"net/http"
	"reflect"
	"slices"

	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

// savedIndex returns the indexing a draft's vault has saved and the items
// installed on it; a vault not created yet has neither.
func (s *Server) savedIndex(id string) (settings manifest.IndexSettings, installed map[string]bool) {
	s.mu.Lock()
	d, ok := s.drafts[id]
	var root string
	isNew := true
	if ok {
		root, isNew = d.Root, d.New
	}
	s.mu.Unlock()
	if isNew || s.deps.Load == nil {
		return settings, nil
	}
	if m, err := s.deps.Load(root); err == nil {
		settings = m.Desired.Options.IndexSettings()
	}
	if s.deps.Installed != nil {
		installed, _ = s.deps.Installed(root)
	}
	return settings, installed
}

// changeIndex stages the vault's opt-in indexing. Meaning search needs its
// embedding model on the vault, so choosing it stages the model as an item
// to download, and unchoosing it takes that item away again.
func (s *Server) changeIndex(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rev   int
		Index manifest.IndexSettings
	}
	if !readJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	saved, installed := s.savedIndex(id)
	d, err := s.withDraft(id, req.Rev, func(d *draft) error {
		next := commands.CleanIndexSettings(req.Index)
		if reflect.DeepEqual(next, commands.CleanIndexSettings(saved)) {
			d.Index = nil
		} else {
			d.Index = &next
		}
		model := next.Model
		if model == "" {
			model = commands.DefaultEmbeddingModel
		}
		if d.IndexModel != "" && (!next.Meaning || d.IndexModel != model) {
			delete(d.Explicit, d.IndexModel)
			d.IndexModel = ""
		}
		if next.Meaning && !installed[model] && !slices.Contains(d.items(), model) {
			d.Explicit[model] = true
			d.IndexModel = model
		}
		d.resolve(s.deps.Resolve)
		if d.Index != nil || d.IndexModel != "" {
			d.Edited = true
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	s.reply(w, d)
}

// indexPlan says what the draft's indexing would do on its vault, counting
// the items it adds after they download.
func (s *Server) indexPlan(w http.ResponseWriter, r *http.Request) {
	if s.deps.IndexPlan == nil {
		writeError(w, errUnsupported)
		return
	}
	id := r.PathValue("id")
	saved, installed := s.savedIndex(id)
	s.mu.Lock()
	d, ok := s.drafts[id]
	var root string
	var adding, removing []string
	settings := saved
	if ok {
		root = d.Root
		if d.Index != nil {
			settings = *d.Index
		}
		chosen := map[string]bool{}
		for _, item := range d.items() {
			chosen[item] = true
			if !installed[item] {
				adding = append(adding, item)
			}
		}
		for item := range installed {
			if !chosen[item] {
				removing = append(removing, item)
			}
		}
		if d.New {
			root = ""
		}
	}
	s.mu.Unlock()
	if !ok {
		writeError(w, errNoDraft)
		return
	}
	plan, err := s.deps.IndexPlan(r.Context(), root, settings, adding, removing)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, plan)
}
