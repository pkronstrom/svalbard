package sqlitefts

import "net/url"

// ReadOnlyDSN names the database file at path for a read-only connection.
// The path is escaped as a URI, so a "#" or "?" in a volume or folder name
// stays part of it instead of ending the file name.
func ReadOnlyDSN(path string) string {
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String()
}
