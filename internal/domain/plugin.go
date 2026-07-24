package domain

// Registry is the surface a plugin uses to contribute capabilities to
// ContextOS. The core builds a Registry, hands it to each plugin's Register
// method, and afterwards reads back the accumulated parsers, embedders,
// exporters, and generators. This inversion keeps the core unaware of any
// specific plugin while letting plugins extend every dimension of the engine.
type Registry interface {
	// RegisterParser adds a language parser. A later registration for the same
	// language overrides an earlier one, which lets a plugin replace a built-in
	// parser (e.g. swap the stdlib Go parser for a tree-sitter one).
	RegisterParser(p LanguageParser)

	// RegisterEmbedder adds a named embedding provider. The active provider is
	// selected by configuration.
	RegisterEmbedder(e Embedder)

	// RegisterExporter adds a context exporter for a target format.
	RegisterExporter(e Exporter)

	// RegisterDocGenerator adds a documentation generator.
	RegisterDocGenerator(g DocGenerator)
}

// Plugin is a unit of extension. Plugins are compiled into the binary (Go
// plugins via build tags) or, in a hardened deployment, loaded out-of-process;
// either way they interact with the core only through this narrow contract.
type Plugin interface {
	// Name is a unique, stable identifier for the plugin.
	Name() string

	// Version is the plugin's semantic version, surfaced by `contextos plugins`.
	Version() string

	// Register wires the plugin's capabilities into the provided registry. It
	// is called once during startup and must not perform I/O beyond what is
	// needed to declare capabilities.
	Register(reg Registry) error
}
