package server

import (
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// NameLocks is a mutex-protected registry that keeps each canonical character name online at most once. Share one instance across every Server fronting the same character store (e.g. the WebSocket and UDP listeners of one process) so a name cannot log in on both transports at once.
type NameLocks struct {
	mu     sync.Mutex
	owners map[string]nameOwner
}

// nameOwner identifies a lock holder; PeerIDs are only unique per transport, so the owning Server is part of the identity.
type nameOwner struct {
	server uint64
	peer   netplay.PeerID
}

var serverSeq atomic.Uint64

// NewNameLocks returns an empty registry.
func NewNameLocks() *NameLocks {
	return &NameLocks{owners: make(map[string]nameOwner)}
}

// Held reports whether name (compared by progression.CanonicalName) is currently locked by any peer.
func (l *NameLocks) Held(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.owners[progression.CanonicalName(name)]
	return ok
}

// acquire locks the canonical name for owner, succeeding when it is free or already held by owner.
func (l *NameLocks) acquire(canon string, owner nameOwner) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if cur, ok := l.owners[canon]; ok && cur != owner {
		return false
	}
	l.owners[canon] = owner
	return true
}

// release unlocks the canonical name only if owner still holds it.
func (l *NameLocks) release(canon string, owner nameOwner) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if cur, ok := l.owners[canon]; ok && cur == owner {
		delete(l.owners, canon)
	}
}
