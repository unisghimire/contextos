// Package graph resolves a repository's raw references into the aggregated,
// deduplicated edge set that backs call graphs, import graphs, and the
// architecture analyses, and reconstructs in-memory graphs from that edge set.
package graph

import (
	"context"
	"strings"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
)

// Builder is the default domain.GraphBuilder, backed by a repository.Store.
type Builder struct {
	store repository.Store
}

// New constructs a Builder.
func New(store repository.Store) *Builder { return &Builder{store: store} }

// edgeKey identifies a unique aggregated edge.
type edgeKey struct {
	kind entity.EdgeKind
	from string
	to   string
	node entity.NodeKind
}

// BuildEdges reads the repository's symbols and references and produces the
// complete, weighted edge set. Call and inheritance references are resolved to
// concrete symbols where possible; imports become file→package edges; parent
// links become containment edges.
func (b *Builder) BuildEdges(ctx context.Context, repositoryID string) ([]entity.Edge, error) {
	symbols, err := b.store.QuerySymbols(ctx, repository.SymbolFilter{RepositoryID: repositoryID})
	if err != nil {
		return nil, err
	}
	refs, err := b.store.QueryReferences(ctx, repository.ReferenceFilter{RepositoryID: repositoryID})
	if err != nil {
		return nil, err
	}

	res := newResolver(symbols)
	agg := map[edgeKey]int{}
	addEdge := func(kind entity.EdgeKind, node entity.NodeKind, from, to string) {
		if from == "" || to == "" || from == to {
			return
		}
		agg[edgeKey{kind, from, to, node}]++
	}

	// Containment edges from parent symbols to their children.
	for _, s := range symbols {
		if s.ParentID != "" {
			addEdge(entity.EdgeContains, entity.NodeSymbol, s.ParentID, s.ID)
		}
	}

	// Reference-derived edges.
	for _, r := range refs {
		switch r.Kind {
		case entity.RefCall:
			if to := res.resolve(r.ToName); to != "" {
				addEdge(entity.EdgeCall, entity.NodeSymbol, r.FromSymbolID, to)
			}
		case entity.RefInherit, entity.RefImplement:
			if to := res.resolve(r.ToName); to != "" {
				kind := entity.EdgeInherit
				if r.Kind == entity.RefImplement {
					kind = entity.EdgeImplement
				}
				addEdge(kind, entity.NodeSymbol, r.FromSymbolID, to)
			}
		case entity.RefImport:
			// File→package edge; external packages are still useful for the
			// import graph even though they resolve to no local symbol.
			addEdge(entity.EdgeImport, entity.NodePackage, r.FilePath, r.ToName)
		}
	}

	edges := make([]entity.Edge, 0, len(agg))
	for k, w := range agg {
		edges = append(edges, entity.Edge{
			RepositoryID: repositoryID,
			Kind:         k.kind,
			NodeKind:     k.node,
			FromID:       k.from,
			ToID:         k.to,
			Weight:       w,
		})
	}
	return edges, nil
}

// Load reconstructs an in-memory Graph from stored edges, optionally filtered.
func (b *Builder) Load(ctx context.Context, repositoryID string, kinds ...entity.EdgeKind) (*entity.Graph, error) {
	edges, err := b.store.ListEdges(ctx, repositoryID, kinds...)
	if err != nil {
		return nil, err
	}
	g := entity.NewGraph()
	for _, e := range edges {
		g.AddEdge(e)
	}
	return g, nil
}

// resolver maps textual reference targets to concrete symbol IDs.
type resolver struct {
	byQualified map[string]string   // qualified name -> symbol ID
	byName      map[string][]string // local name -> symbol IDs
}

func newResolver(symbols []entity.Symbol) *resolver {
	r := &resolver{
		byQualified: make(map[string]string, len(symbols)),
		byName:      make(map[string][]string),
	}
	for _, s := range symbols {
		r.byQualified[s.Qualified] = s.ID
		r.byName[s.Name] = append(r.byName[s.Name], s.ID)
	}
	return r
}

// resolve attempts to map a reference's textual target to a single symbol ID.
// It tries an exact qualified match first, then the last dotted segment as a
// local name, resolving only when the name is unambiguous. Ambiguous or
// external targets return "" and simply do not produce an edge.
func (r *resolver) resolve(toName string) string {
	if id, ok := r.byQualified[toName]; ok {
		return id
	}
	name := toName
	if i := strings.LastIndexByte(toName, '.'); i >= 0 {
		name = toName[i+1:]
	}
	if ids := r.byName[name]; len(ids) == 1 {
		return ids[0]
	}
	return ""
}

var _ domain.GraphBuilder = (*Builder)(nil)
