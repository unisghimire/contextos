package entity

// This file defines the result types produced by the analysis layer. They are
// plain data so they can be serialised to JSON for the API, rendered as tables
// by the CLI, or embedded in generated documentation without transformation.

// Cycle is a strongly-connected group of nodes that mutually depend on one
// another — a circular dependency. Members are node identifiers (file paths for
// the import graph, qualified symbol names for the call graph) in a stable
// order so that reports are reproducible.
type Cycle struct {
	Kind    EdgeKind `json:"kind"`
	Members []string `json:"members"`
}

// DeadSymbol is a symbol with no inbound references that is not an entrypoint,
// export, or test — a candidate for removal. Confidence reflects how sure the
// detector is, since dynamic dispatch and reflection can produce false
// positives.
type DeadSymbol struct {
	Symbol     Symbol  `json:"symbol"`
	Reason     string  `json:"reason"`
	Confidence float64 `json:"confidence"`
}

// ComplexityScore reports the cyclomatic complexity of a single symbol along
// with the raw counts that produced it, so reports can explain their numbers.
type ComplexityScore struct {
	SymbolID   string `json:"symbol_id"`
	Qualified  string `json:"qualified"`
	FilePath   string `json:"file_path"`
	Cyclomatic int    `json:"cyclomatic"`
	Lines      uint32 `json:"lines"`
	// Branches, Loops, and Returns are the components summed into Cyclomatic,
	// surfaced for actionable feedback.
	Branches int `json:"branches"`
	Loops    int `json:"loops"`
	Returns  int `json:"returns"`
}

// Module is an architectural grouping of files (typically a directory or
// package) with rolled-up coupling metrics. Instability follows Robert
// Martin's definition: efferent / (afferent + efferent), ranging 0 (maximally
// stable) to 1 (maximally unstable).
type Module struct {
	Path        string  `json:"path"`
	Files       int     `json:"files"`
	Symbols     int     `json:"symbols"`
	Lines       uint64  `json:"lines"`
	Afferent    int     `json:"afferent"` // incoming dependencies (Ca)
	Efferent    int     `json:"efferent"` // outgoing dependencies (Ce)
	Instability float64 `json:"instability"`
}

// ArchitectureReport is the top-level structural summary of a repository.
type ArchitectureReport struct {
	Modules       []Module `json:"modules"`
	Cycles        []Cycle  `json:"cycles"`
	Entrypoints   []Symbol `json:"entrypoints"`
	MaxComplexity []ComplexityScore `json:"max_complexity"`
	// LayerViolations lists edges that cross architectural layers the wrong
	// way (e.g. domain depending on an adapter), when layer rules are defined.
	LayerViolations []Edge `json:"layer_violations,omitempty"`
}
