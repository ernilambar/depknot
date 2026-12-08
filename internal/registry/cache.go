package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"
)

// Cache stores registry responses by key. Get reports a cache hit only when
// the entry exists and has not expired.
type Cache interface {
	Get(key string) ([]byte, bool)
	Put(key string, data []byte) error
}

// DirCache is a file-backed Cache. Entries are stored under a hash of the key.
// A zero TTL means entries never expire.
type DirCache struct {
	dir string
	ttl time.Duration
	now func() time.Time
}

// NewDirCache creates dir if needed and returns a cache with the given TTL.
func NewDirCache(dir string, ttl time.Duration) (*DirCache, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	return &DirCache{dir: dir, ttl: ttl, now: time.Now}, nil
}

// Get returns the cached body for key.
func (c *DirCache) Get(key string) ([]byte, bool) {
	path := c.path(key)
	info, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	if c.ttl > 0 && c.now().Sub(info.ModTime()) > c.ttl {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}

// Put stores data for key, replacing any previous entry atomically.
func (c *DirCache) Put(key string, data []byte) error {
	path := c.path(key)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func (c *DirCache) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".json")
}
