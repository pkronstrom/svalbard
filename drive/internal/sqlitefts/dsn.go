package sqlitefts

import (
	"net/url"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// ReadOnlyDSN names the database file at path for a read-only connection.
// The path is escaped as a URI, so a "#" or "?" in a volume or folder name
// stays part of it instead of ending the file name. A relative path is made
// absolute first: in file://data/search.db "data" would be a host name.
//
// An index is left in WAL mode, which a read-only connection can open only
// where it can create the -shm file beside it. In a folder it cannot write
// (a drive mounted read-only) nothing else can write the file either, so it
// is opened as immutable; unless a -wal file holds changes, which only a WAL
// read sees.
func ReadOnlyDSN(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	query := "mode=ro"
	if unix.Access(filepath.Dir(path), unix.W_OK) != nil {
		if wal, err := os.Stat(path + "-wal"); os.IsNotExist(err) || err == nil && wal.Size() == 0 {
			query += "&immutable=1"
		}
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: query}).String()
}
