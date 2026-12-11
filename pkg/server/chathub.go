package server

import (
	"sync"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// ChatHub routes chat beyond a single room: world chat to every online character, and party chat and whispers to named characters wherever they are. Share one instance across every Server of a process (as with NameLocks) so the WebSocket and UDP populations hear each other; a nil Config.Chat gives a Server a private hub.
type ChatHub struct {
	mu      sync.RWMutex
	members map[string]chatEndpoint
}

// chatEndpoint delivers raw MsgChat packets to one logged-in character.
type chatEndpoint struct {
	owner nameOwner
	send  func(raw []byte) bool
}

// NewChatHub returns an empty hub.
func NewChatHub() *ChatHub {
	return &ChatHub{members: make(map[string]chatEndpoint)}
}

// Online reports whether a character named name (compared canonically) is reachable through the hub.
func (h *ChatHub) Online(name string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.members[progression.CanonicalName(name)]
	return ok
}

// register makes the canonical character canon reachable through send while owner holds its name lock.
func (h *ChatHub) register(canon string, owner nameOwner, send func([]byte) bool) {
	h.mu.Lock()
	h.members[canon] = chatEndpoint{owner: owner, send: send}
	h.mu.Unlock()
}

// unregister removes canon only if owner still holds the registration, so a newer login of the same character keeps its own.
func (h *ChatHub) unregister(canon string, owner nameOwner) {
	h.mu.Lock()
	if cur, ok := h.members[canon]; ok && cur.owner == owner {
		delete(h.members, canon)
	}
	h.mu.Unlock()
}

// deliver sends raw to the character named name and reports whether it is online.
func (h *ChatHub) deliver(name string, raw []byte) bool {
	h.mu.RLock()
	ep, ok := h.members[progression.CanonicalName(name)]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	ep.send(raw)
	return true
}

// broadcast sends raw to every online character and returns how many it reached.
func (h *ChatHub) broadcast(raw []byte) int {
	h.mu.RLock()
	eps := make([]chatEndpoint, 0, len(h.members))
	for _, ep := range h.members {
		eps = append(eps, ep)
	}
	h.mu.RUnlock()
	for _, ep := range eps {
		ep.send(raw)
	}
	return len(eps)
}
