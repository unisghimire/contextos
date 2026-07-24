# Extending ContextOS with Plugins

ContextOS ships with a dependency-free core and full support for the **Go**
language today. Everything beyond that — additional languages, embedding
providers, and export formats — is added through the **plugin system**. This
document explains the plugin model and walks through implementing a new
`LanguageParser` end to end.

The plugin system is what makes the roadmap languages (Rust, Python, TS/JS,
Java, C#, C++, PHP, Kotlin, Swift, Ruby) additive: each one is a
`LanguageParser` registered through the `Registry`, with no changes to the
indexer, search, graph, or domain layers.

---

## The plugin model

A plugin is a small object that **registers capabilities** with the core. It
implements the `domain.Plugin` interface:

```go
type Plugin interface {
    Name() string
    Version() string
    Register(reg Registry) error
}
```

During `Register`, the plugin adds its capabilities to the `Registry`:

```go
type Registry interface {
    RegisterParser(LanguageParser)
    RegisterEmbedder(Embedder)
    RegisterExporter(Exporter)
    RegisterDocGenerator(DocGenerator)
}
```

Plugins are compiled **into** the binary and wired up at composition time —
there is no dynamic loading of arbitrary code from disk or the network. This
keeps the security model tight (see [`SECURITY.md`](../SECURITY.md)): the set of
active extensions is always known at build time.

The four registration methods correspond to the four extension points:

| Register method        | Port implemented   | Purpose                                    |
| ---------------------- | ------------------ | ------------------------------------------ |
| `RegisterParser`       | `LanguageParser`   | Add support for a new source language.     |
| `RegisterEmbedder`     | `Embedder`         | Provide vector embeddings for semantic search. |
| `RegisterExporter`     | `Exporter`         | Serialize the index to an external format. |
| `RegisterDocGenerator` | `DocGenerator`     | Generate documentation from symbols.       |

---

## The `LanguageParser` port

Adding a language means implementing one interface:

```go
type LanguageParser interface {
    Language() entity.Language
    Parse(ctx context.Context, req ParseRequest) (*ParseResult, error)
}

type ParseRequest struct {
    RepositoryID string
    FilePath     string
    Source       []byte
}

type ParseResult struct {
    Symbols    []entity.Symbol
    References []entity.Reference
}
```

The contract is deliberately narrow and pure:

- `Language()` returns the `entity.Language` this parser handles.
- `Parse` receives the raw source bytes for **one file** and returns the
  `Symbol`s it declares and the `Reference`s it makes. It must be
  **side-effect-free** — no file I/O, no globals — because the indexer runs many
  parsers concurrently in a bounded worker pool.
- Honor `ctx` cancellation for large or pathological inputs.
- Never execute the source; only analyze it.

---

## Language detection

ContextOS routes a file to a parser by **file extension**. A plugin declares
which extensions map to its `Language` using `entity.RegisterExtension`, so the
indexer's language-detection stage can pick the right parser during scanning:

```go
func init() {
    // Map extensions to the language this plugin handles.
    entity.RegisterExtension(".rs", entity.LanguageRust)
}
```

Any file whose extension is not registered is skipped during indexing.

---

## Complete example: a Rust language plugin

Below is a realistic sketch of a language plugin. It implements
`LanguageParser`, emits `entity.Symbol` and `entity.Reference` values, and a
`domain.Plugin` registers it through the `Registry`. (Parsing internals are
elided — plug in your favorite Rust parsing strategy behind the
`extractSymbols`/`extractReferences` helpers.)

```go
package rust

import (
    "context"

    "github.com/unisghimire/contextos/internal/domain"
    "github.com/unisghimire/contextos/internal/domain/entity"
)

// register the .rs extension so the indexer can detect Rust files.
func init() {
    entity.RegisterExtension(".rs", entity.LanguageRust)
}

// Parser implements domain.LanguageParser for the Rust language.
type Parser struct{}

func (p *Parser) Language() entity.Language { return entity.LanguageRust }

func (p *Parser) Parse(ctx context.Context, req domain.ParseRequest) (*domain.ParseResult, error) {
    if err := ctx.Err(); err != nil {
        return nil, err
    }

    // Turn the raw bytes into an AST or token stream, then extract the
    // declared symbols and the references they make. These helpers are where
    // your language-specific logic lives.
    symbols := extractSymbols(req.RepositoryID, req.FilePath, req.Source)
    refs := extractReferences(req.RepositoryID, req.FilePath, req.Source, symbols)

    return &domain.ParseResult{
        Symbols:    symbols,
        References: refs,
    }, nil
}

// extractSymbols produces the entities this file declares. Each Symbol carries
// its name, kind, signature, and location so the CLI, MCP server, and SDK can
// navigate straight to the source.
func extractSymbols(repoID, path string, src []byte) []entity.Symbol {
    return []entity.Symbol{
        {
            RepositoryID: repoID,
            FilePath:     path,
            Name:         "handle_request",
            Kind:         entity.SymbolKindFunction,
            Signature:    "fn handle_request(req: Request) -> Response",
            // Line/Column populated from the parser's position info.
        },
        // ...structs, enums, traits, impls, consts, modules...
    }
}

// extractReferences links use sites back to the symbols they refer to. These
// become the call/import edges in the graph.
func extractReferences(repoID, path string, src []byte, syms []entity.Symbol) []entity.Reference {
    return []entity.Reference{
        {
            RepositoryID: repoID,
            FilePath:     path,
            Name:         "parse_body",
            Kind:         entity.ReferenceKindCall,
            // Line/Column of the call site.
        },
        // ...type uses, imports (use ...), macro invocations...
    }
}

// Plugin bundles the Rust parser as an installable capability.
type Plugin struct{}

func (Plugin) Name() string    { return "contextos-rust" }
func (Plugin) Version() string { return "0.1.0" }

func (Plugin) Register(reg domain.Registry) error {
    reg.RegisterParser(&Parser{})
    return nil
}
```

To activate the plugin, register it where the application wires its capabilities
(for example, behind a build tag as described below):

```go
_ = rust.Plugin{}.Register(registry)
```

Once registered, `.rs` files are detected, parsed, indexed, searchable,
traceable, and graphed — with no other changes to ContextOS.

---

## Other extension points

The same `Plugin`/`Registry` mechanism drives the remaining ports. Brief
signatures:

### Embedders — semantic search

```go
type Embedder interface {
    Embed(ctx context.Context, chunks []entity.Chunk) ([]entity.Vector, error)
}
```

Register with `reg.RegisterEmbedder(...)`. When an embedder is present, the
indexer embeds chunks and the search engine can run semantic and hybrid
queries. Embedders are the *only* extension point that may perform network I/O
(for remote embedding APIs); they are always opt-in and never enabled by
default.

### Exporters — serialize the index

```go
type Exporter interface {
    Export(ctx context.Context, req ExportRequest) error
}
```

Register with `reg.RegisterExporter(...)` to feed the roadmap `contextos export`
command with new output formats.

### Doc generators

```go
type DocGenerator interface {
    Generate(ctx context.Context, req DocRequest) (*DocResult, error)
}
```

Register with `reg.RegisterDocGenerator(...)` to produce documentation from the
indexed symbol set.

---

## Tree-sitter backends (opt-in build tag)

Some languages are best parsed with [tree-sitter](https://tree-sitter.github.io/).
ContextOS supports tree-sitter-backed parsers as an **opt-in build-tag path** so
that they never contaminate the default build:

- The **default build stays pure Go** with `CGO_ENABLED=0` and zero third-party
  dependencies — a single static binary.
- Tree-sitter backends live behind a build tag (for example
  `go build -tags treesitter`) and are only compiled in when you ask for them.
  They may pull in CGo and grammar dependencies, which is exactly why they are
  segregated from the core.

This lets ContextOS offer a batteries-included static binary by default while
still allowing power users to opt into richer, tree-sitter-based language
coverage.

---

## See also

- Architecture and the port/adapter model: [`docs/ARCHITECTURE.md`](./ARCHITECTURE.md)
- Security model for plugins: [`SECURITY.md`](../SECURITY.md)
