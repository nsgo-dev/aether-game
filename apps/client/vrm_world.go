package main

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// sceneViewMode controls the 3D camera framing & landmark showcase so every
// screen matches the exact staging of the Aeloria v3 design mockup.
type sceneViewMode uint8

const (
	sceneWorld sceneViewMode = iota
	sceneVistaLauncher
	sceneVistaLogin
	sceneVistaServers
	sceneVistaLoading
	sceneCharSelect
	sceneCharCreate
	sceneCharacter
	sceneMap
	sceneDialogue
	sceneRaid
)

type vrmGPUPart struct {
	mesh       *render3d.GPUSkinnedMesh
	tex        *render3d.GPUTexture
	defaultMat *render3d.GPUToonMaterial
	role       toonchar.VRMPartRole
	noOutline  bool
	flatFace   bool
}

type vrmLookKey struct {
	hairHex  uint32
	eyeHex   uint32
	topHex   uint32
	skirtHex uint32
	shoeHex  uint32
}

type vrmLookMats struct {
	hairMat  *render3d.GPUToonMaterial
	irisMat  *render3d.GPUToonMaterial
	topMat   *render3d.GPUToonMaterial
	skirtMat *render3d.GPUToonMaterial
	shoeMat  *render3d.GPUToonMaterial
}

type outfitEnvMatSet struct {
	cloak *toonchar.EnvMaterial
	trim  *toonchar.EnvMaterial
	gem   *toonchar.EnvMaterial
	armor *toonchar.EnvMaterial
}

// vrmWearSpec holds all resolved 3D clothing & equipment visual parameters for
// one rendered character so World, Lobby, Raid, and Character Paperdoll stay 100% synced.
type vrmWearSpec struct {
	hairHex       uint32
	eyeHex        uint32
	topHex        uint32
	skirtHex      uint32
	shoeHex       uint32
	trimHex       uint32
	cloakHex      uint32
	gemHex        uint32
	weaponKind    string
	showHelm      bool
	showShoulders bool
	showCloak     bool
	showChest     bool
}

type gearAttachmentMeshes struct {
	box      *render3d.GPUMesh
	crystal  *render3d.GPUMesh
	thinRing *render3d.GPUMesh
	sphere   *render3d.GPUMesh
	cone     *render3d.GPUMesh
}

type gearAttachmentMats struct {
	cloak  *toonchar.EnvMaterial
	trim   *toonchar.EnvMaterial
	gem    *toonchar.EnvMaterial
	armor  *toonchar.EnvMaterial
	wood   *toonchar.EnvMaterial
	ivory  *toonchar.EnvMaterial
	blade  *toonchar.EnvMaterial
	frost  *toonchar.EnvMaterial
	astral *toonchar.EnvMaterial
}

func buildWearSpec(classIdx uint8, ap protocol.Appearance, gearVis uint16, inLobby bool, lobbyPreset int) vrmWearSpec {
	ap = ap.Normalize()
	hairHex := uint32(0xf7dc8e)
	eyeHex := uint32(0xf2c14e)
	if int(ap.HairColor) < len(toonchar.HairPalettes) {
		hairHex = toonchar.HairPalettes[ap.HairColor].Hex
	}
	if int(ap.EyeColor) < len(toonchar.EyePalettes) {
		eyeHex = toonchar.EyePalettes[ap.EyeColor].Hex
	}
	outfit := outfitDefForAppearance(ap)
	if inLobby {
		gearVis = protocol.GearVisHasHelm | protocol.GearVisHasShoulders | protocol.GearVisHasCloak | protocol.GearVisHasChest
	}
	return vrmWearSpec{
		hairHex:       hairHex,
		eyeHex:        eyeHex,
		topHex:        outfit.topHex,
		skirtHex:      outfit.skirtHex,
		shoeHex:       outfit.shoeHex,
		trimHex:       outfit.trimHex,
		cloakHex:      outfit.cloakHex,
		gemHex:        outfit.gemHex,
		weaponKind:    resolveEffectiveWeapon(gearVis, ap, classIdx, inLobby, lobbyPreset),
		showHelm:      gearVis&protocol.GearVisHasHelm != 0 && ap.CosmeticFlags&protocol.CosmeticHideHelm == 0,
		showShoulders: gearVis&protocol.GearVisHasShoulders != 0 && ap.CosmeticFlags&protocol.CosmeticHideShoulders == 0,
		showCloak:     gearVis&protocol.GearVisHasCloak != 0 && ap.CosmeticFlags&protocol.CosmeticHideCloak == 0,
		showChest:     gearVis&(protocol.GearVisHasChest|protocol.GearVisHasTabard) != 0,
	}
}

func hexToRGB3(hex uint32) [3]float32 {
	return [3]float32{
		float32((hex>>16)&0xff) / 255.0,
		float32((hex>>8)&0xff) / 255.0,
		float32(hex&0xff) / 255.0,
	}
}

func (r *toonRenderer) setupAeloriaAssets(
	cx *core.Scope,
	dev *gpu.Device,
	defaults *render3d.MaterialDefaults,
	envPipe *toonchar.EnvRenderer,
	envRampTex *render3d.GPUTexture,
	animeRampTex *render3d.GPUTexture,
	uploadSRGB func(string, image.Image) (*render3d.GPUTexture, error),
	makeCharMat func(string, [3]float32, *render3d.GPUTexture, float32) (*render3d.GPUToonMaterial, error),
) error {
	makeEnv := func(label string, d toonchar.EnvMaterialDesc) (*toonchar.EnvMaterial, error) {
		if d.RampTexture == nil {
			d.RampTexture = envRampTex
		}
		if d.BaseColor[3] == 0 {
			d.BaseColor[3] = 1
		}
		return envPipe.NewMaterial(cx, dev, defaults, d, label)
	}

	var err error
	if r.matCastleWhite, err = makeEnv("ae.castle.white", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.96, 0.94, 0.89, 1}, ShadowColor: [3]float32{0.70, 0.74, 0.85}, FogStrength: 0.45,
	}); err != nil {
		return err
	}
	if r.matCastleBlue, err = makeEnv("ae.castle.blue", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.14, 0.36, 0.78, 1}, ShadowColor: [3]float32{0.09, 0.21, 0.52}, SpecStrength: 0.22, FogStrength: 0.45,
	}); err != nil {
		return err
	}
	if r.matIslandRock, err = makeEnv("ae.island.rock", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.56, 0.43, 0.38, 1}, ShadowColor: [3]float32{0.34, 0.27, 0.32}, FogStrength: 0.50,
	}); err != nil {
		return err
	}
	if r.matIslandGrass, err = makeEnv("ae.island.grass", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.38, 0.76, 0.32, 1}, ShadowColor: [3]float32{0.24, 0.52, 0.28}, RimColor: [3]float32{0.58, 0.86, 0.36}, RimPower: 3.0, FogStrength: 0.48,
	}); err != nil {
		return err
	}
	if r.matCloudWhite, err = makeEnv("ae.cloud", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1.0, 1.0, 1.0, 0.94}, ShadowColor: [3]float32{0.93, 0.96, 1.0}, Emissive: 0.72, FogStrength: 0.25,
	}); err != nil {
		return err
	}
	if r.matOceanBlue, err = makeEnv("ae.ocean", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.22, 0.56, 0.86, 1}, ShadowColor: [3]float32{0.14, 0.38, 0.68}, SpecStrength: 0.55, RimColor: [3]float32{0.58, 0.86, 1.0}, RimPower: 2.5, FogStrength: 0.60,
	}); err != nil {
		return err
	}
	if r.matPedestal, err = makeEnv("ae.pedestal", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.95, 0.91, 0.82, 1}, ShadowColor: [3]float32{0.72, 0.68, 0.62}, SpecStrength: 0.20, Emissive: 0.14, FogStrength: 0.35,
	}); err != nil {
		return err
	}
	if r.matAltarStone, err = makeEnv("ae.altar.stone", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.52, 0.58, 0.70, 1}, ShadowColor: [3]float32{0.28, 0.33, 0.46}, SpecStrength: 0.25, FogStrength: 0.40,
	}); err != nil {
		return err
	}
	if r.matAltarFloor, err = makeEnv("ae.altar.floor", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.70, 0.88, 0.98, 1}, ShadowColor: [3]float32{0.42, 0.64, 0.82}, SpecStrength: 0.38, Emissive: 0.28, FogStrength: 0.35,
	}); err != nil {
		return err
	}
	if r.matWaterfall, err = makeEnv("ae.waterfall", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.82, 0.96, 1.0, 0.78}, ShadowColor: [3]float32{0.56, 0.82, 0.96}, Emissive: 0.55, FogStrength: 0.40,
	}); err != nil {
		return err
	}

	// Load embedded VRM 1.0 anime character (VRoid sample model, VRM Public License 1.0).
	rawVRM, err := embeddedModelsFS.ReadFile("assets/models/aeloria_hero.glb")
	if err != nil {
		return nil // non-fatal fallback if asset missing
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(rawVRM)
	if err != nil {
		return fmt.Errorf("load embedded VRM hero: %w", err)
	}
	r.vrmRig = vrm.Rig
	r.vrmParts = make([]vrmGPUPart, 0, len(vrm.Parts))
	r.vrmLooks = make(map[vrmLookKey]*vrmLookMats)
	r.vrmOutfitEnv = make(map[uint64]*outfitEnvMatSet)
	for i, part := range vrm.Parts {
		gpuMesh, err := render3d.UploadSkinnedMesh(cx, dev, part.Mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("vrm.part.%d.%s", i, part.Name),
			Retained: true,
		})
		if err != nil {
			return fmt.Errorf("upload VRM part %s: %w", part.Name, err)
		}
		var tex *render3d.GPUTexture
		if part.Albedo != nil {
			if tex, err = uploadSRGB(fmt.Sprintf("vrm.tex.%d.%s", i, part.Name), part.Albedo); err != nil {
				return fmt.Errorf("upload VRM tex %s: %w", part.Name, err)
			}
		}
		outlineW := float32(0.0018)
		if part.NoOutline {
			outlineW = 0
		}
		defMat, err := makeCharMat(fmt.Sprintf("vrm.mat.%d.%s", i, part.Name), [3]float32{1, 1, 1}, tex, outlineW)
		if err != nil {
			return fmt.Errorf("create VRM mat %s: %w", part.Name, err)
		}
		r.vrmParts = append(r.vrmParts, vrmGPUPart{
			mesh:       gpuMesh,
			tex:        tex,
			defaultMat: defMat,
			role:       part.Role,
			noOutline:  part.NoOutline,
			flatFace:   part.FlatFace,
		})
	}
	return nil
}

func (r *toonRenderer) resolveVRMLook(dev *gpu.Device, hairHex, eyeHex, topHex, skirtHex, shoeHex uint32) *vrmLookMats {
	key := vrmLookKey{hairHex: hairHex, eyeHex: eyeHex, topHex: topHex, skirtHex: skirtHex, shoeHex: shoeHex}
	if cached, ok := r.vrmLooks[key]; ok {
		return cached
	}
	makeMat := func(label string, hex uint32, tex *render3d.GPUTexture, outlineW float32) *render3d.GPUToonMaterial {
		rgb := hexToRGB3(hex)
		mat := render3d.DefaultToonMaterial()
		mat.BaseColorFactor = [4]float32{rgb[0], rgb[1], rgb[2], 1}
		mat.BaseColorTexture = tex
		mat.RampTexture = r.animeRampTex
		mat.ShadowColor = [3]float32{0.76, 0.78, 0.88}
		mat.RimColor = [3]float32{0.34, 0.36, 0.42}
		mat.RimThreshold = 0.78
		mat.RimSmoothness = 0.14
		mat.SpecularColor = [3]float32{0.18, 0.18, 0.22}
		mat.SpecularThreshold = 0.88
		mat.SpecularSmoothness = 0.08
		mat.SpecularPower = 26
		mat.OutlineWidth = outlineW
		mat.OutlineColor = [4]float32{0.16, 0.19, 0.32, 1}
		mat.OutlineClipSpace = true
		gmat, err := r.charPipe.NewMaterial(r.cx, dev, r.defaults, mat, label)
		if err != nil {
			return nil
		}
		return gmat
	}

	var hairTex, irisTex, topTex, skirtTex, shoeTex *render3d.GPUTexture
	for _, p := range r.vrmParts {
		switch p.role {
		case toonchar.VRMPartHair:
			if hairTex == nil {
				hairTex = p.tex
			}
		case toonchar.VRMPartIris:
			if irisTex == nil {
				irisTex = p.tex
			}
		case toonchar.VRMPartTop:
			if topTex == nil {
				topTex = p.tex
			}
		case toonchar.VRMPartSkirt:
			if skirtTex == nil {
				skirtTex = p.tex
			}
		case toonchar.VRMPartShoes:
			if shoeTex == nil {
				shoeTex = p.tex
			}
		}
	}
	look := &vrmLookMats{
		hairMat:  makeMat(fmt.Sprintf("vrm.hair.%06x", hairHex), hairHex, hairTex, 0.0018),
		irisMat:  makeMat(fmt.Sprintf("vrm.iris.%06x", eyeHex), eyeHex, irisTex, 0),
		topMat:   makeMat(fmt.Sprintf("vrm.top.%06x", topHex), topHex, topTex, 0.0018),
		skirtMat: makeMat(fmt.Sprintf("vrm.skirt.%06x", skirtHex), skirtHex, skirtTex, 0.0018),
		shoeMat:  makeMat(fmt.Sprintf("vrm.shoe.%06x", shoeHex), shoeHex, shoeTex, 0.0016),
	}
	r.vrmLooks[key] = look
	return look
}

func (r *toonRenderer) resolveOutfitEnvMats(dev *gpu.Device, wear vrmWearSpec) *outfitEnvMatSet {
	key := (uint64(wear.cloakHex) << 32) ^ (uint64(wear.trimHex) << 16) ^ uint64(wear.gemHex) ^ uint64(wear.topHex)
	if cached, ok := r.vrmOutfitEnv[key]; ok {
		return cached
	}
	mk := func(label string, hex uint32, emissive float32) *toonchar.EnvMaterial {
		c := hexToRGB3(hex)
		m, err := r.envPipe.NewMaterial(r.cx, dev, r.defaults, toonchar.EnvMaterialDesc{
			BaseColor:    [4]float32{c[0], c[1], c[2], 1},
			ShadowColor:  [3]float32{c[0] * 0.62, c[1] * 0.62, c[2] * 0.72},
			SpecStrength: 0.35,
			RimColor:     [3]float32{0.85, 0.90, 1.0},
			RimPower:     3.2,
			Emissive:     emissive,
			FogStrength:  0.15,
		}, label)
		if err != nil {
			return r.matGoldFX
		}
		return m
	}
	set := &outfitEnvMatSet{
		cloak: mk("outfit.cloak", wear.cloakHex, 0.08),
		trim:  mk("outfit.trim", wear.trimHex, 0.25),
		gem:   mk("outfit.gem", wear.gemHex, 0.85),
		armor: mk("outfit.armor", wear.topHex, 0.12),
	}
	r.vrmOutfitEnv[key] = set
	return set
}

// appendVRMCharacterDraws emits all 13 VRM anime submeshes with full 5-part
// wardrobe dyeing plus bone-attached 3D crown, pauldrons, cloak, chest brooch,
// and class/transmog weapon held in VRMRightHand.
func (r *toonRenderer) appendVRMCharacterDraws(
	dev *gpu.Device,
	anim *peerAnimState,
	worldMat math3d.Mat4,
	st toonchar.AnimState,
	dt time.Duration,
	wear vrmWearSpec,
	shielded bool,
) bool {
	if r.vrmRig == nil || len(r.vrmParts) == 0 {
		return false
	}
	if anim.vrmAnim == nil {
		anim.vrmAnim = toonchar.NewVRMAnimator(r.vrmRig)
	}
	joints := anim.vrmAnim.Update(dt, worldMat, st)
	if err := anim.palette.Update(dev, joints); err != nil {
		return false
	}
	look := r.resolveVRMLook(dev, wear.hairHex, wear.eyeHex, wear.topHex, wear.skirtHex, wear.shoeHex)
	for _, part := range r.vrmParts {
		mat := part.defaultMat
		if shielded && part.role != toonchar.VRMPartFaceDecal && part.role != toonchar.VRMPartIris {
			mat = r.matShieldChar
		} else {
			switch part.role {
			case toonchar.VRMPartHair:
				if look.hairMat != nil {
					mat = look.hairMat
				}
			case toonchar.VRMPartIris:
				if look.irisMat != nil {
					mat = look.irisMat
				}
			case toonchar.VRMPartTop:
				if look.topMat != nil {
					mat = look.topMat
				}
			case toonchar.VRMPartSkirt:
				if look.skirtMat != nil {
					mat = look.skirtMat
				}
			case toonchar.VRMPartShoes:
				if look.shoeMat != nil {
					mat = look.shoeMat
				}
			}
		}
		r.charDraws = append(r.charDraws, toonchar.Draw{
			Mesh:        part.mesh,
			Material:    mat,
			SkinPalette: anim.palette,
			FlatFace:    part.flatFace,
		})
	}

	envSet := r.resolveOutfitEnvMats(dev, wear)
	r.envDraws = appendGearAttachmentEnvDraws(
		r.envDraws,
		anim.vrmAnim,
		st.Time,
		st.Speed,
		wear,
		gearAttachmentMeshes{
			box:      r.boxMesh,
			crystal:  r.crystalMesh,
			thinRing: r.thinRingMesh,
			sphere:   r.sphereMesh,
			cone:     r.coneMesh,
		},
		gearAttachmentMats{
			cloak:  envSet.cloak,
			trim:   envSet.trim,
			gem:    envSet.gem,
			armor:  envSet.armor,
			wood:   r.matTreeTrunk,
			ivory:  r.matCastleWhite,
			blade:  r.matAltarFloor,
			frost:  r.matCrystal,
			astral: r.matArcaneFX,
		},
	)
	return true
}

// appendGearAttachmentEnvDraws builds all bone-attached 3D equipment & costume
// pieces (crown/helm, pauldrons, flowing cloak, chest brooch, and weapons) so
// both the open-world renderer and the Character Paperdoll 3D studio render
// identical live dress-up visuals.
func appendGearAttachmentEnvDraws(
	dst []toonchar.EnvDraw,
	vrmAnim *toonchar.VRMAnimator,
	elapsedSec float32,
	speed float32,
	wear vrmWearSpec,
	m gearAttachmentMeshes,
	mat gearAttachmentMats,
) []toonchar.EnvDraw {
	// 1. Head Circlet / Starlight Tiara (attached to VRMHead)
	if wear.showHelm && m.thinRing != nil && m.cone != nil && m.crystal != nil {
		headMat := vrmAnim.JointWorld(toonchar.VRMHead)
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.thinRing,
				Material:  mat.trim,
				Transform: headMat.Mul(math3d.Translate(math3d.Vec3{Y: 0.145, Z: 0.01})).Mul(math3d.RotateX(math.Pi/2 + 0.12)).Mul(math3d.Scale(math3d.Vec3{X: 0.128, Y: 0.128, Z: 0.25})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.cone,
				Material:  mat.trim,
				Transform: headMat.Mul(math3d.Translate(math3d.Vec3{X: -0.095, Y: 0.165, Z: 0.06})).Mul(math3d.RotateZ(0.45)).Mul(math3d.RotateX(-0.22)).Mul(math3d.Scale(math3d.Vec3{X: 0.036, Y: 0.115, Z: 0.036})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.cone,
				Material:  mat.trim,
				Transform: headMat.Mul(math3d.Translate(math3d.Vec3{X: 0.095, Y: 0.165, Z: 0.06})).Mul(math3d.RotateZ(-0.45)).Mul(math3d.RotateX(-0.22)).Mul(math3d.Scale(math3d.Vec3{X: 0.036, Y: 0.115, Z: 0.036})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.gem,
				Transform: headMat.Mul(math3d.Translate(math3d.Vec3{Y: 0.175, Z: 0.125})).Mul(math3d.Scale(math3d.Vec3{X: 0.032, Y: 0.048, Z: 0.024})),
				Blend:     toonchar.EnvAdditive,
			},
		)
	}

	// 2. Sculpted Curved Shoulder Pauldrons (anchored to VRMUpperChest so they arch gracefully over the shoulders)
	if wear.showShoulders && m.box != nil {
		uChest := vrmAnim.JointWorld(toonchar.VRMUpperChest)
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.cloak,
				Transform: uChest.Mul(math3d.Translate(math3d.Vec3{X: 0.175, Y: 0.105, Z: 0.0})).Mul(math3d.RotateZ(-0.38)).Mul(math3d.Scale(math3d.Vec3{X: 0.13, Y: 0.042, Z: 0.12})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: uChest.Mul(math3d.Translate(math3d.Vec3{X: 0.185, Y: 0.126, Z: 0.0})).Mul(math3d.RotateZ(-0.38)).Mul(math3d.Scale(math3d.Vec3{X: 0.14, Y: 0.016, Z: 0.128})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.cloak,
				Transform: uChest.Mul(math3d.Translate(math3d.Vec3{X: -0.175, Y: 0.105, Z: 0.0})).Mul(math3d.RotateZ(0.38)).Mul(math3d.Scale(math3d.Vec3{X: 0.13, Y: 0.042, Z: 0.12})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: uChest.Mul(math3d.Translate(math3d.Vec3{X: -0.185, Y: 0.126, Z: 0.0})).Mul(math3d.RotateZ(0.38)).Mul(math3d.Scale(math3d.Vec3{X: 0.14, Y: 0.016, Z: 0.128})),
				Blend:     toonchar.EnvOpaque,
			},
		)
	}

	// 3. Flowing Royal Cloak with Wind/Run Sway (attached to VRMUpperChest)
	if wear.showCloak && m.box != nil {
		uChest := vrmAnim.JointWorld(toonchar.VRMUpperChest)
		sway := float32(0.14) + float32(math.Sin(float64(elapsedSec*2.4)))*0.055 + clampF32(speed*0.06, 0, 0.35)
		capeRoot := uChest.Mul(math3d.Translate(math3d.Vec3{Y: 0.09, Z: -0.115})).Mul(math3d.RotateX(sway))
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: uChest.Mul(math3d.Translate(math3d.Vec3{Y: 0.115, Z: -0.085})).Mul(math3d.Scale(math3d.Vec3{X: 0.28, Y: 0.028, Z: 0.075})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.cloak,
				Transform: capeRoot.Mul(math3d.Translate(math3d.Vec3{Y: -0.28})).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 0.58, Z: 0.025})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.cloak,
				Transform: capeRoot.Mul(math3d.Translate(math3d.Vec3{Y: -0.62, Z: -0.022})).Mul(math3d.RotateX(sway * 0.45)).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.36, Z: 0.024})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: capeRoot.Mul(math3d.Translate(math3d.Vec3{Y: -0.78, Z: -0.045})).Mul(math3d.RotateX(sway * 0.45)).Mul(math3d.Scale(math3d.Vec3{X: 0.43, Y: 0.042, Z: 0.028})),
				Blend:     toonchar.EnvOpaque,
			},
		)
	}

	// 4. Chest Emblem Brooch & Gilded Waist Sash Belt (attached to VRMChest & VRMHips)
	if wear.showChest && m.box != nil && m.crystal != nil {
		chest := vrmAnim.JointWorld(toonchar.VRMChest)
		hips := vrmAnim.JointWorld(toonchar.VRMHips)
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: chest.Mul(math3d.Translate(math3d.Vec3{Y: 0.13, Z: 0.115})).Mul(math3d.Scale(math3d.Vec3{X: 0.11, Y: 0.045, Z: 0.022})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.gem,
				Transform: chest.Mul(math3d.Translate(math3d.Vec3{Y: 0.13, Z: 0.132})).Mul(math3d.Scale(math3d.Vec3{X: 0.028, Y: 0.040, Z: 0.020})),
				Blend:     toonchar.EnvAdditive,
			},
			// Gilded waist sash wrapping cleanly around tunic hem + front gem clasp
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: hips.Mul(math3d.Translate(math3d.Vec3{Y: 0.05, Z: 0.018})).Mul(math3d.Scale(math3d.Vec3{X: 0.34, Y: 0.038, Z: 0.275})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.gem,
				Transform: hips.Mul(math3d.Translate(math3d.Vec3{Y: 0.05, Z: 0.162})).Mul(math3d.Scale(math3d.Vec3{X: 0.028, Y: 0.034, Z: 0.022})),
				Blend:     toonchar.EnvAdditive,
			},
		)
	}

	// 5. Equipped or Transmog Weapon (attached to VRMRightHand)
	if wear.weaponKind != "" {
		handMat := vrmAnim.JointWorld(toonchar.VRMRightHand)
		dst = appendVRMWeaponEnvDraws(dst, handMat, wear.weaponKind, m, mat)
	}
	return dst
}

func appendVRMWeaponEnvDraws(dst []toonchar.EnvDraw, handMat math3d.Mat4, kind string, m gearAttachmentMeshes, mat gearAttachmentMats) []toonchar.EnvDraw {
	// VRMRightUpperArm drops by +1.16 rad around +Z; rotating -0.96 rad leaves +0.20 rad outward away from head.
	baseGrip := handMat.Mul(math3d.RotateZ(-0.96)).Mul(math3d.RotateX(0.24))
	switch kind {
	case "hammer":
		grip := baseGrip
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.wood,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.28})).Mul(math3d.Scale(math3d.Vec3{X: 0.042, Y: 1.04, Z: 0.042})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.ivory,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.78})).Mul(math3d.Scale(math3d.Vec3{X: 0.30, Y: 0.18, Z: 0.16})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.78})).Mul(math3d.Scale(math3d.Vec3{X: 0.32, Y: 0.05, Z: 0.18})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.gem,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.78, Z: 0.095})).Mul(math3d.Scale(math3d.Vec3{X: 0.075, Y: 0.075, Z: 0.04})),
				Blend:     toonchar.EnvAdditive,
			},
		)
	case "staff":
		grip := baseGrip
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.34})).Mul(math3d.Scale(math3d.Vec3{X: 0.036, Y: 1.32, Z: 0.036})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.thinRing,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 1.02})).Mul(math3d.Scale(math3d.Vec3{X: 0.17, Y: 0.17, Z: 0.17})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.gem,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 1.02})).Mul(math3d.Scale(math3d.Vec3{X: 0.09, Y: 0.13, Z: 0.09})),
				Blend:     toonchar.EnvAdditive,
			},
		)
	case "astral":
		grip := baseGrip
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.04})).Mul(math3d.Scale(math3d.Vec3{X: 0.042, Y: 0.30, Z: 0.042})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.20})).Mul(math3d.Scale(math3d.Vec3{X: 0.34, Y: 0.055, Z: 0.065})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.astral,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.72})).Mul(math3d.Scale(math3d.Vec3{X: 0.14, Y: 1.02, Z: 0.042})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.22, Z: 0.055})).Mul(math3d.Scale(math3d.Vec3{X: 0.075, Y: 0.095, Z: 0.045})),
				Blend:     toonchar.EnvAdditive,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.astral,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 1.24})).Mul(math3d.Scale(math3d.Vec3{X: 0.075, Y: 0.14, Z: 0.04})),
				Blend:     toonchar.EnvAdditive,
			},
		)
	case "frost":
		grip := baseGrip
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.ivory,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.18})).Mul(math3d.Scale(math3d.Vec3{X: 0.28, Y: 0.05, Z: 0.055})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.frost,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.68})).Mul(math3d.Scale(math3d.Vec3{X: 0.12, Y: 0.96, Z: 0.038})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.crystal,
				Material:  mat.frost,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 1.18})).Mul(math3d.Scale(math3d.Vec3{X: 0.075, Y: 0.14, Z: 0.038})),
				Blend:     toonchar.EnvAdditive,
			},
		)
	case "bow":
		grip := baseGrip
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.thinRing,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.22, Z: 0.12})).Mul(math3d.RotateY(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.68, Z: 0.12})),
				Blend:     toonchar.EnvOpaque,
			},
		)
	case "dagger":
		grip := baseGrip
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.10})).Mul(math3d.Scale(math3d.Vec3{X: 0.16, Y: 0.035, Z: 0.04})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.astral,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.44})).Mul(math3d.Scale(math3d.Vec3{X: 0.065, Y: 0.62, Z: 0.025})),
				Blend:     toonchar.EnvOpaque,
			},
		)
	default:
		grip := baseGrip
		dst = append(dst,
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.trim,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.16})).Mul(math3d.Scale(math3d.Vec3{X: 0.26, Y: 0.045, Z: 0.055})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      m.box,
				Material:  mat.blade,
				Transform: grip.Mul(math3d.Translate(math3d.Vec3{Y: 0.66})).Mul(math3d.Scale(math3d.Vec3{X: 0.10, Y: 0.94, Z: 0.032})),
				Blend:     toonchar.EnvOpaque,
			},
		)
	}
	return dst
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func vrmWeaponForClass(classIdx uint8, presetIdx int) string {
	// Map 8 mockup classes when chosen, otherwise 3 core protocol classes.
	if presetIdx >= 0 && presetIdx < len(aeloriaClasses) {
		return aeloriaClasses[presetIdx].weapon
	}
	switch classIdx % 3 {
	case 0:
		return "hammer"
	case 1:
		return "staff"
	default:
		return "staff"
	}
}

func vrmColorsFromAppearance(classIdx uint8, ap protocol.Appearance, presetIdx int) (hairHex, eyeHex, skirtHex uint32) {
	// Default palette from mockup (golden hair, golden eyes, cobalt skirt for Paladin Starlan).
	hairHex = 0xf7dc8e
	eyeHex = 0xf2c14e
	skirtHex = 0x3b4a8a
	if int(ap.HairColor) < len(toonchar.HairPalettes) {
		hairHex = toonchar.HairPalettes[ap.HairColor].Hex
	}
	if int(ap.EyeColor) < len(toonchar.EyePalettes) {
		eyeHex = toonchar.EyePalettes[ap.EyeColor].Hex
	}
	if presetIdx >= 0 && presetIdx < len(aeloriaClasses) {
		skirtHex = aeloriaClasses[presetIdx].accentHex
	} else if int(ap.OutfitColor) < len(toonchar.OutfitPalettes) {
		skirtHex = toonchar.OutfitPalettes[ap.OutfitColor].Hex
	} else {
		switch classIdx % 3 {
		case 0:
			skirtHex = 0x3b4a8a
		case 1:
			skirtHex = 0x2f7ab8
		default:
			skirtHex = 0x62449c
		}
	}
	return hairHex, eyeHex, skirtHex
}

// drawAeloriaSkyWorld renders the iconic floating islands, blue-roofed white
// Sky Citadel castle, cascading waterfall, sparkling azure ocean, fluffy
// cumulus clouds, Sunken Temple rune platform, and character showcase pedestal
// matching /Users/e-hu/Downloads/艾洛利亚 v3 完整版.html.
func (r *toonRenderer) drawAeloriaSkyWorld(elapsedSec float32, zone uint8, mode sceneViewMode) {
	if r.matCastleWhite == nil {
		return
	}

	// 1. Sparkling azure sea surrounding the floating archipelago.
	seaY := float32(-3.2)
	if zone == protocol.ZoneDungeon {
		seaY = -4.0
	}
	r.envDraws = append(r.envDraws, toonchar.EnvDraw{
		Mesh:      r.discMesh,
		Material:  r.matOceanBlue,
		Transform: math3d.Translate(math3d.Vec3{Y: seaY}).Mul(math3d.Scale(math3d.Vec3{X: 460, Y: 1, Z: 460})),
		Normal:    math3d.Mat4Identity(),
		HasNormal: true,
		Blend:     toonchar.EnvOpaque,
	})

	// 2. Heroic Floating Fairytale Castle Island (Sky Citadel 天穹城) with waterfall.
	drawFloatingIsland := func(cx, cy, cz, rad, depth float32, withCastle, withWaterfall bool) {
		bob := float32(math.Sin(float64(elapsedSec*0.45+cx*0.13))) * 0.45
		y := cy + bob
		// Inverted rock cone body (coneMesh base at Y=0, radius 0.55, tip at Y=+1 -> RotateX(Pi) puts base flush at Y=y!).
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.coneMesh,
			Material:  r.matIslandRock,
			Transform: math3d.Translate(math3d.Vec3{X: cx, Y: y, Z: cz}).Mul(math3d.RotateX(math.Pi)).Mul(math3d.Scale(math3d.Vec3{X: rad * 1.82, Y: depth, Z: rad * 1.82})),
			Blend:     toonchar.EnvOpaque,
		})
		// Lush bright green top meadow cap sitting flush on top of the rock cone.
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.discMesh,
			Material:  r.matIslandGrass,
			Transform: math3d.Translate(math3d.Vec3{X: cx, Y: y + 0.08, Z: cz}).Mul(math3d.Scale(math3d.Vec3{X: rad * 1.04, Y: 1.0, Z: rad * 1.04})),
			Blend:     toonchar.EnvOpaque,
		})
		// Fluffy green trees perched on the floating island.
		treeCount := 3
		if withCastle {
			treeCount = 5
		}
		for ti := range treeCount {
			ang := float64(ti)*(2*math.Pi/float64(treeCount)) + 0.4
			tr := rad * 0.64
			tx := cx + float32(math.Cos(ang))*tr
			tz := cz + float32(math.Sin(ang))*tr
			tsc := float32(0.52)
			if withCastle {
				tsc = 0.78
			}
			r.envDraws = append(r.envDraws,
				toonchar.EnvDraw{
					Mesh:      r.trunkMesh,
					Material:  r.matTreeTrunk,
					Transform: math3d.Translate(math3d.Vec3{X: tx, Y: y + 0.1, Z: tz}).Mul(math3d.Scale(math3d.Vec3{X: tsc, Y: tsc, Z: tsc})),
					Blend:     toonchar.EnvOpaque,
				},
				toonchar.EnvDraw{
					Mesh:      r.canopyMesh,
					Material:  r.matCanopyGreen,
					Transform: math3d.Translate(math3d.Vec3{X: tx, Y: y + 0.1, Z: tz}).Mul(math3d.Scale(math3d.Vec3{X: tsc, Y: tsc, Z: tsc})),
					Blend:     toonchar.EnvOpaque,
				},
			)
		}
		if withCastle {
			// Fairytale white spires + bright cobalt-blue conical roofs + gold bands!
			spires := [][4]float32{
				{0, 0, 2.8, 12.5},    // central keep
				{-4.0, 2.2, 1.9, 8.8},
				{4.0, 2.0, 1.9, 9.2},
				{-2.8, -3.2, 1.7, 7.8},
				{3.2, -3.0, 1.8, 8.4},
			}
			for _, sp := range spires {
				sx, sz, sr, sh := cx+sp[0], cz+sp[1], sp[2], sp[3]
				// sculptedColumnMesh spans Y=0..4.34; coneMesh base sits at Y=0, radius 0.55, tip at Y=1.
				r.envDraws = append(r.envDraws,
					toonchar.EnvDraw{
						Mesh:      r.columnMesh,
						Material:  r.matCastleWhite,
						Transform: math3d.Translate(math3d.Vec3{X: sx, Y: y + 0.05, Z: sz}).Mul(math3d.Scale(math3d.Vec3{X: sr, Y: sh / 4.34, Z: sr})),
						Blend:     toonchar.EnvOpaque,
					},
					toonchar.EnvDraw{
						Mesh:      r.discMesh,
						Material:  r.matGoldFX,
						Transform: math3d.Translate(math3d.Vec3{X: sx, Y: y + sh + 0.06, Z: sz}).Mul(math3d.Scale(math3d.Vec3{X: sr * 0.85, Y: 1.0, Z: sr * 0.85})),
						Blend:     toonchar.EnvOpaque,
					},
					toonchar.EnvDraw{
						Mesh:      r.coneMesh,
						Material:  r.matCastleBlue,
						Transform: math3d.Translate(math3d.Vec3{X: sx, Y: y + sh + 0.02, Z: sz}).Mul(math3d.Scale(math3d.Vec3{X: sr * 1.65, Y: sr * 2.4, Z: sr * 1.65})),
						Blend:     toonchar.EnvOpaque,
					},
				)
			}
		}
		if withWaterfall {
			wfH := y - seaY
			if wfH > 2 {
				r.envDraws = append(r.envDraws,
					toonchar.EnvDraw{
						Mesh:      r.boxMesh,
						Material:  r.matWaterfall,
						Transform: math3d.Translate(math3d.Vec3{X: cx + rad*0.72, Y: seaY + wfH*0.5, Z: cz + rad*0.28}).Mul(math3d.Scale(math3d.Vec3{X: 1.5, Y: wfH, Z: 0.9})),
						Blend:     toonchar.EnvAlpha,
					},
					toonchar.EnvDraw{
						Mesh:      r.discMesh,
						Material:  r.matCloudWhite,
						Transform: math3d.Translate(math3d.Vec3{X: cx + rad*0.72, Y: seaY + 0.25, Z: cz + rad*0.28}).Mul(math3d.Scale(math3d.Vec3{X: 3.4, Y: 1, Z: 3.4})),
						Blend:     toonchar.EnvAlpha,
					},
				)
			}
		}
	}

	// Main Sky Citadel floating island directly framed in the sky vista!
	drawFloatingIsland(-14, 21, -48, 12.5, 22, true, true)
	// Satellite floating islands (Windrise, Silverleaf, Amber Highlands, Thunder Gorge, Starfall).
	drawFloatingIsland(26, 26, -64, 6.2, 12, false, false)
	drawFloatingIsland(42, 16, -42, 4.8, 9.5, false, false)
	drawFloatingIsland(-44, 18, -36, 5.5, 10.5, false, true)
	drawFloatingIsland(4, 34, -92, 7.5, 14, false, false)
	drawFloatingIsland(-58, 28, -80, 6.5, 12.5, false, false)

	// 3. Sunken Temple glowing rune altar floating off the east coast (visible in vista & map).
	if zone == protocol.ZoneHub {
		ax, ay, az := float32(20), float32(4.2), float32(-30)
		r.envDraws = append(r.envDraws,
			toonchar.EnvDraw{
				Mesh:      r.discMesh,
				Material:  r.matAltarFloor,
				Transform: math3d.Translate(math3d.Vec3{X: ax, Y: ay, Z: az}).Mul(math3d.Scale(math3d.Vec3{X: 10.5, Y: 1.4, Z: 10.5})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matCrystal,
				Transform: math3d.Translate(math3d.Vec3{X: ax, Y: ay + 0.16, Z: az}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 8.8, Y: 8.8, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			},
		)
		for pi := range 8 {
			ang := float64(pi) * (2 * math.Pi / 8.0)
			px := ax + float32(math.Cos(ang))*9.2
			pz := az + float32(math.Sin(ang))*9.2
			ph := float32(4.5 + float64(pi%3)*1.8)
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.columnMesh,
				Material:  r.matAltarStone,
				Transform: math3d.Translate(math3d.Vec3{X: px, Y: ay, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: ph / 5.0, Z: 0.75})),
				Blend:     toonchar.EnvOpaque,
			})
		}
	}

	// 4. Stylized fluffy white cumulus clouds ringing the horizon.
	clouds := [][4]float32{
		{-38, 12, -72, 9.5}, {-28, 14, -76, 12.0}, {-18, 11, -74, 8.5},
		{14, 15, -78, 11.5}, {25, 17, -80, 14.0}, {36, 13, -74, 9.8},
		{58, 14, -52, 11.0}, {-62, 13, -54, 10.5}, {0, 12, -108, 15.0},
	}
	for _, cl := range clouds {
		drift := float32(math.Sin(float64(elapsedSec*0.08+cl[0]*0.05))) * 1.8
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.sphereMesh,
			Material:  r.matCloudWhite,
			Transform: math3d.Translate(math3d.Vec3{X: cl[0] + drift, Y: cl[1], Z: cl[2]}).Mul(math3d.Scale(math3d.Vec3{X: cl[3] * 1.45, Y: cl[3] * 0.78, Z: cl[3] * 0.92})),
			Blend:     toonchar.EnvAlpha,
		})
	}

	// 5. Glowing cream-gold rune showcase pedestal under the hero in Character Select / Create / Character screen.
	if mode == sceneCharSelect || mode == sceneCharCreate || mode == sceneCharacter {
		r.envDraws = append(r.envDraws,
			toonchar.EnvDraw{
				Mesh:      r.discMesh,
				Material:  r.matPedestal,
				Transform: math3d.Translate(math3d.Vec3{Y: 0.035}).Mul(math3d.Scale(math3d.Vec3{X: 1.55, Y: 1, Z: 1.55})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{Y: 0.06}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: 1.56, Y: 1.56, Z: 1})),
				Blend:     toonchar.EnvOpaque,
			},
			toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matArcaneFX,
				Transform: math3d.Translate(math3d.Vec3{Y: 0.075}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 0.35)).Mul(math3d.Scale(math3d.Vec3{X: 1.18, Y: 1.18, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			},
		)
	}
}

// drawAeloriaSunkenTempleArena replaces the dull stone arena with the glowing
// cyan hexagram rune altar + 8 obelisks + Giant Tide Siren Boss (艾瑟琳) from 08_combat.png.
func (r *toonRenderer) drawAeloriaSunkenTempleArena(dev *gpu.Device, snap protocol.Snapshot, elapsedSec float32, dt time.Duration, bossFlash bool) {
	arenaR := float32(15.5)
	// Radiant icy-blue rune altar platform.
	r.envDraws = append(r.envDraws,
		toonchar.EnvDraw{
			Mesh:      r.discMesh,
			Material:  r.matAltarFloor,
			Transform: math3d.Translate(math3d.Vec3{Y: 0.01}).Mul(math3d.Scale(math3d.Vec3{X: arenaR, Y: 1.2, Z: arenaR})),
			Normal:    math3d.Mat4Identity(),
			HasNormal: true,
			Blend:     toonchar.EnvOpaque,
		},
		toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  r.matCrystal,
			Transform: math3d.Translate(math3d.Vec3{Y: 0.05}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.Scale(math3d.Vec3{X: arenaR * 0.94, Y: arenaR * 0.94, Z: 1})),
			Blend:     toonchar.EnvAdditive,
		},
		toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  r.matCrystal,
			Transform: math3d.Translate(math3d.Vec3{Y: 0.06}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(elapsedSec * 0.15)).Mul(math3d.Scale(math3d.Vec3{X: arenaR * 0.58, Y: arenaR * 0.58, Z: 1})),
			Blend:     toonchar.EnvAdditive,
		},
	)
	// 8 tapered stone obelisks ringing the altar edge (offset by +0.5 step so camera sightline at Z+ is unobstructed!).
	for i := range 8 {
		ang := (float64(i) + 0.5) * (2 * math.Pi / 8.0)
		px := float32(math.Cos(ang)) * (arenaR - 0.9)
		pz := float32(math.Sin(ang)) * (arenaR - 0.9)
		ph := float32(4.4 + float64(i%3)*1.6)
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.columnMesh,
			Material:  r.matAltarStone,
			Transform: math3d.Translate(math3d.Vec3{X: px, Y: 0, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 0.82, Y: ph / 4.34, Z: 0.82})),
			Blend:     toonchar.EnvOpaque,
		})
	}

	// Giant VRM Tide Siren Boss (潮汐女妖 · 艾瑟琳) hovering dramatically over the rune altar!
	if snap.Boss.HP > 0 && r.vrmRig != nil {
		if animSt, err := r.getPeerAnim(dev, netplay.PeerID(999999)); err == nil {
			bob := float32(math.Sin(float64(elapsedSec*1.8))) * 0.22
			bossMat := math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: snap.Boss.Y + 0.25 + bob, Z: snap.Boss.Z}).
				Mul(math3d.RotateY(snap.Boss.Yaw)).
				Mul(math3d.Scale(math3d.Vec3{X: 3.4, Y: 3.4, Z: 3.4}))
			r.appendVRMCharacterDraws(
				dev, animSt, bossMat,
				toonchar.AnimState{Casting: snap.Boss.CastName != "", Time: elapsedSec},
				dt,
				vrmWearSpec{
					hairHex: 0x2c8c84, eyeHex: 0x7de6f5,
					topHex: 0x1a567a, skirtHex: 0x163f5e, shoeHex: 0x12324d,
					trimHex: 0x7de6f5, cloakHex: 0x1f6b99, gemHex: 0x7ef2ff,
					weaponKind: "staff",
					showHelm: true, showShoulders: true, showCloak: true, showChest: true,
				},
				bossFlash || snap.Boss.Flags&protocol.BossFlagShielded != 0,
			)
			// Delicate luminous cyan rune ring beneath the Boss (keeps Boss face/body 100% unobstructed).
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  r.matCrystal,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 0.09, Z: snap.Boss.Z}).Mul(math3d.RotateX(math.Pi / 2)).Mul(math3d.RotateZ(-elapsedSec * 0.5)).Mul(math3d.Scale(math3d.Vec3{X: 3.2, Y: 3.2, Z: 1})),
				Blend:     toonchar.EnvAdditive,
			})
		}
	}
}
