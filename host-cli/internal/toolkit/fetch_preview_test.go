package toolkit

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestFetchPreviewNormalizesAndCaches(t *testing.T) {
	var src bytes.Buffer
	if err := png.Encode(&src, image.NewRGBA(image.Rect(0, 0, 960, 720))); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write(src.Bytes())
	}))
	defer fixture.Close()
	dir := t.TempDir()
	name, err := FetchPreview(context.Background(), dir, fixture.URL+"/cover.png")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(name) != ".jpg" {
		t.Fatalf("thumbnail %q is not a JPEG", name)
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	again, err := FetchPreview(context.Background(), dir, fixture.URL+"/cover.png")
	if err != nil || again != name || requests.Load() != 1 {
		t.Fatalf("second fetch: %q %v after %d requests, want the cached file", again, err, requests.Load())
	}
}
