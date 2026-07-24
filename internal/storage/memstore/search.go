package memstore

import (
	"context"
	"sort"
	"strings"

	"github.com/unisghimire/contextos/internal/domain/entity"
)

// SearchSymbols ranks symbols by lexical relevance to text. It is a scored
// linear scan: exact and prefix name matches rank highest, followed by
// substring matches on the name and the fully-qualified name. This is the
// keyword half of hybrid search and works with no external dependencies.
func (s *Store) SearchSymbols(_ context.Context, repositoryID, text string, limit int) ([]entity.SearchResult, error) {
	terms := tokenize(text)
	if len(terms) == 0 {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	var results []entity.SearchResult
	for _, sym := range s.idx.symbols {
		if repositoryID != "" && s.idx.repoOfFile(sym.FileID) != repositoryID {
			continue
		}
		score := scoreSymbol(sym, terms)
		if score <= 0 {
			continue
		}
		snippet := sym.Signature
		if snippet == "" {
			snippet = sym.Qualified
		}
		symCopy := sym
		results = append(results, entity.SearchResult{
			Score:   score,
			Symbol:  &symCopy,
			Snippet: snippet,
		})
	}
	sortResults(results)
	return capResults(results, limit), nil
}

// SearchChunks ranks chunks by term frequency in their content.
func (s *Store) SearchChunks(_ context.Context, repositoryID, text string, limit int) ([]entity.SearchResult, error) {
	terms := tokenize(text)
	if len(terms) == 0 {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	var results []entity.SearchResult
	for _, c := range s.idx.chunks {
		if repositoryID != "" && c.RepositoryID != repositoryID {
			continue
		}
		lower := strings.ToLower(c.Content)
		var score float64
		for _, t := range terms {
			score += float64(strings.Count(lower, t))
		}
		if score <= 0 {
			continue
		}
		chunkCopy := c
		results = append(results, entity.SearchResult{
			Score:   score,
			Chunk:   &chunkCopy,
			Snippet: snippetAround(c.Content, terms),
		})
	}
	sortResults(results)
	return capResults(results, limit), nil
}

// scoreSymbol computes a relevance score for a symbol against query terms.
func scoreSymbol(sym entity.Symbol, terms []string) float64 {
	name := strings.ToLower(sym.Name)
	qual := strings.ToLower(sym.Qualified)
	var score float64
	for _, t := range terms {
		switch {
		case name == t:
			score += 100
		case strings.HasPrefix(name, t):
			score += 60
		case strings.Contains(name, t):
			score += 40
		case strings.Contains(qual, t):
			score += 20
		}
	}
	if score == 0 {
		return 0
	}
	// Prefer exported, "important" kinds slightly so public API surfaces first.
	if sym.Exported {
		score *= 1.1
	}
	switch sym.Kind {
	case entity.KindFunction, entity.KindMethod, entity.KindStruct,
		entity.KindInterface, entity.KindClass:
		score *= 1.05
	}
	return score
}

// snippetAround returns a short excerpt of content centred on the first line
// that contains any of the terms.
func snippetAround(content string, terms []string) string {
	lines := strings.Split(content, "\n")
	for _, ln := range lines {
		low := strings.ToLower(ln)
		for _, t := range terms {
			if strings.Contains(low, t) {
				return strings.TrimSpace(ln)
			}
		}
	}
	trimmed := strings.TrimSpace(content)
	if len(trimmed) > 160 {
		return trimmed[:160] + "…"
	}
	return trimmed
}

// tokenize splits a query into lowercase alphanumeric terms.
func tokenize(text string) []string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r == '_' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	out := fields[:0]
	for _, f := range fields {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func sortResults(r []entity.SearchResult) {
	sort.SliceStable(r, func(i, j int) bool { return r[i].Score > r[j].Score })
}

func capResults(r []entity.SearchResult, limit int) []entity.SearchResult {
	if limit > 0 && len(r) > limit {
		return r[:limit]
	}
	return r
}

// --- sort & contains helpers ----------------------------------------------

func sortRepos(r []entity.Repository) {
	sort.Slice(r, func(i, j int) bool { return r[i].Name < r[j].Name })
}

func sortFiles(f []entity.File) {
	sort.Slice(f, func(i, j int) bool { return f[i].Path < f[j].Path })
}

func sortSymbols(s []entity.Symbol) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].FilePath != s[j].FilePath {
			return s[i].FilePath < s[j].FilePath
		}
		return s[i].Range.Start.Byte < s[j].Range.Start.Byte
	})
}

func sortRefs(r []entity.Reference) {
	sort.Slice(r, func(i, j int) bool {
		if r[i].FilePath != r[j].FilePath {
			return r[i].FilePath < r[j].FilePath
		}
		return r[i].Range.Start.Byte < r[j].Range.Start.Byte
	})
}

func containsKind(ks []entity.SymbolKind, k entity.SymbolKind) bool {
	for _, x := range ks {
		if x == k {
			return true
		}
	}
	return false
}

func containsLang(ls []entity.Language, l entity.Language) bool {
	for _, x := range ls {
		if x == l {
			return true
		}
	}
	return false
}

func containsRefKind(ks []entity.ReferenceKind, k entity.ReferenceKind) bool {
	for _, x := range ks {
		if x == k {
			return true
		}
	}
	return false
}

func containsEdgeKind(ks []entity.EdgeKind, k entity.EdgeKind) bool {
	for _, x := range ks {
		if x == k {
			return true
		}
	}
	return false
}
