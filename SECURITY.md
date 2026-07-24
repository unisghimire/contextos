# Security Policy

ContextOS takes security seriously. This document explains which versions
receive security updates, how to report a vulnerability privately, and the
security model that governs how ContextOS handles your source code.

## Supported Versions

ContextOS is pre-1.0. During this phase, security fixes are applied to the
latest released minor version and the `main` branch. Once 1.0 ships, this
table will be expanded to cover the current and previous minor releases.

| Version      | Supported          |
| ------------ | ------------------ |
| `main` (dev) | :white_check_mark: |
| latest `0.x` | :white_check_mark: |
| older `0.x`  | :x:                |

We strongly recommend running the most recent release. Because ContextOS ships
as a single static binary, upgrading is a drop-in replacement.

## Reporting a Vulnerability

**Please do not open a public GitHub issue for security vulnerabilities.**

Report privately through either of the following channels:

1. **Email:** [security@contextos.dev](mailto:security@contextos.dev). If you
   wish to encrypt your report, request our PGP key in an initial plaintext
   message and we will respond with it.
2. **GitHub private advisory:** open a
   [private security advisory](https://github.com/unisghimire/contextos/security/advisories/new)
   directly on the repository.

Please include as much of the following as you can:

- A description of the vulnerability and its potential impact.
- Steps to reproduce, ideally including the exact `contextos` command and a
  minimal repository or input that triggers the issue.
- The output of `contextos version` and your OS/architecture.
- Any proof-of-concept code, logs, or crash traces.

### Response Time

| Stage                         | Target                        |
| ----------------------------- | ----------------------------- |
| Acknowledgement of report     | within **2 business days**    |
| Initial triage & severity     | within **5 business days**    |
| Fix or mitigation for high/critical issues | within **30 days** |

We will keep you informed throughout the process and will credit you in the
release notes and advisory unless you prefer to remain anonymous. We support
coordinated disclosure and will agree on a public disclosure date with you
before publishing details.

## Privacy & Data Handling

ContextOS is **local-first and offline by design**:

- **No telemetry.** ContextOS collects and transmits **zero** usage data,
  analytics, or crash reports.
- **No network calls in the core.** The core engine — indexing, parsing,
  storage, search, and the graph builder — is built with the Go standard
  library only, `CGO_ENABLED=0`, and makes no outbound network connections.
  Your code never leaves your machine.
- **Local storage only.** Index data is written to the `.contextos/` directory
  inside your repository (a gob snapshot). You control it entirely; delete the
  directory to remove all indexed state.

Optional, opt-in components on the roadmap (such as embedding providers that
call a remote API) are the *only* code paths that may perform network I/O, and
they are never enabled by default. When such a component is configured, it is
clearly documented and requires explicit configuration in
`.contextos/config.json`.

## Security Model

ContextOS is designed to safely process **untrusted repositories**. Indexing a
codebase should never be able to compromise the host running ContextOS.

### Path-traversal protection during indexing

The indexer resolves and validates every path against the repository root
before reading it. Symlinks that escape the repository root and paths
containing `..` traversal sequences are rejected, so a malicious repository
cannot coax ContextOS into reading files outside the tree it was pointed at.
Ignore rules (`.gitignore`-style and `.contextos/config.json` excludes) are
honored so that sensitive or irrelevant paths are skipped entirely.

### Resource limits

To prevent denial-of-service from hostile or pathological inputs, the indexer
applies bounds during scanning and parsing:

- Per-file size caps skip oversized files rather than loading them wholesale.
- Parallel parsing uses a bounded worker pool, so memory and CPU usage stay
  proportional to available cores rather than to repository size.
- Parsing is context-cancellable, allowing runaway work to be aborted.

### No code execution of the indexed repository

ContextOS **parses** source code; it never **executes** it. The Go backend uses
the standard library's `go/parser` and `go/ast` to build syntax trees
statically. No build step, `go generate`, test, script, or hook from the
indexed repository is ever run.

### Safe, optional plugin execution

Language plugins, embedders, and exporters are **opt-in** extension points. The
core ships with no third-party plugins enabled. Plugins are compiled into the
binary through explicit build tags and registered through the
`domain.Registry` interface, so the set of active extensions is always known at
build time — there is no dynamic loading of arbitrary code from the indexed
repository or from the network. Treat third-party plugins as you would any
dependency and review them before enabling them.

---

Thank you for helping keep ContextOS and its users safe.
