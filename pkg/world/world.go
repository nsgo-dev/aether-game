// Package world defines the shared 160m x 160m deterministic Windrise Plains
// open-world heightfield (backed by NSGo Game's pkg/world3d.Heightmap),
// Sanctuary Town safe zone, teleport waypoints, treasure chests, town NPCs,
// and wild monster camps. It has zero UI/GPU dependencies so server simulation
// and 3D rendering sample identical terrain heights.
package world

import (
	"math"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/world3d"
)

const (
	// OverworldHalfExtent is half the width/depth of the playable 160m x 160m overworld.
	OverworldHalfExtent float32 = 76.0
	// TownSafeRadius is the Sanctuary Town safe plaza radius around (0, 0).
	TownSafeRadius float32 = 15.0

	gridCols = 65
	gridRows = 65
	cellSize = float32(2.5) // 64 * 2.5 = 160m
)

// WaypointDef describes an unlockable fast-travel anchor in the overworld.
type WaypointDef struct {
	ID             string
	Name           string
	X, Z           float32
	DefaultUnlocked bool
}

// ChestDef describes a discoverable overworld treasure chest.
type ChestDef struct {
	ID     string
	Name   string
	X, Z   float32
	Gold   int
	Shards int
	ItemID string
}

// NPCDef describes an interactive Sanctuary Town NPC.
type NPCDef struct {
	ID       string
	Name     string
	YarnNode string
	ClassIdx uint8
	X, Z     float32
	Yaw      float32
}

// MonsterCampDef describes an open-world monster spawn point.
type MonsterCampDef struct {
	ID      string
	Name    string
	Kind    uint8 // 1=Slime, 2=RuinStalker, 3=AbyssMage, 4=WorldElite
	Element uint8 // 1=Pyro, 2=Cryo, 3=Electro, 4=Anemo
	X, Z    float32
	MaxHP   float64
	Damage  float64
	Gold    int
	XP      int
	Shards  int
}

// WindCurrentDef describes an Anemo updraft wind field that lifts gliding players skyward.
type WindCurrentDef struct {
	ID         string
	Name       string
	X, Z       float32
	Radius     float32
	LiftHeight float32
}

// WindCurrents lists the 3 overworld Anemo updraft columns across Windrise Plains.
var WindCurrents = []WindCurrentDef{
	{ID: "wind-cliff", Name: "风起高崖风场", X: -18, Z: -8, Radius: 4.5, LiftHeight: 15.0},
	{ID: "wind-lake", Name: "翡翠湖风场", X: -10, Z: 25, Radius: 4.2, LiftHeight: 13.0},
	{ID: "wind-ruins", Name: "古代遗迹风场", X: 30, Z: 15, Radius: 4.5, LiftHeight: 15.0},
}

// Waypoints lists the 3 overworld teleport anchors.
var Waypoints = []WaypointDef{
	{ID: "wp-sanctuary", Name: "圣殿广场锚点", X: -9.8, Z: 5.2, DefaultUnlocked: true},
	{ID: "wp-windcliff", Name: "风起高崖锚点", X: -36, Z: -24, DefaultUnlocked: false},
	{ID: "wp-ruins", Name: "翡翠遗迹锚点", X: 38, Z: 22, DefaultUnlocked: false},
}

// Chests lists the 6 discoverable overworld treasure chests.
var Chests = []ChestDef{
	{ID: "chest-town-east", Name: "圣殿风铃宝箱", X: 20, Z: -4, Gold: 80, Shards: 4, ItemID: "health-potion"},
	{ID: "chest-cliff-west", Name: "风起高崖珍贵宝箱", X: -40, Z: -28, Gold: 140, Shards: 6, ItemID: "skyward-blade"},
	{ID: "chest-lake-south", Name: "翡翠湖畔宝箱", X: -18, Z: 36, Gold: 110, Shards: 5, ItemID: "mana-potion"},
	{ID: "chest-ruins-east", Name: "古代遗迹华丽宝箱", X: 44, Z: 26, Gold: 180, Shards: 8, ItemID: "knight-cuirass"},
	{ID: "chest-north-ridge", Name: "星辉岭秘宝", X: 14, Z: -46, Gold: 160, Shards: 7, ItemID: "windsong-signet"},
	{ID: "chest-abyss-hollow", Name: "深渊林地宝箱", X: -44, Z: 24, Gold: 150, Shards: 6, ItemID: "celestial-staff"},
}

// TownNPCs lists the 4 interactive NPCs stationed in Sanctuary Town.
var TownNPCs = []NPCDef{
	{ID: "forgemaster", Name: "铸星工匠·瓦格纳", YarnNode: "Forgemaster", ClassIdx: 0, X: -5.8, Z: 3.0, Yaw: 0.9},
	{ID: "questkeeper", Name: "星谕使者·琴", YarnNode: "QuestKeeper", ClassIdx: 1, X: 5.8, Z: 3.0, Yaw: -0.9},
	{ID: "merchant", Name: "行商·凯瑟琳", YarnNode: "Merchant", ClassIdx: 2, X: -5.8, Z: -3.2, Yaw: 2.2},
	{ID: "dungeonguide", Name: "副本向导·迪卢克", YarnNode: "DungeonGuide", ClassIdx: 0, X: 5.8, Z: -3.2, Yaw: -2.2},
}

// MonsterCamps lists the 10 open-world roaming monsters outside Sanctuary Town.
var MonsterCamps = []MonsterCampDef{
	{ID: "mob-slime-e1", Name: "风史莱姆", Kind: 1, Element: 4, X: 22, Z: 6, MaxHP: 140, Damage: 12, Gold: 22, XP: 30, Shards: 1},
	{ID: "mob-slime-e2", Name: "火史莱姆", Kind: 1, Element: 1, X: 26, Z: 10, MaxHP: 150, Damage: 14, Gold: 24, XP: 32, Shards: 1},
	{ID: "mob-slime-w1", Name: "冰史莱姆", Kind: 1, Element: 2, X: -24, Z: 8, MaxHP: 150, Damage: 14, Gold: 24, XP: 32, Shards: 1},
	{ID: "mob-stalker-s1", Name: "遗迹巡逻兵", Kind: 2, Element: 0, X: 8, Z: 28, MaxHP: 240, Damage: 18, Gold: 38, XP: 48, Shards: 2},
	{ID: "mob-stalker-s2", Name: "遗迹突袭者", Kind: 2, Element: 3, X: -10, Z: 30, MaxHP: 240, Damage: 18, Gold: 38, XP: 48, Shards: 2},
	{ID: "mob-mage-w1", Name: "深渊冰法师", Kind: 3, Element: 2, X: -34, Z: -16, MaxHP: 310, Damage: 24, Gold: 52, XP: 65, Shards: 3},
	{ID: "mob-mage-e1", Name: "深渊火法师", Kind: 3, Element: 1, X: 34, Z: -18, MaxHP: 310, Damage: 24, Gold: 52, XP: 65, Shards: 3},
	{ID: "mob-stalker-n1", Name: "星岭守卫", Kind: 2, Element: 3, X: 18, Z: -38, MaxHP: 280, Damage: 21, Gold: 45, XP: 58, Shards: 2},
	{ID: "mob-elite-ruins", Name: "翡翠遗迹精英", Kind: 4, Element: 2, X: 40, Z: 20, MaxHP: 520, Damage: 30, Gold: 95, XP: 120, Shards: 5},
	{ID: "mob-elite-cliff", Name: "风崖风暴巨像", Kind: 4, Element: 4, X: -38, Z: 20, MaxHP: 520, Damage: 30, Gold: 95, XP: 120, Shards: 5},
}

// OverworldTerrain constructs the deterministic 160m x 160m Windrise Plains heightmap.
func OverworldTerrain() *world3d.Heightmap {
	hm := world3d.NewHeightmap(gridCols, gridRows, cellSize, 1.0)
	hm.Origin = math3d.Vec3{
		X: -float32(gridCols-1) * cellSize * 0.5,
		Y: 0,
		Z: -float32(gridRows-1) * cellSize * 0.5,
	}
	for r := range gridRows {
		z := hm.Origin.Z + float32(r)*cellSize
		for c := range gridCols {
			x := hm.Origin.X + float32(c)*cellSize
			hm.Heights[r*gridCols+c] = evalOverworldHeight(x, z)
		}
	}
	return hm
}

func evalOverworldHeight(x, z float32) float32 {
	distTown := float32(math.Hypot(float64(x), float64(z)))
	// Flat carved Sanctuary Town plaza within 16m radius, smoothly blending outward.
	blend := clamp01((distTown - 15.0) / 10.0)
	blend = blend * blend * (3 - 2*blend)

	xf := float64(x)
	zf := float64(z)
	hills := 2.4*math.Sin(xf*0.065)*math.Cos(zf*0.06) +
		1.5*math.Sin((xf+zf)*0.095) +
		0.8*math.Cos((xf-zf)*0.14)

	// Elevated Windcliff overlook in the northwest (-36, -24) for wind-gliding launches.
	cliffDist := math.Hypot(xf+36, zf+24)
	cliff := 7.2 * math.Exp(-(cliffDist*cliffDist)/(2*16*16))

	// Eastern ruins plateau around (38, 22).
	ruinsDist := math.Hypot(xf-38, zf-22)
	ruins := 4.4 * math.Exp(-(ruinsDist*ruinsDist)/(2*18*18))

	// Gentle southern Emerald Lake basin around (-16, 40) dipped slightly below 0.
	lakeDist := math.Hypot(xf+16, zf-40)
	lake := -1.4 * math.Exp(-(lakeDist*lakeDist)/(2*11*11))

	h := float32(hills+cliff+ruins+lake) * blend
	if h < -1.1 {
		h = -1.1
	}
	return h
}

// GroundHeight returns the exact world Y elevation on hm at (x, z), falling back to 0.
func GroundHeight(hm *world3d.Heightmap, x, z float32) float32 {
	if hm == nil {
		return 0
	}
	if y, ok := hm.HeightAt(x, z); ok {
		return y
	}
	return 0
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
