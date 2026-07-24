package mcp

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
)

// toolHandler executes a tool and returns its textual result.
type toolHandler func(ctx context.Context, s *Server, args map[string]any) (string, error)

// toolHandlers dispatches tool names to their implementations.
var toolHandlers = map[string]toolHandler{
	"search_code":      handleSearchCode,
	"find_symbol":      handleFindSymbol,
	"find_references":  handleFindReferences,
	"find_callers":     handleFindCallers,
	"trace_function":   handleTraceFunction,
	"dependency_graph": handleDependencyGraph,
	"repository_summary": handleRepositorySummary,
	"context_export":   handleContextExport,
	"find_files":       handleFindFiles,
	"find_tests":       handleFindTests,
}

// toolDefinitions returns the MCP tool catalogue advertised by tools/list.
func toolDefinitions() []map[string]any {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	num := func(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
	obj := func(props map[string]any, required ...string) map[string]any {
		m := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			m["required"] = required
		}
		return m
	}
	def := func(name, desc string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "description": desc, "inputSchema": schema}
	}

	return []map[string]any{
		def("search_code", "Keyword/semantic/hybrid search over the indexed code. Returns ranked symbols and snippets.",
			obj(map[string]any{"query": str("search text"), "mode": str("keyword|semantic|hybrid"), "limit": num("max results")}, "query")),
		def("find_symbol", "Find the definition(s) of a function, type, interface, or variable by name.",
			obj(map[string]any{"name": str("symbol name"), "kind": str("optional symbol kind")}, "name")),
		def("find_references", "Find all places that reference a symbol by name.",
			obj(map[string]any{"name": str("symbol name")}, "name")),
		def("find_callers", "List the functions that call a given function.",
			obj(map[string]any{"function": str("function name")}, "function")),
		def("trace_function", "Show both the callers and callees of a function.",
			obj(map[string]any{"function": str("function name")}, "function")),
		def("dependency_graph", "Render a graph (call/import/inherit/contains) of the repository.",
			obj(map[string]any{"kind": str("call|import|inherit|contains|all"), "limit": num("max edges")})),
		def("repository_summary", "High-level statistics and structure of the indexed repository.",
			obj(map[string]any{})),
		def("context_export", "Assemble token-budgeted context for a query: the most relevant code, packed to fit.",
			obj(map[string]any{"query": str("intent/query"), "budget": num("token budget")}, "query")),
		def("find_files", "List indexed files, optionally filtered by a path glob.",
			obj(map[string]any{"glob": str("path glob, e.g. internal/**")})),
		def("find_tests", "List test files and test functions in the repository.",
			obj(map[string]any{})),
	}
}

// --- handlers --------------------------------------------------------------

func handleSearchCode(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	q := entity.SearchQuery{
		RepositoryID: repo.ID,
		Text:         getString(args, "query"),
		Mode:         entity.SearchMode(getStringOr(args, "mode", "hybrid")),
		Limit:        getInt(args, "limit", 15),
	}
	if q.Text == "" {
		return "", fmt.Errorf("query is required")
	}
	results, err := s.engine.Search(ctx, q)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d result(s) for %q:\n\n", len(results), q.Text)
	for i, r := range results {
		if r.Symbol != nil {
			fmt.Fprintf(&b, "%d. %s (%s)\n   %s:%d\n", i+1, r.Symbol.Qualified, r.Symbol.Kind,
				r.Symbol.FilePath, r.Symbol.NameRange.Start.Line+1)
		} else if r.Chunk != nil {
			fmt.Fprintf(&b, "%d. %s:%d\n", i+1, r.Chunk.FilePath, r.Chunk.Range.Start.Line+1)
		}
		if r.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", firstLine(r.Snippet))
		}
	}
	return b.String(), nil
}

func handleFindSymbol(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	name := getString(args, "name")
	if name == "" {
		return "", fmt.Errorf("name is required")
	}
	filter := repository.SymbolFilter{RepositoryID: repo.ID, NameExact: name, Limit: 25}
	if k := getString(args, "kind"); k != "" {
		filter.Kinds = []entity.SymbolKind{entity.SymbolKind(k)}
	}
	syms, err := s.engine.FindSymbols(ctx, filter)
	if err != nil {
		return "", err
	}
	if len(syms) == 0 {
		filter.NameExact, filter.NamePrefix = "", name
		if syms, err = s.engine.FindSymbols(ctx, filter); err != nil {
			return "", err
		}
	}
	if len(syms) == 0 {
		return fmt.Sprintf("No symbol named %q.", name), nil
	}
	var b strings.Builder
	for _, sym := range syms {
		fmt.Fprintf(&b, "%s (%s)\n  %s:%d\n", sym.Qualified, sym.Kind, sym.FilePath, sym.NameRange.Start.Line+1)
		if sym.Signature != "" {
			fmt.Fprintf(&b, "  %s\n", sym.Signature)
		}
		if sym.Doc != "" {
			fmt.Fprintf(&b, "  %s\n", firstLine(sym.Doc))
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func handleFindReferences(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	name := getString(args, "name")
	if name == "" {
		return "", fmt.Errorf("name is required")
	}
	refs, err := s.engine.References(ctx, repository.ReferenceFilter{RepositoryID: repo.ID})
	if err != nil {
		return "", err
	}
	suffix := "." + name
	var matched []entity.Reference
	for _, r := range refs {
		if r.ToName == name || strings.HasSuffix(r.ToName, suffix) {
			matched = append(matched, r)
		}
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].FilePath < matched[j].FilePath })
	var b strings.Builder
	fmt.Fprintf(&b, "%d reference(s) to %q:\n", len(matched), name)
	for _, r := range matched {
		fmt.Fprintf(&b, "  %s:%d  (%s)\n", r.FilePath, r.Range.Start.Line+1, r.Kind)
	}
	return b.String(), nil
}

func handleFindCallers(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	sym, err := s.findCallable(ctx, repo.ID, getString(args, "function"))
	if err != nil {
		return "", err
	}
	callers, err := s.engine.Callers(ctx, repo.ID, sym.ID)
	if err != nil {
		return "", err
	}
	return formatSymbolList(fmt.Sprintf("Callers of %s", sym.Qualified), callers), nil
}

func handleTraceFunction(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	sym, err := s.findCallable(ctx, repo.ID, getString(args, "function"))
	if err != nil {
		return "", err
	}
	callers, err := s.engine.Callers(ctx, repo.ID, sym.ID)
	if err != nil {
		return "", err
	}
	callees, err := s.engine.Callees(ctx, repo.ID, sym.ID)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\n  %s:%d\n\n%s\n%s", sym.Qualified, sym.FilePath, sym.NameRange.Start.Line+1,
		formatSymbolList("Callers", callers), formatSymbolList("Callees", callees)), nil
}

func handleDependencyGraph(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	var kinds []entity.EdgeKind
	switch getStringOr(args, "kind", "call") {
	case "call":
		kinds = []entity.EdgeKind{entity.EdgeCall}
	case "import":
		kinds = []entity.EdgeKind{entity.EdgeImport}
	case "inherit":
		kinds = []entity.EdgeKind{entity.EdgeInherit}
	case "contains":
		kinds = []entity.EdgeKind{entity.EdgeContains}
	}
	g, err := s.engine.Graph(ctx, repo.ID, kinds...)
	if err != nil {
		return "", err
	}
	syms, _ := s.engine.FindSymbols(ctx, repository.SymbolFilter{RepositoryID: repo.ID})
	label := map[string]string{}
	for _, sym := range syms {
		label[sym.ID] = sym.Qualified
	}
	labelOf := func(id string) string {
		if l, ok := label[id]; ok {
			return l
		}
		return id
	}
	limit := getInt(args, "limit", 100)

	var b strings.Builder
	b.WriteString("graph LR\n")
	count := 0
	froms := make([]string, 0, len(g.Out))
	for f := range g.Out {
		froms = append(froms, f)
	}
	sort.Strings(froms)
	for _, f := range froms {
		for _, e := range g.Out[f] {
			if count >= limit {
				return b.String(), nil
			}
			fmt.Fprintf(&b, "  %q --> %q\n", labelOf(e.FromID), labelOf(e.ToID))
			count++
		}
	}
	return b.String(), nil
}

func handleRepositorySummary(ctx context.Context, s *Server, _ map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	st := repo.Stats
	var b strings.Builder
	fmt.Fprintf(&b, "Repository: %s\nRoot: %s\n", repo.Name, repo.Root)
	if repo.Branch != "" {
		fmt.Fprintf(&b, "Branch: %s\n", repo.Branch)
	}
	fmt.Fprintf(&b, "Files: %d (%d indexed)\nLines: %d\nSymbols: %d\nReferences: %d\nEdges: %d\n",
		st.Files, st.IndexedFiles, st.Lines, st.Symbols, st.References, st.Edges)
	if len(st.FilesByLanguage) > 0 {
		b.WriteString("Languages: ")
		first := true
		for lang, n := range st.FilesByLanguage {
			if lang == "" {
				continue
			}
			if !first {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s (%d)", lang, n)
			first = false
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func handleContextExport(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	query := getString(args, "query")
	if query == "" {
		return "", fmt.Errorf("query is required")
	}
	budget := getInt(args, "budget", 6000)

	results, err := s.engine.Search(ctx, entity.SearchQuery{
		RepositoryID: repo.ID, Text: query, Mode: entity.SearchHybrid, Limit: 50,
	})
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Context for: %s\n\n", query)
	used := 0
	for _, r := range results {
		if r.Chunk == nil {
			continue
		}
		if used+r.Chunk.Tokens > budget {
			continue
		}
		lang := string(r.Chunk.Language)
		fmt.Fprintf(&b, "## %s:%d\n```%s\n%s\n```\n\n", r.Chunk.FilePath, r.Chunk.Range.Start.Line+1, lang, r.Chunk.Content)
		used += r.Chunk.Tokens
	}
	fmt.Fprintf(&b, "_~%d tokens_\n", used)
	return b.String(), nil
}

func handleFindFiles(ctx context.Context, s *Server, args map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	files, err := s.engine.Store().ListFiles(ctx, repo.ID)
	if err != nil {
		return "", err
	}
	glob := getString(args, "glob")
	var b strings.Builder
	n := 0
	for _, f := range files {
		if glob != "" {
			ok1, _ := path.Match(glob, f.Path)
			ok2, _ := path.Match(glob, path.Base(f.Path))
			if !ok1 && !ok2 {
				continue
			}
		}
		fmt.Fprintf(&b, "%s\n", f.Path)
		n++
	}
	if n == 0 {
		return "No matching files.", nil
	}
	return b.String(), nil
}

func handleFindTests(ctx context.Context, s *Server, _ map[string]any) (string, error) {
	repo, err := s.resolveRepo(ctx)
	if err != nil {
		return "", err
	}
	syms, err := s.engine.FindSymbols(ctx, repository.SymbolFilter{RepositoryID: repo.ID})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Test functions:\n")
	n := 0
	for _, sym := range syms {
		if !sym.Kind.IsCallable() {
			continue
		}
		if isTestName(sym.Name) || strings.HasSuffix(sym.FilePath, "_test.go") {
			fmt.Fprintf(&b, "  %s  %s:%d\n", sym.Name, sym.FilePath, sym.NameRange.Start.Line+1)
			n++
		}
	}
	if n == 0 {
		return "No tests found.", nil
	}
	return b.String(), nil
}

// --- helpers ---------------------------------------------------------------

func (s *Server) findCallable(ctx context.Context, repoID, name string) (*entity.Symbol, error) {
	if name == "" {
		return nil, fmt.Errorf("function name is required")
	}
	syms, err := s.engine.FindSymbols(ctx, repository.SymbolFilter{RepositoryID: repoID, NameExact: name})
	if err != nil {
		return nil, err
	}
	for i := range syms {
		if syms[i].Kind.IsCallable() {
			return &syms[i], nil
		}
	}
	if len(syms) > 0 {
		return &syms[0], nil
	}
	return nil, fmt.Errorf("no function named %q", name)
}

func formatSymbolList(title string, syms []entity.Symbol) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%d):\n", title, len(syms))
	if len(syms) == 0 {
		b.WriteString("  (none)\n")
		return b.String()
	}
	sort.Slice(syms, func(i, j int) bool { return syms[i].Qualified < syms[j].Qualified })
	for _, sym := range syms {
		fmt.Fprintf(&b, "  %s  %s:%d\n", sym.Qualified, sym.FilePath, sym.NameRange.Start.Line+1)
	}
	return b.String()
}

func isTestName(name string) bool {
	return strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Benchmark") ||
		strings.HasPrefix(name, "Example") || strings.HasPrefix(name, "Fuzz")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

func getString(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func getStringOr(args map[string]any, key, def string) string {
	if v := getString(args, key); v != "" {
		return v
	}
	return def
}

func getInt(args map[string]any, key string, def int) int {
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	default:
		return def
	}
}
