package main

import "github.com/nsgo-dev/aether-game/pkg/protocol"

// aeloriaOutfitDef defines one complete 3D wardrobe outfit backed by a real
// artist-modeled CC0 VRoid fantasy garment GLB (outfit_royal, outfit_tide,
// outfit_starfall, outfit_verdant, …) plus optional gentle palette tinting and
// celestial tiara/halo trim colors.
type aeloriaOutfitDef struct {
	id          uint8
	name        string
	tag         string
	desc        string
	crystalCost int    // 0 = unlocked by default
	modelKey    string // "royal" | "tide" | "verdant" | "starfall"
	topHex      uint32
	skirtHex    uint32
	shoeHex     uint32
	trimHex     uint32
	cloakHex    uint32
	gemHex      uint32
}

var aeloriaOutfits = []aeloriaOutfitDef{
	{
		id: 0, name: "晨曦圣殿", tag: "基础礼装", modelKey: "royal",
		desc:   "天穹城王室礼装，象牙蕾丝泡袖礼服配金徽花边裙、白丝金纹长袜与丝带高跟鞋。",
		topHex: 0xffffff, skirtHex: 0xffffff, shoeHex: 0xffffff,
		trimHex: 0xe8d494, cloakHex: 0xe8d494, gemHex: 0x8eeeff,
	},
	{
		id: 1, name: "绯红骑士", tag: "基础礼装", modelKey: "royal",
		desc:   "琥珀高地蔷薇骑士盛装，玫瑰绯红礼服配柔金滚边与绯樱晶冠。",
		topHex: 0xef8a9a, skirtHex: 0xe66b80, shoeHex: 0xd9687c,
		trimHex: 0xebd28c, cloakHex: 0xebd28c, gemHex: 0xffa6be,
	},
	{
		id: 2, name: "潮汐礼装 · 星澜", tag: "基础礼装", modelKey: "tide",
		desc:   "沉没神殿星潮祭司礼装，霓青深蓝不对称挂脖战裙配流光缎带、浮空腕环与渐变长靴。",
		topHex: 0xffffff, skirtHex: 0xffffff, shoeHex: 0xffffff,
		trimHex: 0xebd89c, cloakHex: 0xebd89c, gemHex: 0x8ef2ff,
	},
	{
		id: 3, name: "翡翠林语", tag: "基础礼装", modelKey: "verdant",
		desc:   "银叶林巡林游侠旅装，翡翠刺绣围裙蓬蓬裙配花边短袖与高筒系带皮靴。",
		topHex: 0xffffff, skirtHex: 0xffffff, shoeHex: 0xffffff,
		trimHex: 0xe2cc8a, cloakHex: 0xe2cc8a, gemHex: 0x9cf2bc,
	},
	{
		id: 4, name: "星落礼服", tag: "限定外观", crystalCost: 600, modelKey: "starfall",
		desc:   "星落之夜限定哥特华服，幻彩星紫暗纹绣花礼裙配蕾丝立领、荷叶长袖与黑丝短靴。",
		topHex: 0xffffff, skirtHex: 0xffffff, shoeHex: 0xffffff,
		trimHex: 0xecd89c, cloakHex: 0xecd89c, gemHex: 0xe4c6ff,
	},
	{
		id: 5, name: "霜雪圣使", tag: "限定外观", crystalCost: 600, modelKey: "tide",
		desc:   "龙脊雪原冰晶圣使礼装，冰川银蓝流光战衣配寒晶光轮与冰霜额冠。",
		topHex: 0xb8eeff, skirtHex: 0xb8eeff, shoeHex: 0xa8e4ff,
		trimHex: 0xe6f2ff, cloakHex: 0xe6f2ff, gemHex: 0xc6f8ff,
	},
	{
		id: 6, name: "曜金王庭", tag: "典藏外观", crystalCost: 800, modelKey: "royal",
		desc:   "天穹王座典藏圣装，暖日流金蕾丝礼裙配耀金星环与圣辉额冠。",
		topHex: 0xffe082, skirtHex: 0xffd066, shoeHex: 0xf0c25c,
		trimHex: 0xf2d888, cloakHex: 0xf2d888, gemHex: 0xffeaa0,
	},
	{
		id: 7, name: "暗影夜行", tag: "典藏外观", crystalCost: 800, modelKey: "starfall",
		desc:   "暮影同盟夜行者典藏华服，幽紫暗纹绣花裙配暗银光轮与紫晶星冠。",
		topHex: 0xc4b8e4, skirtHex: 0xc4b8e4, shoeHex: 0xa89cd0,
		trimHex: 0xd4d0ec, cloakHex: 0xd4d0ec, gemHex: 0xd2b8ff,
	},
	{
		id: 8, name: "绯樱星舞", tag: "限定外观", crystalCost: 600, modelKey: "sakura",
		desc:   "春樱祭限定樱粉外搭与百褶短裙礼装，轻盈元气。",
		topHex: 0xffffff, skirtHex: 0xffffff, shoeHex: 0xffffff,
		trimHex: 0xf4d692, cloakHex: 0xffa8c4, gemHex: 0xff88b4,
	},
	{
		id: 9, name: "圣殿学园", tag: "限定外观", crystalCost: 600, modelKey: "shino",
		desc:   "天穹学园制式蝴蝶结水手领礼裙，清爽端庄。",
		topHex: 0xffffff, skirtHex: 0xffffff, shoeHex: 0xffffff,
		trimHex: 0xebd896, cloakHex: 0x8cc8f8, gemHex: 0x72e0ff,
	},
	{
		id: 10, name: "蔷薇秘法", tag: "典藏外观", crystalCost: 800, modelKey: "sakura",
		desc:   "绯红夜宴秘法华服，深玫红与星紫交织的典藏晚装。",
		topHex: 0xe87898, skirtHex: 0xc86088, shoeHex: 0xb85878,
		trimHex: 0xffd878, cloakHex: 0xe86488, gemHex: 0xff76a8,
	},
	{
		id: 11, name: "苍蓝星澜", tag: "典藏外观", crystalCost: 800, modelKey: "shino",
		desc:   "苍穹霜雪学园典藏礼裙，冰蓝绸缎配星银滚边。",
		topHex: 0xb8dcff, skirtHex: 0x9ec8f8, shoeHex: 0x8cb8e8,
		trimHex: 0xe8f4ff, cloakHex: 0x8cd0ff, gemHex: 0x62ecff,
	},
	{
		id: 12, name: "星径游侠", tag: "典藏外观", crystalCost: 800, modelKey: "wayfinder",
		desc:   "风起平原星径游侠旅装，翡翠羽缘披肩配束腰金纹燕尾外裙、蕾丝衬裙、喇叭长袖与铆钉长靴。",
		topHex: 0xffffff, skirtHex: 0xffffff, shoeHex: 0xffffff,
		trimHex: 0xe6cf8c, cloakHex: 0x3fb59a, gemHex: 0x7ef0d8,
	},
}

type aeloriaWeaponSkinDef struct {
	id   uint8
	kind string
	name string
}

var aeloriaWeaponSkins = []aeloriaWeaponSkinDef{
	{id: 0, kind: "", name: "跟随装备"},
	{id: 1, kind: "hammer", name: "黎明战锤"},
	{id: 2, kind: "staff", name: "潮汐法杖"},
	{id: 3, kind: "astral", name: "星穹大剑"},
	{id: 4, kind: "frost", name: "寒霜晶刃"},
	{id: 5, kind: "bow", name: "银翼连弩"},
	{id: 6, kind: "dagger", name: "暗影短匕"},
	{id: 7, kind: "wand", name: "星月魔杖"},
	{id: 8, kind: "axe1h", name: "风行战斧"},
	{id: 9, kind: "handbow", name: "微光手弩"},
}

func outfitDefForAppearance(ap protocol.Appearance) aeloriaOutfitDef {
	return aeloriaOutfits[int(ap.OutfitColor)%len(aeloriaOutfits)]
}

// gearOutfitIndex maps the authoritative equipped chest armor tier (GearVisArmorTierMask)
// to a distinct 3D garment model & palette so equipping or unequipping chest armor
// visibly changes the character's 3D clothes in both Paperdoll and Open World.
func gearOutfitIndex(gearVis uint16) uint8 {
	tier := (gearVis & protocol.GearVisArmorTierMask) >> protocol.GearVisArmorTierShift
	switch tier {
	case protocol.GearArmorNone:
		return 3 // unequipped chest -> casual traveler tunic (outfit_verdant)
	case protocol.GearArmorStarter:
		return 0 // starter-cuirass -> 晨曦圣殿 (outfit_royal)
	case protocol.GearArmorKnight:
		return 1 // knight-cuirass -> 绯红骑士 (outfit_royal crimson)
	case protocol.GearArmorStarweave:
		return 4 // starweave-robe -> 星落礼服 (outfit_starfall)
	case protocol.GearArmorFrostweave:
		return 5 // frostweave-mantle -> 霜雪圣使 (outfit_tide ice-blue)
	case protocol.GearArmorAetherAegis:
		return 2 // aether-aegis-plate -> 潮汐礼装 (outfit_tide azure-navy)
	case protocol.GearArmorAstralPlate:
		return 6 // astral-plate -> 曜金王庭 (outfit_royal gilded)
	default:
		return 0
	}
}

// resolveEffectiveOutfit selects the active 3D clothing set: explicit Wardrobe/Shop
// transmog (CosmeticOutfitTransmog) overrides gear; otherwise clothing automatically
// follows the character's equipped chest armor.
func resolveEffectiveOutfit(gearVis uint16, ap protocol.Appearance, inLobby bool) (aeloriaOutfitDef, uint8) {
	if inLobby || ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0 {
		idx := ap.OutfitColor % uint8(len(aeloriaOutfits))
		return aeloriaOutfits[idx], idx
	}
	idx := gearOutfitIndex(gearVis)
	return aeloriaOutfits[idx], idx
}

// resolveEffectiveWeapon chooses the 3D weapon kind held in VRMRightHand from
// explicit weapon transmog first, then the authoritative equipped mainhand gear.
func resolveEffectiveWeapon(gearVis uint16, ap protocol.Appearance, classIdx uint8, inLobby bool, lobbyPreset int) string {
	if ap.WeaponSkin > 0 && int(ap.WeaponSkin) < len(aeloriaWeaponSkins) {
		return aeloriaWeaponSkins[ap.WeaponSkin].kind
	}
	if inLobby {
		return vrmWeaponForClass(classIdx, lobbyPreset)
	}
	switch gearVis & protocol.GearVisWeaponMask {
	case protocol.GearWeaponNone:
		return ""
	case protocol.GearWeaponSword:
		return "sword"
	case protocol.GearWeaponHammer:
		return "hammer"
	case protocol.GearWeaponStaff:
		return "staff"
	case protocol.GearWeaponFrostBlade:
		return "frost"
	case protocol.GearWeaponAstralBlade:
		return "astral"
	case protocol.GearWeaponBow:
		return "bow"
	case protocol.GearWeaponDagger:
		return "dagger"
	default:
		return "sword"
	}
}

// resolveEffectiveOffhand maps the 2-bit offhand field packed into GearVisual to the
// corresponding 3D left-hand offhand model key ("round", "badge", "grimoire", or "").
func resolveEffectiveOffhand(gearVis uint16, inLobby bool) string {
	if inLobby {
		return ""
	}
	switch (gearVis & protocol.GearVisOffhandMask) >> protocol.GearVisOffhandShift {
	case protocol.GearOffhandRoundShield:
		return "round"
	case protocol.GearOffhandRadiantAegis:
		return "badge"
	case protocol.GearOffhandGrimoire:
		return "grimoire"
	default:
		return ""
	}
}
