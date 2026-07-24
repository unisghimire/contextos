package domain

import (
	"context"

	"github.com/unisghimire/contextos/internal/domain/entity"
)

// IndexOptions controls an indexing run.
type IndexOptions struct {
	// Root is the absolute path of the repository to index.
	Root string

	// Name overrides the repository's display name; defaults to the base name
	// of Root when empty.
	Name string

	// Force disables incremental short-circuiting and re-parses every file,
	// even those whose content hash is unchanged.
	Force bool

	// Concurrency caps the number of files parsed in parallel. Zero means the
	// indexer chooses a value based on the host's CPU count.
	Concurrency int

	// Embed, when true and an embedder is configured, computes embeddings for
	// new and changed chunks as part of the run.
	Embed bool

	// IncludeGlobs and ExcludeGlobs further constrain which files are indexed,
	// on top of the built-in ignore rules (.gitignore, vendor, node_modules).
	IncludeGlobs []string
	ExcludeGlobs []string
}

// IndexProgress is emitted periodically during a run so callers (the CLI's
// progress bar, the API's streaming endpoint) can report status. It is a
// snapshot, safe to copy.
type IndexProgress struct {
	Phase       string // "scanning", "parsing", "linking", "embedding"
	FilesTotal  int
	FilesDone   int
	CurrentFile string
	Symbols     int
}

// IndexResult summarises a completed run.
type IndexResult struct {
	Repository *entity.Repository
	// Added, Changed, Removed, Unchanged count files by disposition, making
	// the incremental behaviour observable and testable.
	Added     int
	Changed   int
	Removed   int
	Unchanged int
	// Duration is the wall-clock time of the run in nanoseconds.
	Duration int64
}

// Indexer builds and maintains the index for a repository. It orchestrates
// scanning, parsing (via the ParserRegistry), persistence (via the Store),
// graph linking, and optional embedding.
type Indexer interface {
	// Index performs a full or incremental index according to opts. Progress
	// callbacks are invoked from the calling goroutine's context and must not
	// block; pass nil to opt out.
	Index(ctx context.Context, opts IndexOptions, progress func(IndexProgress)) (*IndexResult, error)
}

// Watcher performs continuous incremental indexing in response to filesystem
// changes. It is a long-running process terminated by cancelling the context.
type Watcher interface {
	// Watch blocks, re-indexing changed files until ctx is cancelled. The
	// onIndex callback fires after each incremental update settles.
	Watch(ctx context.Context, opts IndexOptions, onIndex func(*IndexResult)) error
}
