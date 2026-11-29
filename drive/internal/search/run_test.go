package search

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

func TestMain(m *testing.M) {
	if os.Getenv("SVALBARD_TEST_KIWIX") == "1" {
		if pidFile := os.Getenv("SVALBARD_TEST_KIWIX_PID_FILE"); pidFile != "" {
			if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
				os.Exit(1)
			}
		}
		for i, arg := range os.Args {
			if arg == "--port" && i+1 < len(os.Args) {
				if err := http.ListenAndServe("127.0.0.1:"+os.Args[i+1], http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				})); err != nil {
					os.Exit(1)
				}
			}
		}
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestRunUsesInitialQueryAndPreservesTerminalCommands(t *testing.T) {
	root := newSearchDrive(t)

	tests := []struct {
		name         string
		initialQuery string
		input        string
		want         []string
	}{
		{
			name:         "initial query",
			initialQuery: "water",
			input:        "q\n",
			want:         []string{"Searching (keyword): water", "1. [wiki] Water purification"},
		},
		{
			name:  "keyword mode command",
			input: "/fts\nwater\nq\n",
			want:  []string{"Switched to keyword search", "Searching (keyword): water"},
		},
		{
			name:  "semantic mode command",
			input: "/sem\nwater\nq\n",
			want:  []string{"Switched to hybrid search", "Searching (hybrid): water", "Hybrid unavailable, fell back to keyword"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			if err := Run(context.Background(), strings.NewReader(tc.input), &stdout, root, tc.initialQuery, nil); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("Run() output = %q, want %q", stdout.String(), want)
				}
			}
		})
	}
}

func TestRunPromptsAgainAfterEmptyResultChoice(t *testing.T) {
	root := newSearchDrive(t)
	var stdout bytes.Buffer

	if err := Run(context.Background(), strings.NewReader("water\n\nq\n"), &stdout, root, "", nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if prompts := strings.Count(stdout.String(), "[keyword] Search"); prompts != 2 {
		t.Fatalf("Run() prompts = %d, want 2; output = %q", prompts, stdout.String())
	}
}

func TestRunShowsMoreWithoutRenumberingResults(t *testing.T) {
	root := newSearchDrive(t)
	db, err := sql.Open("sqlite3", filepath.Join(root, "data", "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<24)
		INSERT INTO articles (source_id, path, title, body)
		SELECT 1, '/water_' || i, 'Water reference ' || i, 'Water storage and treatment.' FROM n;
		INSERT INTO articles_fts(articles_fts) VALUES ('rebuild');`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	err = Run(context.Background(), strings.NewReader("water\nmore\n/more\nq\n"), &stdout, root, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	output := stdout.String()
	for _, want := range []string{"more for more results", "\n  20. [wiki]", "\n  21. [wiki]", "\n  25. [wiki]", "No more results"} {
		if !strings.Contains(output, want) {
			t.Errorf("Run() output missing %q in:\n%s", want, output)
		}
	}
	if strings.Count(output, "\n  1. [wiki]") != 1 || strings.Contains(output, "Searching (keyword): more") {
		t.Errorf("Run() restarted or repeated the first page:\n%s", output)
	}
}

func TestRunOpensNumberedResultThroughSession(t *testing.T) {
	root := newSearchDrive(t)
	writeTestKiwix(t, root)
	if err := os.MkdirAll(filepath.Join(root, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zim", "wiki.zim"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SVALBARD_TEST_KIWIX", "1")

	var opened string
	var stdout bytes.Buffer
	err := Run(context.Background(), strings.NewReader("water\n1\nq\n"), &stdout, root, "", func(url string) error {
		opened = url
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !strings.Contains(opened, "/content/wiki/Water_purification") {
		t.Errorf("opened URL = %q", opened)
	}
	if !strings.Contains(stdout.String(), "Opening result") {
		t.Errorf("Run() output = %q, want opening confirmation", stdout.String())
	}
}

func TestRunClosesSessionAfterInputError(t *testing.T) {
	root := newSearchDrive(t)
	writeTestKiwix(t, root)
	if err := os.MkdirAll(filepath.Join(root, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zim", "wiki.zim"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(root, "kiwix.pid")
	t.Setenv("SVALBARD_TEST_KIWIX", "1")
	t.Setenv("SVALBARD_TEST_KIWIX_PID_FILE", pidFile)

	err := Run(context.Background(), strings.NewReader("water\n1\n"), io.Discard, root, "", func(string) error { return nil })
	if !errors.Is(err, io.EOF) {
		t.Fatalf("Run() error = %v, want EOF", err)
	}
	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read Kiwix PID: %v", err)
	}
	pid, err := strconv.Atoi(string(pidBytes))
	if err != nil {
		t.Fatalf("parse Kiwix PID: %v", err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("Kiwix process %d remains after Run() error: %v", pid, err)
	}
}

func TestSessionFallsBackToKeywordWhenHybridUnavailable(t *testing.T) {
	root := newSearchDrive(t)
	session, err := NewSession(root, nil)
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	response, err := session.Search(context.Background(), ModeHybrid, "water", 20)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if response.EffectiveMode != ModeKeyword {
		t.Errorf("EffectiveMode = %q, want %q", response.EffectiveMode, ModeKeyword)
	}
	if response.Status != "Hybrid unavailable, fell back to keyword" {
		t.Errorf("Status = %q", response.Status)
	}
	if len(response.Results) != 1 || response.Results[0].Title != "Water purification" {
		t.Errorf("Results = %+v, want water result", response.Results)
	}
}

func TestSessionShowsPartialMatchesWhenNoResultHasEveryWord(t *testing.T) {
	root := newSearchDrive(t)
	session, err := NewSession(root, nil)
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	response, err := session.Search(context.Background(), ModeKeyword, "water desalination essential", 20)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 1 || response.Results[0].Title != "Water purification" || !response.Results[0].Partial {
		t.Fatalf("Results = %+v, want the article with two of the three words", response.Results)
	}
	if response.Status != "No result has every word; showing partial matches. No article mentions: desalination" {
		t.Errorf("Status = %q", response.Status)
	}

	// One word of two is a different search: nothing is shown for it.
	response, err = session.Search(context.Background(), ModeKeyword, "water desalination", 20)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 0 || response.Status != "No article mentions: desalination" {
		t.Errorf("Results = %+v, Status = %q, want no results and the missing word named", response.Results, response.Status)
	}

	// A complete match says nothing extra.
	response, err = session.Search(context.Background(), ModeKeyword, "is water essential?", 20)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 1 || response.Results[0].Partial || response.Status != "" {
		t.Errorf("Results = %+v, Status = %q, want one complete match and no status", response.Results, response.Status)
	}
}

func TestSessionSearchReturnsCancelledContextWithoutKeywordResult(t *testing.T) {
	root := newSearchDrive(t)
	session, err := NewSession(root, nil)
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	response, err := session.Search(ctx, ModeKeyword, "water", 20)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Search() error = %v, want context.Canceled", err)
	}
	if len(response.Results) != 0 {
		t.Fatalf("Search() returned keyword results after cancellation: %+v", response.Results)
	}
}

func TestRunReturnsCancelledContextBeforeCapabilityStartup(t *testing.T) {
	root := newSearchDrive(t)
	oldResolve := resolveRuntimeBinary
	called := false
	resolveRuntimeBinary = func(string, string) (string, error) {
		called = true
		return "", nil
	}
	t.Cleanup(func() { resolveRuntimeBinary = oldResolve })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Run(ctx, strings.NewReader("water\n"), io.Discard, root, "", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}
	if called {
		t.Fatal("Run() resolved llama-server after caller cancellation")
	}
}

func TestSessionOpensResultAndClosesKiwix(t *testing.T) {
	root := newSearchDrive(t)
	writeTestKiwix(t, root)
	if err := os.MkdirAll(filepath.Join(root, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zim", "wiki.zim"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SVALBARD_TEST_KIWIX", "1")

	var opened string
	session, err := NewSession(root, func(url string) error {
		opened = url
		return nil
	})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	response, err := session.Search(context.Background(), ModeKeyword, "water", 20)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if err := session.OpenResult(response.Results[0]); err != nil {
		t.Fatalf("OpenResult() error = %v", err)
	}
	if !strings.Contains(opened, "/content/wiki/Water_purification") {
		t.Errorf("opened URL = %q", opened)
	}
	escaped, err := session.ResultURL(context.Background(), Result{Filename: "wiki.zim", Path: "/Water #1?/50%_guide"})
	if err != nil || !strings.HasSuffix(escaped, "/content/wiki/Water%20%231%3F/50%25_guide") {
		t.Fatalf("escaped result = %q, %v", escaped, err)
	}
	server := session.kiwixServer
	if err := session.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if server == nil {
		t.Fatal("OpenResult() did not start Kiwix")
	}
	if server.ProcessState == nil {
		t.Fatal("Close() did not wait for the Kiwix process")
	}
}

func newSearchDrive(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", filepath.Join(dataDir, "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const schema = `
		CREATE TABLE sources (id INTEGER PRIMARY KEY, filename TEXT NOT NULL);
		CREATE TABLE articles (id INTEGER PRIMARY KEY, source_id INTEGER NOT NULL, path TEXT NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '');
		CREATE VIRTUAL TABLE articles_fts USING fts5(title, body, content='articles', content_rowid='id');
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create search schema: %v", err)
	}
	source, err := db.Exec("INSERT INTO sources (filename) VALUES ('wiki.zim')")
	if err != nil {
		t.Fatal(err)
	}
	sourceID, err := source.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	article, err := db.Exec("INSERT INTO articles (source_id, path, title, body) VALUES (?, '/Water_purification', 'Water purification', 'Water is essential.')", sourceID)
	if err != nil {
		t.Fatal(err)
	}
	articleID, err := article.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO articles_fts (rowid, title, body) VALUES (?, 'Water purification', 'Water is essential.')", articleID); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeTestKiwix(t *testing.T, root string) {
	t.Helper()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.Args[0], filepath.Join(binDir, "kiwix-serve")); err != nil {
		t.Fatalf("symlink test Kiwix: %v", err)
	}
}

// A kiwix-serve that dies is noticed, and the next link starts a new one
// instead of pointing at a dead port.
func TestSessionRestartsKiwixThatDied(t *testing.T) {
	root := newSearchDrive(t)
	writeTestKiwix(t, root)
	if err := os.MkdirAll(filepath.Join(root, "zim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zim", "wiki.zim"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SVALBARD_TEST_KIWIX", "1")
	session, err := NewSession(root, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.EnsureKiwix(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := session.kiwixServer
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := session.EnsureKiwix(context.Background()); err != nil {
			t.Fatal(err)
		}
		session.mu.Lock()
		current := session.kiwixServer
		session.mu.Unlock()
		if current != first {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a dead kiwix-serve was kept")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
