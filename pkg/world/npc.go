package world

import "math"

// NPCRole classifies a Sanctuary Town NPC's interactive service specialty.
type NPCRole uint8

const (
	NPCRoleForge    NPCRole = 0
	NPCRoleQuest    NPCRole = 1
	NPCRoleMerchant NPCRole = 2
	NPCRoleDungeon  NPCRole = 3
	NPCRoleTrainer  NPCRole = 4
	NPCRoleGuard    NPCRole = 5
	// NPCRoleOutpost is a story NPC stationed at a biome waypoint outside Sanctuary Town; outposts give and take back the regional main-story and side quests.
	NPCRoleOutpost NPCRole = 6
)

// NPCInteractRadius is the server-authoritative reach, in metres, for talking to an NPC and for accepting or turning in the quests it gives. The client shows its "press E" prompt at 4 m; the extra 2 m absorbs patrol movement and snapshot latency. A quest command sent from farther away is refused.
const NPCInteractRadius float32 = 6.0

// PatrolWaypoint defines one stop on a deterministic NPC or monster patrol loop.
type PatrolWaypoint struct {
	X, Z    float32
	WaitSec float32
}

// NPCDef describes an interactive Sanctuary Town NPC, optional patrol route,
// and visual wardrobe palette shared by simulation and 3D rendering.
type NPCDef struct {
	ID          string
	Name        string
	Title       string
	Badge       string
	Role        NPCRole
	YarnNode    string
	ClassIdx    uint8
	Gender      uint8 // 0=Female, 1=Male
	X, Z        float32
	Yaw         float32
	PatrolSpeed float32
	Patrol      []PatrolWaypoint
	HairHex     uint32
	TopHex      uint32
	SkirtHex    uint32
	CloakHex    uint32
	WeaponKind  string
}

// TownNPCs lists the 6 living Sanctuary Town NPCs and the 4 biome outpost NPCs (indices 0..3 preserve original layout). protocol.MaxNPCs (16) caps the list.
var TownNPCs = []NPCDef{
	{
		ID: "forgemaster", Name: "铸星工匠·铎恩", Title: "锻炉强化与星铸神兵锻造师", Badge: "锻造",
		Role: NPCRoleForge, YarnNode: "Forgemaster", ClassIdx: 0, Gender: 1,
		X: -5.8, Z: 3.0, Yaw: 0.9,
		HairHex: 0x8b6a4e, TopHex: 0x5c3a28, SkirtHex: 0x332620, CloakHex: 0x7c2d12, WeaponKind: "hammer",
	},
	{
		ID: "questkeeper", Name: "星谕使者·艾琳娜", Title: "风起大陆主线与悬赏任务官", Badge: "!",
		Role: NPCRoleQuest, YarnNode: "QuestKeeper", ClassIdx: 1, Gender: 0,
		X: 5.8, Z: 3.0, Yaw: -0.9,
		HairHex: 0xb9a6e8, TopHex: 0xf0e8d8, SkirtHex: 0x5b3f8c, CloakHex: 0x7c3aed, WeaponKind: "sword",
	},
	{
		ID: "merchant", Name: "行商·莉奥拉", Title: "补给商店 · 收购与回购", Badge: "商店",
		Role: NPCRoleMerchant, YarnNode: "Merchant", ClassIdx: 2, Gender: 0,
		X: -5.8, Z: -3.2, Yaw: 2.2,
		HairHex: 0x3b3d54, TopHex: 0x1f6e5c, SkirtHex: 0x184e43, CloakHex: 0x115e59, WeaponKind: "staff",
	},
	{
		ID: "dungeonguide", Name: "副本向导·伊斯特", Title: "团队秘境与高难挑战接引官", Badge: "秘境",
		Role: NPCRoleDungeon, YarnNode: "DungeonGuide", ClassIdx: 0, Gender: 1,
		X: 5.8, Z: -3.2, Yaw: -2.2,
		HairHex: 0x2f4f6f, TopHex: 0x262938, SkirtHex: 0x1a1c28, CloakHex: 0x1e3a5f, WeaponKind: "sword",
	},
	{
		ID: "classtrainer", Name: "职业导师·艾尔莎", Title: "技能进修 · 天赋洗点 · 专精转职", Badge: "导师",
		Role: NPCRoleTrainer, YarnNode: "ClassTrainer", ClassIdx: 1, Gender: 0,
		X: -2.6, Z: 7.2, Yaw: 0.45,
		HairHex: 0xdbe6f6, TopHex: 0x3730a3, SkirtHex: 0x1e1b4b, CloakHex: 0x4f46e5, WeaponKind: "staff",
	},
	{
		ID: "sanctuaryguard", Name: "圣殿巡逻队长·莱茵", Title: "晨曦港巡逻卫队 · 战备赐福", Badge: "巡逻",
		Role: NPCRoleGuard, YarnNode: "SanctuaryGuard", ClassIdx: 0, Gender: 1,
		X: 8.5, Z: 5.5, Yaw: 0.0,
		PatrolSpeed: 2.15,
		Patrol: []PatrolWaypoint{
			{X: 8.5, Z: 5.5, WaitSec: 2.0},
			{X: 8.8, Z: -4.2, WaitSec: 1.8},
			{X: 0.0, Z: -6.2, WaitSec: 2.2},
			{X: -8.8, Z: -4.2, WaitSec: 1.8},
			{X: -8.5, Z: 5.5, WaitSec: 2.0},
			{X: 0.0, Z: 10.6, WaitSec: 2.2},
		},
		HairHex: 0xc9d8eb, TopHex: 0xdbeafe, SkirtHex: 0x1e3a8a, CloakHex: 0x2563eb, WeaponKind: "sword",
	},
	// Biome outposts (indices 6..9): each stands beside the region's waypoint so the main story hands the player from one biome to the next.
	{
		ID: "plainsranger", Name: "草原巡林人·薇拉", Title: "风起高崖前哨 · 原野委托", Badge: "!",
		Role: NPCRoleOutpost, YarnNode: "PlainsRanger", ClassIdx: 2, Gender: 0,
		X: -40.5, Z: -23.0, Yaw: 2.4,
		HairHex: 0x7c5a3a, TopHex: 0x3f6212, SkirtHex: 0x365314, CloakHex: 0x4d7c0f, WeaponKind: "staff",
	},
	{
		ID: "frostwarden", Name: "霜境守望者·伯格", Title: "龙脊雪原前哨 · 雪原委托", Badge: "!",
		Role: NPCRoleOutpost, YarnNode: "FrostWarden", ClassIdx: 0, Gender: 1,
		X: -164.0, Z: -139.0, Yaw: -0.8,
		HairHex: 0xe2e8f0, TopHex: 0x334155, SkirtHex: 0x1e293b, CloakHex: 0x0c4a6e, WeaponKind: "hammer",
	},
	{
		ID: "canyonscholar", Name: "峡谷考古学者·赛琳", Title: "琥珀峡谷前哨 · 遗迹委托", Badge: "!",
		Role: NPCRoleOutpost, YarnNode: "CanyonScholar", ClassIdx: 1, Gender: 0,
		X: 181.0, Z: -109.0, Yaw: 0.6,
		HairHex: 0x9a3412, TopHex: 0xfef3c7, SkirtHex: 0x92400e, CloakHex: 0xb45309, WeaponKind: "staff",
	},
	{
		ID: "templekeeper", Name: "湖泽神庙守护者·奈欧", Title: "翡翠湖泽前哨 · 神庙委托", Badge: "!",
		Role: NPCRoleOutpost, YarnNode: "TempleKeeper", ClassIdx: 1, Gender: 1,
		X: 101.0, Z: 184.0, Yaw: 1.9,
		HairHex: 0x134e4a, TopHex: 0xecfeff, SkirtHex: 0x115e59, CloakHex: 0x0f766e, WeaponKind: "sword",
	},
}

// QuestReachRadius is how close (metres, horizontal) a player must come to a quest location for a reach objective to count.
const QuestReachRadius float32 = 8.0

// QuestLocation resolves a quest target id to its position on the continent: a waypoint (wp-*), a wind current (wind-*), a treasure chest (chest-*), a monster camp or world boss (mob-*, worldboss-*), a gather node (node-*) or a Town / outpost NPC by id or Yarn node. ok is false for ids that are not overworld places, such as dungeon encounter ids.
func QuestLocation(id string) (x, z float32, ok bool) {
	for _, w := range Waypoints {
		if w.ID == id {
			return w.X, w.Z, true
		}
	}
	for _, c := range WindCurrents {
		if c.ID == id {
			return c.X, c.Z, true
		}
	}
	for _, c := range Chests {
		if c.ID == id {
			return c.X, c.Z, true
		}
	}
	for _, c := range MonsterCamps {
		if c.ID == id {
			return c.X, c.Z, true
		}
	}
	for _, n := range GatherNodes {
		if n.ID == id {
			return n.X, n.Z, true
		}
	}
	for _, n := range TownNPCs {
		if n.ID == id || n.YarnNode == id {
			if len(n.Patrol) > 0 {
				return n.Patrol[0].X, n.Patrol[0].Z, true
			}
			return n.X, n.Z, true
		}
	}
	return 0, 0, false
}

// NPCIndexByYarnNode returns the TownNPCs index of the NPC whose dialogue node is node, or -1.
func NPCIndexByYarnNode(node string) int {
	for i, n := range TownNPCs {
		if n.YarnNode == node {
			return i
		}
	}
	return -1
}

// FindNPCByYarnNode looks up a TownNPC definition by its Yarn dialogue node name.
func FindNPCByYarnNode(node string) (NPCDef, bool) {
	for _, n := range TownNPCs {
		if n.YarnNode == node {
			return n, true
		}
	}
	return NPCDef{}, false
}

// MonsterPatrolRoute returns a deterministic 4-point patrol loop orbiting a wild
// monster camp while staying strictly outside Sanctuary TownSafeRadius and out of deep water.
func MonsterPatrolRoute(camp MonsterCampDef, seedIdx int) []PatrolWaypoint {
	radius := float32(4.2)
	waitBase := float32(1.8)
	switch camp.Kind {
	case 1: // Slime: nimble short-radius hop patrol
		radius = 3.8
		waitBase = 1.4
	case 2: // Ruin Stalker: methodical guard patrol
		radius = 5.6
		waitBase = 2.0
	case 3: // Void Caster: arcane perimeter sweep
		radius = 4.8
		waitBase = 2.2
	case 4: // World Elite / World Boss: commanding wide patrol
		radius = 6.4
		waitBase = 2.6
	}
	baseAngle := float64(seedIdx)*1.37 + 0.4
	pts := make([]PatrolWaypoint, 0, 4)
	for i := range 4 {
		ang := baseAngle + float64(i)*(math.Pi/2.0)
		px := camp.X + float32(math.Cos(ang))*radius
		pz := camp.Z + float32(math.Sin(ang))*radius
		// Keep patrol points outside Sanctuary Town safe radius.
		distTown := float32(math.Hypot(float64(px), float64(pz)))
		minTown := TownSafeRadius + 1.4
		if distTown < minTown {
			if distTown < 0.01 {
				px, pz = camp.X, camp.Z
			} else {
				scale := minTown / distTown
				px *= scale
				pz *= scale
			}
		}
		// Keep patrol points out of deep water bodies.
		for _, wb := range WaterBodies {
			wd := float32(math.Hypot(float64(px-wb.X), float64(pz-wb.Z)))
			if wd < wb.Radius-0.8 {
				px = camp.X
				pz = camp.Z
				break
			}
		}
		// Clamp inside playable continent bounds.
		limit := OverworldHalfExtent - 6.0
		if px > limit {
			px = limit
		} else if px < -limit {
			px = -limit
		}
		if pz > limit {
			pz = limit
		} else if pz < -limit {
			pz = -limit
		}
		pts = append(pts, PatrolWaypoint{
			X:       px,
			Z:       pz,
			WaitSec: waitBase + float32(i%2)*0.6,
		})
	}
	return pts
}
