package world

// GatherKind classifies an overworld resource gathering node.
type GatherKind uint8

const (
	GatherOre     GatherKind = 0 // 采矿（星铁矿脉）
	GatherHerb    GatherKind = 1 // 采药（晨曦草丛）
	GatherFish    GatherKind = 2 // 垂钓（冰川鱼群）
	GatherEssence GatherKind = 3 // 灵材 / 狩猎（星光晶体与零件）
)

// GatherSkill names the gathering profession that harvests a node; pkg/progression maps it to a profession index.
type GatherSkill uint8

const (
	GatherSkillMining    GatherSkill = 0 // 采矿：矿脉、星光晶簇与遗迹零件
	GatherSkillHerbalism GatherSkill = 1 // 采药：草丛与花圃
	GatherSkillFishing   GatherSkill = 2 // 渔猎：鱼群与猎场
)

// GatherRespawnMinSec and GatherRespawnMaxSec bound a harvested node's per-player respawn delay (GatherNodeDef.RespawnSec).
const (
	GatherRespawnMinSec = 60
	GatherRespawnMaxSec = 600
)

// GatherNodeDef describes one harvestable resource node in the overworld.
type GatherNodeDef struct {
	ID       string
	Name     string
	ZoneName string
	Kind     GatherKind
	// Skill is the gathering profession that harvests this node; ReqSkill is the minimum skill level in it.
	Skill     GatherSkill
	X, Z      float32
	ItemID    string
	BonusItem string
	MinQty    int
	MaxQty    int
	ReqSkill  uint16
	SkillXP   int
	// RespawnSec is how long the node stays harvested for the player who gathered it (GatherRespawnMinSec..GatherRespawnMaxSec); farther, higher-skill nodes take longer.
	RespawnSec int
}

// GatherNodes lists the 16 harvestable resource nodes: 6 around Dawnport Sanctuary and the Windrise Plains, 3 in Dragonfrost Peaks, 3 in Amber Canyon and 4 in the Emerald Wetlands. The array length is a constant because per-player respawn timers are sized by it, and it must stay at most 16 so the harvested mask fits the protocol's uint16. Higher-skill nodes sit farther from town, matching the camp level bands.
var GatherNodes = [16]GatherNodeDef{
	// Dawnport Harbor & Plaza (immediately reachable around spawn!)
	{ID: "node-ore-harbor", Name: "晨曦港 · 星铁矿脉", ZoneName: "晨曦港", Kind: GatherOre, Skill: GatherSkillMining, X: 9.5, Z: 4.5, ItemID: "iron-ore", BonusItem: "aether-shard", MinQty: 3, MaxQty: 5, ReqSkill: 1, SkillXP: 24, RespawnSec: 60},
	{ID: "node-herb-plaza", Name: "圣泉花圃 · 晨曦草", ZoneName: "晨曦港", Kind: GatherHerb, Skill: GatherSkillHerbalism, X: -9.5, Z: 5.5, ItemID: "sunleaf-herb", BonusItem: "starlight-essence", MinQty: 3, MaxQty: 5, ReqSkill: 1, SkillXP: 24, RespawnSec: 60},
	{ID: "node-fish-pier", Name: "晨曦码头 · 银鱼群", ZoneName: "晨曦港", Kind: GatherFish, Skill: GatherSkillFishing, X: 12.5, Z: -4.0, ItemID: "frost-fish", BonusItem: "wild-meat", MinQty: 2, MaxQty: 4, ReqSkill: 1, SkillXP: 24, RespawnSec: 60},
	{ID: "node-gear-ruins", Name: "古钟遗迹 · 奥术零件", ZoneName: "晨曦港", Kind: GatherEssence, Skill: GatherSkillMining, X: -11.5, Z: -5.5, ItemID: "arcane-gear", BonusItem: "starlight-essence", MinQty: 2, MaxQty: 4, ReqSkill: 1, SkillXP: 26, RespawnSec: 60},

	// Windrise Plains (风起原野)
	{ID: "node-herb-wind", Name: "风起草甸 · 晨曦草丛", ZoneName: "风起原野", Kind: GatherHerb, Skill: GatherSkillHerbalism, X: 28.0, Z: 14.0, ItemID: "sunleaf-herb", BonusItem: "wild-meat", MinQty: 3, MaxQty: 6, ReqSkill: 1, SkillXP: 28, RespawnSec: 75},
	{ID: "node-meat-plains", Name: "苍风猎场 · 霜原兽肉", ZoneName: "风起原野", Kind: GatherEssence, Skill: GatherSkillFishing, X: -26.0, Z: 18.0, ItemID: "wild-meat", BonusItem: "sunleaf-herb", MinQty: 3, MaxQty: 5, ReqSkill: 1, SkillXP: 28, RespawnSec: 75},

	// Emerald Wetlands (翡翠湖泽)
	{ID: "node-herb-marsh", Name: "泽兰苇荡 · 湿地草药", ZoneName: "翡翠湖泽", Kind: GatherHerb, Skill: GatherSkillHerbalism, X: 30.0, Z: 150.0, ItemID: "sunleaf-herb", BonusItem: "starlight-essence", MinQty: 4, MaxQty: 6, ReqSkill: 15, SkillXP: 46, RespawnSec: 150},
	{ID: "node-fish-lakeshore", Name: "翡翠湖岸 · 碧鳞鱼群", ZoneName: "翡翠湖泽", Kind: GatherFish, Skill: GatherSkillFishing, X: -20.0, Z: 145.0, ItemID: "frost-fish", BonusItem: "wild-meat", MinQty: 4, MaxQty: 6, ReqSkill: 15, SkillXP: 46, RespawnSec: 150},

	// Dragonfrost Peaks (龙脊雪原)
	{ID: "node-ore-frost", Name: "龙脊冰崖 · 富星铁矿", ZoneName: "龙脊雪原", Kind: GatherOre, Skill: GatherSkillMining, X: -120.0, Z: -160.0, ItemID: "iron-ore", BonusItem: "gem-sapphire", MinQty: 5, MaxQty: 7, ReqSkill: 40, SkillXP: 78, RespawnSec: 300},
	{ID: "node-fish-ice", Name: "永冻冰湖 · 珍稀银鱼", ZoneName: "龙脊雪原", Kind: GatherFish, Skill: GatherSkillFishing, X: -150.0, Z: -110.0, ItemID: "frost-fish", BonusItem: "wild-meat", MinQty: 5, MaxQty: 7, ReqSkill: 40, SkillXP: 78, RespawnSec: 300},

	// Amber Canyon (琥珀峡谷)
	{ID: "node-ore-amber", Name: "赤岩矿壁 · 琥珀星铁", ZoneName: "琥珀峡谷", Kind: GatherOre, Skill: GatherSkillMining, X: 150.0, Z: -80.0, ItemID: "iron-ore", BonusItem: "aether-shard", MinQty: 4, MaxQty: 7, ReqSkill: 25, SkillXP: 60, RespawnSec: 240},
	{ID: "node-gear-amber", Name: "古岩工坊 · 远古齿轮", ZoneName: "琥珀峡谷", Kind: GatherEssence, Skill: GatherSkillMining, X: 180.0, Z: -30.0, ItemID: "arcane-gear", BonusItem: "starlight-essence", MinQty: 3, MaxQty: 5, ReqSkill: 35, SkillXP: 70, RespawnSec: 270},

	// Outer rims: the highest-skill node of each outer biome.
	{ID: "node-herb-snowlotus", Name: "极寒峰顶 · 雪莲草", ZoneName: "龙脊雪原", Kind: GatherHerb, Skill: GatherSkillHerbalism, X: -170.0, Z: -195.0, ItemID: "sunleaf-herb", BonusItem: "starlight-essence", MinQty: 5, MaxQty: 8, ReqSkill: 60, SkillXP: 96, RespawnSec: 420},
	{ID: "node-herb-desert", Name: "丹霞石缝 · 砂生灵草", ZoneName: "琥珀峡谷", Kind: GatherHerb, Skill: GatherSkillHerbalism, X: 205.0, Z: -105.0, ItemID: "sunleaf-herb", BonusItem: "starlight-essence", MinQty: 4, MaxQty: 7, ReqSkill: 45, SkillXP: 84, RespawnSec: 360},
	{ID: "node-essence-temple", Name: "沉没神庙 · 纯净精粹", ZoneName: "翡翠湖泽", Kind: GatherEssence, Skill: GatherSkillMining, X: 90.0, Z: 190.0, ItemID: "starlight-essence", BonusItem: "aether-shard", MinQty: 3, MaxQty: 5, ReqSkill: 30, SkillXP: 66, RespawnSec: 300},
	{ID: "node-meat-marsh", Name: "沼泽猎场 · 泽地兽肉", ZoneName: "翡翠湖泽", Kind: GatherEssence, Skill: GatherSkillFishing, X: 60.0, Z: 165.0, ItemID: "wild-meat", BonusItem: "frost-fish", MinQty: 4, MaxQty: 6, ReqSkill: 25, SkillXP: 58, RespawnSec: 240},
}
