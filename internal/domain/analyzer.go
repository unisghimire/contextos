package domain

import (
	"context"

	"github.com/unisghimire/contextos/internal/domain/entity"
)

// GraphBuilder resolves a repository's raw references into the aggregated,
// deduplicated edge set that backs every graph query, and reconstructs
// in-memory graphs from that edge set on demand.
type GraphBuilder interface {
	// BuildEdges reads the repository's symbols and references and produces the
	// complete edge set (call, import, reference, inherit, implement, contains)
	// to be persisted via EdgeStore.ReplaceEdges. It is called at the end of an
	// index run, once all files are parsed and symbols are resolvable.
	BuildEdges(ctx context.Context, repositoryID string) ([]entity.Edge, error)

	// Load reconstructs an in-memory Graph from stored edges, optionally
	// restricted to specific edge kinds (e.g. only EdgeCall for a call graph).
	Load(ctx context.Context, repositoryID string, kinds ...entity.EdgeKind) (*entity.Graph, error)
}

// Analyzer computes higher-order insights over the index and graphs. Each
// method is independent so callers pay only for the analysis they request.
type Analyzer interface {
	// Architecture produces the top-level structural report: modules with
	// coupling metrics, cycles, entrypoints, and complexity hotspots.
	Architecture(ctx context.Context, repositoryID string) (*entity.ArchitectureReport, error)

	// Cycles detects circular dependencies in the graph of the given kind
	// (import cycles across files, or recursion groups in the call graph).
	Cycles(ctx context.Context, repositoryID string, kind entity.EdgeKind) ([]entity.Cycle, error)

	// DeadCode finds symbols with no inbound references that are neither
	// entrypoints, exported API, nor tests.
	DeadCode(ctx context.Context, repositoryID string) ([]entity.DeadSymbol, error)

	// Complexity ranks symbols by cyclomatic complexity, returning the top
	// `limit` hotspots (all of them when limit <= 0).
	Complexity(ctx context.Context, repositoryID string, limit int) ([]entity.ComplexityScore, error)
}

// DocGenerator renders human-facing documentation from the index: READMEs,
// module summaries, and diagrams. Diagram output is textual (Mermaid) so it
// renders on GitHub and in Markdown viewers without a toolchain.
type DocGenerator interface {
	// Kind identifies what this generator produces (e.g. "readme",
	// "package-diagram", "sequence-diagram", "er-diagram").
	Kind() string
	// Generate produces documentation for a repository. The returned string is
	// complete, self-contained Markdown.
	Generate(ctx context.Context, repositoryID string) (string, error)
}
