# Changelog

All notable changes to **ContextOS** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Until the first `1.0.0` release, minor version bumps in the `0.x` series may
include breaking changes. Once `1.0.0` ships, the public API surface (the
`pkg/sdk` package, the CLI command contract, and the on-disk index format) will
follow SemVer guarantees.

## [Unreleased]

The initial engine. ContextOS indexes a repository once and exposes symbols,
references, call/import graphs, and search through a CLI, an MCP server, and a
Go SDK — all with **zero third-party dependencies**.

### Added

- **Clean-architecture domain model.** A hexagonal core in `internal/domain`
  with entities (`Symbol`, `File`, `Repository`, `Reference`, `Edge`/`Graph`,
  `Chunk`, `SearchQuery`/`SearchResult`) and port interfaces (`LanguageParser`,
  `repository.Store`, `Embedder`, `SearchEngine`, `Indexer`, `Exporter`,
  `Analyzer`, `GraphBuilder`, `DocGenerator`, `Plugin`/`Registry`).
  Dependencies point strictly inward; adapters implement the ports.
- **Standard-library Go parser** (`internal/parser/golang`) built on `go/ast`
  and `go/parser`. Full Go language support with no code execution of the
  indexed repository.
- **In-memory store** (`internal/storage/memstore`): a pure-Go store with gob
  snapshot persistence to `.contextos/`, implementing the `repository.Store`
  port so alternative backends (SQLite, DuckDB) can be dropped in later.
- **Incremental indexer** (`internal/indexer`): scan → ignore rules → language
  detection → content hashing for incremental diff → parallel parsing →
  transactional persist → chunking → graph edge building → stats.
- **Keyword search** (`internal/search`) over indexed symbols and chunks, with
  semantic and hybrid search reserved for the optional-embeddings roadmap.
- **Call/import graph** (`internal/graph`): builds directed edges for calls and
  imports and supports traversal for the `trace` and `graph` commands.
- **Command-line interface** (`cmd/contextos`) with `init`, `index`, `search`,
  `symbol`, `trace`, `graph`, `stats`, `doctor`, `serve --mcp`, and `version`.
- **MCP server** (`internal/server/mcp`) exposing the index to AI coding
  assistants over the Model Context Protocol via `contextos serve --mcp`.
- **Go SDK** (`pkg/sdk`) for embedding ContextOS directly into Go applications.
- **JSON configuration** at `.contextos/config.json`.
- **Zero third-party dependencies.** The core is pure Go standard library,
  builds with `CGO_ENABLED=0`, and produces a single static binary on any
  platform.

[Unreleased]: https://github.com/unisghimire/contextos/commits/main
