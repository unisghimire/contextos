package entity

// SearchMode selects how a query is interpreted by the search engine.
type SearchMode string

const (
	// SearchKeyword matches lexically against symbol names and chunk content
	// (trigram / full-text). Fast and dependency-free.
	SearchKeyword SearchMode = "keyword"
	// SearchSemantic ranks by embedding similarity. Requires a configured
	// embedding provider; degrades gracefully to keyword when unavailable.
	SearchSemantic SearchMode = "semantic"
	// SearchHybrid fuses keyword and semantic rankings (reciprocal rank
	// fusion). The default when embeddings are available.
	SearchHybrid SearchMode = "hybrid"
)

// SearchQuery describes a search request. Zero values are sensible defaults:
// keyword mode, no filters, a reasonable result cap applied by the engine.
type SearchQuery struct {
	RepositoryID string     `json:"repository_id"`
	Text         string     `json:"text"`
	Mode         SearchMode `json:"mode"`

	// Limit caps the number of results; the engine substitutes a default when
	// this is zero.
	Limit int `json:"limit"`

	// Filters narrow the candidate set before ranking.
	Languages []Language   `json:"languages,omitempty"`
	Kinds     []SymbolKind `json:"kinds,omitempty"`
	PathGlob  string       `json:"path_glob,omitempty"`
}

// SearchResult is one ranked hit. A result references either a symbol or a
// chunk (often both, when a chunk was derived from a symbol) and carries a
// score and a display snippet.
type SearchResult struct {
	// Score is the engine's relevance score; higher is more relevant. Scores
	// are only comparable within a single result set.
	Score float64 `json:"score"`

	Symbol *Symbol `json:"symbol,omitempty"`
	Chunk  *Chunk  `json:"chunk,omitempty"`

	// Snippet is a short, highlighted excerpt suitable for CLI or API display.
	Snippet string `json:"snippet,omitempty"`

	// Matches lists the specific ranges within the snippet that matched, for
	// terminal highlighting.
	Matches []Range `json:"matches,omitempty"`
}

// FilePath returns the path of whichever underlying entity the result carries.
func (r SearchResult) FilePath() string {
	switch {
	case r.Symbol != nil:
		return r.Symbol.FilePath
	case r.Chunk != nil:
		return r.Chunk.FilePath
	default:
		return ""
	}
}
