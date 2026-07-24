package entity

import (
	"crypto/sha256"
	"encoding/binary"
	"strings"
)

// SymbolKind classifies what a symbol is. Like Language, it is a string so
// plugins may introduce new kinds and so persisted data stays legible.
type SymbolKind string

// The canonical symbol kinds. Language adapters map their native node types
// onto this shared vocabulary so that cross-language queries ("find all
// interfaces") behave consistently.
const (
	KindUnknown     SymbolKind = ""
	KindPackage     SymbolKind = "package"
	KindModule      SymbolKind = "module"
	KindNamespace   SymbolKind = "namespace"
	KindImport      SymbolKind = "import"
	KindFunction    SymbolKind = "function"
	KindMethod      SymbolKind = "method"
	KindConstructor SymbolKind = "constructor"
	KindClass       SymbolKind = "class"
	KindStruct      SymbolKind = "struct"
	KindInterface   SymbolKind = "interface"
	KindEnum        SymbolKind = "enum"
	KindEnumMember  SymbolKind = "enum_member"
	KindTrait       SymbolKind = "trait"
	KindTypeAlias   SymbolKind = "type_alias"
	KindField       SymbolKind = "field"
	KindProperty    SymbolKind = "property"
	KindVariable    SymbolKind = "variable"
	KindConstant    SymbolKind = "constant"
	KindParameter   SymbolKind = "parameter"
	KindMacro       SymbolKind = "macro"
	KindDecorator   SymbolKind = "decorator"
)

// IsCallable reports whether a symbol of this kind can appear as the target of
// a call edge. It is used by the call-graph builder to decide which references
// are worth resolving.
func (k SymbolKind) IsCallable() bool {
	switch k {
	case KindFunction, KindMethod, KindConstructor:
		return true
	default:
		return false
	}
}

// IsType reports whether the kind denotes a type definition. Used by
// implementation and inheritance analysis.
func (k SymbolKind) IsType() bool {
	switch k {
	case KindClass, KindStruct, KindInterface, KindEnum, KindTrait, KindTypeAlias:
		return true
	default:
		return false
	}
}

// Visibility captures the access level of a symbol, normalised across
// languages (Go's exported/unexported, Java/C#'s modifiers, Python's
// convention-based privacy, …).
type Visibility string

const (
	VisibilityUnknown   Visibility = ""
	VisibilityPublic    Visibility = "public"
	VisibilityProtected Visibility = "protected"
	VisibilityPrivate   Visibility = "private"
	VisibilityInternal  Visibility = "internal"
)

// Symbol is a named, addressable code entity: a function, type, field,
// constant, and so on. It is the atom of ContextOS's index — search, graph
// edges, and context export all resolve to symbols.
type Symbol struct {
	// ID is a stable, content-addressed identifier (see ComputeID). It is
	// deterministic across runs on unchanged code, which is what makes
	// incremental indexing and graph edges durable.
	ID string `json:"id"`

	// Name is the local, unqualified identifier (e.g. "ServeHTTP").
	Name string `json:"name"`

	// Qualified is the fully-qualified name including container path
	// (e.g. "net/http.Server.ServeHTTP"). It is the human-facing unique key.
	Qualified string `json:"qualified"`

	Kind       SymbolKind `json:"kind"`
	Language   Language   `json:"language"`
	Visibility Visibility `json:"visibility"`

	// FileID references the File this symbol is defined in.
	FileID string `json:"file_id"`
	// FilePath is the repository-relative path, duplicated here so a Symbol is
	// self-describing in exports without a File join.
	FilePath string `json:"file_path"`

	// Range spans the entire definition (signature + body). NameRange spans
	// just the identifier, which is what editors highlight on "go to symbol".
	Range     Range `json:"range"`
	NameRange Range `json:"name_range"`

	// Signature is the reconstructed declaration line without the body
	// (e.g. "func (s *Server) ServeHTTP(w ResponseWriter, r *Request)").
	Signature string `json:"signature,omitempty"`

	// Doc is the leading documentation comment, stripped of comment markers.
	Doc string `json:"doc,omitempty"`

	// ParentID is the ID of the enclosing symbol (the struct a field belongs
	// to, the class a method belongs to), or empty for top-level symbols.
	ParentID string `json:"parent_id,omitempty"`

	// Container is the qualified name of the enclosing scope, used for display
	// and for resolving references without a parent lookup.
	Container string `json:"container,omitempty"`

	// Exported is a fast boolean derived from Visibility for the common query
	// "public API surface only".
	Exported bool `json:"exported"`
}

// ComputeID derives a Symbol's stable identifier from the properties that make
// it unique within a repository: its file, kind, qualified name, and starting
// byte. Two symbols that are semantically the same across an unchanged reindex
// receive the same ID; moving a symbol within a file (changing its start byte)
// yields a new ID, which is the desired behaviour for incremental diffing.
//
// The result is a 16-byte hex string — short enough to be cheap as a map key
// and SQLite primary key, wide enough to make collisions negligible.
func ComputeID(filePath string, kind SymbolKind, qualified string, startByte uint32) string {
	h := sha256.New()
	h.Write([]byte(filePath))
	h.Write([]byte{0})
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write([]byte(qualified))
	h.Write([]byte{0})
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], startByte)
	h.Write(b[:])
	sum := h.Sum(nil)
	return encodeHex(sum[:8])
}

// EnsureID populates the symbol's ID from its own fields if it is not already
// set, and derives Exported from Visibility. It is the canonical finaliser a
// parser calls before emitting a symbol.
func (s *Symbol) EnsureID() {
	if s.ID == "" {
		s.ID = ComputeID(s.FilePath, s.Kind, s.Qualified, s.Range.Start.Byte)
	}
	s.Exported = s.Visibility == VisibilityPublic ||
		(s.Visibility == VisibilityUnknown && isExportedByConvention(s.Name))
}

// isExportedByConvention provides a reasonable default for languages that do
// not carry explicit visibility on every node: an initial uppercase letter
// (Go) or the absence of a leading underscore (Python-ish) reads as public.
func isExportedByConvention(name string) bool {
	if name == "" {
		return false
	}
	if strings.HasPrefix(name, "_") {
		return false
	}
	r := rune(name[0])
	return r >= 'A' && r <= 'Z'
}

const hexdigits = "0123456789abcdef"

// encodeHex is a tiny allocation-light hex encoder for fixed short inputs; it
// avoids pulling encoding/hex into the hot path of ID computation.
func encodeHex(b []byte) string {
	out := make([]byte, len(b)*2)
	for i, c := range b {
		out[i*2] = hexdigits[c>>4]
		out[i*2+1] = hexdigits[c&0x0f]
	}
	return string(out)
}
