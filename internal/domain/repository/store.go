// Package repository declares the persistence port for ContextOS. The
// interfaces here describe everything the core needs to durably store and
// query an index, without committing to any particular database. The default
// implementation is a pure-Go SQLite store (internal/storage/sqlite); a DuckDB
// or in-memory implementation can be substituted wholesale.
//
// The interfaces follow the interface-segregation principle: the indexer needs
// write methods, the search engine needs query methods, and each depends only
// on the slice it uses. Store aggregates them for wiring and transactions.
package repository

import (
	"context"

	"github.com/unisghimire/contextos/internal/domain/entity"
)

// SymbolFilter narrows a symbol query. Empty fields impose no constraint, so
// the zero value matches every symbol in the repository.
type SymbolFilter struct {
	RepositoryID string
	// NamePrefix, when set, matches symbols whose name begins with it
	// (case-insensitive). Used by fast "jump to symbol" lookups.
	NamePrefix string
	// NameExact, when set, requires an exact (case-sensitive) name match.
	NameExact string
	Kinds     []entity.SymbolKind
	Languages []entity.Language
	// ExportedOnly restricts results to the public API surface.
	ExportedOnly bool
	// ParentID, when set, returns only the children of that symbol.
	ParentID string
	// PathGlob filters by repository-relative path using shell-glob syntax.
	PathGlob string
	Limit    int
}

// ReferenceFilter narrows a reference query.
type ReferenceFilter struct {
	RepositoryID string
	// FromSymbolID returns references originating inside a given symbol.
	FromSymbolID string
	// ToSymbolID returns references targeting a given symbol (find references).
	ToSymbolID string
	// ToName returns references to an unresolved textual target.
	ToName string
	Kinds  []entity.ReferenceKind
	Limit  int
}

// RepositoryStore persists Repository aggregates.
type RepositoryStore interface {
	UpsertRepository(ctx context.Context, r *entity.Repository) error
	GetRepository(ctx context.Context, id string) (*entity.Repository, error)
	GetRepositoryByRoot(ctx context.Context, root string) (*entity.Repository, error)
	ListRepositories(ctx context.Context) ([]entity.Repository, error)
	// DeleteRepository removes a repository and, by cascade, all of its files,
	// symbols, references, edges, and chunks.
	DeleteRepository(ctx context.Context, id string) error
}

// FileStore persists File records and is the basis of incremental indexing:
// the indexer compares stored hashes against the working tree to decide what
// to re-parse.
type FileStore interface {
	UpsertFile(ctx context.Context, f *entity.File) error
	GetFileByPath(ctx context.Context, repositoryID, path string) (*entity.File, error)
	ListFiles(ctx context.Context, repositoryID string) ([]entity.File, error)
	// DeleteFile removes a file and cascades to its symbols, references, and
	// chunks. Used when a file disappears from the working tree.
	DeleteFile(ctx context.Context, id string) error
}

// SymbolStore persists and queries Symbols.
type SymbolStore interface {
	InsertSymbols(ctx context.Context, symbols []entity.Symbol) error
	GetSymbol(ctx context.Context, id string) (*entity.Symbol, error)
	// DeleteSymbolsByFile removes every symbol defined in a file, called
	// before re-inserting the freshly parsed set.
	DeleteSymbolsByFile(ctx context.Context, fileID string) error
	QuerySymbols(ctx context.Context, f SymbolFilter) ([]entity.Symbol, error)
}

// ReferenceStore persists and queries References.
type ReferenceStore interface {
	InsertReferences(ctx context.Context, refs []entity.Reference) error
	DeleteReferencesByFile(ctx context.Context, fileID string) error
	QueryReferences(ctx context.Context, f ReferenceFilter) ([]entity.Reference, error)
}

// EdgeStore persists graph edges. Edges are derived data rebuilt as a set for
// a repository, so the primary write operation replaces them atomically.
type EdgeStore interface {
	ReplaceEdges(ctx context.Context, repositoryID string, edges []entity.Edge) error
	ListEdges(ctx context.Context, repositoryID string, kinds ...entity.EdgeKind) ([]entity.Edge, error)
}

// ChunkStore persists retrievable chunks and their embeddings.
type ChunkStore interface {
	InsertChunks(ctx context.Context, chunks []entity.Chunk) error
	DeleteChunksByFile(ctx context.Context, fileID string) error
	GetChunk(ctx context.Context, id string) (*entity.Chunk, error)
	// ChunksMissingEmbedding streams chunks that have no vector yet, so the
	// embedding step can process them in batches without loading the corpus.
	ChunksMissingEmbedding(ctx context.Context, repositoryID string, limit int) ([]entity.Chunk, error)
	// SetEmbedding stores a computed vector for a chunk.
	SetEmbedding(ctx context.Context, chunkID string, vec []float32) error
	// AllChunksWithEmbedding returns every chunk that has a vector, used to
	// build the in-memory vector index for semantic search.
	AllChunksWithEmbedding(ctx context.Context, repositoryID string) ([]entity.Chunk, error)
}

// LexicalStore provides the keyword-search primitives backed by the database's
// full-text/trigram capabilities. The search engine composes these with the
// vector index to implement hybrid search.
type LexicalStore interface {
	// SearchSymbols ranks symbols by lexical relevance to text.
	SearchSymbols(ctx context.Context, repositoryID, text string, limit int) ([]entity.SearchResult, error)
	// SearchChunks ranks chunks by lexical relevance to text.
	SearchChunks(ctx context.Context, repositoryID, text string, limit int) ([]entity.SearchResult, error)
}

// Store is the full persistence surface, aggregating every sub-store and
// adding lifecycle and transaction control. The indexer performs all of a
// file's writes inside Tx so that a crash mid-index never leaves a partially
// updated file.
type Store interface {
	RepositoryStore
	FileStore
	SymbolStore
	ReferenceStore
	EdgeStore
	ChunkStore
	LexicalStore

	// Migrate creates or upgrades the schema to the current version. It is
	// idempotent and safe to call on every startup.
	Migrate(ctx context.Context) error

	// Tx runs fn against a transaction-scoped Store. Returning a non-nil error
	// rolls back; returning nil commits. Nested Tx calls are not supported.
	Tx(ctx context.Context, fn func(ctx context.Context, s Store) error) error

	// Close releases the underlying database handle.
	Close() error
}
