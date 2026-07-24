// Package telemetry holds build metadata and, in future, opt-in-only local
// metrics. ContextOS collects no analytics and phones no home: this package
// exists to surface the version string and to centralise the (currently no-op)
// observability hooks so the rest of the code depends on a stable seam.
package telemetry

import (
	"fmt"
	"runtime"
)

// Build metadata, injected at link time via -ldflags. The defaults apply to
// `go run`/`go install` builds without the Makefile.
var (
	// Version is the semantic version of the build (e.g. "v1.2.3").
	Version = "dev"
	// Commit is the short git SHA the build was produced from.
	Commit = "none"
	// BuildDate is the RFC3339 UTC timestamp of the build.
	BuildDate = "unknown"
)

// VersionString returns a single-line, human-readable build identifier,
// suitable for `contextos --version`.
func VersionString() string {
	return fmt.Sprintf("contextos %s (commit %s, built %s, %s/%s, %s)",
		Version, Commit, BuildDate, runtime.GOOS, runtime.GOARCH, runtime.Version())
}
