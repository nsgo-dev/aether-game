package sim

import (
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// HubAOI wraps netplay.GridInterest to partition large Sanctuary Hub populations
// across 2D (X, Z) spatial grid cells so each player only replicates nearby peers.
type HubAOI struct {
	grid   netplay.GridInterest
	focus  map[netplay.PeerID][2]float32
	states []netplay.EntityState
	scratch []netplay.EntityID
}

// NewHubAOI builds a spatial interest index with the given cell size (meters)
// and Chebyshev cell radius.
func NewHubAOI(cellSize float32, radius int) *HubAOI {
	if cellSize <= 0 {
		cellSize = 12.0
	}
	if radius < 0 {
		radius = 1
	}
	h := &HubAOI{
		focus: make(map[netplay.PeerID][2]float32),
	}
	h.grid = netplay.GridInterest{
		CellSize: cellSize,
		Radius:   radius,
		Focus: func(peer netplay.PeerID) (x, y float32, ok bool) {
			pos, exists := h.focus[peer]
			return pos[0], pos[1], exists
		},
	}
	return h
}

// PreparePlayers indexes every player's (X, Z) coordinates into the spatial grid.
func (h *HubAOI) PreparePlayers(players []protocol.PlayerSnapshot) {
	clear(h.focus)
	h.states = h.states[:0]
	for _, p := range players {
		h.focus[p.PeerID] = [2]float32{p.X, p.Z}
		h.states = append(h.states, netplay.EntityState{
			ID: netplay.EntityID(p.PeerID),
			X:  p.X,
			Y:  p.Z,
		})
	}
	h.grid.Prepare(h.states)
}

// VisiblePeers returns the PeerIDs within the observer's spatial AOI cells.
func (h *HubAOI) VisiblePeers(observer netplay.PeerID) []netplay.PeerID {
	h.scratch = h.grid.Query(observer, h.scratch[:0])
	out := make([]netplay.PeerID, len(h.scratch))
	for i, id := range h.scratch {
		out[i] = netplay.PeerID(id)
	}
	return out
}

// FilterPlayers returns only the players visible to observer under the indexed
// spatial grid, preserving input order.
func (h *HubAOI) FilterPlayers(observer netplay.PeerID, players []protocol.PlayerSnapshot) []protocol.PlayerSnapshot {
	h.scratch = h.grid.Query(observer, h.scratch[:0])
	if len(h.scratch) == 0 {
		return nil
	}
	visible := make(map[netplay.PeerID]struct{}, len(h.scratch))
	for _, id := range h.scratch {
		visible[netplay.PeerID(id)] = struct{}{}
	}
	out := make([]protocol.PlayerSnapshot, 0, len(h.scratch))
	for _, p := range players {
		if _, ok := visible[p.PeerID]; ok {
			out = append(out, p)
		}
	}
	return out
}
