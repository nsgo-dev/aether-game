package main

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/world3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// The palette assets export one opaque primitive each. Scene meshes using a shared animated material are uploaded separately.
var fieldProps = append([]string{
	"island", "glider", "stalker", "oracle", "sentinel", "frostheart", "starcore", "seraph", "pinions",
	"windseed", "purse", "ore", "quarry", "sunleaf", "sprout", "silverfish", "lilies",
	"gear", "essence", "provisions", "waypoint", "keeper", "fountain", "lantern", "pier", "bollard", "dais",
}, districtProps...)

var districtProps = []string{
	"tea_stand", "ema_rack", "lantern_rope", "firewood_sled", "amphorae", "pergola",
	"moon_bridge", "embankment", "snow_fence", "sea_wall", "granite", "sandstone", "drift", "souk",
	"timber_quay", "bougainvillea", "canal_house", "tea_pavilion", "river_punt", "vermilion_gate", "hill_pagoda", "flower_cherry", "stone_light",
	"timber_hall", "red_cabin", "snow_spruce", "sun_pyramid", "sun_gate", "lotus_column", "date_palm",
	"azure_dome", "white_villa", "sail_mill", "sail_rotor", "cypress", "slate_walk", "shrine_walk", "tile_walk", "wood_walk", "gold_walk",
}

var fieldScenery = []string{"cloud", "cascade", "spire", "grass", "glass"}

const fieldPath = "assets/models/field/"

func fieldFile(name string) string {
	if name == "glider" {
		return "glider.glb"
	}
	return "field/" + name + ".glb"
}

//go:embed assets/models/world/*.glb
var embeddedWorldFS embed.FS

type worldPropPart struct {
	mesh      *render3d.GPUMesh
	mat       *toonchar.EnvMaterial
	isFoliage bool
	reach     float32
}

// worldPropGPU stores the draw data for textured scenery and companions.
type worldPropGPU struct {
	parts  []worldPropPart
	relief []worldPropPart
}

func (p *worldPropGPU) valid() bool {
	return p != nil && len(p.parts) > 0
}

// paintHouseCraft copies the two building-sheet finishes the cottage and inn use (plaster and stone, from the landscape craft sheet) into their atlas. It touches no other region, so the renderer repaints a house atlas with it once the real sheet downloads.
func paintHouseCraft(atlas *image.RGBA, craft image.Image) {
	draw.Draw(atlas, image.Rect(512, 0, 912, 400), craft, image.Pt(845, 9), draw.Src)
	draw.Draw(atlas, image.Rect(512, 512, 912, 912), craft, image.Pt(427, 427), draw.Src)
}

// Project the shingles and timber over the cottage and inn while keeping Kiln's other swatches in the same draw. The lowest strip holds the original colour atlas. craft is the landscape craft sheet (or its placeholder until it downloads).
func houseAtlas(doc *gltf.Document, inn bool, craft image.Image) (*image.RGBA, error) {
	if len(doc.Meshes) != 1 || len(doc.Meshes[0].Primitives) != 1 || len(doc.Materials) != 1 || doc.Materials[0].BaseColorTexture == nil {
		return nil, fmt.Errorf("expected a single building palette")
	}
	p := &doc.Meshes[0].Primitives[0]
	base := doc.Materials[0].BaseColorTexture
	if base.TextureIndex < 0 || base.TextureIndex >= len(doc.Textures) {
		return nil, fmt.Errorf("invalid building texture index %d", base.TextureIndex)
	}
	palette, err := doc.DecodeImage(doc.Textures[base.TextureIndex].Source)
	if err != nil {
		return nil, err
	}
	roof, err := decodeEmbeddedArtImage("tex_roof.jpg")
	if err != nil {
		return nil, err
	}
	timber, err := decodeEmbeddedArtImage("tex_timber.jpg")
	if err != nil {
		return nil, err
	}
	if palette.Bounds().Dy() > 128 || palette.Bounds().Dx() > 512 || len(p.TexCoords0) != len(p.Positions) {
		return nil, fmt.Errorf("incompatible building palette")
	}
	atlas := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	paintHouseCraft(atlas, craft)
	draw.Draw(atlas, image.Rect(0, 0, 512, 512), roof, image.Point{}, draw.Src)
	draw.Draw(atlas, image.Rect(0, 512, 512, 896), timber, image.Point{}, draw.Src)
	draw.Draw(atlas, image.Rect(0, 896, 512, 1024), palette, image.Point{}, draw.Src)
	if inn {
		// Warm clay glaze, preserving the same dark grout and edge highlights.
		for y := 0; y < 512; y++ {
			for x := 0; x < 512; x++ {
				c := atlas.RGBAAt(x, y)
				atlas.SetRGBA(x, y, color.RGBA{R: uint8(min(255, int(c.G)*3/2)), G: uint8((int(c.G) + int(c.R)) / 2), B: c.B / 2, A: 255})
			}
		}
	}
	eaves, depth := float32(3.9), float32(2.84)
	if inn {
		eaves, depth = 4.76, 3.43
	}
	for i, uv := range p.TexCoords0 {
		x, y := uv.X*float32(palette.Bounds().Dx()), uv.Y*float32(palette.Bounds().Dy())
		r, g, b, _ := palette.At(int(x), int(y)).RGBA()
		y += 896
		pos := p.Positions[i]
		// Match the sRGB materials in sanctuary.house by colour rather than by part order.
		switch (r>>8)<<16 | (g>>8)<<8 | b>>8 {
		case 0x197682, 0x276578, 0xac3152, 0xc66542:
			// The projecting gable medallions share the roof colours but sit beyond the shingle ends.
			if pos.Y >= eaves-.01 && pos.Z >= -depth-.01 && pos.Z <= depth+.01 {
				x = 256 + 242*pos.Z/depth
				y = 492 - 465*(pos.Y-eaves)/2.35
			}
		case 0xece1c6:
			x = 712 + pos.X*50 + pos.Z*4
			y = 380 - pos.Y*48
		case 0x7487a6, 0x7889ad, 0xc3ac86:
			x = 712 + pos.X*51 + pos.Z*5
			y = 821 - pos.Y*37
		case 0xaa6241, 0x512d2c, 0x885039:
			x = 256 + 66*pos.X
			y = 841 - 310*pos.Y/(eaves+3)
		}
		p.TexCoords0[i] = math3d.Vec2{X: x / 1024, Y: y / 1024}
	}
	return atlas, nil
}

func loadWorldPropGPU(
	cx *core.Scope,
	dev *gpu.Device,
	envPipe *toonchar.EnvRenderer,
	defaults *render3d.MaterialDefaults,
	envRampTex *render3d.GPUTexture,
	fileName string,
	windSway float32,
	cpuMeshes map[*render3d.GPUMesh]render3d.Mesh,
	landscape *landscapeTextures,
) *worldPropGPU {
	raw, err := embeddedWorldFS.ReadFile("assets/models/world/" + fileName)
	if err != nil {
		return nil
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil
	}

	var building *image.RGBA
	if fileName == "world_cottage.glb" || fileName == "world_tavern.glb" {
		building, err = houseAtlas(doc, fileName == "world_tavern.glb", landscape.sheets.craft)
		if err != nil {
			return nil
		}
	}
	imgCache := map[int]*render3d.GPUTexture{}
	getTex := func(matIdx int) *render3d.GPUTexture {
		if matIdx < 0 || matIdx >= len(doc.Materials) {
			return nil
		}
		m := doc.Materials[matIdx]
		if m.BaseColorTexture == nil {
			return nil
		}
		ti := m.BaseColorTexture.TextureIndex
		if ti < 0 || ti >= len(doc.Textures) {
			return nil
		}
		src := doc.Textures[ti].Source
		if src < 0 || src >= len(doc.Images) {
			return nil
		}
		if cached, ok := imgCache[src]; ok {
			return cached
		}
		rgba := building
		if rgba == nil {
			decoded, err := doc.DecodeImage(src)
			if err != nil || decoded == nil {
				return nil
			}
			rgba = toonchar.ImageToRGBAInPlace(decoded)
		}
		gtex, err := render3d.UploadTexture(cx, dev, rgba, render3d.TextureUpload{
			Label:    fmt.Sprintf("world.%s.tex.%d", fileName, src),
			SRGB:     true,
			Mipmaps:  true,
			Retained: true,
		})
		if err != nil {
			return nil
		}
		if building != nil {
			landscape.houses = append(landscape.houses, houseTexture{image: building, tex: gtex})
		}
		imgCache[src] = gtex
		return gtex
	}

	out := &worldPropGPU{}
	for mi, mesh := range doc.Meshes {
		for pi, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			var rm render3d.Mesh
			rm.Positions = append([]math3d.Vec3(nil), prim.Positions...)
			if len(prim.Normals) == len(prim.Positions) {
				rm.Normals = append([]math3d.Vec3(nil), prim.Normals...)
			} else {
				rm.Normals = make([]math3d.Vec3, len(prim.Positions))
				for i := range rm.Normals {
					rm.Normals[i] = math3d.Vec3Up()
				}
			}
			if len(prim.TexCoords0) == len(prim.Positions) {
				rm.UVs = append([]math3d.Vec2(nil), prim.TexCoords0...)
			} else {
				rm.UVs = make([]math3d.Vec2, len(prim.Positions))
			}
			if len(prim.Indices) > 0 {
				rm.Indices = append([]uint32(nil), prim.Indices...)
			} else {
				rm.Indices = make([]uint32, len(prim.Positions))
				for i := range prim.Positions {
					rm.Indices[i] = uint32(i)
				}
			}
			gm, err := render3d.UploadMesh(cx, dev, rm, render3d.MeshUpload{
				Label:    fmt.Sprintf("world.%s.m%d.p%d", fileName, mi, pi),
				Retained: true,
			})
			if err != nil {
				continue
			}
			if cpuMeshes != nil {
				cpuMeshes[gm] = rm
			}
			matName := ""
			alphaCut := float32(0)
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				matName = strings.ToLower(doc.Materials[prim.Material].Name)
				if doc.Materials[prim.Material].AlphaMode == "MASK" ||
					strings.Contains(matName, "leaf") ||
					strings.Contains(matName, "leaves") ||
					strings.Contains(matName, "flower") ||
					strings.Contains(matName, "bush") ||
					strings.Contains(matName, "blossom") {
					alphaCut = 0.42
				}
			}
			sway := windSway
			shadowCol := [3]float32{0.62, 0.67, 0.80}
			rimCol := [3]float32{0.26, 0.34, 0.48}
			if alphaCut > 0 || windSway > 0 {
				shadowCol = [3]float32{0.58, 0.70, 0.72}
				rimCol = [3]float32{0.55, 0.82, 0.46}
				if strings.Contains(fileName, "sakura") {
					shadowCol = [3]float32{0.72, 0.56, 0.76}
					rimCol = [3]float32{0.98, 0.76, 0.88}
				}
			}
			em, err := envPipe.NewMaterial(cx, dev, defaults, toonchar.EnvMaterialDesc{
				BaseColor:   [4]float32{1, 1, 1, 1},
				BaseTexture: getTex(prim.Material),
				RampTexture: envRampTex,
				ShadowColor: shadowCol,
				RimColor:    rimCol,
				RimPower:    3.4,
				FogStrength: 0.72,
				WindSway:    sway,
				AlphaCutoff: alphaCut,
			}, fmt.Sprintf("world.%s.mat.%d.%d", fileName, mi, pi))
			if err != nil {
				continue
			}
			out.parts = append(out.parts, worldPropPart{mesh: gm, mat: em, isFoliage: alphaCut > 0})
		}
	}
	if len(out.parts) == 0 {
		return nil
	}
	return out
}

func appendWorldPropDraws(dst []toonchar.EnvDraw, prop *worldPropGPU, xf math3d.Mat4, castsShadow bool) []toonchar.EnvDraw {
	if prop == nil {
		return dst
	}
	nrm := toonchar.NormalMatrixOf(xf)
	for _, p := range prop.parts {
		dst = append(dst, toonchar.EnvDraw{
			Mesh:        p.mesh,
			Material:    p.mat,
			Transform:   xf,
			Normal:      nrm,
			HasNormal:   true,
			CastsShadow: castsShadow && !p.isFoliage,
			Blend:       toonchar.EnvOpaque,
		})
	}
	return dst
}

func addStaticWorldProp(addFn func(staticProp), prop *worldPropGPU, x, y, z, radius, maxDist float32, xf math3d.Mat4, castsShadow bool) {
	if prop == nil {
		return
	}
	for _, layer := range prop.relief {
		addRelief(addFn, layer, xf)
	}
	for _, p := range prop.parts {
		addFn(makeStaticProp(x, y, z, radius, maxDist, p.mesh, p.mat, xf, toonchar.EnvOpaque, castsShadow && !p.isFoliage))
	}
}

// Match the horizontal radius used by the bounce animation.
const toonSlimeRadius = 0.66

// buildToonSlimeTexture paints a glossy cel-shaded elemental slime surface
// with vertical translucent jelly gradient, cute expressive almond anime eyes with
// sparkling starlight catchlights, rosy cheeks, and soft curved smile.
func buildToonSlimeTexture(topCol, midCol, botCol color.NRGBA) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	lerpC := func(a, b color.NRGBA, t float64) color.NRGBA {
		if t < 0 {
			t = 0
		}
		if t > 1 {
			t = 1
		}
		return color.NRGBA{
			R: uint8(float64(a.R)*(1-t) + float64(b.R)*t),
			G: uint8(float64(a.G)*(1-t) + float64(b.G)*t),
			B: uint8(float64(a.B)*(1-t) + float64(b.B)*t),
			A: 255,
		}
	}
	eyeDark := color.NRGBA{R: 28, G: 32, B: 48, A: 255}
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	blush := color.NRGBA{R: 255, G: 162, B: 186, A: 255}

	for y := range size {
		v := float64(y) / float64(size-1) // 0 = top apex, 1 = bottom base
		var base color.NRGBA
		if v < 0.52 {
			base = lerpC(topCol, midCol, v/0.52)
		} else {
			base = lerpC(midCol, botCol, (v-0.52)/0.48)
		}
		for x := range size {
			u := float64(x) / float64(size-1) // 0.5 = front center (+Z)
			c := base
			// Opaline crest with an eight-pointed glint.
			dx, dy := math.Abs(u-.5)*12, math.Abs(v-.35)*6
			if dx+dy < .48 {
				r := math.Hypot(dx, dy)
				edge := .18 + .11*math.Pow(math.Cos(4*math.Atan2(dy, dx)), 4)
				c = lerpC(c, white, .81*(1-smoothstep64(edge-.025, edge+.025, r)))
			}
			// Crown reflection
			if v > 0.14 && v < 0.30 {
				hd := math.Hypot((u-0.44)*3.2, (v-0.21)*7.5)
				if hd < 1.0 {
					c = lerpC(c, white, (1.0-hd)*0.48)
				}
			}
			// Soft rosy blush ovals below eyes (u around 0.415 and 0.585, v ~ 0.62)
			for _, bx := range []float64{0.415, 0.585} {
				bd := math.Hypot((u-bx)/0.036, (v-0.635)/0.024)
				if bd < 1.0 {
					c = lerpC(c, blush, (1.0-bd*bd)*0.55)
				}
			}
			// Cute dark glossy almond eyes (u around 0.448 and 0.552, v ~ 0.54)
			for _, ex := range []float64{0.448, 0.552} {
				ed := math.Hypot((u-ex)/0.020, (v-0.545)/0.044)
				if ed < 1.0 {
					c = lerpC(c, eyeDark, min(1.0, (1.0-ed)*4.5))
					// Large sparkling upper-left starlight catchlight
					hl1 := math.Hypot((u-(ex-0.006))/0.0075, (v-0.525)/0.015)
					if hl1 < 1.0 {
						c = lerpC(c, white, min(1.0, (1.0-hl1)*3.0))
					}
					// Tiny lower-right secondary sparkle
					hl2 := math.Hypot((u-(ex+0.006))/0.0045, (v-0.565)/0.009)
					if hl2 < 1.0 {
						c = lerpC(c, white, min(1.0, (1.0-hl2)*2.5))
					}
				}
			}
			// Tiny cute 'w' / curved smile at front center (u ~ 0.50, v ~ 0.625)
			if math.Abs(u-0.50) < 0.024 {
				smileY := 0.628 - 0.009*math.Cos((u-0.50)/0.024*math.Pi)
				if math.Abs(v-smileY) < 0.0045 {
					c = lerpC(c, eyeDark, 0.72)
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func (r *toonRenderer) setupWorldProps(
	cx *core.Scope,
	dev *gpu.Device,
	envPipe *toonchar.EnvRenderer,
	defaults *render3d.MaterialDefaults,
	envRampTex *render3d.GPUTexture,
	cpuMeshes map[*render3d.GPUMesh]render3d.Mesh,
) error {
	r.propCastle = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_castle.glb", 0, cpuMeshes, r.landscape)
	r.propCottage = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_cottage.glb", 0, cpuMeshes, r.landscape)
	r.propTavern = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_tavern.glb", 0, cpuMeshes, r.landscape)
	r.propWindmill = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_windmill.glb", 0, cpuMeshes, r.landscape)
	r.propWell = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_well.glb", 0, cpuMeshes, r.landscape)
	r.propPillar = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_pillar.glb", 0, cpuMeshes, r.landscape)
	r.propArch = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_arch.glb", 0, cpuMeshes, r.landscape)
	r.propTorch = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_torch.glb", 0, cpuMeshes, r.landscape)
	r.propChest = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_chest.glb", 0, cpuMeshes, r.landscape)
	r.propTreeGreen = r.field["copse"]
	r.propTreeSakura = r.field["flower_cherry"]
	r.propBush = r.field["scrub"]
	r.biomeProps = make(map[string]*worldPropGPU, len(biomePropSpecs))
	for _, s := range biomePropSpecs {
		if _, ok := r.biomeProps[s.model]; !ok {
			r.biomeProps[s.model] = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, s.model+".glb", s.sway, cpuMeshes, r.landscape)
		}
	}

	slime, err := loadEmbeddedGLBMesh("slime.glb")
	if err != nil {
		return err
	}
	r.toonSlimeMesh, err = render3d.UploadMesh(cx, dev, prepareKilnSlimeMesh(slime, toonSlimeRadius), render3d.MeshUpload{Label: "world.toon_slime", Retained: true})
	if err != nil {
		return err
	}
	makeSlimeMat := func(label string, top, mid, bot color.NRGBA, shadow, rim [3]float32) *toonchar.EnvMaterial {
		texImg := buildToonSlimeTexture(top, mid, bot)
		gtex, err := render3d.UploadTexture(cx, dev, texImg, render3d.TextureUpload{
			Label:    label + ".tex",
			SRGB:     true,
			Mipmaps:  true,
			Retained: true,
		})
		if err != nil {
			return nil
		}
		em, err := envPipe.NewMaterial(cx, dev, defaults, toonchar.EnvMaterialDesc{
			BaseColor:    [4]float32{1, 1, 1, 1},
			BaseTexture:  gtex,
			RampTexture:  envRampTex,
			ShadowColor:  shadow,
			RimColor:     rim,
			RimPower:     2.2,
			SpecStrength: 0.55,
			FogStrength:  0.45,
		}, label)
		if err != nil {
			return nil
		}
		return em
	}
	r.matSlimeTide = makeSlimeMat("world.slime.tide",
		color.NRGBA{R: 138, G: 230, B: 255, A: 255},
		color.NRGBA{R: 54, G: 176, B: 248, A: 255},
		color.NRGBA{R: 28, G: 108, B: 212, A: 255},
		[3]float32{0.34, 0.56, 0.86}, [3]float32{0.68, 0.94, 1.0})
	r.matSlimeGale = makeSlimeMat("world.slime.gale",
		color.NRGBA{R: 162, G: 250, B: 222, A: 255},
		color.NRGBA{R: 62, G: 214, B: 174, A: 255},
		color.NRGBA{R: 28, G: 148, B: 126, A: 255},
		[3]float32{0.34, 0.72, 0.66}, [3]float32{0.72, 1.0, 0.88})
	r.matSlimeStorm = makeSlimeMat("world.slime.storm",
		color.NRGBA{R: 224, G: 168, B: 255, A: 255},
		color.NRGBA{R: 158, G: 84, B: 240, A: 255},
		color.NRGBA{R: 92, G: 44, B: 176, A: 255},
		[3]float32{0.48, 0.34, 0.76}, [3]float32{0.92, 0.72, 1.0})
	r.matSlimeEmber = makeSlimeMat("world.slime.ember",
		color.NRGBA{R: 255, G: 178, B: 124, A: 255},
		color.NRGBA{R: 245, G: 96, B: 68, A: 255},
		color.NRGBA{R: 186, G: 44, B: 42, A: 255},
		[3]float32{0.76, 0.34, 0.36}, [3]float32{1.0, 0.84, 0.56})
	r.matSlimeFrost = makeSlimeMat("world.slime.frost",
		color.NRGBA{R: 214, G: 248, B: 255, A: 255},
		color.NRGBA{R: 120, G: 216, B: 248, A: 255},
		color.NRGBA{R: 68, G: 154, B: 218, A: 255},
		[3]float32{0.50, 0.70, 0.90}, [3]float32{0.84, 0.98, 1.0})
	return nil
}

func (r *toonRenderer) toonSlimeMaterial(elem uint8) *toonchar.EnvMaterial {
	switch elem {
	case protocol.ElementEmber:
		if r.matSlimeEmber != nil {
			return r.matSlimeEmber
		}
	case protocol.ElementFrost:
		if r.matSlimeFrost != nil {
			return r.matSlimeFrost
		}
	case protocol.ElementStorm:
		if r.matSlimeStorm != nil {
			return r.matSlimeStorm
		}
	case protocol.ElementGale:
		if r.matSlimeGale != nil {
			return r.matSlimeGale
		}
	default:
		if r.matSlimeTide != nil {
			return r.matSlimeTide
		}
	}
	return r.elementMaterial(elem)
}

// biomePropSpec says how one biome's signature prop is scattered over that biome (biomeIdentities lists the same models per biome).
type biomePropSpec struct {
	model string
	biome world.BiomeID
	count int
	// spacing is the minimum distance to every other scattered prop.
	spacing            float32
	scaleMin, scaleMax float32
	// radius is the prop's culling radius at scale 1; height is how far above the base its bounds centre sits.
	radius, height float32
	sway           float32
	shadow         bool
	// onWater floats the prop on a lake surface inside the biome instead of standing it on dry ground.
	onWater bool
}

var biomePropSpecs = []biomePropSpec{
	{model: "world_frost_spire", biome: world.BiomeDragonfrost, count: 12, spacing: 9, scaleMin: 0.8, scaleMax: 1.35, radius: 2.8, height: 2.2, shadow: true},
	{model: "world_frost_pine", biome: world.BiomeDragonfrost, count: 26, spacing: 6, scaleMin: 0.8, scaleMax: 1.25, radius: 3.6, height: 3.6, sway: 0.08, shadow: true},
	{model: "world_frost_cairn", biome: world.BiomeDragonfrost, count: 6, spacing: 14, scaleMin: 0.9, scaleMax: 1.1, radius: 1.8, height: 1.3, shadow: true},
	{model: "world_amber_hoodoo", biome: world.BiomeAmberCanyon, count: 14, spacing: 9, scaleMin: 0.8, scaleMax: 1.4, radius: 3.4, height: 3.2, shadow: true},
	{model: "world_amber_shrub", biome: world.BiomeAmberCanyon, count: 26, spacing: 5, scaleMin: 0.8, scaleMax: 1.3, radius: 1.6, height: 0.8, sway: 0.06},
	{model: "world_amber_obelisk", biome: world.BiomeAmberCanyon, count: 5, spacing: 18, scaleMin: 0.95, scaleMax: 1.1, radius: 3.0, height: 2.8, shadow: true},
	{model: "world_wet_reeds", biome: world.BiomeWetlands, count: 28, spacing: 4, scaleMin: 0.8, scaleMax: 1.3, radius: 1.6, height: 1.2, sway: 0.06},
	{model: "world_wet_lilypad", biome: world.BiomeWetlands, count: 16, spacing: 5, scaleMin: 0.8, scaleMax: 1.3, radius: 1.5, height: 0.2, onWater: true},
	{model: "world_wet_stilt_hut", biome: world.BiomeWetlands, count: 4, spacing: 22, scaleMin: 0.95, scaleMax: 1.05, radius: 3.8, height: 3.0, shadow: true},
}

// biomePropPlacement is one scattered biome prop instance; y is the height its base stands at.
type biomePropPlacement struct {
	spec          int
	x, y, z       float32
	yaw, scale    float32
	biome         world.BiomeID
	model         string
	cullRadius    float32
	cullCentreOff float32
}

const (
	// biomePropMinWeight keeps the scatter inside the biome proper, out of the blended borders.
	biomePropMinWeight = 0.85
	// biomePropScatterRadius is how far from a biome's centre props may land.
	biomePropScatterRadius = 140
	// biomePropClearance keeps props off waypoints, chests, camps, gather nodes, skyseeds and fast-travel spots so they never hide or block gameplay.
	biomePropClearance = 8
	// biomePropMaxSink is the deepest a land prop's base may sink below the ground at its centre to reach the lowest point of its footprint.
	biomePropMaxSink = 1.5
	biomePropMaxDist = 195
)

// biomePropPlacements scatters every biome's signature props deterministically (the same layout on every client and every run): each instance lands inside its own biome, on the terrain (or on a lake surface for floating props), clear of gameplay points and spaced from the other props.
func biomePropPlacements(hm *world3d.Heightmap) []biomePropPlacement {
	if hm == nil {
		return nil
	}
	var out []biomePropPlacement
	for si, s := range biomePropSpecs {
		rng := newBiomePropRand(s.model)
		placed := 0
		for attempt := 0; attempt < s.count*120 && placed < s.count; attempt++ {
			x, z, ok := biomePropCandidate(&rng, s)
			if !ok || !biomePropClear(x, z) {
				continue
			}
			if world.BiomeWeights(x, z)[s.biome] < biomePropMinWeight {
				continue
			}
			surface, depth, wet := world.WaterSurfaceAt(hm, x, z)
			var y float32
			if s.onWater {
				if !wet || depth < 0.35 {
					continue
				}
				y = surface + 0.02
			} else {
				if wet || biomePropNearWater(x, z, s.radius) {
					continue
				}
				// Sink the base to the lowest ground under the footprint so a prop on a slope never floats.
				y = biomePropFootprintGround(hm, x, z, s.radius*0.5)
				// A cliff that would bury the base this deep is too steep to stand a prop on.
				if world.GroundHeight(hm, x, z)-y > biomePropMaxSink {
					continue
				}
			}
			spaced := true
			for _, o := range out {
				dx, dz := o.x-x, o.z-z
				gap := max(s.spacing, biomePropSpecs[o.spec].spacing)
				if dx*dx+dz*dz < gap*gap {
					spaced = false
					break
				}
			}
			if !spaced {
				continue
			}
			scale := s.scaleMin + (s.scaleMax-s.scaleMin)*rng.float()
			out = append(out, biomePropPlacement{
				spec: si, x: x, y: y, z: z,
				yaw:           rng.float() * 2 * math.Pi,
				scale:         scale,
				biome:         s.biome,
				model:         s.model,
				cullRadius:    s.radius * scale,
				cullCentreOff: s.height * scale,
			})
			placed++
		}
	}
	return out
}

func biomePropCandidate(rng *biomePropRand, s biomePropSpec) (x, z float32, ok bool) {
	if s.onWater {
		// Pick a lake whose centre lies in the biome, then a point inside it.
		var lakes []world.WaterBodyDef
		for _, wb := range world.WaterBodies {
			if world.BiomeAt(wb.X, wb.Z).ID == s.biome {
				lakes = append(lakes, wb)
			}
		}
		if len(lakes) == 0 {
			return 0, 0, false
		}
		wb := lakes[int(rng.next()%uint64(len(lakes)))]
		r := wb.Radius * 0.92 * float32(math.Sqrt(float64(rng.float())))
		a := rng.float() * 2 * math.Pi
		return wb.X + r*float32(math.Cos(float64(a))), wb.Z + r*float32(math.Sin(float64(a))), true
	}
	b := world.Biomes[s.biome]
	r := biomePropScatterRadius * float32(math.Sqrt(float64(rng.float())))
	a := rng.float() * 2 * math.Pi
	x = b.CenterX + r*float32(math.Cos(float64(a)))
	z = b.CenterZ + r*float32(math.Sin(float64(a)))
	const edge = 300
	if x < -edge || x > edge || z < -edge || z > edge {
		return 0, 0, false
	}
	return x, z, true
}

// biomePropClear reports whether (x, z) is clear of every gameplay point a prop could hide or block.
func biomePropClear(x, z float32) bool {
	near := func(px, pz, r float32) bool {
		dx, dz := px-x, pz-z
		return dx*dx+dz*dz < r*r
	}
	for _, w := range world.Waypoints {
		if near(w.X, w.Z, biomePropClearance) {
			return false
		}
	}
	for _, c := range world.Chests {
		if near(c.X, c.Z, biomePropClearance) {
			return false
		}
	}
	for _, c := range world.MonsterCamps {
		if near(c.X, c.Z, biomePropClearance+4) {
			return false
		}
	}
	for _, g := range world.GatherNodes {
		if near(g.X, g.Z, biomePropClearance) {
			return false
		}
	}
	for _, s := range world.Skyseeds {
		if near(s.X, s.Z, biomePropClearance) {
			return false
		}
	}
	for _, f := range world.FastTravelSpots {
		if near(f.X, f.Z, biomePropClearance) {
			return false
		}
	}
	for _, w := range world.WindCurrents {
		if near(w.X, w.Z, w.Radius+biomePropClearance) {
			return false
		}
	}
	// The walled travel districts own their ground: no scatter inside a district or within the clearance of its edge.
	for _, o := range [...][2]float32{{0, 0}, {-biomePropClearance, 0}, {biomePropClearance, 0}, {0, -biomePropClearance}, {0, biomePropClearance}} {
		if world.DistrictAt(x+o[0], z+o[1]) >= 0 {
			return false
		}
	}
	return true
}

// biomePropNearWater keeps dry-ground props off lake shores, where half the footprint would stand in the water.
func biomePropNearWater(x, z, radius float32) bool {
	for _, wb := range world.WaterBodies {
		dx, dz := wb.X-x, wb.Z-z
		r := wb.Radius + radius + 1
		if dx*dx+dz*dz < r*r {
			return true
		}
	}
	return false
}

func biomePropFootprintGround(hm *world3d.Heightmap, x, z, r float32) float32 {
	y := world.GroundHeight(hm, x, z)
	for _, o := range [4][2]float32{{r, 0}, {-r, 0}, {0, r}, {0, -r}} {
		y = min(y, world.GroundHeight(hm, x+o[0], z+o[1]))
	}
	return y
}

// biomePropRand is a small splitmix64 stream seeded from the model name, so each prop's layout is stable even when other specs change.
type biomePropRand struct{ state uint64 }

func newBiomePropRand(seed string) biomePropRand {
	h := uint64(14695981039346656037)
	for i := 0; i < len(seed); i++ {
		h ^= uint64(seed[i])
		h *= 1099511628211
	}
	return biomePropRand{state: h}
}

func (r *biomePropRand) next() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *biomePropRand) float() float32 {
	return float32(r.next()>>40) / float32(1<<24)
}

// appendBiomeProps adds the scattered biome props to the overworld's static props, skipping any spot already taken by a hand-placed scene prop.
func (r *toonRenderer) appendBiomeProps(dst []staticProp) []staticProp {
	if r.terrain == nil || len(r.biomeProps) == 0 {
		return dst
	}
	scene := dst
	add := func(p staticProp) { dst = append(dst, p) }
	for _, pl := range biomePropPlacements(r.terrain) {
		prop := r.biomeProps[pl.model]
		if !prop.valid() || staticPropNear(scene, pl.x, pl.z, pl.cullRadius+1.5) {
			continue
		}
		xf := trsYMat4(pl.x, pl.y, pl.z, pl.yaw, pl.scale, pl.scale, pl.scale)
		addStaticWorldProp(add, prop, pl.x, pl.y+pl.cullCentreOff*0.5, pl.z, max(pl.cullRadius, pl.cullCentreOff), biomePropMaxDist, xf, biomePropSpecs[pl.spec].shadow)
	}
	return dst
}

func staticPropNear(props []staticProp, x, z, r float32) bool {
	for i := range props {
		dx, dz := props[i].x-x, props[i].z-z
		if dx*dx+dz*dz < r*r {
			return true
		}
	}
	return false
}

func (r *toonRenderer) drawField(name string, xf math3d.Mat4) {
	r.envDraws = appendWorldPropDraws(r.envDraws, r.field[name], xf, true)
}

func gatherModel(gn world.GatherNodeDef, harvested bool) string {
	switch gn.Kind {
	case world.GatherOre:
		if harvested {
			return "quarry"
		}
		return "ore"
	case world.GatherHerb:
		if harvested {
			return "sprout"
		}
		return "sunleaf"
	case world.GatherFish:
		if harvested {
			return "lilies"
		}
		return "silverfish"
	default:
		if harvested {
			return "quarry"
		}
		switch gn.ItemID {
		case "arcane-gear":
			return "gear"
		case "wild-meat":
			return "provisions"
		default:
			return "essence"
		}
	}
}

func (r *toonRenderer) drawGatherNode(gn world.GatherNodeDef, gy float32, i int, t, bob float32, harvested bool) {
	model := gatherModel(gn, harvested)
	if harvested {
		r.drawField(model, trsYMat4(gn.X, gy, gn.Z, float32(i), .72, .72, .72))
		return
	}
	x, y, z, yaw := gn.X, gy, gn.Z, float32(i)
	radius, spin, mat := float32(.96), t*1.5, r.matBossGold
	switch gn.Kind {
	case world.GatherHerb:
		radius, spin, mat = .82, -t*1.2, r.matHealFX
	case world.GatherFish:
		phase := t*2.4 + float32(i)
		fs, fc := math.Sincos(float64(phase))
		x += .38 * float32(fc)
		z += .38 * float32(fs)
		y += .32 + .42*float32(math.Abs(math.Sin(float64(t*3.1+float32(i)))))
		yaw, mat = -phase, r.matPortalAzure
	case world.GatherEssence:
		y += .85 + bob
		yaw = t * 2
		mat = r.matArcaneFX
		switch model {
		case "gear":
			mat = r.matGoldFX
		case "provisions":
			mat = r.matBossCast
		}
	}
	r.drawField(model, trsYMat4(x, y, z, yaw, 1, 1, 1))
	ring := groundRingMat4(gn.X, gy+.12, gn.Z, radius, spin)
	if gn.Kind == world.GatherEssence {
		ring = math3d.Translate(math3d.Vec3{X: x, Y: y - .03, Z: z}).Mul(math3d.RotateY(t * 1.6)).Mul(math3d.RotateX(.45)).Mul(math3d.Scale(math3d.Vec3{X: .72, Y: .72, Z: 1}))
	}
	r.envDraws = append(r.envDraws, toonchar.EnvDraw{Mesh: r.thinRingMesh, Material: mat, Transform: ring, Blend: toonchar.EnvAdditive})
}
