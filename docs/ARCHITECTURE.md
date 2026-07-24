# ContextOS Architecture

> Index your codebase once. Use it everywhere.

This document describes the internal architecture of ContextOS: its design
goals, the hexagonal layering that keeps the core independent of I/O concerns,
the domain model, the ports and their adapters, and the two hot paths —
**indexing** and **search**. It is written for engineers who want to extend,
embed, or contribute to the project.

---

## Design goals

ContextOS is a **local-first, offline semantic code-intelligence engine** for AI
coding assistants. Its architecture is shaped by a small set of hard
constraints:

1. **Zero third-party dependencies in the core.** The engine is built entirely
   on the Go standard library. It compiles with `CGO_ENABLED=0` to a single
   static binary that runs on any platform with no runtime, no shared
   libraries, and no install step. Tree-sitter language backends and embedding
   providers are *optional*, opt-in, and gated behind build tags — never
   required.
2. **Local-first and private.** Everything runs on your machine. The core makes
   no network calls and collects no telemetry. Indexed data lives in the
   repository's `.contextos/` directory and nowhere else.
3. **Index once, use everywhere.** A single index feeds three consumers: the
   CLI, the MCP server (for AI assistants), and the Go SDK. They share one
   domain model, so behavior is consistent regardless of entry point.
4. **Incremental by default.** Re-indexing a repository after a small change
   should touch only the files that changed. This drives the content-addressed
   identity scheme described below.
5. **Replaceable infrastructure.** Storage, parsers, embedders, and exporters
   are all behind ports. The default in-memory store can be swapped for SQLite
   or DuckDB without touching the domain or the indexer.
6. **Safe on untrusted code.** ContextOS *parses* but never *executes* the
   repositories it indexes. See [`SECURITY.md`](../SECURITY.md) for the full
   threat model.

---

## Hexagonal layering

ContextOS follows a clean / hexagonal (ports-and-adapters) architecture.
Dependencies point strictly **inward**: the domain knows nothing about the
outside world, application services depend only on domain ports, and adapters —
the parts that touch files, memory, the network, or the terminal — depend on the
inner layers and implement their interfaces.

```mermaid
graph TB
    subgraph Adapters["Adapters (outer ring)"]
        CLI["cmd/contextos<br/>(CLI)"]
        MCP["internal/server/mcp<br/>(MCP server)"]
        SDK["pkg/sdk<br/>(Go SDK)"]
        GOPARSE["internal/parser/golang<br/>(go/ast parser)"]
        MEM["internal/storage/memstore<br/>(gob snapshot store)"]
    end

    subgraph Application["Application services"]
        IDX["internal/indexer"]
        SRCH["internal/search"]
        GRAPH["internal/graph"]
    end

    subgraph Domain["Domain (core)"]
        ENT["internal/domain/entity<br/>Symbol · File · Repository<br/>Reference · Edge/Graph · Chunk<br/>SearchQuery/Result"]
        PORTS["Ports<br/>LanguageParser · repository.Store<br/>Embedder · SearchEngine · Indexer<br/>Exporter · Analyzer · GraphBuilder<br/>DocGenerator · Plugin/Registry"]
    end

    CLI --> IDX
    CLI --> SRCH
    CLI --> GRAPH
    MCP --> SRCH
    MCP --> GRAPH
    SDK --> IDX
    SDK --> SRCH

    IDX --> PORTS
    SRCH --> PORTS
    GRAPH --> PORTS
    PORTS --> ENT

    GOPARSE -.implements.-> PORTS
    MEM -.implements.-> PORTS
```

The three concentric zones:

- **Domain** (`internal/domain`) — pure data and interface declarations. No
  file I/O, no goroutines, no third-party imports. It is the stable heart of the
  system.
- **Application services** (`internal/indexer`, `internal/search`,
  `internal/graph`) — orchestration logic that composes ports into use cases.
  They depend on the domain but not on any concrete adapter.
- **Adapters** (`internal/parser/golang`, `internal/storage/memstore`,
  `internal/server/mcp`, `cmd/contextos`, `pkg/sdk`) — the replaceable edges
  that satisfy ports and connect the core to the real world.

### Class-level view of the core

```mermaid
classDiagram
    class LanguageParser {
        <<port>>
        +Language() Language
        +Parse(ctx, ParseRequest) ParseResult
    }
    class Store {
        <<port>>
        +PutFile(ctx, File) error
        +PutSymbols(ctx, ...Symbol) error
        +PutReferences(ctx, ...Reference) error
        +Query(ctx, ...) ...
        +Snapshot(w) error
        +Restore(r) error
    }
    class SearchEngine {
        <<port>>
        +Search(ctx, SearchQuery) SearchResult
    }
    class GraphBuilder {
        <<port>>
        +Build(ctx, RepositoryID) Graph
    }
    class Indexer {
        <<port>>
        +Index(ctx, IndexRequest) IndexStats
    }
    class Registry {
        <<port>>
        +RegisterParser(LanguageParser)
        +RegisterEmbedder(Embedder)
        +RegisterExporter(Exporter)
        +RegisterDocGenerator(DocGenerator)
    }

    class Symbol
    class Reference
    class File
    class Edge
    class Chunk

    Indexer ..> LanguageParser : uses
    Indexer ..> Store : persists via
    SearchEngine ..> Store : reads via
    GraphBuilder ..> Store : reads via
    LanguageParser ..> Symbol : produces
    LanguageParser ..> Reference : produces
    GraphBuilder ..> Edge : produces
    Store o-- File
    Store o-- Symbol
    Store o-- Chunk
```

---

## Domain entities

The domain model (`internal/domain/entity`) is a small, deliberately boring set
of value types:

| Entity        | Purpose                                                                 |
| ------------- | ----------------------------------------------------------------------- |
| `Repository`  | The unit of indexing: a root path plus metadata and configuration.      |
| `File`        | A single source file: path, language, content hash, size, mod time.     |
| `Symbol`      | A declared entity — function, type, method, const, var, package — with its name, kind, signature, and location. |
| `Reference`   | A use site that points at a symbol (a call, a type use, an import).      |
| `Edge`/`Graph`| A directed relationship (call, import) between symbols/files, aggregated into a `Graph`. |
| `Chunk`       | A contiguous slice of source used as the unit for search and (later) embedding. |
| `SearchQuery` / `SearchResult` | The request/response pair for the search subsystem.    |
| `Language`    | An enum-like identifier; extensions are mapped to languages via `RegisterExtension`. |

### Why IDs are content-addressed

Every durable entity has a **content-addressed identity**: its ID is derived
from a stable hash of its defining content (for a `File`, the path plus a hash
of the bytes; for a `Symbol`, its fully-qualified name, kind, and normalized
location within its file). This is the keystone that makes incremental indexing
correct and cheap:

- **Stable across re-indexing.** If a file's bytes are unchanged, its hash — and
  therefore the IDs of every symbol it contains — is identical on the next run.
  The indexer can skip the file entirely and every downstream reference to those
  symbols remains valid.
- **Precise invalidation.** When a file *does* change, only the symbols and
  references derived from that file are removed and re-created. Graph edges that
  terminate on unaffected symbols survive.
- **Deterministic output.** Two indexing runs over the same tree produce
  byte-identical IDs, which makes snapshots reproducible and diffs meaningful.
- **No central counter.** Because identity is a pure function of content, the
  store never needs to allocate or coordinate auto-increment IDs, which keeps
  parallel parsing lock-free on the ID path.

---

## Ports and adapters

| Port (`internal/domain`)     | Responsibility                                   | Default adapter                          |
| ---------------------------- | ------------------------------------------------ | ---------------------------------------- |
| `LanguageParser`             | Turn source bytes into symbols + references.     | `internal/parser/golang` (`go/ast`)      |
| `repository.Store`           | Persist and query files, symbols, refs, chunks, edges. | `internal/storage/memstore` (gob)  |
| `SearchEngine`               | Answer `SearchQuery` against the store.          | `internal/search` (keyword)              |
| `GraphBuilder`               | Assemble call/import graphs from references.     | `internal/graph`                         |
| `Indexer`                    | Drive the full indexing pipeline.                | `internal/indexer`                       |
| `Embedder`                   | Produce vector embeddings for chunks.            | *(optional, roadmap)*                    |
| `Exporter`                   | Serialize the index to external formats.         | *(roadmap: `export` command)*            |
| `Analyzer`                   | Higher-level analyses over the graph.            | *(roadmap: `analyze`/`explain`)*         |
| `DocGenerator`               | Generate documentation from symbols.             | *(roadmap)*                              |
| `Plugin` / `Registry`        | Register the above capabilities at build time.   | see [`PLUGINS.md`](./PLUGINS.md)         |

Because each capability is a port, an adapter can be replaced without any change
to the application services or the domain. The `LanguageParser` port in
particular is the seam through which every future language (Rust, Python,
TS/JS, Java, C#, C++, PHP, Kotlin, Swift, Ruby) is added — see
[`PLUGINS.md`](./PLUGINS.md).

---

## The indexing pipeline

Indexing is the heart of ContextOS. `internal/indexer` composes the parser and
store ports into a single, incremental, transactional pipeline.

```mermaid
flowchart TD
    A["Scan repository root<br/>(walk the file tree)"] --> B{"Ignore rules<br/>(.gitignore, config<br/>excludes, size caps,<br/>path-traversal guard)"}
    B -- ignored --> B0["Skip"]
    B -- kept --> C["Language detection<br/>(extension → Language)"]
    C --> D["Content hashing<br/>(hash file bytes)"]
    D --> E{"Hash matches<br/>stored File?"}
    E -- unchanged --> E0["Skip (reuse existing<br/>symbols & refs)"]
    E -- new/changed --> F["Enqueue for parsing"]
    F --> G["Parallel parsing<br/>(bounded worker pool,<br/>ctx-cancellable)"]
    G --> H["LanguageParser.Parse<br/>→ Symbols + References"]
    H --> I["Persist in a transaction<br/>(atomic: delete stale +<br/>write new per file)"]
    I --> J["Chunking<br/>(slice sources into<br/>Chunk entities)"]
    J --> K["Graph edge building<br/>(calls, imports)"]
    K --> L["Compute stats<br/>(files, symbols, refs,<br/>edges, durations)"]
    L --> M["Write gob snapshot<br/>to .contextos/"]
```

Step by step:

1. **Scan.** The indexer walks the repository root. Every candidate path is
   resolved and validated against the root so that symlinks and `..` sequences
   cannot escape the tree.
2. **Ignore rules.** `.gitignore`-style patterns and the `exclude` globs from
   `.contextos/config.json` are applied, along with per-file size caps. Ignored
   paths are dropped before any bytes are read.
3. **Language detection.** The file extension is mapped to a `Language` via the
   extension registry (`entity.RegisterExtension`). Unknown extensions are
   skipped. Today Go is fully supported; other languages arrive as plugins.
4. **Content hashing.** The file's bytes are hashed. This hash feeds the
   content-addressed `File` ID and the incremental diff.
5. **Incremental diff.** If the new hash equals the hash of the stored `File`,
   the file is unchanged; its existing symbols and references are reused and the
   file is skipped. Otherwise it is enqueued for parsing.
6. **Parallel parsing.** Changed files are parsed by a **bounded worker pool**
   sized to the available cores. Each worker calls `LanguageParser.Parse`, which
   is pure and side-effect-free. The whole stage is `context`-cancellable, so a
   runaway or oversized job can be aborted.
7. **Transactional persist.** For each changed file, the store atomically
   deletes the file's stale symbols/references and writes the freshly parsed
   ones. A failure rolls back to the previous consistent state; the index is
   never left half-written.
8. **Chunking.** Sources are sliced into `Chunk` entities. Chunks are the unit
   for keyword search today and the unit for embedding when the optional
   semantic backend is enabled.
9. **Graph edge building.** References are resolved into directed `Edge`s —
   call edges and import edges — and aggregated into the repository `Graph` that
   powers the `trace` and `graph` commands.
10. **Stats.** The indexer emits `IndexStats` (file/symbol/reference/edge
    counts, how many files were skipped vs. re-parsed, and stage timings),
    surfaced by `contextos stats`.
11. **Snapshot.** The updated store is serialized to a gob snapshot in
    `.contextos/`, ready for the next incremental run.

---

## Search

The search subsystem (`internal/search`) satisfies the `SearchEngine` port. It
takes a `SearchQuery` and returns ranked `SearchResult`s over the indexed
symbols and chunks.

### Keyword search (today)

The shipping engine is a pure-Go keyword search. It matches query terms against
symbol names, signatures, and chunk contents, scores candidates, and returns
ranked results with enough location metadata for a CLI, an editor, or an MCP
client to jump straight to the source. It has no index-time or query-time
dependencies beyond the standard library, which keeps it fast to build and
trivial to ship in the static binary.

### Semantic and hybrid search (roadmap)

The `Embedder` port already exists so that semantic search can be added without
disturbing the engine's shape. When an embedder is configured (opt-in), chunks
produced during indexing are embedded into vectors, and the search engine can
run **semantic** (vector-similarity) queries or **hybrid** queries that fuse
keyword and vector scores. Because embedding is a port, the choice of provider —
local model or remote API — is a configuration and build-tag concern, not a
change to the core. No embedder is enabled by default.

---

## Storage model

The default adapter, `internal/storage/memstore`, is a **pure-Go in-memory
store** with **gob snapshot persistence**. The entire index lives in memory for
query speed, and is serialized to (and restored from) a gob snapshot under
`.contextos/`. This keeps the default deployment dependency-free: no database
process, no embedded C library, no schema migration.

Crucially, `memstore` is just one implementation of the `repository.Store`
port. The port exposes the operations the application services actually need —
put/query files, symbols, references, chunks, and edges, plus snapshot and
restore — and nothing about *how* they are stored. That boundary is what lets a
**SQLite** or **DuckDB** adapter be dropped in later for repositories too large
to hold in memory, or for workloads that want SQL-level querying, **without
touching the indexer, search, graph, or domain layers**. The store is chosen at
composition time; everything above it is oblivious to the choice.

```mermaid
flowchart LR
    subgraph App["Application services"]
        IDX2["Indexer"]
        SR2["SearchEngine"]
        GB2["GraphBuilder"]
    end
    PORT["repository.Store (port)"]
    IDX2 --> PORT
    SR2 --> PORT
    GB2 --> PORT
    PORT -.default.-> MEM2["memstore<br/>(in-memory + gob)"]
    PORT -.roadmap.-> SQL["SQLite adapter"]
    PORT -.roadmap.-> DUCK["DuckDB adapter"]
```

---

## The MCP server

`internal/server/mcp` exposes the index to AI coding assistants over the
**Model Context Protocol**, launched with `contextos serve --mcp`. It is an
adapter: it translates MCP requests into calls against the same `SearchEngine`,
`GraphBuilder`, and store ports that the CLI uses, and marshals the resulting
domain entities back into MCP responses. This is the practical payoff of the
"index once, use everywhere" goal — an assistant gets symbol lookup, reference
tracing, graph traversal, and search over your codebase with no bespoke
integration, backed by the identical engine the CLI runs.

Future `serve` transports (REST and gRPC) are planned as additional adapters
over the same ports, alongside the roadmap CLI commands `watch`, `analyze`,
`explain`, and `export`.

---

## Where to go next

- Extending ContextOS with new languages, embedders, or exporters:
  [`docs/PLUGINS.md`](./PLUGINS.md)
- Security model and threat boundaries: [`SECURITY.md`](../SECURITY.md)
- Release history: [`CHANGELOG.md`](../CHANGELOG.md)
