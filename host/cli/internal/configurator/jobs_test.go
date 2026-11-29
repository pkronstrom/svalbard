package configurator

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
	"github.com/pkronstrom/svalbard/host/cli/internal/volumes"
)

func waitState(t *testing.T, r *Runner, root, want string) JobView {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, job, _ := r.Events(root, 0)
		if job != nil && job.State == want {
			return *job
		}
		if time.Now().After(deadline) {
			t.Fatalf("job state %+v, want %s", job, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunnerReplaysEventsAfterReconnect(t *testing.T) {
	r := NewRunner()
	release := make(chan struct{})
	root := t.TempDir()
	_, err := r.Start("apply", root, func(ctx context.Context, emit func(Event)) error {
		for _, id := range []string{"a", "b", "c"} {
			emit(Event{Kind: "progress", ID: id, Status: "done"})
		}
		<-release
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var events []Event
	for len(events) < 3 && time.Now().Before(deadline) {
		events, _, _ = r.Events(root, 0)
		time.Sleep(5 * time.Millisecond)
	}
	if len(events) != 3 || events[2].ID != "c" {
		t.Fatalf("replay %v", events)
	}
	later, job, _ := r.Events(root, events[1].Seq)
	if len(later) != 1 || later[0].ID != "c" || job.State != "running" {
		t.Fatalf("since %d: %v, job %+v", events[1].Seq, later, job)
	}
	close(release)
	waitState(t, r, root, "done")
}

func TestRunnerRefusesASecondJobForOneVault(t *testing.T) {
	r := NewRunner()
	root := t.TempDir()
	release := make(chan struct{})
	defer close(release)
	r.Start("apply", root, func(context.Context, func(Event)) error { <-release; return nil })
	if _, err := r.Start("update", root, func(context.Context, func(Event)) error { return nil }); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("got %v, want ErrJobRunning", err)
	}
}

func TestRunnerCancels(t *testing.T) {
	r := NewRunner()
	root := t.TempDir()
	r.Start("apply", root, func(ctx context.Context, _ func(Event)) error { <-ctx.Done(); return ctx.Err() })
	if !r.Cancel(root) {
		t.Fatal("nothing to cancel")
	}
	waitState(t, r, root, "cancelled")
}

func TestRunnerReportsAnotherWindow(t *testing.T) {
	r := NewRunner()
	root := t.TempDir()
	r.Start("apply", root, func(context.Context, func(Event)) error { return vaultlock.ErrBusy })
	job := waitState(t, r, root, "failed")
	if job.Err != vaultlock.ErrBusy.Error() {
		t.Fatalf("error %q", job.Err)
	}
}

func TestRunnerKeepsTheLatestEvents(t *testing.T) {
	r := NewRunner()
	root := t.TempDir()
	r.Start("apply", root, func(_ context.Context, emit func(Event)) error {
		for i := 0; i < eventLimit+100; i++ {
			emit(Event{Kind: "log"})
		}
		return nil
	})
	waitState(t, r, root, "done")
	events, _, _ := r.Events(root, 0)
	// 100 log events and the job's own last event fall out.
	if len(events) != eventLimit || events[0].Seq != 102 || events[len(events)-1].Kind != "job" {
		t.Fatalf("%d events from seq %d, want %d from 102 ending with the job event", len(events), events[0].Seq, eventLimit)
	}
}

func TestRunnerStopsWhenTheVaultIsReplaced(t *testing.T) {
	r := NewRunner()
	parent := t.TempDir()
	root := filepath.Join(parent, "stick")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	replaced := make(chan struct{})
	r.Start("apply", root, func(ctx context.Context, emit func(Event)) error {
		<-replaced
		for ctx.Err() == nil {
			emit(Event{Kind: "progress", ID: "a", Status: "active"})
			time.Sleep(10 * time.Millisecond)
		}
		return context.Cause(ctx)
	})
	// Another disk appears at the same path.
	if err := os.Rename(root, filepath.Join(parent, "unplugged")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	close(replaced)
	job := waitState(t, r, root, "failed")
	if job.Err != ErrVaultReplaced.Error() {
		t.Fatalf("error %q, want %q", job.Err, ErrVaultReplaced)
	}
}

func TestApplyJobStreamsProgress(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	deps := testDeps(vaults)
	deps.Lock = func(ctx context.Context, root string) (context.Context, func(), error) { return ctx, func() {}, nil }
	deps.Sync = func(ctx context.Context, root string, updates []string, onApply apply.ProgressFunc, idx commands.IndexReport) error {
		onApply(apply.ProgressEvent{ID: "zim-wikem", Status: "done"})
		return nil
	}
	c := newTestServer(t, deps)
	var d DraftView
	c.do("POST", "/api/drafts/open", `{"root":"/v"}`, &d)
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":1}`, nil); code != 200 {
		t.Fatalf("start apply: %d", code)
	}
	req, _ := http.NewRequest("GET", c.server.URL+"/api/events?root=/v&since=0", nil)
	req.Header.Set("X-Svalbard-Key", testKey)
	res, err := c.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var kinds []string
	scanner := bufio.NewScanner(res.Body)
	for scanner.Scan() {
		line, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}
		var ev Event
		json.Unmarshal([]byte(line), &ev)
		kinds = append(kinds, ev.Kind+":"+ev.ID+ev.State)
	}
	// The stream opens with the job's state when it connected.
	if len(kinds) < 3 || !strings.HasPrefix(kinds[0], "job:") || kinds[1] != "progress:zim-wikem" || kinds[len(kinds)-1] != "job:done" {
		t.Fatalf("stream %v", kinds)
	}
}

func TestReplacedVaultKeepsItsDraft(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "stick")
	os.Mkdir(root, 0o755)
	vaults := vaultWith()
	vaults.manifests[root] = vaults.manifests["/v"]
	deps := testDeps(vaults)
	deps.Lock = func(ctx context.Context, root string) (context.Context, func(), error) { return ctx, func() {}, nil }
	replaced := make(chan struct{})
	deps.Sync = func(ctx context.Context, root string, updates []string, onApply apply.ProgressFunc, idx commands.IndexReport) error {
		<-replaced
		for ctx.Err() == nil {
			onApply(apply.ProgressEvent{ID: "a", Status: "active"})
			time.Sleep(10 * time.Millisecond)
		}
		return context.Cause(ctx)
	}
	c := newTestServer(t, deps)
	var d DraftView
	c.do("POST", "/api/drafts/open", `{"root":"`+root+`"}`, &d)
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":1}`, nil); code != 200 {
		t.Fatalf("start: %d", code)
	}
	os.Rename(root, filepath.Join(parent, "unplugged"))
	os.Mkdir(root, 0o755)
	close(replaced)
	if job := waitState(t, c.srv.jobs, root, "failed"); job.Err != ErrVaultReplaced.Error() {
		t.Fatalf("error %q", job.Err)
	}
	// The staged changes belong to the other stick; they wait for it.
	if code := c.do("GET", "/api/drafts/"+d.ID, "", nil); code != 200 {
		t.Fatalf("the draft was dropped: %d", code)
	}
}

func TestApplyOnAVaultLockedElsewhereIsRefusedAtOnce(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem"))
	deps.Lock = func(context.Context, string) (context.Context, func(), error) { return nil, nil, vaultlock.ErrBusy }
	deps.Sync = func(context.Context, string, []string, apply.ProgressFunc, commands.IndexReport) error {
		t.Error("apply ran on a vault locked elsewhere")
		return nil
	}
	c := newTestServer(t, deps)
	var d DraftView
	c.do("POST", "/api/drafts/open", `{"root":"/v"}`, &d)
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":1}`, nil); code != 409 {
		t.Fatalf("got %d, want 409", code)
	}
}

func TestCreateFromAStaleReviewIsRefused(t *testing.T) {
	vaults := vaultWith()
	deps := testDeps(vaults)
	deps.Lock = func(ctx context.Context, root string) (context.Context, func(), error) { return ctx, func() {}, nil }
	deps.Sync = func(context.Context, string, []string, apply.ProgressFunc, commands.IndexReport) error { return nil }
	c := newTestServer(t, deps)
	target := filepath.Join(t.TempDir(), "new")
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	c.do("POST", "/api/drafts/"+d.ID+"/target", `{"rev":1,"target":"`+target+`"}`, &d)
	reviewed := d.Rev
	// Another tab changes the draft after this one opened its review.
	c.change(d, true, "zim-nhs")
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":`+strconv.Itoa(reviewed)+`}`, nil); code != 409 {
		t.Fatalf("create from a stale review: got %d, want 409", code)
	}
	if vaults.inits != 0 {
		t.Fatal("a stale create initialized the vault")
	}
}

func TestRunnerSummarizesRunningWork(t *testing.T) {
	r := NewRunner()
	if got := r.Summary(); got != "Nothing running" {
		t.Fatalf("idle: %q", got)
	}
	root := filepath.Join(t.TempDir(), "kingston")
	release := make(chan struct{})
	emitted := make(chan struct{})
	r.Start("apply", root, func(ctx context.Context, emit func(Event)) error {
		emit(Event{Kind: "progress", ID: "a", Status: "done"})
		emit(Event{Kind: "progress", ID: "b", Status: "active"})
		close(emitted)
		<-release
		return nil
	})
	<-emitted
	if got := r.Summary(); got != "kingston: 1 of 2 downloaded" {
		t.Fatalf("downloading: %q", got)
	}
	close(release)
	waitState(t, r, root, "done")
	if got := r.Summary(); got != "Nothing running" {
		t.Fatalf("after: %q", got)
	}
}

func TestRunnerCancelAllStopsEveryJob(t *testing.T) {
	r := NewRunner()
	a, b := t.TempDir(), t.TempDir()
	for _, root := range []string{a, b} {
		r.Start("apply", root, func(ctx context.Context, _ func(Event)) error { <-ctx.Done(); return ctx.Err() })
	}
	if n := r.CancelAll(); n != 2 {
		t.Fatalf("cancelled %d, want 2", n)
	}
	waitState(t, r, a, "cancelled")
	waitState(t, r, b, "cancelled")
}

func TestRefusedApplyReleasesTheVaultLock(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	deps := testDeps(vaults)
	released := make(chan struct{}, 1)
	deps.Lock = func(ctx context.Context, root string) (context.Context, func(), error) {
		return ctx, func() { released <- struct{}{} }, nil
	}
	deps.Sync = func(context.Context, string, []string, apply.ProgressFunc, commands.IndexReport) error { return nil }
	c := newTestServer(t, deps)
	var d DraftView
	c.do("POST", "/api/drafts/open", `{"root":"/v"}`, &d)
	// Another job claims the vault in this server between the check and Start.
	srv := c.srv
	hold := make(chan struct{})
	defer close(hold)
	run, err := srv.prepareJob(httptest.NewRequest("POST", "/", nil), "/v", jobRequest{Kind: "sync", Draft: d.ID, Rev: d.Rev})
	if err != nil {
		t.Fatal(err)
	}
	srv.jobs.Start("index", "/v", func(context.Context, func(Event)) error { <-hold; return nil })
	if _, err := srv.startPrepared("sync", "/v", nil, run); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("got %v, want ErrJobRunning", err)
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("the vault lock taken for the refused job was never released")
	}
}

func TestRunnerStopsWhenTheVaultIsReplacedDuringIndexing(t *testing.T) {
	r := NewRunner()
	parent := t.TempDir()
	root := filepath.Join(parent, "stick")
	os.Mkdir(root, 0o755)
	replaced := make(chan struct{})
	r.Start("index", root, func(ctx context.Context, emit func(Event)) error {
		<-replaced
		for ctx.Err() == nil {
			emit(Event{Kind: "index", ID: "a.zim", Status: "extracting"})
			time.Sleep(10 * time.Millisecond)
		}
		return context.Cause(ctx)
	})
	os.Rename(root, filepath.Join(parent, "unplugged"))
	os.Mkdir(root, 0o755)
	close(replaced)
	if job := waitState(t, r, root, "failed"); job.Err != ErrVaultReplaced.Error() {
		t.Fatalf("error %q", job.Err)
	}
}

func TestAJobOnAVaultSwappedSinceItOpenedIsRefused(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	var synced []string
	c := newTestServer(t, syncDeps(vaults, &synced))
	d := c.open("/v")
	// Stick B, same label and path, another vault.
	other := manifest.New("vault")
	other.Vault.CreatedAt = "2020-01-01T00:00:00Z"
	other.Desired.Items = []string{"zim-wikem"}
	vaults.mu.Lock()
	vaults.manifests["/v"] = other
	vaults.mu.Unlock()
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":1}`, nil); code != 409 {
		t.Fatalf("job on a swapped disk: got %d, want 409", code)
	}
	if len(synced) != 0 {
		t.Fatal("a sync ran on the swapped disk")
	}
	if code := c.do("GET", "/api/drafts/"+d.ID, "", nil); code != 200 {
		t.Fatalf("the first stick's draft was dropped: %d", code)
	}
}

func TestReplugKeepsTheDraft(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "stick")
	os.Mkdir(root, 0o755)
	vaults := vaultWith("zim-wikem")
	vaults.manifests[root] = vaults.manifests["/v"]
	var synced []string
	c := newTestServer(t, syncDeps(vaults, &synced))
	d, _ := c.change(c.open(root), true, "zim-nhs")
	// The same stick, unplugged and plugged in: a new directory, same vault.
	os.Rename(root, filepath.Join(parent, "gone"))
	os.Mkdir(root, 0o755)
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":`+strconv.Itoa(d.Rev)+`}`, nil); code != 200 {
		t.Fatalf("sync after a replug: %d", code)
	}
	waitState(t, c.srv.jobs, root, "done")
}

func TestImportJoinsAStagedDraft(t *testing.T) {
	vaults := vaultWith("zim-wikem", "kiwix-serve")
	var synced []string
	deps := syncDeps(vaults, &synced)
	deps.Import = func(ctx context.Context, root, source string) (string, error) {
		_, err := vaults.edit(ctx, root, func(m *manifest.Manifest) error {
			m.Desired.Items = append(m.Desired.Items, "local:manual.pdf")
			return nil
		})
		return "local:manual.pdf", err
	}
	c := newTestServer(t, deps)
	d, _ := c.change(c.open("/v"), true, "zim-nhs")
	file := filepath.Join(t.TempDir(), "manual.pdf")
	os.WriteFile(file, []byte("%PDF"), 0o644)
	if code := c.do("POST", "/api/jobs", `{"root":"/v","kind":"import","source":"`+file+`"}`, nil); code != 200 {
		t.Fatalf("import: %d", code)
	}
	waitState(t, c.srv.jobs, "/v", "done")
	c.do("GET", "/api/drafts/"+d.ID, "", &d)
	if !slices.Contains(d.Items, "local:manual.pdf") || d.States["local:manual.pdf"].State == "remove" {
		t.Fatalf("draft after import: items %v state %+v", d.Items, d.States["local:manual.pdf"])
	}
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":`+strconv.Itoa(d.Rev)+`}`, nil); code != 200 {
		t.Fatalf("sync after the page's own import: %d", code)
	}
	waitState(t, c.srv.jobs, "/v", "done")
}

func TestJobEventsCarryItemCounts(t *testing.T) {
	var got []Event
	applyEvents(func(ev Event) { got = append(got, ev) })(apply.ProgressEvent{ID: "a", Status: "done", ItemsDone: 3, ItemsTotal: 12})
	if len(got) != 1 || got[0].ItemsDone != 3 || got[0].ItemsTotal != 12 {
		t.Fatalf("events %+v", got)
	}
}

func TestVaultReportsDriveCapacity(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	var out struct {
		TotalGB float64 `json:"total_gb"`
	}
	c.do("GET", "/api/vault?root="+t.TempDir(), "", &out)
	if out.TotalGB <= 0 {
		t.Fatalf("total %v", out.TotalGB)
	}
}

func TestADiscardedDraftStaysDiscarded(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem")))
	d := c.open("/v")
	c.srv.mu.Lock()
	held := c.srv.drafts[d.ID]
	c.srv.mu.Unlock()
	c.do("POST", "/api/drafts/"+d.ID+"/discard", `{}`, nil)
	c.srv.save(held) // a change that finished after the discard
	if stored, _ := c.store.LoadDrafts(); len(stored) != 0 {
		t.Fatalf("the discarded draft came back: %v", stored)
	}
}

func TestReplayKeepsEveryItemsLatestState(t *testing.T) {
	r := NewRunner()
	root := t.TempDir()
	r.Start("apply", root, func(_ context.Context, emit func(Event)) error {
		// Thirty small items finish first; ten large ones report for long after.
		for i := 0; i < 30; i++ {
			emit(Event{Kind: "progress", ID: fmt.Sprintf("small-%02d", i), Status: "done"})
		}
		for step := 0; step < 300; step++ {
			for i := 0; i < 10; i++ {
				emit(Event{Kind: "progress", ID: fmt.Sprintf("large-%d", i), Status: "active"})
			}
		}
		return nil
	})
	waitState(t, r, root, "done")
	events, _, _ := r.Events(root, 0)
	latest := map[string]string{}
	for _, ev := range events {
		if ev.Kind == "progress" {
			latest[ev.ID] = ev.Status
		}
	}
	done := 0
	for _, status := range latest {
		if status == "done" {
			done++
		}
	}
	if len(latest) != 40 || done != 30 {
		t.Fatalf("replay has %d items, %d done; want 40 items, 30 done", len(latest), done)
	}
	if got := r.Summary(); got != "Nothing running" {
		t.Fatalf("summary after: %q", got)
	}
}

// syncDeps is testDeps with a lock and a Sync that records its updates.
func syncDeps(vaults *fakeVaults, synced *[]string) Deps {
	deps := testDeps(vaults)
	deps.Lock = func(ctx context.Context, root string) (context.Context, func(), error) { return ctx, func() {}, nil }
	deps.Sync = func(ctx context.Context, root string, updates []string, onApply apply.ProgressFunc, idx commands.IndexReport) error {
		*synced = append(*synced, root)
		*synced = append(*synced, updates...)
		return nil
	}
	return deps
}

func TestSyncWritesTheStagedSelection(t *testing.T) {
	vaults := vaultWith("zim-wikem", "kiwix-serve")
	vaults.installed["/v"] = []string{"zim-wikem", "kiwix-serve"}
	var synced []string
	c := newTestServer(t, syncDeps(vaults, &synced))
	d, _ := c.change(c.open("/v"), true, "zim-nhs")
	c.do("POST", "/api/drafts/"+d.ID+"/updates", `{"rev":`+strconv.Itoa(d.Rev)+`,"ids":["kiwix-serve"],"on":true}`, &d)
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":`+strconv.Itoa(d.Rev)+`}`, nil); code != 200 {
		t.Fatalf("sync: %d", code)
	}
	waitState(t, c.srv.jobs, "/v", "done")
	m, _ := vaults.load("/v")
	if !slices.Contains(m.Desired.Items, "zim-nhs") {
		t.Fatalf("desired %v lacks the staged addition", m.Desired.Items)
	}
	if !slices.Equal(synced, []string{"/v", "kiwix-serve"}) {
		t.Fatalf("sync got %v, want the vault and its staged update", synced)
	}
	c.do("GET", "/api/drafts/"+d.ID, "", &d)
	if len(d.Updates) != 0 {
		t.Fatalf("staged updates %v remain after a successful sync", d.Updates)
	}
}

func TestUnselectingAnItemDropsItsStagedUpdate(t *testing.T) {
	vaults := vaultWith("zim-wikem", "zim-nhs", "kiwix-serve")
	vaults.installed["/v"] = []string{"zim-wikem", "zim-nhs", "kiwix-serve"}
	var synced []string
	c := newTestServer(t, syncDeps(vaults, &synced))
	d := c.open("/v")
	c.do("POST", "/api/drafts/"+d.ID+"/updates", `{"rev":`+strconv.Itoa(d.Rev)+`,"ids":["zim-nhs"],"on":true}`, &d)
	d, _ = c.change(d, false, "zim-nhs")
	if len(d.Updates) != 0 {
		t.Fatalf("an unselected item keeps its staged update: %v", d.Updates)
	}
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":`+strconv.Itoa(d.Rev)+`}`, nil); code != 200 {
		t.Fatalf("sync: %d", code)
	}
	waitState(t, c.srv.jobs, "/v", "done")
	if !slices.Equal(synced, []string{"/v"}) {
		t.Fatalf("sync got %v, want no update of the removed item", synced)
	}
}

func TestSyncRefusesOutsideChange(t *testing.T) {
	vaults := vaultWith("zim-wikem", "kiwix-serve")
	var synced []string
	c := newTestServer(t, syncDeps(vaults, &synced))
	d, _ := c.change(c.open("/v"), true, "zim-nhs")
	vaults.edit(context.Background(), "/v", func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "cli-added")
		return nil
	})
	code, body := c.doRaw("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":`+strconv.Itoa(d.Rev)+`}`, nil)
	var conflict struct{ Outside []string }
	json.Unmarshal(body, &conflict)
	if code != 409 || !slices.Equal(conflict.Outside, []string{"cli-added"}) {
		t.Fatalf("sync: %d %s", code, body)
	}
	m, _ := vaults.load("/v")
	if slices.Contains(m.Desired.Items, "zim-nhs") || len(synced) != 0 {
		t.Fatalf("the conflicting sync wrote %v / ran %v", m.Desired.Items, synced)
	}
}

func TestSyncRefusesStaleRev(t *testing.T) {
	var synced []string
	c := newTestServer(t, syncDeps(vaultWith("zim-wikem"), &synced))
	d := c.open("/v")
	c.change(d, true, "zim-nhs")
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":1}`, nil); code != 409 {
		t.Fatalf("got %d, want 409", code)
	}
}

func TestSyncWithoutTargetIsRefused(t *testing.T) {
	var synced []string
	c := newTestServer(t, syncDeps(vaultWith(), &synced))
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":1}`, nil); code != 409 {
		t.Fatalf("got %d, want 409", code)
	}
}

func TestSyncCreatesANewVaultAtItsTarget(t *testing.T) {
	vaults := vaultWith()
	var synced []string
	deps := syncDeps(vaults, &synced)
	var inited []string
	deps.Init = func(_ context.Context, root string, items []string, preset, region string, platforms []string) error {
		inited = append(append([]string{root, preset, region}, platforms...), items...)
		m := manifest.New("new")
		m.Desired.Items = items
		vaults.mu.Lock()
		vaults.manifests[root] = m
		vaults.mu.Unlock()
		return nil
	}
	c := newTestServer(t, deps)
	target := filepath.Join(t.TempDir(), "svalbard")
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32","region":"default","platforms":["macos-arm64"]}`, &d)
	c.do("POST", "/api/drafts/"+d.ID+"/target", `{"rev":1,"target":"`+target+`"}`, &d)
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":2}`, nil); code != 200 {
		t.Fatalf("sync: %d", code)
	}
	waitState(t, c.srv.jobs, target, "done")
	want := []string{target, "default-32", "default", "macos-arm64", "kiwix-serve", "zim-wikem"}
	if !slices.Equal(inited, want) || !slices.Equal(synced, []string{target}) {
		t.Fatalf("init %v sync %v", inited, synced)
	}
	recents, _ := c.store.Recents()
	if len(recents) != 1 || recents[0].Root != target || recents[0].Label != "new" {
		t.Fatalf("recents %+v, want the created vault under its name", recents)
	}
	var again DraftView
	if code := c.do("POST", "/api/drafts/open", `{"root":"`+target+`"}`, &again); code != 200 || again.New {
		t.Fatalf("the created vault's draft: %d new=%v", code, again.New)
	}
}

func TestSyncChecksANewTargetsDisk(t *testing.T) {
	var synced []string
	c := newTestServer(t, syncDeps(vaultWith(), &synced))
	target := filepath.Join(t.TempDir(), "svalbard")
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	c.do("POST", "/api/drafts/"+d.ID+"/target", `{"rev":1,"target":"`+target+`"}`, &d)
	old := inspectFS
	inspectFS = func(path string) (volumes.Info, error) {
		info, err := old(path)
		// Unplugged: the path falls through to another disk. A mount point
		// no disk has, since on a Linux runner the test's folder is on /.
		info.MountPoint = "/unplugged-target"
		return info, err
	}
	t.Cleanup(func() { inspectFS = old })
	if code := c.do("POST", "/api/jobs", `{"draft":"`+d.ID+`","kind":"sync","rev":2}`, nil); code != 409 {
		t.Fatalf("got %d, want 409", code)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("the target was written on the wrong disk")
	}
}

func TestJobKeepsTheRequestThatStartedIt(t *testing.T) {
	var synced []string
	c := newTestServer(t, syncDeps(vaultWith("zim-wikem"), &synced))
	d := c.open("/v")
	body := `{"draft":"` + d.ID + `","kind":"sync","rev":1}`
	c.do("POST", "/api/jobs", body, nil)
	waitState(t, c.srv.jobs, "/v", "done")
	var job JobView
	if code := c.do("GET", "/api/jobs?root=/v", "", &job); code != 200 {
		t.Fatalf("job: %d", code)
	}
	var got, want map[string]any
	json.Unmarshal(job.Request, &got)
	json.Unmarshal([]byte(body), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("request %s, want %s", job.Request, body)
	}
}

func TestPlatformChangeReachesADraftWithStagedChanges(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	deps := testDeps(vaults)
	deps.SetPlatforms = func(ctx context.Context, root string, platforms []string, _ apply.ProgressFunc, _ commands.IndexReport) error {
		_, err := vaults.edit(ctx, root, func(m *manifest.Manifest) error {
			m.Desired.Options.HostPlatforms = platforms
			return nil
		})
		return err
	}
	c := newTestServer(t, deps)
	d, _ := c.change(c.open("/v"), true, "zim-nhs") // a staged change
	if code := c.do("POST", "/api/jobs", `{"root":"/v","kind":"platforms","platforms":["linux-arm64"]}`, nil); code != 200 {
		t.Fatalf("platforms: %d", code)
	}
	waitState(t, c.srv.jobs, "/v", "done")
	c.do("GET", "/api/drafts/"+d.ID, "", &d)
	if !slices.Equal(d.Platforms, []string{"linux-arm64"}) || !slices.Contains(d.Items, "zim-nhs") {
		t.Fatalf("draft after the platform change: platforms %v items %v", d.Platforms, d.Items)
	}
}

func TestImportIndexesTheNewFile(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem"))
	var steps []string
	deps.Import = func(context.Context, string, string) (string, error) {
		steps = append(steps, "import")
		return "local:manual.pdf", nil
	}
	deps.Index = func(_ context.Context, root string, _ commands.IndexReport) error {
		steps = append(steps, "index "+root)
		return nil
	}
	c := newTestServer(t, deps)
	c.open("/v")
	file := filepath.Join(t.TempDir(), "manual.pdf")
	os.WriteFile(file, []byte("%PDF"), 0o644)
	if code := c.do("POST", "/api/jobs", `{"root":"/v","kind":"import","source":"`+file+`"}`, nil); code != 200 {
		t.Fatalf("import: %d", code)
	}
	waitState(t, c.srv.jobs, "/v", "done")
	if !slices.Equal(steps, []string{"import", "index /v"}) {
		t.Fatalf("steps %v, want the import then the vault's indexing", steps)
	}
}

func TestImportOfAMissingFileIsRefused(t *testing.T) {
	deps := testDeps(vaultWith())
	deps.Import = func(context.Context, string, string) (string, error) {
		t.Error("import ran for a file that does not exist")
		return "", nil
	}
	c := newTestServer(t, deps)
	c.open("/v")
	if code := c.do("POST", "/api/jobs", `{"root":"/v","kind":"import","source":"/nonexistent/file.pdf"}`, nil); code != 400 {
		t.Fatalf("got %d, want 400", code)
	}
}

func TestCreateWritesTheVaultWithoutDownloading(t *testing.T) {
	vaults := vaultWith()
	var synced []string
	deps := syncDeps(vaults, &synced)
	var inited []string
	deps.Init = func(_ context.Context, root string, items []string, preset, region string, platforms []string) error {
		inited = append([]string{root}, items...)
		m := manifest.New("new")
		m.Desired.Items = items
		vaults.mu.Lock()
		vaults.manifests[root] = m
		vaults.mu.Unlock()
		return nil
	}
	c := newTestServer(t, deps)
	target := filepath.Join(t.TempDir(), "svalbard")
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	c.do("POST", "/api/drafts/"+d.ID+"/target", `{"rev":1,"target":"`+target+`"}`, &d)
	var created DraftView
	if code := c.do("POST", "/api/drafts/"+d.ID+"/create", `{"rev":2}`, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if !slices.Equal(inited, []string{target, "kiwix-serve", "zim-wikem"}) {
		t.Fatalf("init %v", inited)
	}
	if len(synced) != 0 {
		t.Fatalf("creating downloaded: %v", synced)
	}
	if created.New || created.Root != target || created.ID == d.ID {
		t.Fatalf("created draft %+v, want the vault's own draft", created)
	}
	// What was chosen is still to download, as the vault's pending changes.
	if created.States["zim-wikem"].State != "add" || created.Changes == 0 {
		t.Fatalf("after create: states %+v changes %d", created.States, created.Changes)
	}
}

func TestCreateRefusesStaleRevAndMissingTarget(t *testing.T) {
	var synced []string
	c := newTestServer(t, syncDeps(vaultWith(), &synced))
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	if code := c.do("POST", "/api/drafts/"+d.ID+"/create", `{"rev":1}`, nil); code != 409 {
		t.Fatalf("no target: %d, want 409", code)
	}
	c.do("POST", "/api/drafts/"+d.ID+"/target", `{"rev":1,"target":"`+filepath.Join(t.TempDir(), "svalbard")+`"}`, &d)
	if code := c.do("POST", "/api/drafts/"+d.ID+"/create", `{"rev":1}`, nil); code != 409 {
		t.Fatalf("stale rev: %d, want 409", code)
	}
}

func TestEditsMadeWhileAVaultIsCreatedStayStaged(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	d := &draft{ID: "n-1", New: true, Rev: 3, Explicit: map[string]bool{"zim-wikem": true, "zim-nhs": true}, Updates: map[string]bool{}}
	c.srv.drafts[d.ID] = d
	// Create wrote the selection it reviewed; another tab added zim-nhs since.
	c.srv.adopt(d, "/v", []string{"zim-wikem"})
	if !d.Edited || !slices.Equal(d.Base, []string{"zim-wikem"}) {
		t.Fatalf("draft after create: edited %v base %v, want the later addition still staged", d.Edited, d.Base)
	}
}

// With nothing staged, a sync still applies: that is how the drive gets this
// computer's Svalbard ("Update Svalbard on the drive").
func TestSyncWithNothingStagedStillApplies(t *testing.T) {
	var synced []string
	vaults := vaultWith("zim-wikem", "kiwix-serve")
	vaults.installed["/v"] = []string{"zim-wikem", "kiwix-serve"}
	c := newTestServer(t, syncDeps(vaults, &synced))
	d := c.open("/v")
	if d.Changes != 0 {
		t.Fatalf("setup: %d changes", d.Changes)
	}
	if code := c.do("POST", "/api/jobs", fmt.Sprintf(`{"draft":%q,"kind":"sync","rev":%d}`, d.ID, d.Rev), nil); code != 200 {
		t.Fatalf("sync with nothing staged: %d", code)
	}
	for deadline := time.Now().Add(2 * time.Second); len(synced) == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
	}
	if len(synced) == 0 || synced[0] != "/v" {
		t.Fatalf("synced %v, want the vault applied", synced)
	}
}
