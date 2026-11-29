package configurator

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

// Server is the configurator's HTTP side: the page, its JSON API and the
// drafts and jobs it shares between tabs.
type Server struct {
	deps   Deps
	key    string
	mu     sync.Mutex
	drafts map[string]*draft // by id
	store  *Store            // nil keeps drafts in memory only
	jobs   *Runner
	// redeem serves the launcher's browser handoff; nil without a launcher.
	redeem http.HandlerFunc
	// quit stops the server, from the page's Close; nil when nothing
	// started it as a launcher, as in tests.
	quit   func()
	latest latestRelease
}

// New returns a server whose API answers requests carrying key, with the
// drafts store holds.
func New(deps Deps, key string, store *Store) *Server {
	s := &Server{deps: deps, key: key, drafts: map[string]*draft{}, store: store, jobs: NewRunner()}
	if store != nil {
		drafts, _ := store.LoadDrafts()
		for _, d := range drafts {
			s.drafts[d.ID] = d
		}
	}
	return s
}

// Handler serves the page and API for a listener bound to addr, such as
// "127.0.0.1:53817". Requests naming another host are refused, which keeps
// DNS rebinding out; changes must come from the page's own origin and carry
// the session key from the launch handoff.
func (s *Server) Handler(addr string) http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	origin := "http://" + addr
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.Error(w, "Open the configurator with svalbard launch.", http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/browser-launch" {
			if s.redeem == nil {
				http.NotFound(w, r)
				return
			}
			s.redeem(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != origin {
			http.Error(w, "Changes must come from the configurator page.", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Svalbard-Key")), []byte(s.key)) != 1 {
			http.Error(w, "This session has ended. Run svalbard launch again.", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// readJSON decodes a small JSON request body into v.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		http.Error(w, "Invalid request: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError replies with err's message and a status for its kind.
func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	var conflict conflictError
	switch {
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "outside": conflict.Outside})
		return
	case errors.Is(err, errStaleDraft), errors.Is(err, errNotCreated), errors.Is(err, ErrJobRunning), errors.Is(err, vaultlock.ErrBusy),
		errors.Is(err, ErrVaultReplaced), errors.Is(err, errVaultUnreadable), errors.Is(err, errEditionOfExisting), errors.Is(err, errVaultAtTarget), errors.Is(err, errNoTarget),
		errors.Is(err, errOtherVault), errors.Is(err, errVaultMissing):
		status = http.StatusConflict
	case errors.Is(err, errBadTarget), errors.As(err, new(badRequest)):
		status = http.StatusBadRequest
	case errors.Is(err, errNoDraft), errors.Is(err, errNoPreview), errors.Is(err, errNoJob):
		status = http.StatusNotFound
	case errors.Is(err, errUnsupported):
		status = http.StatusNotImplemented
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

var (
	errStaleDraft      = errors.New("the selection changed in another tab; it has been refreshed")
	errNoDraft         = errors.New("this draft is gone; open the vault again")
	errNotCreated      = errors.New("this vault does not exist yet; create it to save its selection")
	errUnsupported     = errors.New("not available in this configurator")
	errNoPreview       = errors.New("no preview image")
	errNoTarget        = errors.New("choose where the vault goes first")
	errNoJob           = errors.New("no job has run on this vault")
	errOtherVault      = errors.New("a different vault is at this path now; nothing was written")
	errVaultMissing    = errors.New("the vault is not connected; nothing was written")
	errVaultUnreadable = errors.New("the vault's manifest.yaml cannot be read; nothing was written")
)

// shutdown stops what the server runs before it exits.
func (s *Server) shutdown() { s.jobs.Shutdown() }

// badRequest is a request the page should not have sent as it is; its text
// is shown to the person.
type badRequest string

func (e badRequest) Error() string { return string(e) }
