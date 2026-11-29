package sqlitefts

import (
	"net/url"
	"path/filepath"
)

// ReadOnlyDSN names the database file at path for a read-only connection.
// The path is escaped as a URI, so a "#" or "?" in a volume or folder name
// stays part of it instead of ending the file name. A relative path is made
// absolute first: in file://data/search.db "data" would be a host name.
func ReadOnlyDSN(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String()
}
