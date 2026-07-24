package indexer

import "path"

// ignoredDirs are directory names never descended into. They cover VCS
// metadata, dependency vendoring, build output, virtualenvs, and editor state
// across the supported language ecosystems.
var ignoredDirs = map[string]struct{}{
	".git": {}, ".hg": {}, ".svn": {}, ".contextos": {},
	"node_modules": {}, "vendor": {}, "bower_components": {},
	"dist": {}, "build": {}, "out": {}, "bin": {}, "obj": {}, "target": {},
	".venv": {}, "venv": {}, "__pycache__": {}, ".mypy_cache": {}, ".pytest_cache": {},
	".idea": {}, ".vscode": {}, ".gradle": {}, ".next": {}, ".nuxt": {},
	".terraform": {}, "coverage": {}, ".cache": {},
}

// isIgnoredDir reports whether a directory name should be skipped. Any dotted
// directory other than the current one is also ignored by default.
func isIgnoredDir(name string) bool {
	if _, ok := ignoredDirs[name]; ok {
		return true
	}
	return len(name) > 1 && name[0] == '.'
}

// matchGlobs applies user-supplied include/exclude globs to a slash-separated
// repository-relative path. Include globs, when present, are a whitelist;
// exclude globs always win. Patterns use path.Match semantics.
func matchGlobs(rel string, include, exclude []string) bool {
	for _, g := range exclude {
		if ok, _ := path.Match(g, rel); ok {
			return false
		}
		if ok, _ := path.Match(g, path.Base(rel)); ok {
			return false
		}
	}
	if len(include) == 0 {
		return true
	}
	for _, g := range include {
		if ok, _ := path.Match(g, rel); ok {
			return true
		}
		if ok, _ := path.Match(g, path.Base(rel)); ok {
			return true
		}
	}
	return false
}
