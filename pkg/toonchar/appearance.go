package toonchar

import (
	"image"
	"image/color"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// ColorPreset describes a named RGB customization swatch.
type ColorPreset struct {
	Name string
	RGB  [3]uint8
	Hex  uint32
}

// SkinPreset describes one anime skin tone swatch (256x256 face RGB + 3D material tint).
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

// FemaleHairNames and MaleHairNames label the 4 distinct 3D hairstyles per gender.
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

// BuildCharacterMeshesForAppearance builds the 6-part sculpted anime character
// meshes matching gender, class weapon, custom 3D hairstyle, and body height scale.
func BuildCharacterMeshesForAppearance(bundle *RigBundle, classIdx, gender uint8, ap protocol.Appearance) CharacterMeshes {
	ap = ap.Normalize()
	cm := BuildCharacterMeshesForGender(bundle, classIdx, gender)
	cm.Hair = buildCustomHairMesh(bundle, gender%2 == GenderMale, ap.HairStyle)
	return cm
}

func buildCustomHairMesh(bundle *RigBundle, isMale bool, style uint8) render3d.SkinnedMesh {
	var hair skinnedBuilder
	jpos := func(idx int) math3d.Vec3 {
		return bundle.RestWorld[idx].TransformPoint(math3d.Vec3{})
	}
	head := jpos(JointHead)
	if isMale {
		head = head.Add(math3d.Vec3{Y: 0.03})
	}
	hairL1 := jpos(JointHairL1)
	hairL2 := jpos(JointHairL2)
	hairR1 := jpos(JointHairR1)
	hairR2 := jpos(JointHairR2)
	cape1 := jpos(JointCape1)

	if !isMale {
		// Base anime hair crown shared by all female hairstyles.
		hair.addSphere(head.Add(math3d.Vec3{Y: 0.045, Z: -0.030}), math3d.Vec3{X: 0.198, Y: 0.188, Z: 0.200}, 14, 18, JointHead)
		// Front bangs & face-framing side locks.
		for _, bx := range []float32{-0.105, -0.038, 0.035, 0.102} {
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: bx * 0.72, Y: 0.175, Z: 0.10}), rx: 0.040, rz: 0.032, v: 0.15},
				{pos: head.Add(math3d.Vec3{X: bx, Y: 0.10, Z: 0.165}), rx: 0.030, rz: 0.024, v: 0.55},
				{pos: head.Add(math3d.Vec3{X: bx * 1.08, Y: 0.025, Z: 0.185}), rx: 0.010, rz: 0.010, v: 0.95},
			}, 8, 0, JointHead)
		}
		for _, sx := range [2]float32{-1, 1} {
			sideDrop := float32(-0.22)
			if style == 2 {
				sideDrop = -0.14 // playful bob curls near chin
			}
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: sx * 0.142, Y: 0.10, Z: 0.075}), rx: 0.046, rz: 0.038, v: 0.20},
				{pos: head.Add(math3d.Vec3{X: sx * 0.162, Y: -0.04, Z: 0.105}), rx: 0.036, rz: 0.030, v: 0.60},
				{pos: head.Add(math3d.Vec3{X: sx * 0.145, Y: sideDrop, Z: 0.092}), rx: 0.014, rz: 0.014, v: 0.98},
			}, 8, 0, JointHead)
		}

		switch style % 4 {
		case 0: // Twin-Tails (classic Genshin SpringBone twin-tails)
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{Y: 0.10, Z: -0.055}), rx: 0.185, rz: 0.135, v: 0.20},
				{pos: head.Add(math3d.Vec3{Y: -0.04, Z: -0.080}), rx: 0.195, rz: 0.125, v: 0.55},
				{pos: head.Add(math3d.Vec3{Y: -0.22, Z: -0.100}), rx: 0.155, rz: 0.085, v: 0.95},
			}, 14, 0.06, JointHead)
			hair.addLoft([]loftRing{
				{pos: hairL1.Add(math3d.Vec3{Y: 0.025}), rx: 0.052, rz: 0.048, v: 0.25},
				{pos: hairL1.Add(math3d.Vec3{X: -0.05, Y: -0.14, Z: -0.03}), rx: 0.060, rz: 0.055, v: 0.55},
				{pos: hairL1.Add(math3d.Vec3{X: -0.07, Y: -0.28, Z: -0.05}), rx: 0.048, rz: 0.044, v: 0.75},
			}, 10, 0, JointHairL1)
			hair.addLoft([]loftRing{
				{pos: hairL2.Add(math3d.Vec3{Y: 0.02}), rx: 0.048, rz: 0.044, v: 0.72},
				{pos: hairL2.Add(math3d.Vec3{X: -0.04, Y: -0.18, Z: -0.04}), rx: 0.038, rz: 0.035, v: 0.88},
				{pos: hairL2.Add(math3d.Vec3{X: -0.07, Y: -0.36, Z: -0.06}), rx: 0.009, rz: 0.009, v: 0.99},
			}, 10, 0, JointHairL2)
			hair.addLoft([]loftRing{
				{pos: hairR1.Add(math3d.Vec3{Y: 0.025}), rx: 0.052, rz: 0.048, v: 0.25},
				{pos: hairR1.Add(math3d.Vec3{X: 0.05, Y: -0.14, Z: -0.03}), rx: 0.060, rz: 0.055, v: 0.55},
				{pos: hairR1.Add(math3d.Vec3{X: 0.07, Y: -0.28, Z: -0.05}), rx: 0.048, rz: 0.044, v: 0.75},
			}, 10, 0, JointHairR1)
			hair.addLoft([]loftRing{
				{pos: hairR2.Add(math3d.Vec3{Y: 0.02}), rx: 0.048, rz: 0.044, v: 0.72},
				{pos: hairR2.Add(math3d.Vec3{X: 0.04, Y: -0.18, Z: -0.04}), rx: 0.038, rz: 0.035, v: 0.88},
				{pos: hairR2.Add(math3d.Vec3{X: 0.07, Y: -0.36, Z: -0.06}), rx: 0.009, rz: 0.009, v: 0.99},
			}, 10, 0, JointHairR2)

		case 1: // Long Flowing Straight Hair cascading cleanly down the back
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{Y: 0.12, Z: -0.05}), rx: 0.205, rz: 0.145, v: 0.15},
				{pos: head.Add(math3d.Vec3{Y: -0.08, Z: -0.10}), rx: 0.220, rz: 0.115, v: 0.42},
				{pos: head.Add(math3d.Vec3{Y: -0.32, Z: -0.15}), rx: 0.235, rz: 0.072, v: 0.70},
				{pos: head.Add(math3d.Vec3{Y: -0.56, Z: -0.18}), rx: 0.195, rz: 0.045, v: 0.96},
			}, 16, 0.05, JointHead)

		case 2: // Playful Rounded Bob Cut hugging chin & nape
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{Y: 0.12, Z: -0.04}), rx: 0.212, rz: 0.185, v: 0.20},
				{pos: head.Add(math3d.Vec3{Y: -0.03, Z: -0.05}), rx: 0.228, rz: 0.195, v: 0.58},
				{pos: head.Add(math3d.Vec3{Y: -0.15, Z: -0.04}), rx: 0.168, rz: 0.145, v: 0.94},
			}, 16, 0.03, JointHead)

		default: // Heroic High Ponytail (Jean-style sweeping back ponytail)
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{Y: 0.10, Z: -0.05}), rx: 0.190, rz: 0.145, v: 0.20},
				{pos: head.Add(math3d.Vec3{Y: -0.08, Z: -0.08}), rx: 0.150, rz: 0.105, v: 0.85},
			}, 14, 0, JointHead)
			hair.addSphere(head.Add(math3d.Vec3{Y: 0.14, Z: -0.19}), math3d.Vec3{X: 0.055, Y: 0.055, Z: 0.055}, 8, 10, JointHead)
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{Y: 0.14, Z: -0.20}), rx: 0.052, rz: 0.048, v: 0.20},
				{pos: head.Add(math3d.Vec3{Y: 0.02, Z: -0.28}), rx: 0.088, rz: 0.068, v: 0.48},
				{pos: head.Add(math3d.Vec3{Y: -0.24, Z: -0.26}), rx: 0.075, rz: 0.055, v: 0.78},
				{pos: head.Add(math3d.Vec3{Y: -0.48, Z: -0.22}), rx: 0.014, rz: 0.014, v: 0.99},
			}, 12, 0.04, JointHead)
		}
		return hair.build()
	}

	// Male Hairstyles (0=Layered Short, 1=Low Ponytail, 2=Side-Swept Prince, 3=Spiky Hero)
	hair.addSphere(head.Add(math3d.Vec3{Y: 0.055, Z: -0.025}), math3d.Vec3{X: 0.205, Y: 0.195, Z: 0.205}, 14, 18, JointHead)
	hair.addLoft([]loftRing{
		{pos: head.Add(math3d.Vec3{Y: 0.10, Z: -0.05}), rx: 0.192, rz: 0.140, v: 0.18},
		{pos: head.Add(math3d.Vec3{Y: -0.04, Z: -0.08}), rx: 0.178, rz: 0.125, v: 0.52},
		{pos: head.Add(math3d.Vec3{Y: -0.16, Z: -0.09}), rx: 0.125, rz: 0.078, v: 0.92},
	}, 14, 0.05, JointHead)

	for _, sx := range [2]float32{-1, 1} {
		hair.addLoft([]loftRing{
			{pos: head.Add(math3d.Vec3{X: sx * 0.150, Y: 0.10, Z: 0.06}), rx: 0.044, rz: 0.036, v: 0.22},
			{pos: head.Add(math3d.Vec3{X: sx * 0.165, Y: -0.01, Z: 0.085}), rx: 0.030, rz: 0.026, v: 0.65},
			{pos: head.Add(math3d.Vec3{X: sx * 0.145, Y: -0.10, Z: 0.075}), rx: 0.010, rz: 0.010, v: 0.98},
		}, 8, 0, JointHead)
	}

	switch style % 4 {
	case 0: // Layered Short Knight Bangs
		for _, bx := range []float32{-0.115, -0.045, 0.025, 0.095} {
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: bx * 0.7, Y: 0.185, Z: 0.09}), rx: 0.044, rz: 0.034, v: 0.14},
				{pos: head.Add(math3d.Vec3{X: bx + 0.02, Y: 0.115, Z: 0.165}), rx: 0.032, rz: 0.024, v: 0.55},
				{pos: head.Add(math3d.Vec3{X: bx + 0.045, Y: 0.045, Z: 0.182}), rx: 0.010, rz: 0.010, v: 0.96},
			}, 8, 0, JointHead)
		}
		for _, sp := range [][3]float32{{-0.08, 0.22, -0.04}, {0.06, 0.24, -0.02}, {0.0, 0.23, -0.10}} {
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: sp[0], Y: sp[1] - 0.05, Z: sp[2]}), rx: 0.050, rz: 0.045, v: 0.2},
				{pos: head.Add(math3d.Vec3{X: sp[0] * 1.4, Y: sp[1] + 0.04, Z: sp[2] - 0.04}), rx: 0.012, rz: 0.012, v: 0.95},
			}, 8, 0, JointHead)
		}

	case 1: // Diluc / Zhongli Low Ponytail + Sharp Framed Bangs
		for _, bx := range []float32{-0.10, -0.03, 0.04, 0.11} {
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: bx * 0.7, Y: 0.185, Z: 0.09}), rx: 0.042, rz: 0.032, v: 0.15},
				{pos: head.Add(math3d.Vec3{X: bx, Y: 0.10, Z: 0.168}), rx: 0.028, rz: 0.022, v: 0.58},
				{pos: head.Add(math3d.Vec3{X: bx * 1.05, Y: 0.02, Z: 0.182}), rx: 0.010, rz: 0.010, v: 0.96},
			}, 8, 0, JointHead)
		}
		// Sleek low ponytail cascading behind shoulder blades.
		hair.addLoft([]loftRing{
			{pos: head.Add(math3d.Vec3{Y: -0.10, Z: -0.14}), rx: 0.055, rz: 0.048, v: 0.25},
			{pos: cape1.Add(math3d.Vec3{Y: 0.08, Z: -0.06}), rx: 0.072, rz: 0.058, v: 0.55},
			{pos: cape1.Add(math3d.Vec3{Y: -0.18, Z: -0.09}), rx: 0.058, rz: 0.046, v: 0.80},
			{pos: cape1.Add(math3d.Vec3{Y: -0.40, Z: -0.11}), rx: 0.012, rz: 0.012, v: 0.99},
		}, 10, 0, JointCape1)

	case 2: // Side-Swept Asymmetrical Prince Bangs
		for i, bx := range []float32{-0.11, -0.05, 0.01, 0.07, 0.12} {
			drop := float32(0.055)
			if i <= 1 {
				drop = -0.035 // long dramatic sweep framing left cheek
			}
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: bx * 0.65, Y: 0.19, Z: 0.085}), rx: 0.044, rz: 0.034, v: 0.15},
				{pos: head.Add(math3d.Vec3{X: bx - 0.02, Y: 0.10, Z: 0.17}), rx: 0.034, rz: 0.025, v: 0.55},
				{pos: head.Add(math3d.Vec3{X: bx - 0.04, Y: drop, Z: 0.182}), rx: 0.011, rz: 0.011, v: 0.96},
			}, 8, 0, JointHead)
		}

	default: // Spiky Energetic Anime Hero Crown
		for _, bx := range []float32{-0.11, -0.04, 0.03, 0.10} {
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: bx * 0.7, Y: 0.185, Z: 0.095}), rx: 0.042, rz: 0.032, v: 0.15},
				{pos: head.Add(math3d.Vec3{X: bx, Y: 0.07, Z: 0.175}), rx: 0.012, rz: 0.012, v: 0.95},
			}, 8, 0, JointHead)
		}
		for _, sp := range [][3]float32{
			{-0.13, 0.21, -0.02}, {-0.05, 0.26, -0.05}, {0.05, 0.27, -0.04},
			{0.13, 0.22, -0.01}, {-0.08, 0.22, -0.13}, {0.08, 0.23, -0.13},
		} {
			hair.addLoft([]loftRing{
				{pos: head.Add(math3d.Vec3{X: sp[0] * 0.7, Y: sp[1] - 0.07, Z: sp[2] * 0.7}), rx: 0.054, rz: 0.048, v: 0.2},
				{pos: head.Add(math3d.Vec3{X: sp[0] * 1.45, Y: sp[1] + 0.07, Z: sp[2] * 1.35}), rx: 0.012, rz: 0.012, v: 0.98},
			}, 8, 0, JointHead)
		}
	}
	return hair.build()
}

// AnimeFaceAlbedoImageCustom renders a 256x256 anime face honoring gender plus
// all custom face parameters (SkinTone, EyeColor, EyeStyle, EyeSize).
func AnimeFaceAlbedoImageCustom(gender uint8, ap protocol.Appearance) *image.NRGBA {
	ap = ap.Normalize()
	isMale := gender%2 == GenderMale
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	skin := SkinPalettes[ap.SkinTone].Face
	eyeColor := EyePalettes[ap.EyeColor].RGB
	lash := color.NRGBA{R: 46, G: 34, B: 56, A: 255}
	brow := color.NRGBA{R: 88, G: 72, B: 98, A: 255}
	if isMale {
		brow = color.NRGBA{R: 58, G: 48, B: 68, A: 255}
	}
	blush := color.NRGBA{R: 248, G: 168, B: 168, A: 255}
	mouth := color.NRGBA{R: 208, G: 122, B: 122, A: 255}
	if isMale {
		mouth = color.NRGBA{R: 174, G: 114, B: 108, A: 255}
	}
	nose := color.NRGBA{
		R: uint8(max(0, int(skin.R)-26)),
		G: uint8(max(0, int(skin.G)-40)),
		B: uint8(max(0, int(skin.B)-40)),
		A: 255,
	}

	eyeDeep := color.NRGBA{
		R: uint8(int(eyeColor[0]) * 36 / 100),
		G: uint8(int(eyeColor[1]) * 36 / 100),
		B: uint8(int(eyeColor[2]) * 46 / 100),
		A: 255,
	}
	eyeMid := color.NRGBA{R: eyeColor[0], G: eyeColor[1], B: eyeColor[2], A: 255}
	eyeGlow := color.NRGBA{
		R: uint8(min(255, int(eyeColor[0])+98)),
		G: uint8(min(255, int(eyeColor[1])+98)),
		B: uint8(min(255, int(eyeColor[2])+98)),
		A: 255,
	}

	eyeScale := 0.86 + float64(ap.EyeSize)*0.075 // 0.86 .. 1.16
	blushAlpha := 0.40
	baseEyeRy := 0.084
	baseIrisRy := 0.070
	browThick := 0.0085
	if isMale {
		blushAlpha = 0.08
		baseEyeRy = 0.064
		baseIrisRy = 0.056
		browThick = 0.0125
	}
	if ap.EyeStyle == 2 { // Sharp confident tilted eyes
		baseEyeRy *= 0.86
		baseIrisRy *= 0.90
	} else if ap.EyeStyle == 3 { // Starlight wide expressive anime eyes
		baseEyeRy *= 1.08
		baseIrisRy *= 1.08
	}
	eyeRx := 0.095 * eyeScale
	eyeRy := baseEyeRy * eyeScale
	irisRx := 0.064 * eyeScale
	irisRy := baseIrisRy * eyeScale

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			c := skin

			// Soft cheek blush under both eyes.
			for _, cx := range [2]float64{0.30, 0.70} {
				dx := (u - cx) / 0.095
				dy := (v - 0.62) / 0.038
				d2 := dx*dx + dy*dy
				if d2 < 1.0 {
					w := float32(math.Pow(1.0-d2, 1.5) * blushAlpha)
					c = blendNRGBA(c, blush, w)
				}
			}

			// Eyebrows customized by gender & eye style.
			for idx, cx := range [2]float64{0.34, 0.66} {
				side := float64(1)
				if idx == 0 {
					side = -1
				}
				du := u - cx
				if math.Abs(du) < 0.094 {
					archV := 0.375 + 0.014*math.Pow(du/0.088, 2) + side*du*0.04
					switch {
					case isMale || ap.EyeStyle == 2:
						archV = 0.396 - side*du*0.09
					case ap.EyeStyle == 1: // Gentle drooping brow
						archV = 0.382 + side*du*0.10
					}
					if math.Abs(v-archV) < browThick {
						c = blendNRGBA(c, brow, 0.88)
					}
				}
			}

			// Expressive Genshin almond/drooping/sharp/starlight eyes.
			for idx, cx := range [2]float64{0.345, 0.655} {
				side := float64(1)
				if idx == 0 {
					side = -1
				}
				du := u - cx
				tilt := 0.0
				switch ap.EyeStyle {
				case 1: // Gentle drooping outer corner
					tilt = side * du * 0.14
				case 2: // Sharp cat-like upward outer corner
					tilt = -side * du * 0.18
				}
				vAdj := v - tilt

				ex := du / eyeRx
				ey := (vAdj - 0.51) / eyeRy
				if ex*ex+ey*ey <= 1.0 {
					scl := color.NRGBA{R: 252, G: 252, B: 255, A: 255}
					if vAdj < 0.475 {
						scl = color.NRGBA{R: 222, G: 228, B: 242, A: 255}
					}
					c = scl
				}
				ix := du / irisRx
				iy := (vAdj - 0.515) / irisRy
				ir2 := ix*ix + iy*iy
				if ir2 <= 1.0 {
					t := float32(math.Max(0, math.Min(1, (vAdj-0.445)/0.14)))
					ic := blendNRGBA(eyeDeep, eyeMid, t)
					if vAdj > 0.535 && ir2 < 0.74 {
						glowW := float32(math.Min(1, (vAdj-0.535)/0.055))
						ic = blendNRGBA(ic, eyeGlow, glowW*0.78)
					}
					if ir2 > 0.82 {
						ic = blendNRGBA(ic, lash, 0.65)
					}
					c = ic
				}
				// Pupil
				px := du / (0.025 * eyeScale)
				py := (vAdj - 0.512) / (0.030 * eyeScale)
				if px*px+py*py <= 1.0 {
					c = eyeDeep
				}
				// Upper eyelash line
				if math.Abs(du) < eyeRx*1.1 {
					lashV := (0.51 - eyeRy*0.92) + 0.030*math.Pow(du/(eyeRx*1.1), 2) - side*du*0.035 + tilt
					thick := 0.015 * (1.0 - 0.35*math.Abs(du)/(eyeRx*1.1))
					if math.Abs(v-lashV) < thick {
						c = lash
					}
				}
				// Crisp anime starlight catchlights (plus 4-point star sparkle for EyeStyle==3!)
				h1x := (u - (cx - 0.026*eyeScale)) / (0.020 * eyeScale)
				h1y := (vAdj - (0.51 - 0.034*eyeScale)) / (0.020 * eyeScale)
				h2x := (u - (cx + 0.024*eyeScale)) / (0.011 * eyeScale)
				h2y := (vAdj - (0.51 + 0.036*eyeScale)) / (0.011 * eyeScale)
				if h1x*h1x+h1y*h1y <= 1.0 || h2x*h2x+h2y*h2y <= 1.0 {
					c = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
				}
				if ap.EyeStyle == 3 {
					// Radiant 4-point diamond star right in the center of the iris!
					sx := math.Abs(du) / (0.034 * eyeScale)
					sy := math.Abs(vAdj-0.514) / (0.034 * eyeScale)
					if math.Sqrt(sx)+math.Sqrt(sy) < 1.05 {
						c = color.NRGBA{R: 255, G: 252, B: 224, A: 255}
					}
				}
			}

			// Minimal anime nose highlight/shadow dot.
			nx := (u - 0.50) / 0.008
			ny := (v - 0.615) / 0.010
			if nx*nx+ny*ny <= 1.0 {
				c = nose
			}

			// Curved anime smile.
			du := u - 0.50
			if math.Abs(du) < 0.046 {
				smileV := 0.718 - 0.008*math.Pow(du/0.046, 2)
				if math.Abs(v-smileV) < 0.0075 {
					c = mouth
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// AnimeOutfitAlbedoImageCustom generates a 256x256 fabric texture using either the
// class default palette (outfitColor==0) or one of the 5 custom colorways (1..5).
func AnimeOutfitAlbedoImageCustom(classIdx, outfitColor uint8) *image.NRGBA {
	if outfitColor%6 == 0 {
		return AnimeOutfitAlbedoImage(classIdx)
	}
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	var topCol, botCol, foldCol, goldCol color.NRGBA
	goldCol = color.NRGBA{R: 234, G: 202, B: 112, A: 255}
	switch outfitColor % 6 {
	case 1: // Royal Azure
		topCol = color.NRGBA{R: 238, G: 244, B: 250, A: 255}
		botCol = color.NRGBA{R: 48, G: 108, B: 196, A: 255}
		foldCol = color.NRGBA{R: 32, G: 72, B: 146, A: 255}
	case 2: // Anemo Emerald
		topCol = color.NRGBA{R: 244, G: 248, B: 242, A: 255}
		botCol = color.NRGBA{R: 58, G: 170, B: 128, A: 255}
		foldCol = color.NRGBA{R: 38, G: 122, B: 92, A: 255}
	case 3: // Astral Violet
		topCol = color.NRGBA{R: 132, G: 86, B: 198, A: 255}
		botCol = color.NRGBA{R: 58, G: 38, B: 120, A: 255}
		foldCol = color.NRGBA{R: 38, G: 24, B: 84, A: 255}
	case 4: // Crimson Knight: crisp ivory-rose blouse + rich crimson coat/skirt & gold trim
		topCol = color.NRGBA{R: 244, G: 234, B: 236, A: 255}
		botCol = color.NRGBA{R: 186, G: 46, B: 58, A: 255}
		foldCol = color.NRGBA{R: 128, G: 28, B: 40, A: 255}
	default: // Ivory Gold
		topCol = color.NRGBA{R: 250, G: 246, B: 236, A: 255}
		botCol = color.NRGBA{R: 224, G: 208, B: 174, A: 255}
		foldCol = color.NRGBA{R: 182, G: 162, B: 124, A: 255}
	}

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			grad := float32(math.Min(1, math.Max(0, (v-0.18)/0.62)))
			c := blendNRGBA(topCol, botCol, grad)
			pleat := 0.5 + 0.5*math.Sin(u*math.Pi*16)
			if pleat < 0.35 {
				c = blendNRGBA(c, foldCol, float32((0.35-pleat)*0.55))
			}
			if v > 0.90 && v < 0.955 {
				c = goldCol
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}
