package frontpage

import (
	"net/http"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/drive/internal/config"
)

// Close in the page stops the atlas, as ./run launch stop does.
func TestCloseFromThePageStopsTheAtlas(t *testing.T) {
	root := t.TempDir()
	client, origin, _ := startDashboard(t, root, config.RuntimeConfig{})
	postToDashboard(t, client, origin, "/api/quit", origin, "{}", http.StatusOK)
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get(origin + "/api/inventory")
		if err != nil {
			return
		}
		response.Body.Close()
		if time.Now().After(deadline) {
			t.Fatal("the atlas is still serving after Close")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Another site cannot close the atlas.
func TestCloseNeedsTheAtlasPage(t *testing.T) {
	client, origin, _ := startDashboard(t, t.TempDir(), config.RuntimeConfig{})
	postToDashboard(t, client, origin, "/api/quit", "http://example.com", "{}", http.StatusForbidden)
	requestBody(t, client, origin+"/api/inventory", http.StatusOK)
}
