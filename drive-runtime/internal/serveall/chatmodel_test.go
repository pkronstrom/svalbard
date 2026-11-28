package serveall

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pkronstrom/svalbard/drive-runtime/internal/llamaserve"
)

// Serve everything starts the model and context chosen under Settings, as
// Chat does, and never stops to ask.
func TestChatModelFollowsSettings(t *testing.T) {
	driveRoot := t.TempDir()
	for _, dir := range []string{"models", ".svalbard"} {
		if err := os.MkdirAll(filepath.Join(driveRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, model := range []string{"alpha-4B.gguf", "beta-12B.gguf"} {
		if err := os.WriteFile(filepath.Join(driveRoot, "models", model), []byte("gguf"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settingsJSON := `{"ai": {"default_model": "beta-12B", "context": "fast"}}`
	if err := os.WriteFile(filepath.Join(driveRoot, ".svalbard", "settings.json"), []byte(settingsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	model, ctxSize, err := chatModel(driveRoot)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(model) != "beta-12B.gguf" || ctxSize != llamaserve.ContextForModel(model, llamaserve.CtxFast) {
		t.Fatalf("chatModel = %s, %d; want beta-12B.gguf at the fast context", filepath.Base(model), ctxSize)
	}
}
