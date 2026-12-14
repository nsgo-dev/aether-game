package sim

import (
	"sync"
	"sync/atomic"
)

// opsMetrics holds the server-wide economy and anti-cheat gauges the rooms sharing one LiveOpsHub feed for /metrics: anti-cheat violations flagged on human players, and the gold (bag plus bank) held by the characters each room has seated, keyed by World so rooms of several Servers sharing the hub never collide on a room ID.
type opsMetrics struct {
	antiCheatFlags atomic.Uint64

	mu       sync.Mutex
	roomGold map[*World]roomGold
}

// roomGold is one room's last published economy sample.
type roomGold struct {
	gold    uint64
	players int
}

// AntiCheatFlags returns how many anti-cheat violations were flagged on human players since the hub was created.
func (h *LiveOpsHub) AntiCheatFlags() uint64 { return h.metrics.antiCheatFlags.Load() }

// GoldInCirculation returns the gold (bag and bank) held by every human character currently seated in a room sharing this hub, and how many characters that covers, as last published by each room (see World.PublishMetrics).
func (h *LiveOpsHub) GoldInCirculation() (gold uint64, players int) {
	m := &h.metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.roomGold {
		gold += s.gold
		players += s.players
	}
	return gold, players
}

// PublishMetrics samples this room's economy gauges into its LiveOpsHub. The server calls it about once per second from the room's match goroutine; it reads only this World's players.
func (w *World) PublishMetrics() {
	var sample roomGold
	for _, p := range w.players {
		if p.isBot || p.profile == nil {
			continue
		}
		sample.players++
		sample.gold += uint64(max(p.profile.Gold, 0)) + uint64(max(p.profile.BankGold, 0))
	}
	m := &w.ensureOpsHub().metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.roomGold == nil {
		m.roomGold = make(map[*World]roomGold)
	}
	m.roomGold[w] = sample
}

// ReleaseMetrics drops this room's economy sample from its LiveOpsHub; the server calls it when the room's match stops.
func (w *World) ReleaseMetrics() {
	m := &w.ensureOpsHub().metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.roomGold, w)
}
