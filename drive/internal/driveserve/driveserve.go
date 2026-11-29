// Package driveserve serves the drive's files over HTTP without its private
// folders.
package driveserve

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
)

// private holds the top-level folders that are never served: the wiki and
// the workspace have their own servers with their own checks.
var private = []string{"wiki", "workspace"}

// Handler serves the files under driveRoot. It answers only GET and HEAD.
// Hidden files and folders (any segment starting with "."), the wiki and the
// workspace are not found, and files are read through an os.Root, so a
// symlink that leaves the drive is not found either.
//
// With hosts set, a request must name one of them (letter case ignored) in
// its Host header, so a web page that rebinds its own name to a loopback
// address can't read the drive. A server for the local network passes nil.
func Handler(driveRoot string, hosts []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if hosts != nil && !slices.ContainsFunc(hosts, func(h string) bool { return strings.EqualFold(h, r.Host) }) {
			http.Error(w, "unknown host", http.StatusMisdirectedRequest)
			return
		}
		// The file server opens the cleaned path, so the private folders
		// are checked on it: "//wiki/note.md" opens wiki/note.md.
		top, _, _ := strings.Cut(strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/"), "/")
		if slices.ContainsFunc(private, func(p string) bool { return strings.EqualFold(p, top) }) {
			http.NotFound(w, r)
			return
		}
		for _, segment := range strings.Split(r.URL.Path, "/") {
			if strings.HasPrefix(segment, ".") || strings.Contains(segment, `\`) {
				http.NotFound(w, r)
				return
			}
		}
		// A root per request: callers start a server per launch, and a
		// handler has no Close to release a root held for its lifetime.
		root, err := os.OpenRoot(driveRoot)
		if err != nil {
			http.Error(w, "the drive can't be read", http.StatusServiceUnavailable)
			return
		}
		defer root.Close()
		http.FileServerFS(confined{root.FS()}).ServeHTTP(w, r)
	})
}

// confined reports any name the root refuses, such as a symlink out of the
// drive, as not found, so the server answers 404 instead of 500.
type confined struct{ fs.FS }

func (c confined) Open(name string) (fs.File, error) {
	f, err := c.FS.Open(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return f, err
}
