package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const aoiFlatScanLimit = 64

type aoiFlatEntry struct {
	peer  netplay.PeerID
	cx    int32
	cz    int32
	valid bool
}

// HubAOI partitions large Sanctuary Hub populations across 2D (X, Z) spatial
// grid cells so each player only replicates nearby peers. For typical rooms
// (<= 64 players) it evaluates Chebyshev cell neighborhoods over a contiguous
// cache-friendly slice with zero map lookups; for massive hubs (> 64 players)
// it delegates to netplay.GridInterest.
type HubAOI struct {
	cellSize    float32
	invCell     float64
	radius      int64
	grid        netplay.GridInterest
	focus       map[netplay.PeerID][2]float32
	indexByPeer map[netplay.PeerID]int
	states      []netplay.EntityState
	scratch     []netplay.EntityID
	visStamp    []uint32
	gen         uint32
	flat        []aoiFlatEntry
	useFlat     bool
	allValid    bool
	allMutual   bool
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
		cellSize:    cellSize,
		invCell:     1.0 / float64(cellSize),
		radius:      int64(radius),
		focus:       make(map[netplay.PeerID][2]float32, 32),
		indexByPeer: make(map[netplay.PeerID]int, 32),
		flat:        make([]aoiFlatEntry, 0, aoiFlatScanLimit),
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

func aoiCellCoord32(v float32, invCell float64) (int32, bool) {
	fv := float64(v)
	if math.IsNaN(fv) || math.IsInf(fv, 0) {
		return 0, false
	}
	q := math.Floor(fv * invCell)
	if q < -2147483648.0 || q > 2147483647.0 {
		return 0, false
	}
	return int32(q), true
}

// PreparePlayers indexes every player's (X, Z) coordinates into the spatial grid.
func (h *HubAOI) PreparePlayers(players []protocol.PlayerSnapshot) {
	if len(players) <= aoiFlatScanLimit {
		h.useFlat = true
		if cap(h.flat) < len(players) {
			h.flat = make([]aoiFlatEntry, len(players))
		} else {
			h.flat = h.flat[:len(players)]
		}
		invCell := h.invCell
		allValid := true
		var minCX, maxCX, minCZ, maxCZ int32
		for i := range players {
			p := &players[i]
			cx, okX := aoiCellCoord32(p.X, invCell)
			cz, okZ := aoiCellCoord32(p.Z, invCell)
			ok := okX && okZ
			if !ok {
				allValid = false
			} else if i == 0 {
				minCX, maxCX = cx, cx
				minCZ, maxCZ = cz, cz
			} else {
				if cx < minCX {
					minCX = cx
				} else if cx > maxCX {
					maxCX = cx
				}
				if cz < minCZ {
					minCZ = cz
				} else if cz > maxCZ {
					maxCZ = cz
				}
			}
			h.flat[i] = aoiFlatEntry{
				peer:  p.PeerID,
				cx:    cx,
				cz:    cz,
				valid: ok,
			}
		}
		h.allValid = allValid
		h.allMutual = allValid && len(players) > 0 &&
			int64(maxCX)-int64(minCX) <= h.radius &&
			int64(maxCZ)-int64(minCZ) <= h.radius
		return
	}
	h.useFlat = false
	h.allMutual = false
	clear(h.focus)
	clear(h.indexByPeer)
	h.states = h.states[:0]
	if cap(h.visStamp) < len(players) {
		h.visStamp = make([]uint32, len(players))
	} else {
		h.visStamp = h.visStamp[:len(players)]
	}
	for i := range players {
		p := &players[i]
		h.focus[p.PeerID] = [2]float32{p.X, p.Z}
		h.indexByPeer[p.PeerID] = i
		h.states = append(h.states, netplay.EntityState{
			ID: netplay.EntityID(p.PeerID),
			X:  p.X,
			Y:  p.Z,
		})
	}
	h.grid.Prepare(h.states)
}

func (h *HubAOI) findFlatObserver(observer netplay.PeerID) (aoiFlatEntry, bool) {
	for i := range h.flat {
		if h.flat[i].peer == observer {
			return h.flat[i], true
		}
	}
	return aoiFlatEntry{}, false
}

// VisiblePeers returns the PeerIDs within the observer's spatial AOI cells.
func (h *HubAOI) VisiblePeers(observer netplay.PeerID) []netplay.PeerID {
	if h.useFlat {
		obs, ok := h.findFlatObserver(observer)
		if !ok || !obs.valid {
			return nil
		}
		r := h.radius
		minCX := int64(obs.cx) - r
		minCZ := int64(obs.cz) - r
		span := uint64(r) * 2
		out := make([]netplay.PeerID, 0, len(h.flat))
		for i := range h.flat {
			e := h.flat[i]
			if e.valid && uint64(int64(e.cx)-minCX) <= span && uint64(int64(e.cz)-minCZ) <= span {
				out = append(out, e.peer)
			}
		}
		return out
	}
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
	return h.FilterPlayersInto(nil, observer, players)
}

// AllMutuallyVisible reports whether every indexed player is within AOI range of
// every other indexed player, allowing callers to broadcast a single encoded snapshot.
func (h *HubAOI) AllMutuallyVisible() bool {
	return h.allMutual
}

// FilterPlayersInto appends only the players visible to observer into dst,
// preserving input order and reusing dst's backing array with zero map allocations.
func (h *HubAOI) FilterPlayersInto(dst []protocol.PlayerSnapshot, observer netplay.PeerID, players []protocol.PlayerSnapshot) []protocol.PlayerSnapshot {
	if h.useFlat {
		obs, ok := h.findFlatObserver(observer)
		if !ok || !obs.valid {
			return dst[:0]
		}
		n := min(len(players), len(h.flat))
		if h.allMutual {
			if dst == nil {
				out := make([]protocol.PlayerSnapshot, n)
				copy(out, players[:n])
				return out
			}
			return append(dst[:0], players[:n]...)
		}
		r := h.radius
		minCX := int64(obs.cx) - r
		minCZ := int64(obs.cz) - r
		span := uint64(r) * 2
		flat := h.flat[:n]
		if dst == nil {
			cnt := 0
			for i := range flat {
				e := flat[i]
				if e.valid && uint64(int64(e.cx)-minCX) <= span && uint64(int64(e.cz)-minCZ) <= span {
					cnt++
				}
			}
			dst = make([]protocol.PlayerSnapshot, 0, cnt)
		} else {
			dst = dst[:0]
		}
		// Copy contiguous visible runs in bulk to amortize large PlayerSnapshot memmoves.
		runStart := -1
		if h.allValid {
			for i := range flat {
				e := flat[i]
				if uint64(int64(e.cx)-minCX) <= span && uint64(int64(e.cz)-minCZ) <= span {
					if runStart < 0 {
						runStart = i
					}
				} else if runStart >= 0 {
					dst = append(dst, players[runStart:i]...)
					runStart = -1
				}
			}
		} else {
			for i := range flat {
				e := flat[i]
				if e.valid && uint64(int64(e.cx)-minCX) <= span && uint64(int64(e.cz)-minCZ) <= span {
					if runStart < 0 {
						runStart = i
					}
				} else if runStart >= 0 {
					dst = append(dst, players[runStart:i]...)
					runStart = -1
				}
			}
		}
		if runStart >= 0 {
			dst = append(dst, players[runStart:n]...)
		}
		return dst
	}
	h.scratch = h.grid.Query(observer, h.scratch[:0])
	if len(h.scratch) == 0 {
		return dst[:0]
	}
	// Fast path: when all indexed players are visible, return the slice directly if dst is empty.
	if len(h.scratch) == len(players) && dst == nil {
		out := make([]protocol.PlayerSnapshot, len(players))
		copy(out, players)
		return out
	}
	h.gen++
	if h.gen == 0 {
		clear(h.visStamp)
		h.gen = 1
	}
	gen := h.gen
	for _, id := range h.scratch {
		if idx, ok := h.indexByPeer[netplay.PeerID(id)]; ok && idx < len(h.visStamp) {
			h.visStamp[idx] = gen
		}
	}
	if cap(dst) < len(h.scratch) {
		dst = make([]protocol.PlayerSnapshot, 0, len(h.scratch))
	} else {
		dst = dst[:0]
	}
	for i := range players {
		if i < len(h.visStamp) && h.visStamp[i] == gen {
			dst = append(dst, players[i])
		}
	}
	return dst
}
