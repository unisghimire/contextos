package entity

// Repository represents a single codebase that ContextOS has indexed. A
// ContextOS store may hold several repositories; the RepositoryID scopes every
// file, symbol, edge, and chunk to its owner.
type Repository struct {
	// ID is a stable identifier derived from the absolute root path.
	ID string `json:"id"`

	// Name is a human-friendly label, defaulting to the directory base name.
	Name string `json:"name"`

	// Root is the absolute, cleaned filesystem path of the repository root.
	Root string `json:"root"`

	// Commit is the VCS revision the index was last built from, when the root
	// is a git working tree. Empty for non-git directories.
	Commit string `json:"commit,omitempty"`

	// Branch is the checked-out branch name at index time, when known.
	Branch string `json:"branch,omitempty"`

	// IndexedAt is the Unix-nanosecond timestamp of the last completed index.
	IndexedAt int64 `json:"indexed_at"`

	// Stats is a denormalised snapshot for fast `stats` queries.
	Stats RepositoryStats `json:"stats"`
}

// RepositoryStats is a rollup of index-wide counters. It is recomputed at the
// end of each index pass and cached on the Repository so that `contextos stats`
// is O(1) rather than a full table scan.
type RepositoryStats struct {
	Files          int              `json:"files"`
	IndexedFiles   int              `json:"indexed_files"`
	Symbols        int              `json:"symbols"`
	References      int              `json:"references"`
	Edges          int              `json:"edges"`
	Lines          uint64           `json:"lines"`
	Bytes          uint64           `json:"bytes"`
	FilesByLanguage map[Language]int `json:"files_by_language,omitempty"`
	SymbolsByKind  map[SymbolKind]int `json:"symbols_by_kind,omitempty"`
}

// ComputeRepositoryID derives a Repository.ID from its absolute root path.
func ComputeRepositoryID(root string) string {
	return ComputeID(root, KindUnknown, "repository", 0)
}

// EnsureID populates the repository's ID if unset.
func (r *Repository) EnsureID() {
	if r.ID == "" {
		r.ID = ComputeRepositoryID(r.Root)
	}
}
