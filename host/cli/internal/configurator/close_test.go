package configurator

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Close from the page stops the Assembly Room, warning first while work runs.
func TestCloseWarnsWhileWorkRunsThenStops(t *testing.T) {
	c := newTestServer(t, Deps{})
	if code := c.do("POST", "/api/quit", `{}`, nil); code != http.StatusNotImplemented {
		t.Fatalf("close without a launcher = %d, want 501", code)
	}
	closed := 0
	c.srv.quit = func() { closed++ }

	release := make(chan struct{})
	defer close(release)
	if _, err := c.srv.jobs.Start("apply", t.TempDir(), func(ctx context.Context, _ func(Event)) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, body := c.doRaw("POST", "/api/quit", `{}`, nil)
	if code != http.StatusConflict || !strings.Contains(string(body), "still running") || closed != 0 {
		t.Fatalf("close while working = %d %s, closed %d times", code, body, closed)
	}
	if code := c.do("POST", "/api/quit", `{"force":true}`, nil); code != http.StatusOK || closed != 1 {
		t.Fatalf("close anyway = %d, closed %d times", code, closed)
	}
}
