// Package brand is the single source of truth for the tool's name and every
// value derived from it. No other package may repeat the name as a literal.
package brand

import (
	"os"
	"path/filepath"
)

const (
	// Name is the binary name, help text prefix, and cache directory name.
	Name = "depknot"
	// EnvPrefix is prepended to every environment variable the CLI reads.
	EnvPrefix = "DEPKNOT_"
	// RepoURL is the public source repository.
	RepoURL = "https://github.com/ernilambar/depknot"
)

// UserAgent returns the HTTP User-Agent sent to package registries.
func UserAgent(version string) string {
	return Name + "/" + version
}

// CacheDir returns the per-user cache directory. The caller is responsible for
// creating it.
func CacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, Name), nil
}

// Env reads an environment variable whose name is prefixed with EnvPrefix.
func Env(key string) string {
	return os.Getenv(EnvPrefix + key)
}
