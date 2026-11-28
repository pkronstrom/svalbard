package configurator

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/commands"
	"github.com/pkronstrom/svalbard/host-cli/internal/manifest"
)

const testKey = "test-session-key"

// fakeVaults keeps manifests in memory and edits them the way
// commands.EditDesired does.
type fakeVaults struct {
	mu        sync.Mutex
	manifests map[string]manifest.Manifest
	inits     int
}

func (f *fakeVaults) load(root string) (manifest.Manifest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.manifests[root]
	if !ok {
		return manifest.Manifest{}, io.ErrUnexpectedEOF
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
}

func newTestServer(t *testing.T, deps Deps) *testClient {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil)
	s := New(deps, testKey)
	ts.Config.Handler = s.Handler(ts.Listener.Addr().String())
	ts.Start()
	t.Cleanup(ts.Close)
	return &testClient{t, ts, s}
}

// do sends a same-origin request with the session key unless headers
// override them, and decodes a JSON reply into out when given.
func (c *testClient) do(method, path, body string, out any, headers ...string) int {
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
	if out != nil && res.StatusCode < 300 {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			c.t.Fatalf("%s %s: decoding reply: %v", method, path, err)
		}
	}
	return res.StatusCode
}

func vaultWith(items ...string) *fakeVaults {
	m := manifest.New("vault")
	m.Desired.Items = items
	return &fakeVaults{manifests: map[string]manifest.Manifest{"/v": m}}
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
	if code := c.do("POST", "/api/vaults/open", `{"root":"/v"}`, nil, "Origin", "https://evil.example"); code != 403 {
		t.Fatalf("got %d, want 403", code)
	}
}

func TestOpenVaultMarksAutomaticItems(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem", "kiwix-serve")))
	var d DraftView
	if code := c.do("POST", "/api/vaults/open", `{"root":"/v"}`, &d); code != 200 {
		t.Fatalf("open: %d", code)
	}
	if !slices.Equal(d.Explicit, []string{"zim-wikem"}) || !slices.Equal(d.Auto, []string{"kiwix-serve"}) {
		t.Fatalf("explicit %v auto %v", d.Explicit, d.Auto)
	}
	if d.Rev != 1 {
		t.Fatalf("rev %d", d.Rev)
	}
}

func TestStaleRevisionIsRefused(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem")))
	var d DraftView
	c.do("POST", "/api/vaults/open", `{"root":"/v"}`, &d)
	if code := c.do("POST", "/api/draft", `{"root":"/v","rev":1,"ids":["zim-nhs"],"on":true}`, &d); code != 200 || d.Rev != 2 {
		t.Fatalf("first change: %d rev %d", code, d.Rev)
	}
	if code := c.do("POST", "/api/draft", `{"root":"/v","rev":1,"ids":["zim-other"],"on":true}`, nil); code != 409 {
		t.Fatalf("stale change: got %d, want 409", code)
	}
}

func TestRemovingTheLastUserDropsTheDependency(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith("zim-wikem", "kiwix-serve")))
	var d DraftView
	c.do("POST", "/api/vaults/open", `{"root":"/v"}`, &d)
	c.do("POST", "/api/draft", `{"root":"/v","rev":1,"ids":["zim-wikem"],"on":false}`, &d)
	if len(d.Items) != 0 {
		t.Fatalf("items %v, want none", d.Items)
	}
}

func TestSaveAfterOutsideEditConflicts(t *testing.T) {
	vaults := vaultWith("zim-wikem", "kiwix-serve")
	c := newTestServer(t, testDeps(vaults))
	var d DraftView
	c.do("POST", "/api/vaults/open", `{"root":"/v"}`, &d)
	c.do("POST", "/api/draft", `{"root":"/v","rev":1,"ids":["zim-nhs"],"on":true}`, &d)
	// A terminal adds an item meanwhile.
	vaults.edit(context.Background(), "/v", func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "cli-added")
		return nil
	})
	req, _ := http.NewRequest("POST", c.server.URL+"/api/draft/save", strings.NewReader(`{"root":"/v","rev":2}`))
	req.Header.Set("X-Svalbard-Key", testKey)
	req.Header.Set("Origin", c.server.URL)
	res, err := c.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var conflict struct{ Outside []string }
	json.NewDecoder(res.Body).Decode(&conflict)
	if res.StatusCode != 409 || !slices.Equal(conflict.Outside, []string{"cli-added"}) {
		t.Fatalf("save: %d %v", res.StatusCode, conflict.Outside)
	}
	m, _ := vaults.load("/v")
	if slices.Contains(m.Desired.Items, "zim-nhs") {
		t.Fatal("the conflicting save was written")
	}
	if code := c.do("POST", "/api/draft/rebase", `{"root":"/v","rev":2}`, &d); code != 200 {
		t.Fatalf("rebase: %d", code)
	}
	if !slices.Contains(d.Items, "cli-added") || !slices.Contains(d.Items, "zim-nhs") {
		t.Fatalf("rebased items %v", d.Items)
	}
	if code := c.do("POST", "/api/draft/save", `{"root":"/v","rev":3}`, &d); code != 200 {
		t.Fatalf("save after rebase: %d", code)
	}
	m, _ = vaults.load("/v")
	if !slices.Contains(m.Desired.Items, "zim-nhs") || !slices.Contains(m.Desired.Items, "cli-added") {
		t.Fatalf("saved %v", m.Desired.Items)
	}
}

func TestNewVaultDraftWritesNothing(t *testing.T) {
	vaults := vaultWith()
	c := newTestServer(t, testDeps(vaults))
	var d DraftView
	body := `{"target":"/new","preset":"default-32","region":"default","platforms":["macos-arm64"],"items":["zim-wikem"]}`
	if code := c.do("POST", "/api/vaults/new", body, &d); code != 200 {
		t.Fatalf("new: %d", code)
	}
	if !d.New || !slices.Equal(d.Items, []string{"kiwix-serve", "zim-wikem"}) {
		t.Fatalf("draft %+v", d)
	}
	c.do("POST", "/api/draft", `{"root":"/new","rev":1,"ids":["zim-nhs"],"on":true}`, &d)
	if vaults.inits != 0 {
		t.Fatal("editing a new vault's draft initialized it")
	}
	if code := c.do("POST", "/api/draft/save", `{"root":"/new","rev":2}`, nil); code != 409 {
		t.Fatalf("saving a vault that does not exist yet: got %d, want 409", code)
	}
}

func TestReopeningAVaultPicksUpOutsideChanges(t *testing.T) {
	vaults := vaultWith("zim-wikem")
	c := newTestServer(t, testDeps(vaults))
	var d DraftView
	c.do("POST", "/api/vaults/open", `{"root":"/v"}`, &d)
	vaults.edit(context.Background(), "/v", func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "cli-added")
		return nil
	})
	c.do("POST", "/api/vaults/open", `{"root":"/v"}`, &d)
	if !slices.Contains(d.Items, "cli-added") || d.Unsaved {
		t.Fatalf("reopened draft %v (unsaved %v), want the terminal's addition and nothing unsaved", d.Items, d.Unsaved)
	}
	vaults.edit(context.Background(), "/v", func(m *manifest.Manifest) error {
		m.Desired.Items = append(m.Desired.Items, "cli-second")
		return nil
	})
	c.do("GET", "/api/draft?root=/v", "", &d)
	if !slices.Contains(d.Items, "cli-second") {
		t.Fatalf("reloaded draft %v lacks the second addition", d.Items)
	}
}
