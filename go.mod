// ContextOS has zero third-party dependencies: the entire core is built on the
// Go standard library. This keeps the binary small, the build CGO-free and
// reproducible on every platform, and the supply chain trivial to audit.
//
// Optional capabilities (tree-sitter language backends, embedding providers)
// are added behind build tags and never pulled into the default build.
module github.com/unisghimire/contextos

go 1.23
