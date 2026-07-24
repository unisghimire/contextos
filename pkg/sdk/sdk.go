// Package sdk is the public Go API for embedding ContextOS in another program.
// It wires the storage, parsing, indexing, graph, and search components into a
// single Engine so callers get a clean facade without touching internal
// packages. Every server surface (CLI, MCP, and the future REST/gRPC servers)
// is a thin adapter over this SDK.
package sdk

import (
	"context"
	"log/slog"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
	"github.com/unisghimire/contextos/internal/graph"
	"github.com/unisghimire/contextos/internal/indexer"
	"github.com/unisghimire/contextos/internal/parser"
	"github.com/unisghimire/contextos/internal/search"
	"github.com/unisghimire/contextos/internal/storage/memstore"
)

// Engine is an opened ContextOS index. It is safe for concurrent reads; indexing
// should be performed by a single caller at a time.
type Engine struct {
	store   repository.Store
	parsers *parser.Registry
	indexer *indexer.Indexer
	graph   *graph.Builder
	search  *search.Engine
	log     *slog.Logger
}

// Option configures an Engine.
type Option func(*config)

type config struct {
	embedder domain.Embedder
	log      *slog.Logger
}

// WithEmbedder enables semantic ranking with the given embedding provider.
func WithEmbedder(e domain.Embedder) Option { return func(c *config) { c.embedder = e } }

// WithLogger sets the structured logger used across the engine.
func WithLogger(l *slog.Logger) Option { return func(c *config) { c.log = l } }

// Open opens (or creates) an index stored under dir. An empty dir yields a
// non-persistent, in-memory engine, which is convenient for tests and one-shot
// use. The returned Engine must be closed to flush pending writes to disk.
func Open(ctx context.Context, dir string, opts ...Option) (*Engine, error) {
	cfg := &config{embedder: domain.NoopEmbedder{}, log: slog.Default()}
	for _, o := range opts {
		o(cfg)
	}

	store, err := memstore.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := store.Migrate(ctx); err != nil {
		return nil, err
	}

	parsers := parser.NewRegistry()
	gb := graph.New(store)
	ix := indexer.New(store, parsers,
		indexer.WithGraphBuilder(gb), indexer.WithLogger(cfg.log))
	se := search.New(store, search.WithEmbedder(cfg.embedder), search.WithLogger(cfg.log))

	return &Engine{
		store:   store,
		parsers: parsers,
		indexer: ix,
		graph:   gb,
		search:  se,
		log:     cfg.log,
	}, nil
}

// Close flushes the index and releases resources.
func (e *Engine) Close() error { return e.store.Close() }

// Store returns the underlying store for advanced use. Prefer the typed methods
// on Engine where they exist.
func (e *Engine) Store() repository.Store { return e.store }

// Languages lists the languages with a registered parser.
func (e *Engine) Languages() []entity.Language { return e.parsers.Languages() }

// Index builds or incrementally updates the index for opts.Root.
func (e *Engine) Index(ctx context.Context, opts domain.IndexOptions, progress func(domain.IndexProgress)) (*domain.IndexResult, error) {
	return e.indexer.Index(ctx, opts, progress)
}

// Search runs a query against the index.
func (e *Engine) Search(ctx context.Context, q entity.SearchQuery) ([]entity.SearchResult, error) {
	return e.search.Search(ctx, q)
}

// Repositories returns every indexed repository.
func (e *Engine) Repositories(ctx context.Context) ([]entity.Repository, error) {
	return e.store.ListRepositories(ctx)
}

// RepositoryByRoot resolves the repository indexed at an absolute root path.
func (e *Engine) RepositoryByRoot(ctx context.Context, root string) (*entity.Repository, error) {
	return e.store.GetRepositoryByRoot(ctx, root)
}

// PrimaryRepository returns the sole indexed repository, erroring if there are
// zero or more than one. It is a convenience for the common single-repo case.
func (e *Engine) PrimaryRepository(ctx context.Context) (*entity.Repository, error) {
	repos, err := e.store.ListRepositories(ctx)
	if err != nil {
		return nil, err
	}
	switch len(repos) {
	case 0:
		return nil, domain.ErrRepositoryNotIndexed
	case 1:
		r := repos[0]
		return &r, nil
	default:
		return nil, domain.ErrRepositoryNotIndexed
	}
}

// FindSymbols returns symbols matching a filter.
func (e *Engine) FindSymbols(ctx context.Context, f repository.SymbolFilter) ([]entity.Symbol, error) {
	return e.store.QuerySymbols(ctx, f)
}

// Symbol returns a single symbol by ID.
func (e *Engine) Symbol(ctx context.Context, id string) (*entity.Symbol, error) {
	return e.store.GetSymbol(ctx, id)
}

// References returns references matching a filter (e.g. all references to a
// symbol, for "find references").
func (e *Engine) References(ctx context.Context, f repository.ReferenceFilter) ([]entity.Reference, error) {
	return e.store.QueryReferences(ctx, f)
}

// Graph reconstructs an in-memory graph of the given edge kinds.
func (e *Engine) Graph(ctx context.Context, repositoryID string, kinds ...entity.EdgeKind) (*entity.Graph, error) {
	return e.graph.Load(ctx, repositoryID, kinds...)
}

// Callers returns the symbols that call the given symbol, using the call graph.
func (e *Engine) Callers(ctx context.Context, repositoryID, symbolID string) ([]entity.Symbol, error) {
	g, err := e.graph.Load(ctx, repositoryID, entity.EdgeCall)
	if err != nil {
		return nil, err
	}
	return e.symbolsFor(ctx, edgeSources(g.In[symbolID])), nil
}

// Callees returns the symbols the given symbol calls.
func (e *Engine) Callees(ctx context.Context, repositoryID, symbolID string) ([]entity.Symbol, error) {
	g, err := e.graph.Load(ctx, repositoryID, entity.EdgeCall)
	if err != nil {
		return nil, err
	}
	return e.symbolsFor(ctx, edgeTargets(g.Out[symbolID])), nil
}

// symbolsFor resolves a set of symbol IDs to symbols, skipping any that no
// longer exist.
func (e *Engine) symbolsFor(ctx context.Context, ids []string) []entity.Symbol {
	out := make([]entity.Symbol, 0, len(ids))
	for _, id := range ids {
		if s, err := e.store.GetSymbol(ctx, id); err == nil {
			out = append(out, *s)
		}
	}
	return out
}

func edgeSources(edges []entity.Edge) []string {
	out := make([]string, 0, len(edges))
	for _, e := range edges {
		out = append(out, e.FromID)
	}
	return out
}

func edgeTargets(edges []entity.Edge) []string {
	out := make([]string, 0, len(edges))
	for _, e := range edges {
		out = append(out, e.ToID)
	}
	return out
}
