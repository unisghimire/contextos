package entity

// ReferenceKind describes the nature of a usage of a symbol at a particular
// site. It is finer-grained than EdgeKind: many references between the same
// pair of symbols collapse into a single weighted graph edge, but each
// individual reference retains its own source location for "find references".
type ReferenceKind string

const (
	RefCall      ReferenceKind = "call"      // a function/method invocation
	RefImport    ReferenceKind = "import"    // an import/use of a module or symbol
	RefRead      ReferenceKind = "read"      // reading a variable/field/constant
	RefWrite     ReferenceKind = "write"     // assigning to a variable/field
	RefType      ReferenceKind = "type"      // using a type in a signature or annotation
	RefInherit   ReferenceKind = "inherit"   // extending a class / embedding a struct
	RefImplement ReferenceKind = "implement" // satisfying an interface/trait
	RefInstantiate ReferenceKind = "instantiate" // constructing an instance of a type
)

// Reference is a single site where one piece of code refers to a symbol. The
// FromSymbolID may be empty when the reference occurs at file scope (e.g. a
// top-level import) rather than inside another symbol's body.
type Reference struct {
	// ID is a stable identifier for the reference site.
	ID string `json:"id"`

	RepositoryID string `json:"repository_id"`

	Kind ReferenceKind `json:"kind"`

	// FromSymbolID is the enclosing symbol that contains this reference, or
	// empty for file-scope references.
	FromSymbolID string `json:"from_symbol_id,omitempty"`

	// ToSymbolID is the referenced symbol when it could be resolved within the
	// repository. When resolution fails (external dependency, dynamic call),
	// it is empty and ToName carries the unresolved textual target.
	ToSymbolID string `json:"to_symbol_id,omitempty"`

	// ToName is the textual name of the target as written at the call site,
	// retained even when ToSymbolID resolves so that unresolved and external
	// references remain searchable.
	ToName string `json:"to_name"`

	FilePath string `json:"file_path"`
	Range    Range  `json:"range"`
}

// Resolved reports whether the reference was linked to a symbol in the index.
func (r Reference) Resolved() bool { return r.ToSymbolID != "" }

// ComputeReferenceID derives a stable ID for a reference from its site.
func ComputeReferenceID(filePath string, kind ReferenceKind, toName string, startByte uint32) string {
	return ComputeID(filePath, SymbolKind(kind), toName, startByte)
}

// EnsureID populates the reference's ID if unset.
func (r *Reference) EnsureID() {
	if r.ID == "" {
		r.ID = ComputeReferenceID(r.FilePath, r.Kind, r.ToName, r.Range.Start.Byte)
	}
}
