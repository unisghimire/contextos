# Contributing to ContextOS

Thanks for your interest in improving ContextOS. This document explains how to get set up,
the conventions we follow, and how changes are reviewed.

## Development environment

You only need the Go toolchain (1.23+) for the core — it builds with `CGO_ENABLED=0` and
has no C dependencies.

```bash
git clone https://github.com/unisghimire/contextos && cd contextos
make build        # ./bin/contextos
make test         # race + coverage
make ci           # fmt + vet + lint + test (run this before pushing)
```

Tree-sitter language backends require a C compiler and are built with `make build-full`.

## Project layout

ContextOS uses a clean, hexagonal architecture. The rule that matters most:

> **Dependencies point inward.** `internal/domain` (entities + ports) must never import an
> adapter. Business logic lives in the application packages, never in HTTP/gRPC/MCP handlers.

- `internal/domain` — entities and port interfaces (the stable core).
- `internal/{indexer,search,graph,analysis,compression,symbol}` — use cases.
- `internal/{parser,storage,server,plugins}` — adapters.
- `pkg/sdk` — the public Go SDK.
- `cmd/contextos` — the CLI entrypoint.

## Adding a language

Implement `domain.LanguageParser` and register it. For a stdlib-quality experience use the
language's native parser where one exists; otherwise wrap a tree-sitter grammar behind the
`treesitter` build tag. See [docs/PLUGINS.md](docs/PLUGINS.md) and the Go parser in
`internal/parser/golang` as the reference implementation.

## Coding standards

- Run `gofmt -s` (enforced in CI). Prefer clear names over comments, but document every
  exported identifier.
- Keep the domain dependency-free. New third-party deps need justification in the PR.
- Every new package ships with tests and, where it has a public surface, an `example_test.go`.
- Errors wrap sentinels from `internal/domain/errors.go` so callers can `errors.Is`.

## Commits & PRs

- We use [Conventional Commits](https://www.conventionalcommits.org):
  `feat:`, `fix:`, `perf:`, `refactor:`, `docs:`, `test:`, `chore:`.
- Keep PRs focused. Open an issue first for anything large or cross-cutting.
- CI must be green (test on Linux/macOS/Windows, lint, build).

## Reporting security issues

Please do not open public issues for vulnerabilities. See [SECURITY.md](SECURITY.md).

## Code of Conduct

By participating you agree to uphold our [Code of Conduct](CODE_OF_CONDUCT.md).
