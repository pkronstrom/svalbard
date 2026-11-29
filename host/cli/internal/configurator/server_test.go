package configurator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/apply"
	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
	"github.com/pkronstrom/svalbard/host/cli/internal/volumes"
	"github.com/pkronstrom/svalbard/lib/bintree"
)

const testKey = "test-session-key"

// fakeVaults keeps manifests in memory and edits them the way
// commands.EditDesired does.
type fakeVaults struct {
	mu        sync.Mutex
	manifests map[string]manifest.Manifest
	installed map[string][]string
	inits     int
}

func (f *fakeVaults) load(root string) (manifest.Manifest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.manifests[root]
	if !ok {
		return manifest.Manifest{}, fs.ErrNotExist
	}
	m.Desired.Items = slices.Clone(m.Desired.Items)
	return m, nil
}

func (f *fakeVaults) edit(_ context.Context, root string, edit func(*manifest.Manifest) error) (manifest.Manifest, error) {
	m, err := f.load(root)
	if err != nil {
		return m, err
	}
	if err := edit(&m); err != nil {
		return m, err
	}
	f.mu.Lock()
	f.manifests[root] = m
	f.mu.Unlock()
	return m, nil
}

// presets are the fake catalog's presets and their items.
var presets = map[string][]string{"default-32": {"zim-wikem"}, "default-128": {"zim-wikem", "zim-wikipedia"}}

func testDeps(f *fakeVaults) Deps {
	return Deps{
		Load: f.load,
		Edit: f.edit,
		// A ZIM needs kiwix-serve.
		Resolve: func(ids map[string]bool) (map[string]bool, []string) {
			auto := map[string]bool{}
			for id := range ids {
				if strings.HasPrefix(id, "zim-") && !ids["kiwix-serve"] {
					auto["kiwix-serve"] = true
				}
			}
			return auto, nil
		},
		Needs: func(ids []string) map[string][]string {
			needs := map[string][]string{}
			for _, id := range ids {
				if strings.HasPrefix(id, "zim-") {
					needs["kiwix-serve"] = append(needs["kiwix-serve"], id)
				}
			}
			return needs
		},
		Installed: func(root string) (map[string]bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return setOf(f.installed[root]), nil
		},
		Preset: func(name string) ([]string, error) {
			items, ok := presets[name]
			if !ok {
				return nil, io.ErrUnexpectedEOF
			}
			return items, nil
		},
		Draft: func(root string, m manifest.Manifest, items, platforms []string) commands.DraftPlan {
			return commands.DraftPlan{FreeGB: 10}
		},
		Init: func(context.Context, string, []string, string, string, []string) error {
			f.mu.Lock()
			f.inits++
			f.mu.Unlock()
			return nil
		},
	}
}

type testClient struct {
	t      *testing.T
	server *httptest.Server
	srv    *Server
	store  *Store
}

func newTestServer(t *testing.T, deps Deps) *testClient {
	t.Helper()
	return newTestServerWithStore(t, deps, NewStore(t.TempDir()))
}

func newTestServerWithStore(t *testing.T, deps Deps, store *Store) *testClient {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil)
	s := New(deps, testKey, store)
	ts.Config.Handler = s.Handler(ts.Listener.Addr().String())
	ts.Start()
	t.Cleanup(ts.Close)
	return &testClient{t, ts, s, store}
}

// do sends a same-origin request with the session key unless headers
// override them, and decodes a JSON reply into out when given.
func (c *testClient) do(method, path, body string, out any, headers ...string) int {
	c.t.Helper()
	code, _ := c.doRaw(method, path, body, out, headers...)
	return code
}

// doRaw is do that also returns the reply body.
func (c *testClient) doRaw(method, path, body string, out any, headers ...string) (int, []byte) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.server.URL+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("X-Svalbard-Key", testKey)
	req.Header.Set("Content-Type", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Origin", c.server.URL)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
			continue
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.server.Client().Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode < 300 {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: decoding reply: %v", method, path, err)
		}
	}
	return res.StatusCode, data
}

// open opens root's draft.
func (c *testClient) open(root string) DraftView {
	c.t.Helper()
	var d DraftView
	if code := c.do("POST", "/api/drafts/open", `{"root":"`+root+`"}`, &d); code != 200 {
		c.t.Fatalf("open %s: %d", root, code)
	}
	return d
}

// change ticks or unticks ids in the draft at its revision.
func (c *testClient) change(d DraftView, on bool, ids ...string) (DraftView, int) {
	c.t.Helper()
	body, _ := json.Marshal(map[string]any{"rev": d.Rev, "ids": ids, "on": on})
	var next DraftView
	code := c.do("POST", "/api/drafts/"+d.ID+"/items", string(body), &next)
	return next, code
}

func vaultWith(items ...string) *fakeVaults {
	m := manifest.New("vault")
	m.Desired.Items = items
	return &fakeVaults{manifests: map[string]manifest.Manifest{"/v": m}, installed: map[string][]string{}}
}

func TestRejectsForeignHost(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	if code := c.do("GET", "/api/state", "", nil, "Host", "evil.example:80"); code != 400 {
		t.Fatalf("got %d, want 400", code)
	}
}

func TestRejectsMissingSessionKey(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	if code := c.do("GET", "/api/state", "", nil, "X-Svalbard-Key", "wrong"); code != 401 {
		t.Fatalf("got %d, want 401", code)
	}
}

func TestRejectsForeignOrigin(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	if code := c.do("POST", "/api/drafts/open", `{"root":"/v"}`, nil, "Origin", "https://evil.example"); code != 403 {
		t.Fatalf("got %d, want 403", code)
	}
}

func TestOpenVaultMarksAutomaticItems(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem", "kiwix-serve")))
	d := c.open("/v")
	if !slices.Equal(d.Explicit, []string{"zim-wikem"}) || !slices.Equal(d.Auto, []string{"kiwix-serve"}) {
		t.Fatalf("explicit %v auto %v", d.Explicit, d.Auto)
	}
	if d.Rev != 1 || d.ID == "" {
		t.Fatalf("rev %d id %q", d.Rev, d.ID)
	}
}

func TestOpenTwiceReusesTheDraft(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem")))
	d := c.open("/v")
	d, _ = c.change(d, true, "zim-nhs")
	again := c.open("/v")
	if again.ID != d.ID || !slices.Contains(again.Items, "zim-nhs") {
		t.Fatalf("reopened %+v, want the staged draft %s", again, d.ID)
	}
}

func TestStaleRevisionIsRefused(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem")))
	d := c.open("/v")
	next, code := c.change(d, true, "zim-nhs")
	if code != 200 || next.Rev != 2 {
		t.Fatalf("first change: %d rev %d", code, next.Rev)
	}
	if _, code := c.change(d, true, "zim-other"); code != 409 {
		t.Fatalf("stale change: got %d, want 409", code)
	}
}

func TestRemovingTheLastUserDropsTheDependency(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem", "kiwix-serve")))
	d, _ := c.change(c.open("/v"), false, "zim-wikem")
	if len(d.Items) != 0 {
		t.Fatalf("items %v, want none", d.Items)
	}
}

func TestDraftReportsItemStates(t *testing.T) {
	vaults := vaultWith("zim-wikem", "kiwix-serve", "old-model")
	vaults.installed["/v"] = []string{"zim-wikem", "kiwix-serve", "old-model"}
	c := newTestServer(t, testDeps(vaults))
	d, _ := c.change(c.open("/v"), false, "old-model")
	d, _ = c.change(d, true, "zim-nhs")
	want := map[string]string{"zim-wikem": "installed", "kiwix-serve": "installed", "old-model": "remove", "zim-nhs": "add"}
	for id, state := range want {
		if d.States[id].State != state {
			t.Errorf("%s: %q, want %q", id, d.States[id].State, state)
		}
	}
	if d.Changes != 2 {
		t.Errorf("changes %d, want 2", d.Changes)
	}
}

func TestStagingWritesNothing(t *testing.T) {
	vaults := vaultWith("zim-wikem", "kiwix-serve")
	vaults.installed["/v"] = []string{"zim-wikem", "kiwix-serve"}
	before, _ := vaults.load("/v")
	c := newTestServer(t, testDeps(vaults))
	d, _ := c.change(c.open("/v"), true, "zim-nhs")
	d, _ = c.change(d, false, "zim-wikem")
	if code := c.do("POST", "/api/drafts/"+d.ID+"/updates", `{"rev":`+strconv.Itoa(d.Rev)+`,"ids":["kiwix-serve"],"on":true}`, &d); code != 200 {
		t.Fatalf("staging an update: %d", code)
	}
	after, _ := vaults.load("/v")
	if !slices.Equal(before.Desired.Items, after.Desired.Items) {
		t.Fatalf("staging wrote %v over %v", after.Desired.Items, before.Desired.Items)
	}
	if !slices.Equal(d.Updates, []string{"kiwix-serve"}) {
		t.Fatalf("staged updates %v", d.Updates)
	}
}

func TestDraftSurvivesAServerRestart(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	store := NewStore(t.TempDir())
	c := newTestServerWithStore(t, testDeps(vaults), store)
	d, _ := c.change(c.open("/v"), true, "zim-nhs")
	restarted := newTestServerWithStore(t, testDeps(vaults), store)
	var again DraftView
	if code := restarted.do("GET", "/api/drafts/"+d.ID, "", &again); code != 200 {
		t.Fatalf("after restart: %d", code)
	}
	if !slices.Contains(again.Items, "zim-nhs") || again.Rev != d.Rev {
		t.Fatalf("after restart %+v, want the staged change at rev %d", again, d.Rev)
	}
}

func TestRebaseKeepsBoth(t *testing.T) {
	vaults := vaultWith("zim-wikem", "kiwix-serve")
	c := newTestServer(t, testDeps(vaults))
	d, _ := c.change(c.open("/v"), true, "zim-nhs")
	// A terminal adds an item meanwhile.
	vaults.edit(context.Background(), "/v", func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "cli-added")
		return nil
	})
	if code := c.do("POST", "/api/drafts/"+d.ID+"/rebase", `{"rev":`+strconv.Itoa(d.Rev)+`}`, &d); code != 200 {
		t.Fatalf("rebase: %d", code)
	}
	if !slices.Contains(d.Items, "cli-added") || !slices.Contains(d.Items, "zim-nhs") {
		t.Fatalf("rebased items %v", d.Items)
	}
}

func TestReopeningAVaultPicksUpOutsideChanges(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	vaults.installed["/v"] = []string{"zim-wikem", "kiwix-serve"}
	c := newTestServer(t, testDeps(vaults))
	d := c.open("/v")
	vaults.edit(context.Background(), "/v", func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "cli-added")
		return nil
	})
	d = c.open("/v")
	if !slices.Contains(d.Items, "cli-added") || d.Changes != 1 {
		t.Fatalf("reopened draft %v (changes %d), want the terminal's addition as the only change from the drive", d.Items, d.Changes)
	}
	vaults.edit(context.Background(), "/v", func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "cli-second")
		return nil
	})
	c.do("GET", "/api/drafts/"+d.ID, "", &d)
	if !slices.Contains(d.Items, "cli-second") {
		t.Fatalf("reloaded draft %v lacks the second addition", d.Items)
	}
}

func TestNewDraftNeedsNoTarget(t *testing.T) {
	vaults := vaultWith()
	c := newTestServer(t, testDeps(vaults))
	var d DraftView
	if code := c.do("POST", "/api/drafts/new", `{"preset":"default-32","region":"default","platforms":["macos-arm64"]}`, &d); code != 200 {
		t.Fatalf("new: %d", code)
	}
	if !d.New || d.Root != "" || !slices.Equal(d.Items, []string{"kiwix-serve", "zim-wikem"}) {
		t.Fatalf("draft %+v", d)
	}
	if vaults.inits != 0 {
		t.Fatal("a new draft initialized a vault")
	}
}

func TestEditionReplacesExplicitItems(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32","region":"default"}`, &d)
	d, _ = c.change(d, true, "extra")
	if code := c.do("POST", "/api/drafts/"+d.ID+"/edition", `{"rev":`+strconv.Itoa(d.Rev)+`,"preset":"default-128"}`, &d); code != 200 {
		t.Fatalf("edition: %d", code)
	}
	if !slices.Equal(d.Explicit, []string{"zim-wikem", "zim-wikipedia"}) || d.Preset != "default-128" {
		t.Fatalf("after edition: explicit %v preset %q", d.Explicit, d.Preset)
	}
}

func TestEditionOfAnExistingVaultIsRefused(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem")))
	d := c.open("/v")
	if code := c.do("POST", "/api/drafts/"+d.ID+"/edition", `{"rev":1,"preset":"default-128"}`, nil); code != 409 {
		t.Fatalf("got %d, want 409", code)
	}
}

func TestTargetIsCheckedAndRecorded(t *testing.T) {
	vaults := vaultWith()
	c := newTestServer(t, testDeps(vaults))
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	if code := c.do("POST", "/api/drafts/"+d.ID+"/target", `{"rev":1,"target":"relative/dir"}`, nil); code != 400 {
		t.Fatalf("relative target: %d, want 400", code)
	}
	target := t.TempDir() + "/svalbard"
	if code := c.do("POST", "/api/drafts/"+d.ID+"/target", `{"rev":1,"target":"`+target+`"}`, &d); code != 200 {
		t.Fatalf("target: %d", code)
	}
	if d.Root != target || d.Target.Path != target {
		t.Fatalf("root %q target %+v", d.Root, d.Target)
	}
}

func TestDiscardDeletesTheStoredDraft(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem")))
	d, _ := c.change(c.open("/v"), true, "zim-nhs")
	if code := c.do("POST", "/api/drafts/"+d.ID+"/discard", `{}`, nil); code != 200 {
		t.Fatalf("discard: %d", code)
	}
	if code := c.do("GET", "/api/drafts/"+d.ID, "", nil); code != 404 {
		t.Fatalf("discarded draft still served: %d", code)
	}
	if stored, _ := c.store.LoadDrafts(); len(stored) != 0 {
		t.Fatalf("still stored: %v", stored)
	}
}

func TestStateListsResumableDrafts(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	c.do("POST", "/api/drafts/"+d.ID+"/stage", `{"stage":"edition"}`, nil)
	var state struct {
		Drafts []struct{ ID, Stage, Preset string }
	}
	c.do("GET", "/api/state", "", &state)
	if len(state.Drafts) != 1 || state.Drafts[0].ID != d.ID || state.Drafts[0].Stage != "edition" {
		t.Fatalf("drafts %+v", state.Drafts)
	}
}

func TestStateListsRecentVaults(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem"))
	deps.Summary = func(root string) (commands.VaultSummary, error) {
		return commands.VaultSummary{Root: root, Name: "vault", Desired: 1, Realized: 1, UsedGB: 2}, nil
	}
	c := newTestServer(t, deps)
	c.open("/v")
	c.store.TouchRecent("/gone", "Unplugged")
	var state struct {
		Recents []struct {
			Root      string
			Available bool
			Items     int
		}
	}
	c.do("GET", "/api/state", "", &state)
	got := map[string]bool{}
	for _, r := range state.Recents {
		got[r.Root] = r.Available
		if r.Root == "/v" && r.Items != 1 {
			t.Errorf("the connected vault reports %d items, want 1", r.Items)
		}
	}
	if len(got) != 2 || !got["/v"] || got["/gone"] {
		t.Fatalf("recents %+v", state.Recents)
	}
}

func TestNewDraftDefaultsToThisComputer(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	var d DraftView
	c.do("POST", "/api/drafts/new", `{}`, &d)
	if !slices.Equal(d.Platforms, []string{bintree.Platform()}) || d.Region != "default" {
		t.Fatalf("platforms %v region %q", d.Platforms, d.Region)
	}
}

func TestBrowseListsFolders(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "Documents"), 0o755)
	os.Mkdir(filepath.Join(dir, ".hidden"), 0o755)
	os.MkdirAll(filepath.Join(dir, "stick", "svalbard"), 0o755)
	os.WriteFile(filepath.Join(dir, "stick", "svalbard", "manifest.yaml"), []byte("version: 2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	var got struct {
		Path, Parent string
		Entries      []struct {
			Name, Path string
			Vault      bool
		}
	}
	if code := c.do("GET", "/api/browse?path="+dir, "", &got); code != 200 {
		t.Fatalf("browse: %d", code)
	}
	var names []string
	for _, e := range got.Entries {
		names = append(names, e.Name)
	}
	if got.Path != dir || got.Parent != filepath.Dir(dir) || !slices.Equal(names, []string{"Documents", "stick"}) {
		t.Fatalf("listing %+v", got)
	}
	var inner struct {
		Entries []struct {
			Name  string
			Vault bool
		}
	}
	c.do("GET", "/api/browse?path="+filepath.Join(dir, "stick"), "", &inner)
	if len(inner.Entries) != 1 || !inner.Entries[0].Vault {
		t.Fatalf("a folder holding a vault is not marked: %+v", inner.Entries)
	}
	var hidden struct{ Entries []struct{ Name string } }
	c.do("GET", "/api/browse?hidden=1&path="+dir, "", &hidden)
	if len(hidden.Entries) != 3 || hidden.Entries[0].Name != ".hidden" {
		t.Fatalf("with hidden folders: %+v", hidden.Entries)
	}
	if code := c.do("GET", "/api/browse?path=relative", "", nil); code != 400 {
		t.Fatalf("relative path: %d, want 400", code)
	}
}

func TestStateReportsHowMuchAVaultTakes(t *testing.T) {
	drive := t.TempDir()
	os.MkdirAll(filepath.Join(drive, "svalbard"), 0o755)
	os.WriteFile(filepath.Join(drive, "svalbard", "manifest.yaml"), []byte("version: 2\n"), 0o644)
	deps := testDeps(vaultWith())
	deps.Volumes = func() []volumes.Volume { return []volumes.Volume{{Path: drive, Name: "STICK", FreeGB: 2000}} }
	deps.Summary = func(root string) (commands.VaultSummary, error) {
		return commands.VaultSummary{Root: root, Name: "svalbard", Realized: 6, UsedGB: 2, FreeGB: 2000}, nil
	}
	c := newTestServer(t, deps)
	var state struct {
		Vaults []struct {
			UsedGB    float64 `json:"used_gb"`
			Installed int
		}
	}
	c.do("GET", "/api/state", "", &state)
	if len(state.Vaults) != 1 || state.Vaults[0].UsedGB != 2 || state.Vaults[0].Installed != 6 {
		t.Fatalf("vaults %+v, want one taking 2 GB", state.Vaults)
	}
}

func TestANewDraftIsPlannedBeforeItHasATarget(t *testing.T) {
	deps := testDeps(vaultWith())
	deps.Draft = func(root string, m manifest.Manifest, items, platforms []string) commands.DraftPlan {
		var plan commands.DraftPlan
		for _, id := range items {
			plan.Detail.Download = append(plan.Detail.Download, commands.PlanItem{ID: id, SizeGB: 1})
		}
		plan.Detail.DownloadGB = float64(len(items))
		plan.FreeGB = 99 // free space where the plan was made: not a target
		return plan
	}
	c := newTestServer(t, deps)
	var d DraftView
	c.do("POST", "/api/drafts/new", `{"preset":"default-32"}`, &d)
	if d.Root != "" || len(d.Plan.Detail.Download) != 2 || d.Plan.Detail.DownloadGB != 2 {
		t.Fatalf("plan without a target: %+v", d.Plan)
	}
	if d.Plan.FreeGB != 0 {
		t.Fatalf("free space %v reported for a vault with no target", d.Plan.FreeGB)
	}
}

func TestRenameSetsTheVaultLabel(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem"))
	var got []string
	deps.SetLabel = func(_ context.Context, root, label string) error { got = append(got, root, label); return nil }
	c := newTestServer(t, deps)
	if code := c.do("POST", "/api/vault/label", `{"root":"/v","label":"Field kit"}`, nil); code != 404 {
		t.Fatalf("renaming a vault that is not open: %d, want 404", code)
	}
	c.open("/v")
	if code := c.do("POST", "/api/vault/label", `{"root":"/v","label":"Field kit"}`, nil); code != 200 {
		t.Fatalf("rename: %d", code)
	}
	if !slices.Equal(got, []string{"/v", "Field kit"}) {
		t.Fatalf("label set as %v", got)
	}
}

func TestOpeningARenamedVaultUsesItsLabel(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	m := vaults.manifests["/v"]
	m.Vault.Label = "Field kit"
	vaults.manifests["/v"] = m
	c := newTestServer(t, testDeps(vaults))
	if d := c.open("/v"); d.Label != "Field kit" {
		t.Fatalf("draft label %q, want the vault's label", d.Label)
	}
}

func TestRevealOpensOnlyOpenVaults(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem"))
	var shown []string
	deps.Reveal = func(path string) error { shown = append(shown, path); return nil }
	c := newTestServer(t, deps)
	if code := c.do("POST", "/api/vault/reveal", `{"root":"/etc"}`, nil); code != 404 || len(shown) != 0 {
		t.Fatalf("revealing a folder that is no open vault: %d %v", code, shown)
	}
	c.open("/v")
	if code := c.do("POST", "/api/vault/reveal", `{"root":"/v"}`, nil); code != 200 || !slices.Equal(shown, []string{"/v"}) {
		t.Fatalf("reveal: %d %v", code, shown)
	}
}

func TestVaultActionsNeedTheVaultOpen(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem"))
	var acted []string
	deps.SetIndexStrategy = func(_ context.Context, root, _ string) error { acted = append(acted, "strategy "+root); return nil }
	deps.OpenAtlas = func(root string) error { acted = append(acted, "atlas "+root); return nil }
	deps.Index = func(_ context.Context, root string, _ commands.IndexReport) error {
		acted = append(acted, "index "+root)
		return nil
	}
	c := newTestServer(t, deps)
	file := filepath.Join(t.TempDir(), "a.pdf")
	os.WriteFile(file, []byte("%PDF"), 0o644)
	for _, root := range []string{"/v", ""} {
		for _, call := range [][2]string{
			{"/api/jobs", `{"root":"` + root + `","kind":"index"}`},
			{"/api/jobs", `{"root":"` + root + `","kind":"platforms","platforms":["macos-arm64"]}`},
			{"/api/jobs", `{"root":"` + root + `","kind":"import","source":"` + file + `"}`},
			{"/api/vault/index-strategy", `{"root":"` + root + `","strategy":"none"}`},
			{"/api/vault/atlas", `{"root":"` + root + `"}`},
			{"/api/vaults/eject", `{"root":"` + root + `"}`},
		} {
			if code := c.do("POST", call[0], call[1], nil); code != 404 {
				t.Errorf("%s %s on a vault the page did not open: %d, want 404", call[0], call[1], code)
			}
		}
	}
	if len(acted) != 0 {
		t.Fatalf("acted on unopened vaults: %v", acted)
	}
	c.open("/v")
	if code := c.do("POST", "/api/vault/index-strategy", `{"root":"/v","strategy":"none"}`, nil); code != 200 || !slices.Equal(acted, []string{"strategy /v"}) {
		t.Fatalf("strategy on the open vault: %d %v", code, acted)
	}
}

func TestPickFileAsksTheSystemDialog(t *testing.T) {
	deps := testDeps(vaultWith())
	deps.PickFile = nil
	c := newTestServer(t, deps)
	if code := c.do("POST", "/api/pick-file", `{}`, nil); code != 501 {
		t.Fatalf("without a system dialog: %d, want 501 so the page asks for a path", code)
	}

	chosen := "/Users/you/manual.pdf"
	deps.PickFile = func(ctx context.Context, prompt string) (string, error) { return chosen, nil }
	c = newTestServer(t, deps)
	var out struct{ Path string }
	if code := c.do("POST", "/api/pick-file", `{}`, &out); code != 200 || out.Path != chosen {
		t.Fatalf("pick: %d %q", code, out.Path)
	}
	chosen = "" // cancelled
	if code := c.do("POST", "/api/pick-file", `{}`, &out); code != 200 || out.Path != "" {
		t.Fatalf("cancelled pick: %d %q", code, out.Path)
	}
}

func TestVaultReportsItsDisk(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	var out struct {
		Disk struct {
			Name       string  `json:"name"`
			MountPoint string  `json:"mount_point"`
			TotalGB    float64 `json:"total_gb"`
			Shared     bool    `json:"shared"`
		} `json:"disk"`
	}
	c.do("GET", "/api/vault?root="+t.TempDir(), "", &out)
	if out.Disk.MountPoint == "" || out.Disk.TotalGB <= 0 || out.Disk.Name == "" {
		t.Fatalf("disk %+v", out.Disk)
	}
}

// A setting saved while this window's own job holds the vault says so,
// rather than blaming another window for the lock the job holds.
func TestIndexStrategyWaitsForThisWindowsJob(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem"))
	deps.SetIndexStrategy = func(context.Context, string, string) error { return vaultlock.ErrBusy }
	c := newTestServer(t, deps)
	c.open("/v")
	hold := make(chan struct{})
	defer close(hold)
	c.srv.jobs.Start("sync", "/v", func(context.Context, func(Event)) error { <-hold; return nil })
	code, body := c.doRaw("POST", "/api/vault/index-strategy", `{"root":"/v","strategy":"none"}`, nil)
	if code != 409 || !strings.Contains(string(body), ErrJobRunning.Error()) {
		t.Fatalf("got %d %s, want 409 naming this window's job", code, body)
	}
}

// Save writes the staged selection as desired.items without applying it,
// and refuses one that meets a selection changed outside the page.
func TestSaveWritesTheSelectionWithoutApplying(t *testing.T) {
	f := vaultWith("zim-wikem", "kiwix-serve")
	deps := testDeps(f)
	locks := 0
	deps.Lock = func(ctx context.Context, _ string) (context.Context, func(), error) {
		locks++
		return ctx, func() {}, nil
	}
	deps.Sync = func(context.Context, string, []string, apply.ProgressFunc, commands.IndexReport) error {
		t.Fatal("save applied the selection")
		return nil
	}
	c := newTestServer(t, deps)
	d := c.open("/v")
	if d.Unsaved {
		t.Fatal("a freshly opened draft is unsaved")
	}
	d, _ = c.change(d, true, "zim-wikipedia")
	if !d.Unsaved {
		t.Fatal("a ticked item left the draft saved")
	}
	var saved DraftView
	if code := c.do("POST", "/api/drafts/"+d.ID+"/save", fmt.Sprintf(`{"rev":%d}`, d.Rev), &saved); code != 200 {
		t.Fatalf("save: %d", code)
	}
	m, _ := f.load("/v")
	if saved.Unsaved || !sameSet(m.Desired.Items, []string{"zim-wikem", "zim-wikipedia", "kiwix-serve"}) || locks != 1 {
		t.Fatalf("saved %v under %d locks", m.Desired.Items, locks)
	}

	// The CLI adds an item meanwhile; the next save shows it, not overwrites.
	saved, _ = c.change(saved, false, "zim-wikipedia")
	f.mu.Lock()
	outside := f.manifests["/v"]
	outside.Desired.Items = append(slices.Clone(outside.Desired.Items), "zim-other")
	f.manifests["/v"] = outside
	f.mu.Unlock()
	code, body := c.doRaw("POST", "/api/drafts/"+saved.ID+"/save", fmt.Sprintf(`{"rev":%d}`, saved.Rev), nil)
	if code != 409 || !strings.Contains(string(body), "zim-other") {
		t.Fatalf("save over an outside change: %d %s", code, body)
	}
	if m, _ := f.load("/v"); !slices.Contains(m.Desired.Items, "zim-other") {
		t.Fatalf("the outside change was overwritten: %v", m.Desired.Items)
	}
}

// BROWSER names the program that opens the page, as on most Unix systems.
func TestOpenBrowserUsesBROWSER(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "opened")
	script := filepath.Join(dir, "browser")
	os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s' \"$1\" > '"+record+"'\n"), 0o755)
	t.Setenv("BROWSER", script)
	if err := OpenBrowser("/tmp/handoff.html"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(record); string(data) != "/tmp/handoff.html" {
		t.Fatalf("BROWSER opened %q", data)
	}
}

// A vault whose manifest cannot be read says why, on the welcome page and
// when the page acts on it, instead of passing for an unplugged one.
func TestUnreadableVaultReportsItsError(t *testing.T) {
	f := vaultWith("zim-wikem", "kiwix-serve")
	deps := testDeps(f)
	broken := false
	deps.Load = func(root string) (manifest.Manifest, error) {
		if broken {
			return manifest.Manifest{}, errors.New("yaml: line 3: did not find expected key")
		}
		return f.load(root)
	}
	deps.Index = func(context.Context, string, commands.IndexReport) error { return nil }
	c := newTestServer(t, deps)
	c.open("/v")
	broken = true
	code, body := c.doRaw("POST", "/api/jobs", `{"root":"/v","kind":"index"}`, nil)
	if code != 409 || !strings.Contains(string(body), "yaml: line 3") {
		t.Fatalf("job on an unreadable vault: %d %s", code, body)
	}
	var state struct {
		Recents []recentInfo `json:"recents"`
	}
	c.do("GET", "/api/state", "", &state)
	if len(state.Recents) != 1 || !strings.Contains(state.Recents[0].Error, "yaml: line 3") {
		t.Fatalf("recents = %+v", state.Recents)
	}
}

// A selected item with nothing for the vault's computers (a Linux-only tool
// on a Mac vault) is no change to make: the CLI's plan skips it too.
func TestItemForOtherComputersIsNoChange(t *testing.T) {
	deps := testDeps(vaultWith("zim-wikem", "kiwix-serve", "linux-tool"))
	deps.Installed = func(string) (map[string]bool, error) {
		return map[string]bool{"zim-wikem": true, "kiwix-serve": true}, nil
	}
	deps.OtherPlatform = func(_ string, ids, _ []string) []string {
		if slices.Contains(ids, "linux-tool") {
			return []string{"linux-tool"}
		}
		return nil
	}
	c := newTestServer(t, deps)
	d := c.open("/v")
	if st := d.States["linux-tool"].State; st != "other-platform" || d.Changes != 0 {
		t.Fatalf("linux-tool is %q with %d changes, want other-platform and none", st, d.Changes)
	}
}
