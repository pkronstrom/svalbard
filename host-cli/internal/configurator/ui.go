package configurator

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/pkronstrom/svalbard/host-cli/internal/weblauncher"
)

//go:embed ui
var uiFiles embed.FS

// uiRoutes serves the page, and under /atlas/ the drive frontpage's fonts
// and engravings, which the page shares.
func (s *Server) uiRoutes(mux *http.ServeMux) {
	page, _ := fs.Sub(uiFiles, "ui")
	mux.Handle("GET /", http.FileServerFS(page))
	mux.Handle("GET /atlas/", http.StripPrefix("/atlas/", http.FileServerFS(weblauncher.AtlasFiles())))
}
