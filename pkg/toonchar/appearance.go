package toonchar

import "image/color"

// ColorPreset describes a named RGB customization swatch.
type ColorPreset struct {
	Name string
	RGB  [3]uint8
	Hex  uint32
}

// SkinPreset describes one anime skin tone swatch.
type SkinPreset struct {
	Name   string
	Face   color.NRGBA
	MatRGB [3]float32
	Hex    uint32
}

// HairPalettes lists the 8 Genshin-inspired anime hair color swatches.
var HairPalettes = [8]ColorPreset{
	{Name: "霜银", RGB: [3]uint8{230, 236, 248}, Hex: 0xe6ecf8},
	{Name: "晨金", RGB: [3]uint8{246, 214, 142}, Hex: 0xf6d68e},
	{Name: "星紫", RGB: [3]uint8{124, 90, 196}, Hex: 0x7c5ac4},
	{Name: "绯红", RGB: [3]uint8{216, 68, 72}, Hex: 0xd84448},
	{Name: "墨黑", RGB: [3]uint8{46, 50, 68}, Hex: 0x2e3244},
	{Name: "翠风", RGB: [3]uint8{74, 192, 152}, Hex: 0x4ac098},
	{Name: "樱粉", RGB: [3]uint8{244, 156, 196}, Hex: 0xf49cc4},
	{Name: "碧蓝", RGB: [3]uint8{74, 168, 240}, Hex: 0x4aa8f0},
}

// EyePalettes lists the 8 jewel-gradient anime iris colors.
var EyePalettes = [8]ColorPreset{
	{Name: "天蓝", RGB: [3]uint8{62, 160, 245}, Hex: 0x3ea0f5},
	{Name: "琥珀", RGB: [3]uint8{238, 174, 54}, Hex: 0xeeae36},
	{Name: "翠绿", RGB: [3]uint8{58, 198, 134}, Hex: 0x3ac686},
	{Name: "星紫", RGB: [3]uint8{186, 98, 240}, Hex: 0xba62f0},
	{Name: "绯红", RGB: [3]uint8{228, 72, 82}, Hex: 0xe44852},
	{Name: "冰青", RGB: [3]uint8{76, 218, 234}, Hex: 0x4cdaea},
	{Name: "樱粉", RGB: [3]uint8{242, 126, 178}, Hex: 0xf27eb2},
	{Name: "曜黑", RGB: [3]uint8{62, 68, 92}, Hex: 0x3e445c},
}

// SkinPalettes lists the 4 anime skin tones.
var SkinPalettes = [4]SkinPreset{
	{Name: "瓷白", Face: color.NRGBA{R: 254, G: 236, B: 224, A: 255}, MatRGB: [3]float32{0.98, 0.86, 0.78}, Hex: 0xfeece0},
	{Name: "暖白", Face: color.NRGBA{R: 248, G: 224, B: 204, A: 255}, MatRGB: [3]float32{0.95, 0.80, 0.70}, Hex: 0xf8e0cc},
	{Name: "柔麦", Face: color.NRGBA{R: 232, G: 196, B: 168, A: 255}, MatRGB: [3]float32{0.86, 0.68, 0.56}, Hex: 0xe8c4a8},
	{Name: "小麦", Face: color.NRGBA{R: 204, G: 158, B: 126, A: 255}, MatRGB: [3]float32{0.74, 0.54, 0.42}, Hex: 0xcc9e7e},
}

// OutfitPalettes defines the 6 outfit colorways (0 = Class Default).
var OutfitPalettes = [6]ColorPreset{
	{Name: "职业默认", RGB: [3]uint8{148, 163, 184}, Hex: 0x94a3b8},
	{Name: "皇家蔚蓝", RGB: [3]uint8{52, 108, 192}, Hex: 0x346cc0},
	{Name: "翡翠风咏", RGB: [3]uint8{66, 172, 132}, Hex: 0x42ac84},
	{Name: "曜夜星紫", RGB: [3]uint8{102, 68, 176}, Hex: 0x6644b0},
	{Name: "绯红骑士", RGB: [3]uint8{186, 48, 58}, Hex: 0xba303a},
	{Name: "圣白鎏金", RGB: [3]uint8{236, 224, 192}, Hex: 0xece0c0},
}

// FemaleHairNames and MaleHairNames label the 4 hairstyles per gender.
var FemaleHairNames = [4]string{"双马尾", "优雅长直", "俏皮短发", "活力高马尾"}
var MaleHairNames = [4]string{"碎盖短发", "狼尾低马尾", "侧分刘海", "凛冽刺发"}

// EyeStyleNames labels the 4 anime eye shapes.
var EyeStyleNames = [4]string{"灵动杏眼", "温柔垂眼", "锐利丹凤", "星瞳闪耀"}

// BodyScaleFactor maps discrete BodyScale (0..4) to a height multiplier in [0.92, 1.08].
func BodyScaleFactor(scale uint8) float32 {
	if scale > 4 {
		scale = 2
	}
	return 0.92 + float32(scale)*0.04
}
