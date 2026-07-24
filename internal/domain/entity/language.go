// Package entity contains the core domain data types of ContextOS.
//
// Entities are pure data: they carry no behavior that depends on I/O,
// storage, or third-party libraries. Every other layer of the system —
// parsers, indexers, graph builders, search engines, exporters — speaks in
// terms of these types. Keeping them dependency-free is what allows the
// domain to remain the stable center of the architecture while adapters
// (SQLite, gRPC, MCP, tree-sitter, …) evolve around it.
package entity

import (
	"path/filepath"
	"strings"
)

// Language identifies a programming language that ContextOS can index.
//
// It is intentionally a string rather than an integer enum so that plugins can
// register new languages without recompiling the core, and so that persisted
// data (SQLite rows, exported JSON) remains human-readable and stable across
// versions.
type Language string

// The set of languages recognised by the built-in parsers. Additional
// languages may be contributed at runtime through the plugin system; these
// constants merely name the ones the core ships with.
const (
	LangUnknown    Language = ""
	LangGo         Language = "go"
	LangRust       Language = "rust"
	LangPython     Language = "python"
	LangTypeScript Language = "typescript"
	LangJavaScript Language = "javascript"
	LangJava       Language = "java"
	LangCSharp     Language = "csharp"
	LangCPP        Language = "cpp"
	LangC          Language = "c"
	LangPHP        Language = "php"
	LangKotlin     Language = "kotlin"
	LangSwift      Language = "swift"
	LangRuby       Language = "ruby"
)

// String returns the canonical lowercase identifier of the language.
func (l Language) String() string { return string(l) }

// IsKnown reports whether the language is one of the built-in constants.
// Plugin-provided languages will report false here; callers that need to
// support arbitrary languages should not rely on this method.
func (l Language) IsKnown() bool {
	_, ok := builtinByLang[l]
	return ok
}

// extensionToLanguage maps a lowercased file extension (without the leading
// dot) to its language. It is the primary, fastest detection path.
var extensionToLanguage = map[string]Language{
	"go":    LangGo,
	"rs":    LangRust,
	"py":    LangPython,
	"pyi":   LangPython,
	"ts":    LangTypeScript,
	"tsx":   LangTypeScript,
	"mts":   LangTypeScript,
	"cts":   LangTypeScript,
	"js":    LangJavaScript,
	"jsx":   LangJavaScript,
	"mjs":   LangJavaScript,
	"cjs":   LangJavaScript,
	"java":  LangJava,
	"cs":    LangCSharp,
	"cc":    LangCPP,
	"cpp":   LangCPP,
	"cxx":   LangCPP,
	"hpp":   LangCPP,
	"hh":    LangCPP,
	"c":     LangC,
	"h":     LangC,
	"php":   LangPHP,
	"kt":    LangKotlin,
	"kts":   LangKotlin,
	"swift": LangSwift,
	"rb":    LangRuby,
}

// filenameToLanguage handles files whose language is determined by their exact
// name rather than an extension.
var filenameToLanguage = map[string]Language{
	"dockerfile": LangUnknown, // reserved; recognised but not parsed
	"makefile":   LangUnknown,
}

// builtinByLang is the reverse index used by IsKnown.
var builtinByLang = func() map[Language]struct{} {
	m := make(map[Language]struct{})
	for _, l := range extensionToLanguage {
		m[l] = struct{}{}
	}
	return m
}()

// DetectLanguage infers the language of a file from its path. It first tries
// the exact (lowercased) base name, then falls back to the extension. It
// returns LangUnknown when the language cannot be determined, which callers
// should treat as "skip" rather than an error.
func DetectLanguage(path string) Language {
	base := strings.ToLower(filepath.Base(path))
	if lang, ok := filenameToLanguage[base]; ok && lang != LangUnknown {
		return lang
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" {
		return LangUnknown
	}
	if lang, ok := extensionToLanguage[ext]; ok {
		return lang
	}
	return LangUnknown
}

// RegisterExtension associates an extension (without the leading dot) with a
// language. It is used by the plugin system to teach the detector about
// languages contributed at runtime. It is not safe for concurrent use with
// DetectLanguage and is expected to be called only during initialization.
func RegisterExtension(ext string, lang Language) {
	extensionToLanguage[strings.ToLower(strings.TrimPrefix(ext, "."))] = lang
	builtinByLang[lang] = struct{}{}
}
