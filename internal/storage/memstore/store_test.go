package memstore

import (
	"context"
	"errors"
	"testing"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open("") // in-memory, no persistence
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func seedSymbol(name string) entity.Symbol {
	s := entity.Symbol{
		Name: name, Qualified: "pkg." + name, Kind: entity.KindFunction,
		Language: entity.LangGo, FilePath: "pkg/file.go",
		FileID: entity.ComputeFileID("repo", "pkg/file.go"), Visibility: entity.VisibilityPublic,
	}
	s.EnsureID()
	return s
}

func TestStore_RepositoryRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	repo := &entity.Repository{Name: "demo", Root: "/tmp/demo"}
	repo.EnsureID()
	if err := s.UpsertRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetRepository(ctx, repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "demo" {
		t.Errorf("name = %q", got.Name)
	}
	byRoot, err := s.GetRepositoryByRoot(ctx, "/tmp/demo")
	if err != nil || byRoot.ID != repo.ID {
		t.Errorf("GetRepositoryByRoot failed: %v", err)
	}
	if _, err := s.GetRepository(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestStore_SymbolQueryAndCascade(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	file := &entity.File{RepositoryID: "repo", Path: "pkg/file.go", Language: entity.LangGo}
	file.EnsureID()
	if err := s.UpsertFile(ctx, file); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertSymbols(ctx, []entity.Symbol{seedSymbol("Add"), seedSymbol("Sub")}); err != nil {
		t.Fatal(err)
	}

	syms, err := s.QuerySymbols(ctx, repository.SymbolFilter{RepositoryID: "repo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(syms) != 2 {
		t.Fatalf("expected 2 symbols, got %d", len(syms))
	}

	prefixed, err := s.QuerySymbols(ctx, repository.SymbolFilter{RepositoryID: "repo", NamePrefix: "Ad"})
	if err != nil {
		t.Fatal(err)
	}
	if len(prefixed) != 1 || prefixed[0].Name != "Add" {
		t.Errorf("prefix query = %v", prefixed)
	}

	// Deleting the file must cascade to its symbols.
	if err := s.DeleteFile(ctx, file.ID); err != nil {
		t.Fatal(err)
	}
	syms, _ = s.QuerySymbols(ctx, repository.SymbolFilter{RepositoryID: "repo"})
	if len(syms) != 0 {
		t.Errorf("expected symbols to cascade on file delete, got %d", len(syms))
	}
}

func TestStore_TxRollback(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	sentinel := errors.New("boom")
	err := s.Tx(ctx, func(ctx context.Context, st repository.Store) error {
		if err := st.InsertSymbols(ctx, []entity.Symbol{seedSymbol("Ghost")}); err != nil {
			return err
		}
		return sentinel // trigger rollback
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}

	syms, _ := s.QuerySymbols(ctx, repository.SymbolFilter{})
	if len(syms) != 0 {
		t.Errorf("rollback failed: %d symbols leaked", len(syms))
	}
}

func TestStore_TxCommit(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	err := s.Tx(ctx, func(ctx context.Context, st repository.Store) error {
		return st.InsertSymbols(ctx, []entity.Symbol{seedSymbol("Keep")})
	})
	if err != nil {
		t.Fatal(err)
	}
	syms, _ := s.QuerySymbols(ctx, repository.SymbolFilter{})
	if len(syms) != 1 {
		t.Errorf("commit failed: expected 1 symbol, got %d", len(syms))
	}
}

func TestStore_LexicalSearch(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	file := &entity.File{RepositoryID: "repo", Path: "pkg/file.go"}
	file.EnsureID()
	_ = s.UpsertFile(ctx, file)
	_ = s.InsertSymbols(ctx, []entity.Symbol{seedSymbol("Calculate"), seedSymbol("Helper")})

	res, err := s.SearchSymbols(ctx, "repo", "calc", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) == 0 || res[0].Symbol == nil || res[0].Symbol.Name != "Calculate" {
		t.Errorf("expected Calculate ranked first, got %v", res)
	}
}
