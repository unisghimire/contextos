package domain

import (
	"context"

	"github.com/unisghimire/contextos/internal/domain/entity"
)

// SearchEngine executes queries against an indexed repository. It hides the
// mechanics of keyword ranking, vector similarity, and rank fusion behind a
// single Search method, choosing the appropriate strategy from the query's
// mode and the availability of an embedder.
type SearchEngine interface {
	// Search returns ranked results for a query. It never returns a nil slice
	// on success; an empty slice means no matches.
	Search(ctx context.Context, q entity.SearchQuery) ([]entity.SearchResult, error)
}

// VectorIndex is an in-memory nearest-neighbour structure over chunk
// embeddings. It is rebuilt from the store on demand and kept small enough to
// live in RAM for repositories in the multi-million-line range. Implementations
// trade recall for speed (exact brute-force for small sets, HNSW for large).
type VectorIndex interface {
	// Add registers a vector under a chunk ID. Vectors must match Dimensions.
	Add(chunkID string, vec []float32)

	// Search returns the k chunk IDs whose vectors are most similar to query,
	// paired with their similarity scores in descending order.
	Search(query []float32, k int) []Neighbor

	// Len reports how many vectors are indexed.
	Len() int
}

// Neighbor is a single nearest-neighbour result from a VectorIndex.
type Neighbor struct {
	ChunkID string
	Score   float64
}
