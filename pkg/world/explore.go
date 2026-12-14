package world

import "math"

// Exploration grid: the 640 m x 640 m continent is divided into ExploreGridSize x ExploreGridSize square cells of ExploreCellMeters. A character explores a cell by coming within ExploreRevealRadius of any point of it; the server keeps one bit per cell in the character's save (progression.Profile.Explored) and the world map fogs every cell whose bit is still clear.
const (
	// ExploreGridSize is the number of exploration cells along each axis of the continent.
	ExploreGridSize = 32
	// ExploreCellMeters is the side length of one exploration cell in meters (ExploreGridSize * ExploreCellMeters = 640 m).
	ExploreCellMeters float32 = 20
	// ExploreRevealRadius is how close (in meters) a character has to come to a cell to explore it.
	ExploreRevealRadius float32 = 34
	// ExploreMaskBytes is the size of an exploration bitmask: one bit per cell, cell index cz*ExploreGridSize+cx, least significant bit first.
	ExploreMaskBytes = ExploreGridSize * ExploreGridSize / 8
	// ExploreCellCount is the total number of exploration cells.
	ExploreCellCount = ExploreGridSize * ExploreGridSize

	exploreOrigin float32 = -float32(ExploreGridSize) * ExploreCellMeters / 2
)

// ExploreMask is one character's explored cells, one bit per cell (see ExploreMaskBytes).
type ExploreMask [ExploreMaskBytes]byte

// ExploreCellAt returns the exploration cell containing world position (x, z); ok is false outside the continent.
func ExploreCellAt(x, z float32) (cx, cz int, ok bool) {
	fx := (x - exploreOrigin) / ExploreCellMeters
	fz := (z - exploreOrigin) / ExploreCellMeters
	if math.IsNaN(float64(fx)) || math.IsNaN(float64(fz)) || fx < 0 || fz < 0 {
		return 0, 0, false
	}
	cx, cz = int(fx), int(fz)
	if cx >= ExploreGridSize || cz >= ExploreGridSize {
		return 0, 0, false
	}
	return cx, cz, true
}

// ExploreCellIndex returns the bit index of cell (cx, cz) in an ExploreMask, or -1 outside the grid.
func ExploreCellIndex(cx, cz int) int {
	if cx < 0 || cz < 0 || cx >= ExploreGridSize || cz >= ExploreGridSize {
		return -1
	}
	return cz*ExploreGridSize + cx
}

// ExploreCellBounds returns the world-space rectangle of cell index idx: its minimum corner and the cell size.
func ExploreCellBounds(idx int) (minX, minZ float32) {
	cx, cz := idx%ExploreGridSize, idx/ExploreGridSize
	return exploreOrigin + float32(cx)*ExploreCellMeters, exploreOrigin + float32(cz)*ExploreCellMeters
}

// ExploreCellCenter returns the world-space center of cell index idx.
func ExploreCellCenter(idx int) (x, z float32) {
	minX, minZ := ExploreCellBounds(idx)
	return minX + ExploreCellMeters/2, minZ + ExploreCellMeters/2
}

// Has reports whether cell index idx is explored.
func (m *ExploreMask) Has(idx int) bool {
	if idx < 0 || idx >= ExploreCellCount {
		return false
	}
	return m[idx>>3]&(1<<(idx&7)) != 0
}

// Set marks cell index idx explored and reports whether it was new.
func (m *ExploreMask) Set(idx int) bool {
	if idx < 0 || idx >= ExploreCellCount || m.Has(idx) {
		return false
	}
	m[idx>>3] |= 1 << (idx & 7)
	return true
}

// Count returns how many cells are explored.
func (m *ExploreMask) Count() int {
	n := 0
	for _, b := range m {
		for ; b != 0; b &= b - 1 {
			n++
		}
	}
	return n
}

// Reveal marks every cell within radius r of (x, z) explored (a cell counts when its nearest point is within r) and returns how many cells were new. Positions outside the continent reveal the cells of the continent the circle still reaches.
func (m *ExploreMask) Reveal(x, z, r float32) int {
	if math.IsNaN(float64(x)) || math.IsNaN(float64(z)) || r < 0 {
		return 0
	}
	lo := func(v float32) int { return max(0, int(math.Floor(float64((v-r-exploreOrigin)/ExploreCellMeters)))) }
	hi := func(v float32) int {
		return min(ExploreGridSize-1, int(math.Floor(float64((v+r-exploreOrigin)/ExploreCellMeters))))
	}
	added := 0
	rr := r * r
	for cz := lo(z); cz <= hi(z); cz++ {
		for cx := lo(x); cx <= hi(x); cx++ {
			minX := exploreOrigin + float32(cx)*ExploreCellMeters
			minZ := exploreOrigin + float32(cz)*ExploreCellMeters
			nx := min(max(x, minX), minX+ExploreCellMeters)
			nz := min(max(z, minZ), minZ+ExploreCellMeters)
			dx, dz := x-nx, z-nz
			if dx*dx+dz*dz > rr {
				continue
			}
			if m.Set(cz*ExploreGridSize + cx) {
				added++
			}
		}
	}
	return added
}

// BiomeExplored returns, for each biome, how many cells whose center lies in it are explored and how many there are in total.
func (m *ExploreMask) BiomeExplored() (explored, total [len(Biomes)]int) {
	for idx := range ExploreCellCount {
		x, z := ExploreCellCenter(idx)
		b := BiomeAt(x, z).ID
		total[b]++
		if m.Has(idx) {
			explored[b]++
		}
	}
	return explored, total
}
