package progression

import (
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// RevealExplored marks the exploration cells within world.ExploreRevealRadius of (x, z) explored and returns how many were new. The server calls it as the character moves through the open world (sim.World.stepExploration); the result is saved with the profile.
func (p *Profile) RevealExplored(x, z float32) int {
	return p.Explored.Reveal(x, z, world.ExploreRevealRadius)
}

// ExploredCells returns how many exploration cells the character has explored.
func (p *Profile) ExploredCells() int {
	return p.Explored.Count()
}

// ExploredPayload returns the ExtTagExplored payload of the character's explored cells.
func (p *Profile) ExploredPayload() []byte {
	return protocol.AppendExplored(make([]byte, 0, protocol.ExploredMaskBytes), p.Explored[:])
}

// ExploredSnapshot returns the persisted form of the explored cells: nil when nothing is explored, else a copy of the bitmask.
func (p *Profile) ExploredSnapshot() []byte {
	if p.Explored == (world.ExploreMask{}) {
		return nil
	}
	out := make([]byte, world.ExploreMaskBytes)
	copy(out, p.Explored[:])
	return out
}

// restoreExplored loads a persisted bitmask; bytes past world.ExploreMaskBytes are ignored and a shorter mask leaves the remaining cells unexplored.
func (p *Profile) restoreExplored(mask []byte) {
	p.Explored = world.ExploreMask{}
	copy(p.Explored[:], mask)
}

// seedExploredV8 is the explored-cell bitmask a save written before exploration existed starts with: the cells around Sanctuary Town and around every waypoint the character had unlocked (including the default ones).
func seedExploredV8(snap ProfileSnapshot) []byte {
	var m world.ExploreMask
	copy(m[:], snap.Explored)
	m.Reveal(0, 0, world.ExploreRevealRadius)
	for _, wp := range world.Waypoints {
		if wp.DefaultUnlocked || snap.UnlockedWaypoints[wp.ID] {
			m.Reveal(wp.X, wp.Z, world.ExploreRevealRadius)
		}
	}
	return m[:]
}
