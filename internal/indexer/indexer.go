// Package indexer builds and incrementally maintains a repository's index. It
// orchestrates the pipeline: scan the working tree, apply ignore rules, detect
// languages, skip unchanged files via content hashing, parse changed files in
// parallel, persist the results transactionally, derive retrieval chunks, build
// graph edges, and roll up statistics.
package indexer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
)

// maxFileSize caps the size of a file the indexer will read and parse. Larger
// files are almost always generated or vendored blobs and are skipped.
const maxFileSize = 4 << 20 // 4 MiB

// Indexer is the default domain.Indexer implementation.
type Indexer struct {
	store   repository.Store
	parsers domain.ParserRegistry
	graph   domain.GraphBuilder
	log     *slog.Logger
}

// Option configures an Indexer.
type Option func(*Indexer)

// WithLogger sets the structured logger.
func WithLogger(l *slog.Logger) Option { return func(ix *Indexer) { ix.log = l } }

// WithGraphBuilder wires a graph builder so edges are rebuilt after each index.
func WithGraphBuilder(g domain.GraphBuilder) Option { return func(ix *Indexer) { ix.graph = g } }

// New constructs an Indexer.
func New(store repository.Store, parsers domain.ParserRegistry, opts ...Option) *Indexer {
	ix := &Indexer{store: store, parsers: parsers, log: slog.Default()}
	for _, o := range opts {
		o(ix)
	}
	return ix
}

// candidate is a file discovered during the scan.
type candidate struct {
	abs  string
	rel  string
	lang entity.Language
	info fs.FileInfo
}

// fileResult is the outcome of processing one changed file.
type fileResult struct {
	file    entity.File
	symbols []entity.Symbol
	refs    []entity.Reference
	chunks  []entity.Chunk
	added   bool // true if the file was new, false if it changed
}

// Index performs a full or incremental index according to opts.
func (ix *Indexer) Index(ctx context.Context, opts domain.IndexOptions, progress func(domain.IndexProgress)) (*domain.IndexResult, error) {
	start := time.Now()
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, err
	}

	repo := &entity.Repository{
		Name: opts.Name,
		Root: root,
	}
	if repo.Name == "" {
		repo.Name = filepath.Base(root)
	}
	repo.EnsureID()
	if existing, err := ix.store.GetRepository(ctx, repo.ID); err == nil {
		repo.IndexedAt = existing.IndexedAt // preserved until we finish
	}
	readGitInfo(root, repo)

	report := func(p domain.IndexProgress) {
		if progress != nil {
			progress(p)
		}
	}

	// Phase 1: scan.
	report(domain.IndexProgress{Phase: "scanning"})
	candidates, err := ix.scan(root, opts)
	if err != nil {
		return nil, err
	}

	// Load stored files so we can detect changes and deletions.
	storedFiles, err := ix.store.ListFiles(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	storedByPath := make(map[string]entity.File, len(storedFiles))
	for _, f := range storedFiles {
		storedByPath[f.Path] = f
	}

	seen := make(map[string]struct{}, len(candidates))
	var toProcess []candidate
	unchanged := 0
	for _, c := range candidates {
		seen[c.rel] = struct{}{}
		if stored, ok := storedByPath[c.rel]; ok && !opts.Force &&
			stored.ModTime == c.info.ModTime().UnixNano() && stored.Size == c.info.Size() {
			unchanged++
			continue
		}
		toProcess = append(toProcess, c)
	}

	// Phase 2: parse changed files in parallel.
	report(domain.IndexProgress{Phase: "parsing", FilesTotal: len(toProcess)})
	results, moreUnchanged := ix.parseAll(ctx, repo.ID, root, toProcess, storedByPath, opts, report)
	unchanged += moreUnchanged

	// Phase 3: persist transactionally.
	report(domain.IndexProgress{Phase: "linking", FilesTotal: len(results)})
	added, changed := 0, 0
	removed := 0
	err = ix.store.Tx(ctx, func(ctx context.Context, st repository.Store) error {
		for _, r := range results {
			if r.added {
				added++
			} else {
				changed++
			}
			_ = st.DeleteSymbolsByFile(ctx, r.file.ID)
			_ = st.DeleteReferencesByFile(ctx, r.file.ID)
			_ = st.DeleteChunksByFile(ctx, r.file.ID)
			_ = st.InsertSymbols(ctx, r.symbols)
			_ = st.InsertReferences(ctx, r.refs)
			_ = st.InsertChunks(ctx, r.chunks)
			f := r.file
			if err := st.UpsertFile(ctx, &f); err != nil {
				return err
			}
		}
		// Deletions: stored files no longer present in the working tree.
		for path, f := range storedByPath {
			if _, ok := seen[path]; !ok {
				removed++
				if err := st.DeleteFile(ctx, f.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Phase 4: rebuild graph edges.
	if ix.graph != nil {
		edges, err := ix.graph.BuildEdges(ctx, repo.ID)
		if err != nil {
			ix.log.Warn("edge build failed", "err", err)
		} else if err := ix.store.ReplaceEdges(ctx, repo.ID, edges); err != nil {
			return nil, err
		}
	}

	// Finalise repository record with fresh stats.
	stats, err := ix.computeStats(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	repo.Stats = stats
	repo.IndexedAt = time.Now().UnixNano()
	if err := ix.store.UpsertRepository(ctx, repo); err != nil {
		return nil, err
	}
	if flusher, ok := ix.store.(interface{ Flush() error }); ok {
		if err := flusher.Flush(); err != nil {
			return nil, err
		}
	}

	return &domain.IndexResult{
		Repository: repo,
		Added:      added,
		Changed:    changed,
		Removed:    removed,
		Unchanged:  unchanged,
		Duration:   time.Since(start).Nanoseconds(),
	}, nil
}

// scan walks the tree collecting candidate source files whose language has a
// registered parser.
func (ix *Indexer) scan(root string, opts domain.IndexOptions) ([]candidate, error) {
	var out []candidate
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries rather than aborting the walk
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && isIgnoredDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		lang := entity.DetectLanguage(name)
		if _, ok := ix.parsers.ParserFor(lang); !ok {
			return nil
		}
		if !matchGlobs(rel, opts.IncludeGlobs, opts.ExcludeGlobs) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxFileSize {
			return nil
		}
		out = append(out, candidate{abs: p, rel: rel, lang: lang, info: info})
		return nil
	})
	return out, err
}

// parseAll reads and parses the candidates in parallel, returning the results
// for files that actually changed plus a count of files that turned out to be
// unchanged after hashing.
func (ix *Indexer) parseAll(
	ctx context.Context, repoID, root string,
	cands []candidate, storedByPath map[string]entity.File,
	opts domain.IndexOptions, report func(domain.IndexProgress),
) ([]fileResult, int) {
	workers := opts.Concurrency
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if workers > len(cands) && len(cands) > 0 {
		workers = len(cands)
	}

	jobs := make(chan candidate)
	var (
		mu        sync.Mutex
		results   []fileResult
		unchanged int
		done      int
		wg        sync.WaitGroup
	)

	worker := func() {
		defer wg.Done()
		for c := range jobs {
			if ctx.Err() != nil {
				return
			}
			res, skip := ix.processFile(ctx, repoID, c, storedByPath, opts)
			mu.Lock()
			done++
			if skip {
				unchanged++
			} else if res != nil {
				results = append(results, *res)
			}
			report(domain.IndexProgress{
				Phase: "parsing", FilesTotal: len(cands), FilesDone: done, CurrentFile: c.rel,
			})
			mu.Unlock()
		}
	}

	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go worker()
	}
	for _, c := range cands {
		jobs <- c
	}
	close(jobs)
	wg.Wait()

	return results, unchanged
}

// processFile reads, hashes, and (if changed) parses a single candidate. It
// returns (nil, true) when the file's content is unchanged.
func (ix *Indexer) processFile(
	ctx context.Context, repoID string, c candidate,
	storedByPath map[string]entity.File, opts domain.IndexOptions,
) (*fileResult, bool) {
	src, err := os.ReadFile(c.abs)
	if err != nil {
		ix.log.Warn("read failed", "file", c.rel, "err", err)
		return nil, false
	}
	sum := sha256.Sum256(src)
	hash := hex.EncodeToString(sum[:])

	stored, existed := storedByPath[c.rel]
	if existed && !opts.Force && stored.Hash == hash {
		return nil, true // content identical despite a modtime change
	}

	file := entity.File{
		RepositoryID: repoID,
		Path:         c.rel,
		Language:     c.lang,
		Hash:         hash,
		Size:         c.info.Size(),
		Lines:        countLines(src),
		ModTime:      c.info.ModTime().UnixNano(),
		Indexed:      true,
	}
	file.EnsureID()

	parser, _ := ix.parsers.ParserFor(c.lang)
	parsed, perr := parser.Parse(ctx, domain.ParseRequest{
		RepositoryID: repoID, FilePath: c.rel, Source: src,
	})
	if perr != nil {
		ix.log.Warn("parse error", "file", c.rel, "err", perr)
	}
	if parsed == nil {
		parsed = &domain.ParseResult{}
	}
	file.SymbolCount = len(parsed.Symbols)

	res := &fileResult{
		file:    file,
		symbols: parsed.Symbols,
		refs:    parsed.References,
		chunks:  chunksFrom(file, parsed.Symbols, src),
		added:   !existed,
	}
	return res, false
}

// computeStats rolls up repository-wide counters after an index pass.
func (ix *Indexer) computeStats(ctx context.Context, repoID string) (entity.RepositoryStats, error) {
	files, err := ix.store.ListFiles(ctx, repoID)
	if err != nil {
		return entity.RepositoryStats{}, err
	}
	symbols, err := ix.store.QuerySymbols(ctx, repository.SymbolFilter{RepositoryID: repoID})
	if err != nil {
		return entity.RepositoryStats{}, err
	}
	refs, err := ix.store.QueryReferences(ctx, repository.ReferenceFilter{RepositoryID: repoID})
	if err != nil {
		return entity.RepositoryStats{}, err
	}
	edges, err := ix.store.ListEdges(ctx, repoID)
	if err != nil {
		return entity.RepositoryStats{}, err
	}

	stats := entity.RepositoryStats{
		Files:           len(files),
		Symbols:         len(symbols),
		References:      len(refs),
		Edges:           len(edges),
		FilesByLanguage: map[entity.Language]int{},
		SymbolsByKind:   map[entity.SymbolKind]int{},
	}
	for _, f := range files {
		if f.Indexed {
			stats.IndexedFiles++
		}
		stats.Lines += uint64(f.Lines)
		stats.Bytes += uint64(f.Size)
		stats.FilesByLanguage[f.Language]++
	}
	for _, s := range symbols {
		stats.SymbolsByKind[s.Kind]++
	}
	return stats, nil
}

// countLines returns the number of lines in src (newline count plus one for a
// non-empty final line).
func countLines(src []byte) uint32 {
	if len(src) == 0 {
		return 0
	}
	n := uint32(1)
	for _, b := range src {
		if b == '\n' {
			n++
		}
	}
	if src[len(src)-1] == '\n' {
		n--
	}
	return n
}

// readGitInfo best-effort reads the current commit and branch from a git
// working tree, leaving the fields empty for non-git directories.
func readGitInfo(root string, repo *entity.Repository) {
	head, err := os.ReadFile(filepath.Join(root, ".git", "HEAD"))
	if err != nil {
		return
	}
	line := strings.TrimSpace(string(head))
	if ref, ok := strings.CutPrefix(line, "ref: "); ok {
		repo.Branch = strings.TrimPrefix(ref, "refs/heads/")
		if commit, err := os.ReadFile(filepath.Join(root, ".git", filepath.FromSlash(ref))); err == nil {
			repo.Commit = strings.TrimSpace(string(commit))
		}
	} else {
		repo.Commit = line // detached HEAD
	}
}

var _ domain.Indexer = (*Indexer)(nil)
