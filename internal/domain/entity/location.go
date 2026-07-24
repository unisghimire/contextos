package entity

import "fmt"

// Position is a zero-based (line, column) coordinate within a source file.
//
// Lines and columns are zero-based to match tree-sitter and the Language
// Server Protocol, which minimises off-by-one conversions in the parser
// adapters. Presentation layers (CLI, docs) add one when displaying to humans.
// Column counts UTF-8 bytes, not runes, so that offsets align with Byte.
type Position struct {
	Line   uint32 `json:"line"`
	Column uint32 `json:"column"`
	// Byte is the absolute byte offset from the start of the file. It is the
	// canonical anchor used for slicing source text; Line/Column are derived
	// conveniences for display and ranking.
	Byte uint32 `json:"byte"`
}

// Before reports whether p occurs strictly before other in the file, using the
// byte offset as the authority.
func (p Position) Before(other Position) bool { return p.Byte < other.Byte }

// String renders the position as "line:column" using one-based, human-facing
// coordinates.
func (p Position) String() string { return fmt.Sprintf("%d:%d", p.Line+1, p.Column+1) }

// Range is a half-open span [Start, End) within a single source file.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Contains reports whether pos falls within the range, treating the range as
// half-open so that adjacent ranges do not overlap.
func (r Range) Contains(pos Position) bool {
	return pos.Byte >= r.Start.Byte && pos.Byte < r.End.Byte
}

// Overlaps reports whether two ranges share any byte.
func (r Range) Overlaps(other Range) bool {
	return r.Start.Byte < other.End.Byte && other.Start.Byte < r.End.Byte
}

// Lines returns the inclusive count of source lines the range spans.
func (r Range) Lines() uint32 {
	if r.End.Line < r.Start.Line {
		return 0
	}
	return r.End.Line - r.Start.Line + 1
}

// ByteLen returns the number of bytes the range covers.
func (r Range) ByteLen() uint32 {
	if r.End.Byte < r.Start.Byte {
		return 0
	}
	return r.End.Byte - r.Start.Byte
}

// String renders the range as "startLine:startCol-endLine:endCol".
func (r Range) String() string { return fmt.Sprintf("%s-%s", r.Start, r.End) }
