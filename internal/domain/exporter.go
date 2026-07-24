package domain

import (
	"context"

	"github.com/unisghimire/contextos/internal/domain/entity"
)

// ExportFormat names a target consumer of exported context. Each maps to an
// Exporter that knows the idioms and framing that consumer responds best to
// (system-prompt conventions, fenced-block styles, file-reference syntax).
type ExportFormat string

const (
	ExportClaude  ExportFormat = "claude"
	ExportCodex   ExportFormat = "codex"
	ExportCursor  ExportFormat = "cursor"
	ExportGemini  ExportFormat = "gemini"
	ExportOpenAI  ExportFormat = "openai"
	ExportGeneric ExportFormat = "generic"
	ExportJSON    ExportFormat = "json"
	ExportMarkdown ExportFormat = "markdown"
)

// ContextBundle is the assembled, ranked, deduplicated context that an
// exporter renders. It is produced by the compression layer from raw search
// results and repository facts, already fitted to a token budget.
type ContextBundle struct {
	Repository *entity.Repository

	// Query is the original user intent that produced this bundle, echoed so
	// exporters can frame the context ("Relevant code for: …").
	Query string

	// Chunks are the retrieved code fragments, in priority order.
	Chunks []entity.Chunk

	// Symbols are salient symbol summaries (signatures + docs) included for
	// structural awareness even when their bodies were dropped for budget.
	Symbols []entity.Symbol

	// Overview is an optional architectural summary prepended to the context.
	Overview string

	// TotalTokens is the estimated token footprint of the rendered bundle.
	TotalTokens int
}

// ExportRequest parameterises a render.
type ExportRequest struct {
	Bundle ContextBundle
	Format ExportFormat
	// TokenBudget is the ceiling the exporter must respect; it may drop
	// lower-priority chunks to stay within it.
	TokenBudget int
}

// ExportResult is the rendered output.
type ExportResult struct {
	// Content is the formatted text ready to paste into or feed to the target.
	Content string
	// Tokens is the estimated token count of Content.
	Tokens int
	// Format echoes the format that produced this result.
	Format ExportFormat
	// Dropped counts chunks omitted to honour the budget, for transparency.
	Dropped int
}

// Exporter renders a ContextBundle for a specific consumer.
type Exporter interface {
	Format() ExportFormat
	Export(ctx context.Context, req ExportRequest) (*ExportResult, error)
}

// ExporterRegistry resolves an Exporter by format, spanning both built-in and
// plugin-contributed exporters.
type ExporterRegistry interface {
	ExporterFor(format ExportFormat) (Exporter, bool)
	Formats() []ExportFormat
}
