package main

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo-game/pkg/sceneformat"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

//go:embed scenes/*.scene.yaml
var embeddedScenesFS embed.FS

// sceneBackdropNode holds one top-level (possibly animated) object subtree from
// a .scene.yaml sky_backdrop or animated arena layer so floating islands, clouds,
// waterfalls, and rotating rune rings are driven directly by YAML scene data.
type sceneBackdropNode struct {
	id         string
	basePos    math3d.Vec3
	rotX       float32
	rotY       float32
	rotZ       float32
	scale      math3d.Vec3
	cullRadius float32

	bobAmp   float32
	bobSpeed float32
	bobPhase float32

	driftAmp   float32
	driftSpeed float32
	driftPhase float32

	spinZSpeed float32

	// Optional waterfall/mist sea-pinning relative to parent island Y.
	hasWaterfallSeaY bool
	waterfallSeaY    float32
	hasPinSeaY       bool
	pinSeaY          float32

	// Render payload (either a glTF worldPropGPU or a procedural EnvDraw mesh+material).
	prop     *worldPropGPU
	prim     string
	mesh     *render3d.GPUMesh
	mat      *toonchar.EnvMaterial
	blend    toonchar.EnvBlendMode
	children []sceneBackdropNode
}

// loadSceneDoc reads and validates an NSGo v4 .scene.yaml file, preferring the
// on-disk file when running from the project directory (for instant hot-editing
// under `nsgo dev`) and falling back to the embedded copy in release/WASM builds.
func loadSceneDoc(relPath string) (*sceneformat.SceneDoc, error) {
	var raw []byte
	var err error
	if data, diskErr := os.ReadFile(relPath); diskErr == nil {
		raw = data
	} else if data, diskErr := os.ReadFile(filepath.Join("apps", "client", relPath)); diskErr == nil {
		raw = data
	} else {
		raw, err = embeddedScenesFS.ReadFile(relPath)
		if err != nil {
			return nil, fmt.Errorf("read scene %s: %w", relPath, err)
		}
	}
	doc, err := sceneformat.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse scene %s: %w", relPath, err)
	}
	if err := sceneformat.Validate(doc); err != nil {
		return nil, fmt.Errorf("validate scene %s: %w", relPath, err)
	}
	return doc, nil
}

func scenePropFloat(m map[string]any, key string, def float32) (float32, bool) {
	if m == nil {
		return def, false
	}
	v, ok := m[key]
	if !ok {
		return def, false
	}
	switch n := v.(type) {
	case float64:
		return float32(n), true
	case float32:
		return n, true
	case int:
		return float32(n), true
	case int64:
		return float32(n), true
	default:
		return def, false
	}
}

func scenePropString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

func sceneBlendMode(m map[string]any) toonchar.EnvBlendMode {
	switch scenePropString(m, "blend") {
	case "alpha":
		return toonchar.EnvAlpha
	case "additive":
		return toonchar.EnvAdditive
	default:
		return toonchar.EnvOpaque
	}
}

func (r *toonRenderer) resolveSceneModel(modelPath string) *worldPropGPU {
	if strings.HasPrefix(modelPath, fieldPath) {
		return r.field[strings.TrimSuffix(strings.TrimPrefix(modelPath, fieldPath), ".glb")]
	}
	switch modelPath {
	case "assets/models/world/world_pillar.glb":
		return r.propPillar
	case "assets/models/world/world_torch.glb":
		return r.propTorch
	case "assets/models/world/world_windmill.glb":
		return r.propWindmill
	case "assets/models/world/world_arch.glb":
		return r.propArch
	case "assets/models/world/world_well.glb":
		return r.propWell
	case "assets/models/world/world_cottage.glb":
		return r.propCottage
	case "assets/models/world/world_tavern.glb":
		return r.propTavern
	case "assets/models/world/world_tree_green.glb":
		return r.propTreeGreen
	case "assets/models/world/world_tree_sakura.glb":
		return r.propTreeSakura
	case "assets/models/world/world_bush.glb":
		return r.propBush
	case "assets/models/world/world_castle.glb":
		return r.propCastle
	default:
		return nil
	}
}

func (r *toonRenderer) resolveScenePrim(prim string) *render3d.GPUMesh {
	switch prim {
	case "disc":
		return r.discMesh
	case "thinRing":
		return r.thinRingMesh
	default:
		return nil
	}
}

func (r *toonRenderer) resolveSceneMat(matName string) *toonchar.EnvMaterial {
	switch matName {
	case "stone":
		return r.matStone
	case "water":
		return r.matWater
	case "treeTrunk":
		return r.matTreeTrunk
	case "bossGold":
		return r.matBossGold
	case "crystal":
		return r.matCrystal
	case "grassTuft":
		return r.matGrassTuft
	case "oceanBlue":
		return r.matOceanBlue
	case "islandRock":
		return r.matIslandRock
	case "islandGrass":
		return r.matIslandGrass
	case "canopyGreen":
		return r.matCanopyGreen
	case "waterfall":
		return r.matWaterfall
	case "cloudWhite":
		return r.matCloudWhite
	case "altarFloor":
		return r.matAltarFloor
	case "frostFloor":
		return r.matFrostFloor
	case "astralFloor":
		return r.matAstralFloor
	case "altarStone":
		return r.matAltarStone
	case "pedestal":
		return r.matPedestal
	case "goldFX":
		return r.matGoldFX
	case "arcaneFX":
		return r.matArcaneFX
	default:
		return r.matStone
	}
}

func sceneObjScale(o *sceneformat.ObjectDoc) math3d.Vec3 {
	sx, sy, sz := float32(1), float32(1), float32(1)
	if o.ScaleX != nil {
		sx = *o.ScaleX
	}
	if o.ScaleY != nil {
		sy = *o.ScaleY
	}
	if o.ScaleZ != nil {
		sz = *o.ScaleZ
	}
	return math3d.Vec3{X: sx, Y: sy, Z: sz}
}

func isAnimatedSceneObject(o *sceneformat.ObjectDoc) bool {
	if o == nil {
		return false
	}
	if _, ok := scenePropFloat(o.Properties, "bobAmp", 0); ok {
		return true
	}
	if _, ok := scenePropFloat(o.Properties, "driftAmp", 0); ok {
		return true
	}
	if _, ok := scenePropFloat(o.Properties, "spinZSpeed", 0); ok {
		return true
	}
	return false
}

func (r *toonRenderer) compileBackdropNode(o *sceneformat.ObjectDoc) sceneBackdropNode {
	n := sceneBackdropNode{
		id:      o.ID,
		basePos: math3d.Vec3{X: o.X, Y: o.Y, Z: o.PosZ},
		rotX:    o.RotX,
		rotY:    o.RotY,
		rotZ:    o.RotZ,
		scale:   sceneObjScale(o),
		blend:   sceneBlendMode(o.Properties),
	}
	n.cullRadius, _ = scenePropFloat(o.Properties, "cullRadius", 0)
	n.bobAmp, _ = scenePropFloat(o.Properties, "bobAmp", 0)
	n.bobSpeed, _ = scenePropFloat(o.Properties, "bobSpeed", 0)
	n.bobPhase, _ = scenePropFloat(o.Properties, "bobPhase", 0)
	n.driftAmp, _ = scenePropFloat(o.Properties, "driftAmp", 0)
	n.driftSpeed, _ = scenePropFloat(o.Properties, "driftSpeed", 0)
	n.driftPhase, _ = scenePropFloat(o.Properties, "driftPhase", 0)
	n.spinZSpeed, _ = scenePropFloat(o.Properties, "spinZSpeed", 0)
	n.waterfallSeaY, n.hasWaterfallSeaY = scenePropFloat(o.Properties, "waterfallToSeaY", 0)
	n.pinSeaY, n.hasPinSeaY = scenePropFloat(o.Properties, "pinToSeaY", 0)

	if mesh := r.scenery[o.Model]; mesh != nil {
		n.mesh = mesh
		n.mat = r.resolveSceneMat(scenePropString(o.Properties, "mat"))
	} else if o.Model != "" {
		n.prop = r.resolveSceneModel(o.Model)
	} else {
		n.prim = scenePropString(o.Properties, "prim")
		n.mesh = r.resolveScenePrim(n.prim)
		n.mat = r.resolveSceneMat(scenePropString(o.Properties, "mat"))
	}
	if len(o.Children) > 0 {
		n.children = make([]sceneBackdropNode, 0, len(o.Children))
		for ci := range o.Children {
			n.children = append(n.children, r.compileBackdropNode(&o.Children[ci]))
		}
	}
	return n
}

func (r *toonRenderer) appendStaticSceneLayer(dst *[]staticProp, animatedDst *[]sceneBackdropNode, doc *sceneformat.SceneDoc, layerName string, collectHubAnchors bool) {
	root := scene3d.NewNode("root")
	builtNodes, err := sceneformat.BuildNodes3D(doc, root)
	if err != nil {
		return
	}
	addProp := func(p staticProp) { *dst = append(*dst, p) }
	addSoftShadow := func(x, y, z, radius, maxDist float32) {
		xf := math3d.Translate(math3d.Vec3{X: x, Y: y + 0.032, Z: z}).Mul(math3d.Scale(math3d.Vec3{X: radius, Y: 1, Z: radius}))
		*dst = append(*dst, makeStaticProp(x, y, z, radius+0.5, maxDist, r.discMesh, r.matShadowSoft, xf, toonchar.EnvAlpha, false))
	}

	for li := range doc.Layers {
		l := &doc.Layers[li]
		if l.Name != layerName {
			continue
		}
		var walkStatic func(objs []sceneformat.ObjectDoc)
		walkStatic = func(objs []sceneformat.ObjectDoc) {
			for oi := range objs {
				o := &objs[oi]
				if !o.IsVisible() {
					continue
				}
				if isAnimatedSceneObject(o) {
					if animatedDst != nil {
						*animatedDst = append(*animatedDst, r.compileBackdropNode(o))
					}
					continue
				}
				node := builtNodes.Objects[o.ID]
				if node != nil {
					xf := node.WorldMatrix()
					wp := node.WorldTransform().Pos
					cullRad, _ := scenePropFloat(o.Properties, "cullRadius", 4.0)
					cullOffY, _ := scenePropFloat(o.Properties, "cullOffsetY", 0)
					maxDist := float32(0)
					if o.VisibilityRange != nil && o.VisibilityRange.End > 0 {
						maxDist = o.VisibilityRange.End
					}
					castShadow := o.CastShadow != sceneformat.CastShadowOff
					blend := sceneBlendMode(o.Properties)

					if o.Model != "" && r.scenery[o.Model] == nil {
						if prop := r.resolveSceneModel(o.Model); prop.valid() {
							addStaticWorldProp(addProp, prop, wp.X, wp.Y+cullOffY, wp.Z, cullRad, maxDist, xf, castShadow)
						}
						if collectHubAnchors {
							switch o.Model {
							case "assets/models/world/world_torch.glb":
								r.hubTorchAnchors = append(r.hubTorchAnchors, math3d.Vec3{X: wp.X, Y: wp.Y + 2.18, Z: wp.Z})
							case "assets/models/world/world_tree_sakura.glb":
								canopyY := cullOffY
								if canopyY <= 0 {
									canopyY = 4.0
								}
								r.hubSakuraAnchors = append(r.hubSakuraAnchors, math3d.Vec3{X: wp.X, Y: wp.Y + canopyY, Z: wp.Z})
							}
						}
					} else {
						mesh := r.scenery[o.Model]
						if mesh == nil {
							mesh = r.resolveScenePrim(scenePropString(o.Properties, "prim"))
						}
						if mesh != nil {
							mat := r.resolveSceneMat(scenePropString(o.Properties, "mat"))
							addProp(makeStaticProp(wp.X, wp.Y+cullOffY, wp.Z, cullRad, maxDist, mesh, mat, xf, blend, castShadow))
							if strings.HasSuffix(o.ID, "_altar_floor") || strings.HasSuffix(o.ID, "_dais") {
								addStaticWorldProp(addProp, r.field["dais"], wp.X, wp.Y, wp.Z, cullRad, maxDist, xf, castShadow)
							}
						}
						if collectHubAnchors {
							if strings.HasPrefix(o.ID, "plaza_lantern_orb_") || o.ID == "emerald_pier_lantern_orb" {
								r.hubLanternAnchors = append(r.hubLanternAnchors, wp)
							} else if strings.HasPrefix(o.ID, "dragonfrost_crystal_") {
								r.hubFrostCrystalAnchors = append(r.hubFrostCrystalAnchors, math3d.Vec3{X: wp.X, Y: wp.Y + 1.8, Z: wp.Z})
							}
						}
					}
					if sr, ok := scenePropFloat(o.Properties, "softShadowRadius", 0); ok && sr > 0 {
						sd, _ := scenePropFloat(o.Properties, "softShadowDist", 75)
						addSoftShadow(wp.X, wp.Y, wp.Z, sr, sd)
					}
				}
				if len(o.Children) > 0 {
					walkStatic(o.Children)
				}
			}
		}
		walkStatic(l.Objects)
	}
}

func (r *toonRenderer) loadWorldScenes() error {
	hubDoc, err := loadSceneDoc("scenes/hub.scene.yaml")
	if err != nil {
		return err
	}
	dungeonPaths := [3]string{
		"scenes/dungeon.scene.yaml",
		"scenes/dungeon_frost.scene.yaml",
		"scenes/dungeon_astral.scene.yaml",
	}
	var dungeonDocs [3]*sceneformat.SceneDoc
	for i, path := range dungeonPaths {
		doc, err := loadSceneDoc(path)
		if err != nil {
			return err
		}
		dungeonDocs[i] = doc
	}

	if hubDoc.BackgroundColor != "" {
		if c, err := core.ParseColor(hubDoc.BackgroundColor); err == nil {
			skyColor = c
		}
	}

	hubStatic := make([]staticProp, 0, 260)
	hubFountain := make([]staticProp, 0, 12)
	var hubBackdrop []sceneBackdropNode
	r.hubTorchAnchors = r.hubTorchAnchors[:0]
	r.hubSakuraAnchors = r.hubSakuraAnchors[:0]
	r.hubLanternAnchors = r.hubLanternAnchors[:0]
	r.hubFrostCrystalAnchors = r.hubFrostCrystalAnchors[:0]
	r.appendStaticSceneLayer(&hubStatic, &hubBackdrop, hubDoc, "architecture", true)
	r.appendStaticSceneLayer(&hubStatic, &hubBackdrop, hubDoc, "foliage", true)
	r.appendStaticSceneLayer(&hubFountain, nil, hubDoc, "fountain", true)
	for li := range hubDoc.Layers {
		if hubDoc.Layers[li].Name == "sky_backdrop" {
			for oi := range hubDoc.Layers[li].Objects {
				hubBackdrop = append(hubBackdrop, r.compileBackdropNode(&hubDoc.Layers[li].Objects[oi]))
			}
		}
	}
	hubStatic = r.appendBiomeProps(hubStatic)
	r.appendDistricts(&hubStatic)
	r.plantLandscape(&hubStatic)
	r.hubStaticProps = hubStatic
	r.hubFountainProps = hubFountain
	r.hubBackdrop = hubBackdrop

	for wing, dungeonDoc := range dungeonDocs {
		r.dungeonSkyColors[wing] = skyColor
		if dungeonDoc.BackgroundColor != "" {
			if c, err := core.ParseColor(dungeonDoc.BackgroundColor); err == nil {
				r.dungeonSkyColors[wing] = c
			}
		}
		dungStatic := make([]staticProp, 0, 80)
		var dungBackdrop []sceneBackdropNode
		r.appendStaticSceneLayer(&dungStatic, &dungBackdrop, dungeonDoc, "arena", false)
		for li := range dungeonDoc.Layers {
			if dungeonDoc.Layers[li].Name == "sky_backdrop" {
				for oi := range dungeonDoc.Layers[li].Objects {
					dungBackdrop = append(dungBackdrop, r.compileBackdropNode(&dungeonDoc.Layers[li].Objects[oi]))
				}
			}
		}
		r.dungeonStaticProps[wing] = dungStatic
		r.dungeonBackdrop[wing] = dungBackdrop
	}
	return nil
}

func (r *toonRenderer) emitBackdropNodes(nodes []sceneBackdropNode, frustum viewFrustum, elapsedSec float32) {
	for i := range nodes {
		n := &nodes[i]
		px, py, pz := n.basePos.X, n.basePos.Y, n.basePos.Z
		if n.bobAmp != 0 {
			py += float32(math.Sin(float64(elapsedSec*n.bobSpeed+n.bobPhase))) * n.bobAmp
		}
		if n.driftAmp != 0 {
			px += float32(math.Sin(float64(elapsedSec*n.driftSpeed+n.driftPhase))) * n.driftAmp
		}
		if n.cullRadius > 0 && !frustum.intersectsSphere(px, py, pz, n.cullRadius) {
			continue
		}
		var parentXf math3d.Mat4
		if n.spinZSpeed != 0 {
			// Spin in the object's local plane (e.g. horizontal rune rings laid flat via rotX=pi/2).
			parentXf = math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz})
			if n.rotX != 0 {
				parentXf = parentXf.Mul(math3d.RotateX(n.rotX))
			}
			if n.rotY != 0 {
				parentXf = parentXf.Mul(math3d.RotateY(n.rotY))
			}
			parentXf = parentXf.Mul(math3d.RotateZ(n.rotZ + elapsedSec*n.spinZSpeed))
			if n.scale.X != 1 || n.scale.Y != 1 || n.scale.Z != 1 {
				parentXf = parentXf.Mul(math3d.Scale(n.scale))
			}
		} else {
			parentXf = composeNodeMat(px, py, pz, n.rotX, n.rotY, n.rotZ, n.scale)
		}
		r.emitBackdropNodeDraw(n, parentXf, py)
		for ci := range n.children {
			ch := &n.children[ci]
			if ch.hasWaterfallSeaY {
				wfH := py - ch.waterfallSeaY
				if wfH > 2 && ch.mesh != nil && ch.mat != nil {
					xf := math3d.Translate(math3d.Vec3{
						X: px + ch.basePos.X,
						Y: ch.waterfallSeaY + wfH*0.5,
						Z: pz + ch.basePos.Z,
					}).Mul(math3d.Scale(math3d.Vec3{X: ch.scale.X, Y: wfH, Z: ch.scale.Z}))
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      ch.mesh,
						Material:  ch.mat,
						Transform: xf,
						Blend:     ch.blend,
					})
				}
				continue
			}
			if ch.hasPinSeaY {
				if ch.mesh != nil && ch.mat != nil {
					xf := math3d.Translate(math3d.Vec3{
						X: px + ch.basePos.X,
						Y: ch.pinSeaY,
						Z: pz + ch.basePos.Z,
					}).Mul(math3d.Scale(ch.scale))
					r.envDraws = append(r.envDraws, toonchar.EnvDraw{
						Mesh:      ch.mesh,
						Material:  ch.mat,
						Transform: xf,
						Blend:     ch.blend,
					})
				}
				continue
			}
			chRotZ := ch.rotZ
			if ch.spinZSpeed != 0 {
				chRotZ += elapsedSec * ch.spinZSpeed
			}
			childLocal := composeNodeMat(ch.basePos.X, ch.basePos.Y, ch.basePos.Z, ch.rotX, ch.rotY, chRotZ, ch.scale)
			childWorld := parentXf.Mul(childLocal)
			r.emitBackdropNodeDraw(ch, childWorld, py+ch.basePos.Y)
		}
	}
}

func composeNodeMat(x, y, z, rx, ry, rz float32, scale math3d.Vec3) math3d.Mat4 {
	m := math3d.Translate(math3d.Vec3{X: x, Y: y, Z: z})
	if rz != 0 {
		m = m.Mul(math3d.RotateZ(rz))
	}
	if ry != 0 {
		m = m.Mul(math3d.RotateY(ry))
	}
	if rx != 0 {
		m = m.Mul(math3d.RotateX(rx))
	}
	if scale.X != 1 || scale.Y != 1 || scale.Z != 1 {
		m = m.Mul(math3d.Scale(scale))
	}
	return m
}

func (r *toonRenderer) emitBackdropNodeDraw(n *sceneBackdropNode, xf math3d.Mat4, _ float32) {
	if n.prop.valid() {
		r.envDraws = appendWorldPropDraws(r.envDraws, n.prop, xf, false)
		return
	}
	if n.prim == "stylizedTree" {
		nrm := toonchar.NormalMatrixOf(xf)
		r.envDraws = append(r.envDraws,
			toonchar.EnvDraw{
				Mesh:      r.trunkMesh,
				Material:  r.matTreeTrunk,
				Transform: xf,
				Normal:    nrm,
				HasNormal: true,
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      r.canopyMesh,
				Material:  r.matCanopyGreen,
				Transform: xf,
				Normal:    nrm,
				HasNormal: true,
				Blend:     toonchar.EnvOpaque,
			},
		)
		return
	}
	if n.mesh != nil && n.mat != nil {
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      n.mesh,
			Material:  n.mat,
			Transform: xf,
			Blend:     n.blend,
		})
	}
}

// ---- Zone asset streaming ----
//
// The login screen covers the 3D view, so the binary only embeds the models under assets/models (world props, wardrobe weapons and accessories) and the art embedded under assets/art. The rest ship as NSGo resources under resources/zones/<zone>/ and are fetched with cx.ReadAsset once the player gets near the zone that needs them, which keeps the web download that reaches the login screen small (scripts/web-size-check.sh). Background music needs no download: pkg/sfx synthesizes every zone's BGM and combat sound in Go at run time.

const (
	// zoneHero holds the hero body every player character is drawn with. The renderer requests it at setup, ahead of the other zones.
	zoneHero = "hero"
	// zoneLandscape holds the painted sheets, the dungeon floor mosaics and district relief. Buildings keep their base meshes while it downloads.
	zoneLandscape = "landscape"
	// zoneLobby holds the character-select lobby's outfits (resources/zones/lobby/).
	zoneLobby = "lobby"
	// zoneWorld holds the open world's enemies, pets, hunter beasts and summons, and the painted item, gear and skill icons (resources/zones/world/).
	zoneWorld = "world"
)

// landscapeSheetFiles are the landscape zone's files: the 3x3 ground, building and landmark material sheets, the foliage cutout sheet and the tide sanctuary mosaic.
var landscapeSheetFiles = []string{"ground.jpg", "craft.jpg", "leaf.png", "landmarks.png", "tides.jpg"}

// assetZone is one downloadable group of files. Model files are paths relative to assets/models ("pets/pet_fox.glb"), the same names readModelAsset takes; icons are icons/<art name> and landscape sheets their bare file names. The file itself lives at resources/zones/<id>/<file>.
type assetZone struct {
	id    string
	label string
	files []string
}

// heroModelFile is the hero zone's only file.
const heroModelFile = "aeloria_hero.glb"

// outfitModelKeys are the wardrobe outfits, wardrobe/outfit_<key>.glb (isKnownOutfitKey accepts exactly these).
var outfitModelKeys = []string{"royal", "tide", "starfall", "verdant", "sakura", "shino", "wayfinder"}

// petModelFiles are the battle pet, hunter beast and summon models under pets/ (pets_3d.go's load specs name them).
var petModelFiles = []string{
	"pet_fox.glb", "pet_owl.glb", "pet_cub.glb", "pet_dragon.glb", "pet_lotus.glb", "pet_wisp.glb",
	"beast_panther.glb", "summon_elemental.glb", "summon_turret.glb", "summon_totem.glb",
}

func outfitModelFile(key string) string { return "wardrobe/outfit_" + key + ".glb" }

// outfitModelPending reports whether the outfit drawn for key (unknown keys draw "royal", as outfitParts does) is still downloading.
func outfitModelPending(key string) bool {
	if !isKnownOutfitKey(key) {
		key = "royal"
	}
	return modelAssetPending(outfitModelFile(key))
}

// lazyAssetZones is the zone manifest: every file the client downloads after the login screen appears, grouped by the zone that first needs it.
func lazyAssetZones() []assetZone {
	hero := assetZone{id: zoneHero, label: "主角模型", files: []string{heroModelFile}}
	landscape := assetZone{id: zoneLandscape, label: "地形与建筑材质", files: slices.Concat(landscapeSheetFiles, dungeonFloorFiles, districtReliefFiles)}
	lobby := assetZone{id: zoneLobby, label: "角色外观"}
	for _, key := range outfitModelKeys {
		lobby.files = append(lobby.files, outfitModelFile(key))
	}
	wild := assetZone{id: zoneWorld, label: "怪物、首领、坐骑、伙伴与图标"}
	for _, et := range world.EnemyTypes {
		wild.files = append(wild.files, enemyModelFile(et.ID))
	}
	// Dungeon, raid and World Bosses only appear in the world, so their models download here instead of growing the login download.
	for _, spec := range kilnBossModels {
		wild.files = append(wild.files, spec.file)
	}
	// Mounts are only ridden in the world, so their models download here instead of growing the login download.
	for _, spec := range mountVisualSpecs {
		if spec.fileName != "" {
			wild.files = append(wild.files, "mounts/"+spec.fileName)
		}
	}
	for _, f := range petModelFiles {
		wild.files = append(wild.files, "pets/"+f)
	}
	for _, f := range iconArtFiles() {
		wild.files = append(wild.files, iconArtDir+f)
	}
	return []assetZone{hero, landscape, lobby, wild}
}

// zoneOfModelFile maps each lazy file to its zone.
var zoneOfModelFile = sync.OnceValue(func() map[string]string {
	m := make(map[string]string)
	for _, z := range lazyAssetZones() {
		for _, f := range z.files {
			m[f] = z.id
		}
	}
	return m
})

// zoneAssetURL is the asset: URL cx.ReadAsset fetches a zone file from.
func zoneAssetURL(zone, file string) string { return "asset:zones/" + zone + "/" + file }

// errZoneAssetPending means a model belongs to a zone whose download has not delivered it yet; callers draw their fallback and try again later instead of caching the miss.
var errZoneAssetPending = errors.New("zone asset not downloaded yet")

// zoneAssetStore caches downloaded zone files for the life of the process, so a zone is fetched once. It is safe for concurrent use: the wardrobe's CPU caches read it under their own locks.
type zoneAssetStore struct {
	mu    sync.Mutex
	files map[string][]byte
}

func newZoneAssetStore() *zoneAssetStore {
	return &zoneAssetStore{files: make(map[string][]byte)}
}

func (s *zoneAssetStore) put(file string, data []byte) {
	s.mu.Lock()
	s.files[file] = data
	s.mu.Unlock()
}

func (s *zoneAssetStore) get(file string) ([]byte, bool) {
	s.mu.Lock()
	data, ok := s.files[file]
	s.mu.Unlock()
	return data, ok
}

var zoneAssets = newZoneAssetStore()

// readEmbeddedModel reads a model compiled into the binary (assets/models/<file>).
func readEmbeddedModel(file string) ([]byte, error) {
	name := "assets/models/" + file
	for _, fsys := range [...]embed.FS{embeddedModelsFS, embeddedWorldFS} {
		if data, err := fsys.ReadFile(name); err == nil {
			return data, nil
		}
	}
	return nil, fs.ErrNotExist
}

// readModelAsset returns a model's bytes by its path relative to assets/models: embedded models at once, zone models once their zone has downloaded them (errZoneAssetPending before), and fs.ErrNotExist for a model the client does not ship.
func readModelAsset(file string) ([]byte, error) {
	if data, err := readEmbeddedModel(file); err == nil {
		return data, nil
	}
	return readZoneFile(file)
}

// readZoneFile returns a zone file's bytes once its zone has downloaded it: errZoneAssetPending before, and fs.ErrNotExist for a file no zone lists.
func readZoneFile(file string) ([]byte, error) {
	zone, ok := zoneOfModelFile()[file]
	if !ok {
		return nil, fmt.Errorf("zone file %s: %w", file, fs.ErrNotExist)
	}
	if data, ok := zoneAssets.get(file); ok {
		return data, nil
	}
	return nil, fmt.Errorf("zone file %s (zone %s): %w", file, zone, errZoneAssetPending)
}

// modelAssetPending reports whether file is a zone model that has not been downloaded yet.
func modelAssetPending(file string) bool {
	_, err := readModelAsset(file)
	return errors.Is(err, errZoneAssetPending)
}

// zoneLoadState is one zone's download progress.
type zoneLoadState struct {
	label      string
	started    bool
	filesDone  int
	filesTotal int
	bytes      int64 // bytes of the files downloaded so far
	err        error // the first failed file; the zone stays incomplete until retried
}

func (s zoneLoadState) complete() bool {
	return s.started && s.err == nil && s.filesDone == s.filesTotal
}

// percent is the share of the zone's files downloaded, 0..100.
func (s zoneLoadState) percent() int {
	if s.filesTotal == 0 {
		return 100
	}
	return s.filesDone * 100 / s.filesTotal
}

// zoneProgressLabel is the status line for a zone download, or "" when the zone is idle or finished.
func zoneProgressLabel(s zoneLoadState) string {
	switch {
	case !s.started || s.complete():
		return ""
	case s.err != nil:
		return fmt.Sprintf("%s下载失败：%v", s.label, s.err)
	}
	return fmt.Sprintf("正在下载%s %d/%d · %.1f MB", s.label, s.filesDone, s.filesTotal, float64(s.bytes)/(1<<20))
}

// zoneAssetLoader downloads zones into a zoneAssetStore. All methods run on the engine goroutine: UI effects, renderer frames and cx.ReadAsset callbacks.
type zoneAssetLoader struct {
	store     *zoneAssetStore
	zones     map[string]assetZone
	states    map[string]*zoneLoadState
	read      func(uri string, done func(data []byte, err error))
	wanted    []string
	inflight  map[string]bool
	listeners map[int]func()
	nextID    int
	gen       int // bumped whenever a zone completes, so renderers know to pick up new models
}

func newZoneAssetLoader(store *zoneAssetStore, zones []assetZone) *zoneAssetLoader {
	l := &zoneAssetLoader{
		store:     store,
		zones:     make(map[string]assetZone, len(zones)),
		states:    make(map[string]*zoneLoadState, len(zones)),
		inflight:  make(map[string]bool),
		listeners: make(map[int]func()),
	}
	for _, z := range zones {
		l.zones[z.id] = z
		l.states[z.id] = &zoneLoadState{label: z.label, filesTotal: len(z.files)}
		l.recount(z.id)
	}
	return l
}

// zoneLoader is the client's loader. The renderer attaches its scope's ReadAsset during setup (setupPetModels); zones requested before then start at that moment.
var zoneLoader = newZoneAssetLoader(zoneAssets, lazyAssetZones())

// attach sets how zone files are read, normally the long-lived renderer scope's cx.ReadAsset (a read's callback is dropped if the scope that asked is disposed), and starts every zone requested so far.
func (l *zoneAssetLoader) attach(read func(uri string, done func(data []byte, err error))) {
	if l.read != nil || read == nil {
		return
	}
	l.read = read
	wanted := l.wanted
	l.wanted = nil
	for _, id := range wanted {
		l.start(id)
	}
}

func (l *zoneAssetLoader) attached() bool { return l.read != nil }

// request starts downloading zone id unless it already started. A failed zone stays failed until retry.
func (l *zoneAssetLoader) request(id string) {
	st, ok := l.states[id]
	if !ok || st.started {
		return
	}
	if l.read == nil {
		if !slices.Contains(l.wanted, id) {
			l.wanted = append(l.wanted, id)
		}
		return
	}
	l.start(id)
}

// retry clears a failed zone's error and fetches the files it is still missing.
func (l *zoneAssetLoader) retry(id string) {
	st, ok := l.states[id]
	if !ok || st.err == nil {
		return
	}
	st.err = nil
	st.started = false
	l.request(id)
}

func (l *zoneAssetLoader) start(id string) {
	st := l.states[id]
	st.started = true
	for _, file := range l.zones[id].files {
		if _, ok := l.store.get(file); ok || l.inflight[file] {
			continue
		}
		l.inflight[file] = true
		l.read(zoneAssetURL(id, file), func(data []byte, err error) { l.finish(id, file, data, err) })
	}
	l.recount(id)
	if st.complete() {
		// Every file was already cached (or the reads answered synchronously).
		l.gen++
	}
	l.notify()
}

func (l *zoneAssetLoader) finish(id, file string, data []byte, err error) {
	delete(l.inflight, file)
	st := l.states[id]
	if err != nil {
		if st.err == nil {
			st.err = fmt.Errorf("%s: %w", file, err)
		}
	} else {
		l.store.put(file, data)
	}
	wasComplete := st.complete()
	l.recount(id)
	if st.complete() && !wasComplete {
		l.gen++
	}
	l.notify()
}

// recount derives a zone's progress from the store, so files cached by an earlier download count as done.
func (l *zoneAssetLoader) recount(id string) {
	st := l.states[id]
	st.filesDone, st.bytes = 0, 0
	for _, file := range l.zones[id].files {
		if data, ok := l.store.get(file); ok {
			st.filesDone++
			st.bytes += int64(len(data))
		}
	}
}

func (l *zoneAssetLoader) state(id string) zoneLoadState {
	if st, ok := l.states[id]; ok {
		return *st
	}
	return zoneLoadState{}
}

// generation changes whenever a zone finishes downloading.
func (l *zoneAssetLoader) generation() int { return l.gen }

// listen registers fn to run after every progress change and returns the id unlisten takes.
func (l *zoneAssetLoader) listen(fn func()) int {
	l.nextID++
	l.listeners[l.nextID] = fn
	return l.nextID
}

func (l *zoneAssetLoader) unlisten(id int) { delete(l.listeners, id) }

func (l *zoneAssetLoader) notify() {
	for _, id := range slices.Sorted(maps.Keys(l.listeners)) {
		l.listeners[id]()
	}
}

// worldZoneReadyToEnter reports whether the loading screen may enter the world: the hero, landscape and world zones each downloaded, or failed (a missing hero is not drawn until the banner's retry succeeds; the placeholder landscape colours, fallback monster and pet looks and drawn icons then stay), or there is no renderer to load them into.
func worldZoneReadyToEnter() bool {
	if !zoneLoader.attached() {
		return true
	}
	for _, id := range worldEntryZones {
		if st := zoneLoader.state(id); !st.complete() && st.err == nil {
			return false
		}
	}
	return true
}

// worldEntryZones are the zones the world loading screen waits for, in the order it shows their downloads: the hero, the landscape sheets, then the world's monsters, pets and icons.
var worldEntryZones = []string{zoneHero, zoneLandscape, zoneWorld}

// worldEntryZoneState is the download the world loading screen shows: the first entry zone still downloading, otherwise the world zone (finished or failed).
func worldEntryZoneState() zoneLoadState {
	for _, id := range worldEntryZones {
		if st := zoneLoader.state(id); !st.complete() && st.err == nil {
			return st
		}
	}
	return zoneLoader.state(zoneWorld)
}

// zoneLoaderTick returns a signal, owned by cx, that changes whenever the zone loader reports progress, so UI reading loader state re-renders.
func zoneLoaderTick(cx *core.Scope) *core.Signal[int] {
	tick := core.NewSignal(cx, 0)
	id := zoneLoader.listen(func() { tick.Update(func(v int) int { return v + 1 }) })
	cx.Cleanup(func() { zoneLoader.unlisten(id) })
	return tick
}

// zoneDownloadBanner requests the lobby zone as soon as the player is past the launcher (the outfits download while they log in and pick a realm) and prefetches the world zone in character select, and shows a progress pill with a retry button while a zone downloads or after one fails. The world loading screen shows its own bar (worldLoadingProgressRow).
func (a *clientApp) zoneDownloadBanner() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		tick := zoneLoaderTick(cx)
		cx.Effect(func() {
			stage := a.entryStage.Get()
			tick.Get()
			if !a.inLobby.Get() || stage == entryLauncher {
				return
			}
			zoneLoader.request(zoneLobby)
			if stage == entryLoading || (stage == entryChars && zoneLoader.state(zoneLobby).complete()) {
				zoneLoader.request(zoneWorld)
			}
		})
		bannerZone := func() (string, zoneLoadState) {
			tick.Get()
			for _, id := range []string{zoneHero, zoneLandscape, zoneLobby, zoneWorld} {
				if st := zoneLoader.state(id); zoneProgressLabel(st) != "" {
					return id, st
				}
			}
			return "", zoneLoadState{}
		}
		return core.Show{
			When: func() bool {
				id, _ := bannerZone()
				return id != "" && a.entryStage.Get() != entryLoading
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID:        "zone-download-banner",
					PointerEvents: core.PointerEventsBoxNone,
					Style: core.Style{
						Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(18),
						AlignItems: core.AlignCenter,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Padding: core.Symmetric(8, 16),
								Background: core.RGBA(0x0e1626, 0.82), CornerRadius: 14, MinWidth: core.Pt(320),
							},
							Children: []core.Node{
								core.View{
									Style: core.Style{Gap: 6, FlexGrow: 1},
									Children: []core.Node{
										core.Text{
											TestID:      "zone-download-label",
											ContentFunc: func() string { _, st := bannerZone(); return zoneProgressLabel(st) },
											Style:       core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightSemibold},
										},
										core.View{
											Style: core.Style{Height: core.Pt(4), Background: core.RGBA(0xffffff, 0.18), CornerRadius: 2, Overflow: core.Hidden},
											Children: []core.Node{
												core.View{StyleFunc: func() core.Style {
													_, st := bannerZone()
													return core.Style{Width: core.Pct(float32(st.percent())), Height: core.Pt(4), Background: aeGold}
												}},
											},
										},
									},
								},
								core.Show{
									When: func() bool { _, st := bannerZone(); return st.err != nil },
									Then: func(*core.Scope) core.Node {
										return base.Button{
											TestID:  "zone-download-retry",
											OnPress: func(core.PressEvent) { id, _ := bannerZone(); zoneLoader.retry(id) },
											Style:   core.Style{Padding: core.Symmetric(4, 10)},
											Children: []core.Node{
												core.Text{Content: "重试", Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold}},
											},
										}
									},
								},
							},
						},
					},
				}
			},
		}
	})
}

// Count both downloads together so switching the status label to the next zone cannot rewind the bar.
func worldLoadingBarPercent(zones ...zoneLoadState) int {
	var progress zoneLoadState
	for _, zone := range zones {
		progress.filesTotal += zone.filesTotal
		if zone.err != nil {
			// Failed files use the fallback assets and no longer block entry.
			progress.filesDone += zone.filesTotal
		} else {
			progress.filesDone += zone.filesDone
		}
	}
	return progress.percent()
}

func worldLoadingStageLabel(world zoneLoadState) string {
	if line := zoneProgressLabel(world); line != "" {
		if world.err != nil {
			return line + "，将使用简化模型"
		}
		return line
	}
	return "正在进入世界"
}

// The label names the current download while the bar tracks all required files.
func (a *clientApp) worldLoadingProgressRow() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		tick := zoneLoaderTick(cx)
		world := func() zoneLoadState { tick.Get(); return worldEntryZoneState() }
		return core.View{
			Style: core.Style{Gap: 8},
			Children: []core.Node{
				core.View{
					Style: core.Style{Height: core.Pt(6), Background: core.RGBA(0xffffff, 0.18), CornerRadius: 4, Overflow: core.Hidden},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								tick.Get()
								percent := worldLoadingBarPercent(zoneLoader.state(zoneHero), zoneLoader.state(zoneLandscape), zoneLoader.state(zoneWorld))
								return core.Style{Width: core.Pct(float32(percent)), Height: core.Pt(6), Background: aeGold}
							},
						},
					},
				},
				core.Text{
					TestID:      "loading-stage-label",
					ContentFunc: func() string { return worldLoadingStageLabel(world()) },
					Style:       core.Style{MinWidth: core.Pt(110), Color: aeNavyIvory, FontSize: 13, FontWeight: core.FontWeightSemibold},
				},
			},
		}
	})
}
