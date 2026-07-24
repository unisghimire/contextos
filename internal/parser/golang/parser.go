// Package golang implements domain.LanguageParser for Go using the standard
// library's own parser (go/parser + go/ast). This gives ContextOS the highest
// possible fidelity for Go — the same front end the compiler uses — with zero
// third-party dependencies and no CGO, which is why Go is a first-class,
// always-available backend even when tree-sitter grammars are not built in.
package golang

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"strconv"
	"strings"
	"sync"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
)

// Parser parses Go source files. The zero value is ready to use and safe for
// concurrent use by multiple goroutines.
type Parser struct{}

// New returns a Go parser.
func New() *Parser { return &Parser{} }

// Language reports that this parser handles Go.
func (*Parser) Language() entity.Language { return entity.LangGo }

// printerConfig renders AST fragments compactly for signatures and type names.
// It is stateless and shared; go/printer is safe for concurrent Fprint calls.
var printerConfig = &printer.Config{Mode: printer.UseSpaces, Tabwidth: 4}

// bufPool recycles the small buffers used for rendering signatures, keeping
// the parser allocation-light on large repositories.
var bufPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// Parse implements domain.LanguageParser. On a syntax error it returns whatever
// symbols it could recover from the partial AST together with the error, so the
// indexer can still surface best-effort results for imperfect files.
func (p *Parser) Parse(_ context.Context, req domain.ParseRequest) (*domain.ParseResult, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, req.FilePath, req.Source,
		parser.ParseComments|parser.SkipObjectResolution)
	if file == nil {
		return &domain.ParseResult{}, err
	}

	w := &walker{
		fset:     fset,
		src:      req.Source,
		repoID:   req.RepositoryID,
		filePath: req.FilePath,
		fileID:   entity.ComputeFileID(req.RepositoryID, req.FilePath),
		pkg:      file.Name.Name,
		types:    make(map[string]string),
	}
	w.walk(file)

	// err is non-nil for syntactically invalid files; we still return the
	// partial result so downstream stages degrade gracefully.
	return &domain.ParseResult{Symbols: w.symbols, References: w.references}, err
}

// walker accumulates symbols and references from a single file. It is not
// shared across files, so it needs no synchronisation.
type walker struct {
	fset     *token.FileSet
	src      []byte
	repoID   string
	filePath string
	fileID   string
	pkg      string

	// types maps a local type name to the ID of its symbol, so methods and
	// fields defined in the same file can be linked to their parent type.
	types map[string]string

	symbols    []entity.Symbol
	references []entity.Reference
}

func (w *walker) walk(file *ast.File) {
	// First pass: register type declarations so later methods/fields can find
	// their parent, and so we can attach fields as children.
	for _, decl := range file.Decls {
		if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.TYPE {
			w.declareTypes(gd)
		}
	}
	// Second pass: everything else (imports, values, functions/methods, and the
	// bodies of the types declared above).
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			switch d.Tok {
			case token.IMPORT:
				w.walkImports(d)
			case token.CONST, token.VAR:
				w.walkValues(d)
			}
		case *ast.FuncDecl:
			w.walkFunc(d)
		}
	}
}

// declareTypes emits the type symbols and their fields/methods, and records
// each type's ID in w.types for later parent linking.
func (w *walker) declareTypes(gd *ast.GenDecl) {
	for _, spec := range gd.Specs {
		ts, ok := spec.(*ast.TypeSpec)
		if !ok {
			continue
		}
		kind := typeKind(ts)
		sym := w.newSymbol(ts.Name, kind, w.pkg+"."+ts.Name.Name, "")
		sym.Range = w.rangeOf(specStart(gd, ts), ts.End())
		sym.Doc = docText(ts.Doc, gd.Doc)
		sym.Signature = w.typeSignature(ts)
		sym.EnsureID()
		w.types[ts.Name.Name] = sym.ID
		w.symbols = append(w.symbols, sym)

		switch t := ts.Type.(type) {
		case *ast.StructType:
			w.walkStructFields(t, sym.ID, sym.Qualified)
		case *ast.InterfaceType:
			w.walkInterfaceMethods(t, sym.ID, sym.Qualified)
		}
	}
}

func (w *walker) walkStructFields(st *ast.StructType, parentID, parentQual string) {
	if st.Fields == nil {
		return
	}
	for _, field := range st.Fields.List {
		if len(field.Names) == 0 {
			// Embedded field: record composition as an inheritance edge.
			w.addRef(entity.RefInherit, parentID, w.renderExpr(field.Type), field.Type)
			continue
		}
		for _, name := range field.Names {
			sym := w.newSymbol(name, entity.KindField, parentQual+"."+name.Name, parentQual)
			sym.ParentID = parentID
			sym.Range = w.rangeOf(field.Pos(), field.End())
			sym.Doc = docText(field.Doc, nil)
			sym.Signature = name.Name + " " + w.renderExpr(field.Type)
			sym.EnsureID()
			w.symbols = append(w.symbols, sym)
		}
	}
}

func (w *walker) walkInterfaceMethods(it *ast.InterfaceType, parentID, parentQual string) {
	if it.Methods == nil {
		return
	}
	for _, field := range it.Methods.List {
		if len(field.Names) == 0 {
			// Embedded interface: an implementation/inheritance relationship.
			w.addRef(entity.RefInherit, parentID, w.renderExpr(field.Type), field.Type)
			continue
		}
		for _, name := range field.Names {
			sym := w.newSymbol(name, entity.KindMethod, parentQual+"."+name.Name, parentQual)
			sym.ParentID = parentID
			sym.Range = w.rangeOf(field.Pos(), field.End())
			sym.Doc = docText(field.Doc, nil)
			if ft, ok := field.Type.(*ast.FuncType); ok {
				sym.Signature = name.Name + strings.TrimPrefix(w.renderExpr(ft), "func")
			}
			sym.EnsureID()
			w.symbols = append(w.symbols, sym)
		}
	}
}

func (w *walker) walkImports(gd *ast.GenDecl) {
	for _, spec := range gd.Specs {
		is, ok := spec.(*ast.ImportSpec)
		if !ok || is.Path == nil {
			continue
		}
		path, err := strconv.Unquote(is.Path.Value)
		if err != nil {
			path = strings.Trim(is.Path.Value, "`\"")
		}
		w.addRef(entity.RefImport, "", path, is)
	}
}

func (w *walker) walkValues(gd *ast.GenDecl) {
	kind := entity.KindVariable
	if gd.Tok == token.CONST {
		kind = entity.KindConstant
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for _, name := range vs.Names {
			if name.Name == "_" {
				continue
			}
			sym := w.newSymbol(name, kind, w.pkg+"."+name.Name, w.pkg)
			sym.Range = w.rangeOf(specStart(gd, vs), vs.End())
			sym.Doc = docText(vs.Doc, gd.Doc)
			if vs.Type != nil {
				sym.Signature = name.Name + " " + w.renderExpr(vs.Type)
			}
			sym.EnsureID()
			w.symbols = append(w.symbols, sym)
		}
	}
}

func (w *walker) walkFunc(fn *ast.FuncDecl) {
	kind := entity.KindFunction
	qualified := w.pkg + "." + fn.Name.Name
	container := w.pkg
	var parentID string

	if fn.Recv != nil && len(fn.Recv.List) == 1 {
		kind = entity.KindMethod
		recv := recvTypeName(fn.Recv.List[0].Type)
		if recv != "" {
			qualified = w.pkg + "." + recv + "." + fn.Name.Name
			container = w.pkg + "." + recv
			parentID = w.types[recv] // links within the same file when known
		}
	}

	sym := w.newSymbol(fn.Name, kind, qualified, container)
	sym.ParentID = parentID
	sym.Range = w.rangeOf(fn.Pos(), fn.End())
	sym.Doc = docText(fn.Doc, nil)
	sym.Signature = w.funcSignature(fn)
	sym.EnsureID()
	w.symbols = append(w.symbols, sym)

	// Collect call references originating inside this function's body.
	if fn.Body != nil {
		w.collectCalls(fn.Body, sym.ID)
	}
}

// collectCalls records a RefCall for every call expression in body, attributing
// it to the enclosing symbol fromID.
func (w *walker) collectCalls(body *ast.BlockStmt, fromID string) {
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if name := calleeName(call.Fun); name != "" {
			w.addRefFrom(entity.RefCall, fromID, name, call.Fun)
		}
		return true
	})
}

// newSymbol constructs a Symbol with the common fields populated, deriving
// visibility from Go's exported/unexported rule.
func (w *walker) newSymbol(name *ast.Ident, kind entity.SymbolKind, qualified, container string) entity.Symbol {
	vis := entity.VisibilityPrivate
	if ast.IsExported(name.Name) {
		vis = entity.VisibilityPublic
	}
	return entity.Symbol{
		Name:       name.Name,
		Qualified:  qualified,
		Kind:       kind,
		Language:   entity.LangGo,
		Visibility: vis,
		FilePath:   w.filePath,
		FileID:     w.fileID,
		NameRange:  w.rangeOf(name.Pos(), name.End()),
		Container:  container,
	}
}

func (w *walker) addRef(kind entity.ReferenceKind, fromID, toName string, node ast.Node) {
	w.addRefFrom(kind, fromID, toName, node)
}

func (w *walker) addRefFrom(kind entity.ReferenceKind, fromID, toName string, node ast.Node) {
	ref := entity.Reference{
		RepositoryID: w.repoID,
		Kind:         kind,
		FromSymbolID: fromID,
		ToName:       toName,
		FilePath:     w.filePath,
		Range:        w.rangeOf(node.Pos(), node.End()),
	}
	ref.EnsureID()
	w.references = append(w.references, ref)
}

// --- position & rendering helpers -----------------------------------------

func (w *walker) rangeOf(start, end token.Pos) entity.Range {
	return entity.Range{Start: w.posOf(start), End: w.posOf(end)}
}

func (w *walker) posOf(pos token.Pos) entity.Position {
	p := w.fset.Position(pos)
	line, col := p.Line-1, p.Column-1
	if line < 0 {
		line = 0
	}
	if col < 0 {
		col = 0
	}
	return entity.Position{Line: uint32(line), Column: uint32(col), Byte: uint32(p.Offset)}
}

func (w *walker) renderExpr(expr ast.Expr) string {
	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer bufPool.Put(buf)
	if err := printerConfig.Fprint(buf, w.fset, expr); err != nil {
		return ""
	}
	return buf.String()
}

// funcSignature renders a function or method declaration without its body.
func (w *walker) funcSignature(fn *ast.FuncDecl) string {
	shallow := *fn
	shallow.Body = nil
	shallow.Doc = nil
	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer bufPool.Put(buf)
	if err := printerConfig.Fprint(buf, w.fset, &shallow); err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimSuffix(buf.String(), "\n"))
}

// typeSignature renders a compact one-line signature for a type declaration,
// collapsing struct/interface bodies to their keyword.
func (w *walker) typeSignature(ts *ast.TypeSpec) string {
	var b strings.Builder
	b.WriteString("type ")
	b.WriteString(ts.Name.Name)
	if ts.TypeParams != nil {
		b.WriteString(w.typeParamString(ts.TypeParams))
	}
	if ts.Assign.IsValid() {
		b.WriteString(" =")
	}
	switch ts.Type.(type) {
	case *ast.StructType:
		b.WriteString(" struct")
	case *ast.InterfaceType:
		b.WriteString(" interface")
	default:
		b.WriteString(" ")
		b.WriteString(w.renderExpr(ts.Type))
	}
	return b.String()
}

// --- free functions --------------------------------------------------------

// typeKind maps a type spec to a SymbolKind. A struct or interface literal maps
// to its kind; every other form (`type X = Y` aliases and `type X Y` defined
// types) is modelled as KindTypeAlias for query purposes.
func typeKind(ts *ast.TypeSpec) entity.SymbolKind {
	switch ts.Type.(type) {
	case *ast.StructType:
		return entity.KindStruct
	case *ast.InterfaceType:
		return entity.KindInterface
	default:
		return entity.KindTypeAlias
	}
}

// recvTypeName extracts the base type name from a method receiver expression,
// unwrapping pointers and generic instantiations: (s *Server) → "Server",
// (l List[T]) → "List".
func recvTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return recvTypeName(e.X)
	case *ast.IndexExpr:
		return recvTypeName(e.X)
	case *ast.IndexListExpr:
		return recvTypeName(e.X)
	default:
		return ""
	}
}

// calleeName renders the textual target of a call expression: a bare function
// name for local calls, or "recv.Method" / "pkg.Func" for selector calls.
func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok {
			return x.Name + "." + f.Sel.Name
		}
		return f.Sel.Name
	case *ast.IndexExpr: // generic function instantiation: F[T](...)
		return calleeName(f.X)
	case *ast.IndexListExpr:
		return calleeName(f.X)
	default:
		return ""
	}
}

// docText returns the cleaned text of the first non-nil comment group.
func docText(primary, fallback *ast.CommentGroup) string {
	if primary != nil {
		return strings.TrimSpace(primary.Text())
	}
	if fallback != nil {
		return strings.TrimSpace(fallback.Text())
	}
	return ""
}

// specStart returns the position at which a spec's symbol effectively begins,
// preferring the spec's own start so grouped declarations report per-symbol
// ranges rather than the whole group's range.
func specStart(_ *ast.GenDecl, spec ast.Node) token.Pos {
	return spec.Pos()
}

// typeParamString renders a type-parameter list as "[T any, K comparable]" for
// inclusion in a type signature.
func (w *walker) typeParamString(fl *ast.FieldList) string {
	var parts []string
	for _, f := range fl.List {
		names := make([]string, 0, len(f.Names))
		for _, n := range f.Names {
			names = append(names, n.Name)
		}
		constraint := w.renderExpr(f.Type)
		if len(names) == 0 {
			parts = append(parts, constraint)
			continue
		}
		parts = append(parts, strings.Join(names, ", ")+" "+constraint)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// compile-time assertion that Parser satisfies the port.
var _ domain.LanguageParser = (*Parser)(nil)
