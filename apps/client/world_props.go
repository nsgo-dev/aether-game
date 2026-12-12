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

// Project the shingles and timber over the cottage and inn while keeping Kiln's other swatches in the same draw. The lowest strip holds the original colour atlas.
func houseAtlas(doc *gltf.Document, inn bool) (image.Image, error) {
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
	craft, err := decodeArt("assets/landscape/craft.jpg")
	if err != nil {
		return nil, err
	}
	atlas := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	draw.Draw(atlas, image.Rect(512, 0, 912, 400), craft, image.Pt(845, 9), draw.Src)
	draw.Draw(atlas, image.Rect(512, 512, 912, 912), craft, image.Pt(427, 427), draw.Src)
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
) *worldPropGPU {
	raw, err := embeddedWorldFS.ReadFile("assets/models/world/" + fileName)
	if err != nil {
		return nil
	}
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil
	}

	var building image.Image
	if fileName == "world_cottage.glb" || fileName == "world_tavern.glb" {
		building, err = houseAtlas(doc, fileName == "world_tavern.glb")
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
		dec := building
		if dec == nil {
			decoded, err := doc.DecodeImage(src)
			if err != nil || decoded == nil {
				return nil
			}
			dec = decoded
		}
		rgba := toonchar.ImageToRGBAInPlace(dec)
		gtex, err := render3d.UploadTexture(cx, dev, rgba, render3d.TextureUpload{
			Label:    fmt.Sprintf("world.%s.tex.%d", fileName, src),
			SRGB:     true,
			Mipmaps:  true,
			Retained: true,
		})
		if err != nil {
			return nil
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
const genshinSlimeRadius = 0.66

// buildGenshinSlimeTexture paints a glossy Genshin-style elemental slime surface
// with vertical translucent jelly gradient, cute expressive almond anime eyes with
// sparkling starlight catchlights, rosy cheeks, and soft curved smile.
func buildGenshinSlimeTexture(topCol, midCol, botCol color.NRGBA) *image.NRGBA {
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
			// Cute dark glossy Genshin almond eyes (u around 0.448 and 0.552, v ~ 0.54)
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
	r.propCastle = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_castle.glb", 0, cpuMeshes)
	r.propCottage = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_cottage.glb", 0, cpuMeshes)
	r.propTavern = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_tavern.glb", 0, cpuMeshes)
	r.propWindmill = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_windmill.glb", 0, cpuMeshes)
	r.propWell = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_well.glb", 0, cpuMeshes)
	r.propPillar = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_pillar.glb", 0, cpuMeshes)
	r.propArch = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_arch.glb", 0, cpuMeshes)
	r.propTorch = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_torch.glb", 0, cpuMeshes)
	r.propChest = loadWorldPropGPU(cx, dev, envPipe, defaults, envRampTex, "world_chest.glb", 0, cpuMeshes)
	r.propTreeGreen = r.field["copse"]
	r.propTreeSakura = r.field["flower_cherry"]
	r.propBush = r.field["scrub"]

	slime, err := loadEmbeddedGLBMesh("slime.glb")
	if err != nil {
		return err
	}
	r.genshinSlimeMesh, err = render3d.UploadMesh(cx, dev, prepareKilnSlimeMesh(slime, genshinSlimeRadius), render3d.MeshUpload{Label: "world.genshin_slime", Retained: true})
	if err != nil {
		return err
	}
	makeSlimeMat := func(label string, top, mid, bot color.NRGBA, shadow, rim [3]float32) *toonchar.EnvMaterial {
		texImg := buildGenshinSlimeTexture(top, mid, bot)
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
	r.matSlimeHydro = makeSlimeMat("world.slime.hydro",
		color.NRGBA{R: 138, G: 230, B: 255, A: 255},
		color.NRGBA{R: 54, G: 176, B: 248, A: 255},
		color.NRGBA{R: 28, G: 108, B: 212, A: 255},
		[3]float32{0.34, 0.56, 0.86}, [3]float32{0.68, 0.94, 1.0})
	r.matSlimeAnemo = makeSlimeMat("world.slime.anemo",
		color.NRGBA{R: 162, G: 250, B: 222, A: 255},
		color.NRGBA{R: 62, G: 214, B: 174, A: 255},
		color.NRGBA{R: 28, G: 148, B: 126, A: 255},
		[3]float32{0.34, 0.72, 0.66}, [3]float32{0.72, 1.0, 0.88})
	r.matSlimeElectro = makeSlimeMat("world.slime.electro",
		color.NRGBA{R: 224, G: 168, B: 255, A: 255},
		color.NRGBA{R: 158, G: 84, B: 240, A: 255},
		color.NRGBA{R: 92, G: 44, B: 176, A: 255},
		[3]float32{0.48, 0.34, 0.76}, [3]float32{0.92, 0.72, 1.0})
	r.matSlimePyro = makeSlimeMat("world.slime.pyro",
		color.NRGBA{R: 255, G: 178, B: 124, A: 255},
		color.NRGBA{R: 245, G: 96, B: 68, A: 255},
		color.NRGBA{R: 186, G: 44, B: 42, A: 255},
		[3]float32{0.76, 0.34, 0.36}, [3]float32{1.0, 0.84, 0.56})
	r.matSlimeCryo = makeSlimeMat("world.slime.cryo",
		color.NRGBA{R: 214, G: 248, B: 255, A: 255},
		color.NRGBA{R: 120, G: 216, B: 248, A: 255},
		color.NRGBA{R: 68, G: 154, B: 218, A: 255},
		[3]float32{0.50, 0.70, 0.90}, [3]float32{0.84, 0.98, 1.0})
	return nil
}

func (r *toonRenderer) genshinSlimeMaterial(elem uint8) *toonchar.EnvMaterial {
	switch elem {
	case protocol.ElementPyro:
		if r.matSlimePyro != nil {
			return r.matSlimePyro
		}
	case protocol.ElementCryo:
		if r.matSlimeCryo != nil {
			return r.matSlimeCryo
		}
	case protocol.ElementElectro:
		if r.matSlimeElectro != nil {
			return r.matSlimeElectro
		}
	case protocol.ElementAnemo:
		if r.matSlimeAnemo != nil {
			return r.matSlimeAnemo
		}
	default:
		if r.matSlimeHydro != nil {
			return r.matSlimeHydro
		}
	}
	return r.elementMaterial(elem)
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
