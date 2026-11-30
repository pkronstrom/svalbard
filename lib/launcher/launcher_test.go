package launcher

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func testInstance(t *testing.T, key string) Instance {
	t.Helper()
	inst, err := New("svalbard-launcher-test", key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Remove(inst.Socket)
		os.Remove(inst.Lock)
		os.Remove(inst.Log)
	})
	return inst
}

func TestNewIsPrivateAndKeyed(t *testing.T) {
	a := testInstance(t, t.Name()+"a")
	again := testInstance(t, t.Name()+"a")
	b := testInstance(t, t.Name()+"b")
	if a != again || a.Socket == b.Socket {
		t.Fatalf("same key must share paths and different keys must not: %+v %+v", a, b)
	}
	info, err := os.Lstat(a.Dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("private directory: %v %v", info.Mode(), err)
	}
	if len(a.Socket) >= 104 {
		t.Fatalf("socket path %d bytes exceeds sockaddr_un", len(a.Socket))
	}
}

// SVALBARD_LAUNCH_DIR moves the private directories, so a test run's servers
// never meet the owner's own; a base that makes the socket path too long is
// refused rather than failing later in bind.
func TestNewHonorsLaunchDir(t *testing.T) {
	base, err := os.MkdirTemp("/tmp", "sl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	t.Setenv("SVALBARD_LAUNCH_DIR", base)
	inst := testInstance(t, t.Name())
	if filepath.Dir(inst.Dir) != base {
		t.Fatalf("instance dir %s, want one inside %s", inst.Dir, base)
	}
	t.Setenv("SVALBARD_LAUNCH_DIR", filepath.Join(base, strings.Repeat("x", 80)))
	if _, err := New("svalbard-launcher-test", t.Name()); err == nil || !strings.Contains(err.Error(), "SVALBARD_LAUNCH_DIR") {
		t.Fatalf("err = %v, want one naming SVALBARD_LAUNCH_DIR", err)
	}
}

func TestTryLockExcludesSecondOwner(t *testing.T) {
	inst := testInstance(t, t.Name())
	f, free, err := inst.TryLock()
	if err != nil || !free {
		t.Fatalf("first lock: %v %v", free, err)
	}
	if _, free, err := inst.TryLock(); err != nil || free {
		t.Fatalf("second lock: free %v err %v", free, err)
	}
	f.Close()
	g, free, err := inst.TryLock()
	if err != nil || !free {
		t.Fatalf("after close: %v %v", free, err)
	}
	g.Close()
}

func TestRequestWithoutServerIsNotRunning(t *testing.T) {
	inst := testInstance(t, t.Name())
	if _, err := inst.Request("status"); !NotRunning(err) {
		t.Fatalf("got %v, want a not-running error", err)
	}
}

func TestDirectoryKeyFollowsIdentity(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "vault")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	a, err := DirectoryKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := DirectoryKey(alias)
	if err != nil || a != b {
		t.Fatalf("alias key %q, want %q (%v)", b, a, err)
	}
}

func TestSessionHandoffIsSingleUseAndStops(t *testing.T) {
	inst := testInstance(t, t.Name())
	session := NewSession(inst, "svalbard-test-key", "Open test")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("POST /browser-launch", session.Redeem)
	server := httptest.NewServer(mux)
	defer server.Close()
	base := server.URL + "/"
	stopped := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := session.Ready(ctx, base, "secret-key", func() { close(stopped) }); err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	reply, err := inst.Request("open")
	if err != nil || reply.URL != base {
		t.Fatalf("open: %+v %v", reply, err)
	}
	if filepath.Dir(reply.File) != inst.Dir {
		t.Fatalf("handoff %s outside the private directory", reply.File)
	}
	info, err := os.Stat(reply.File)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("handoff file: %v", err)
	}
	body, _ := os.ReadFile(reply.File)
	match := regexp.MustCompile(`name="grant" value="([^"]+)"`).FindSubmatch(body)
	if len(match) != 2 {
		t.Fatal("handoff form lacks a grant")
	}
	post := func(origin string) (int, string) {
		req, _ := http.NewRequest("POST", base+"browser-launch", strings.NewReader(url.Values{"grant": {string(match[1])}}.Encode()))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		buf := make([]byte, 2048)
		n, _ := res.Body.Read(buf)
		b.Write(buf[:n])
		return res.StatusCode, b.String()
	}
	if code, _ := post("https://example.test"); code != 403 {
		t.Fatalf("foreign origin: %d", code)
	}
	code, page := post("null")
	if code != 200 || !strings.Contains(page, `"svalbard-test-key","secret-key"`) {
		t.Fatalf("redeem: %d %q", code, page)
	}
	if code, _ := post("null"); code != 403 {
		t.Fatalf("second use: %d", code)
	}
	if _, err := os.Stat(reply.File); !os.IsNotExist(err) {
		t.Fatal("redeemed handoff file remains")
	}
	if _, err := inst.Request("stop"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop did not cancel the server")
	}
}

// A launch can open the page at one of its routes, such as the atlas's maps.
// The route is a single lowercase word; anything else is refused.
func TestSessionHandoffOpensAtARoute(t *testing.T) {
	inst := testInstance(t, t.Name())
	session := NewSession(inst, "svalbard-test-key", "Open test")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("POST /browser-launch", session.Redeem)
	server := httptest.NewServer(mux)
	defer server.Close()
	if err := session.Ready(context.Background(), server.URL+"/", "secret-key", func() {}); err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, bad := range []string{"open Maps", "open maps/x", "open #maps", "open abcdefghijklmnopq", "status maps"} {
		if _, err := inst.Request(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	reply, err := inst.Request("open maps")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(reply.File)
	match := regexp.MustCompile(`name="grant" value="([^"]+)"`).FindSubmatch(body)
	if len(match) != 2 {
		t.Fatal("handoff form lacks a grant")
	}
	req, _ := http.NewRequest("POST", server.URL+"/browser-launch", strings.NewReader(url.Values{"grant": {string(match[1])}}.Encode()))
	req.Header.Set("Origin", "null")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	page, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(page), `location.replace("/#maps")`) {
		t.Fatalf("redeem: %d %s", res.StatusCode, page)
	}
}

func TestReadyRejectsUnreadyServer(t *testing.T) {
	inst := testInstance(t, t.Name())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	err := NewSession(inst, "k", "Open").Ready(context.Background(), server.URL+"/", "key", func() {})
	if err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got %v, want a readiness error", err)
	}
}

func TestSessionStopCallsCancel(t *testing.T) {
	inst := testInstance(t, t.Name())
	session := NewSession(inst, "k", "Open")
	session.Stop() // before Ready: nothing to stop
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	stopped := false
	if err := session.Ready(context.Background(), server.URL+"/", "key", func() { stopped = true }); err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	session.Stop()
	if !stopped {
		t.Fatal("Stop did not call the server's cancel")
	}
}

// A server started from the host copy keeps running when the disk its
// program came from goes away, and a later copy replaces it by rename, so a
// program already running from the old file keeps its own bytes.
func TestHostCopyRunsFromThisComputer(t *testing.T) {
	inst := testInstance(t, t.Name())
	t.Cleanup(inst.RemoveHostCopy)
	exe := filepath.Join(t.TempDir(), "svalbard-drive")
	if err := os.WriteFile(exe, []byte("first"), 0o755); err != nil {
		t.Fatal(err)
	}
	program, err := inst.HostCopy(exe)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(program) != inst.ProgramDir() || filepath.Base(program) != "svalbard-drive" {
		t.Fatalf("copy at %s, want svalbard-drive in %s", program, inst.ProgramDir())
	}
	running, err := os.Open(program)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	if err := os.WriteFile(exe, []byte("second"), 0o755); err != nil {
		t.Fatal(err)
	}
	if again, err := inst.HostCopy(exe); err != nil || again != program {
		t.Fatalf("second copy %s %v, want %s", again, err, program)
	}
	if got, _ := os.ReadFile(program); string(got) != "second" {
		t.Fatalf("copy holds %q, want the newer program", got)
	}
	if old, _ := io.ReadAll(running); string(old) != "first" {
		t.Fatalf("running program's file changed to %q", old)
	}
	info, err := os.Stat(program)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("copy mode %v %v, want 0700", info.Mode(), err)
	}
	entries, _ := os.ReadDir(inst.ProgramDir())
	if len(entries) != 1 {
		t.Fatalf("program directory holds %d files, want only the copy", len(entries))
	}
	inst.RemoveHostCopy()
	if _, err := os.Stat(inst.ProgramDir()); !os.IsNotExist(err) {
		t.Fatalf("program directory still there: %v", err)
	}
}
