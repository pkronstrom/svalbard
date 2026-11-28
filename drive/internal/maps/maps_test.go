package maps

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The map viewer's server serves tiles in ranges and keeps hidden files to itself.
func TestRunServesViewerAndTilesOnly(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"apps/map/index.html": "<h1>map</h1>", "maps/world.pmtiles": "PMTiles-data", ".svalbard/recipes.json": "{}",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	opened := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, io.Discard, root, func(u string) error { opened <- u; return nil })
	}()
	base := strings.TrimSuffix(<-opened, "/apps/map/")

	req, _ := http.NewRequest(http.MethodGet, base+"/maps/world.pmtiles", nil)
	req.Header.Set("Range", "bytes=0-6")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "PMTiles" {
		t.Errorf("tile range = %d %q", resp.StatusCode, body)
	}
	for path, want := range map[string]int{"/apps/map/": 200, "/.svalbard/recipes.json": 404} {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s: %d; want %d", path, resp.StatusCode, want)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
