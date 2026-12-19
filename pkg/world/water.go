package world

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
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

var azureBay = WaterBodyDef{ID: "water-azure", Name: "蓝穹湾", X: -160, Z: 215, Radius: 26, Surface: -.24}

// WaterBodies supplies the surface and footprint for both swimming and rendering.
var WaterBodies = []WaterBodyDef{
	{ID: "water-emerald-pond", Name: "翡翠小湖", X: -16, Z: 40, Radius: 12.6, Surface: -0.32},
	{ID: "water-emerald-lake", Name: "翡翠大湖", X: -65, Z: 170, Radius: 52.0, Surface: -0.42},
	azureBay,
}

// FastTravelSpot describes a server-authoritative destination in the travel menu.
type FastTravelSpot struct {
	ID       string
	Name     string
	Subtitle string
	X, Z     float32
}

// FirstDistrict follows the four original destinations referenced by quest data.
const FirstDistrict = 4

// FastTravelSpots uses stable command indices. Append new destinations at the end.
var FastTravelSpots = [...]FastTravelSpot{
	{ID: "ft-sanctuary", Name: "晨曦港圣殿", Subtitle: "主城喷泉广场 · 安全区", X: 0, Z: 4.5},
	{ID: "ft-emerald-lake", Name: "翡翠湖泳滩", Subtitle: "翡翠湖泽 · 可游泳与滑翔", X: -16, Z: 40},
	{ID: "ft-dragonfrost", Name: "龙脊雪峰", Subtitle: "高海拔冰峰 · 适合御空飞行", X: -150, Z: -140},
	{ID: "ft-amber-canyon", Name: "琥珀峡谷", Subtitle: "赤岩高地 · 古迹探索", X: 168, Z: -108},
	{ID: "canal", Name: "烟雨水巷", Subtitle: "中国 · 江南水乡", X: -65, Z: 210},
	{ID: "shrine", Name: "千灯山寺", Subtitle: "日本 · 樱林参道", X: 0, Z: -220},
	{ID: "fjord", Name: "松雪谷", Subtitle: "挪威 · 北境木屋", X: -235, Z: -115},
	{ID: "sun", Name: "日轮古城", Subtitle: "埃及 · 沙海神殿", X: 220, Z: -35},
	{ID: "azure", Name: "蓝穹湾", Subtitle: "希腊 · 白城海湾", X: -190, Z: 230},
}

// WaterSurfaceAt reports whether (x, z) lies inside a swimmable water body where
// the terrain dips below the water surface, returning surface Y and water depth.
func WaterSurfaceAt(hm *world3d.Heightmap, x, z float32) (surfaceY float32, depth float32, inWater bool) {
	groundY := GroundHeight(hm, x, z)
	for _, wb := range WaterBodies {
		if float32(math.Hypot(float64(x-wb.X), float64(z-wb.Z))) <= wb.Radius {
			d := wb.Surface - groundY
			if d > 0.05 {
				// A solid crossing supersedes the water below it for movement and map sampling.
				if deck, hit := DistrictRoof(hm, x, z); hit && deck >= wb.Surface {
					return 0, 0, false
				}
				return wb.Surface, d, true
			}
		}
	}
	return 0, 0, false
}
