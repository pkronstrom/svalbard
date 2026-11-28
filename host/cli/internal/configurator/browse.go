package configurator

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// folder is one folder a person can browse into or choose.
type folder struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Vault bool   `json:"vault"` // holds a vault, or a svalbard folder with one
}

const browseLimit = 500

// browse lists the folders in ?path= (the home folder when empty), so the
// page can offer a folder picker; browsers do not hand pages real paths.
// Files are left out, and hidden folders unless ?hidden=1.
func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	home, _ := os.UserHomeDir()
	if path == "" {
		path = home
	}
	if !filepath.IsAbs(path) {
		writeError(w, badRequest("choose a full folder path, starting with /"))
		return
	}
	path = filepath.Clean(path)
	entries, err := os.ReadDir(path)
	if err != nil {
		writeError(w, badRequest("cannot open "+path+": "+err.Error()))
		return
	}
	showHidden := r.URL.Query().Get("hidden") == "1"
	folders := []folder{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && !showHidden {
			continue
		}
		full := filepath.Join(path, e.Name())
		if info, err := os.Stat(full); err != nil || !info.IsDir() {
			continue // files, and links to files or to nothing
		}
		folders = append(folders, folder{Name: e.Name(), Path: full, Vault: holdsVault(full)})
		if len(folders) == browseLimit {
			break
		}
	}
	sort.Slice(folders, func(i, j int) bool { return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name) })
	writeJSON(w, 200, map[string]any{
		"path": path, "parent": filepath.Dir(path), "home": home,
		"vault": holdsVault(path), "entries": folders,
	})
}

// holdsVault reports whether dir is a vault or has one in its svalbard
// folder.
func holdsVault(dir string) bool {
	for _, candidate := range []string{dir, filepath.Join(dir, "svalbard")} {
		if _, err := os.Stat(filepath.Join(candidate, "manifest.yaml")); err == nil {
			return true
		}
	}
	return false
}
