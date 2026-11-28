package configurator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/host-cli/internal/apply"
	"github.com/pkronstrom/svalbard/host-cli/internal/commands"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

func (s *Server) jobRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/jobs", s.startJob)
	mux.HandleFunc("POST /api/jobs/cancel", s.cancelJob)
	mux.HandleFunc("GET /api/events", s.events)
}

type jobRequest struct {
	Root      string
	Draft     string // the draft Create makes a vault from
	Kind      string // apply, create, update, import, index or platforms
	Rev       int
	IDs       []string
	Replace   bool
	Source    string
	Platforms []string
}

// startJob starts a long operation on a vault. Apply saves the draft and
// applies it, and Create makes the vault and applies it, each under one
// vault change lock taken here so that a busy vault is refused at once.
func (s *Server) startJob(w http.ResponseWriter, r *http.Request) {
	var req jobRequest
	if !readJSON(w, r, &req) {
		return
	}
	root := filepath.Clean(req.Root)
	if req.Draft != "" {
		s.mu.Lock()
		if d, ok := s.drafts[req.Draft]; ok {
			root = d.Root
		}
		s.mu.Unlock()
	}
	run, err := s.prepareJob(r, root, req)
	if err != nil {
		writeError(w, err)
		return
	}
	view, err := s.startPrepared(req.Kind, root, run)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, view)
}

// preparedJob is a job ready to start and what to undo if it never does,
// such as the vault lock Apply and Create take up front.
type preparedJob struct {
	run     func(context.Context, func(Event)) error
	release func()
}

// startPrepared starts job, or releases what preparing it took when the
// runner refuses it.
func (s *Server) startPrepared(kind, root string, job preparedJob) (JobView, error) {
	view, err := s.jobs.Start(kind, root, func(ctx context.Context, emit func(Event)) error {
		if job.release != nil {
			defer job.release()
		}
		err := job.run(ctx, emit)
		if errors.Is(context.Cause(ctx), ErrVaultReplaced) {
			// The draft described a disk that is gone.
			s.dropDraft(vaultDraftID(root))
		}
		return err
	})
	if err != nil && job.release != nil {
		job.release()
	}
	return view, err
}

func (s *Server) prepareJob(r *http.Request, root string, req jobRequest) (preparedJob, error) {
	if s.jobs.Running(root) {
		return preparedJob{}, ErrJobRunning
	}
	if err := s.checkIdentity(root); err != nil {
		return preparedJob{}, err
	}
	switch req.Kind {
	case "apply", "create":
		if s.deps.ApplyAndIndex == nil || s.deps.Lock == nil {
			return preparedJob{}, errUnsupported
		}
		id := vaultDraftID(root)
		if req.Kind == "create" {
			id = req.Draft
		}
		s.mu.Lock()
		d, ok := s.drafts[id]
		var items []string
		stale := false
		if ok {
			items = d.items()
			stale = d.Rev != req.Rev
		}
		s.mu.Unlock()
		if !ok {
			return preparedJob{}, errNoDraft
		}
		// The page reviewed a revision; changes since then were not reviewed.
		if stale {
			return preparedJob{}, errStaleDraft
		}
		if req.Kind == "create" {
			if !d.New {
				return preparedJob{}, errors.New("this vault already exists; apply its selection instead")
			}
			if root == "" {
				return preparedJob{}, errNoTarget
			}
			if err := os.MkdirAll(root, 0o755); err != nil {
				return preparedJob{}, err
			}
		}
		locked, release, err := s.deps.Lock(context.Background(), root)
		if err != nil {
			return preparedJob{}, err
		}
		if req.Kind == "create" {
			if err := s.deps.Init(locked, root, items, d.Preset, d.Region, d.Platforms); err != nil {
				release()
				return preparedJob{}, err
			}
			// The new vault's draft becomes the vault's.
			identity, _ := identityOf(root)
			s.mu.Lock()
			delete(s.drafts, d.ID)
			old := d.ID
			d.ID, d.New, d.Base, d.Edited, d.Identity = vaultDraftID(root), false, items, false, identity
			d.Rev++
			s.drafts[d.ID] = d
			s.mu.Unlock()
			s.forget(old)
			s.save(d)
		} else if _, err := s.withDraft(id, req.Rev, func(d *draft) error {
			return s.saveLocked(locked, d)
		}); err != nil {
			release()
			return preparedJob{}, err
		}
		return preparedJob{func(ctx context.Context, emit func(Event)) error {
			return s.deps.ApplyAndIndex(joinContexts(ctx, locked), root, applyEvents(emit), indexEvents(emit))
		}, release}, nil
	case "update":
		if s.deps.Update == nil {
			return preparedJob{}, errUnsupported
		}
		return preparedJob{run: func(ctx context.Context, emit func(Event)) error {
			return s.deps.Update(ctx, root, req.IDs, req.Replace, applyEvents(emit), indexEvents(emit))
		}}, nil
	case "import":
		if s.deps.Import == nil {
			return preparedJob{}, errUnsupported
		}
		if !filepath.IsAbs(req.Source) {
			return preparedJob{}, errors.New("choose the full path of the file to import")
		}
		return preparedJob{run: func(ctx context.Context, emit func(Event)) error {
			id, err := s.deps.Import(ctx, root, req.Source)
			if err == nil {
				emit(Event{Kind: "log", Message: "Imported " + id})
				s.refreshDraft(vaultDraftID(root))
			}
			return err
		}}, nil
	case "index":
		if s.deps.Index == nil {
			return preparedJob{}, errUnsupported
		}
		return preparedJob{run: func(ctx context.Context, emit func(Event)) error {
			return s.deps.Index(ctx, root, indexEvents(emit))
		}}, nil
	case "platforms":
		if s.deps.SetPlatforms == nil {
			return preparedJob{}, errUnsupported
		}
		return preparedJob{run: func(ctx context.Context, emit func(Event)) error {
			err := s.deps.SetPlatforms(ctx, root, req.Platforms, applyEvents(emit), indexEvents(emit))
			s.refreshDraft(vaultDraftID(root))
			return err
		}}, nil
	}
	return preparedJob{}, fmt.Errorf("unknown job %q", req.Kind)
}

// checkIdentity closes root's draft and refuses work when the directory is
// no longer the one the draft opened, such as another disk at the same path.
func (s *Server) checkIdentity(root string) error {
	id := vaultDraftID(root)
	s.mu.Lock()
	d, ok := s.drafts[id]
	s.mu.Unlock()
	if !ok || d.New || d.Identity == (vaultID{}) {
		return nil
	}
	if now, ok := identityOf(root); !ok || now != d.Identity {
		s.dropDraft(id)
		return ErrVaultReplaced
	}
	return nil
}

// dropDraft forgets draft id, in memory and in the store.
func (s *Server) dropDraft(id string) {
	s.mu.Lock()
	delete(s.drafts, id)
	s.mu.Unlock()
	s.forget(id)
}

// saveLocked saves d under the change lock ctx holds; the caller holds s.mu.
func (s *Server) saveLocked(ctx context.Context, d *draft) error {
	if d.New {
		return errNotCreated
	}
	items := d.items()
	_, err := s.deps.Edit(ctx, d.Root, func(m *manifest.Manifest) error {
		if !sameSet(m.Desired.Items, d.Base) {
			outside := append(difference(m.Desired.Items, d.Base), difference(d.Base, m.Desired.Items)...)
			return conflictError{Outside: outside}
		}
		m.Desired.Items = items
		return nil
	})
	if err == nil {
		d.Base = items
		d.Edited = false
	}
	return err
}

// refreshDraft reopens a vault's draft from its manifest after the saved
// selection changed, unless the draft has staged changes; those meet the
// change as a conflict when written.
func (s *Server) refreshDraft(id string) {
	s.mu.Lock()
	d, ok := s.drafts[id]
	s.mu.Unlock()
	if !ok || d.New || s.deps.Load == nil {
		return
	}
	m, err := s.deps.Load(d.Root)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.Edited {
		return
	}
	if sameSet(m.Desired.Items, d.Base) && slices.Equal(m.Desired.Options.HostPlatforms, d.Platforms) {
		return // nothing changed; keep the revision
	}
	d.Base = m.Desired.Items
	d.Explicit = splitSaved(m.Desired.Items, s.deps.Resolve)
	d.Platforms = m.Desired.Options.HostPlatforms
	d.resolve(s.deps.Resolve)
	d.Rev++
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root string }
	if !readJSON(w, r, &req) {
		return
	}
	writeJSON(w, 200, map[string]bool{"cancelled": s.jobs.Cancel(filepath.Clean(req.Root))})
}

// events streams root's job events after since as server-sent events, and
// ends once the job has finished and every event was sent.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	root := filepath.Clean(r.URL.Query().Get("root"))
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	// Open with the job's current state, so a tab that reconnects mid-job
	// knows it is running before the job's own last event arrives.
	if _, current, _ := s.jobs.Events(root, since); current != nil {
		data, _ := json.Marshal(Event{Kind: "job", State: current.State, Error: current.Err})
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	for {
		events, job, changed := s.jobs.Events(root, since)
		for _, ev := range events {
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", ev.Seq, data)
			since = ev.Seq
		}
		if flusher != nil {
			flusher.Flush()
		}
		if job == nil || job.State != "running" {
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
	}
}

// applyEvents turns apply progress into job events.
func applyEvents(emit func(Event)) apply.ProgressFunc {
	return func(ev apply.ProgressEvent) {
		emit(Event{Kind: "progress", ID: ev.ID, Status: ev.Status, Step: ev.Step, Message: ev.Message,
			Error: ev.Error, Downloaded: ev.Downloaded, Total: ev.Total})
	}
}

// indexEvents reports indexing as job events, its text output line by line.
func indexEvents(emit func(Event)) commands.IndexReport {
	return commands.IndexReport{
		Out: lineWriter(func(line string) { emit(Event{Kind: "log", Message: line}) }),
		Keyword: func(p commands.IndexProgress) {
			emit(Event{Kind: "index", ID: p.File, Status: p.Status, Message: p.Detail})
		},
		Semantic: func(p commands.SemanticProgress) {
			emit(Event{Kind: "index", ID: p.File, Status: p.Status, Message: p.Detail})
		},
	}
}

type lineWriter func(string)

func (f lineWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if line != "" {
			f(line)
		}
	}
	return len(p), nil
}

var _ io.Writer = lineWriter(nil)

// joinContexts returns a context that carries locked's values, such as the
// vault change lock, and ends when ctx does.
func joinContexts(ctx, locked context.Context) context.Context {
	return valuesFrom{ctx, locked}
}

type valuesFrom struct {
	context.Context
	values context.Context
}

func (c valuesFrom) Value(key any) any {
	if v := c.Context.Value(key); v != nil {
		return v
	}
	return c.values.Value(key)
}
