// Package search implements the SearchEngine port. The current engine fuses two
// lexical signals — symbol-name relevance and chunk-content relevance — using
// reciprocal rank fusion. It is structured so that a vector-similarity signal
// (semantic search via embeddings) slots in as a third ranked list without
// changing callers: the fusion, filtering, and de-duplication stay identical.
package search

import (
	"context"
	"log/slog"
	"path"
	"sort"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
)

// defaultLimit caps results when a query does not specify one.
const defaultLimit = 20

// rrfK is the reciprocal-rank-fusion damping constant. 60 is the value from the
// original Cormack et al. paper and works well across heterogeneous rankers.
const rrfK = 60.0

// Engine is the default domain.SearchEngine.
type Engine struct {
	store    repository.Store
	embedder domain.Embedder
	log      *slog.Logger
}

// Option configures an Engine.
type Option func(*Engine)

// WithEmbedder supplies an embedding provider to enable semantic ranking. When
// omitted, the engine runs in keyword-only mode.
func WithEmbedder(e domain.Embedder) Option { return func(en *Engine) { en.embedder = e } }

// WithLogger sets the structured logger.
func WithLogger(l *slog.Logger) Option { return func(en *Engine) { en.log = l } }

// New constructs an Engine.
func New(store repository.Store, opts ...Option) *Engine {
	e := &Engine{store: store, embedder: domain.NoopEmbedder{}, log: slog.Default()}
	for _, o := range opts {
		o(e)
	}
	return e
}

// Search executes a query and returns ranked, filtered, de-duplicated results.
func (e *Engine) Search(ctx context.Context, q entity.SearchQuery) ([]entity.SearchResult, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	// Over-fetch from each ranker so fusion and filtering have candidates to
	// work with before the final cut.
	fetch := limit * 3

	symResults, err := e.store.SearchSymbols(ctx, q.RepositoryID, q.Text, fetch)
	if err != nil {
		return nil, err
	}
	chunkResults, err := e.store.SearchChunks(ctx, q.RepositoryID, q.Text, fetch)
	if err != nil {
		return nil, err
	}

	fused := fuse(symResults, chunkResults)
	filtered := fused[:0]
	for _, r := range fused {
		if matchesFilters(r, q) {
			filtered = append(filtered, r)
		}
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

// fused pairs a result with its accumulated fusion score.
type scored struct {
	result entity.SearchResult
	score  float64
}

// fuse merges ranked lists with reciprocal rank fusion, de-duplicating so that a
// symbol and the chunk derived from it collapse into a single, richer result.
func fuse(lists ...[]entity.SearchResult) []entity.SearchResult {
	byKey := map[string]*scored{}
	order := []string{}
	for _, list := range lists {
		for rank, r := range list {
			key := dedupKey(r)
			s, ok := byKey[key]
			if !ok {
				s = &scored{result: r}
				byKey[key] = s
				order = append(order, key)
			} else {
				// Prefer the representation that carries a symbol.
				if s.result.Symbol == nil && r.Symbol != nil {
					sym := r.Symbol
					s.result.Symbol = sym
					if s.result.Snippet == "" {
						s.result.Snippet = r.Snippet
					}
				}
				if s.result.Chunk == nil && r.Chunk != nil {
					s.result.Chunk = r.Chunk
				}
			}
			s.score += 1.0 / (rrfK + float64(rank+1))
		}
	}

	out := make([]entity.SearchResult, 0, len(order))
	for _, key := range order {
		s := byKey[key]
		s.result.Score = s.score
		out = append(out, s.result)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// dedupKey groups results that refer to the same code. A chunk derived from a
// symbol shares that symbol's ID, so the two merge.
func dedupKey(r entity.SearchResult) string {
	switch {
	case r.Symbol != nil:
		return "sym:" + r.Symbol.ID
	case r.Chunk != nil && r.Chunk.SymbolID != "":
		return "sym:" + r.Chunk.SymbolID
	case r.Chunk != nil:
		return "chunk:" + r.Chunk.ID
	default:
		return ""
	}
}

// matchesFilters applies the query's language, kind, and path constraints.
func matchesFilters(r entity.SearchResult, q entity.SearchQuery) bool {
	lang := resultLanguage(r)
	if len(q.Languages) > 0 && !containsLang(q.Languages, lang) {
		return false
	}
	if len(q.Kinds) > 0 {
		if r.Symbol == nil || !containsKind(q.Kinds, r.Symbol.Kind) {
			return false
		}
	}
	if q.PathGlob != "" {
		if ok, _ := path.Match(q.PathGlob, r.FilePath()); !ok {
			return false
		}
	}
	return true
}

func resultLanguage(r entity.SearchResult) entity.Language {
	switch {
	case r.Symbol != nil:
		return r.Symbol.Language
	case r.Chunk != nil:
		return r.Chunk.Language
	default:
		return entity.LangUnknown
	}
}

func containsLang(ls []entity.Language, l entity.Language) bool {
	for _, x := range ls {
		if x == l {
			return true
		}
	}
	return false
}

func containsKind(ks []entity.SymbolKind, k entity.SymbolKind) bool {
	for _, x := range ks {
		if x == k {
			return true
		}
	}
	return false
}

var _ domain.SearchEngine = (*Engine)(nil)
