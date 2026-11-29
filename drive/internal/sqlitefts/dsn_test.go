package sqlitefts_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/pkronstrom/svalbard/drive/internal/sqlitefts"
)

// A volume named STICK#2 or a folder with "?" in its name still opens the
// right database, read-only, and creates nothing beside it.
func TestReadOnlyDSNHandlesHashAndQuestionMark(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "a#b?c d%20")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "search.db")
	// A name without "file:" is a plain file name, so the setup needs no
	// escaping.
	setup, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Exec("CREATE TABLE t (x); INSERT INTO t VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	setup.Close()
	before, _ := os.ReadDir(parent)

	db, err := sql.Open("sqlite3", sqlitefts.ReadOnlyDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var x int
	if err := db.QueryRow("SELECT x FROM t").Scan(&x); err != nil || x != 1 {
		t.Fatalf("read = %d, %v; want 1 from the database", x, err)
	}
	if _, err := db.Exec("INSERT INTO t VALUES (2)"); err == nil {
		t.Error("write succeeded on a read-only connection")
	}
	after, _ := os.ReadDir(parent)
	if len(after) != len(before) {
		t.Errorf("files beside the vault: %d before, %d after", len(before), len(after))
	}
}

// DRIVE_ROOT and --drive may be relative ("."), and file://data/... would
// make "data" a URI authority.
func TestReadOnlyDSNOpensARelativePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	setup, err := sql.Open("sqlite3", filepath.Join(dir, "data", "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Exec("CREATE TABLE t (x); INSERT INTO t VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	setup.Close()
	t.Chdir(dir)

	db, err := sql.Open("sqlite3", sqlitefts.ReadOnlyDSN(filepath.Join("data", "search.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var x int
	if err := db.QueryRow("SELECT x FROM t").Scan(&x); err != nil || x != 1 {
		t.Fatalf("read = %d, %v; want 1", x, err)
	}
}
