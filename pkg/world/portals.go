package world

import "math"

// DistrictPortal is a walk-through gate. District identifies its design on both ends. Destination indexes FastTravelSpots, just like the map travel buttons.
type DistrictPortal struct {
	X, Z, Yaw             float32
	District, Destination int
}

// The west arc leaves the northern dungeon portals, town spawn and central fountain clear. Return gates face their arrival points from the southeast.
var DistrictPortals = func() []DistrictPortal {
	arc := [][2]float32{{-11.25, -10.55}, {-11.55, -5.65}, {-11.7, 1.1}, {-9.1, 8.75}, {-4.7, 11.9}}
	gates := make([]DistrictPortal, 0, 2*len(arc))
	for i, p := range arc {
		idx := FirstDistrict + i
		s := FastTravelSpots[idx]
		gates = append(gates,
			DistrictPortal{X: p[0], Z: p[1], Yaw: float32(math.Atan2(float64(-p[0]), float64(-p[1]))), District: idx, Destination: idx},
			DistrictPortal{X: s.X + 3.5, Z: s.Z + 4.5, Yaw: float32(math.Atan2(-3.5, -4.5)), District: idx, Destination: 0},
		)
	}
	return gates
}()
