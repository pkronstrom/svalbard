package launcher

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Session is a running server's side of the control socket, with one-use
// browser handoffs that carry its session key into the page.
type Session struct {
	inst Instance
	// storageKey names the sessionStorage entry the redeemed page sets.
	storageKey, linkText string
	listener             net.Listener
	mu                   sync.Mutex
	url, key             string
	stop                 context.CancelFunc
	// Browser handoffs live only until first use, expiry or server shutdown.
	grants map[string]grant
	closed bool
}

// NewSession prepares inst's control socket. A redeemed handoff stores the
// session key in sessionStorage under storageKey; linkText labels its
// fallback link.
func NewSession(inst Instance, storageKey, linkText string) *Session {
	return &Session{inst: inst, storageKey: storageKey, linkText: linkText}
}

// Instance returns the instance the session serves.
func (s *Session) Instance() Instance { return s.inst }

// Ready checks that the server at url answers, then publishes the control
// socket. A stop request calls cancel.
func (s *Session) Ready(ctx context.Context, url, key string, cancel context.CancelFunc) error {
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		return fmt.Errorf("server readiness returned %s", response.Status)
	}
	if err := os.Remove(s.inst.Socket); err != nil && !os.IsNotExist(err) {
		return err
	}
	listener, err := net.Listen("unix", s.inst.Socket)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.listener = listener
	s.url = url
	s.key = key
	s.stop = cancel
	s.grants = map[string]grant{}
	s.mu.Unlock()
	s.inst.Record("Server ready at " + url)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(2 * time.Second))
			line, _ := bufio.NewReader(io.LimitReader(conn, 48)).ReadString('\n')
			reply := Reply{URL: url}
			op, route, _ := strings.Cut(strings.TrimSpace(line), " ")
			if route != "" && (op != "open" || !validRoute(route)) {
				op = ""
			}
			switch op {
			case "open":
				file, err := s.handoff(route)
				if err != nil {
					reply.Error = err.Error()
				} else {
					reply.File = file
				}
			case "status", "stop":
			default:
				reply.Error = "unknown launch operation"
			}
			_ = json.NewEncoder(conn).Encode(reply)
			conn.Close()
			if op == "stop" {
				cancel()
				return
			}
		}
	}()
	return nil
}

// A short-lived form sends the one-use grant in a POST body. Neither the HTTP
// address, browser history nor process arguments contain a terminal credential.
var handoffPage = template.Must(template.New("handoff").Parse(`<!doctype html><meta charset="utf-8"><title>Opening Svalbard</title><form method="post" action="{{.URL}}browser-launch"><input type="hidden" name="grant" value="{{.Grant}}"><button>Open Svalbard</button></form><script>document.forms[0].submit()</script>`))

// A grant is one handoff: its file, and the atlas route the redeemed page
// opens at ("" for the front page).
type grant struct{ file, route string }

// validRoute accepts the route names a launch may open at: one lowercase
// word, which the page reads as its #route.
func validRoute(route string) bool {
	if len(route) == 0 || len(route) > 16 {
		return false
	}
	for _, c := range route {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

func (s *Session) handoff(route string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errors.New("server is stopping")
	}
	f, err := os.CreateTemp(s.inst.Dir, "open-*.html")
	if err != nil {
		return "", err
	}
	key := rand.Text()
	err = handoffPage.Execute(f, struct{ URL, Grant string }{s.url, key})
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	s.grants[key] = grant{f.Name(), route}
	time.AfterFunc(time.Minute, func() { s.mu.Lock(); defer s.mu.Unlock(); s.forget(key) })
	return f.Name(), nil
}

func (s *Session) forget(key string) {
	if g, ok := s.grants[key]; ok {
		_ = os.Remove(g.file)
		delete(s.grants, key)
	}
}

// Redeem serves POST /browser-launch: it accepts a handoff's grant once,
// from the handoff file's null origin, and hands the page the session key.
func (s *Session) Redeem(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if origin := r.Header.Get("Origin"); origin != "" && origin != "null" {
		http.Error(w, "Use the vault launcher.", 403)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid handoff", 400)
		return
	}
	posted := r.PostForm.Get("grant")
	s.mu.Lock()
	g, ok := s.grants[posted]
	s.forget(posted)
	key := s.key
	s.mu.Unlock()
	if !ok {
		http.Error(w, "This launch has expired. Open the launcher again.", 403)
		return
	}
	s.inst.Record("Browser accepted the launch handoff.")
	nonce := rand.Text()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; frame-ancestors 'none'; base-uri 'none'")
	target := "/"
	if g.route != "" {
		target = "/#" + g.route
	}
	// Key and nonce come from crypto/rand.Text's base32 alphabet, the route is
	// one lowercase word, and the storage key and link text are constants
	// chosen by the server.
	fmt.Fprintf(w, `<!doctype html><title>Svalbard</title><script nonce="%s">try{sessionStorage.setItem(%q,%q)}catch{}location.replace(%q)</script><a href="%s">%s</a>`,
		nonce, s.storageKey, key, target, target, template.HTMLEscapeString(s.linkText))
}

// Stop asks the server to shut down, as a stop request does.
func (s *Session) Stop() {
	s.mu.Lock()
	stop := s.stop
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// Close stops answering on the control socket and drops pending handoffs.
func (s *Session) Close() {
	s.inst.Record("Server stopped.")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		s.listener.Close()
	}
	s.closed = true
	for grant := range s.grants {
		s.forget(grant)
	}
}
