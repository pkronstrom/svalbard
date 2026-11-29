package embedder

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestVectorBlobRoundTrip(t *testing.T) {
	original := []float32{0.1, -0.5, 3.14, 0, math.MaxFloat32}
	blob := VectorToBlob(original)

	if len(blob) != len(original)*4 {
		t.Fatalf("blob length = %d, want %d", len(blob), len(original)*4)
	}

	restored := blobToVector(blob)
	if len(restored) != len(original) {
		t.Fatalf("restored length = %d, want %d", len(restored), len(original))
	}
	for i := range original {
		if restored[i] != original[i] {
			t.Errorf("restored[%d] = %v, want %v", i, restored[i], original[i])
		}
	}
}

func TestVectorBlobEmpty(t *testing.T) {
	blob := VectorToBlob(nil)
	if len(blob) != 0 {
		t.Fatalf("empty vector blob = %d bytes", len(blob))
	}
	restored := blobToVector(nil)
	if len(restored) != 0 {
		t.Fatalf("empty blob restored = %d elements", len(restored))
	}
}

func TestParseEmbeddingFlat(t *testing.T) {
	raw := []byte(`[0.1, 0.2, 0.3]`)
	vec, err := parseEmbedding(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(vec) != 3 {
		t.Fatalf("len = %d", len(vec))
	}
	if vec[0] < 0.09 || vec[0] > 0.11 {
		t.Errorf("vec[0] = %v", vec[0])
	}
}

func TestParseEmbeddingNested(t *testing.T) {
	raw := []byte(`[[0.4, 0.5]]`)
	vec, err := parseEmbedding(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(vec) != 2 {
		t.Fatalf("len = %d", len(vec))
	}
}

func TestTruncateDims(t *testing.T) {
	vec := []float32{3.0, 4.0, 99.0, 99.0}
	result := TruncateDims(vec, 2)
	if len(result) != 2 {
		t.Fatalf("len = %d, want 2", len(result))
	}
	// 3/5=0.6, 4/5=0.8 (3-4-5 triangle)
	if math.Abs(float64(result[0])-0.6) > 1e-5 {
		t.Errorf("result[0] = %f, want 0.6", result[0])
	}
	if math.Abs(float64(result[1])-0.8) > 1e-5 {
		t.Errorf("result[1] = %f, want 0.8", result[1])
	}
	// Check magnitude is 1.0
	var mag float64
	for _, v := range result {
		mag += float64(v) * float64(v)
	}
	if math.Abs(mag-1.0) > 1e-6 {
		t.Errorf("not unit vector: magnitude^2 = %f", mag)
	}
}

func TestTruncateDimsNoTruncation(t *testing.T) {
	vec := []float32{0.6, 0.8}
	result := TruncateDims(vec, 10)
	if len(result) != 2 {
		t.Fatalf("should not grow: len = %d", len(result))
	}
}

func TestTruncateDimsZeroVector(t *testing.T) {
	vec := []float32{0, 0, 0}
	result := TruncateDims(vec, 2)
	if len(result) != 2 {
		t.Fatalf("len = %d, want 2", len(result))
	}
	// Zero vector stays zero
	for _, v := range result {
		if v != 0 {
			t.Errorf("expected zero, got %f", v)
		}
	}
}

func TestParseContextLimitErrorExceedContext(t *testing.T) {
	body := []byte(`{"error":{"code":400,"message":"input (608 tokens) is larger than the max context size (512 tokens).\nskipping","type":"exceed_context_size_error","n_prompt_tokens":608,"n_ctx":512}}`)
	got := parseContextLimitError(body)
	if got == nil {
		t.Fatal("parseContextLimitError returned nil for exceed_context_size_error")
	}
	if got.PromptTokens != 608 {
		t.Errorf("PromptTokens = %d, want 608", got.PromptTokens)
	}
	if got.ContextSize != 512 {
		t.Errorf("ContextSize = %d, want 512", got.ContextSize)
	}
}

func TestParseContextLimitErrorPhysicalBatch(t *testing.T) {
	// Exact payload from an observed wikiciv failure: type=server_error and
	// values are only present in the message string, not structured fields.
	body := []byte(`{"error":{"code":500,"message":"input (7825 tokens) is too large to process. increase the physical batch size (current batch size: 4096)","type":"server_error"}}`)
	got := parseContextLimitError(body)
	if got == nil {
		t.Fatal("parseContextLimitError returned nil for physical-batch server_error")
	}
	if got.PromptTokens != 7825 {
		t.Errorf("PromptTokens = %d, want 7825", got.PromptTokens)
	}
	if got.ContextSize != 4096 {
		t.Errorf("ContextSize = %d, want 4096", got.ContextSize)
	}
}

func TestParseContextLimitErrorUnrelated(t *testing.T) {
	body := []byte(`{"error":{"code":500,"message":"something else","type":"server_error"}}`)
	if got := parseContextLimitError(body); got != nil {
		t.Fatalf("expected nil for unrelated server_error, got %+v", got)
	}
}

func TestFindEmbeddingModel(t *testing.T) {
	dir := t.TempDir()
	embedDir := filepath.Join(dir, "models", "embed")
	os.MkdirAll(embedDir, 0o755)

	// No model — should error.
	_, err := FindEmbeddingModel(dir)
	if err == nil {
		t.Fatal("expected error when no model present")
	}

	// Add a model.
	modelPath := filepath.Join(embedDir, "nomic-embed-text-v1.5.Q8_0.gguf")
	os.WriteFile(modelPath, []byte("fake"), 0o644)

	found, err := FindEmbeddingModel(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found != modelPath {
		t.Errorf("found = %q, want %q", found, modelPath)
	}

	// macOS resource fork files should be skipped.
	dotPath := filepath.Join(embedDir, "._nomic-embed-text-v1.5.Q8_0.gguf")
	os.WriteFile(dotPath, []byte("fake"), 0o644)
	os.Remove(modelPath)

	_, err = FindEmbeddingModel(dir)
	if err == nil {
		t.Fatal("expected error when only ._ file present")
	}
}

// blobToVector unpacks a little-endian float32 blob into a vector.
func blobToVector(blob []byte) []float32 {
	n := len(blob) / 4
	vec := make([]float32, n)
	for i := range n {
		vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return vec
}
