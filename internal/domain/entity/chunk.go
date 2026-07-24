package entity

// Chunk is a retrievable unit of source text used by semantic and keyword
// search. Chunks are derived from symbols (a function body, a type definition)
// or, for files without extractable symbols, from fixed-size sliding windows.
// Keeping retrieval at chunk granularity — rather than whole files — is what
// lets ContextOS return tight, token-efficient context.
type Chunk struct {
	// ID is a stable identifier for the chunk.
	ID string `json:"id"`

	RepositoryID string `json:"repository_id"`
	FileID       string `json:"file_id"`
	FilePath     string `json:"file_path"`
	Language     Language `json:"language"`

	// SymbolID links the chunk to the symbol it was derived from, when any.
	SymbolID string `json:"symbol_id,omitempty"`

	// Content is the raw source text of the chunk.
	Content string `json:"content"`

	Range Range `json:"range"`

	// Tokens is the estimated token count of Content, used by the context
	// compressor to pack results within a budget.
	Tokens int `json:"tokens"`

	// Embedding is the dense vector representation of Content, populated only
	// when an embedding provider is configured. It is omitted from JSON when
	// empty to keep exports small.
	Embedding []float32 `json:"embedding,omitempty"`
}

// HasEmbedding reports whether a vector has been computed for the chunk.
func (c Chunk) HasEmbedding() bool { return len(c.Embedding) > 0 }

// ComputeChunkID derives a stable ID for a chunk from its file and span.
func ComputeChunkID(filePath string, startByte, endByte uint32) string {
	return ComputeID(filePath, SymbolKind("chunk"), "", startByte^(endByte<<1))
}

// EnsureID populates the chunk's ID if unset.
func (c *Chunk) EnsureID() {
	if c.ID == "" {
		c.ID = ComputeChunkID(c.FilePath, c.Range.Start.Byte, c.Range.End.Byte)
	}
}
