// Package config defines ContextOS's on-disk configuration and its loading
// rules. Configuration is optional: every field has a working default, so
// ContextOS runs with no config file at all. When present, the file lives at
// .contextos/config.json inside the repository and is plain JSON to keep the
// core dependency-free.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Dir is the per-repository directory that holds the index and configuration.
const Dir = ".contextos"

// FileName is the configuration file within Dir.
const FileName = "config.json"

// Config is the root configuration document.
type Config struct {
	// Version is the config schema version, for forward compatibility.
	Version int `json:"version"`
	// Name overrides the repository display name; empty uses the directory name.
	Name string `json:"name,omitempty"`

	Index      IndexConfig      `json:"index"`
	Embeddings EmbeddingsConfig `json:"embeddings"`
	Server     ServerConfig     `json:"server"`
}

// IndexConfig controls indexing behaviour.
type IndexConfig struct {
	// Concurrency caps parallel parsing; 0 means one worker per CPU.
	Concurrency int `json:"concurrency"`
	// Include and Exclude are additional path globs layered on the built-in
	// ignore rules.
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

// EmbeddingsConfig controls the optional semantic-search backend.
type EmbeddingsConfig struct {
	// Enabled turns on embedding generation and semantic ranking.
	Enabled bool `json:"enabled"`
	// Provider names the embedding backend (e.g. "ollama").
	Provider string `json:"provider"`
	// Model is the provider-specific model identifier.
	Model string `json:"model"`
	// Endpoint is the provider's base URL.
	Endpoint string `json:"endpoint"`
}

// ServerConfig holds default listen addresses for the servers.
type ServerConfig struct {
	RESTAddr string `json:"rest_addr"`
	GRPCAddr string `json:"grpc_addr"`
}

// Default returns a Config populated with sensible defaults.
func Default() Config {
	return Config{
		Version: 1,
		Index:   IndexConfig{Concurrency: 0},
		Embeddings: EmbeddingsConfig{
			Enabled:  false,
			Provider: "ollama",
			Model:    "nomic-embed-text",
			Endpoint: "http://localhost:11434",
		},
		Server: ServerConfig{
			RESTAddr: ":7420",
			GRPCAddr: ":7421",
		},
	}
}

// Path returns the configuration file path for a repository root.
func Path(root string) string { return filepath.Join(root, Dir, FileName) }

// Load reads the configuration for a repository root, returning defaults when no
// file exists. Unknown fields are ignored so newer files remain readable.
func Load(root string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(Path(root))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Save writes the configuration for a repository root, creating .contextos as
// needed. The file is written atomically via a temp-file rename.
func Save(root string, cfg Config) error {
	dir := filepath.Join(root, Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := Path(root) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, Path(root))
}

// Exists reports whether a configuration file is present for the root.
func Exists(root string) bool {
	_, err := os.Stat(Path(root))
	return err == nil
}
