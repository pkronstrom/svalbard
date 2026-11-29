package configurator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// eventLimit bounds the log and index events kept for one job. Progress is
// kept as each item's latest event instead, so a reopened tab sees every item.
const eventLimit = 2000

var (
	// ErrJobRunning reports that this configurator is already changing the vault.
	ErrJobRunning = errors.New("a job is running here; wait for it or cancel it")
	// ErrVaultReplaced reports that the vault's disk went away or another
	// disk appeared at its path during a job.
	ErrVaultReplaced = errors.New("the vault's disk was removed or replaced; the job stopped")
)

// Event is one line of a job's progress.
type Event struct {
	Seq        int    `json:"seq"`
	Kind       string `json:"kind"` // progress, index, log or job
	ID         string `json:"id,omitempty"`
	Status     string `json:"status,omitempty"`
	Step       string `json:"step,omitempty"`
	Message    string `json:"message,omitempty"`
	Error      string `json:"error,omitempty"`
	Downloaded int64  `json:"downloaded,omitempty"`
	Total      int64  `json:"total,omitempty"`
	ItemsDone  int    `json:"items_done,omitempty"` // apply's count of finished items
	ItemsTotal int    `json:"items_total,omitempty"`
	State      string `json:"state,omitempty"` // on job events
}

// JobView is a job as the page shows it.
type JobView struct {
	ID    int    `json:"id"`
	Kind  string `json:"kind"`
	Root  string `json:"root"`
	State string `json:"state"` // running, done, failed or cancelled
	Err   string `json:"error,omitempty"`
	// Request is the body that started the job, so it can be retried.
	Request json.RawMessage `json:"request,omitempty"`
}

type job struct {
	view   JobView
	events []Event          // log, index and job events, the latest eventLimit
	items  map[string]Event // each item's latest progress event
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// Runner runs at most one job per vault and keeps each vault's latest job,
// with its recent events, for tabs that connect later.
type Runner struct {
	mu      sync.Mutex
	jobs    map[string]*job
	seq     int
	nextID  int
	changed chan struct{}
}

// NewRunner returns an empty runner.
func NewRunner() *Runner {
	return &Runner{jobs: map[string]*job{}, changed: make(chan struct{})}
}

// Start runs run for root in the background. Progress events it emits are
// kept and broadcast; when root is an existing directory, a progress event
// after its device and inode change cancels the job with ErrVaultReplaced.
func (r *Runner) Start(kind, root string, run func(ctx context.Context, emit func(Event)) error) (JobView, error) {
	return r.StartRequest(kind, root, nil, run)
}

// StartRequest is Start for a job started by request, which the job's view
// keeps.
func (r *Runner) StartRequest(kind, root string, request json.RawMessage, run func(ctx context.Context, emit func(Event)) error) (JobView, error) {
	r.mu.Lock()
	if current, ok := r.jobs[root]; ok && current.view.State == "running" {
		r.mu.Unlock()
		return JobView{}, ErrJobRunning
	}
	r.nextID++
	ctx, cancel := context.WithCancelCause(context.Background())
	j := &job{view: JobView{ID: r.nextID, Kind: kind, Root: root, State: "running", Request: request}, items: map[string]Event{}, cancel: cancel, done: make(chan struct{})}
	r.jobs[root] = j
	r.broadcastLocked()
	started := j.view
	r.mu.Unlock()

	identity, watch := identityOf(root)
	var lastCheck time.Time
	var checkMu sync.Mutex // apply reports parallel downloads from several goroutines
	emit := func(ev Event) {
		checkMu.Lock()
		defer checkMu.Unlock()
		// Every kind of event is a point between steps: downloads report
		// progress, indexing reports files, and both write to the vault.
		if time.Since(lastCheck) > 200*time.Millisecond {
			lastCheck = time.Now()
			now, ok := identityOf(root)
			switch {
			case !watch && ok:
				// A vault Create makes is watched from its first progress.
				identity, watch = now, true
			case watch && (!ok || now != identity):
				cancel(ErrVaultReplaced)
			}
		}
		r.append(j, ev)
	}
	go func() {
		defer close(j.done)
		err := run(ctx, emit)
		state, message := "done", ""
		switch {
		case err == nil:
		case errors.Is(context.Cause(ctx), ErrVaultReplaced):
			state, message = "failed", ErrVaultReplaced.Error()
		case ctx.Err() != nil:
			state = "cancelled"
		default:
			state, message = "failed", err.Error()
		}
		r.mu.Lock()
		// The state and its job event change together, so a stream that sees
		// the job finished has its last event too.
		j.view.State, j.view.Err = state, message
		r.appendLocked(j, Event{Kind: "job", State: state, Error: message})
		r.mu.Unlock()
		cancel(nil)
	}()
	return started, nil
}

func (r *Runner) append(j *job, ev Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendLocked(j, ev)
}

func (r *Runner) appendLocked(j *job, ev Event) {
	r.seq++
	ev.Seq = r.seq
	if ev.Kind == "progress" && ev.ID != "" {
		j.items[ev.ID] = ev
	} else {
		j.events = append(j.events, ev)
		if len(j.events) > eventLimit {
			j.events = j.events[len(j.events)-eventLimit:]
		}
	}
	r.broadcastLocked()
}

func (r *Runner) broadcastLocked() {
	close(r.changed)
	r.changed = make(chan struct{})
}

// Events returns root's latest job, its events after since, and a channel
// that closes when anything changes.
func (r *Runner) Events(root string, since int) ([]Event, *JobView, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[root]
	if !ok {
		return nil, nil, r.changed
	}
	var events []Event
	for _, ev := range j.events {
		if ev.Seq > since {
			events = append(events, ev)
		}
	}
	for _, ev := range j.items {
		if ev.Seq > since {
			events = append(events, ev)
		}
	}
	sort.Slice(events, func(a, b int) bool { return events[a].Seq < events[b].Seq })
	view := j.view
	return events, &view, r.changed
}

// Running reports whether root has a running job.
func (r *Runner) Running(root string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[root]
	return ok && j.view.State == "running"
}

// Cancel cancels root's running job and reports whether there was one.
func (r *Runner) Cancel(root string) bool {
	r.mu.Lock()
	j, ok := r.jobs[root]
	running := ok && j.view.State == "running"
	r.mu.Unlock()
	if running {
		j.cancel(context.Canceled)
	}
	return running
}

// Shutdown cancels every running job and waits for them to stop.
func (r *Runner) Shutdown() {
	r.mu.Lock()
	var running []*job
	for _, j := range r.jobs {
		if j.view.State == "running" {
			running = append(running, j)
		}
	}
	r.mu.Unlock()
	for _, j := range running {
		j.cancel(context.Canceled)
		<-j.done
	}
}

// vaultID identifies a directory by device and inode.
type vaultID struct{ dev, ino uint64 }

// identityOf returns root's identity, and false when root is not an existing
// directory, such as a vault Create has not made yet.
func identityOf(root string) (vaultID, bool) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return vaultID{}, false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return vaultID{}, false
	}
	return vaultID{uint64(stat.Dev), stat.Ino}, true
}

// CancelAll cancels every running job without waiting, and returns how
// many it cancelled.
func (r *Runner) CancelAll() int {
	r.mu.Lock()
	var running []*job
	for _, j := range r.jobs {
		if j.view.State == "running" {
			running = append(running, j)
		}
	}
	r.mu.Unlock()
	for _, j := range running {
		j.cancel(context.Canceled)
	}
	return len(running)
}

// Summary is one line on the running work, for the warning before Close.
func (r *Runner) Summary() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var lines []string
	for root, j := range r.jobs {
		if j.view.State != "running" {
			continue
		}
		items := j.items
		done := 0
		for _, ev := range items {
			if ev.Status == "done" || ev.Status == "skip" {
				done++
			}
		}
		line := filepath.Base(root) + ": working"
		switch {
		case len(items) > 0 && done < len(items):
			line = fmt.Sprintf("%s: %d of %d downloaded", filepath.Base(root), done, len(items))
		case len(items) > 0 || j.view.Kind == "index":
			line = filepath.Base(root) + ": indexing"
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "Nothing running"
	}
	sort.Strings(lines)
	return strings.Join(lines, "; ")
}
