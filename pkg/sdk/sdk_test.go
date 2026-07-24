package sdk_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
	"github.com/unisghimire/contextos/pkg/sdk"
)

const calcSrc = `package calc

// Add returns the sum of a and b.
func Add(a, b int) int { return a + b }

// Double returns x doubled, implemented in terms of Add.
func Double(x int) int { return Add(x, x) }
`

// writeRepo creates a temporary repository containing a single Go file and
// returns its root.
func writeRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "calc.go"), []byte(calcSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestEngine_IndexSearchTrace(t *testing.T) {
	ctx := context.Background()
	root := writeRepo(t)

	e, err := sdk.Open(ctx, filepath.Join(root, ".contextos"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()

	res, err := e.Index(ctx, domain.IndexOptions{Root: root}, nil)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	if res.Added == 0 {
		t.Fatalf("expected at least one added file, got %+v", res)
	}
	repo := res.Repository
	if repo.Stats.Symbols < 2 {
		t.Fatalf("expected >= 2 symbols, got %d", repo.Stats.Symbols)
	}

	// Search should surface the Add function.
	results, err := e.Search(ctx, entity.SearchQuery{RepositoryID: repo.ID, Text: "Add"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !containsSymbolNamed(results, "Add") {
		t.Errorf("search for Add returned no Add symbol; got %d results", len(results))
	}

	// Symbol lookup should find Add exactly.
	syms, err := e.FindSymbols(ctx, repository.SymbolFilter{RepositoryID: repo.ID, NameExact: "Add"})
	if err != nil {
		t.Fatalf("find symbols: %v", err)
	}
	if len(syms) != 1 {
		t.Fatalf("expected exactly one Add symbol, got %d", len(syms))
	}
	addID := syms[0].ID

	// The call graph should record that Double calls Add.
	callers, err := e.Callers(ctx, repo.ID, addID)
	if err != nil {
		t.Fatalf("callers: %v", err)
	}
	if !symbolListHas(callers, "Double") {
		t.Errorf("expected Double among callers of Add, got %v", names(callers))
	}
}

func TestEngine_Incremental(t *testing.T) {
	ctx := context.Background()
	root := writeRepo(t)
	e, err := sdk.Open(ctx, filepath.Join(root, ".contextos"))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	if _, err := e.Index(ctx, domain.IndexOptions{Root: root}, nil); err != nil {
		t.Fatal(err)
	}
	// A second index with no changes must re-parse nothing.
	res, err := e.Index(ctx, domain.IndexOptions{Root: root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 0 || res.Changed != 0 {
		t.Errorf("incremental re-index changed files: %+v", res)
	}
	if res.Unchanged == 0 {
		t.Errorf("expected unchanged files on re-index, got %+v", res)
	}
}

func TestEngine_Persistence(t *testing.T) {
	ctx := context.Background()
	root := writeRepo(t)
	dir := filepath.Join(root, ".contextos")

	e1, err := sdk.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e1.Index(ctx, domain.IndexOptions{Root: root}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e1.Close(); err != nil { // flush snapshot
		t.Fatal(err)
	}

	// A fresh engine over the same directory must load the persisted index.
	e2, err := sdk.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer e2.Close()
	repos, err := e2.Repositories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 {
		t.Fatalf("expected 1 persisted repository, got %d", len(repos))
	}
	results, err := e2.Search(ctx, entity.SearchQuery{RepositoryID: repos[0].ID, Text: "Double"})
	if err != nil {
		t.Fatal(err)
	}
	if !containsSymbolNamed(results, "Double") {
		t.Error("persisted index did not return Double on search")
	}
}

// --- helpers ---------------------------------------------------------------

func containsSymbolNamed(results []entity.SearchResult, name string) bool {
	for _, r := range results {
		if r.Symbol != nil && r.Symbol.Name == name {
			return true
		}
	}
	return false
}

func symbolListHas(syms []entity.Symbol, name string) bool {
	for _, s := range syms {
		if s.Name == name {
			return true
		}
	}
	return false
}

func names(syms []entity.Symbol) []string {
	out := make([]string, len(syms))
	for i, s := range syms {
		out[i] = s.Qualified
	}
	return out
}
