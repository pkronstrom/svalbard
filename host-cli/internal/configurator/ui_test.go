package configurator

import (
	"net/http"
	"testing"
)

func TestServesThePageAndAtlasAssets(t *testing.T) {
	c := newTestServer(t, testDeps(vaultWith()))
	for _, path := range []string{"/", "/app.js", "/style.css", "/atlas/vendor/atlas/eb.woff2", "/atlas/engraving-books.webp", "/atlas/survey.svg"} {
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
