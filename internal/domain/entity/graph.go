package entity

// EdgeKind classifies a directed relationship in one of ContextOS's graphs.
// Where a ReferenceKind describes a single syntactic site, an EdgeKind
// describes an aggregated relationship between two nodes.
type EdgeKind string

const (
	EdgeImport    EdgeKind = "import"    // file/package imports file/package
	EdgeCall      EdgeKind = "call"      // symbol calls symbol
	EdgeReference EdgeKind = "reference" // symbol references symbol (generic)
	EdgeInherit   EdgeKind = "inherit"   // type inherits/embeds type
	EdgeImplement EdgeKind = "implement" // type implements interface
	EdgeContains  EdgeKind = "contains"  // symbol contains symbol (struct→field)
)

// NodeKind distinguishes what an edge endpoint identifies, because ContextOS
// maintains several overlaid graphs (a symbol call graph, a file import graph)
// sharing one edge table.
type NodeKind string

const (
	NodeSymbol  NodeKind = "symbol"
	NodeFile    NodeKind = "file"
	NodePackage NodeKind = "package"
)

// Edge is a directed, weighted relationship between two nodes. Weight counts
// how many underlying references produced the edge (e.g. a function that calls
// another five times yields one edge with Weight 5), which the graph and
// complexity analyses use for ranking.
type Edge struct {
	RepositoryID string `json:"repository_id"`

	Kind     EdgeKind `json:"kind"`
	NodeKind NodeKind `json:"node_kind"`

	FromID string `json:"from_id"`
	ToID   string `json:"to_id"`

	Weight int `json:"weight"`
}

// Graph is an in-memory adjacency representation built on demand from the
// stored edge set. It is deliberately simple — a node list plus forward and
// reverse adjacency — because the analyses layered on top (cycle detection,
// reachability, fan-in/fan-out) only need efficient neighbour iteration.
type Graph struct {
	// Nodes is the set of node IDs present in the graph.
	Nodes map[string]struct{}
	// Out maps a node to its outgoing edges.
	Out map[string][]Edge
	// In maps a node to its incoming edges (the reverse index), which powers
	// "find callers" and fan-in metrics without a full scan.
	In map[string][]Edge
}

// NewGraph returns an empty graph ready for AddEdge.
func NewGraph() *Graph {
	return &Graph{
		Nodes: make(map[string]struct{}),
		Out:   make(map[string][]Edge),
		In:    make(map[string][]Edge),
	}
}

// AddEdge inserts an edge and registers both endpoints as nodes.
func (g *Graph) AddEdge(e Edge) {
	g.Nodes[e.FromID] = struct{}{}
	g.Nodes[e.ToID] = struct{}{}
	g.Out[e.FromID] = append(g.Out[e.FromID], e)
	g.In[e.ToID] = append(g.In[e.ToID], e)
}

// OutDegree returns the number of outgoing edges from a node (fan-out).
func (g *Graph) OutDegree(id string) int { return len(g.Out[id]) }

// InDegree returns the number of incoming edges to a node (fan-in).
func (g *Graph) InDegree(id string) int { return len(g.In[id]) }

// Len returns the number of nodes in the graph.
func (g *Graph) Len() int { return len(g.Nodes) }
