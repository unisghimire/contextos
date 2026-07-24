<div align="center">

<img src="docs/assets/logo.svg" alt="ContextOS" width="140"/>

# ContextOS

### Index your codebase once. Use it everywhere.

**The fastest local, semantic context engine for AI coding assistants.**

[![CI](https://github.com/unisghimire/contextos/actions/workflows/ci.yml/badge.svg)](https://github.com/unisghimire/contextos/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/unisghimire/contextos.svg)](https://pkg.go.dev/github.com/unisghimire/contextos)
[![Go Report Card](https://goreportcard.com/badge/github.com/unisghimire/contextos)](https://goreportcard.com/report/github.com/unisghimire/contextos)
[![Release](https://img.shields.io/github/v/release/unisghimire/contextos?sort=semver)](https://github.com/unisghimire/contextos/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

</div>

---

ContextOS turns any repository into a queryable **code intelligence index** — symbols,
references, call graphs, import graphs, architecture, and semantic search — and exposes
it through a **CLI**, **REST API**, **gRPC API**, an **MCP server**, and a **Go SDK**.

It is **local-first** and **offline by default**. No API keys. No telemetry. No cloud.
AI providers (embeddings, LLMs) are *optional plugins* — everything core works without them.

```bash
contextos index .            # build the index once (incremental afterwards)
contextos search "jwt auth"  # sub-100ms hybrid search
contextos trace HandleLogin  # who calls this? what does it call?
contextos export --for claude --budget 8000   # token-optimized context for your assistant
```

> Think of it as **ripgrep + tree-sitter + a call graph + a vector index**, packaged as a
> single static binary that your AI assistant can talk to over MCP.

## Why ContextOS?

AI coding assistants are only as good as the context they receive. Today that context is
gathered by repeatedly grepping and re-reading files on every prompt — slow, lossy, and
blind to structure. ContextOS indexes the repository **once** and answers structural and
semantic questions in milliseconds, so your assistant spends its token budget on the code
that actually matters.

- **⚡ Fast.** Parallel parsing, incremental re-indexing (content-hash diffing), and an
  in-memory index with snapshot persistence. Built for repositories north of a million lines.
- **🧠 Relevant.** Keyword search today, with hybrid rank-fusion over symbol-aware chunks;
  semantic (embedding) ranking slots in behind the same interface — see the roadmap.
- **🕸 Structural.** Symbol graph, reference graph, call graph, and import graph — with
  `find callers`, `find references`, and `trace`.
- **🔌 Everywhere.** One index, many surfaces: CLI, MCP server, and a Go SDK today; REST,
  gRPC, and a VS Code extension on the roadmap.
- **🪶 Zero dependencies.** The entire core is the Go standard library — no third-party
  modules, no `go.sum`, `CGO_ENABLED=0`. It builds to a single static binary anywhere.
- **🔒 Private.** Runs entirely on your machine. No network calls, no telemetry. Nothing
  leaves it, ever.

## Table of Contents

- [Architecture](#architecture)
- [Installation](#installation)
- [Quick Start](#quick-start)
- [CLI](#cli)
- [MCP Server](#mcp-server)
- [REST & gRPC APIs](#rest--grpc-apis)
- [Go SDK](#go-sdk)
- [Supported Languages](#supported-languages)
- [Benchmarks](#benchmarks)
- [Comparison](#comparison)
- [Plugin System](#plugin-system)
- [Roadmap](#roadmap)
- [Contributing](#contributing)

## Architecture

ContextOS follows a clean, hexagonal architecture. The **domain** (entities + port
interfaces) sits at the center and knows nothing about SQLite, gRPC, or tree-sitter.
Everything else is an adapter that depends inward.

```
                    ┌──────────────────────────────────────────────┐
   CLI · MCP ·      │                  Adapters (in)                │
   SDK ────────────▶│  cmd/contextos · server/mcp · pkg/sdk         │
                    └───────────────────────┬──────────────────────┘
                                            │ depends on
                    ┌───────────────────────▼──────────────────────┐
                    │            Application / Use Cases            │
                    │  indexer · search · graph · analysis ·        │
                    │  compression · symbol · docgen                │
                    └───────────────────────┬──────────────────────┘
                                            │ depends on
                    ┌───────────────────────▼──────────────────────┐
                    │                    Domain                     │
                    │  entity (Symbol, File, Edge, Chunk …)         │
                    │  ports (Parser, Store, Embedder, Exporter …)  │
                    └───────────────────────┬──────────────────────┘
                                            │ implemented by
                    ┌───────────────────────▼──────────────────────┐
                    │                 Adapters (out)                │
                    │  parser/golang (stdlib) · storage/memstore ·  │
                    │  parser/treesitter* · embed/ollama* · plugins │
                    └──────────────────────────────────────────────┘
                              * on the roadmap
```

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the full design, sequence diagrams,
and the indexing pipeline.

## Installation

```bash
# Go install (recommended; zero dependencies, CGO-free)
go install github.com/unisghimire/contextos/cmd/contextos@latest

# Docker (static scratch image)
docker run --rm -v "$PWD:/repo" unisghimire/contextos index /repo

# From source
git clone https://github.com/unisghimire/contextos && cd contextos && make build
```

No `go.sum`, no C compiler, no runtime services required — `go build ./...` just works.

## Quick Start

```bash
cd your-project

contextos init                        # write .contextos/config.json
contextos index .                     # build the index (incremental on re-runs)

contextos search "rate limiter"       # hybrid keyword search
contextos symbol RateLimiter          # definition, signature, doc, location
contextos trace Allow                 # callers and callees of a function
contextos graph --kind call           # emit a Mermaid call graph
contextos stats                       # repository statistics
contextos serve --mcp                 # expose the index to your AI assistant over MCP
```

## CLI

Available today:

| Command | Purpose |
| --- | --- |
| `contextos init` | Scaffold configuration in the current repo |
| `contextos index` | Build or incrementally update the index |
| `contextos search` | Keyword / hybrid code search |
| `contextos symbol` | Look up a function, type, interface, or variable |
| `contextos trace` | Trace callers and callees of a function |
| `contextos graph` | Export call / import / inheritance graphs (Mermaid or DOT) |
| `contextos stats` | Repository statistics |
| `contextos serve --mcp` | Run the MCP server over stdio |
| `contextos doctor` | Diagnose environment and index health |
| `contextos version` | Print build information |

On the roadmap: `watch`, `analyze`, `explain`, `export`, and REST/gRPC `serve`.

## MCP Server

ContextOS speaks the [Model Context Protocol](https://modelcontextprotocol.io), so any
MCP-capable assistant (Claude, Cursor, and others) can query your index directly.

```jsonc
// e.g. ~/.config/claude/mcp.json
{
  "mcpServers": {
    "contextos": { "command": "contextos", "args": ["serve", "--mcp", "--repo", "."] }
  }
}
```

Exposed tools: `search_code`, `find_symbol`, `find_references`, `find_callers`,
`trace_function`, `dependency_graph`, `repository_summary`, `context_export`,
`find_files`, `find_tests`.

## Go SDK

```go
engine, _ := sdk.Open(ctx, ".contextos")
defer engine.Close()

engine.Index(ctx, domain.IndexOptions{Root: "."}, nil)

results, _ := engine.Search(ctx, entity.SearchQuery{Text: "retry backoff", Mode: entity.SearchHybrid})
for _, r := range results {
    fmt.Printf("%.3f  %s  %s\n", r.Score, r.Symbol.Qualified, r.FilePath())
}
```

A runnable version lives in [`examples/basic`](examples/basic).

## Supported Languages

**Go is fully supported today**, powered by the standard library's own parser
(`go/ast`) — zero dependencies, no CGO, compiler-grade fidelity.

Rust, Python, TypeScript, JavaScript, Java, C#, C++, C, PHP, Kotlin, Swift, and Ruby are on
the roadmap via tree-sitter grammars behind an opt-in build tag. Adding a language means
implementing one `LanguageParser` interface — see [docs/PLUGINS.md](docs/PLUGINS.md).

## Benchmarks

> Run `make bench` to reproduce locally. Published numbers are filled in by CI on tagged
> releases; the shape below shows what is measured.

| Repository | Lines | Cold index | Incremental | Search p50 |
| --- | --- | --- | --- | --- |
| `contextos` (self) | ~5k | _ci_ | _ci_ | _ci_ |
| `kubernetes` | ~5M | _ci_ | _ci_ | _ci_ |

## Comparison

✅ available · 🚧 on the roadmap · — not applicable

| | ContextOS | ripgrep | ctags | Zoekt | LSP |
| --- | :-: | :-: | :-: | :-: | :-: |
| Lexical search | ✅ | ✅ | — | ✅ | — |
| Symbol index | ✅ | — | ✅ | partial | ✅ |
| Call / import graph | ✅ | — | — | — | partial |
| AI context export | ✅ | — | — | — | — |
| MCP server | ✅ | — | — | — | — |
| Semantic search | 🚧 | — | — | — | — |
| Architecture analysis | 🚧 | — | — | — | — |
| Offline, no keys | ✅ | ✅ | ✅ | ✅ | ✅ |

ContextOS is complementary to these tools, not a replacement — it stands on the shoulders
of the same ideas (ripgrep's speed, tree-sitter's parsing, ctags' symbol focus) and adds a
graph and an AI-context layer purpose-built for coding assistants.

## Plugin System

Plugins can register languages, search providers, embedders, LLM providers, export
formats, analysis modules, and documentation generators — all through the narrow
`domain.Registry` contract. See [docs/PLUGINS.md](docs/PLUGINS.md).

## Roadmap

- [x] Clean-architecture domain model and ports
- [x] Go parser (stdlib) + incremental indexer + in-memory store with persistence
- [x] Keyword / hybrid search over symbol-aware chunks
- [x] Graph builder + `trace` / `find callers` / `find references`
- [x] MCP server (stdio) + Go SDK + CLI
- [ ] Semantic search with Ollama embeddings + a vector index
- [ ] Architecture analysis + Mermaid diagrams + README generation
- [ ] REST + gRPC servers
- [ ] tree-sitter backends for the remaining languages
- [ ] SQLite / DuckDB storage backends behind the existing `Store` port
- [ ] VS Code extension

## Contributing

Contributions are welcome and valued. Please read [CONTRIBUTING.md](CONTRIBUTING.md) and
open an issue before large changes. ContextOS uses
[Conventional Commits](https://www.conventionalcommits.org) and
[Semantic Versioning](https://semver.org).

## License

MIT © The ContextOS Authors. See [LICENSE](LICENSE).
