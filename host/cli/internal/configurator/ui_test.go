package configurator

import (
	"net/http"
	"testing"
)

func TestServesThePageAndAtlasAssets(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	for _, path := range []string{"/", "/app.js", "/cover.js", "/plate.js", "/base.css", "/shell.css", "/pages.css",
		"/atlas/vendor/atlas/eb.woff2", "/atlas/vendor/atlas/cormorant.woff2", "/atlas/survey.svg"} {
		req, _ := http.NewRequest("GET", c.server.URL+path, nil)
		res, err := c.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
}

func TestPageAssetsAreRevalidated(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	req, _ := http.NewRequest("GET", c.server.URL+"/app.js", nil)
	res, err := c.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control %q, want no-store", got)
	}
}
