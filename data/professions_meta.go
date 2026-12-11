package data

// Profession indices shared across protocol, progression, sim, and client UI.
const (
	ProfGathering     uint8 = 0 // 采集（采矿 / 采药 / 垂钓 / 灵材）
	ProfAlchemy       uint8 = 1 // 炼金（药剂与战斗合剂）
	ProfBlacksmithing uint8 = 2 // 锻造（武器、防具与以太碎片）
	ProfEngineering   uint8 = 3 // 工程（卷轴、炉石与精密装置）
	ProfCooking       uint8 = 4 // 烹饪（烤鱼、烤肉与星辉盛宴）
	ProfArtificing    uint8 = 5 // 附魔制造（宝石精炼与魔导工艺）
	ProfessionCount   uint8 = 6
)

// ProfessionMeta describes one of the 6 playable professions.
type ProfessionMeta struct {
	ID          uint8
	Key         string
	Name        string
	Tagline     string
	PassiveName string
	PassiveDesc string
	AccentRGB   uint32
}

// ProfessionCatalog defines all 6 professions in canonical index order.
var ProfessionCatalog = [ProfessionCount]ProfessionMeta{
	{
		ID:          ProfGathering,
		Key:         "gathering",
		Name:        "野外采集",
		Tagline:     "采矿 / 采药 / 垂钓 / 灵材",
		PassiveName: "丰饶直觉",
		PassiveDesc: "每级 +1% 采集双倍暴击（最高 +50%）并额外获得金币",
		AccentRGB:   0x15803d,
	},
	{
		ID:          ProfAlchemy,
		Key:         "alchemy",
		Name:        "炼金",
		Tagline:     "生命药剂 / 法力药剂 / 战斗合剂",
		PassiveName: "炼金精研",
		PassiveDesc: "每级 +4 最大生命、+2 最大法力",
		AccentRGB:   0x0f766e,
	},
	{
		ID:          ProfBlacksmithing,
		Key:         "blacksmithing",
		Name:        "锻造",
		Tagline:     "精炼碎片 / 利刃 / 胸甲 / 护手",
		PassiveName: "千锤百炼",
		PassiveDesc: "每级 +1.5 攻击强度，锻造高星装备有几率大成功",
		AccentRGB:   0xb45309,
	},
	{
		ID:          ProfEngineering,
		Key:         "engineering",
		Name:        "工程",
		Tagline:     "疾风卷轴 / 圣殿炉石 / 精密饰品",
		PassiveName: "奥术机巧",
		PassiveDesc: "每 5 级 +1% 暴击率、每 10 级 -1% 技能冷却",
		AccentRGB:   0x1d4ed8,
	},
	{
		ID:          ProfCooking,
		Key:         "cooking",
		Name:        "烹饪",
		Tagline:     "秘制烤鱼 / 蜂蜜烤肉 / 星辉盛宴",
		PassiveName: "食神滋养",
		PassiveDesc: "每级 +5 最大生命，每 10 级 +0.1 移动速度",
		AccentRGB:   0xc2410c,
	},
	{
		ID:          ProfArtificing,
		Key:         "artificing",
		Name:        "附魔制造",
		Tagline:     "元素宝石精炼 / 魔导工艺",
		PassiveName: "魔导工艺",
		PassiveDesc: "每级 +1% 元素反应增伤、+1 攻击强度",
		AccentRGB:   0x7c3aed,
	},
}

// ProfIngredient specifies one input material required by a profession recipe.
type ProfIngredient struct {
	ItemID string
	Count  int
}

// ProfessionRecipeDef defines one authoritative multi-profession crafting recipe.
type ProfessionRecipeDef struct {
	ID          string
	Profession  uint8
	Name        string
	Desc        string
	ReqLevel    uint16
	SkillXP     int
	GoldCost    int
	Inputs      []ProfIngredient
	OutputItem  string
	OutputCount int
}

// ProfessionRecipes holds all 20 recipes across Alchemy, Blacksmithing,
// Engineering, Cooking, and Artificing (4 recipes per crafting discipline).
var ProfessionRecipes = [20]ProfessionRecipeDef{
	// --- 炼金 (Alchemy, 0..3) ---
	{
		ID: "alch-health-potion", Profession: ProfAlchemy,
		Name: "调配 · 强效生命药剂 ×3", Desc: "以晨曦草蒸馏萃取，瞬间恢复 45% 最大生命",
		ReqLevel: 1, SkillXP: 25, GoldCost: 5,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 2}},
		OutputItem: "health-potion", OutputCount: 3,
	},
	{
		ID: "alch-mana-potion", Profession: ProfAlchemy,
		Name: "调配 · 强效法力药剂 ×3", Desc: "融合晨曦露珠与星尘，恢复 50% 最大法力",
		ReqLevel: 1, SkillXP: 25, GoldCost: 5,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 2}},
		OutputItem: "mana-potion", OutputCount: 3,
	},
	{
		ID: "alch-purify-draught", Profession: ProfAlchemy,
		Name: "炼制 · 星光净化药剂 ×2", Desc: "驱散一切负面减益并恢复双抗与体力",
		ReqLevel: 3, SkillXP: 38, GoldCost: 12,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 2}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "potion-purify", OutputCount: 2,
	},
	{
		ID: "alch-elixir-fury", Profession: ProfAlchemy,
		Name: "秘酿 · 狂战合剂 ×2", Desc: "5 分钟内提升 18% 伤害与 8% 暴击率（团本必备）",
		ReqLevel: 5, SkillXP: 52, GoldCost: 20,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 3}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "elixir-fury", OutputCount: 2,
	},

	// --- 锻造 (Blacksmithing, 4..7) ---
	{
		ID: "bs-aether-shards", Profession: ProfBlacksmithing,
		Name: "熔炼 · 以太强化碎片 ×4", Desc: "将星铁矿石高炉精炼为装备强化核心碎片",
		ReqLevel: 1, SkillXP: 28, GoldCost: 8,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 3}},
		OutputItem: "aether-shard", OutputCount: 4,
	},
	{
		ID: "bs-skyward-blade", Profession: ProfBlacksmithing,
		Name: "锻造 · 风穹利刃", Desc: "轻盈迅捷的稀有星铁长剑，可自用或上架拍卖行",
		ReqLevel: 2, SkillXP: 42, GoldCost: 20,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 4}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "skyward-blade", OutputCount: 1,
	},
	{
		ID: "bs-knight-cuirass", Profession: ProfBlacksmithing,
		Name: "锻造 · 骑士胸甲", Desc: "厚重圣殿精钢护胸，大幅提升前排最大生命",
		ReqLevel: 4, SkillXP: 50, GoldCost: 28,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 5}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "knight-cuirass", OutputCount: 1,
	},
	{
		ID: "bs-dragonscale-gauntlets", Profession: ProfBlacksmithing,
		Name: "精工 · 龙鳞战意护手", Desc: "史诗级精工护手，蕴含双倍暴击与重击工艺",
		ReqLevel: 6, SkillXP: 68, GoldCost: 45,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 6}, {ItemID: "starlight-essence", Count: 3}},
		OutputItem: "dragonscale-gauntlets", OutputCount: 1,
	},

	// --- 工程 (Engineering, 8..11) ---
	{
		ID: "eng-scroll-haste", Profession: ProfEngineering,
		Name: "装配 · 疾风迅捷卷轴 ×2", Desc: "3 分钟内提升 25% 移动速度与 10% 技能冷却缩减",
		ReqLevel: 1, SkillXP: 28, GoldCost: 8,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 2}, {ItemID: "iron-ore", Count: 1}},
		OutputItem: "scroll-haste", OutputCount: 2,
	},
	{
		ID: "eng-crystal-hearth", Profession: ProfEngineering,
		Name: "制造 · 圣殿回城炉石", Desc: "随时瞬间传送回晨曦港圣泉并回满生命与法力",
		ReqLevel: 2, SkillXP: 38, GoldCost: 15,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 2}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "crystal-hearth", OutputCount: 1,
	},
	{
		ID: "eng-elixir-aegis", Profession: ProfEngineering,
		Name: "调校 · 磐石护盾合剂 ×2", Desc: "以奥术力场核心制成的防护药剂，减伤 15% + 移速 12%",
		ReqLevel: 4, SkillXP: 48, GoldCost: 20,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 3}, {ItemID: "sunleaf-herb", Count: 2}},
		OutputItem: "elixir-aegis", OutputCount: 2,
	},
	{
		ID: "eng-phoenix-charm", Profession: ProfEngineering,
		Name: "精造 · 余烬凤羽护符", Desc: "融合精密齿轮与星光核心的高阶工程饰品",
		ReqLevel: 7, SkillXP: 75, GoldCost: 55,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 4}, {ItemID: "starlight-essence", Count: 3}},
		OutputItem: "phoenix-ember-charm", OutputCount: 1,
	},

	// --- 烹饪 (Cooking, 12..15) ---
	{
		ID: "cook-frostfish", Profession: ProfCooking,
		Name: "炙烤 · 秘制冰川银鱼 ×3", Desc: "鲜嫩多汁的冰川烤鱼，瞬间恢复 35% 生命与体力",
		ReqLevel: 1, SkillXP: 26, GoldCost: 4,
		Inputs:     []ProfIngredient{{ItemID: "frost-fish", Count: 2}},
		OutputItem: "cooked-frostfish", OutputCount: 3,
	},
	{
		ID: "cook-honey-roast", Profession: ProfCooking,
		Name: "慢炖 · 蜂蜜霜原烤肉 ×3", Desc: "香草慢烤霜原兽肉，恢复 45% 生命并振奋战意",
		ReqLevel: 2, SkillXP: 34, GoldCost: 8,
		Inputs:     []ProfIngredient{{ItemID: "wild-meat", Count: 2}, {ItemID: "sunleaf-herb", Count: 1}},
		OutputItem: "cooked-roast", OutputCount: 3,
	},
	{
		ID: "cook-starlight-feast", Profession: ProfCooking,
		Name: "烹制 · 星辉盛宴 ×2", Desc: "5 分钟每秒回血 +8，伤害与治疗提升 10%（开荒大餐）",
		ReqLevel: 4, SkillXP: 52, GoldCost: 18,
		Inputs:     []ProfIngredient{{ItemID: "frost-fish", Count: 2}, {ItemID: "wild-meat", Count: 2}, {ItemID: "sunleaf-herb", Count: 1}},
		OutputItem: "feast-starlight", OutputCount: 2,
	},
	{
		ID: "cook-astral-banquet", Profession: ProfCooking,
		Name: "御膳 · 极光团本盛宴 ×4", Desc: "注入星光精粹的大份团本星辉盛宴，性价比极高",
		ReqLevel: 7, SkillXP: 72, GoldCost: 30,
		Inputs:     []ProfIngredient{{ItemID: "frost-fish", Count: 3}, {ItemID: "wild-meat", Count: 3}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "feast-starlight", OutputCount: 4,
	},

	// --- 附魔制造 (Artificing, 16..19) ---
	{
		ID: "art-gem-ruby", Profession: ProfArtificing,
		Name: "切割 · 绯红红宝石", Desc: "镶嵌于装备插槽，显著提升攻击强度与暴击伤害",
		ReqLevel: 1, SkillXP: 32, GoldCost: 15,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 2}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "gem-ruby", OutputCount: 1,
	},
	{
		ID: "art-gem-sapphire", Profession: ProfArtificing,
		Name: "切割 · 蔚蓝蓝宝石", Desc: "镶嵌于装备插槽，扩展法力上限并加速技能冷却",
		ReqLevel: 2, SkillXP: 36, GoldCost: 18,
		Inputs:     []ProfIngredient{{ItemID: "frost-fish", Count: 2}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "gem-sapphire", OutputCount: 1,
	},
	{
		ID: "art-gem-emerald", Profession: ProfArtificing,
		Name: "切割 · 风翼翡翠", Desc: "镶嵌于装备插槽，强化最大生命与移动速度",
		ReqLevel: 4, SkillXP: 46, GoldCost: 22,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 3}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "gem-emerald", OutputCount: 1,
	},
	{
		ID: "art-gem-amethyst", Profession: ProfArtificing,
		Name: "精炼 · 星陨紫晶", Desc: "史诗级魔导宝石，大幅强化元素反应与暴击几率",
		ReqLevel: 6, SkillXP: 66, GoldCost: 38,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 3}, {ItemID: "starlight-essence", Count: 3}},
		OutputItem: "gem-amethyst", OutputCount: 1,
	},
}
