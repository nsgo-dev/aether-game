//go:build !js

package progression

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// FileStore persists character profiles as atomic JSON files inside a directory.
type FileStore struct {
	dir string
	mu  sync.Mutex
}

// NewFileStore ensures dir exists and returns a FileStore backed by it.
func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("progression: mkdir %s: %w", dir, err)
	}
	return &FileStore{dir: dir}, nil
}

// Load reads the persisted snapshot for name if present.
func (f *FileStore) Load(name string) (ProfileSnapshot, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	raw, err := os.ReadFile(f.pathFor(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ProfileSnapshot{}, false, nil
		}
		return ProfileSnapshot{}, false, err
	}
	var snap ProfileSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: decode %s: %w", name, err)
	}
	return snap, true, nil
}

// Save atomically writes snap to disk via temp file + rename.
func (f *FileStore) Save(snap ProfileSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("progression: encode %s: %w", snap.Name, err)
	}
	dst := f.pathFor(snap.Name)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func (f *FileStore) pathFor(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	safe := b.String()
	if safe == "" {
		safe = "character"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return filepath.Join(f.dir, fmt.Sprintf("%s-%08x.json", safe, h.Sum32()))
}

var _ Store = (*FileStore)(nil)
