// Package memstore is the default, dependency-free implementation of the
// repository.Store port. It keeps the entire index in memory for microsecond
// lookups and persists it to a single gob snapshot on disk, so an index built
// once is reloaded instantly on the next run.
//
// It is deliberately simple and correct rather than clever: linear scans over
// in-memory slices are more than fast enough for the sub-100ms search target on
// repositories in the multi-hundred-thousand-symbol range, and the Store port
// means a SQLite or DuckDB backend can replace it wholesale without touching a
// single line of the indexer, search, or server code.
package memstore

import (
	"context"
	"encoding/gob"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/domain/repository"
)

// snapshotFile is the name of the gob file within the store directory.
const snapshotFile = "index.gob"

var errNestedTx = errors.New("memstore: nested transactions are not supported")

// Store is an in-memory, snapshot-persisted implementation of repository.Store.
type Store struct {
	mu    sync.RWMutex
	idx   *memindex
	dir   string // store directory; empty means purely in-memory (no persistence)
	dirty bool
	inTx  bool
}

// memindex holds the maps that back the store. Entity values are stored by
// value; readers receive copies so callers can never mutate internal state.
type memindex struct {
	repos         map[string]entity.Repository
	files         map[string]entity.File
	fileByPath    map[string]string // key: repoID + "\x00" + path
	symbols       map[string]entity.Symbol
	symbolsByFile map[string]map[string]struct{}
	refs          map[string]entity.Reference
	refsByFile    map[string]map[string]struct{}
	edges         map[string][]entity.Edge
	chunks        map[string]entity.Chunk
	chunksByFile  map[string]map[string]struct{}
}

func newMemindex() *memindex {
	return &memindex{
		repos:         map[string]entity.Repository{},
		files:         map[string]entity.File{},
		fileByPath:    map[string]string{},
		symbols:       map[string]entity.Symbol{},
		symbolsByFile: map[string]map[string]struct{}{},
		refs:          map[string]entity.Reference{},
		refsByFile:    map[string]map[string]struct{}{},
		edges:         map[string][]entity.Edge{},
		chunks:        map[string]entity.Chunk{},
		chunksByFile:  map[string]map[string]struct{}{},
	}
}

// Open returns a Store persisted under dir, loading an existing snapshot if one
// is present. An empty dir yields a non-persistent, in-memory-only store, which
// is what the test suite uses.
func Open(dir string) (*Store, error) {
	s := &Store{idx: newMemindex(), dir: dir}
	if dir == "" {
		return s, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := s.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// Migrate is a no-op for the in-memory store; the schema is the Go type system.
func (s *Store) Migrate(context.Context) error { return nil }

// Close flushes any unsaved changes to disk and releases the store.
func (s *Store) Close() error { return s.Flush() }

// Flush writes the snapshot to disk if there are unsaved changes and the store
// is persistent. It is safe to call repeatedly.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty || s.dir == "" {
		return nil
	}
	if err := s.save(); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

// Tx runs fn against the store with exclusive-writer isolation and full
// rollback: a deep snapshot is taken before fn runs and restored if fn returns
// an error. memstore assumes a single writer at a time (the indexer), which the
// engine guarantees.
func (s *Store) Tx(ctx context.Context, fn func(ctx context.Context, st repository.Store) error) error {
	s.mu.Lock()
	if s.inTx {
		s.mu.Unlock()
		return errNestedTx
	}
	s.inTx = true
	backup := s.idx.clone()
	s.mu.Unlock()

	err := fn(ctx, s)

	s.mu.Lock()
	s.inTx = false
	if err != nil {
		s.idx = backup // roll back
		s.mu.Unlock()
		return err
	}
	s.dirty = true
	s.mu.Unlock()
	return nil
}

// --- RepositoryStore -------------------------------------------------------

// UpsertRepository inserts or replaces a repository.
func (s *Store) UpsertRepository(_ context.Context, r *entity.Repository) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idx.repos[r.ID] = *r
	s.dirty = true
	return nil
}

// GetRepository returns a repository by ID.
func (s *Store) GetRepository(_ context.Context, id string) (*entity.Repository, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.idx.repos[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := r
	return &cp, nil
}

// GetRepositoryByRoot returns the repository rooted at the given absolute path.
func (s *Store) GetRepositoryByRoot(_ context.Context, root string) (*entity.Repository, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.idx.repos {
		if r.Root == root {
			cp := r
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

// ListRepositories returns every repository, sorted by name.
func (s *Store) ListRepositories(_ context.Context) ([]entity.Repository, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]entity.Repository, 0, len(s.idx.repos))
	for _, r := range s.idx.repos {
		out = append(out, r)
	}
	sortRepos(out)
	return out, nil
}

// DeleteRepository removes a repository and everything scoped to it.
func (s *Store) DeleteRepository(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.idx.repos, id)
	delete(s.idx.edges, id)
	for fid, f := range s.idx.files {
		if f.RepositoryID == id {
			s.idx.removeFile(fid)
		}
	}
	s.dirty = true
	return nil
}

// --- FileStore -------------------------------------------------------------

// UpsertFile inserts or replaces a file record.
func (s *Store) UpsertFile(_ context.Context, f *entity.File) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idx.files[f.ID] = *f
	s.idx.fileByPath[f.RepositoryID+"\x00"+f.Path] = f.ID
	s.dirty = true
	return nil
}

// GetFileByPath returns a file by its repository-relative path.
func (s *Store) GetFileByPath(_ context.Context, repositoryID, p string) (*entity.File, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.idx.fileByPath[repositoryID+"\x00"+p]
	if !ok {
		return nil, domain.ErrNotFound
	}
	f := s.idx.files[id]
	cp := f
	return &cp, nil
}

// ListFiles returns every file in a repository, sorted by path.
func (s *Store) ListFiles(_ context.Context, repositoryID string) ([]entity.File, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []entity.File
	for _, f := range s.idx.files {
		if f.RepositoryID == repositoryID {
			out = append(out, f)
		}
	}
	sortFiles(out)
	return out, nil
}

// DeleteFile removes a file and cascades to its symbols, references, and chunks.
func (s *Store) DeleteFile(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idx.removeFile(id)
	s.dirty = true
	return nil
}

// --- SymbolStore -----------------------------------------------------------

// InsertSymbols adds a batch of symbols.
func (s *Store) InsertSymbols(_ context.Context, symbols []entity.Symbol) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sym := range symbols {
		s.idx.symbols[sym.ID] = sym
		set := s.idx.symbolsByFile[sym.FileID]
		if set == nil {
			set = map[string]struct{}{}
			s.idx.symbolsByFile[sym.FileID] = set
		}
		set[sym.ID] = struct{}{}
	}
	s.dirty = true
	return nil
}

// GetSymbol returns a symbol by ID.
func (s *Store) GetSymbol(_ context.Context, id string) (*entity.Symbol, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sym, ok := s.idx.symbols[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := sym
	return &cp, nil
}

// DeleteSymbolsByFile removes every symbol defined in a file.
func (s *Store) DeleteSymbolsByFile(_ context.Context, fileID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.idx.symbolsByFile[fileID] {
		delete(s.idx.symbols, id)
	}
	delete(s.idx.symbolsByFile, fileID)
	s.dirty = true
	return nil
}

// QuerySymbols returns symbols matching the filter.
func (s *Store) QuerySymbols(_ context.Context, f repository.SymbolFilter) ([]entity.Symbol, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []entity.Symbol
	for _, sym := range s.idx.symbols {
		if s.symbolMatches(sym, f) {
			out = append(out, sym)
		}
	}
	sortSymbols(out)
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (s *Store) symbolMatches(sym entity.Symbol, f repository.SymbolFilter) bool {
	if f.RepositoryID != "" && s.idx.repoOfFile(sym.FileID) != f.RepositoryID {
		return false
	}
	if f.NameExact != "" && sym.Name != f.NameExact {
		return false
	}
	if f.NamePrefix != "" && !strings.HasPrefix(strings.ToLower(sym.Name), strings.ToLower(f.NamePrefix)) {
		return false
	}
	if f.ExportedOnly && !sym.Exported {
		return false
	}
	if f.ParentID != "" && sym.ParentID != f.ParentID {
		return false
	}
	if len(f.Kinds) > 0 && !containsKind(f.Kinds, sym.Kind) {
		return false
	}
	if len(f.Languages) > 0 && !containsLang(f.Languages, sym.Language) {
		return false
	}
	if f.PathGlob != "" {
		if ok, _ := path.Match(f.PathGlob, sym.FilePath); !ok {
			return false
		}
	}
	return true
}

// --- ReferenceStore --------------------------------------------------------

// InsertReferences adds a batch of references.
func (s *Store) InsertReferences(_ context.Context, refs []entity.Reference) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ref := range refs {
		s.idx.refs[ref.ID] = ref
		fileID := entity.ComputeFileID(ref.RepositoryID, ref.FilePath)
		set := s.idx.refsByFile[fileID]
		if set == nil {
			set = map[string]struct{}{}
			s.idx.refsByFile[fileID] = set
		}
		set[ref.ID] = struct{}{}
	}
	s.dirty = true
	return nil
}

// DeleteReferencesByFile removes every reference originating in a file.
func (s *Store) DeleteReferencesByFile(_ context.Context, fileID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.idx.refsByFile[fileID] {
		delete(s.idx.refs, id)
	}
	delete(s.idx.refsByFile, fileID)
	s.dirty = true
	return nil
}

// QueryReferences returns references matching the filter.
func (s *Store) QueryReferences(_ context.Context, f repository.ReferenceFilter) ([]entity.Reference, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []entity.Reference
	for _, ref := range s.idx.refs {
		if f.RepositoryID != "" && ref.RepositoryID != f.RepositoryID {
			continue
		}
		if f.FromSymbolID != "" && ref.FromSymbolID != f.FromSymbolID {
			continue
		}
		if f.ToSymbolID != "" && ref.ToSymbolID != f.ToSymbolID {
			continue
		}
		if f.ToName != "" && ref.ToName != f.ToName {
			continue
		}
		if len(f.Kinds) > 0 && !containsRefKind(f.Kinds, ref.Kind) {
			continue
		}
		out = append(out, ref)
	}
	sortRefs(out)
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

// --- EdgeStore -------------------------------------------------------------

// ReplaceEdges atomically replaces a repository's edge set.
func (s *Store) ReplaceEdges(_ context.Context, repositoryID string, edges []entity.Edge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]entity.Edge, len(edges))
	copy(cp, edges)
	s.idx.edges[repositoryID] = cp
	s.dirty = true
	return nil
}

// ListEdges returns a repository's edges, optionally filtered by kind.
func (s *Store) ListEdges(_ context.Context, repositoryID string, kinds ...entity.EdgeKind) ([]entity.Edge, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.idx.edges[repositoryID]
	if len(kinds) == 0 {
		out := make([]entity.Edge, len(all))
		copy(out, all)
		return out, nil
	}
	var out []entity.Edge
	for _, e := range all {
		if containsEdgeKind(kinds, e.Kind) {
			out = append(out, e)
		}
	}
	return out, nil
}

// --- ChunkStore ------------------------------------------------------------

// InsertChunks adds a batch of chunks.
func (s *Store) InsertChunks(_ context.Context, chunks []entity.Chunk) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range chunks {
		s.idx.chunks[c.ID] = c
		set := s.idx.chunksByFile[c.FileID]
		if set == nil {
			set = map[string]struct{}{}
			s.idx.chunksByFile[c.FileID] = set
		}
		set[c.ID] = struct{}{}
	}
	s.dirty = true
	return nil
}

// DeleteChunksByFile removes every chunk derived from a file.
func (s *Store) DeleteChunksByFile(_ context.Context, fileID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.idx.chunksByFile[fileID] {
		delete(s.idx.chunks, id)
	}
	delete(s.idx.chunksByFile, fileID)
	s.dirty = true
	return nil
}

// GetChunk returns a chunk by ID.
func (s *Store) GetChunk(_ context.Context, id string) (*entity.Chunk, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.idx.chunks[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := c
	return &cp, nil
}

// ChunksMissingEmbedding returns up to limit chunks that have no vector yet.
func (s *Store) ChunksMissingEmbedding(_ context.Context, repositoryID string, limit int) ([]entity.Chunk, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []entity.Chunk
	for _, c := range s.idx.chunks {
		if c.RepositoryID == repositoryID && !c.HasEmbedding() {
			out = append(out, c)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// SetEmbedding stores a vector for a chunk.
func (s *Store) SetEmbedding(_ context.Context, chunkID string, vec []float32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.idx.chunks[chunkID]
	if !ok {
		return domain.ErrNotFound
	}
	c.Embedding = append([]float32(nil), vec...)
	s.idx.chunks[chunkID] = c
	s.dirty = true
	return nil
}

// AllChunksWithEmbedding returns every embedded chunk in a repository.
func (s *Store) AllChunksWithEmbedding(_ context.Context, repositoryID string) ([]entity.Chunk, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []entity.Chunk
	for _, c := range s.idx.chunks {
		if c.RepositoryID == repositoryID && c.HasEmbedding() {
			out = append(out, c)
		}
	}
	return out, nil
}

// --- memindex helpers ------------------------------------------------------

// removeFile deletes a file and all entities scoped to it. Callers hold the
// write lock.
func (m *memindex) removeFile(fileID string) {
	f, ok := m.files[fileID]
	if ok {
		delete(m.fileByPath, f.RepositoryID+"\x00"+f.Path)
	}
	delete(m.files, fileID)
	for id := range m.symbolsByFile[fileID] {
		delete(m.symbols, id)
	}
	delete(m.symbolsByFile, fileID)
	for id := range m.refsByFile[fileID] {
		delete(m.refs, id)
	}
	delete(m.refsByFile, fileID)
	for id := range m.chunksByFile[fileID] {
		delete(m.chunks, id)
	}
	delete(m.chunksByFile, fileID)
}

// repoOfFile resolves the repository a file belongs to.
func (m *memindex) repoOfFile(fileID string) string {
	return m.files[fileID].RepositoryID
}

// clone deep-copies the index for transaction rollback.
func (m *memindex) clone() *memindex {
	c := newMemindex()
	for k, v := range m.repos {
		c.repos[k] = v
	}
	for k, v := range m.files {
		c.files[k] = v
	}
	for k, v := range m.fileByPath {
		c.fileByPath[k] = v
	}
	for k, v := range m.symbols {
		c.symbols[k] = v
	}
	for k, v := range m.refs {
		c.refs[k] = v
	}
	for k, v := range m.chunks {
		c.chunks[k] = v
	}
	c.symbolsByFile = cloneSetMap(m.symbolsByFile)
	c.refsByFile = cloneSetMap(m.refsByFile)
	c.chunksByFile = cloneSetMap(m.chunksByFile)
	for k, v := range m.edges {
		cp := make([]entity.Edge, len(v))
		copy(cp, v)
		c.edges[k] = cp
	}
	return c
}

func cloneSetMap(in map[string]map[string]struct{}) map[string]map[string]struct{} {
	out := make(map[string]map[string]struct{}, len(in))
	for k, set := range in {
		ns := make(map[string]struct{}, len(set))
		for id := range set {
			ns[id] = struct{}{}
		}
		out[k] = ns
	}
	return out
}

// --- persistence -----------------------------------------------------------

// snapshot is the serialisable form of the index: flat, exported slices that
// gob can encode. Reverse indexes are rebuilt on load rather than stored.
type snapshot struct {
	Repositories []entity.Repository
	Files        []entity.File
	Symbols      []entity.Symbol
	References   []entity.Reference
	Edges        []entity.Edge
	Chunks       []entity.Chunk
}

func (s *Store) save() error {
	snap := snapshot{}
	for _, r := range s.idx.repos {
		snap.Repositories = append(snap.Repositories, r)
	}
	for _, f := range s.idx.files {
		snap.Files = append(snap.Files, f)
	}
	for _, sym := range s.idx.symbols {
		snap.Symbols = append(snap.Symbols, sym)
	}
	for _, ref := range s.idx.refs {
		snap.References = append(snap.References, ref)
	}
	for _, edges := range s.idx.edges {
		snap.Edges = append(snap.Edges, edges...)
	}
	for _, c := range s.idx.chunks {
		snap.Chunks = append(snap.Chunks, c)
	}

	// Write to a temp file then rename, so a crash mid-write never corrupts the
	// existing snapshot.
	tmp := filepath.Join(s.dir, snapshotFile+".tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(f).Encode(&snap); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, snapshotFile))
}

func (s *Store) load() error {
	f, err := os.Open(filepath.Join(s.dir, snapshotFile))
	if err != nil {
		return err
	}
	defer f.Close()

	var snap snapshot
	if err := gob.NewDecoder(f).Decode(&snap); err != nil {
		return err
	}

	idx := newMemindex()
	for _, r := range snap.Repositories {
		idx.repos[r.ID] = r
	}
	for _, file := range snap.Files {
		idx.files[file.ID] = file
		idx.fileByPath[file.RepositoryID+"\x00"+file.Path] = file.ID
	}
	for _, sym := range snap.Symbols {
		idx.symbols[sym.ID] = sym
		addToSet(idx.symbolsByFile, sym.FileID, sym.ID)
	}
	for _, ref := range snap.References {
		idx.refs[ref.ID] = ref
		fileID := entity.ComputeFileID(ref.RepositoryID, ref.FilePath)
		addToSet(idx.refsByFile, fileID, ref.ID)
	}
	for _, e := range snap.Edges {
		idx.edges[e.RepositoryID] = append(idx.edges[e.RepositoryID], e)
	}
	for _, c := range snap.Chunks {
		idx.chunks[c.ID] = c
		addToSet(idx.chunksByFile, c.FileID, c.ID)
	}
	s.idx = idx
	return nil
}

func addToSet(m map[string]map[string]struct{}, key, id string) {
	set := m[key]
	if set == nil {
		set = map[string]struct{}{}
		m[key] = set
	}
	set[id] = struct{}{}
}

// Compile-time assertion that Store satisfies the full port.
var _ repository.Store = (*Store)(nil)
