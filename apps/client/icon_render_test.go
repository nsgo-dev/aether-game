package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestGenerate3DItemIcons renders studio-lit 3D thumbnail icons directly from the
// actual embedded wardrobe outfit_*.glb and weapon_*.glb models so inventory and
// paperdoll icons match the equipped 3D gear 1-to-1.
// Run with: AETHER_GEN_3D_ICONS=1 go test -v -run TestGenerate3DItemIcons ./apps/client/
func TestGenerate3DItemIcons(t *testing.T) {
	if os.Getenv("AETHER_GEN_3D_ICONS") == "" {
		t.Skip("set AETHER_GEN_3D_ICONS=1 to regenerate 3D-matched item icons")
	}

	vrm, err := cachedVRMAvatarCPU()
	if err != nil || vrm == nil {
		t.Fatalf("load VRM avatar: %v", err)
	}
	_, rampImg, _, err := cachedPaperdollSharedCPU()
	if err != nil {
		t.Fatalf("load ramp: %v", err)
	}

	type iconDrawItem struct {
		mesh render3d.SkinnedMesh
		tex  *image.RGBA
		tint [3]float32
		spec float32
	}
	type iconJob struct {
		fileName string
		glowRGB  [3]float64 // subtle radial studio rim glow matching item rarity
		yaw      float32
		pitch    float32
		tiltZ    float32
		zoomMul  float32
		parts    []iconDrawItem
	}

	// Helper to load raw weapon or offhand GLB in upright model space (no hand-grip offset).
	loadRawProp := func(relPath string, isFrost bool, extraTint [3]float32) []iconDrawItem {
		raw, err := embeddedModelsFS.ReadFile(relPath)
		if err != nil {
			t.Fatalf("read %s: %v", relPath, err)
		}
		doc, err := gltf.Load(raw, nil)
		if err != nil {
			t.Fatalf("parse %s: %v", relPath, err)
		}
		imgCache := map[int]*image.RGBA{}
		getImg := func(matIdx int) *image.RGBA {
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
			if c, ok := imgCache[src]; ok {
				return c
			}
			dec, err := doc.DecodeImage(src)
			if err != nil || dec == nil {
				return nil
			}
			b := dec.Bounds()
			rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(rgba, rgba.Bounds(), dec, b.Min, draw.Src)
			imgCache[src] = rgba
			return rgba
		}

		var out []iconDrawItem
		for ni := range doc.Nodes {
			gn := &doc.Nodes[ni]
			if gn.Mesh < 0 || gn.Mesh >= len(doc.Meshes) {
				continue
			}
			mesh := &doc.Meshes[gn.Mesh]
			xf := gn.WorldMatrix
			for _, prim := range mesh.Primitives {
				if len(prim.Positions) == 0 {
					continue
				}
				var sm render3d.SkinnedMesh
				sm.JointCount = 1
				sm.Positions = make([]math3d.Vec3, len(prim.Positions))
				sm.Normals = make([]math3d.Vec3, len(prim.Positions))
				sm.UVs = make([]math3d.Vec2, len(prim.Positions))
				sm.Joints = make([][4]uint16, len(prim.Positions))
				sm.Weights = make([]math3d.Vec4, len(prim.Positions))
				for i, p := range prim.Positions {
					sm.Positions[i] = xf.TransformPoint(p)
					if i < len(prim.Normals) && prim.Normals[i].LenSq() > 1e-8 {
						sm.Normals[i] = xf.TransformDir(prim.Normals[i]).Norm()
					} else {
						sm.Normals[i] = math3d.Vec3Up()
					}
					if i < len(prim.TexCoords0) {
						sm.UVs[i] = prim.TexCoords0[i]
					}
					sm.Joints[i] = [4]uint16{0, 0, 0, 0}
					sm.Weights[i] = math3d.Vec4{X: 1}
				}
				if len(prim.Indices) > 0 {
					sm.Indices = append([]uint32(nil), prim.Indices...)
				} else {
					sm.Indices = make([]uint32, len(prim.Positions))
					for i := range prim.Positions {
						sm.Indices[i] = uint32(i)
					}
				}
				tex := getImg(prim.Material)
				col := [3]float32{1, 1, 1}
				if prim.Material >= 0 && prim.Material < len(doc.Materials) {
					bf := doc.Materials[prim.Material].BaseColorFactor
					toSRGB := func(c float32) float32 {
						if c <= 0 {
							return 0
						}
						if c >= 1 {
							return 1
						}
						return float32(math.Pow(float64(c), 1.0/2.2))
					}
					col = [3]float32{toSRGB(bf.X), toSRGB(bf.Y), toSRGB(bf.Z)}
				}
				if tex == nil {
					tex = toonchar.BuildWeaponAlbedoRGBA(mesh.Name)
				}
				_ = isFrost
				col[0] *= extraTint[0]
				col[1] *= extraTint[1]
				col[2] *= extraTint[2]
				out = append(out, iconDrawItem{mesh: sm, tex: tex, tint: col, spec: 0.35})
			}
		}
		return out
	}
	loadRawWeapon := func(kind string, extraTint [3]float32) []iconDrawItem {
		return loadRawProp("assets/models/wardrobe/weapon_"+kind+".glb", kind == "frost", extraTint)
	}
	loadRawOffhand := func(kind string) []iconDrawItem {
		return loadRawProp("assets/models/wardrobe/offhand_"+kind+".glb", false, [3]float32{1, 1, 1})
	}

	// Helper to load 3D outfit garment submeshes (excluding skin body & shoes) with exact palette tint.
	outfitCache := map[string][]toonchar.KilnWardrobePart{}
	loadOutfitGarment := func(def aeloriaOutfitDef) []iconDrawItem {
		parts, ok := outfitCache[def.modelKey]
		if !ok {
			raw, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/outfit_" + def.modelKey + ".glb")
			if err != nil {
				t.Fatalf("read outfit_%s.glb: %v", def.modelKey, err)
			}
			parts, err = toonchar.LoadKilnOutfitGLB(raw, vrm)
			if err != nil {
				t.Fatalf("parse outfit_%s.glb: %v", def.modelKey, err)
			}
			outfitCache[def.modelKey] = parts
		}
		// Compute rest pose with relaxed arms-down (slightly lower sleeves than T-pose so dress looks natural in icon!)
		anim := toonchar.NewVRMAnimator(vrm.Rig)
		joints := anim.Update(0, math3d.Mat4Identity(), toonchar.AnimState{})

		// Compute dress vertical bounds first so fitted halter outfits (outfit_tide)
		// can include their torso bodysuit slice without head/arms/legs.
		var out []iconDrawItem
		bakePart := func(p toonchar.KilnWardrobePart, tint [3]float32, clipTorso bool, minY, maxY float32) {
			var sm render3d.SkinnedMesh
			sm.JointCount = 1
			sm.Positions = make([]math3d.Vec3, len(p.Mesh.Positions))
			sm.Normals = make([]math3d.Vec3, len(p.Mesh.Positions))
			sm.UVs = append([]math3d.Vec2(nil), p.Mesh.UVs...)
			sm.Joints = make([][4]uint16, len(p.Mesh.Positions))
			sm.Weights = make([]math3d.Vec4, len(p.Mesh.Positions))
			for i, pos := range p.Mesh.Positions {
				j := p.Mesh.Joints[i]
				w := p.Mesh.Weights[i]
				var bp, bn math3d.Vec3
				nrm := p.Mesh.Normals[i]
				for k := range 4 {
					wk := [4]float32{w.X, w.Y, w.Z, w.W}[k]
					if wk <= 0 || int(j[k]) >= len(joints) {
						continue
					}
					m := joints[j[k]]
					tp := m.TransformPoint(pos)
					tn := m.TransformDir(nrm)
					bp.X += tp.X * wk
					bp.Y += tp.Y * wk
					bp.Z += tp.Z * wk
					bn.X += tn.X * wk
					bn.Y += tn.Y * wk
					bn.Z += tn.Z * wk
				}
				sm.Positions[i] = bp
				if bn.LenSq() > 1e-8 {
					sm.Normals[i] = bn.Norm()
				} else {
					sm.Normals[i] = math3d.Vec3Up()
				}
				sm.Joints[i] = [4]uint16{0, 0, 0, 0}
				sm.Weights[i] = math3d.Vec4{X: 1}
			}
			if !clipTorso {
				sm.Indices = append([]uint32(nil), p.Mesh.Indices...)
			} else {
				for ti := 0; ti+2 < len(p.Mesh.Indices); ti += 3 {
					i0, i1, i2 := p.Mesh.Indices[ti], p.Mesh.Indices[ti+1], p.Mesh.Indices[ti+2]
					p0, p1, p2 := sm.Positions[i0], sm.Positions[i1], sm.Positions[i2]
					cy := (p0.Y + p1.Y + p2.Y) / 3.0
					cx := math.Abs(float64(p0.X+p1.X+p2.X)) / 3.0
					if cy >= minY && cy <= maxY && cx <= 0.21 {
						sm.Indices = append(sm.Indices, i0, i1, i2)
					}
				}
				if len(sm.Indices) == 0 {
					return
				}
			}
			out = append(out, iconDrawItem{mesh: sm, tex: p.Albedo, tint: tint, spec: 0})
		}

		for _, p := range parts {
			if p.Tint == toonchar.TintShoe {
				continue
			}
			if p.Tint == toonchar.TintNone {
				// For outfit_tide (fitted asymmetrical bodysuit + floating ribbons), include
				// the torso bodysuit slice (hips to collarbone, excluding head/arms/legs).
				if def.modelKey == "tide" {
					bodyTint := hexToRGB3(def.topHex)
					bakePart(p, bodyTint, true, 0.72, 1.32)
				}
				continue
			}
			var tintHex uint32 = def.topHex
			if p.Tint == toonchar.TintSkirt {
				tintHex = def.skirtHex
			} else if p.Tint == toonchar.TintTrim {
				tintHex = def.trimHex
			} else if p.Tint == toonchar.TintCloak {
				tintHex = def.cloakHex
			}
			bakePart(p, hexToRGB3(tintHex), false, 0, 0)
		}
		return out
	}

	// Helper to load one styled accessory variant (SlotHelm or SlotCloak) from hero_accessories.glb.
	loadAccessoryVariant := func(slot toonchar.WardrobeSlot, variant, nameFilter string, mainHex, trimHex, gemHex uint32) []iconDrawItem {
		cpu := cachedVRMWardrobeCPU(vrm)
		if cpu == nil {
			t.Fatal("cachedVRMWardrobeCPU returned nil")
		}
		var out []iconDrawItem
		for _, p := range cpu.accessories {
			if p.Slot != slot || p.Variant != variant {
				continue
			}
			if nameFilter != "" && !strings.Contains(p.Name, nameFilter) {
				continue
			}
			var sm render3d.SkinnedMesh
			sm.JointCount = 1
			sm.Positions = append([]math3d.Vec3(nil), p.Mesh.Positions...)
			sm.Normals = append([]math3d.Vec3(nil), p.Mesh.Normals...)
			sm.UVs = append([]math3d.Vec2(nil), p.Mesh.UVs...)
			sm.Indices = append([]uint32(nil), p.Mesh.Indices...)
			sm.Joints = make([][4]uint16, len(sm.Positions))
			sm.Weights = make([]math3d.Vec4, len(sm.Positions))
			for i := range sm.Positions {
				sm.Weights[i] = math3d.Vec4{X: 1}
			}
			cHex := mainHex
			spec := float32(0.18)
			if p.Tint == toonchar.TintTrim {
				cHex = trimHex
				spec = 0.45
			} else if p.Tint == toonchar.TintGem {
				cHex = gemHex
				spec = 0.55
			}
			out = append(out, iconDrawItem{mesh: sm, tex: p.Albedo, tint: hexToRGB3(cHex), spec: spec})
		}
		if len(out) == 0 {
			t.Fatalf("no accessory parts for slot=%d variant=%q", slot, variant)
		}
		return out
	}
	loadHeadpiece := func(variant, nameFilter string, mainHex, trimHex, gemHex uint32) []iconDrawItem {
		return loadAccessoryVariant(toonchar.SlotHelm, variant, nameFilter, mainHex, trimHex, gemHex)
	}
	loadBackpiece := func(variant string, mainHex, trimHex, gemHex uint32) []iconDrawItem {
		return loadAccessoryVariant(toonchar.SlotCloak, variant, "", mainHex, trimHex, gemHex)
	}

	glowUncommon := [3]float64{38, 128, 92}
	glowRare := [3]float64{48, 118, 210}
	glowEpic := [3]float64{122, 68, 204}
	glowLegend := [3]float64{212, 152, 54}
	glowFrost := [3]float64{74, 172, 232}

	jobs := []iconJob{
		// 6 Mainhand Weapons (matching exact 3D weapon_*.glb models!)
		{fileName: "item_starter_blade.jpg", glowRGB: glowUncommon, yaw: 0.28, pitch: 0.06, tiltZ: -0.68, zoomMul: 1.05, parts: loadRawWeapon("dagger", [3]float32{1, 1, 1})},
		{fileName: "item_skyward_blade.jpg", glowRGB: glowRare, yaw: 0.28, pitch: 0.06, tiltZ: -0.68, zoomMul: 1.08, parts: loadRawWeapon("sword", [3]float32{1, 1, 1})},
		{fileName: "item_celestial_staff.jpg", glowRGB: glowEpic, yaw: 0.22, pitch: 0.05, tiltZ: -0.68, zoomMul: 1.06, parts: loadRawWeapon("staff", [3]float32{1, 1, 1})},
		{fileName: "item_glacier_blade.jpg", glowRGB: glowFrost, yaw: 0.28, pitch: 0.06, tiltZ: -0.68, zoomMul: 1.08, parts: loadRawWeapon("frost", [3]float32{1, 1, 1})},
		{fileName: "item_aether_relic_blade.jpg", glowRGB: glowLegend, yaw: 0.25, pitch: 0.06, tiltZ: -0.68, zoomMul: 1.08, parts: loadRawWeapon("hammer", [3]float32{1, 1, 1})},
		{fileName: "item_astral_greatsword.jpg", glowRGB: glowLegend, yaw: 0.28, pitch: 0.06, tiltZ: -0.68, zoomMul: 1.08, parts: loadRawWeapon("astral", [3]float32{1, 1, 1})},

		// 6 Chest Armor / Dresses (matching exact 3D outfit_*.glb + palette tiers in wardrobe_catalog.go!)
		{fileName: "item_starter_cuirass.jpg", glowRGB: glowUncommon, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[0])}, // 晨曦圣殿 (outfit_royal)
		{fileName: "item_knight_cuirass.jpg", glowRGB: glowRare, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[1])},      // 绯红骑士 (outfit_royal crimson)
		{fileName: "item_starweave_robe.jpg", glowRGB: glowEpic, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[4])},      // 星落礼服 (outfit_starfall)
		{fileName: "item_frostweave_mantle.jpg", glowRGB: glowFrost, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[5])}, // 霜雪圣使 (outfit_tide ice-blue)
		{fileName: "item_aether_aegis_plate.jpg", glowRGB: glowLegend, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[2])}, // 潮汐礼装 (outfit_tide azure)
		{fileName: "item_astral_plate.jpg", glowRGB: glowLegend, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[6])},      // 曜金王庭 (outfit_royal gold)

		// 3 Offhand Shields & Grimoire (matching exact 3D offhand_*.glb models!)
		{fileName: "gear_offhand.jpg", glowRGB: glowRare, yaw: 0.30, pitch: 0.08, zoomMul: 1.06, parts: loadRawOffhand("round")},
		{fileName: "item_radiant_aegis.jpg", glowRGB: glowEpic, yaw: 0.30, pitch: 0.08, zoomMul: 1.06, parts: loadRawOffhand("badge")},
		{fileName: "item_aether_grimoire.jpg", glowRGB: glowLegend, yaw: 0.18, pitch: 0.22, tiltZ: -0.08, zoomMul: 1.08, parts: loadRawOffhand("grimoire")},

		// 3 Feminine Anime Hair Accessories (matching exact 3D hero_accessories.glb head variants!)
		{fileName: "gear_helm.jpg", glowRGB: glowEpic, yaw: -1.15, pitch: 0.14, zoomMul: 1.08, parts: loadHeadpiece("hairpin", "", 0xffdce8, 0xf2d692, 0x5ccaff)},
		{fileName: "item_valkyrie_diadem.jpg", glowRGB: glowFrost, yaw: -0.78, pitch: 0.10, zoomMul: 1.06, parts: loadHeadpiece("wings", "headwing_r_", 0xf2f7ff, 0xefd89a, 0x54f0d0)},
		{fileName: "item_astral_crown.jpg", glowRGB: glowLegend, yaw: -0.32, pitch: 0.18, zoomMul: 1.08, parts: loadHeadpiece("headband", "", 0x4c3d72, 0xffd86b, 0xdc8aff)},

		// Expanded 4 Mainhand Weapons
		{fileName: "item_starlight_wand.jpg", glowRGB: glowEpic, yaw: 0.24, pitch: 0.08, tiltZ: -0.68, zoomMul: 1.06, parts: loadRawWeapon("wand", [3]float32{1, 1, 1})},
		{fileName: "item_windcleaver_axe.jpg", glowRGB: glowRare, yaw: 0.24, pitch: 0.06, tiltZ: -0.64, zoomMul: 1.08, parts: loadRawWeapon("axe1h", [3]float32{1, 1, 1})},
		{fileName: "item_silverwing_crossbow.jpg", glowRGB: glowEpic, yaw: 0.28, pitch: 0.06, tiltZ: -0.58, zoomMul: 1.08, parts: loadRawWeapon("bow", [3]float32{1, 1, 1})},
		{fileName: "item_gleam_handbow.jpg", glowRGB: glowEpic, yaw: 0.65, pitch: 0.42, tiltZ: -0.28, zoomMul: 1.06, parts: loadRawWeapon("handbow", [3]float32{1, 1, 1})},

		// Expanded 4 Offhands
		{fileName: "item_windwood_buckler.jpg", glowRGB: glowRare, yaw: 0.30, pitch: 0.08, zoomMul: 1.06, parts: loadRawOffhand("barbarian")},
		{fileName: "item_thorned_bulwark.jpg", glowRGB: glowEpic, yaw: 0.30, pitch: 0.08, zoomMul: 1.06, parts: loadRawOffhand("spikes")},
		{fileName: "item_celestial_codex.jpg", glowRGB: glowEpic, yaw: 0.36, pitch: 0.16, tiltZ: -0.14, zoomMul: 1.08, parts: loadRawOffhand("codex")},
		{fileName: "item_royal_tower_shield.jpg", glowRGB: glowLegend, yaw: 0.30, pitch: 0.08, zoomMul: 1.06, parts: loadRawOffhand("square")},

		// Expanded 4 Outfits (Sakura & Shino CC0 VRoid models + curated dyes)
		{fileName: "item_sakura_kimono.jpg", glowRGB: glowEpic, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[8])},
		{fileName: "item_academy_sailor_dress.jpg", glowRGB: glowEpic, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[9])},
		{fileName: "item_rose_witch_gown.jpg", glowRGB: glowLegend, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[10])},
		{fileName: "item_azure_academy_uniform.jpg", glowRGB: glowFrost, yaw: 0.20, pitch: 0.06, zoomMul: 1.06, parts: loadOutfitGarment(aeloriaOutfits[11])},

		// Expanded 2 Feminine Hairpieces + 2 Back Accessories
		{fileName: "item_sakura_bow.jpg", glowRGB: glowEpic, yaw: -0.35, pitch: 0.14, zoomMul: 1.06, parts: loadHeadpiece("bigbow", "", 0xff92b6, 0xf6d88c, 0xfff4fa)},
		{fileName: "item_cat_ear_band.jpg", glowRGB: glowLegend, yaw: 0.16, pitch: 0.14, zoomMul: 1.06, parts: loadHeadpiece("catears", "", 0x2a2640, 0xffd86a, 0xffadc8)},
		{fileName: "item_seraph_wings.jpg", glowRGB: glowLegend, yaw: 3.14, pitch: 0.10, zoomMul: 1.06, parts: loadBackpiece("backwings", 0xf4f8ff, 0xf4d88c, 0x6ae8ff)},
		{fileName: "item_ribbon_cape.jpg", glowRGB: glowEpic, yaw: 3.14, pitch: 0.10, zoomMul: 1.06, parts: loadBackpiece("backbow", 0xff7ca4, 0xf4d68c, 0xffe678)},
	}

	outDir := filepath.Join("assets", "art")

	var activeJob *iconJob
	var renderErr error
	var cam *render3d.CameraBuffer
	var defaults *render3d.MaterialDefaults
	var charPipe *toonchar.Renderer
	var rampTex *render3d.GPUTexture
	var pal *render3d.GPUSkinPalette
	var rootCx *core.Scope

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rootCx = cx
		return gpu.View(cx, gpu.ViewProps{
			TestID:      "icon-studio-gpu",
			DepthFormat: gpu.FormatDepth24Plus,
			Style:       core.Style{Width: core.Pt(320), Height: core.Pt(320)},
			OnReady: func(dev *gpu.Device) {
				var err error
				cam, err = render3d.NewCameraBuffer(cx, dev)
				if err != nil {
					renderErr = err
					return
				}
				defaults, err = render3d.NewMaterialDefaults(cx, dev, render3d.MaterialDefaultsOptions{Retained: true})
				if err != nil {
					renderErr = err
					return
				}
				charPipe, err = toonchar.NewRenderer(cx, dev, toonchar.RendererOptions{
					Label:           "icon.studio.char",
					CameraLayout:    cam.Layout(),
					ColorFormat:     dev.SurfaceFormat(),
					DepthFormat:     gpu.FormatDepth24Plus,
					SampleCount:     1,
					InitialCapacity: 16,
					Retained:        true,
				})
				if err != nil {
					renderErr = err
					return
				}
				rampTex, err = render3d.UploadTexture(cx, dev, rampImg, render3d.TextureUpload{Label: "icon.ramp", SRGB: true, Retained: true})
				if err != nil {
					renderErr = err
					return
				}
				pal, err = render3d.NewGPUSkinPalette(cx, dev, render3d.SkinPaletteOptions{Label: "icon.pal", Retained: true})
				if err != nil {
					renderErr = err
					return
				}
			},
			OnFrame: func(frame *gpu.Frame) {
				if activeJob == nil || charPipe == nil || renderErr != nil {
					return
				}
				dev := frame.Device()
				w, h := frame.Size()
				if w <= 0 || h <= 0 {
					return
				}
				// Center & orient all parts cleanly around origin, then compute tight bounding box.
				var minP = math3d.Vec3{X: math.MaxFloat32, Y: math.MaxFloat32, Z: math.MaxFloat32}
				var maxP = math3d.Vec3{X: -math.MaxFloat32, Y: -math.MaxFloat32, Z: -math.MaxFloat32}
				for _, pt := range activeJob.parts {
					for _, ix := range pt.mesh.Indices {
						v := pt.mesh.Positions[ix]
						if v.X < minP.X {
							minP.X = v.X
						}
						if v.Y < minP.Y {
							minP.Y = v.Y
						}
						if v.Z < minP.Z {
							minP.Z = v.Z
						}
						if v.X > maxP.X {
							maxP.X = v.X
						}
						if v.Y > maxP.Y {
							maxP.Y = v.Y
						}
						if v.Z > maxP.Z {
							maxP.Z = v.Z
						}
					}
				}
				center := math3d.Vec3{
					X: (minP.X + maxP.X) * 0.5,
					Y: (minP.Y + maxP.Y) * 0.5,
					Z: (minP.Z + maxP.Z) * 0.5,
				}
				modelXf := math3d.RotateZ(activeJob.tiltZ).Mul(math3d.Translate(math3d.Vec3{X: -center.X, Y: -center.Y, Z: -center.Z}))

				// Compute oriented bounding extents for camera framing.
				var oMin = math3d.Vec3{X: math.MaxFloat32, Y: math.MaxFloat32, Z: math.MaxFloat32}
				var oMax = math3d.Vec3{X: -math.MaxFloat32, Y: -math.MaxFloat32, Z: -math.MaxFloat32}
				for _, pt := range activeJob.parts {
					for _, ix := range pt.mesh.Indices {
						v := pt.mesh.Positions[ix]
						tv := modelXf.TransformPoint(v)
						if tv.X < oMin.X {
							oMin.X = tv.X
						}
						if tv.Y < oMin.Y {
							oMin.Y = tv.Y
						}
						if tv.Z < oMin.Z {
							oMin.Z = tv.Z
						}
						if tv.X > oMax.X {
							oMax.X = tv.X
						}
						if tv.Y > oMax.Y {
							oMax.Y = tv.Y
						}
						if tv.Z > oMax.Z {
							oMax.Z = tv.Z
						}
					}
				}
				oCenter := math3d.Vec3{
					X: (oMin.X + oMax.X) * 0.5,
					Y: (oMin.Y + oMax.Y) * 0.5,
					Z: (oMin.Z + oMax.Z) * 0.5,
				}
				extX := oMax.X - oMin.X
				extY := oMax.Y - oMin.Y
				extZ := oMax.Z - oMin.Z
				maxSpan := max(extX, max(extY, extZ*0.6))
				if maxSpan < 0.05 {
					maxSpan = 1.0
				}
				fov := float32(0.46)
				dist := (maxSpan * 0.5 / float32(math.Tan(float64(fov*0.5)))) * 1.18 * activeJob.zoomMul + extZ*0.5

				studioCam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, fov, float32(w)/float32(h), 0.05, 50.0)
				orbit := scene3d.NewOrbitController(oCenter, dist)
				orbit.SetAngles(activeJob.yaw, activeJob.pitch)
				orbit.Apply(studioCam)
				cam.WriteCamera(studioCam)

				if err := pal.Update(dev, []math3d.Mat4{modelXf}); err != nil {
					renderErr = err
					return
				}

				draws := make([]toonchar.Draw, 0, len(activeJob.parts))
				for i, pt := range activeJob.parts {
					gm, err := render3d.UploadSkinnedMesh(rootCx, dev, pt.mesh, render3d.MeshUpload{
						Label: fmt.Sprintf("icon.%s.m%d", activeJob.fileName, i),
					})
					if err != nil {
						renderErr = err
						return
					}
					var gtex *render3d.GPUTexture
					if pt.tex != nil {
						gtex, err = render3d.UploadTexture(rootCx, dev, pt.tex, render3d.TextureUpload{
							Label: fmt.Sprintf("icon.%s.t%d", activeJob.fileName, i),
							SRGB:  true,
						})
						if err != nil {
							renderErr = err
							return
						}
					}
					m := render3d.DefaultToonMaterial()
					m.BaseColorFactor = [4]float32{pt.tint[0], pt.tint[1], pt.tint[2], 1}
					m.BaseColorTexture = gtex
					m.RampTexture = rampTex
					m.ShadowColor = [3]float32{0.78, 0.80, 0.90}
					m.RimColor = [3]float32{0.34, 0.42, 0.58}
					m.RimThreshold = 0.72
					m.RimSmoothness = 0.16
					if pt.spec > 0 {
						m.SpecularColor = [3]float32{pt.spec, pt.spec * 0.98, pt.spec * 0.92}
						m.SpecularThreshold = 0.78
						m.SpecularSmoothness = 0.10
						m.SpecularPower = 40
					} else {
						m.SpecularColor = [3]float32{0, 0, 0}
					}
					m.OutlineWidth = 0.0012
					m.OutlineColor = [4]float32{0.10, 0.11, 0.18, 1}
					m.OutlineClipSpace = true
					gmat, err := charPipe.NewMaterial(rootCx, dev, defaults, m, fmt.Sprintf("icon.%s.mat%d", activeJob.fileName, i))
					if err != nil {
						renderErr = err
						return
					}
					draws = append(draws, toonchar.Draw{
						Mesh:        gm,
						Material:    gmat,
						SkinPalette: pal,
					})
				}

				light := render3d.ToonLight{
					Key: render3d.DirectionalLight{
						Direction: math3d.Vec3{X: -0.45, Y: -0.62, Z: -0.64}.Norm(),
						Color:     math3d.Vec3{X: 1.0, Y: 0.98, Z: 0.94},
						Intensity: 1.12,
					},
					Ambient: render3d.AmbientLight{
						Color:     math3d.Vec3{X: 0.46, Y: 0.50, Z: 0.62},
						Intensity: 1.05,
					},
				}

				charPipe.Begin()
				pass := frame.BeginRenderPass(gpu.RenderPassDesc{
					Label: "icon.studio.pass",
					ColorAttachments: []gpu.ColorAttachment{{
						LoadOp:     gpu.LoadClear,
						StoreOp:    gpu.StoreStore,
						ClearColor: core.RGBA(0, 0),
					}},
					DepthStencil: &gpu.DepthStencilAttachment{
						DepthLoadOp:  gpu.LoadClear,
						DepthStoreOp: gpu.StoreDiscard,
						ClearDepth:   1.0,
					},
				})
				if err := charPipe.Draw(dev, pass, cam.BindGroup(), light, draws...); err != nil {
					pass.End()
					renderErr = err
					return
				}
				pass.End()
				frame.Submit()
			},
		})
	}, nsgotest.Size(320, 320), nsgotest.ManualFrames())

	// Render each job, composite over crisp Genshin dark slate-navy vignette + rarity aura, downsample 320->160.
	for i := range jobs {
		job := &jobs[i]
		activeJob = job
		renderErr = nil
		app.Advance(16)
		if renderErr != nil {
			t.Fatalf("render %s: %v", job.fileName, renderErr)
		}
		fg, err := app.GPUReadPixels("id:icon-studio-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", job.fileName, err)
		}
		comp := compositeStudioIcon(fg, job.glowRGB, 160)
		outPath := filepath.Join(outDir, job.fileName)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := jpeg.Encode(f, comp, &jpeg.Options{Quality: 92}); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", outPath, err)
		}
		f.Close()
		t.Logf("rendered 3D icon %s", outPath)
	}
}

func compositeStudioIcon(fg *image.RGBA, glowRGB [3]float64, outSize int) *image.RGBA {
	sb := fg.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	// First composite at native resolution (320x320) over dark slate-navy vignette + subtle rarity halo.
	full := image.NewRGBA(image.Rect(0, 0, sw, sh))
	cx, cy := float64(sw)*0.5, float64(sh)*0.5
	maxR := math.Hypot(cx, cy)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			d := math.Hypot(float64(x)-cx, float64(y)-cy) / maxR
			// Base dark slate-navy radial gradient matching our existing Genshin icon palette (#181c2e -> #0d101b)
			bgR := 28.0*(1.0-d) + 12.0*d
			bgG := 33.0*(1.0-d) + 15.0*d
			bgB := 52.0*(1.0-d) + 27.0*d
			// Soft studio rim halo behind the item
			halo := math.Exp(-d * d * 4.8) * 0.42
			bgR = min(255.0, bgR+glowRGB[0]*halo)
			bgG = min(255.0, bgG+glowRGB[1]*halo)
			bgB = min(255.0, bgB+glowRGB[2]*halo)

			c := fg.RGBAAt(sb.Min.X+x, sb.Min.Y+y)
			a := float64(c.A) / 255.0
			r := float64(c.R)*a + bgR*(1.0-a)
			g := float64(c.G)*a + bgG*(1.0-a)
			b := float64(c.B)*a + bgB*(1.0-a)
			full.SetRGBA(x, y, color.RGBA{
				R: uint8(min(255.0, math.Round(r))),
				G: uint8(min(255.0, math.Round(g))),
				B: uint8(min(255.0, math.Round(b))),
				A: 255,
			})
		}
	}
	// Clean 2x2 box filter downscale (320x320 -> 160x160) for crisp supersampled anti-aliasing!
	dst := image.NewRGBA(image.Rect(0, 0, outSize, outSize))
	sxRatio := float64(sw) / float64(outSize)
	syRatio := float64(sh) / float64(outSize)
	for dy := 0; dy < outSize; dy++ {
		y0 := int(math.Floor(float64(dy) * syRatio))
		y1 := min(sh, int(math.Ceil(float64(dy+1)*syRatio)))
		for dx := 0; dx < outSize; dx++ {
			x0 := int(math.Floor(float64(dx) * sxRatio))
			x1 := min(sw, int(math.Ceil(float64(dx+1)*sxRatio)))
			var rSum, gSum, bSum, cnt float64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					p := full.RGBAAt(x, y)
					rSum += float64(p.R)
					gSum += float64(p.G)
					bSum += float64(p.B)
					cnt++
				}
			}
			if cnt == 0 {
				cnt = 1
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8(math.Round(rSum / cnt)),
				G: uint8(math.Round(gSum / cnt)),
				B: uint8(math.Round(bSum / cnt)),
				A: 255,
			})
		}
	}
	return dst
}

// TestAuditAll3DGearSlots renders full-body 3D paperdoll screenshots across distinct
// equipment loadouts to /tmp/audit_gear_*.png for visual verification of every 3D slot.
// Run with: AETHER_AUDIT_GEAR_3D=1 go test -v -run TestAuditAll3DGearSlots ./apps/client/
func TestAuditAll3DGearSlots(t *testing.T) {
	if os.Getenv("AETHER_AUDIT_GEAR_3D") == "" {
		t.Skip("set AETHER_AUDIT_GEAR_3D=1 to render 3D paperdoll gear audit PNGs")
	}

	type auditShot struct {
		name string
		eq   [protocol.EquipSlots]string
		yaw  float32
		zoom float32
	}
	shots := []auditShot{
		{
			name: "setA",
			eq: [protocol.EquipSlots]string{
				0:  "skyward-blade",
				1:  "knight-cuirass",
				3:  "starlight-helm",
				4:  "crescent-pendant",
				5:  "lionheart-pauldrons",
				6:  "windwing-cloak",
				8:  "aether-order-tabard",
				9:  "mithril-bracers",
				10: "dragonscale-gauntlets",
				11: "obsidian-belt",
				12: "sanctum-greaves",
				13: "silverwing-boots",
				17: "astral-aegis-shield",
			},
			yaw:  0.18,
			zoom: 3.15,
		},
		{
			name: "setB",
			eq: [protocol.EquipSlots]string{
				0:  "celestial-staff",
				1:  "starweave-robe",
				3:  "astral-crown",
				4:  "zephyr-amulet",
				5:  "frostfang-pauldrons",
				6:  "seraphim-mantle",
				9:  "runic-vambraces",
				10: "starforged-gauntlets",
				11: "celestial-girdle",
				12: "astral-greaves",
				13: "windstrider-boots",
				17: "aether-grimoire",
			},
			yaw:  0.18,
			zoom: 3.15,
		},
		{
			name: "angleC",
			eq: [protocol.EquipSlots]string{
				0:  "astral-greatsword",
				1:  "aether-aegis-plate",
				3:  "valkyrie-diadem",
				4:  "crescent-pendant",
				5:  "frostfang-pauldrons",
				6:  "seraphim-mantle",
				8:  "aether-order-tabard",
				9:  "mithril-bracers",
				10: "starforged-gauntlets",
				11: "celestial-girdle",
				12: "glacial-cuisses",
				13: "silverwing-boots",
				17: "radiant-aegis",
			},
			yaw:  0.65,
			zoom: 2.85,
		},
		{
			name: "unequipped",
			eq: [protocol.EquipSlots]string{
				1: "starter-cuirass",
			},
			yaw:  0.18,
			zoom: 3.15,
		},
		{
			name: "head_hairpin",
			eq: [protocol.EquipSlots]string{
				1: "starter-cuirass",
				3: "starlight-helm",
			},
			yaw:  -0.38,
			zoom: 2.08,
		},
		{
			name: "head_wings",
			eq: [protocol.EquipSlots]string{
				1: "aether-aegis-plate",
				3: "valkyrie-diadem",
			},
			yaw:  0.14,
			zoom: 3.15,
		},
		{
			name: "head_headband",
			eq: [protocol.EquipSlots]string{
				1: "starweave-robe",
				3: "astral-crown",
			},
			yaw:  -0.22,
			zoom: 2.08,
		},
	}

	var cur *auditShot
	var pd paperdollRenderer
	var setupErr error
	var drawErr error
	baseNow := time.Now()
	step := 0

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:      "gear-audit-gpu",
			DepthFormat: gpu.FormatDepth24Plus,
			SampleCount: 4,
			Style:       core.Style{Width: core.Pt(360), Height: core.Pt(560)},
			OnReady: func(dev *gpu.Device) {
				setupErr = pd.setup(cx, dev, "")
			},
			OnFrame: func(frame *gpu.Frame) {
				if cur == nil || setupErr != nil || drawErr != nil {
					return
				}
				step++
				vis := protocol.GearVisualFromEquipped(cur.eq, 0)
				drawErr = pd.draw(frame, 0, 0, protocol.DefaultAppearance(0), vis, &cur.eq, cur.yaw, cur.zoom, baseNow.Add(time.Duration(step)*100*time.Millisecond))
			},
		})
	})

	for i := range shots {
		cur = &shots[i]
		app.Advance(32)
		app.Advance(32)
		if setupErr != nil {
			t.Fatalf("setup: %v", setupErr)
		}
		if drawErr != nil {
			t.Fatalf("draw %s: %v", cur.name, drawErr)
		}
		img, err := app.GPUReadPixels("id:gear-audit-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", cur.name, err)
		}
		outPath := filepath.Join("/tmp", "audit_gear_"+cur.name+".png")
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", outPath, err)
		}
		f.Close()
		t.Logf("rendered 3D gear audit: %s", outPath)
	}
}

// TestAuditAllWeaponsNoClip renders all 6 mainhand weapons on the widest flared dress
// (outfit_royal) from front-3/4 and right-side angles to verify zero skirt/sleeve clipping.
// Run with: AETHER_AUDIT_WEAPONS=1 go test -v -run TestAuditAllWeaponsNoClip ./apps/client/
func TestAuditAllWeaponsNoClip(t *testing.T) {
	if os.Getenv("AETHER_AUDIT_WEAPONS") == "" {
		t.Skip("set AETHER_AUDIT_WEAPONS=1 to render weapon clearance audit PNGs")
	}

	type shot struct {
		name   string
		weapon string
		yaw    float32
	}
	shots := []shot{
		{"dagger_front", "starter-blade", -0.22},
		{"sword_front", "skyward-blade", -0.22},
		{"sword_side", "skyward-blade", -1.15},
		{"staff_front", "celestial-staff", -0.22},
		{"staff_side", "celestial-staff", -1.15},
		{"frost_front", "glacier-blade", -0.22},
		{"hammer_front", "aether-relic-blade", -0.22},
		{"hammer_side", "aether-relic-blade", -1.15},
		{"astral_front", "astral-greatsword", -0.22},
	}

	var cur *shot
	var pd paperdollRenderer
	var setupErr, drawErr error
	baseNow := time.Now()
	step := 0

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:      "weap-audit-gpu",
			DepthFormat: gpu.FormatDepth24Plus,
			SampleCount: 4,
			Style:       core.Style{Width: core.Pt(360), Height: core.Pt(560)},
			OnReady: func(dev *gpu.Device) {
				setupErr = pd.setup(cx, dev, "")
			},
			OnFrame: func(frame *gpu.Frame) {
				if cur == nil || setupErr != nil || drawErr != nil {
					return
				}
				step++
				eq := [protocol.EquipSlots]string{
					0: cur.weapon,
					1: "starter-cuirass",
					5: "lionheart-pauldrons",
				}
				vis := protocol.GearVisualFromEquipped(eq, 0)
				drawErr = pd.draw(frame, 0, 0, protocol.DefaultAppearance(0), vis, &eq, cur.yaw, 3.15, baseNow.Add(time.Duration(step)*100*time.Millisecond))
			},
		})
	})

	for i := range shots {
		cur = &shots[i]
		app.Advance(32)
		app.Advance(32)
		if setupErr != nil {
			t.Fatalf("setup: %v", setupErr)
		}
		if drawErr != nil {
			t.Fatalf("draw %s: %v", cur.name, drawErr)
		}
		img, err := app.GPUReadPixels("id:weap-audit-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", cur.name, err)
		}
		outPath := filepath.Join("/tmp", "audit_weap_"+cur.name+".png")
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", outPath, err)
		}
		f.Close()
		t.Logf("rendered weapon audit: %s", outPath)
	}
}

// TestAuditExpansionShowcase renders all newly added outfits, weapons, offhands,
// feminine hairpieces, and back accessories from front and back 3/4 angles.
// Run with: AETHER_AUDIT_EXPAND=1 go test -v -run TestAuditExpansionShowcase ./apps/client/
func TestAuditExpansionShowcase(t *testing.T) {
	if os.Getenv("AETHER_AUDIT_EXPAND") == "" {
		t.Skip("set AETHER_AUDIT_EXPAND=1 to render expansion showcase PNGs")
	}

	type shot struct {
		name string
		eq   [protocol.EquipSlots]string
		yaw  float32
	}
	shots := []shot{
		{
			name: "sakura_wand_codex",
			eq: [protocol.EquipSlots]string{
				0: "starlight-wand", 1: "sakura-kimono", 3: "sakura-bow", 6: "ribbon-cape", 17: "celestial-codex",
			},
			yaw: -0.22,
		},
		{
			name: "shino_catears_xbow",
			eq: [protocol.EquipSlots]string{
				0: "silverwing-crossbow", 1: "academy-sailor-dress", 3: "cat-ear-band", 6: "seraph-wings", 17: "royal-tower-shield",
			},
			yaw: -0.20,
		},
		{
			name: "rose_axe_spikes",
			eq: [protocol.EquipSlots]string{
				0: "windcleaver-axe", 1: "rose-witch-gown", 3: "cat-ear-band", 6: "ribbon-cape", 17: "thorned-bulwark",
			},
			yaw: -0.22,
		},
		{
			name: "azure_handbow_buckler",
			eq: [protocol.EquipSlots]string{
				0: "gleam-handbow", 1: "azure-academy-uniform", 3: "sakura-bow", 6: "seraph-wings", 17: "windwood-buckler",
			},
			yaw: -0.22,
		},
		{
			name: "back_wings",
			eq: [protocol.EquipSlots]string{
				1: "academy-sailor-dress", 3: "cat-ear-band", 6: "seraph-wings",
			},
			yaw: 2.72,
		},
		{
			name: "back_bow",
			eq: [protocol.EquipSlots]string{
				1: "sakura-kimono", 3: "sakura-bow", 6: "ribbon-cape",
			},
			yaw: 2.72,
		},
		{
			name: "side90_full_axe",
			eq: [protocol.EquipSlots]string{
				0: "aether-relic-blade", 1: "astral-plate", 3: "astral-crown", 4: "crescent-pendant",
				5: "lionheart-pauldrons", 6: "seraphim-mantle", 8: "aether-order-tabard",
				9: "runic-vambraces", 11: "obsidian-belt", 12: "astral-greaves", 13: "windstrider-boots",
				17: "celestial-codex",
			},
			yaw: -1.57,
		},
		{
			name: "side90_sword",
			eq: [protocol.EquipSlots]string{
				0: "astral-greatsword", 1: "astral-plate", 3: "astral-crown", 4: "crescent-pendant",
				5: "lionheart-pauldrons", 6: "seraphim-mantle", 8: "aether-order-tabard",
				11: "obsidian-belt", 12: "astral-greaves", 13: "windstrider-boots",
			},
			yaw: -1.57,
		},
		{
			name: "side90_axe1h",
			eq: [protocol.EquipSlots]string{
				0: "windcleaver-axe", 1: "astral-plate", 3: "astral-crown", 4: "crescent-pendant",
				5: "lionheart-pauldrons", 6: "seraphim-mantle", 8: "aether-order-tabard",
				9: "runic-vambraces", 11: "obsidian-belt", 12: "astral-greaves", 13: "windstrider-boots",
				17: "radiant-aegis",
			},
			yaw: -1.57,
		},
		{
			name: "side90_bow_shield",
			eq: [protocol.EquipSlots]string{
				0: "silverwing-crossbow", 1: "academy-sailor-dress", 3: "cat-ear-band", 6: "seraph-wings",
				17: "royal-tower-shield",
			},
			yaw: -1.57,
		},
		{
			name: "front_full_axe",
			eq: [protocol.EquipSlots]string{
				0: "aether-relic-blade", 1: "astral-plate", 3: "astral-crown", 4: "crescent-pendant",
				5: "lionheart-pauldrons", 6: "seraphim-mantle", 8: "aether-order-tabard",
				9: "runic-vambraces", 11: "obsidian-belt", 12: "astral-greaves", 13: "windstrider-boots",
				17: "celestial-codex",
			},
			yaw: -0.18,
		},
	}

	var cur *shot
	var pd paperdollRenderer
	var setupErr, drawErr error
	baseNow := time.Now()
	step := 0

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:      "expand-audit-gpu",
			DepthFormat: gpu.FormatDepth24Plus,
			SampleCount: 4,
			Style:       core.Style{Width: core.Pt(360), Height: core.Pt(560)},
			OnReady: func(dev *gpu.Device) {
				setupErr = pd.setup(cx, dev, "")
			},
			OnFrame: func(frame *gpu.Frame) {
				if cur == nil || setupErr != nil || drawErr != nil {
					return
				}
				step++
				vis := protocol.GearVisualFromEquipped(cur.eq, 0)
				drawErr = pd.draw(frame, 0, 0, protocol.DefaultAppearance(0), vis, &cur.eq, cur.yaw, 3.25, baseNow.Add(time.Duration(step)*100*time.Millisecond))
			},
		})
	})

	for i := range shots {
		cur = &shots[i]
		app.Advance(32)
		app.Advance(32)
		if setupErr != nil {
			t.Fatalf("setup: %v", setupErr)
		}
		if drawErr != nil {
			t.Fatalf("draw %s: %v", cur.name, drawErr)
		}
		img, err := app.GPUReadPixels("id:expand-audit-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", cur.name, err)
		}
		outPath := filepath.Join("/tmp", "audit_exp_"+cur.name+".png")
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", outPath, err)
		}
		f.Close()
		t.Logf("rendered expansion audit: %s", outPath)
	}
}
