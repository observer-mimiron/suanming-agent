// This test file belongs to the LLM adapter layer.
// It verifies embedding model construction and protects the related contract from regressions.
// It wraps model providers; domain prompts and contracts stay outside this package.
package modelclient

import (
	"context"
	"testing"
)

func TestNewEmbedder_ReturnsNonNilWhenApiKeySet(t *testing.T) {
	cfg := EmbeddingConfig{
		APIKey:  "sk-test",
		BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		Model:   "text-embedding-v4",
	}
	embedder, err := NewEmbedder(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewEmbedder err: %v", err)
	}
	if embedder == nil {
		t.Fatal("embedder is nil")
	}
}

func TestNewEmbedder_ReturnsNilWhenApiKeyEmpty(t *testing.T) {
	cfg := EmbeddingConfig{
		APIKey: "",
	}
	embedder, err := NewEmbedder(context.Background(), cfg)
	if err != nil {
		t.Fatalf("expected nil err when api key empty, got %v", err)
	}
	if embedder != nil {
		t.Fatal("expected nil embedder when api key empty")
	}
}
