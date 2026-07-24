// Package domain declares the port interfaces (in the hexagonal-architecture
// sense) that connect ContextOS's core to its adapters. The concrete
// implementations — a stdlib-based Go parser, a tree-sitter parser, a SQLite
// store, an Ollama embedder — live in outer packages and depend inward on
// these contracts, never the reverse.
package domain

import (
	"context"

	"github.com/unisghimire/contextos/internal/domain/entity"
)

// ParseRequest is the input to a language parser: the raw bytes of a single
// source file together with the identifiers needed to attribute the symbols it
// produces.
type ParseRequest struct {
	RepositoryID string
	FilePath     string // repository-relative, slash-separated
	Source       []byte
}

// ParseResult is the structured output of parsing one file. A parser is
// responsible only for what is knowable from a single file in isolation:
// the symbols it defines and the references it makes. Cross-file resolution
// (linking a reference's ToName to a concrete ToSymbolID) is the job of the
// graph builder, which sees the whole repository.
type ParseResult struct {
	Symbols    []entity.Symbol
	References []entity.Reference
}

// LanguageParser converts source bytes into symbols and references for one
// language. Implementations must be safe for concurrent use: the indexer runs
// many Parse calls in parallel across a worker pool.
type LanguageParser interface {
	// Language reports which language this parser handles.
	Language() entity.Language

	// Parse analyses a single file. It must not return a nil result together
	// with a nil error. On a recoverable syntax error it should return the
	// partial result it managed to extract along with a non-nil error, so the
	// indexer can record best-effort symbols from imperfect files.
	Parse(ctx context.Context, req ParseRequest) (*ParseResult, error)
}

// ParserRegistry resolves a LanguageParser for a given language. The core
// depends on this interface so that the built-in parsers and any plugin-
// contributed ones are discovered through a single, uniform lookup.
type ParserRegistry interface {
	// ParserFor returns the parser registered for lang, or (nil, false) when
	// no parser is available for it.
	ParserFor(lang entity.Language) (LanguageParser, bool)

	// Languages lists every language for which a parser is registered.
	Languages() []entity.Language
}
