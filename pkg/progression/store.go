package progression

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Store persists character ProfileSnapshots keyed by CanonicalName(name). Load falls back to the exact name for saves written before canonical keys existed; the next Save moves them under the canonical key.
type Store interface {
	Load(name string) (ProfileSnapshot, bool, error)
	Save(snap ProfileSnapshot) error
	List() ([]ProfileSnapshot, error)
	Delete(name string) error
}

// BatchStore is implemented by stores that can persist several character snapshots atomically: SaveBatch writes every snapshot or none of them. SaveQueue.EnqueueGroup uses it for writes that move value between characters (trades, mail and COD settlement), so a crash or a failed write can never persist one side without the other.
type BatchStore interface {
	SaveBatch(snaps []ProfileSnapshot) error
}

// MemoryStore is an in-memory Store safe for concurrent use across all targets
// including WebAssembly and tests.
type MemoryStore struct {
	mu   sync.RWMutex
	data map[string]ProfileSnapshot
	ext  *memoryAccounts // accounts, character ownership and sanctions (see accounts.go); created on first use
	// social holds guilds, auction listings and friend links (see social.go); created on first use
	social *memorySocial
	// auditLog is the append-only admin audit log (see audit.go), guarded by mu.
	auditLog []AuditEntry
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{data: make(map[string]ProfileSnapshot)}
}

// Load returns the saved snapshot for CanonicalName(name), falling back to the exact name.
func (m *MemoryStore) Load(name string) (ProfileSnapshot, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if snap, ok := m.data[CanonicalName(name)]; ok {
		return snap, true, nil
	}
	snap, ok := m.data[name]
	return snap, ok, nil
}

// Save stores snap under CanonicalName(snap.Name) and drops any legacy exact-name entry.
func (m *MemoryStore) Save(snap ProfileSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := CanonicalName(snap.Name)
	m.data[key] = snap
	if snap.Name != key {
		delete(m.data, snap.Name)
	}
	return nil
}

// SaveBatch stores every snapshot under one lock, or none of them when any snapshot is invalid (an empty name).
func (m *MemoryStore) SaveBatch(snaps []ProfileSnapshot) error {
	for i, snap := range snaps {
		if strings.TrimSpace(snap.Name) == "" {
			return fmt.Errorf("progression: batch entry %d has an empty name", i)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, snap := range snaps {
		key := CanonicalName(snap.Name)
		m.data[key] = snap
		if snap.Name != key {
			delete(m.data, snap.Name)
		}
	}
	return nil
}

// List returns all saved character snapshots sorted by name.
func (m *MemoryStore) List() ([]ProfileSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]ProfileSnapshot, 0, len(m.data))
	for _, snap := range m.data {
		out = append(out, snap)
	}
	slices.SortFunc(out, func(a, b ProfileSnapshot) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return out, nil
}

// Delete removes both the canonical and the exact-name entry for name.
func (m *MemoryStore) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, CanonicalName(name))
	delete(m.data, name)
	return nil
}

var (
	_ Store      = (*MemoryStore)(nil)
	_ BatchStore = (*MemoryStore)(nil)
)
