package main

import "github.com/nsgo-dev/aether-game/pkg/protocol"

// aeloriaOutfitDef defines one complete 3D wardrobe outfit applied across the
// VRM anime character's top, skirt/shorts, boots, and bone-attached 3D armor/cloak/crown.
type aeloriaOutfitDef struct {
	id          uint8
	name        string
	tag         string
	desc        string
	crystalCost int // 0 = unlocked by default
	topHex      uint32
	skirtHex    uint32
	shoeHex     uint32
	trimHex     uint32
	cloakHex    uint32
	gemHex      uint32
}

var aeloriaOutfits = []aeloriaOutfitDef{
	{
		id: 0, name: "晨曦圣殿", tag: "基础礼装",
		desc:     "天穹城骑士团制式常服，象牙白战袍配柔雾钴蓝百褶裙与浅香槟金披风。",
		topHex:   0xf5f1e8, skirtHex: 0x5c7ab8, shoeHex: 0x414d6e,
		trimHex:  0xdfce96, cloakHex: 0x4f6fae, gemHex: 0x8ee6ff,
	},
	{
		id: 1, name: "绯红骑士", tag: "基础礼装",
		desc:     "琥珀高地炎誓骑士战装，玫瑰绯红礼服配柔金滚边与深红披风。",
		topHex:   0xb54858, skirtHex: 0x4b2b38, shoeHex: 0x3b2d36,
		trimHex:  0xdec68c, cloakHex: 0x9c3648, gemHex: 0xffa6b8,
	},
	{
		id: 2, name: "潮汐礼装 · 星澜", tag: "基础礼装",
		desc:     "沉没神殿潮汐祭司盛装，晴海蓝礼服配碧青褶裙与海雾蓝披风。",
		topHex:   0xeef5fa, skirtHex: 0x4e8eb8, shoeHex: 0x3e6282,
		trimHex:  0xe8d9a8, cloakHex: 0x4a9ab8, gemHex: 0x9af0ff,
	},
	{
		id: 3, name: "翡翠林语", tag: "基础礼装",
		desc:     "银叶林巡林游侠旅装，柔翠轻甲配暖茶棕百褶裙与林语披风。",
		topHex:   0xf2efe6, skirtHex: 0x4e8260, shoeHex: 0x5c4738,
		trimHex:  0xdcc68a, cloakHex: 0x3f7352, gemHex: 0x9cf0b8,
	},
	{
		id: 4, name: "星落礼服", tag: "限定外观", crystalCost: 600,
		desc:     "星落之夜限定华服，星雾紫织锦配香槟金星辉肩饰与紫晶王冠。",
		topHex:   0x7a63bd, skirtHex: 0x4c3c86, shoeHex: 0x403368,
		trimHex:  0xe8d498, cloakHex: 0x6c55b0, gemHex: 0xe2c4ff,
	},
	{
		id: 5, name: "霜雪圣使", tag: "限定外观", crystalCost: 600,
		desc:     "龙脊雪原冰晶礼装，冰川浅蓝斗篷配霜蓝裙甲与寒晶额冠。",
		topHex:   0xe6f2fc, skirtHex: 0x6296c8, shoeHex: 0x5c7a9c,
		trimHex:  0xdbeeff, cloakHex: 0x7ab2df, gemHex: 0xbef6ff,
	},
	{
		id: 6, name: "曜金王庭", tag: "典藏外观", crystalCost: 800,
		desc:     "天穹王座典藏圣装，暖象牙织锦配酒红丝绒披风与耀金圣冠。",
		topHex:   0xf6ead0, skirtHex: 0x8e3b4a, shoeHex: 0x6b4e38,
		trimHex:  0xead086, cloakHex: 0x9c3e4e, gemHex: 0xffeaa0,
	},
	{
		id: 7, name: "暗影夜行", tag: "典藏外观", crystalCost: 800,
		desc:     "暮影同盟夜行者礼装，玄紫风衣配暗银饰边与暗夜无声披风。",
		topHex:   0x484060, skirtHex: 0x332d48, shoeHex: 0x2e2a40,
		trimHex:  0xc4c0dc, cloakHex: 0x534572, gemHex: 0xcab0ff,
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
	{id: 5, kind: "bow", name: "风行长弓"},
	{id: 6, kind: "dagger", name: "暗影双匕"},
}

func outfitDefForAppearance(ap protocol.Appearance) aeloriaOutfitDef {
	return aeloriaOutfits[int(ap.OutfitColor)%len(aeloriaOutfits)]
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
