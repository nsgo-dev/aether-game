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
		desc:     "天穹城骑士团制式常服，象牙白战袍配钴蓝百褶裙与天穹披风。",
		topHex:   0xf7efe0, skirtHex: 0x3452a8, shoeHex: 0x2c3b66,
		trimHex:  0xf2c14e, cloakHex: 0x2a66c0, gemHex: 0x66e3ff,
	},
	{
		id: 1, name: "绯红骑士", tag: "基础礼装",
		desc:     "琥珀高地炎誓骑士战装，深红上衣配暗金护肩与猩红绒披风。",
		topHex:   0xb82c3d, skirtHex: 0x3b1b26, shoeHex: 0x2c2229,
		trimHex:  0xf0b844, cloakHex: 0x991b2a, gemHex: 0xff6b81,
	},
	{
		id: 2, name: "潮汐礼装 · 星澜", tag: "基础礼装",
		desc:     "沉没神殿潮汐祭司盛装，深海蓝礼服配碧青下摆与银蓝流光披风。",
		topHex:   0x216ea8, skirtHex: 0x45b8ca, shoeHex: 0x2e648a,
		trimHex:  0xffe296, cloakHex: 0x2b9ec2, gemHex: 0x7ef2ff,
	},
	{
		id: 3, name: "翡翠林语", tag: "基础礼装",
		desc:     "银叶林巡林游侠旅装，翠绿轻甲配暖棕下装与林语披风。",
		topHex:   0x2f7d4e, skirtHex: 0x5c4129, shoeHex: 0x47301e,
		trimHex:  0xd9b85b, cloakHex: 0x256940, gemHex: 0x78f0a4,
	},
	{
		id: 4, name: "星落礼服", tag: "限定外观", crystalCost: 600,
		desc:     "星落之夜限定华服，深紫星穹织锦配鎏金星辉肩饰与紫晶王冠。",
		topHex:   0x6245b8, skirtHex: 0x372678, shoeHex: 0x3b2a70,
		trimHex:  0xf7d674, cloakHex: 0x6f4cc7, gemHex: 0xdfb8ff,
	},
	{
		id: 5, name: "霜雪圣使", tag: "限定外观", crystalCost: 600,
		desc:     "龙脊雪原冰晶礼装，冰川浅蓝斗篷配霜蓝裙甲与寒晶额冠。",
		topHex:   0xcce9fc, skirtHex: 0x3673b0, shoeHex: 0x5782ad,
		trimHex:  0xc8eeff, cloakHex: 0x56a3dc, gemHex: 0x99f6ff,
	},
	{
		id: 6, name: "曜金王庭", tag: "典藏外观", crystalCost: 800,
		desc:     "天穹王座典藏圣装，暖金织锦配皇室酒红披风与耀金圣冠。",
		topHex:   0xf2d280, skirtHex: 0x7a2434, shoeHex: 0x634519,
		trimHex:  0xffd24c, cloakHex: 0x8f2436, gemHex: 0xffe76b,
	},
	{
		id: 7, name: "暗影夜行", tag: "典藏外观", crystalCost: 800,
		desc:     "暮影同盟夜行者礼装，玄黑风衣配紫晶银饰与暗夜无声披风。",
		topHex:   0x252938, skirtHex: 0x181a24, shoeHex: 0x14151e,
		trimHex:  0xa78bfa, cloakHex: 0x1f2236, gemHex: 0xc084fc,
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
