package indexer

import "github.com/unisghimire/contextos/internal/domain/entity"

// chunkableKinds are the symbol kinds whose source text is worth storing as a
// retrievable chunk. Declarations (functions, methods, types) carry meaningful,
// self-contained context; fields, parameters, and individual variables do not
// and would only dilute search results.
var chunkableKinds = map[entity.SymbolKind]struct{}{
	entity.KindFunction:  {},
	entity.KindMethod:    {},
	entity.KindStruct:    {},
	entity.KindInterface: {},
	entity.KindClass:     {},
	entity.KindEnum:      {},
	entity.KindTypeAlias: {},
	entity.KindTrait:     {},
}

// chunksFrom derives retrieval chunks from a file's symbols by slicing the
// source over each chunkable symbol's byte range. The chunk carries a token
// estimate so the context compressor can pack results within a budget.
func chunksFrom(file entity.File, symbols []entity.Symbol, src []byte) []entity.Chunk {
	var out []entity.Chunk
	n := uint32(len(src))
	for _, sym := range symbols {
		if _, ok := chunkableKinds[sym.Kind]; !ok {
			continue
		}
		start, end := sym.Range.Start.Byte, sym.Range.End.Byte
		if start >= end || end > n {
			continue
		}
		content := string(src[start:end])
		chunk := entity.Chunk{
			RepositoryID: file.RepositoryID,
			FileID:       file.ID,
			FilePath:     file.Path,
			Language:     file.Language,
			SymbolID:     sym.ID,
			Content:      content,
			Range:        sym.Range,
			Tokens:       estimateTokens(content),
		}
		chunk.EnsureID()
		out = append(out, chunk)
	}
	return out
}

// estimateTokens approximates the LLM token count of text using the widely used
// ~4-characters-per-token heuristic. It is intentionally cheap: exact counts
// depend on a specific tokenizer, which is a provider concern, not the index's.
func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	return (len(s) + 3) / 4
}
