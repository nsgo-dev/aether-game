package main

// aeloriaClass is the character-creation presentation of one playable class. The class name, role and skill names come from data/classes.yaml through the data bundle.
type aeloriaClass struct {
	weapon    string
	elem      string
	elemHex   uint32
	accentHex uint32
	diff      int
	iconKind  string
	desc      string
}

type aeloriaSwatch struct {
	hex   uint32
	label string
}

type aeloriaRegion struct {
	name    string
	level   string
	kind    string
	ctrl    string
	explore int
	desc    string
	poi     [][2]string
	mapX    float32 // 0..1 normalized position on world map
	mapY    float32
	isMe    bool
	hasQ    bool
}

// aeloriaClasses lists exactly the playable classes of data/classes.yaml, indexed by protocol class (0=Vanguard, 1=Cleric, 2=Arcanist). The weapons match vrmWeaponForClass so every player sees the same weapon on a hero. TestCreateClassesMatchClassTable keeps the two in step.
var aeloriaClasses = []aeloriaClass{
	{
		weapon: "hammer", elem: "冰", elemHex: 0x9be6f2, accentHex: 0x38bdf8, diff: 1, iconKind: "shield",
		desc: "顶在最前方的坦克。圣盾猛击与嘲讽怒吼牢牢吸住首领仇恨，圣佑护盾减伤自保，奥义爆发为全队展开减伤壁垒。",
	},
	{
		weapon: "staff", elem: "风", elemHex: 0x7fe3c6, accentHex: 0x4ade80, diff: 2, iconKind: "sun",
		desc: "维系队伍的治疗者。用 F1–F3 选中队友施放圣疗与净化，全队庇护与冰辉圣泉照顾整个队伍，奥义爆发巨额群疗并驱散诅咒。",
	},
	{
		weapon: "staff", elem: "雷", elemHex: 0xc3a2f7, accentHex: 0xf472b6, diff: 2, iconKind: "star",
		desc: "远程元素输出。以雷弹、炽炎灼烧与寒霜反制衔接蒸爆、闪燃等元素反应，寒霜反制可打断首领读条，奥义爆发召唤天星陨落。",
	},
}

var aeloriaHairSwatches = []aeloriaSwatch{
	{0xf7dc8e, "金"},
	{0x2b2b3a, "墨黑"},
	{0xf3ece0, "月白"},
	{0x8fb8e8, "天蓝"},
	{0xc8556a, "绯红"},
}

var aeloriaEyeSwatches = []aeloriaSwatch{
	{0xf2c14e, "金"},
	{0x5fb8f0, "蓝"},
	{0x8ed46b, "绿"},
	{0xb48cf2, "紫"},
}

var aeloriaRandomNameA = []string{"星", "澜", "月", "岚", "霁", "风", "鸣", "汐", "晴", "曜", "霜", "璃", "雪", "洛", "弦", "芷"}
var aeloriaRandomNameB = []string{"澜", "歌", "音", "羽", "川", "遥", "眠", "晞", "尘", "昼", "溪", "烛"}

var aeloriaRegions = []aeloriaRegion{
	{
		name: "天穹城", level: "主城", kind: "主城 · 晨曦联盟首都", ctrl: "晨曦联盟", explore: 92,
		desc: "悬于七岛中央的白色王都。拍卖行、职业训练师与团队副本的集合石都在这里。",
		poi:  [][2]string{{"王座大厅", "主线"}, {"拍卖行", "交易"}, {"职业训练师", "服务"}, {"飞空艇码头", "航线"}},
		mapX: 0.42, mapY: 0.80,
	},
	{
		name: "风鸣群岛", level: "Lv.1–20", kind: "新手区域 · 你在这里", ctrl: "晨曦联盟", explore: 78,
		desc: "最先迎来日出的群岛，晨曦港是旅者踏上艾洛利亚的第一站。海风常年不息，适合练习滑翔。",
		poi:  [][2]string{{"晨曦港", "城镇"}, {"灯塔崖", "地标"}, {"风鸣鸟巢", "采集"}, {"潮汐祭司 · 洛温", "主线"}},
		mapX: 0.25, mapY: 0.62, isMe: true,
	},
	{
		name: "银叶林", level: "Lv.15–30", kind: "野外区域", ctrl: "晨曦联盟", explore: 41,
		desc: "月泉精灵的故乡，林中的银色树叶在夜晚会发出微光。",
		poi:  [][2]string{{"月泉圣所", "城镇"}, {"迷雾小径", "地下城"}, {"月光草", "采集"}},
		mapX: 0.34, mapY: 0.14,
	},
	{
		name: "琥珀高地", level: "Lv.25–40", kind: "野外区域", ctrl: "争夺中", explore: 35,
		desc: "遍布琥珀矿脉的高原，矮人与灵狐族在此争夺矿权，常年爆发战场冲突。",
		poi:  [][2]string{{"熔炉堡", "城镇"}, {"琥珀矿坑", "战场"}, {"琥珀铁矿", "采集"}},
		mapX: 0.60, mapY: 0.32,
	},
	{
		name: "沉没神殿", level: "Lv.40–50", kind: "团队副本 · 3.2 新区域", ctrl: "中立", explore: 12,
		desc: "潮汐女妖艾瑟琳沉睡的海底神殿。10 人与 25 人团队副本，每周重置。",
		poi:  [][2]string{{"潮汐神殿", "团队副本"}, {"回响海沟", "地下城"}, {"潮汐回响", "主线"}},
		mapX: 0.62, mapY: 0.56, hasQ: true,
	},
	{
		name: "雷鸣峡谷", level: "Lv.45–55", kind: "野外区域", ctrl: "暮影同盟", explore: 0,
		desc: "终年雷暴的峡谷，龙裔的古老祭坛藏在云层之下。达到 45 级后解锁。",
		poi:  [][2]string{{"龙脊营地", "城镇"}, {"雷暴之心", "世界首领"}},
		mapX: 0.66, mapY: 0.14,
	},
	{
		name: "星落原野", level: "Lv.50–60", kind: "野外区域", ctrl: "中立", explore: 0,
		desc: "星辰坠落之地，传说中的星落碎片散落在原野深处。",
		poi:  [][2]string{{"观星台", "地标"}, {"星陨坑", "世界首领"}, {"星落之夜", "限时活动"}},
		mapX: 0.18, mapY: 0.34,
	},
}

type raidRosterEntry struct {
	name     string
	cls      string
	colorHex uint32
	isSelf   bool
}

var aeloriaRaidGroups = [2][]raidRosterEntry{
	{
		{name: "铁砧", cls: "战士", colorHex: 0xb8936a},
		{name: "星澜", cls: "圣骑士", colorHex: 0x9a86d6, isSelf: true},
		{name: "岚雀", cls: "游侠", colorHex: 0x6ea88c},
		{name: "白芷", cls: "祭司", colorHex: 0x6f9cc9},
		{name: "绯音", cls: "法师", colorHex: 0xc98a72},
	},
	{
		{name: "苔衣", cls: "德鲁伊", colorHex: 0x8aaa6c},
		{name: "霜刃", cls: "潜行者", colorHex: 0x72a8b6},
		{name: "月见草", cls: "祭司", colorHex: 0x6f9cc9},
		{name: "鸣弦", cls: "织风者", colorHex: 0x6bb0a4},
		{name: "琥珀糖", cls: "法师", colorHex: 0xc98a72},
	},
}
