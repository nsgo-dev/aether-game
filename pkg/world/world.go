// Package world defines the shared 640m x 640m deterministic four-biome
// open-world heightfield (Aethelgard / Windrise Continent, backed by NSGo
// Game's pkg/world3d.Heightmap), Sanctuary Town safe zone, 4 distinct biomes,
// 8 teleport waypoints / Aether Obelisks, 16 treasure chests, 12 collectible Skyseeds, 6 Gale updrafts, 4 town NPCs, and 24 wild monster camps + 2 roaming World Bosses. It has zero UI/GPU dependencies so server simulation and 3D rendering sample identical terrain heights.
package world

import (
	"math"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
)

const (
	// OverworldHalfExtent is half the playable width/depth of the 640m x 640m continent.
	OverworldHalfExtent float32 = 310.0
	// PlazaRadius is the radius of the stone paving in metres.
	PlazaRadius = 14.8
	// TownSafeRadius is the Sanctuary Town safe plaza radius around (0, 0).
	TownSafeRadius float32 = 16.5

	gridCols = 257
	gridRows = 257
	cellSize = float32(2.5) // 256 * 2.5 = 640m
)

// BiomeID identifies one of the four seamless continent biomes.
type BiomeID uint8

const (
	BiomeWindrise    BiomeID = 0 // Central lush Windrise meadow & Sanctuary Town
	BiomeDragonfrost BiomeID = 1 // NW/North high-altitude snowy peaks & frozen shrine
	BiomeAmberCanyon BiomeID = 2 // NE/East warm terracotta sandstone mesas & ancient ruins
	BiomeWetlands    BiomeID = 3 // South/SW shimmering Emerald Lake basin & sunken temple
)

// BiomeDef describes a named geographic region on the continent.
type BiomeDef struct {
	ID BiomeID
	// Key is the stable, persisted identifier of the biome (Profile.LastZone stores it); it never changes when the display name does.
	Key        string
	Name       string
	Subtitle   string
	CenterX    float32
	CenterZ    float32
	RevealWPID int // Waypoint index (Statue) that reveals this region's fog-of-war
}

// Biomes lists the four seamless open-world biomes.
var Biomes = [4]BiomeDef{
	{ID: BiomeWindrise, Key: "windrise", Name: "风起草原", Subtitle: "风车圣殿主城与绿野丘陵", CenterX: 0, CenterZ: 0, RevealWPID: 0},
	{ID: BiomeDragonfrost, Key: "dragonfrost", Name: "龙脊雪原", Subtitle: "极寒高海拔冰晶雪峰与冻土祭坛", CenterX: -145, CenterZ: -145, RevealWPID: 3},
	{ID: BiomeAmberCanyon, Key: "amber-canyon", Name: "琥珀峡谷", Subtitle: "赤岩丹霞高地与古岩巨像战场", CenterX: 165, CenterZ: -45, RevealWPID: 5},
	{ID: BiomeWetlands, Key: "emerald-wetlands", Name: "翡翠湖泽", Subtitle: "碧波大湖、栈桥群岛与沉没神庙", CenterX: 15, CenterZ: 175, RevealWPID: 7},
}

// BiomeByKey returns the biome whose Key is key.
func BiomeByKey(key string) (BiomeDef, bool) {
	for _, b := range Biomes {
		if b.Key == key {
			return b, true
		}
	}
	return BiomeDef{}, false
}

// WaypointDef describes an unlockable fast-travel anchor or Aether Obelisk.
type WaypointDef struct {
	ID              string
	Name            string
	Region          BiomeID
	IsStatue        bool
	X, Z            float32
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

// SkyseedDef describes a floating Skyseed collectible orb (+10 permanent Max Stamina).
type SkyseedDef struct {
	ID      string
	Name    string
	X, Y, Z float32 // Y is height offset above ground
}

// NPCDef and TownNPCs are defined in npc.go.

// MonsterCampDef describes an open-world monster or World Boss spawn point.
type MonsterCampDef struct {
	ID      string
	Name    string
	Kind    uint8 // 1=Slime, 2=RuinStalker, 3=VoidCaster, 4=WorldElite/WorldBoss
	Element uint8 // 1=Ember, 2=Frost, 3=Storm, 4=Gale
	// Level and MaxLevel are the camp's level range: each monster rolls its level in [Level, MaxLevel] when it spawns or respawns (CampLevelScale scales its health and damage for levels above Level). MaxHP, Damage, Gold and XP are the values at Level.
	Level    uint8
	MaxLevel uint8
	X, Z     float32
	MaxHP    float64
	Damage   float64
	Gold     int
	XP       int
	Shards   int
}

// IsWorldBossCamp reports whether camp is one of the open-world World Bosses. The ID decides, not the stats: field elites can have as much health as a boss.
func IsWorldBossCamp(camp MonsterCampDef) bool {
	return strings.HasPrefix(camp.ID, "worldboss-")
}

// WindCurrentDef describes a Gale updraft wind field that lifts gliding players upward.
type WindCurrentDef struct {
	ID         string
	Name       string
	X, Z       float32
	Radius     float32
	LiftHeight float32
}

// WindCurrents lists the 6 overworld Gale updraft columns across the continent.
var WindCurrents = []WindCurrentDef{
	{ID: "wind-cliff", Name: "风起高崖风场", X: -18, Z: -8, Radius: 4.5, LiftHeight: 15.0},
	{ID: "wind-lake", Name: "翡翠湖风场", X: -10, Z: 25, Radius: 4.2, LiftHeight: 13.0},
	{ID: "wind-ruins", Name: "古代遗迹风场", X: 30, Z: 15, Radius: 4.5, LiftHeight: 15.0},
	{ID: "wind-dragonfrost", Name: "龙脊冰谷风场", X: -120, Z: -110, Radius: 5.5, LiftHeight: 22.0},
	{ID: "wind-amber", Name: "琥珀绝壁风场", X: 145, Z: -85, Radius: 5.5, LiftHeight: 21.0},
	{ID: "wind-temple", Name: "沉没神庙风场", X: 65, Z: 155, Radius: 5.2, LiftHeight: 19.0},
}

// Waypoints lists the 8 overworld teleport anchors & Aether Obelisks.
// Indices 0..2 keep their original Windrise Plains coordinates for compatibility.
var Waypoints = []WaypointDef{
	{ID: "wp-sanctuary", Name: "圣殿广场以太方尖碑", Region: BiomeWindrise, IsStatue: true, X: -9.8, Z: 5.2, DefaultUnlocked: true},
	{ID: "wp-windcliff", Name: "风起高崖锚点", Region: BiomeWindrise, X: -36, Z: -24, DefaultUnlocked: false},
	{ID: "wp-ruins", Name: "古代遗迹锚点", Region: BiomeWindrise, X: 38, Z: 22, DefaultUnlocked: false},
	{ID: "wp-dragonfrost-statue", Name: "龙脊雪原以太方尖碑", Region: BiomeDragonfrost, IsStatue: true, X: -158, Z: -145, DefaultUnlocked: false},
	{ID: "wp-frost-ridge", Name: "寒霜峰顶锚点", Region: BiomeDragonfrost, X: -45, Z: -225, DefaultUnlocked: false},
	{ID: "wp-amber-statue", Name: "琥珀峡谷以太方尖碑", Region: BiomeAmberCanyon, IsStatue: true, X: 175, Z: -115, DefaultUnlocked: false},
	{ID: "wp-amber-mesa", Name: "赤岩古道锚点", Region: BiomeAmberCanyon, X: 215, Z: 55, DefaultUnlocked: false},
	{ID: "wp-wetlands-statue", Name: "翡翠神庙以太方尖碑", Region: BiomeWetlands, IsStatue: true, X: 95, Z: 188, DefaultUnlocked: false},
}

// Chests lists the 16 discoverable overworld treasure chests across all 4 biomes.
var Chests = []ChestDef{
	{ID: "chest-town-east", Name: "圣殿风铃宝箱", X: 20, Z: -4, Gold: 80, Shards: 4, ItemID: "health-potion"},
	{ID: "chest-cliff-west", Name: "风起高崖珍贵宝箱", X: -40, Z: -28, Gold: 140, Shards: 6, ItemID: "valkyrie-diadem"},
	{ID: "chest-lake-south", Name: "翡翠湖畔宝箱", X: -18, Z: 36, Gold: 110, Shards: 5, ItemID: "zephyr-amulet"},
	{ID: "chest-ruins-east", Name: "古代遗迹华丽宝箱", X: 44, Z: 26, Gold: 180, Shards: 8, ItemID: "knight-cuirass"},
	{ID: "chest-north-ridge", Name: "星辉岭秘宝", X: 14, Z: -46, Gold: 160, Shards: 7, ItemID: "celestial-girdle"},
	{ID: "chest-abyss-hollow", Name: "深渊林地宝箱", X: -44, Z: 24, Gold: 150, Shards: 6, ItemID: "radiant-aegis"},
	{ID: "chest-frost-gate", Name: "雪原入口宝箱", X: -95, Z: -92, Gold: 170, Shards: 7, ItemID: "frostfang-pauldrons"},
	{ID: "chest-frost-altar", Name: "龙脊冰晶华丽宝箱", X: -172, Z: -158, Gold: 260, Shards: 10, ItemID: "glacial-cuisses"},
	{ID: "chest-frost-summit", Name: "极寒峰顶秘藏", X: -52, Z: -240, Gold: 280, Shards: 12, ItemID: "starforged-gauntlets"},
	{ID: "chest-amber-arch", Name: "琥珀石门宝箱", X: 125, Z: -60, Gold: 185, Shards: 8, ItemID: "windstrider-boots"},
	{ID: "chest-amber-canyon", Name: "赤岩古战场华丽宝箱", X: 192, Z: -135, Gold: 270, Shards: 11, ItemID: "runic-vambraces"},
	{ID: "chest-amber-mesa", Name: "丹霞高台宝箱", X: 225, Z: 68, Gold: 220, Shards: 9, ItemID: "sunfire-band"},
	{ID: "chest-wetland-bridge", Name: "翡翠木桥宝箱", X: -55, Z: 135, Gold: 175, Shards: 7, ItemID: "starweave-robe"},
	{ID: "chest-lake-isle", Name: "碧波湖心岛珍贵宝箱", X: -65, Z: 175, Gold: 240, Shards: 10, ItemID: "seraphim-mantle"},
	{ID: "chest-sunken-shrine", Name: "沉没神庙华丽宝箱", X: 110, Z: 205, Gold: 290, Shards: 12, ItemID: "aether-grimoire"},
	{ID: "chest-south-cliff", Name: "南岸灯塔秘藏", X: -175, Z: 150, Gold: 210, Shards: 9, ItemID: "frostweave-mantle"},
}

// Skyseeds lists the 12 floating Skyseed collectibles scattered across the continent. Saves written before the rename keyed them by a legacy ID; pkg/progression maps those on restore.
var Skyseeds = []SkyseedDef{
	{ID: "skyseed-windmill", Name: "风车之巅灵种", X: -26, Y: 4.5, Z: -30},
	{ID: "skyseed-plaza-east", Name: "圣殿东崖灵种", X: 32, Y: 3.2, Z: -18},
	{ID: "skyseed-lake-pier", Name: "翡翠栈桥灵种", X: -16, Y: 3.5, Z: 36},
	{ID: "skyseed-ruins-altar", Name: "古遗迹祭坛灵种", X: 38, Y: 4.2, Z: 22},
	{ID: "skyseed-frost-pass", Name: "霜风隘口灵种", X: -115, Y: 4.0, Z: -102},
	{ID: "skyseed-frost-statue", Name: "龙脊冰峰灵种", X: -168, Y: 5.5, Z: -172},
	{ID: "skyseed-north-peak", Name: "极北雪冠灵种", X: -38, Y: 4.8, Z: -215},
	{ID: "skyseed-amber-gate", Name: "琥珀峡口灵种", X: 140, Y: 4.5, Z: -80},
	{ID: "skyseed-amber-pillar", Name: "赤岩天柱灵种", X: 195, Y: 5.2, Z: -120},
	{ID: "skyseed-east-mesa", Name: "丹霞绝顶灵种", X: 208, Y: 4.2, Z: 48},
	{ID: "skyseed-emerald-isle", Name: "翡翠湖心灵种", X: -60, Y: 3.8, Z: 168},
	{ID: "skyseed-sunken-temple", Name: "沉没神庙灵种", X: 98, Y: 5.0, Z: 195},
}

// TownNPCs are declared in npc.go with patrol routes and service metadata.

// MonsterCamps lists the 35 open-world camps (33 regular camps and field elites plus 2 World Bosses) across all 4 biomes.
//
// Levels are banded by distance from Sanctuary Town: the Windrise Plains around town hold Lv.1-7, the inner rings of the three outer biomes (about 130-170 m out) Lv.14-17, their middle rings (170-215 m) Lv.19-25 and their far rims (215 m and beyond) Lv.24-29, and both World Bosses sit at the Lv.30 cap. The outer camps' health, damage and rewards follow their level (roughly 60 + 38 x Lv health, 8 + 1.6 x Lv damage).
var MonsterCamps = []MonsterCampDef{
	// Windrise Plains (indices 0..9 preserved for compatibility)
	{ID: "mob-slime-e1", Name: "风史莱姆", Kind: 1, Element: 4, Level: 1, MaxLevel: 2, X: 22, Z: 6, MaxHP: 140, Damage: 12, Gold: 22, XP: 30, Shards: 1},
	{ID: "mob-slime-e2", Name: "火史莱姆", Kind: 1, Element: 1, Level: 2, MaxLevel: 3, X: 26, Z: 10, MaxHP: 150, Damage: 14, Gold: 24, XP: 32, Shards: 1},
	{ID: "mob-slime-w1", Name: "冰史莱姆", Kind: 1, Element: 2, Level: 2, MaxLevel: 3, X: -24, Z: 8, MaxHP: 150, Damage: 14, Gold: 24, XP: 32, Shards: 1},
	{ID: "mob-stalker-s1", Name: "遗迹巡逻兵", Kind: 2, Element: 0, Level: 3, MaxLevel: 4, X: 8, Z: 28, MaxHP: 240, Damage: 18, Gold: 38, XP: 48, Shards: 2},
	{ID: "mob-stalker-s2", Name: "遗迹突袭者", Kind: 2, Element: 3, Level: 3, MaxLevel: 4, X: -10, Z: 30, MaxHP: 240, Damage: 18, Gold: 38, XP: 48, Shards: 2},
	{ID: "mob-mage-w1", Name: "虚渊霜术士", Kind: 3, Element: 2, Level: 4, MaxLevel: 5, X: -34, Z: -16, MaxHP: 310, Damage: 24, Gold: 52, XP: 65, Shards: 3},
	{ID: "mob-mage-e1", Name: "虚渊炎术士", Kind: 3, Element: 1, Level: 4, MaxLevel: 5, X: 34, Z: -18, MaxHP: 310, Damage: 24, Gold: 52, XP: 65, Shards: 3},
	{ID: "mob-stalker-n1", Name: "星岭守卫", Kind: 2, Element: 3, Level: 4, MaxLevel: 5, X: 18, Z: -38, MaxHP: 280, Damage: 21, Gold: 45, XP: 58, Shards: 2},
	{ID: "mob-elite-ruins", Name: "翡翠遗迹精英", Kind: 4, Element: 2, Level: 6, MaxLevel: 7, X: 40, Z: 20, MaxHP: 520, Damage: 30, Gold: 95, XP: 120, Shards: 5},
	{ID: "mob-elite-cliff", Name: "风崖风暴巨像", Kind: 4, Element: 4, Level: 6, MaxLevel: 7, X: -38, Z: 20, MaxHP: 520, Damage: 30, Gold: 95, XP: 120, Shards: 5},

	// Dragonfrost Peaks (NW / North snowfield)
	{ID: "mob-frost-slime1", Name: "极寒冰史莱姆", Kind: 1, Element: 2, Level: 14, MaxLevel: 16, X: -98, Z: -96, MaxHP: 590, Damage: 30, Gold: 66, XP: 188, Shards: 2},
	{ID: "mob-frost-slime2", Name: "雪原冰史莱姆", Kind: 1, Element: 2, Level: 19, MaxLevel: 21, X: -125, Z: -132, MaxHP: 780, Damage: 38, Gold: 86, XP: 248, Shards: 3},
	{ID: "mob-frost-mage", Name: "龙脊虚渊霜术士", Kind: 3, Element: 2, Level: 22, MaxLevel: 24, X: -145, Z: -150, MaxHP: 900, Damage: 44, Gold: 98, XP: 284, Shards: 4},
	{ID: "mob-frost-guard", Name: "霜晶遗迹重机", Kind: 2, Element: 2, Level: 22, MaxLevel: 24, X: -60, Z: -195, MaxHP: 940, Damage: 43, Gold: 98, XP: 284, Shards: 4},
	{ID: "mob-frost-wyrmling", Name: "霜鳞幼龙", Kind: 2, Element: 2, Level: 23, MaxLevel: 25, X: -110, Z: -182, MaxHP: 970, Damage: 45, Gold: 102, XP: 296, Shards: 4},
	{ID: "mob-frost-oracle", Name: "冰穹先知", Kind: 3, Element: 2, Level: 26, MaxLevel: 28, X: -195, Z: -95, MaxHP: 1060, Damage: 50, Gold: 114, XP: 332, Shards: 5},
	{ID: "worldboss-frost", Name: "【世界首领】龙脊霜龙守卫", Kind: 4, Element: 2, Level: 30, MaxLevel: 30, X: -178, Z: -182, MaxHP: 6200, Damage: 62, Gold: 420, XP: 900, Shards: 16},

	// Amber Canyon (NE / East terracotta mesas)
	{ID: "mob-amber-slime1", Name: "炽岩火史莱姆", Kind: 1, Element: 1, Level: 14, MaxLevel: 16, X: 118, Z: -55, MaxHP: 590, Damage: 31, Gold: 66, XP: 188, Shards: 2},
	{ID: "mob-amber-mage", Name: "琥珀虚渊炎术士", Kind: 3, Element: 1, Level: 20, MaxLevel: 22, X: 158, Z: -98, MaxHP: 830, Damage: 41, Gold: 90, XP: 260, Shards: 4},
	{ID: "mob-amber-stalker1", Name: "赤岩古迹哨卫", Kind: 2, Element: 3, Level: 21, MaxLevel: 23, X: 198, Z: 38, MaxHP: 860, Damage: 42, Gold: 94, XP: 272, Shards: 4},
	{ID: "mob-amber-stalker2", Name: "丹霞雷霆哨兵", Kind: 2, Element: 3, Level: 26, MaxLevel: 28, X: 225, Z: 62, MaxHP: 1050, Damage: 50, Gold: 114, XP: 332, Shards: 5},
	{ID: "mob-amber-scorpion", Name: "赤砂巨蝎", Kind: 2, Element: 1, Level: 23, MaxLevel: 25, X: 150, Z: -150, MaxHP: 970, Damage: 45, Gold: 102, XP: 296, Shards: 4},
	{ID: "mob-amber-sentinel", Name: "丹崖石卫", Kind: 4, Element: 3, Level: 27, MaxLevel: 29, X: 250, Z: 0, MaxHP: 1700, Damage: 54, Gold: 150, XP: 420, Shards: 7},
	{ID: "worldboss-amber", Name: "【世界首领】琥珀古岩巨像", Kind: 4, Element: 1, Level: 30, MaxLevel: 30, X: 202, Z: -142, MaxHP: 6400, Damage: 64, Gold: 440, XP: 920, Shards: 16},

	// Emerald Wetlands & Sunken Temple (South / SW)
	{ID: "mob-wet-slime1", Name: "泽地雷史莱姆", Kind: 1, Element: 3, Level: 14, MaxLevel: 16, X: -45, Z: 128, MaxHP: 580, Damage: 30, Gold: 65, XP: 186, Shards: 2},
	{ID: "mob-wet-stalker", Name: "湖畔遗迹巡行者", Kind: 2, Element: 4, Level: 19, MaxLevel: 21, X: -72, Z: 160, MaxHP: 790, Damage: 39, Gold: 86, XP: 248, Shards: 3},
	{ID: "mob-wet-mage", Name: "沉没神庙祭司", Kind: 3, Element: 3, Level: 21, MaxLevel: 23, X: 82, Z: 178, MaxHP: 860, Damage: 42, Gold: 94, XP: 272, Shards: 4},
	{ID: "mob-wet-elite", Name: "神庙潮汐精英", Kind: 4, Element: 2, Level: 26, MaxLevel: 28, X: 112, Z: 208, MaxHP: 1650, Damage: 52, Gold: 145, XP: 400, Shards: 7},
	{ID: "mob-wet-reedstalker", Name: "苇荡伏猎者", Kind: 2, Element: 4, Level: 15, MaxLevel: 17, X: 20, Z: 135, MaxHP: 630, Damage: 32, Gold: 70, XP: 200, Shards: 2},
	{ID: "mob-wet-tidecaller", Name: "潮音唤灵师", Kind: 3, Element: 3, Level: 24, MaxLevel: 26, X: 40, Z: 215, MaxHP: 980, Damage: 47, Gold: 106, XP: 308, Shards: 4},

	// Sanctuary Rim Starter Mobs (just outside TownSafeRadius=16.5 in immediate player sightlines)
	{ID: "mob-starter-ne", Name: "风史莱姆", Kind: 1, Element: 4, Level: 1, MaxLevel: 1, X: 14.5, Z: -10.0, MaxHP: 110, Damage: 10, Gold: 20, XP: 35, Shards: 1},
	{ID: "mob-starter-nw", Name: "冰史莱姆", Kind: 1, Element: 2, Level: 1, MaxLevel: 1, X: -14.5, Z: -10.0, MaxHP: 110, Damage: 10, Gold: 20, XP: 35, Shards: 1},
	{ID: "mob-starter-e", Name: "火史莱姆", Kind: 1, Element: 1, Level: 1, MaxLevel: 2, X: 17.5, Z: 2.0, MaxHP: 115, Damage: 11, Gold: 22, XP: 38, Shards: 1},
	{ID: "mob-starter-w", Name: "雷史莱姆", Kind: 1, Element: 3, Level: 2, MaxLevel: 2, X: -17.5, Z: 2.0, MaxHP: 125, Damage: 12, Gold: 24, XP: 42, Shards: 1},
	{ID: "mob-starter-s", Name: "遗迹斥候", Kind: 2, Element: 0, Level: 2, MaxLevel: 3, X: 4.0, Z: 18.0, MaxHP: 175, Damage: 15, Gold: 32, XP: 55, Shards: 2},
}

// Enemy signature abilities (EnemyType.Ability): the special attack pkg/sim's monster AI winds up, telegraphs and resolves for every monster of the type.
const (
	AbilitySlimeLeap    = "slime-leap"    // leap onto a locked circle near the target
	AbilityShieldCleave = "shield-cleave" // single-target tank buster that sunders armor
	AbilityArcaneNova   = "arcane-nova"   // ground circle under the target that burns or chills
	AbilitySeismicSlam  = "seismic-slam"  // wide ring around the elite that sunders armor
	AbilityFrostBreath  = "frost-breath"  // cone of frost in front of the monster that chills
	AbilityBlizzard     = "blizzard"      // wide slow-landing ice storm under the target
	AbilityMagmaBurst   = "magma-burst"   // leap that leaves the landing circle burning
	AbilityVenomSting   = "venom-sting"   // locked single-target sting that poisons
	AbilityPounce       = "pounce"        // dash onto the target from range and strike
	AbilityTidalPulse   = "tidal-pulse"   // ring of water around the caster that knocks targets back
)

// EnemyType is one kind of non-boss open-world enemy: its name, home biome, signature ability, and the Kiln model it is drawn with (apps/client/resources/zones/world/enemies/<ID>.glb, sculpted from assets_src/enemies/<ID>.sculpt.yaml).
type EnemyType struct {
	ID      string
	Name    string
	Biome   BiomeID
	Ability string
}

// EnemyTypes lists every non-boss open-world enemy type; each biome has its own.
var EnemyTypes = []EnemyType{
	// Windrise Plains
	{ID: "gale-slime", Name: "风野史莱姆", Biome: BiomeWindrise, Ability: AbilitySlimeLeap},
	{ID: "ruin-scout", Name: "遗迹哨兵", Biome: BiomeWindrise, Ability: AbilityShieldCleave},
	{ID: "void-adept", Name: "虚渊术士", Biome: BiomeWindrise, Ability: AbilityArcaneNova},
	{ID: "storm-colossus", Name: "风暴巨像", Biome: BiomeWindrise, Ability: AbilitySeismicSlam},
	// Dragonfrost Peaks
	{ID: "rime-slime", Name: "霜晶史莱姆", Biome: BiomeDragonfrost, Ability: AbilitySlimeLeap},
	{ID: "rime-oracle", Name: "冰穹术士", Biome: BiomeDragonfrost, Ability: AbilityBlizzard},
	{ID: "frost-sentinel", Name: "霜晶重机", Biome: BiomeDragonfrost, Ability: AbilityShieldCleave},
	{ID: "frost-wyrmling", Name: "霜鳞幼龙", Biome: BiomeDragonfrost, Ability: AbilityFrostBreath},
	// Amber Canyon
	{ID: "magma-slime", Name: "炽岩史莱姆", Biome: BiomeAmberCanyon, Ability: AbilityMagmaBurst},
	{ID: "ember-adept", Name: "琥珀炎术士", Biome: BiomeAmberCanyon, Ability: AbilityArcaneNova},
	{ID: "canyon-sentry", Name: "赤岩哨卫", Biome: BiomeAmberCanyon, Ability: AbilityShieldCleave},
	{ID: "sand-scorpion", Name: "赤砂巨蝎", Biome: BiomeAmberCanyon, Ability: AbilityVenomSting},
	{ID: "mesa-golem", Name: "丹崖石卫", Biome: BiomeAmberCanyon, Ability: AbilitySeismicSlam},
	// Emerald Wetlands
	{ID: "marsh-slime", Name: "泽地史莱姆", Biome: BiomeWetlands, Ability: AbilitySlimeLeap},
	{ID: "reed-stalker", Name: "苇荡伏猎者", Biome: BiomeWetlands, Ability: AbilityPounce},
	{ID: "temple-priest", Name: "神庙祭司", Biome: BiomeWetlands, Ability: AbilityArcaneNova},
	{ID: "tide-caller", Name: "潮音唤灵师", Biome: BiomeWetlands, Ability: AbilityTidalPulse},
	{ID: "tide-warden", Name: "神庙潮汐精英", Biome: BiomeWetlands, Ability: AbilitySeismicSlam},
}

// campEnemyTypes assigns every non-boss camp of MonsterCamps (by camp ID) its EnemyTypes ID.
var campEnemyTypes = map[string]string{
	"mob-slime-e1": "gale-slime", "mob-slime-e2": "gale-slime", "mob-slime-w1": "gale-slime",
	"mob-starter-ne": "gale-slime", "mob-starter-nw": "gale-slime", "mob-starter-e": "gale-slime", "mob-starter-w": "gale-slime",
	"mob-stalker-s1": "ruin-scout", "mob-stalker-s2": "ruin-scout", "mob-stalker-n1": "ruin-scout", "mob-starter-s": "ruin-scout",
	"mob-mage-w1": "void-adept", "mob-mage-e1": "void-adept",
	"mob-elite-ruins": "storm-colossus", "mob-elite-cliff": "storm-colossus",
	"mob-frost-slime1": "rime-slime", "mob-frost-slime2": "rime-slime",
	"mob-frost-mage": "rime-oracle", "mob-frost-oracle": "rime-oracle",
	"mob-frost-guard":    "frost-sentinel",
	"mob-frost-wyrmling": "frost-wyrmling",
	"mob-amber-slime1":   "magma-slime",
	"mob-amber-mage":     "ember-adept",
	"mob-amber-stalker1": "canyon-sentry", "mob-amber-stalker2": "canyon-sentry",
	"mob-amber-scorpion":  "sand-scorpion",
	"mob-amber-sentinel":  "mesa-golem",
	"mob-wet-slime1":      "marsh-slime",
	"mob-wet-reedstalker": "reed-stalker", "mob-wet-stalker": "reed-stalker",
	"mob-wet-mage":       "temple-priest",
	"mob-wet-tidecaller": "tide-caller",
	"mob-wet-elite":      "tide-warden",
}

// EnemyTypeByID returns the EnemyTypes entry id.
func EnemyTypeByID(id string) (EnemyType, bool) {
	for _, t := range EnemyTypes {
		if t.ID == id {
			return t, true
		}
	}
	return EnemyType{}, false
}

// EnemyTypeOfCamp returns the enemy type of camp c; World Bosses have none.
func EnemyTypeOfCamp(c MonsterCampDef) (EnemyType, bool) {
	id, ok := campEnemyTypes[c.ID]
	if !ok {
		return EnemyType{}, false
	}
	return EnemyTypeByID(id)
}

// EnemyTypeOfName returns the enemy type of the camp named name, as a snapshot names a monster. Camps that share a name always share a type (TestEveryCampHasAnEnemyType).
func EnemyTypeOfName(name string) (EnemyType, bool) {
	for _, c := range MonsterCamps {
		if c.Name == name {
			return EnemyTypeOfCamp(c)
		}
	}
	return EnemyType{}, false
}

// CampLevelScale returns the health and damage multipliers a monster of camp c gets when it rolls level lvl: +6% health and +4% damage per level above c.Level. Levels at or below c.Level scale by 1.
func CampLevelScale(c MonsterCampDef, lvl uint8) (hpMult, dmgMult float64) {
	if lvl <= c.Level {
		return 1, 1
	}
	d := float64(lvl - c.Level)
	return 1 + 0.06*d, 1 + 0.04*d
}

// CampDistance returns the camp's horizontal distance from Sanctuary Town at (0, 0), the axis its level band follows.
func CampDistance(c MonsterCampDef) float32 {
	return float32(math.Hypot(float64(c.X), float64(c.Z)))
}

// BiomeWeights returns normalized smooth blend weights [Windrise, Dragonfrost, AmberCanyon, Wetlands] at (x, z).
func BiomeWeights(x, z float32) [4]float32 {
	// Distance from Sanctuary Town keeps the central 55m radius purely Windrise Plains.
	distSq := x*x + z*z
	if distSq <= 55.0*55.0 {
		return [4]float32{1, 0, 0, 0}
	}
	distCenter := float32(math.Sqrt(float64(distSq)))
	outer := smoothstep(55.0, 115.0, distCenter)

	// Dragonfrost: NW & North sector (x < -30 or z < -65, strongest around (-150, -150)).
	frost := outer * clamp01(smoothstep(-25.0, -110.0, x)*0.65+smoothstep(-55.0, -145.0, z)*0.85)
	// Amber Canyon: NE & East sector (x > 55 and z < 110).
	amber := outer * smoothstep(55.0, 130.0, x) * (1.0 - smoothstep(65.0, 145.0, z))
	// Emerald Wetlands: South sector (z > 65).
	wet := outer * smoothstep(65.0, 135.0, z)

	sumOther := frost + amber + wet
	wind := float32(1.0)
	if sumOther >= 1.0 {
		wind = 0
		inv := 1.0 / sumOther
		frost *= inv
		amber *= inv
		wet *= inv
	} else {
		wind = 1.0 - sumOther
	}
	return [4]float32{wind, frost, amber, wet}
}

// BiomeAt returns the dominant geographic BiomeDef at world coordinates (x, z).
func BiomeAt(x, z float32) BiomeDef {
	w := BiomeWeights(x, z)
	best := 0
	for i := 1; i < 4; i++ {
		if w[i] > w[best] {
			best = i
		}
	}
	return Biomes[best]
}

var (
	overworldHeightsOnce sync.Once
	overworldHeightsBase []float32
)

func cachedOverworldHeights() []float32 {
	overworldHeightsOnce.Do(func() {
		originX := -float32(gridCols-1) * cellSize * 0.5
		originZ := -float32(gridRows-1) * cellSize * 0.5
		heights := make([]float32, gridCols*gridRows)
		for r := range gridRows {
			z := originZ + float32(r)*cellSize
			row := r * gridCols
			for c := range gridCols {
				x := originX + float32(c)*cellSize
				heights[row+c] = evalOverworldHeight(x, z)
			}
		}
		overworldHeightsBase = heights
	})
	return overworldHeightsBase
}

// OverworldTerrain constructs the deterministic 640m x 640m four-biome continent heightmap.
func OverworldTerrain() *world3d.Heightmap {
	hm := world3d.NewHeightmap(gridCols, gridRows, cellSize, 1.0)
	hm.Origin = math3d.Vec3{
		X: -float32(gridCols-1) * cellSize * 0.5,
		Y: 0,
		Z: -float32(gridRows-1) * cellSize * 0.5,
	}
	copy(hm.Heights, cachedOverworldHeights())
	return hm
}

func evalOverworldHeight(x, z float32) float32 {
	distTownSq := x*x + z*z
	if distTownSq <= 15.0*15.0 {
		return 0
	}
	distTown := float32(math.Sqrt(float64(distTownSq)))
	// Flat carved Sanctuary Town plaza within 16m radius, smoothly blending outward.
	blend := smoothstep(15.0, 26.0, distTown)

	xf := float64(x)
	zf := float64(z)

	// Rolling base Windrise meadows.
	hills := 2.4*math.Sin(xf*0.045)*math.Cos(zf*0.042) +
		1.6*math.Sin((xf+zf)*0.072) +
		0.8*math.Cos((xf-zf)*0.11)

	// Local Windrise landmarks (preserved near Sanctuary Town).
	dx, dz := xf+36, zf+24
	cliff := 7.2 * math.Exp(-(dx*dx+dz*dz)/(2*16*16))

	dx, dz = xf-38, zf-22
	ruins := 4.4 * math.Exp(-(dx*dx+dz*dz)/(2*18*18))

	dx, dz = xf+16, zf-40
	smallLake := -3.8 * math.Exp(-(dx*dx+dz*dz)/(2*9.5*9.5))

	// Macro Biome 1: Dragonfrost alpine peaks rising dramatically in the NW & North.
	dx1, dz1 := xf+175, zf+175
	dx2, dz2 := xf+55, zf+230
	frostElev := 22.0*math.Exp(-(dx1*dx1+dz1*dz1)/(2*82*82)) +
		19.0*math.Exp(-(dx2*dx2+dz2*dz2)/(2*70*70)) +
		4.2*math.Sin(xf*0.025)*math.Sin(zf*0.028)

	// Macro Biome 2: Amber Canyon stepped red-rock mesas in the NE & East.
	mx1, mz1 := xf-185, zf+120
	mx2, mz2 := xf-215, zf-55
	amberRaw := 14.5*math.Exp(-(mx1*mx1+mz1*mz1)/(2*68*68)) +
		12.5*math.Exp(-(mx2*mx2+mz2*mz2)/(2*62*62))
	// Subtle canyon terracing for distinct mesa shelves.
	amberElev := amberRaw + 1.2*math.Sin(amberRaw*1.1)

	// Macro Biome 3: Emerald Wetlands wide lake basin + Sunken Temple raised island.
	lx, lz := xf+65, zf-170
	lakeD2 := lx*lx + lz*lz
	bigLake := -3.2 * math.Exp(-lakeD2/(2*52*52))
	lakeIsland := 4.4 * math.Exp(-lakeD2/(2*14*14))
	tx, tz := xf-98, zf-192
	templePlateau := 5.8 * math.Exp(-(tx*tx+tz*tz)/(2*28*28))

	// Outer continent mountain rim gently curving up near +/- 295m.
	rim := 0.0
	edgeDist := math.Max(math.Abs(xf), math.Abs(zf))
	if edgeDist > 265.0 {
		t := (edgeDist - 265.0) / 45.0
		rim = 16.0 * t * t
	}

	bw := BiomeWeights(x, z)
	macro := float64(bw[BiomeDragonfrost])*frostElev +
		float64(bw[BiomeAmberCanyon])*amberElev +
		float64(bw[BiomeWetlands])*(bigLake+lakeIsland+templePlateau)

	h := float32(hills+cliff+ruins+smallLake+macro+rim) * blend
	if h < -2.6 {
		h = -2.6
	}
	return districtTerrain(x, z, h+ridgeHeight(x, z))
}

// Local relief is part of the playable surface, including the stepped sandstone mesas and the saddle above the fjord.
var ridges = [...]struct{ x, z, rx, rz, height float32 }{
	{-121, 154, 29, 34, 26}, {-94, 126, 18, 23, 34}, {-67, 113, 18, 26, 18}, {-39, 124, 20, 27, 31}, {-22, 141, 12, 25, 18},
	{-39, -255, 24, 41, 24}, {-21, -282, 23, 28, 42}, {11, -276, 23, 19, 28}, {35, -250, 19, 33, 23},
	{-278, -155, 28, 38, 45}, {-249, -177, 24, 33, 55}, {-220, -184, 27, 28, 36}, {-197, -161, 19, 34, 48}, {-267, -109, 14, 20, 18},
	{178, -62, 20, 31, 19}, {194, -93, 17, 24, 37}, {235, -110, 27, 25, 22}, {263, -74, 23, 44, 29}, {249, -31, 13, 24, 21},
	{-226, 218, 16, 34, 21}, {-211, 181, 25, 19, 28}, {-174, 171, 24, 23, 15}, {-133, 199, 12, 21, 12},
	{-65, -60, 23, 27, 20}, {-18, -95, 31, 29, 31}, {26, -69, 21, 26, 18}, {78, -55, 26, 46, 22},
}

func ridgeHeight(x, z float32) float32 {
	var high float32
	for _, p := range ridges {
		u, v := (x-p.x)/p.rx, (z-p.z)/p.rz
		if u*u+v*v >= 1 {
			continue
		}
		noise := float32(.12*math.Sin(.82*float64(x)+.25*float64(z)) + .09*math.Cos(.72*float64(z)-.38*float64(x)))
		radius := float32(math.Sqrt(float64(u*u + v*v)))
		mass := (1 - radius) * (1 + noise)
		if p.x > 150 {
			mass = smoothstep(0, .6, mass)*.88 + mass*.12
		}
		high = max(high, p.height*mass)
	}
	return high
}

// DistrictAt returns the travel index for the local place name, or -1 outside a district.
func DistrictAt(x, z float32) int {
	for i := FirstDistrict; i < len(FastTravelSpots); i++ {
		s := FastTravelSpots[i]
		north := float32(38)
		if s.ID == "sun" {
			north = 50
		}
		if x >= s.X-29 && x <= s.X+29 && z >= s.Z-north && z <= s.Z+11 {
			return i
		}
	}
	return -1
}

// Shape the same height field for physics, the atlas and building foundations. Blend each terrace back into its surrounding biome.
func districtTerrain(x, z, h float32) float32 {
	for i := FirstDistrict; i < len(FastTravelSpots); i++ {
		s := FastTravelSpots[i]
		dx, dz := x-s.X, z-s.Z
		if dx < -45 || dx > 45 || dz < -55 || dz > 30 {
			continue
		}
		edge := max(-dx-25, dx-25, -dz-35, dz-10)
		pad := float32(0)
		switch s.ID {
		case "canal":
			// A north-facing inlet cut into the south shore. Both banks meet at the arrival quay.
			pad = .34
			if dz <= -30 {
				continue
			}
			bank := float32(math.Abs(float64(dx)))
			pad -= 2.74 * smoothstep(-2.5, -7.5, dz) * smoothstep(5, 2.4, bank)
			edge = max(edge, -2*(dz+20))
		case "shrine":
			pad = 16 + 3*smoothstep(-5, -15, dz) + 4*smoothstep(-20, -27, dz)
			pad += 6*smoothstep(7, 21, dx) + 2*smoothstep(-10, -20, dx)
		case "fjord":
			pad = 14 + 4*smoothstep(-13, -24, dx) + 2*smoothstep(17, 26, dx) + 5*smoothstep(-32, -44, dz)
			pad += .39 * float32(math.Sin(.39*float64(dx))*math.Sin(.26*float64(dz))) * smoothstep(4, 9, float32(math.Abs(float64(dx))))
		case "sun":
			pad = 6 + 1.7*smoothstep(10, 23, dx)*smoothstep(-22, -11, dz)
		case "azure":
			pad = 3.2 + 2*smoothstep(-4, -7.5, dx) + 3*smoothstep(-14, -16, dx) + 1.4*smoothstep(-24, -26, dz)
		default:
			continue
		}
		h += (pad - h) * (1 - smoothstep(0, 20, edge))
	}
	r := float32(math.Hypot(float64(x-azureBay.X), float64(z-azureBay.Z)))
	if r < azureBay.Radius+4 {
		coast := smoothstep(azureBay.Radius-9, azureBay.Radius+4, r)
		h = -2.5 + (h+2.5)*coast
	}
	return h
}

// GroundHeight returns the exact world Y elevation on hm at (x, z), falling back to 0.
func GroundHeight(hm *world3d.Heightmap, x, z float32) float32 {
	if hm == nil || hm.Cols < 2 || hm.Rows < 2 || hm.CellSize <= 0 {
		return 0
	}
	cols, rows := hm.Cols, hm.Rows
	heights := hm.Heights
	if len(heights) < cols*rows {
		return 0
	}
	var invCell float32
	if hm.CellSize == cellSize {
		invCell = 1.0 / cellSize
	} else {
		invCell = 1.0 / hm.CellSize
	}
	gx := (x - hm.Origin.X) * invCell
	gz := (z - hm.Origin.Z) * invCell
	maxC := float32(cols - 1)
	maxR := float32(rows - 1)
	if gx < 0 || gz < 0 || gx > maxC || gz > maxR || gx != gx || gz != gz {
		return 0
	}
	cx := int(gx)
	cz := int(gz)
	if cx >= cols-1 {
		cx = cols - 2
	}
	if cz >= rows-1 {
		cz = rows - 2
	}
	fx := gx - float32(cx)
	if fx < 0 {
		fx = 0
	} else if fx > 1 {
		fx = 1
	}
	fz := gz - float32(cz)
	if fz < 0 {
		fz = 0
	} else if fz > 1 {
		fz = 1
	}
	i0 := cz*cols + cx
	i1 := i0 + cols
	// BCE hint: i1+1 is the largest index accessed below.
	_ = heights[i1+1]
	h00 := heights[i0]
	h10 := heights[i0+1]
	h01 := heights[i1]
	h11 := heights[i1+1]
	var h float32
	if fx+fz <= 1 {
		h = (1-fx-fz)*h00 + fx*h10 + fz*h01
	} else {
		h = (1-fz)*h10 + (1-fx)*h01 + (fx+fz-1)*h11
	}
	return hm.Origin.Y + h*hm.HeightScale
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

func smoothstep(edge0, edge1, x float32) float32 {
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3 - 2*t)
}

// Both the relief map and terrain vertices sample these centre lines in world metres.
var roads = [][][2]float32{
	{{0, 0}, {-19, -17}, {-59, -25}, {-97, -68}, {-108, -108}, {-158, -145}, {-191, -125}, {-216, -96}, {-234, -102}, {-235, -115}},
	{{0, 0}, {16, -14}, {39, -32}, {68, -28}, {106, -62}, {119, -88}, {175, -115}},
	{{106, -62}, {139, -48}, {163, -25}, {201, -18}, {220, -35}, {220, -48}},
	{{39, -32}, {48, -73}, {31, -111}, {3, -148}, {-9, -187}, {0, -218}},
	{{0, 0}, {22, 19}, {41, 82}, {69, 105}, {90, 155}, {95, 188}},
	{{41, 82}, {-8, 111}, {-55, 135}},
	{{-8, 111}, {4, 151}, {-4, 188}, {-43, 217}, {-65, 210}, {-91, 228}, {-132, 251}, {-168, 247}, {-190, 230}},
}

// RoadWeight returns the terrain paving mask within four metres of a road centre line.
func RoadWeight(x, z float32) float32 {
	best := float32(16)
	for _, road := range roads {
		a := road[0]
		for _, b := range road[1:] {
			if x >= min(a[0], b[0])-4 && x <= max(a[0], b[0])+4 && z >= min(a[1], b[1])-4 && z <= max(a[1], b[1])+4 {
				best = min(best, distToSegmentSq(x, z, a[0], a[1], b[0], b[1]))
			}
			a = b
		}
	}
	return 1 - best/16
}

func distToSegmentSq(px, pz, ax, az, bx, bz float32) float32 {
	abx, abz := bx-ax, bz-az
	abLenSq := abx*abx + abz*abz
	if abLenSq <= 1e-6 {
		dx, dz := px-ax, pz-az
		return dx*dx + dz*dz
	}
	t := clamp01(((px-ax)*abx + (pz-az)*abz) / abLenSq)
	dx, dz := px-(ax+abx*t), pz-(az+abz*t)
	return dx*dx + dz*dz
}
