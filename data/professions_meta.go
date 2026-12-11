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
		Tagline:     "卷轴 / 炉石 / 震荡炸弹 / 火箭推进",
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

// ProfessionRecipes holds all 30 recipes across Alchemy, Blacksmithing,
// Engineering, Cooking, and Artificing (6 recipes per crafting discipline;
// indices 0..19 preserve core recipes and 20..29 add signature high-tier crafts).
var ProfessionRecipes = [30]ProfessionRecipeDef{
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
		OutputItem: "glacier-blade", OutputCount: 1,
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
}
