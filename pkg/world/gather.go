package world

// GatherKind classifies an overworld resource gathering node.
type GatherKind uint8

const (
	GatherOre     GatherKind = 0 // 采矿（星铁矿脉）
	GatherHerb    GatherKind = 1 // 采药（晨曦草丛）
	GatherFish    GatherKind = 2 // 垂钓（冰川鱼群）
	GatherEssence GatherKind = 3 // 灵材 / 狩猎（星光晶体与零件）
)

// GatherNodeDef describes one harvestable resource node in the overworld.
type GatherNodeDef struct {
	ID         string
	Name       string
	ZoneName   string
	Kind       GatherKind
	X, Z       float32
	ItemID     string
	BonusItem  string
	MinQty     int
	MaxQty     int
	ReqSkill   uint16
	SkillXP    int
}

// GatherNodes lists 12 harvestable resource nodes distributed across Dawnport
// Sanctuary and all 4 overworld biomes.
var GatherNodes = [12]GatherNodeDef{
	// Dawnport Harbor & Plaza (immediately reachable around spawn!)
	{ID: "node-ore-harbor", Name: "晨曦港 · 星铁矿脉", ZoneName: "晨曦港", Kind: GatherOre, X: 9.5, Z: 4.5, ItemID: "iron-ore", BonusItem: "aether-shard", MinQty: 3, MaxQty: 5, ReqSkill: 1, SkillXP: 24},
	{ID: "node-herb-plaza", Name: "圣泉花圃 · 晨曦草", ZoneName: "晨曦港", Kind: GatherHerb, X: -9.5, Z: 5.5, ItemID: "sunleaf-herb", BonusItem: "starlight-essence", MinQty: 3, MaxQty: 5, ReqSkill: 1, SkillXP: 24},
	{ID: "node-fish-pier", Name: "晨曦码头 · 银鱼群", ZoneName: "晨曦港", Kind: GatherFish, X: 12.5, Z: -4.0, ItemID: "frost-fish", BonusItem: "wild-meat", MinQty: 2, MaxQty: 4, ReqSkill: 1, SkillXP: 24},
	{ID: "node-gear-ruins", Name: "古钟遗迹 · 奥术零件", ZoneName: "晨曦港", Kind: GatherEssence, X: -11.5, Z: -5.5, ItemID: "arcane-gear", BonusItem: "starlight-essence", MinQty: 2, MaxQty: 4, ReqSkill: 1, SkillXP: 26},

	// Windrise Plains (风起原野)
	{ID: "node-herb-wind", Name: "风起草甸 · 晨曦草丛", ZoneName: "风起原野", Kind: GatherHerb, X: 28.0, Z: 14.0, ItemID: "sunleaf-herb", BonusItem: "wild-meat", MinQty: 3, MaxQty: 6, ReqSkill: 1, SkillXP: 28},
	{ID: "node-meat-plains", Name: "苍风猎场 · 霜原兽肉", ZoneName: "风起原野", Kind: GatherEssence, X: -26.0, Z: 18.0, ItemID: "wild-meat", BonusItem: "sunleaf-herb", MinQty: 3, MaxQty: 5, ReqSkill: 1, SkillXP: 28},

	// Emerald Glade (翡翠林地)
	{ID: "node-fish-glade", Name: "翡翠溪谷 · 冰川鱼点", ZoneName: "翡翠林地", Kind: GatherFish, X: -42.0, Z: -22.0, ItemID: "frost-fish", BonusItem: "sunleaf-herb", MinQty: 3, MaxQty: 5, ReqSkill: 2, SkillXP: 32},
	{ID: "node-essence-glade", Name: "古树灵脉 · 星光精粹", ZoneName: "翡翠林地", Kind: GatherEssence, X: -35.0, Z: -38.0, ItemID: "starlight-essence", BonusItem: "arcane-gear", MinQty: 2, MaxQty: 4, ReqSkill: 2, SkillXP: 36},

	// Frostpeak Ridge (寒霜雪岭)
	{ID: "node-ore-frost", Name: "龙脊冰崖 · 富星铁矿", ZoneName: "寒霜雪岭", Kind: GatherOre, X: 44.0, Z: -28.0, ItemID: "iron-ore", BonusItem: "gem-sapphire", MinQty: 4, MaxQty: 6, ReqSkill: 3, SkillXP: 38},
	{ID: "node-fish-ice", Name: "永冻冰湖 · 珍稀银鱼", ZoneName: "寒霜雪岭", Kind: GatherFish, X: 52.0, Z: -18.0, ItemID: "frost-fish", BonusItem: "wild-meat", MinQty: 4, MaxQty: 6, ReqSkill: 3, SkillXP: 38},

	// Astral Highlands (星陨高地)
	{ID: "node-gear-astral", Name: "星陨工坊 · 远古齿轮", ZoneName: "星陨高地", Kind: GatherEssence, X: 22.0, Z: -54.0, ItemID: "arcane-gear", BonusItem: "starlight-essence", MinQty: 3, MaxQty: 5, ReqSkill: 4, SkillXP: 44},
	{ID: "node-essence-astral", Name: "天穹星脉 · 纯净精粹", ZoneName: "星陨高地", Kind: GatherEssence, X: -18.0, Z: -58.0, ItemID: "starlight-essence", BonusItem: "aether-shard", MinQty: 3, MaxQty: 5, ReqSkill: 4, SkillXP: 48},
}
