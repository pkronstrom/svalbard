package configurator

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed ui
var uiFiles embed.FS

// uiRoutes serves the page. The atlas fonts and engravings come from the
// drive frontpage's assets, which the weblauncher package embeds.
func (s *Server) uiRoutes(mux *http.ServeMux) {
	page, _ := fs.Sub(uiFiles, "ui")
	mux.Handle("GET /", http.FileServerFS(page))
}
