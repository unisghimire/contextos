package entity

// File is an indexed source file within a repository. It records enough
// metadata to support incremental reindexing (via Hash) without re-reading or
// re-parsing files whose content has not changed.
type File struct {
	// ID is a stable identifier derived from the repository-relative path.
	ID string `json:"id"`

	// RepositoryID ties the file to its owning repository.
	RepositoryID string `json:"repository_id"`

	// Path is the repository-relative, slash-separated path. It is the natural
	// key for a file within a repository and is kept OS-independent so indexes
	// built on Windows and Linux compare equal.
	Path string `json:"path"`

	Language Language `json:"language"`

	// Hash is the hex-encoded content hash used to detect changes. When a
	// file's hash matches the stored value, the indexer skips it entirely.
	Hash string `json:"hash"`

	// Size is the file size in bytes.
	Size int64 `json:"size"`

	// Lines is the newline count plus one (the number of source lines).
	Lines uint32 `json:"lines"`

	// ModTime is the filesystem modification time in Unix nanoseconds, used as
	// a cheap pre-filter before falling back to hashing.
	ModTime int64 `json:"mod_time"`

	// SymbolCount is the number of top-level and nested symbols defined here,
	// maintained for fast repository statistics without a symbol scan.
	SymbolCount int `json:"symbol_count"`

	// Indexed marks whether the file was successfully parsed. A file may be
	// tracked (for change detection) yet unparsed if its language has no
	// registered parser.
	Indexed bool `json:"indexed"`
}

// ComputeFileID derives a File.ID from the repository ID and relative path.
func ComputeFileID(repositoryID, path string) string {
	return ComputeID(repositoryID, KindUnknown, path, 0)
}

// EnsureID populates the file's ID if unset.
func (f *File) EnsureID() {
	if f.ID == "" {
		f.ID = ComputeFileID(f.RepositoryID, f.Path)
	}
}
