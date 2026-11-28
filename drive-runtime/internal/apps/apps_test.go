package apps

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchURLJoinsPathUnderApp(t *testing.T) {
	cases := map[string]string{
		"": "http://localhost:8083/apps/sqliteviz/",
		"index.html#/load?data_url=%2Fdata%2Ffimea.sqlite&data_format=sqlite": "http://localhost:8083/apps/sqliteviz/index.html#/load?data_url=%2Fdata%2Ffimea.sqlite&data_format=sqlite",
		"index.html#/load?data_url=%2Fdata%2Fmy%20data%231.sqlite":            "http://localhost:8083/apps/sqliteviz/index.html#/load?data_url=%2Fdata%2Fmy%20data%231.sqlite",
		"docs/my..notes.html": "http://localhost:8083/apps/sqliteviz/docs/my..notes.html",
	}
	for path, want := range cases {
		got, err := LaunchURL("http://localhost:8083", "sqliteviz", path)
		if err != nil || got != want {
			t.Errorf("LaunchURL(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
}

func TestLaunchURLFillsInOrigin(t *testing.T) {
	launch := "index.html#/load?data_url={origin}%2Fdata%2Fmy%2520data%25231.sqlite&data_format=sqlite"
	want := "http://localhost:8084/apps/sqliteviz/index.html#/load?data_url=http%3A%2F%2Flocalhost%3A8084%2Fdata%2Fmy%2520data%25231.sqlite&data_format=sqlite"
	if got, err := LaunchURL("http://localhost:8084", "sqliteviz", launch); err != nil || got != want {
		t.Errorf("LaunchURL = %q, %v; want %q", got, err, want)
	}
}

// {origin} is always the server's own, escaped, so a launch path can't use
// it to point the page at another host.
func TestLaunchURLOriginStaysOnServer(t *testing.T) {
	for _, launch := range []string{
		"{origin}",
		"{origin}/x",
		"{origin}//evil.example/",
		"{origin}%2F%2Fevil.example",
		"index.html#{origin}@evil.example",
	} {
		got, err := LaunchURL("http://localhost:8083", "sqliteviz", launch)
		if err != nil {
			continue
		}
		u, perr := url.Parse(got)
		if perr != nil || u.Scheme != "http" || u.Host != "localhost:8083" || !strings.HasPrefix(got, "http://localhost:8083/apps/sqliteviz/") {
			t.Errorf("LaunchURL(%q) = %q; want it on localhost:8083 under the app", launch, got)
		}
	}
	if got, err := LaunchURL("http://localhost:8083", "sqliteviz", "{origin}%2F..%2F.svalbard"); err == nil {
		t.Errorf("LaunchURL with a .. after {origin} = %q; want an error", got)
	}
}

func TestLaunchURLRefusesEscapes(t *testing.T) {
	for _, path := range []string{
		"//evil.example/",
		"javascript:alert(1)",
		"../../.svalbard/x",
		"/abs",
		`\\evil.example\x`,
		`..\..\.svalbard\x`,
		"%2e%2e/%2e%2e/.svalbard/x",
		"index.html#/load?data_url=%2Fdata%2F..%2F.svalbard%2Frecipes.json",
		"index.html#/load?data_url=..",
		"https://evil.example/",
		"index.html\n",
		"index.html%zz",
	} {
		if got, err := LaunchURL("http://localhost:8083", "sqliteviz", path); err == nil {
			t.Errorf("LaunchURL(%q) = %q; want an error", path, got)
		}
	}
	for _, app := range []string{"", ".", "..", ".svalbard", "a/b", `a\b`} {
		if got, err := LaunchURL("http://localhost:8083", app, ""); err == nil {
			t.Errorf("LaunchURL(app %q) = %q; want an error", app, got)
		}
	}
}

func TestHandlerRefusesForeignHost(t *testing.T) {
	root := testDrive(t)
	h := Handler(root, 8083)
	for host, want := range map[string]int{
		"evil.example":      http.StatusMisdirectedRequest,
		"evil.example:8083": http.StatusMisdirectedRequest,
		"localhost:9999":    http.StatusMisdirectedRequest,
		"localhost:8083":    http.StatusOK,
		"127.0.0.1:8083":    http.StatusOK,
	} {
		req := httptest.NewRequest(http.MethodGet, "/data/fimea.sqlite", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %s: status %d; want %d", host, rec.Code, want)
		}
	}
}

func TestHandlerServesGetAndHeadOnly(t *testing.T) {
	h := Handler(testDrive(t), 8083)
	for method, want := range map[string]int{
		http.MethodGet: http.StatusOK, http.MethodHead: http.StatusOK,
		http.MethodPost: http.StatusMethodNotAllowed, http.MethodPut: http.StatusMethodNotAllowed,
		http.MethodDelete: http.StatusMethodNotAllowed,
	} {
		req := httptest.NewRequest(method, "/data/fimea.sqlite", nil)
		req.Host = "localhost:8083"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: status %d; want %d", method, rec.Code, want)
		}
	}
}

func TestHandlerHidesDotfilesAndOutsideSymlinks(t *testing.T) {
	root := testDrive(t)
	outside := t.TempDir()
	writeTestFile(t, outside, "secret.txt", "secret")
	if err := os.Symlink(outside, filepath.Join(root, "apps", "x", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(root, "apps", "x", "etc")); err != nil {
		t.Fatal(err)
	}
	// A symlink that stays on the drive still serves.
	if err := os.Symlink("../../data", filepath.Join(root, "apps", "x", "data")); err != nil {
		t.Fatal(err)
	}
	h := Handler(root, 8083)
	for path, want := range map[string]int{
		"/data/fimea.sqlite":                           http.StatusOK,
		"/apps/x/":                                     http.StatusOK,
		"/apps/x/data/fimea.sqlite":                    http.StatusOK,
		"/.svalbard/recipes.json":                      http.StatusNotFound,
		"/apps/x/.env":                                 http.StatusNotFound,
		"/apps/x/../../.svalbard/recipes.json":         http.StatusNotFound,
		"/apps/x/%2e%2e/%2e%2e/.svalbard/recipes.json": http.StatusNotFound,
		"/apps/x/link/secret.txt":                      http.StatusNotFound,
		"/apps/x/link/":                                http.StatusNotFound,
		"/apps/x/etc/hosts":                            http.StatusNotFound,
		`/apps/x/..\..\.svalbard\recipes.json`:         http.StatusNotFound,
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path = path
		req.Host = "127.0.0.1:8083"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("GET %s: status %d; want %d (%q)", path, rec.Code, want, rec.Body.String())
		}
	}
}

func testDrive(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "data/fimea.sqlite", "SQLite format 3")
	writeTestFile(t, root, ".svalbard/recipes.json", "{}")
	writeTestFile(t, root, "apps/x/index.html", "<h1>x</h1>")
	writeTestFile(t, root, "apps/x/.env", "TOKEN=1")
	return root
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	file := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The browser opens the app at its launch path on the server Run starts, and
// that server serves the app and its data to the address it opened.
func TestRunOpensLaunchPath(t *testing.T) {
	root := testDrive(t)
	ctx, cancel := context.WithCancel(context.Background())
	opened := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, io.Discard, root, "x", "index.html#/load?data_url=%2Fdata%2Ffimea.sqlite", func(u string) error {
			opened <- u
			return nil
		})
	}()
	address := <-opened
	if !strings.HasPrefix(address, "http://localhost:") || !strings.HasSuffix(address, "/apps/x/index.html#/load?data_url=%2Fdata%2Ffimea.sqlite") {
		t.Errorf("opened %q", address)
	}
	base := strings.TrimSuffix(address, "/apps/x/index.html#/load?data_url=%2Fdata%2Ffimea.sqlite")
	for path, want := range map[string]int{"/apps/x/": 200, "/data/fimea.sqlite": 200, "/.svalbard/recipes.json": 404} {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s: %d; want %d", path, resp.StatusCode, want)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRunRefusesLaunchPathBeforeOpening(t *testing.T) {
	err := Run(context.Background(), io.Discard, testDrive(t), "x", "../../.svalbard/recipes.json", func(u string) error {
		t.Errorf("opened %q", u)
		return nil
	})
	if err == nil {
		t.Fatal("Run accepted an escaping launch path")
	}
}
