package data

// Profession indices shared across protocol, progression, sim, and client UI. Three gathering professions (Mining, Herbalism, Fishing) feed five crafting professions. Index 0 was the single "Gathering" skill before v5 saves; it is Mining now, and ProfGathering stays as its alias.
const (
	ProfMining        uint8 = 0 // 采矿（矿脉、星光晶簇与遗迹零件）
	ProfGathering     uint8 = ProfMining
	ProfAlchemy       uint8 = 1 // 炼金（药剂与战斗合剂）
	ProfBlacksmithing uint8 = 2 // 锻造（武器、防具与以太碎片）
	ProfEngineering   uint8 = 3 // 工程（卷轴、归乡石与精密装置）
	ProfCooking       uint8 = 4 // 烹饪（烤鱼、烤肉与星辉盛宴）
	ProfArtificing    uint8 = 5 // 附魔制造（宝石精炼与魔导工艺）
	ProfHerbalism     uint8 = 6 // 采药（草丛与花圃）
	ProfFishing       uint8 = 7 // 渔猎（鱼群与猎场）
	ProfessionCount   uint8 = 8
	// ProfessionViewSlots is how many professions protocol.ProfessionView carries in its fixed arrays; the rest travel in protocol.ExtTagProfessions.
	ProfessionViewSlots = 6
)

// GatheringProfessions lists the gathering professions; every other profession crafts.
var GatheringProfessions = [3]uint8{ProfMining, ProfHerbalism, ProfFishing}

// IsGatheringProfession reports whether idx is a gathering profession.
func IsGatheringProfession(idx uint8) bool {
	return idx == ProfMining || idx == ProfHerbalism || idx == ProfFishing
}

// Skill-up chance by how far a profession's skill is above the recipe's or node's required skill (the "gap"): the action always teaches below SkillUpOrangeGap, usually below SkillUpYellowGap, rarely below SkillUpGreenGap, and never from there on (gray). A failed roll grants no profession XP; the craft or harvest itself still succeeds.
const (
	SkillUpOrangeGap = 10
	SkillUpYellowGap = 25
	SkillUpGreenGap  = 40

	SkillUpYellowPct = 60
	SkillUpGreenPct  = 25
)

// SkillUpChancePct returns the percent chance that an action requiring reqSkill teaches a character at skill level skill.
func SkillUpChancePct(skill, reqSkill uint16) int {
	if skill < reqSkill {
		return 0
	}
	switch gap := int(skill - reqSkill); {
	case gap < SkillUpOrangeGap:
		return 100
	case gap < SkillUpYellowGap:
		return SkillUpYellowPct
	case gap < SkillUpGreenGap:
		return SkillUpGreenPct
	default:
		return 0
	}
}

// ProfessionSpecDef describes one selectable specialization branch for a profession.
type ProfessionSpecDef struct {
	ID   uint8 // 1 = Branch A, 2 = Branch B
	Name string
	Desc string
}

// ProfessionMeta describes one of the 6 playable professions.
type ProfessionMeta struct {
	ID          uint8
	Key         string
	Name        string
	Tagline     string
	PassiveName string
	PassiveDesc string
	AccentRGB   uint32
	Specs       [2]ProfessionSpecDef
}

// ProfessionCatalog defines all 8 professions in canonical index order.
var ProfessionCatalog = [ProfessionCount]ProfessionMeta{
	{
		ID:          ProfMining,
		Key:         "gathering",
		Name:        "采矿",
		Tagline:     "星铁矿脉 / 星光晶簇 / 遗迹零件",
		PassiveName: "丰饶直觉",
		PassiveDesc: "每级 +1% 采集双倍暴击（最高 +50%）并额外获得金币",
		AccentRGB:   0x15803d,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "丰饶勘探", Desc: "采集双倍暴击 +12%，每次采集额外产出 +1 原料"},
			{ID: 2, Name: "秘宝寻踪", Desc: "采集金币 +50%，必定额外触发稀有副产物掉落"},
		},
	},
	{
		ID:          ProfAlchemy,
		Key:         "alchemy",
		Name:        "炼金",
		Tagline:     "药剂 / 战斗合剂 / 奥能转化",
		PassiveName: "炼金精研",
		PassiveDesc: "每级 +4 最大生命、+2 最大法力",
		AccentRGB:   0x0f766e,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "药剂大师", Desc: "炼金大成功 +15%，炼金生命与法力被动额外 +25%"},
			{ID: 2, Name: "转化宗师", Desc: "炼金制造金币消耗 -30%，炼金熟练度获取 +25%"},
		},
	},
	{
		ID:          ProfBlacksmithing,
		Key:         "blacksmithing",
		Name:        "锻造",
		Tagline:     "精炼碎片 / 利刃 / 护甲 / 磨刀石",
		PassiveName: "千锤百炼",
		PassiveDesc: "每级 +1.5 攻击强度，锻造装备大成功附赠强化碎片",
		AccentRGB:   0xb45309,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "武器铸魂", Desc: "锻造攻击强度被动 +25%，锻造大成功额外返还 +2 以太碎片"},
			{ID: 2, Name: "精钢防具", Desc: "每级锻造额外 +3 最大生命，锻造金币消耗 -25%"},
		},
	},
	{
		ID:          ProfEngineering,
		Key:         "engineering",
		Name:        "工程",
		Tagline:     "卷轴 / 归乡石 / 震荡炸弹 / 火箭推进",
		PassiveName: "奥术机巧",
		PassiveDesc: "每 5 级 +1% 暴击率、每 10 级 -1% 技能冷却",
		AccentRGB:   0x1d4ed8,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "爆破奇匠", Desc: "奥术震荡炸弹伤害 +35%，工程暴击被动额外 +1%"},
			{ID: 2, Name: "精密机巧", Desc: "工程冷却缩减被动翻倍，工程熟练度获取 +25%"},
		},
	},
	{
		ID:          ProfCooking,
		Key:         "cooking",
		Name:        "烹饪",
		Tagline:     "烤鱼 / 烤串 / 烤肉 / 皇家团本大餐",
		PassiveName: "食神滋养",
		PassiveDesc: "每级 +5 最大生命，每 10 级 +0.1 移动速度",
		AccentRGB:   0xc2410c,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "御膳名厨", Desc: "烹饪大成功 +18%，大成功额外多产出 +1 份料理"},
			{ID: 2, Name: "行军炊事", Desc: "烹饪生命与移速被动 +25%，烹饪金币消耗 -30%"},
		},
	},
	{
		ID:          ProfArtificing,
		Key:         "artificing",
		Name:        "魔导制造",
		Tagline:     "元素宝石精炼 / 星钻工艺",
		PassiveName: "魔导工艺",
		PassiveDesc: "每级 +1% 元素反应增伤、+1 攻击强度",
		AccentRGB:   0x7c3aed,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "宝石切割", Desc: "宝石制造大成功 +15%，元素反应增伤被动 +25%"},
			{ID: 2, Name: "魔导铭文", Desc: "魔导制造攻击强度被动 +30%，制造熟练度获取 +25%"},
		},
	},
	{
		ID:          ProfHerbalism,
		Key:         "herbalism",
		Name:        "采药",
		Tagline:     "晨曦草 / 湿地草药 / 雪莲与砂生灵草",
		PassiveName: "丰饶直觉",
		PassiveDesc: "每级 +1% 采集双倍暴击（最高 +50%）并额外获得金币",
		AccentRGB:   0x65a30d,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "丰饶勘探", Desc: "采集双倍暴击 +12%，每次采集额外产出 +1 原料"},
			{ID: 2, Name: "秘宝寻踪", Desc: "采集金币 +50%，必定额外触发稀有副产物掉落"},
		},
	},
	{
		ID:          ProfFishing,
		Key:         "fishing",
		Name:        "渔猎",
		Tagline:     "码头与湖岸鱼群 / 原野与沼泽猎场",
		PassiveName: "丰饶直觉",
		PassiveDesc: "每级 +1% 采集双倍暴击（最高 +50%）并额外获得金币",
		AccentRGB:   0x0369a1,
		Specs: [2]ProfessionSpecDef{
			{ID: 1, Name: "丰饶勘探", Desc: "采集双倍暴击 +12%，每次采集额外产出 +1 原料"},
			{ID: 2, Name: "秘宝寻踪", Desc: "采集金币 +50%，必定额外触发稀有副产物掉落"},
		},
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
	// DungeonTable names the dungeon loot table (loot.yaml) whose gear is this recipe's item-level tier; set on every recipe that makes gear, so crafted gear stays within one tier of the gear that drops in the dungeon of the same level.
	DungeonTable string
}

// ProfessionRecipes holds all 48 recipes across Alchemy, Blacksmithing, Engineering, Cooking, and Artificing. Indices 0..19 are the core recipes, 20..29 signature crafts, and 30..47 the journeyman to grandmaster recipes unlocked at skill 20..95; every recipe consumes materials from the gathering nodes (ore, herbs, fish, game, essence and the nodes' bonus gems). The array index is the protocol craft index (protocol.ProfessionCraftArg).
var ProfessionRecipes = [48]ProfessionRecipeDef{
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
		ID: "bs-zenith-blade", Profession: ProfBlacksmithing,
		Name: "锻造 · 风穹利刃", Desc: "轻盈迅捷的稀有星铁长剑，可自用或上架拍卖行",
		ReqLevel: 2, SkillXP: 42, GoldCost: 20,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 4}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "zenith-blade", OutputCount: 1, DungeonTable: "boss-sentinel",
	},
	{
		ID: "bs-knight-cuirass", Profession: ProfBlacksmithing,
		Name: "锻造 · 骑士胸甲", Desc: "厚重圣殿精钢护胸，大幅提升前排最大生命",
		ReqLevel: 4, SkillXP: 50, GoldCost: 28,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 5}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "knight-cuirass", OutputCount: 1, DungeonTable: "boss-sentinel",
	},
	{
		ID: "bs-dragonscale-gauntlets", Profession: ProfBlacksmithing,
		Name: "精工 · 龙鳞战意护手", Desc: "史诗级精工护手，蕴含双倍暴击与重击工艺",
		ReqLevel: 6, SkillXP: 68, GoldCost: 45,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 6}, {ItemID: "starlight-essence", Count: 3}},
		OutputItem: "dragonscale-gauntlets", OutputCount: 1, DungeonTable: "boss-raid-twins",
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
		Name: "制造 · 圣殿归乡石", Desc: "随时瞬间传送回晨曦港圣泉并回满生命与法力",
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
		OutputItem: "phoenix-ember-charm", OutputCount: 1, DungeonTable: "boss-astral",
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

	// --- 扩展进阶与宗师配方 (20..29, 2 per crafting discipline) ---
	// 炼金进阶 (20..21)
	{
		ID: "alch-flask-arcane", Profession: ProfAlchemy,
		Name: "秘酿 · 星穹奥能合剂 ×2", Desc: "5 分钟每秒回蓝 +5，技能冷却 -10%、元素反应增伤 +15%",
		ReqLevel: 8, SkillXP: 68, GoldCost: 28,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 3}, {ItemID: "starlight-essence", Count: 2}, {ItemID: "frost-fish", Count: 1}},
		OutputItem: "flask-arcane", OutputCount: 2,
	},
	{
		ID: "alch-transmute-starlight", Profession: ProfAlchemy,
		Name: "炼金转化 · 星光精粹 ×3", Desc: "炼金术士专属点金转化，将矿石与草药凝练为星光精粹",
		ReqLevel: 10, SkillXP: 82, GoldCost: 35,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 4}, {ItemID: "sunleaf-herb", Count: 4}},
		OutputItem: "starlight-essence", OutputCount: 3,
	},

	// 锻造进阶 (22..23)
	{
		ID: "bs-whetstone-star", Profession: ProfBlacksmithing,
		Name: "锻打 · 星铁磨刀石 ×2", Desc: "锻造专属武器淬刃磨石，5 分钟内武器伤害 +12%、暴击 +6%",
		ReqLevel: 5, SkillXP: 56, GoldCost: 22,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 4}, {ItemID: "starlight-essence", Count: 1}},
		OutputItem: "whetstone-star", OutputCount: 2,
	},
	{
		ID: "bs-glacier-blade", Profession: ProfBlacksmithing,
		Name: "宗师锻造 · 霜锋冰晶剑", Desc: "极寒龙脊套装史诗冰晶长剑，可自用激活套装或上架拍卖行",
		ReqLevel: 10, SkillXP: 92, GoldCost: 65,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 8}, {ItemID: "starlight-essence", Count: 4}, {ItemID: "frost-fish", Count: 2}},
		OutputItem: "glacier-blade", OutputCount: 1, DungeonTable: "boss-glacial",
	},

	// 工程进阶 (24..25)
	{
		ID: "eng-arcane-bomb", Profession: ProfEngineering,
		Name: "装配 · 奥术震荡炸弹 ×3", Desc: "战斗投掷装置：10m 范围奥术爆炸并打断首领/魔物施法！",
		ReqLevel: 3, SkillXP: 44, GoldCost: 14,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 2}, {ItemID: "iron-ore", Count: 2}},
		OutputItem: "arcane-bomb", OutputCount: 3,
	},
	{
		ID: "eng-rocket-boots", Profession: ProfEngineering,
		Name: "精装 · 疾风喷射推进器 ×2", Desc: "工程火箭推进装置：12 秒移速 +55% 并瞬间恢复 50 点体力",
		ReqLevel: 6, SkillXP: 64, GoldCost: 26,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 3}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "rocket-boots", OutputCount: 2,
	},

	// 烹饪进阶 (26..27)
	{
		ID: "cook-crit-skewers", Profession: ProfCooking,
		Name: "炭烤 · 星焰风味烤串 ×3", Desc: "恢复 30% 生命，5 分钟内暴击率 +6%、移动速度 +10%",
		ReqLevel: 3, SkillXP: 42, GoldCost: 12,
		Inputs:     []ProfIngredient{{ItemID: "wild-meat", Count: 2}, {ItemID: "sunleaf-herb", Count: 2}},
		OutputItem: "cooked-skewers", OutputCount: 3,
	},
	{
		ID: "cook-royal-banquet", Profession: ProfCooking,
		Name: "御宴 · 晨曦港皇家大餐 ×2", Desc: "全队共享团本盛宴：恢复 60% 生命与 50% 法力，并为 15m 内队友施加盛宴增益",
		ReqLevel: 9, SkillXP: 88, GoldCost: 42,
		Inputs:     []ProfIngredient{{ItemID: "frost-fish", Count: 3}, {ItemID: "wild-meat", Count: 3}, {ItemID: "sunleaf-herb", Count: 2}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "feast-royal", OutputCount: 2,
	},

	// 魔导制造进阶 (28..29)
	{
		ID: "art-gem-topaz", Profession: ProfArtificing,
		Name: "精雕 · 破晓黄玉", Desc: "史诗级魔导宝石，镶嵌于装备槽显著提升暴击率与攻击强度",
		ReqLevel: 5, SkillXP: 58, GoldCost: 28,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 3}, {ItemID: "arcane-gear", Count: 2}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "gem-topaz", OutputCount: 1,
	},
	{
		ID: "art-gem-diamond", Profession: ProfArtificing,
		Name: "宗师精炼 · 圣殿星辰钻", Desc: "5★ 传说级棱彩星钻，全属性强化生命、攻击、暴击与冷却缩减",
		ReqLevel: 12, SkillXP: 110, GoldCost: 85,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 4}, {ItemID: "arcane-gear", Count: 4}, {ItemID: "starlight-essence", Count: 5}},
		OutputItem: "gem-diamond", OutputCount: 1,
	},

	// --- 熟练至宗师配方 (30..47, skill 20..95) ---
	// 炼金 (30..33)
	{
		ID: "alch-greater-healing", Profession: ProfAlchemy,
		Name: "批量调配 · 生命药剂 ×6", Desc: "熟练药剂师以湿地草药与银鱼胶质批量调配治疗药剂",
		ReqLevel: 20, SkillXP: 120, GoldCost: 18,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 4}, {ItemID: "frost-fish", Count: 1}},
		OutputItem: "health-potion", OutputCount: 6,
	},
	{
		ID: "alch-fury-cask", Profession: ProfAlchemy,
		Name: "窖藏 · 狂战合剂 ×4", Desc: "以兽血与星光精粹窖藏的大桶狂战合剂",
		ReqLevel: 45, SkillXP: 190, GoldCost: 40,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 5}, {ItemID: "starlight-essence", Count: 3}, {ItemID: "wild-meat", Count: 1}},
		OutputItem: "elixir-fury", OutputCount: 4,
	},
	{
		ID: "alch-aegis-tonic", Profession: ProfAlchemy,
		Name: "淬炼 · 磐石护盾合剂 ×4", Desc: "掺入星铁粉的护盾合剂，专家药剂师的招牌配方",
		ReqLevel: 70, SkillXP: 260, GoldCost: 60,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 6}, {ItemID: "starlight-essence", Count: 4}, {ItemID: "iron-ore", Count: 2}},
		OutputItem: "elixir-aegis", OutputCount: 4,
	},
	{
		ID: "alch-arcane-reserve", Profession: ProfAlchemy,
		Name: "宗师秘酿 · 星穹奥能合剂 ×4", Desc: "以雪莲草与远古齿轮催化的宗师级奥能合剂",
		ReqLevel: 90, SkillXP: 330, GoldCost: 85,
		Inputs:     []ProfIngredient{{ItemID: "sunleaf-herb", Count: 8}, {ItemID: "starlight-essence", Count: 6}, {ItemID: "arcane-gear", Count: 2}},
		OutputItem: "flask-arcane", OutputCount: 4,
	},

	// 锻造 (34..38)
	{
		ID: "bs-valkyrie-diadem", Profession: ProfBlacksmithing,
		Name: "锻造 · 女武神头冠", Desc: "与以太尖塔首领掉落同阶的史诗星铁头冠",
		ReqLevel: 25, SkillXP: 140, GoldCost: 45,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 8}, {ItemID: "starlight-essence", Count: 2}},
		OutputItem: "valkyrie-diadem", OutputCount: 1, DungeonTable: "boss-sentinel",
	},
	{
		ID: "bs-frostfang-pauldrons", Profession: ProfBlacksmithing,
		Name: "锻造 · 霜牙肩铠", Desc: "以龙脊冰崖富矿与蓝宝石锻造，与霜尖圣所掉落同阶",
		ReqLevel: 40, SkillXP: 175, GoldCost: 60,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 10}, {ItemID: "starlight-essence", Count: 3}, {ItemID: "gem-sapphire", Count: 1}},
		OutputItem: "frostfang-pauldrons", OutputCount: 1, DungeonTable: "boss-glacial",
	},
	{
		ID: "bs-glacial-cuisses", Profession: ProfBlacksmithing,
		Name: "锻造 · 冰川腿甲", Desc: "厚重的冰川星铁腿甲，与霜尖圣所掉落同阶",
		ReqLevel: 55, SkillXP: 210, GoldCost: 70,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 12}, {ItemID: "starlight-essence", Count: 4}},
		OutputItem: "glacial-cuisses", OutputCount: 1, DungeonTable: "boss-glacial",
	},
	{
		ID: "bs-lionheart-pauldrons", Profession: ProfBlacksmithing,
		Name: "精工 · 狮心肩甲", Desc: "镶嵌遗迹齿轮的狮心肩甲，与星界要塞掉落同阶",
		ReqLevel: 75, SkillXP: 270, GoldCost: 90,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 14}, {ItemID: "starlight-essence", Count: 6}, {ItemID: "arcane-gear", Count: 2}},
		OutputItem: "lionheart-pauldrons", OutputCount: 1, DungeonTable: "boss-astral",
	},
	{
		ID: "bs-sanctum-greaves", Profession: ProfBlacksmithing,
		Name: "宗师锻造 · 圣所胫甲", Desc: "宗师铁匠的收山之作，与星界要塞掉落同阶",
		ReqLevel: 95, SkillXP: 340, GoldCost: 120,
		Inputs:     []ProfIngredient{{ItemID: "iron-ore", Count: 18}, {ItemID: "starlight-essence", Count: 8}, {ItemID: "gem-sapphire", Count: 2}},
		OutputItem: "sanctum-greaves", OutputCount: 1, DungeonTable: "boss-astral",
	},

	// 工程 (39..41)
	{
		ID: "eng-mithril-bracers", Profession: ProfEngineering,
		Name: "装配 · 秘银护腕", Desc: "内置齿轮卡榫的秘银护腕，与霜尖圣所掉落同阶",
		ReqLevel: 35, SkillXP: 165, GoldCost: 55,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 6}, {ItemID: "iron-ore", Count: 6}},
		OutputItem: "mithril-bracers", OutputCount: 1, DungeonTable: "boss-glacial",
	},
	{
		ID: "eng-rocket-boots-mk2", Profession: ProfEngineering,
		Name: "改良 · 疾风喷射推进器 ×4", Desc: "加装琥珀齿轮的二型推进器，一次装配四台",
		ReqLevel: 60, SkillXP: 225, GoldCost: 65,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 6}, {ItemID: "starlight-essence", Count: 3}, {ItemID: "iron-ore", Count: 2}},
		OutputItem: "rocket-boots", OutputCount: 4,
	},
	{
		ID: "eng-runic-vambraces", Profession: ProfEngineering,
		Name: "精造 · 符文臂铠", Desc: "以远古齿轮驱动的符文臂铠，与星界要塞掉落同阶",
		ReqLevel: 80, SkillXP: 290, GoldCost: 100,
		Inputs:     []ProfIngredient{{ItemID: "arcane-gear", Count: 10}, {ItemID: "starlight-essence", Count: 5}, {ItemID: "iron-ore", Count: 6}},
		OutputItem: "runic-vambraces", OutputCount: 1, DungeonTable: "boss-astral",
	},

	// 烹饪 (42..45)
	{
		ID: "cook-angler-platter", Profession: ProfCooking,
		Name: "炙烤 · 渔夫拼盘 ×8", Desc: "湖岸碧鳞鱼整条炙烤，一锅出八份冰川烤鱼",
		ReqLevel: 20, SkillXP: 115, GoldCost: 14,
		Inputs:     []ProfIngredient{{ItemID: "frost-fish", Count: 5}, {ItemID: "sunleaf-herb", Count: 2}},
		OutputItem: "cooked-frostfish", OutputCount: 8,
	},
	{
		ID: "cook-hunters-roast", Profession: ProfCooking,
		Name: "慢炖 · 猎人烤肉 ×8", Desc: "泽地兽肉配香草慢炖，一锅出八份蜂蜜烤肉",
		ReqLevel: 40, SkillXP: 170, GoldCost: 24,
		Inputs:     []ProfIngredient{{ItemID: "wild-meat", Count: 5}, {ItemID: "sunleaf-herb", Count: 3}},
		OutputItem: "cooked-roast", OutputCount: 8,
	},
	{
		ID: "cook-campfire-skewers", Profession: ProfCooking,
		Name: "炭烤 · 营火鱼肉串 ×8", Desc: "兽肉与银鱼交替穿串的营火烤串",
		ReqLevel: 65, SkillXP: 240, GoldCost: 32,
		Inputs:     []ProfIngredient{{ItemID: "wild-meat", Count: 4}, {ItemID: "frost-fish", Count: 2}, {ItemID: "sunleaf-herb", Count: 3}},
		OutputItem: "cooked-skewers", OutputCount: 8,
	},
	{
		ID: "cook-grand-feast", Profession: ProfCooking,
		Name: "宗师御膳 · 星辉盛宴 ×6", Desc: "宗师厨师的六人份星辉盛宴",
		ReqLevel: 85, SkillXP: 310, GoldCost: 55,
		Inputs:     []ProfIngredient{{ItemID: "frost-fish", Count: 6}, {ItemID: "wild-meat", Count: 6}, {ItemID: "starlight-essence", Count: 3}},
		OutputItem: "feast-starlight", OutputCount: 6,
	},

	// 魔导制造 (46..47)
	{
		ID: "art-zephyr-amulet", Profession: ProfArtificing,
		Name: "雕琢 · 和风护符", Desc: "以蓝宝石为心的和风护符，与以太尖塔掉落同阶",
		ReqLevel: 30, SkillXP: 155, GoldCost: 50,
		Inputs:     []ProfIngredient{{ItemID: "starlight-essence", Count: 4}, {ItemID: "gem-sapphire", Count: 1}, {ItemID: "iron-ore", Count: 3}},
		OutputItem: "zephyr-amulet", OutputCount: 1, DungeonTable: "boss-sentinel",
	},
	{
		ID: "art-sunfire-band", Profession: ProfArtificing,
		Name: "宗师雕琢 · 日炎指环", Desc: "镶嵌双蓝宝石的日炎指环，与星界要塞掉落同阶",
		ReqLevel: 85, SkillXP: 300, GoldCost: 110,
		Inputs:     []ProfIngredient{{ItemID: "starlight-essence", Count: 8}, {ItemID: "arcane-gear", Count: 4}, {ItemID: "iron-ore", Count: 4}, {ItemID: "gem-sapphire", Count: 2}},
		OutputItem: "sunfire-band", OutputCount: 1, DungeonTable: "boss-astral",
	},
}
