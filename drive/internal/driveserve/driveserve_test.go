package driveserve_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/drive/internal/driveserve"
)

func driveWithPrivateFiles(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range []string{
		".svalbard/runtime/open-webui/data/webui.db",
		"wiki/note.md",
		"workspace/page.html",
		"zim/x.zim",
		"apps/map/index.html",
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func get(h http.Handler, host, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandlerHidesPrivateFolders(t *testing.T) {
	root := driveWithPrivateFiles(t)
	for name, h := range map[string]http.Handler{
		"loopback": driveserve.Handler(root, []string{"127.0.0.1:8083", "localhost:8083"}),
		"network":  driveserve.Handler(root, nil),
	} {
		for _, target := range []string{
			"/.svalbard/runtime/open-webui/data/webui.db",
			"/.svalbard/",
			"/%2esvalbard/runtime/open-webui/data/webui.db",
			"/apps/../.svalbard/runtime/open-webui/data/webui.db",
			"/wiki/note.md",
			"/wiki/",
			"/WIKI/note.md",
			"/workspace/page.html",
			"/Workspace/",
			"//wiki/note.md",
			"///workspace/page.html",
			"/zim/../wiki/note.md",
			"/apps/../Workspace/page.html",
			"/zim/./../wiki/note.md",
		} {
			if rec := get(h, "127.0.0.1:8083", target); rec.Code != http.StatusNotFound {
				t.Errorf("%s: GET %s = %d, want 404", name, target, rec.Code)
			}
		}
	}
}

func TestHandlerServesContent(t *testing.T) {
	root := driveWithPrivateFiles(t)
	h := driveserve.Handler(root, nil)
	for _, target := range []string{"/zim/x.zim", "/apps/map/"} {
		if rec := get(h, "192.168.1.5:8080", target); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", target, rec.Code)
		}
	}
}

func TestHandlerRejectsForeignHostOnLoopback(t *testing.T) {
	root := driveWithPrivateFiles(t)
	h := driveserve.Handler(root, []string{"127.0.0.1:8083", "localhost:8083"})
	if rec := get(h, "evil.example:8083", "/zim/x.zim"); rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("foreign host = %d, want %d", rec.Code, http.StatusMisdirectedRequest)
	}
	if rec := get(h, "LOCALHOST:8083", "/zim/x.zim"); rec.Code != http.StatusOK {
		t.Errorf("localhost in capitals = %d, want 200", rec.Code)
	}
}

func TestHandlerAnswersOnlyGetAndHead(t *testing.T) {
	root := driveWithPrivateFiles(t)
	req := httptest.NewRequest(http.MethodPost, "/zim/x.zim", nil)
	rec := httptest.NewRecorder()
	driveserve.Handler(root, nil).ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d, want 405", rec.Code)
	}
}
