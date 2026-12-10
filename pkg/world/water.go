package world

import (
	"math"

	"github.com/nsgo-dev/game/pkg/world3d"
)

// WaterBodyDef describes a circular swimmable lake or pond shared between
// authoritative server physics and client 3D water plane rendering.
type WaterBodyDef struct {
	ID      string
	Name    string
	X, Z    float32
	Radius  float32
	Surface float32 // world Y height of the water surface
}

// WaterBodies lists the swimmable lakes in the open world (matching renderer.go water discs).
var WaterBodies = []WaterBodyDef{
	{ID: "water-emerald-pond", Name: "翡翠小湖", X: -16, Z: 40, Radius: 12.6, Surface: -0.32},
	{ID: "water-emerald-lake", Name: "翡翠大湖", X: -65, Z: 170, Radius: 52.0, Surface: -0.42},
}

// FastTravelSpot describes one of the 4 scenic continent fast-travel hubs
// accessible from the Quick-Teleport popover.
type FastTravelSpot struct {
	ID       string
	Name     string
	Subtitle string
	X, Z     float32
}

// FastTravelSpots lists the 4 primary continent teleport anchors covering
// Sanctuary Town, Swimming Lake, High-Altitude Peaks, and Canyon Mesas.
var FastTravelSpots = [4]FastTravelSpot{
	{ID: "ft-sanctuary", Name: "晨曦港圣殿", Subtitle: "主城喷泉广场 · 安全区", X: 0, Z: 4.5},
	{ID: "ft-emerald-lake", Name: "翡翠湖泳滩", Subtitle: "翡翠湖泽 · 可游泳与滑翔", X: -16, Z: 40},
	{ID: "ft-dragonfrost", Name: "龙脊雪峰", Subtitle: "高海拔冰峰 · 适合御空飞行", X: -150, Z: -140},
	{ID: "ft-amber-canyon", Name: "琥珀峡谷", Subtitle: "赤岩高地 · 古迹探索", X: 168, Z: -108},
}

// WaterSurfaceAt reports whether (x, z) lies inside a swimmable water body where
// the terrain dips below the water surface, returning surface Y and water depth.
func WaterSurfaceAt(hm *world3d.Heightmap, x, z float32) (surfaceY float32, depth float32, inWater bool) {
	groundY := GroundHeight(hm, x, z)
	for _, wb := range WaterBodies {
		if float32(math.Hypot(float64(x-wb.X), float64(z-wb.Z))) <= wb.Radius {
			d := wb.Surface - groundY
			if d > 0.05 {
				return wb.Surface, d, true
			}
		}
	}
	return 0, 0, false
}
