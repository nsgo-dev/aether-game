package main

import (
	"errors"
	"fmt"
	"image"
	"log"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// enemyModelStyle is how one enemy type's Kiln model (assets/models/enemies/<type>.glb, sculpted from assets_src/enemies/<type>.sculpt.yaml) is drawn: its toon colors, uniform scale and idle motion. base colors only a model without a baked colour texture; shadow and rim apply to both.
type enemyModelStyle struct {
	base   [4]float32
	shadow [3]float32
	rim    [3]float32
	scale  float32
	motion enemyMotion
}

// enemyMotion is an enemy model's idle animation.
type enemyMotion uint8

const (
	enemyStill  enemyMotion = iota // stands on the ground and turns with its AI yaw
	enemyBounce                    // slimes: squash-and-stretch hop
	enemyHover                     // casters: float above the ground and bob
)

// enemyModelStyles has one entry per world.EnemyTypes id (TestEveryEnemyTypeHasAnEmbeddedModel).
var enemyModelStyles = map[string]enemyModelStyle{
	"gale-slime":     {base: [4]float32{0.50, 0.85, 0.66, 1}, shadow: [3]float32{0.24, 0.52, 0.42}, rim: [3]float32{0.86, 1.0, 0.90}, scale: 1.35, motion: enemyBounce},
	"ruin-scout":     {base: [4]float32{0.73, 0.66, 0.54, 1}, shadow: [3]float32{0.42, 0.37, 0.32}, rim: [3]float32{1.0, 0.92, 0.74}, scale: 0.95},
	"void-adept":     {base: [4]float32{0.42, 0.31, 0.65, 1}, shadow: [3]float32{0.20, 0.13, 0.38}, rim: [3]float32{0.80, 0.62, 1.0}, scale: 0.95, motion: enemyHover},
	"storm-colossus": {base: [4]float32{0.56, 0.61, 0.69, 1}, shadow: [3]float32{0.30, 0.33, 0.42}, rim: [3]float32{0.72, 0.86, 1.0}, scale: 1.1},
	"rime-slime":     {base: [4]float32{0.62, 0.86, 0.96, 1}, shadow: [3]float32{0.32, 0.54, 0.72}, rim: [3]float32{0.92, 1.0, 1.0}, scale: 1.35, motion: enemyBounce},
	"rime-oracle":    {base: [4]float32{0.72, 0.89, 0.97, 1}, shadow: [3]float32{0.40, 0.58, 0.74}, rim: [3]float32{0.90, 0.98, 1.0}, scale: 0.95, motion: enemyHover},
	"frost-sentinel": {base: [4]float32{0.55, 0.77, 0.87, 1}, shadow: [3]float32{0.28, 0.44, 0.58}, rim: [3]float32{0.82, 0.96, 1.0}, scale: 1.0},
	"frost-wyrmling": {base: [4]float32{0.50, 0.71, 0.91, 1}, shadow: [3]float32{0.24, 0.38, 0.62}, rim: [3]float32{0.86, 0.96, 1.0}, scale: 1.05},
	"magma-slime":    {base: [4]float32{0.91, 0.39, 0.17, 1}, shadow: [3]float32{0.46, 0.14, 0.10}, rim: [3]float32{1.0, 0.78, 0.40}, scale: 1.35, motion: enemyBounce},
	"ember-adept":    {base: [4]float32{0.85, 0.31, 0.17, 1}, shadow: [3]float32{0.44, 0.12, 0.12}, rim: [3]float32{1.0, 0.74, 0.42}, scale: 0.95, motion: enemyHover},
	"canyon-sentry":  {base: [4]float32{0.79, 0.44, 0.25, 1}, shadow: [3]float32{0.44, 0.22, 0.16}, rim: [3]float32{1.0, 0.80, 0.58}, scale: 1.0},
	"sand-scorpion":  {base: [4]float32{0.77, 0.34, 0.18, 1}, shadow: [3]float32{0.40, 0.16, 0.12}, rim: [3]float32{1.0, 0.72, 0.50}, scale: 1.1},
	"mesa-golem":     {base: [4]float32{0.84, 0.54, 0.32, 1}, shadow: [3]float32{0.48, 0.28, 0.18}, rim: [3]float32{1.0, 0.84, 0.62}, scale: 1.1},
	"marsh-slime":    {base: [4]float32{0.37, 0.68, 0.48, 1}, shadow: [3]float32{0.18, 0.38, 0.30}, rim: [3]float32{0.80, 1.0, 0.78}, scale: 1.35, motion: enemyBounce},
	"reed-stalker":   {base: [4]float32{0.44, 0.60, 0.29, 1}, shadow: [3]float32{0.22, 0.32, 0.16}, rim: [3]float32{0.86, 1.0, 0.66}, scale: 1.05},
	"temple-priest":  {base: [4]float32{0.25, 0.61, 0.56, 1}, shadow: [3]float32{0.12, 0.32, 0.34}, rim: [3]float32{0.72, 1.0, 0.92}, scale: 0.95, motion: enemyHover},
	"tide-caller":    {base: [4]float32{0.31, 0.56, 0.82, 1}, shadow: [3]float32{0.14, 0.28, 0.52}, rim: [3]float32{0.74, 0.92, 1.0}, scale: 0.95, motion: enemyHover},
	"tide-warden":    {base: [4]float32{0.18, 0.49, 0.53, 1}, shadow: [3]float32{0.08, 0.26, 0.32}, rim: [3]float32{0.62, 0.96, 0.96}, scale: 1.1},
}

// enemyModelFile is the model of enemy type id, relative to assets/models; it downloads with the world zone (resources/zones/world/enemies/).
func enemyModelFile(id string) string { return "enemies/" + id + ".glb" }

// enemyModelGPU is one uploaded enemy model with its material.
type enemyModelGPU struct {
	mesh  *render3d.GPUMesh
	mat   *toonchar.EnvMaterial
	style enemyModelStyle
}

// enemyDrawnKind replaces an add's Kind in the renderer's add switch once its enemy model was drawn, so the Kind fallbacks are skipped.
const enemyDrawnKind uint8 = 0xFF

// enemyModelUploads are the GPU upload callbacks the enemy model loader needs: a mesh, an sRGB colour texture and an environment material.
type enemyModelUploads struct {
	mesh    func(string, render3d.Mesh) (*render3d.GPUMesh, error)
	texture func(string, image.Image) (*render3d.GPUTexture, error)
	env     func(string, toonchar.EnvMaterialDesc) (*toonchar.EnvMaterial, error)
}

// initEnemyModels uploads every enemy type's Kiln model and material. A model that fails to load is logged and left out: monsters of that type keep the procedural look of their Kind. Enemy models download with the world zone, so at renderer setup they are usually still pending; syncZoneModels uploads them once the zone arrives.
func (r *toonRenderer) initEnemyModels(up enemyModelUploads) error {
	r.enemyModels = make(map[string]*enemyModelGPU, len(world.EnemyTypes))
	return r.loadEnemyModels(up)
}

// loadEnemyModels uploads the enemy models not uploaded yet. Pending zone downloads are skipped silently and picked up by a later call. A model with a baked colour texture (a sculpt with materials compiled with -color-texture) is drawn with that texture under a white base colour; a model without one is drawn in its style's base colour.
func (r *toonRenderer) loadEnemyModels(up enemyModelUploads) error {
	for _, et := range world.EnemyTypes {
		if r.enemyModels[et.ID] != nil {
			continue
		}
		style, ok := enemyModelStyles[et.ID]
		if !ok {
			log.Printf("aether: enemy type %s has no model style (using the fallback model)", et.ID)
			continue
		}
		file := enemyModelFile(et.ID)
		doc, err := embeddedGLB(file)
		if errors.Is(err, errZoneAssetPending) {
			continue
		}
		var m render3d.Mesh
		if err == nil {
			m, err = modelMesh(file, doc)
		}
		if err != nil {
			log.Printf("aether: enemy model %s: %v (using the fallback model)", et.ID, err)
			continue
		}
		gm, err := up.mesh("aether.enemy."+et.ID, m)
		if err != nil {
			return fmt.Errorf("upload enemy model %s: %w", et.ID, err)
		}
		desc := toonchar.EnvMaterialDesc{
			BaseColor: style.base, ShadowColor: style.shadow, SpecStrength: 0.45, RimColor: style.rim, RimPower: 2.4, FogStrength: 0.6,
		}
		img, err := enemyModelTexture(doc)
		if err != nil {
			return fmt.Errorf("enemy model %s: %w", et.ID, err)
		}
		if img != nil {
			tex, err := up.texture("aether.enemy."+et.ID+".color", img)
			if err != nil {
				return fmt.Errorf("upload enemy texture %s: %w", et.ID, err)
			}
			desc.BaseColor, desc.BaseTexture = [4]float32{1, 1, 1, 1}, tex
		}
		mat, err := up.env("env.enemy."+et.ID, desc)
		if err != nil {
			return fmt.Errorf("enemy material %s: %w", et.ID, err)
		}
		r.enemyModels[et.ID] = &enemyModelGPU{mesh: gm, mat: mat, style: style}
	}
	return nil
}

// enemyModelTexture returns the baked colour texture of an enemy model: the base colour texture shared by every primitive. It returns nil for a model without one, and an error for a model whose primitives use different textures, which the single enemy material cannot draw.
func enemyModelTexture(doc *gltf.Document) (image.Image, error) {
	source := -1
	for _, mesh := range doc.Meshes {
		for _, prim := range mesh.Primitives {
			src := -1
			if prim.Material >= 0 && prim.Material < len(doc.Materials) {
				if bt := doc.Materials[prim.Material].BaseColorTexture; bt != nil && bt.TextureIndex >= 0 && bt.TextureIndex < len(doc.Textures) {
					src = doc.Textures[bt.TextureIndex].Source
				}
			}
			if source == -1 {
				source = src
			} else if src != source {
				return nil, errors.New("primitives use different colour textures")
			}
		}
	}
	if source < 0 {
		return nil, nil
	}
	img, err := doc.DecodeImage(source)
	if err != nil {
		return nil, fmt.Errorf("decode colour texture: %w", err)
	}
	return img, nil
}

// enemyTypeForAdd returns the enemy type of an open-world monster in the snapshot (its camp name names it), or false for dungeon adds, World Bosses and unknown names.
func enemyTypeForAdd(zone uint8, add protocol.AddSnapshot) (world.EnemyType, bool) {
	if zone != protocol.ZoneHub || add.Kind == 0 || add.Kind == enemyDrawnKind || strings.HasPrefix(add.Name, "【世界首领】") {
		return world.EnemyType{}, false
	}
	return world.EnemyTypeOfName(add.Name)
}

// drawEnemyModel queues add's enemy model posed by its monster clip (pose, from monsterFamilyForAdd's family: slimes hop, casters float, brutes stomp, beasts pounce) and returns true, or returns false when add has no loaded enemy model.
func (r *toonRenderer) drawEnemyModel(zone uint8, add protocol.AddSnapshot, elapsedSec float32, elemMat *toonchar.EnvMaterial, pose math3d.Mat4) bool {
	et, ok := enemyTypeForAdd(zone, add)
	if !ok {
		return false
	}
	em := r.enemyModels[et.ID]
	if em == nil || em.mesh == nil || em.mat == nil {
		return false
	}
	s := em.style.scale
	y := add.Y
	if em.style.motion == enemyHover {
		y += 0.4
	}
	r.envDraws = append(r.envDraws,
		toonchar.EnvDraw{
			Mesh:      em.mesh,
			Material:  em.mat,
			Transform: trsYMat4(add.X, add.Y, add.Z, add.Yaw, s, s, s).Mul(pose),
			Blend:     toonchar.EnvOpaque,
		},
		toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  elemMat,
			Transform: groundRingMat4(add.X, add.Y+0.10, add.Z, 0.95*s, elapsedSec*1.6),
			Blend:     toonchar.EnvAdditive,
		},
	)
	if em.style.motion == enemyHover {
		// A faint element glow under floating casters marks where they stand.
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.sphereMesh,
			Material:  elemMat,
			Transform: math3d.Translate(math3d.Vec3{X: add.X, Y: y + 0.15, Z: add.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.22, Y: 0.08, Z: 0.22})),
			Blend:     toonchar.EnvAdditive,
		})
	}
	return true
}
