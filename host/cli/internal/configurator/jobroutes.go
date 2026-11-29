package configurator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

func (s *Server) jobRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/jobs", s.getJob)
	mux.HandleFunc("POST /api/drafts/{id}/create", s.createVault)
	mux.HandleFunc("POST /api/drafts/{id}/save", s.saveDraft)
	mux.HandleFunc("POST /api/jobs", s.startJob)
	mux.HandleFunc("POST /api/jobs/cancel", s.cancelJob)
	mux.HandleFunc("GET /api/events", s.events)
}

type jobRequest struct {
	Draft     string // the draft Synchronize writes
	Root      string // the vault other jobs run on
	Kind      string // sync, import, index or platforms
	Rev       int
	Source    string
	Platforms []string
}

// startJob starts a long operation on a vault. Synchronize writes a draft:
// it creates the vault or saves its selection, under the vault change lock
// taken here so that a busy vault is refused at once, then applies it.
func (s *Server) startJob(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	var req jobRequest
	if err == nil {
		err = json.Unmarshal(body, &req)
	}
	if err != nil {
		http.Error(w, "Invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	root := filepath.Clean(req.Root)
	if req.Draft != "" {
		s.mu.Lock()
		d, ok := s.drafts[req.Draft]
		if ok {
			root = d.Root
		}
		s.mu.Unlock()
		if !ok {
			writeError(w, errNoDraft)
			return
		}
	}
	run, err := s.prepareJob(r, root, req)
	if err != nil {
		writeError(w, err)
		return
	}
	view, err := s.startPrepared(req.Kind, root, body, run)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, view)
}

// getJob reports root's latest job.
func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	_, job, _ := s.jobs.Events(filepath.Clean(r.URL.Query().Get("root")), 0)
	if job == nil {
		writeError(w, errNoJob)
		return
	}
	writeJSON(w, 200, job)
}

// preparedJob is a job ready to start and what to undo if it never does,
// such as the vault lock Synchronize takes up front.
type preparedJob struct {
	run     func(context.Context, func(Event)) error
	release func()
}

// startPrepared starts job, or releases what preparing it took when the
// runner refuses it.
func (s *Server) startPrepared(kind, root string, request json.RawMessage, job preparedJob) (JobView, error) {
	view, err := s.jobs.StartRequest(kind, root, request, func(ctx context.Context, emit func(Event)) error {
		if job.release != nil {
			defer job.release()
		}
		return job.run(ctx, emit)
	})
	if err != nil && job.release != nil {
		job.release()
	}
	return view, err
}

func (s *Server) prepareJob(r *http.Request, root string, req jobRequest) (preparedJob, error) {
	if req.Kind != "sync" && s.jobs.Running(root) {
		return preparedJob{}, ErrJobRunning
	}
	switch req.Kind {
	case "sync":
		return s.prepareSync(req)
	case "import", "index", "platforms":
		if err := s.checkIdentity(root); err != nil {
			return preparedJob{}, err
		}
	}
	switch req.Kind {
	case "import":
		if s.deps.Import == nil {
			return preparedJob{}, errUnsupported
		}
		if !filepath.IsAbs(req.Source) {
			return preparedJob{}, badRequest("choose the full path of the file to import")
		}
		if info, err := os.Stat(req.Source); err != nil || info.IsDir() {
			return preparedJob{}, badRequest("there is no file at " + req.Source)
		}
		return preparedJob{run: func(ctx context.Context, emit func(Event)) error {
			id, err := s.deps.Import(ctx, root, req.Source)
			if err != nil {
				return err
			}
			emit(Event{Kind: "log", Message: "Imported " + id})
			s.joinImport(vaultDraftID(root), id)
			if s.deps.Index == nil {
				return nil
			}
			return s.deps.Index(ctx, root, indexEvents(emit)) // so the new file is found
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

// prepareSync checks the reviewed draft against the disk, takes the vault
// lock and writes the draft's selection: a new vault is created, an
// existing one has its desired items saved unless they changed elsewhere.
// The job then applies it, acquires the staged updates and indexes.
func (s *Server) prepareSync(req jobRequest) (preparedJob, error) {
	if s.deps.Sync == nil || s.deps.Lock == nil {
		return preparedJob{}, errUnsupported
	}
	s.mu.Lock()
	d, ok := s.drafts[req.Draft]
	var items, updates []string
	var isNew bool
	var root, preset, region string
	var platforms []string
	var target targetInfo
	stale := false
	if ok {
		items, updates, isNew, root, target = d.items(), sortedKeys(d.Updates), d.New, d.Root, d.Target
		preset, region, platforms = d.Preset, d.Region, slices.Clone(d.Platforms)
		// The page reviewed a revision; changes since then were not reviewed.
		stale = d.Rev != req.Rev
	}
	s.mu.Unlock()
	switch {
	case !ok:
		return preparedJob{}, errNoDraft
	case stale:
		return preparedJob{}, errStaleDraft
	case root == "":
		return preparedJob{}, errNoTarget
	}
	if s.jobs.Running(root) {
		return preparedJob{}, ErrJobRunning
	}
	if isNew {
		if err := target.stillSame(); err != nil {
			return preparedJob{}, err
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			return preparedJob{}, err
		}
	} else if err := s.checkIdentity(root); err != nil {
		return preparedJob{}, err
	}
	locked, release, err := s.deps.Lock(context.Background(), root)
	if err != nil {
		return preparedJob{}, err
	}
	if isNew {
		if err := s.deps.Init(locked, root, items, preset, region, platforms); err != nil {
			release()
			return preparedJob{}, err
		}
		if err := s.writeNewIndex(locked, d, root); err != nil {
			release()
			return preparedJob{}, err
		}
		s.adopt(d, root, items)
	} else if _, err := s.withDraft(d.ID, req.Rev, func(d *draft) error {
		return s.saveLocked(locked, d)
	}); err != nil {
		release()
		return preparedJob{}, err
	}
	id := vaultDraftID(root)
	return preparedJob{func(ctx context.Context, emit func(Event)) error {
		err := s.deps.Sync(joinContexts(ctx, locked), root, updates, applyEvents(emit), indexEvents(emit))
		if err == nil {
			s.synced(id, root, updates)
		}
		return err
	}, release}, nil
}

// createVault writes a new vault from its reviewed draft: its manifest,
// runtime and folders, and nothing downloaded. The chosen items stay as the
// vault's pending changes until Synchronize downloads them.
func (s *Server) createVault(w http.ResponseWriter, r *http.Request) {
	var req struct{ Rev int }
	if !readJSON(w, r, &req) {
		return
	}
	if s.deps.Init == nil || s.deps.Lock == nil {
		writeError(w, errUnsupported)
		return
	}
	s.mu.Lock()
	d, ok := s.drafts[r.PathValue("id")]
	var items, platforms []string
	var root, preset, region string
	var target targetInfo
	stale := false
	if ok {
		items, root, preset, region, target = d.items(), d.Root, d.Preset, d.Region, d.Target
		platforms = slices.Clone(d.Platforms)
		stale = d.Rev != req.Rev || !d.New
	}
	s.mu.Unlock()
	var err error
	switch {
	case !ok:
		err = errNoDraft
	case root == "":
		err = errNoTarget
	case stale:
		err = errStaleDraft
	}
	if err == nil {
		err = target.stillSame()
	}
	if err == nil {
		err = os.MkdirAll(root, 0o755)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	locked, release, err := s.deps.Lock(r.Context(), root)
	if err != nil {
		writeError(w, err)
		return
	}
	err = s.deps.Init(locked, root, items, preset, region, platforms)
	if err == nil {
		err = s.writeNewIndex(locked, d, root)
	}
	release()
	if err != nil {
		writeError(w, err)
		return
	}
	s.adopt(d, root, items)
	s.recordRecent(d, root)
	s.reply(w, d)
}

// writeNewIndex saves a new vault's chosen indexing into the manifest Init
// just wrote, under the change lock ctx holds.
func (s *Server) writeNewIndex(ctx context.Context, d *draft, root string) error {
	s.mu.Lock()
	staged := d.Index
	s.mu.Unlock()
	if staged == nil || s.deps.Edit == nil {
		return nil
	}
	if _, err := s.deps.Edit(ctx, root, func(m *manifest.Manifest) error {
		commands.ApplyIndexSettings(&m.Desired.Options, *staged)
		return nil
	}); err != nil {
		return err
	}
	s.mu.Lock()
	d.Index, d.IndexModel = nil, ""
	s.mu.Unlock()
	return nil
}

// adopt makes a new vault's draft the draft of the vault just created at
// root.
func (s *Server) adopt(d *draft, root string, items []string) {
	var key string
	if m, err := s.deps.Load(root); err == nil {
		key = vaultKey(m)
	}
	s.mu.Lock()
	old := d.ID
	delete(s.drafts, old)
	// items is what was written. Edits another tab made since the review
	// are not on the vault, so they stay staged.
	d.ID, d.New, d.Base, d.Edited, d.Vault, d.Stage = vaultDraftID(root), false, items, !sameSet(d.items(), items), key, ""
	d.Rev++
	s.drafts[d.ID] = d
	s.mu.Unlock()
	s.forget(old)
	s.save(d)
}

// synced clears what a successful Synchronize installed from the draft and
// records the vault as recently opened.
func (s *Server) synced(id, root string, updates []string) {
	s.mu.Lock()
	d, ok := s.drafts[id]
	if ok {
		// Updates staged while the job ran are still to do.
		for _, u := range updates {
			delete(d.Updates, u)
		}
		d.Rev++
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	s.recordRecent(d, root)
}

// recordRecent stores d and records its vault as recently opened, under the
// name in the vault's manifest when the draft has none yet.
func (s *Server) recordRecent(d *draft, root string) {
	s.mu.Lock()
	label := d.Label
	s.mu.Unlock()
	if label == "" && s.deps.Load != nil {
		if m, err := s.deps.Load(root); err == nil {
			label = m.Vault.Name
			s.mu.Lock()
			d.Label = label
			s.mu.Unlock()
		}
	}
	s.save(d)
	if s.store != nil {
		_ = s.store.TouchRecent(root, label)
	}
}

// checkIdentity refuses work on root when the vault there is not the one its
// draft was opened on, such as another stick at the same path, or when no
// vault is there. The draft is kept for when its vault returns.
func (s *Server) checkIdentity(root string) error {
	id := vaultDraftID(root)
	s.mu.Lock()
	d, ok := s.drafts[id]
	var want string
	if ok && !d.New {
		want = d.Vault
	}
	s.mu.Unlock()
	if !ok || d.New {
		return errNoDraft // the page acts only on vaults it opened
	}
	if want == "" || s.deps.Load == nil {
		return nil
	}
	m, err := s.deps.Load(root)
	if errors.Is(err, fs.ErrNotExist) {
		return errVaultMissing
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errVaultUnreadable, err)
	}
	if vaultKey(m) != want {
		return errOtherVault
	}
	return nil
}

// joinImport adds an item the page itself imported to the vault's draft,
// as saved and chosen, so it is neither a staged removal nor a change
// made elsewhere.
func (s *Server) joinImport(id, item string) {
	s.mu.Lock()
	d, ok := s.drafts[id]
	if ok {
		if !slices.Contains(d.Base, item) {
			d.Base = append(slices.Clone(d.Base), item)
		}
		d.Explicit[item] = true
		d.resolve(s.deps.Resolve)
		d.Rev++
	}
	s.mu.Unlock()
	if ok {
		s.save(d)
	}
}

// saveLocked saves d under the change lock ctx holds; the caller holds s.mu.
// saveDraft writes an existing vault's reviewed selection as desired.items
// under the change lock, without applying it.
func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request) {
	var req draftRequest
	if !readJSON(w, r, &req) {
		return
	}
	if s.deps.Lock == nil || s.deps.Edit == nil {
		writeError(w, errUnsupported)
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	d, ok := s.drafts[id]
	var root string
	var isNew bool
	if ok {
		root, isNew = d.Root, d.New
	}
	s.mu.Unlock()
	switch {
	case !ok:
		writeError(w, errNoDraft)
		return
	case isNew:
		writeError(w, errNotCreated)
		return
	case s.jobs.Running(root):
		writeError(w, ErrJobRunning)
		return
	}
	if err := s.checkIdentity(root); err != nil {
		writeError(w, err)
		return
	}
	locked, release, err := s.deps.Lock(r.Context(), root)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	d, err = s.withDraft(id, req.Rev, func(d *draft) error { return s.saveLocked(locked, d) })
	if err != nil {
		writeError(w, err)
		return
	}
	s.reply(w, d)
}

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
		if d.Index != nil {
			commands.ApplyIndexSettings(&m.Desired.Options, *d.Index)
		}
		return nil
	})
	if err == nil {
		d.Index, d.IndexModel = nil, ""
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
		// The computers a vault carries are written at once, never staged,
		// so a draft with staged changes still follows them.
		if !slices.Equal(m.Desired.Options.HostPlatforms, d.Platforms) {
			d.Platforms = m.Desired.Options.HostPlatforms
			d.resolve(s.deps.Resolve)
			d.Rev++
		}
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
			Error: ev.Error, Downloaded: ev.Downloaded, Total: ev.Total, ItemsDone: ev.ItemsDone, ItemsTotal: ev.ItemsTotal})
	}
}

// indexEvents reports indexing as job events, its text output line by line.
func indexEvents(emit func(Event)) commands.IndexReport {
	return commands.IndexReport{
		Out: lineWriter(func(line string) { emit(Event{Kind: "log", Message: line}) }),
		Keyword: func(p index.IndexProgress) {
			emit(Event{Kind: "index", ID: p.File, Status: p.Status, Message: p.Detail})
		},
		Semantic: func(p index.SemanticProgress) {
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
