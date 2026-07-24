// Package parser provides the concrete ParserRegistry that resolves a
// LanguageParser for a given language. It wires in the built-in backends (the
// stdlib Go parser) and accepts additional parsers contributed by plugins.
package parser

import (
	"sort"
	"sync"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/parser/golang"
)

// Registry is a concurrency-safe implementation of domain.ParserRegistry.
type Registry struct {
	mu      sync.RWMutex
	parsers map[entity.Language]domain.LanguageParser
}

// NewRegistry returns a registry pre-populated with every built-in parser.
// Additional parsers (tree-sitter backends, plugin parsers) are added later via
// Register, which may also override a built-in for the same language.
func NewRegistry() *Registry {
	r := &Registry{parsers: make(map[entity.Language]domain.LanguageParser)}
	r.Register(golang.New())
	return r
}

// Register adds or replaces the parser for a language. It is safe to call
// concurrently, though registration typically happens once during startup.
func (r *Registry) Register(p domain.LanguageParser) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parsers[p.Language()] = p
}

// ParserFor returns the parser for lang, or (nil, false) if none is registered.
func (r *Registry) ParserFor(lang entity.Language) (domain.LanguageParser, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.parsers[lang]
	return p, ok
}

// Languages returns the sorted list of languages with a registered parser.
func (r *Registry) Languages() []entity.Language {
	r.mu.RLock()
	defer r.mu.RUnlock()
	langs := make([]entity.Language, 0, len(r.parsers))
	for l := range r.parsers {
		langs = append(langs, l)
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i] < langs[j] })
	return langs
}

var _ domain.ParserRegistry = (*Registry)(nil)
