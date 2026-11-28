package query_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/drive-runtime/internal/query"
)

func TestExecuteCapsRows(t *testing.T) {
	dir := setupTestDB(t)
	start := time.Now()
	rows, truncated, err := query.Execute(context.Background(), dir, "test.sqlite",
		"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT x FROM c")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != query.MaxRows || !truncated {
		t.Fatalf("rows = %d, truncated = %v; want %d, true", len(rows), truncated, query.MaxRows)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestExecuteReportsNoTruncationForSmallResults(t *testing.T) {
	dir := setupTestDB(t)
	rows, truncated, err := query.Execute(context.Background(), dir, "test.sqlite", "SELECT * FROM medicines")
	if err != nil || truncated || len(rows) != 2 {
		t.Fatalf("rows = %d, truncated = %v, err = %v; want 2, false, nil", len(rows), truncated, err)
	}
}

func TestExecuteHonoursCancel(t *testing.T) {
	dir := setupTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	// An aggregate over an endless series returns no row until it is stopped.
	_, _, err := query.Execute(ctx, dir, "test.sqlite",
		"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT count(*) FROM c")
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the context's error", err)
	}
}

func TestExecuteRejectsStatementsThatWrite(t *testing.T) {
	dir := setupTestDB(t)
	elsewhere := t.TempDir()
	for name, tc := range map[string]struct{ sql, file string }{
		"attach":           {"ATTACH '" + filepath.Join(elsewhere, "a.db") + "' AS x", "a.db"},
		"vacuum into":      {"VACUUM INTO '" + filepath.Join(elsewhere, "b.db") + "'", "b.db"},
		"second statement": {"SELECT 1; ATTACH '" + filepath.Join(elsewhere, "c.db") + "' AS y", "c.db"},
		"pragma":           {"PRAGMA writable_schema=1", ""},
		"leading comment":  {"/* x */ ATTACH '" + filepath.Join(elsewhere, "d.db") + "' AS z", "d.db"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := query.Execute(context.Background(), dir, "test.sqlite", tc.sql); err == nil {
				t.Errorf("Execute(%q) succeeded, want a refusal", tc.sql)
			}
			if tc.file != "" {
				if _, err := os.Stat(filepath.Join(elsewhere, tc.file)); err == nil {
					t.Errorf("%s was created", tc.file)
				}
			}
		})
	}
}

func TestExecuteAllowsReadingStatements(t *testing.T) {
	dir := setupTestDB(t)
	for _, sql := range []string{
		"SELECT name FROM medicines",
		"  select name from medicines;  ",
		"WITH m AS (SELECT name FROM medicines) SELECT * FROM m",
		"EXPLAIN QUERY PLAN SELECT name FROM medicines",
		"-- a note\nSELECT 1",
	} {
		if _, _, err := query.Execute(context.Background(), dir, "test.sqlite", sql); err != nil {
			t.Errorf("Execute(%q) = %v", sql, err)
		}
	}
}
