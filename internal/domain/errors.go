package domain

import "errors"

// Sentinel errors shared across the domain. Callers compare with errors.Is so
// that adapters may wrap these with context while preserving the class.
var (
	// ErrNotFound is returned by stores when a requested entity does not exist.
	ErrNotFound = errors.New("contextos: not found")

	// ErrEmbeddingsDisabled indicates a semantic operation was attempted with
	// no embedding provider configured. Callers should fall back to keyword
	// search rather than surfacing this to the user.
	ErrEmbeddingsDisabled = errors.New("contextos: embeddings disabled")

	// ErrNoParser indicates no parser is registered for a file's language.
	ErrNoParser = errors.New("contextos: no parser for language")

	// ErrUnsupportedExportFormat indicates a requested export target has no
	// registered exporter.
	ErrUnsupportedExportFormat = errors.New("contextos: unsupported export format")

	// ErrRepositoryNotIndexed indicates an operation requires an index that
	// has not yet been built.
	ErrRepositoryNotIndexed = errors.New("contextos: repository not indexed")
)
