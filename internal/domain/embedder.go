package domain

import "context"

// Embedder turns text into a dense vector. It is the single seam through which
// ContextOS talks to any embedding backend — Ollama, a llama.cpp server, an
// ONNX model, or a remote API contributed by a plugin. The core never imports
// a provider directly; it depends only on this interface, which keeps the
// engine fully functional (keyword search) when no embedder is configured.
type Embedder interface {
	// Embed returns one vector per input string, in the same order. All
	// returned vectors share the dimensionality reported by Dimensions.
	// Implementations should batch internally where the backend allows it.
	Embed(ctx context.Context, texts []string) ([][]float32, error)

	// Dimensions reports the fixed length of the vectors this embedder
	// produces, so the vector index can be pre-sized and mismatches rejected.
	Dimensions() int

	// ID is a stable name for the model/provider (e.g. "ollama:nomic-embed-text").
	// It is persisted alongside vectors so that changing models invalidates
	// stale embeddings.
	ID() string
}

// NoopEmbedder is a null implementation used when embeddings are disabled. It
// reports zero dimensions and refuses to embed, which the search engine treats
// as a signal to fall back to keyword-only ranking.
type NoopEmbedder struct{}

// Embed always returns an error indicating embeddings are unavailable.
func (NoopEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	return nil, ErrEmbeddingsDisabled
}

// Dimensions reports zero.
func (NoopEmbedder) Dimensions() int { return 0 }

// ID identifies the noop provider.
func (NoopEmbedder) ID() string { return "noop" }
