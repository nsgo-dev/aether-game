package main

import (
	"github.com/nsgo-dev/nsgo/core"
)

type aeloriaRace struct {
	name    string
	initial string
	color   uint32
	desc    string
}

type aeloriaFaction struct {
	id    string
	name  string
	bg    core.Color
	races []aeloriaRace
}

type aeloriaClass struct {
	name      string
	weapon    string
	elem      string
	elemHex   uint32
	accentHex uint32
	protoCls  uint8 // maps to authoritative protocol class 0=Vanguard, 1=Cleric, 2=Arcanist
	roles     []string
	diff      int
	iconKind  string
	desc      string
	skills    []string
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

var aeloriaFactions = []aeloriaFaction{
	{
		id:   "dawn",
		name: "晨曦联盟",
		bg:   core.RGBA(0xf2c14e, 0.22),
		races: []aeloriaRace{
			{name: "天穹人", initial: "穹", color: 0xf6d98b, desc: "浮岛王都的骑士后裔 · 天赋「乘风」：滑翔体力消耗 -20%"},
			{name: "月泉精灵", initial: "月", color: 0x9cc8f5, desc: "银叶林的长寿者 · 天赋「月影」：脱战后进入隐匿"},
			{name: "岩心矮人", initial: "岩", color: 0xe3b98a, desc: "琥珀高地的工匠 · 天赋「岩躯」：物理伤害 -2%"},
		},
	},
	{
		id:   "dusk",
		name: "暮影同盟",
		bg:   core.RGBA(0xb48cf2, 0.24),
		races: []aeloriaRace{
			{name: "灵狐族", initial: "狐", color: 0x9ee3b0, desc: "狐耳的幻术一族 · 天赋「狐火迷踪」：短距离闪避"},
			{name: "龙裔", initial: "龙", color: 0xf2a38a, desc: "身负古龙血脉 · 天赋「龙息」：前方锥形火焰伤害"},
			{name: "霜角兽人", initial: "霜", color: 0xb9d4f0, desc: "北境冰原战士 · 天赋「战吼」：10 秒攻击力 +8%"},
		},
	},
}

var aeloriaClasses = []aeloriaClass{
	{
		name: "战士", weapon: "sword", elem: "岩", elemHex: 0xe8c06a, accentHex: 0x9a6a3c, protoCls: 0,
		roles: []string{"坦克", "输出"}, diff: 2, iconKind: "sword",
		desc:   "身披重甲冲锋在前的战场支柱。以怒气驱动技能，岩元素「结晶」反应可为队友提供护盾。",
		skills: []string{"冲锋", "盾墙", "岩崩斩", "怒气"},
	},
	{
		name: "圣骑士", weapon: "hammer", elem: "雷", elemHex: 0xc3a2f7, accentHex: 0x3b4a8a, protoCls: 0,
		roles: []string{"坦克", "治疗", "输出"}, diff: 2, iconKind: "shield",
		desc:   "以誓约之力守护同伴的骑士，可在坦克、治疗与输出三种专精之间切换，元素爆发「雷霆审判」打击范围内所有敌人。",
		skills: []string{"圣光审判", "守护誓约", "雷霆之锤", "圣能"},
	},
	{
		name: "游侠", weapon: "bow", elem: "风", elemHex: 0x7fe3c6, accentHex: 0x4f8a72, protoCls: 2,
		roles: []string{"输出"}, diff: 1, iconKind: "bow",
		desc:   "精于远程射击与驯养野兽的猎手，可召唤风灵伙伴协同作战，适合新手上手。",
		skills: []string{"疾风箭", "驯兽", "风之印记", "集中值"},
	},
	{
		name: "法师", weapon: "staff", elem: "火", elemHex: 0xff9b70, accentHex: 0xa8564a, protoCls: 2,
		roles: []string{"输出"}, diff: 2, iconKind: "star",
		desc:   "操纵元素的奥术学者，擅长衔接「蒸发」「融化」等元素反应，在短时间内打出爆发伤害。",
		skills: []string{"炎爆术", "寒冰屏障", "闪现", "法力"},
	},
	{
		name: "祭司", weapon: "staff", elem: "水", elemHex: 0x6fc3f5, accentHex: 0x4a7fb4, protoCls: 1,
		roles: []string{"治疗", "输出"}, diff: 2, iconKind: "sun",
		desc:   "聆听潮汐之声的神职者，以水元素治愈伤痛，或化作暗潮侵蚀敌人。",
		skills: []string{"潮汐愈合", "净化", "暗潮", "法力"},
	},
	{
		name: "潜行者", weapon: "dagger", elem: "冰", elemHex: 0x9be6f2, accentHex: 0x46566e, protoCls: 2,
		roles: []string{"输出"}, diff: 3, iconKind: "dagger",
		desc:   "隐于阴影的刺客，连击点与毒药构成复杂而致命的输出循环，冰元素可冻结目标。",
		skills: []string{"潜行", "背刺", "霜刃", "连击点"},
	},
	{
		name: "德鲁伊", weapon: "staff", elem: "草", elemHex: 0x9bda78, accentHex: 0x5d7f48, protoCls: 1,
		roles: []string{"坦克", "治疗", "输出"}, diff: 3, iconKind: "leaf",
		desc:   "自然的守护者，可变身熊、猫或树人，四种专精覆盖所有定位。",
		skills: []string{"熊形态", "生命绽放", "星辰坠落", "变形"},
	},
	{
		name: "织风者", weapon: "staff", elem: "风", elemHex: 0x86ead6, accentHex: 0x4a9688, protoCls: 1,
		roles: []string{"治疗", "输出"}, diff: 3, iconKind: "wind",
		desc:   "3.2 版本新职业。以风为弦的乐师，琴音可治愈队友，也能化作风刃切割敌人。",
		skills: []string{"风之协奏", "回旋风刃", "天籁", "旋律"},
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
