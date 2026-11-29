package query

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// The connection refuses writes on its own, behind Execute's statement
// check. SQLite creates VACUUM INTO's file before refusing, so an empty file
// may be left; no data reaches it.
func TestOpenReadOnlyRefusesWritesOnItsOwn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.sqlite")
	setup, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Exec("CREATE TABLE t (x); INSERT INTO t VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	setup.Close()

	db, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	copyPath := filepath.Join(dir, "copy.sqlite")
	if _, err := db.Exec("VACUUM INTO ?", copyPath); err == nil {
		t.Error("VACUUM INTO succeeded")
	}
	if info, err := os.Stat(copyPath); err == nil && info.Size() > 0 {
		t.Errorf("VACUUM INTO wrote %d bytes", info.Size())
	}
	if _, err := db.Exec("ATTACH DATABASE ? AS a", filepath.Join(dir, "attached.sqlite")); err == nil {
		if _, err := db.Exec("CREATE TABLE a.t (x)"); err == nil {
			t.Error("CREATE in an attached database succeeded")
		}
	}
}
