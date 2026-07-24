// Command basic demonstrates embedding ContextOS through the Go SDK: it indexes
// the current directory and runs a search, all in-process with zero external
// services.
//
// Usage:
//
//	go run ./examples/basic "your query"
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/pkg/sdk"
)

func main() {
	ctx := context.Background()

	root, err := filepath.Abs(".")
	if err != nil {
		log.Fatal(err)
	}

	// Open an index stored under ./.contextos (created on first use).
	engine, err := sdk.Open(ctx, filepath.Join(root, ".contextos"))
	if err != nil {
		log.Fatalf("open engine: %v", err)
	}
	defer engine.Close()

	// Build (or incrementally update) the index.
	res, err := engine.Index(ctx, domain.IndexOptions{Root: root}, nil)
	if err != nil {
		log.Fatalf("index: %v", err)
	}
	fmt.Printf("Indexed %s: %d files, %d symbols, %d edges\n\n",
		res.Repository.Name, res.Repository.Stats.Files,
		res.Repository.Stats.Symbols, res.Repository.Stats.Edges)

	query := "index"
	if len(os.Args) > 1 {
		query = strings.Join(os.Args[1:], " ")
	}

	results, err := engine.Search(ctx, entity.SearchQuery{
		RepositoryID: res.Repository.ID,
		Text:         query,
		Mode:         entity.SearchHybrid,
		Limit:        10,
	})
	if err != nil {
		log.Fatalf("search: %v", err)
	}

	fmt.Printf("Top results for %q:\n", query)
	for i, r := range results {
		if r.Symbol == nil {
			continue
		}
		fmt.Printf("%2d. %-40s %s:%d\n", i+1, r.Symbol.Qualified,
			r.Symbol.FilePath, r.Symbol.NameRange.Start.Line+1)
	}
}
