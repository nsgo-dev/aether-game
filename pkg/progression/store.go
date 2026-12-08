package progression

import "sync"

// Store persists character ProfileSnapshots keyed by character name.
type Store interface {
	Load(name string) (ProfileSnapshot, bool, error)
	Save(snap ProfileSnapshot) error
}

// MemoryStore is an in-memory Store safe for concurrent use across all targets
// including WebAssembly and tests.
type MemoryStore struct {
	mu   sync.RWMutex
	data map[string]ProfileSnapshot
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{data: make(map[string]ProfileSnapshot)}
}

// Load returns the saved snapshot for name, if present.
func (m *MemoryStore) Load(name string) (ProfileSnapshot, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snap, ok := m.data[name]
	return snap, ok, nil
}

// Save stores snap under snap.Name.
func (m *MemoryStore) Save(snap ProfileSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[snap.Name] = snap
	return nil
}

var _ Store = (*MemoryStore)(nil)
