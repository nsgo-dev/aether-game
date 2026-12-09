package main

import (
	"fmt"
	"image"
	"math"
	"sync"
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
	sceneMap
	sceneDialogue
	sceneRaid
)

type vrmGPUPart struct {
	mesh       *render3d.GPUSkinnedMesh
	tex        *render3d.GPUTexture
	tintTex    *render3d.GPUTexture
	defaultMat *render3d.GPUToonMaterial
	role       toonchar.VRMPartRole
	noOutline  bool
	flatFace   bool
}

type vrmLookKey struct {
	hairHex uint32
	eyeHex  uint32
}

type vrmLookMats struct {
	partMats []*render3d.GPUToonMaterial
}

type vrmWardrobeGPUPart struct {
	mesh *render3d.GPUSkinnedMesh
	tex  *render3d.GPUTexture
	slot toonchar.WardrobeSlot
	tint toonchar.WardrobeTintRole
}

type vrmWeaponGPUPart struct {
	mesh *render3d.GPUSkinnedMesh
	mat  *render3d.GPUToonMaterial
}

type vrmWardrobeGPUMeshes struct {
	cx        *core.Scope
	dev       *gpu.Device
	charPipe  *toonchar.Renderer
	defaults  *render3d.MaterialDefaults
	rampTex   *render3d.GPUTexture
	cpu       *vrmWardrobeCPUData
	outlineW  float32
	mipmaps   bool
	maxTexDim int
	prefix    string

	outfits     map[string][]vrmWardrobeGPUPart
	accessories []vrmWardrobeGPUPart
	weapons     map[string][]vrmWeaponGPUPart
}

type vrmWardrobeMatSet struct {
	outfitMats    []*render3d.GPUToonMaterial
	accessoryMats []*render3d.GPUToonMaterial
}

type vrmWardrobeCPUData struct {
	outfits     map[string][]toonchar.KilnWardrobePart
	accessories []toonchar.KilnWardrobePart
	weapons     map[string][]toonchar.KilnWeaponPart
}

var (
	sharedWardrobeCPUOnce sync.Once
	sharedWardrobeCPU     *vrmWardrobeCPUData
)

func cachedVRMWardrobeCPU(base *toonchar.VRMAvatar) *vrmWardrobeCPUData {
	sharedWardrobeCPUOnce.Do(func() {
		d := &vrmWardrobeCPUData{
			outfits: make(map[string][]toonchar.KilnWardrobePart, 4),
			weapons: make(map[string][]toonchar.KilnWeaponPart, 7),
		}
		for _, key := range []string{"royal", "tide", "starfall", "verdant"} {
			raw, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/outfit_" + key + ".glb")
			if err != nil {
				continue
			}
			if parts, err := toonchar.LoadKilnOutfitGLB(raw, base); err == nil && len(parts) > 0 {
				d.outfits[key] = parts
			}
		}
		if rawAcc, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/hero_accessories.glb"); err == nil {
			if parts, err := toonchar.LoadKilnWardrobeGLB(rawAcc, base); err == nil {
				d.accessories = parts
			}
		}
		for _, kind := range []string{"sword", "astral", "frost", "staff", "hammer", "bow", "dagger"} {
			wRaw, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/weapon_" + kind + ".glb")
			if err != nil {
				continue
			}
			if parts, err := toonchar.LoadKilnWeaponGLB(wRaw, base, kind); err == nil && len(parts) > 0 {
				d.weapons[kind] = parts
			}
		}
		if len(d.outfits) > 0 || len(d.accessories) > 0 || len(d.weapons) > 0 {
			sharedWardrobeCPU = d
		}
	})
	return sharedWardrobeCPU
}

// vrmWearSpec holds all resolved 3D clothing & equipment visual parameters for
// one rendered character so World, Lobby, Raid, and Character Paperdoll stay 100% synced.
type vrmWearSpec struct {
	outfitModel   string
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

func (w vrmWearSpec) paletteKey() uint64 {
	var mh uint64 = 1469598103934665603
	for i := range len(w.outfitModel) {
		mh ^= uint64(w.outfitModel[i])
		mh *= 1099511628211
	}
	return mh ^ (uint64(w.topHex) << 40) ^ (uint64(w.skirtHex) << 24) ^ (uint64(w.cloakHex) << 12) ^ uint64(w.trimHex) ^ uint64(w.shoeHex) ^ uint64(w.gemHex)
}

func (w vrmWearSpec) tintHex(role toonchar.WardrobeTintRole) uint32 {
	switch role {
	case toonchar.TintNone:
		return 0xffffff
	case toonchar.TintSkirt:
		return w.skirtHex
	case toonchar.TintShoe:
		return w.shoeHex
	case toonchar.TintCloak:
		return w.cloakHex
	case toonchar.TintTrim:
		return w.trimHex
	case toonchar.TintGem:
		return w.gemHex
	default:
		return w.topHex
	}
}

func uploadVRMWardrobeGPUMeshes(
	cx *core.Scope,
	dev *gpu.Device,
	charPipe *toonchar.Renderer,
	defaults *render3d.MaterialDefaults,
	rampTex *render3d.GPUTexture,
	base *toonchar.VRMAvatar,
	outlineW float32,
	prefix string,
) *vrmWardrobeGPUMeshes {
	return newVRMWardrobeGPUMeshes(cx, dev, charPipe, defaults, rampTex, base, outlineW, true, 0, prefix)
}

// newVRMWardrobeGPUMeshes prepares lazy on-demand GPU upload for all 4 outfits and
// 7 weapons so opening Character Window (C) uploads ONLY the currently worn outfit &
// weapon instead of blocking the main thread on 20+ unused high-res mipmapped textures.
func newVRMWardrobeGPUMeshes(
	cx *core.Scope,
	dev *gpu.Device,
	charPipe *toonchar.Renderer,
	defaults *render3d.MaterialDefaults,
	rampTex *render3d.GPUTexture,
	base *toonchar.VRMAvatar,
	outlineW float32,
	mipmaps bool,
	maxTexDim int,
	prefix string,
) *vrmWardrobeGPUMeshes {
	cpu := cachedVRMWardrobeCPU(base)
	if cpu == nil {
		return nil
	}
	wm := &vrmWardrobeGPUMeshes{
		cx:          cx,
		dev:         dev,
		charPipe:    charPipe,
		defaults:    defaults,
		rampTex:     rampTex,
		cpu:         cpu,
		outlineW:    outlineW,
		mipmaps:     mipmaps,
		maxTexDim:   maxTexDim,
		prefix:      prefix,
		outfits:     make(map[string][]vrmWardrobeGPUPart, len(cpu.outfits)),
		accessories: make([]vrmWardrobeGPUPart, 0, len(cpu.accessories)),
		weapons:     make(map[string][]vrmWeaponGPUPart, len(cpu.weapons)),
	}
	// Accessories are tiny untextured meshes (~472 tris total, 0 images) — upload immediately.
	wm.accessories = wm.uploadParts("acc", cpu.accessories)
	return wm
}

func (wm *vrmWardrobeGPUMeshes) uploadParts(tag string, src []toonchar.KilnWardrobePart) []vrmWardrobeGPUPart {
	dst := make([]vrmWardrobeGPUPart, 0, len(src))
	for i, p := range src {
		gm, err := render3d.UploadSkinnedMesh(wm.cx, wm.dev, p.Mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("%s.%s.%d.%s", wm.prefix, tag, i, p.Name),
			Retained: true,
		})
		if err != nil {
			continue
		}
		var gtex *render3d.GPUTexture
		if p.Albedo != nil {
			img := image.Image(p.Albedo)
			if wm.maxTexDim > 0 {
				img = cachedDownscaledRGBA(p.Albedo, wm.maxTexDim)
			}
			gtex, _ = render3d.UploadTexture(wm.cx, wm.dev, img, render3d.TextureUpload{
				Label:    fmt.Sprintf("%s.%s.tex.%d.%s", wm.prefix, tag, i, p.Name),
				SRGB:     true,
				Mipmaps:  wm.mipmaps,
				Retained: true,
			})
		}
		dst = append(dst, vrmWardrobeGPUPart{
			mesh: gm,
			tex:  gtex,
			slot: p.Slot,
			tint: p.Tint,
		})
	}
	return dst
}

func (wm *vrmWardrobeGPUMeshes) outfitPartsFor(modelKey string) []vrmWardrobeGPUPart {
	if wm == nil || wm.cpu == nil {
		return nil
	}
	if _, ok := wm.cpu.outfits[modelKey]; !ok {
		modelKey = "royal"
	}
	if p, ok := wm.outfits[modelKey]; ok {
		return p
	}
	src := wm.cpu.outfits[modelKey]
	if len(src) == 0 {
		return nil
	}
	uploaded := wm.uploadParts("outfit."+modelKey, src)
	wm.outfits[modelKey] = uploaded
	return uploaded
}

func (wm *vrmWardrobeGPUMeshes) weaponPartsFor(kind string) []vrmWeaponGPUPart {
	if wm == nil || wm.cpu == nil || kind == "" {
		return nil
	}
	if p, ok := wm.weapons[kind]; ok {
		return p
	}
	src := wm.cpu.weapons[kind]
	if len(src) == 0 {
		return nil
	}
	gpuList := make([]vrmWeaponGPUPart, 0, len(src))
	for i, wp := range src {
		gm, err := render3d.UploadSkinnedMesh(wm.cx, wm.dev, wp.Mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("%s.weap.%s.%d", wm.prefix, kind, i),
			Retained: true,
		})
		if err != nil {
			continue
		}
		var wtex *render3d.GPUTexture
		if wp.Albedo != nil {
			img := image.Image(wp.Albedo)
			if wm.maxTexDim > 0 {
				img = cachedDownscaledRGBA(wp.Albedo, wm.maxTexDim)
			}
			wtex, _ = render3d.UploadTexture(wm.cx, wm.dev, img, render3d.TextureUpload{
				Label:    fmt.Sprintf("%s.weap.tex.%s.%d", wm.prefix, kind, i),
				SRGB:     true,
				Mipmaps:  wm.mipmaps,
				Retained: true,
			})
		}
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{wp.BaseColor[0], wp.BaseColor[1], wp.BaseColor[2], 1}
		m.BaseColorTexture = wtex
		m.RampTexture = wm.rampTex
		m.ShadowColor = [3]float32{0.72, 0.76, 0.86}
		m.RimColor = [3]float32{0.44, 0.54, 0.72}
		m.RimThreshold = 0.72
		m.RimSmoothness = 0.14
		m.SpecularColor = [3]float32{0.34, 0.36, 0.42}
		m.SpecularThreshold = 0.82
		m.SpecularSmoothness = 0.08
		m.SpecularPower = 44
		m.OutlineWidth = wm.outlineW * 0.75
		m.OutlineColor = [4]float32{0.18, 0.20, 0.30, 1}
		m.OutlineClipSpace = wm.outlineW > 0
		gmat, err := wm.charPipe.NewMaterial(wm.cx, wm.dev, wm.defaults, m, fmt.Sprintf("%s.weap.mat.%s.%d", wm.prefix, kind, i))
		if err != nil {
			continue
		}
		gpuList = append(gpuList, vrmWeaponGPUPart{mesh: gm, mat: gmat})
	}
	wm.weapons[kind] = gpuList
	return gpuList
}

func resolveVRMWardrobeMats(
	cx *core.Scope,
	dev *gpu.Device,
	charPipe *toonchar.Renderer,
	defaults *render3d.MaterialDefaults,
	rampTex *render3d.GPUTexture,
	meshes *vrmWardrobeGPUMeshes,
	cache map[uint64]*vrmWardrobeMatSet,
	wear vrmWearSpec,
	outlineW float32,
	prefix string,
) *vrmWardrobeMatSet {
	key := wear.paletteKey()
	if set, ok := cache[key]; ok {
		return set
	}
	buildMat := func(label string, part vrmWardrobeGPUPart) *render3d.GPUToonMaterial {
		rgb := hexToRGB3(wear.tintHex(part.tint))
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{rgb[0], rgb[1], rgb[2], 1}
		m.BaseColorTexture = part.tex
		m.RampTexture = rampTex
		// Pure matte Genshin/MToon cel-shading on cloth & skin (ZERO plastic specular glare!)
		m.ShadowColor = [3]float32{0.84, 0.85, 0.92}
		m.RimColor = [3]float32{0.18, 0.22, 0.30}
		m.RimThreshold = 0.82
		m.RimSmoothness = 0.14
		m.SpecularColor = [3]float32{0, 0, 0}
		if part.tint == toonchar.TintTrim || part.tint == toonchar.TintGem {
			// Crisp metallic gold & gem highlight ONLY on jewelry/crowns/celestial halo
			m.ShadowColor = [3]float32{0.76, 0.78, 0.86}
			m.RimColor = [3]float32{0.42, 0.48, 0.62}
			m.RimThreshold = 0.72
			m.SpecularColor = [3]float32{0.42, 0.40, 0.34}
			m.SpecularThreshold = 0.78
			m.SpecularSmoothness = 0.08
			m.SpecularPower = 48
		}
		m.OutlineWidth = outlineW
		m.OutlineColor = [4]float32{0.18, 0.20, 0.32, 1}
		m.OutlineClipSpace = outlineW > 0
		gm, err := charPipe.NewMaterial(cx, dev, defaults, m, label)
		if err != nil {
			return nil
		}
		return gm
	}

	outfitParts := meshes.outfitPartsFor(wear.outfitModel)
	outfitMats := make([]*render3d.GPUToonMaterial, len(outfitParts))
	for i, part := range outfitParts {
		outfitMats[i] = buildMat(fmt.Sprintf("%s.outfit.%x.%d", prefix, key&0xffff, i), part)
	}
	accMats := make([]*render3d.GPUToonMaterial, len(meshes.accessories))
	for i, part := range meshes.accessories {
		accMats[i] = buildMat(fmt.Sprintf("%s.acc.%x.%d", prefix, key&0xffff, i), part)
	}
	set := &vrmWardrobeMatSet{outfitMats: outfitMats, accessoryMats: accMats}
	cache[key] = set
	return set
}

func appendVRMWardrobeDraws(
	dst []toonchar.Draw,
	meshes *vrmWardrobeGPUMeshes,
	mats *vrmWardrobeMatSet,
	skinPal *render3d.GPUSkinPalette,
	wear vrmWearSpec,
	shielded bool,
	shieldMat *render3d.GPUToonMaterial,
) []toonchar.Draw {
	if meshes == nil || mats == nil || skinPal == nil {
		return dst
	}
	pick := func(m *render3d.GPUToonMaterial) *render3d.GPUToonMaterial {
		if shielded && shieldMat != nil {
			return shieldMat
		}
		return m
	}
	for i, p := range meshes.outfitPartsFor(wear.outfitModel) {
		if p.mesh == nil || i >= len(mats.outfitMats) || mats.outfitMats[i] == nil {
			continue
		}
		dst = append(dst, toonchar.Draw{
			Mesh:        p.mesh,
			Material:    pick(mats.outfitMats[i]),
			SkinPalette: skinPal,
		})
	}
	for i, p := range meshes.accessories {
		switch p.slot {
		case toonchar.SlotHelm:
			if !wear.showHelm {
				continue
			}
		case toonchar.SlotShoulders:
			if !wear.showShoulders {
				continue
			}
		case toonchar.SlotCloak:
			if !wear.showCloak {
				continue
			}
		case toonchar.SlotChest:
			if !wear.showChest {
				continue
			}
		}
		if p.mesh == nil || i >= len(mats.accessoryMats) || mats.accessoryMats[i] == nil {
			continue
		}
		dst = append(dst, toonchar.Draw{
			Mesh:        p.mesh,
			Material:    pick(mats.accessoryMats[i]),
			SkinPalette: skinPal,
		})
	}
	if wear.weaponKind != "" {
		for _, wp := range meshes.weaponPartsFor(wear.weaponKind) {
			if wp.mesh == nil || wp.mat == nil {
				continue
			}
			dst = append(dst, toonchar.Draw{
				Mesh:        wp.mesh,
				Material:    pick(wp.mat),
				SkinPalette: skinPal,
			})
		}
	}
	return dst
}

func buildWearSpec(classIdx uint8, ap protocol.Appearance, gearVis uint16, inLobby bool, lobbyPreset int) vrmWearSpec {
	ap = ap.Normalize()
	// Default (0) preserves Victoria Rubin's untouched studio blonde-rose hair + emerald bow & sapphire jewel eyes.
	hairHex := uint32(0xffffff)
	eyeHex := uint32(0xffffff)
	if ap.HairColor > 0 && int(ap.HairColor) < len(toonchar.HairPalettes) {
		hairHex = toonchar.HairPalettes[ap.HairColor].Hex
	}
	if ap.EyeColor > 0 && int(ap.EyeColor) < len(toonchar.EyePalettes) {
		eyeHex = toonchar.EyePalettes[ap.EyeColor].Hex
	}
	outfit, _ := resolveEffectiveOutfit(gearVis, ap, inLobby)
	if inLobby {
		gearVis = protocol.GearVisHasHelm | protocol.GearVisHasShoulders | protocol.GearVisHasCloak | protocol.GearVisHasChest
	}
	return vrmWearSpec{
		outfitModel:   outfit.modelKey,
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

	// Share the single cached CPU VRM avatar across World and Character Paperdoll
	// so opening Character Window (C) never re-parses the 3.6 MB GLB & 16 PNGs.
	vrm, err := cachedVRMAvatarCPU()
	if err != nil || vrm == nil {
		return nil // non-fatal fallback if asset missing
	}
	r.vrmRig = vrm.Rig
	r.vrmParts = make([]vrmGPUPart, 0, len(vrm.Parts))
	r.vrmLooks = make(map[vrmLookKey]*vrmLookMats)
	r.vrmWardrobe = uploadVRMWardrobeGPUMeshes(cx, dev, r.charPipe, defaults, animeRampTex, vrm, 0.0014, "world.wardrobe")
	r.vrmWardrobeMats = make(map[uint64]*vrmWardrobeMatSet)
	hasWardrobeOutfits := r.vrmWardrobe != nil && r.vrmWardrobe.cpu != nil && len(r.vrmWardrobe.cpu.outfits) > 0
	for i, part := range vrm.Parts {
		if hasWardrobeOutfits && (part.Role == toonchar.VRMPartSkin || part.Role == toonchar.VRMPartTop || part.Role == toonchar.VRMPartSkirt || part.Role == toonchar.VRMPartShoes) {
			continue
		}
		gpuMesh, err := render3d.UploadSkinnedMesh(cx, dev, part.Mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("vrm.part.%d.%s", i, part.Name),
			Retained: true,
		})
		if err != nil {
			return fmt.Errorf("upload VRM part %s: %w", part.Name, err)
		}
		var tex, tintTex *render3d.GPUTexture
		if part.Albedo != nil {
			if tex, err = uploadSRGB(fmt.Sprintf("vrm.tex.%d.%s", i, part.Name), part.Albedo); err != nil {
				return fmt.Errorf("upload VRM tex %s: %w", part.Name, err)
			}
		}
		if part.TintAlbedo != nil {
			tintTex, _ = uploadSRGB(fmt.Sprintf("vrm.tint.%d.%s", i, part.Name), part.TintAlbedo)
		}
		outlineW := float32(0.0014)
		// Skip duplicate inverted-hull outline pass on dense hair strands & face decals
		// (cuts ~110k skinned triangles/frame in the Hub while keeping crisp clean hair!).
		if part.NoOutline || part.Role == toonchar.VRMPartHair {
			outlineW = 0
		}
		vm := render3d.DefaultToonMaterial()
		vm.BaseColorFactor = [4]float32{1, 1, 1, 1}
		vm.BaseColorTexture = tex
		vm.RampTexture = animeRampTex
		vm.ShadowColor = [3]float32{0.84, 0.85, 0.92}
		vm.RimColor = [3]float32{0.18, 0.22, 0.30}
		vm.RimThreshold = 0.80
		vm.RimSmoothness = 0.14
		vm.SpecularColor = [3]float32{0, 0, 0}
		if part.FlatFace {
			vm.ShadowColor = [3]float32{0.93, 0.88, 0.90}
			vm.RimColor = [3]float32{0.10, 0.12, 0.16}
		}
		vm.OutlineWidth = outlineW
		vm.OutlineColor = [4]float32{0.18, 0.20, 0.32, 1}
		vm.OutlineClipSpace = outlineW > 0
		defMat, err := r.charPipe.NewMaterial(cx, dev, defaults, vm, fmt.Sprintf("vrm.mat.%d.%s", i, part.Name))
		if err != nil {
			return fmt.Errorf("create VRM mat %s: %w", part.Name, err)
		}
		r.vrmParts = append(r.vrmParts, vrmGPUPart{
			mesh:       gpuMesh,
			tex:        tex,
			tintTex:    tintTex,
			defaultMat: defMat,
			role:       part.Role,
			noOutline:  part.NoOutline,
			flatFace:   part.FlatFace,
		})
	}
	return nil
}

func (r *toonRenderer) resolveVRMLook(dev *gpu.Device, hairHex, eyeHex uint32) *vrmLookMats {
	key := vrmLookKey{hairHex: hairHex, eyeHex: eyeHex}
	if cached, ok := r.vrmLooks[key]; ok {
		return cached
	}
	makeMat := func(label string, hex uint32, tex *render3d.GPUTexture, outlineW float32) *render3d.GPUToonMaterial {
		rgb := hexToRGB3(hex)
		mat := render3d.DefaultToonMaterial()
		mat.BaseColorFactor = [4]float32{rgb[0], rgb[1], rgb[2], 1}
		mat.BaseColorTexture = tex
		mat.RampTexture = r.animeRampTex
		mat.ShadowColor = [3]float32{0.84, 0.85, 0.92}
		mat.RimColor = [3]float32{0.20, 0.24, 0.32}
		mat.RimThreshold = 0.80
		mat.RimSmoothness = 0.14
		mat.SpecularColor = [3]float32{0, 0, 0}
		mat.OutlineWidth = outlineW
		mat.OutlineColor = [4]float32{0.16, 0.19, 0.32, 1}
		mat.OutlineClipSpace = outlineW > 0
		gmat, err := r.charPipe.NewMaterial(r.cx, dev, r.defaults, mat, label)
		if err != nil {
			return nil
		}
		return gmat
	}
	partMats := make([]*render3d.GPUToonMaterial, len(r.vrmParts))
	for i, p := range r.vrmParts {
		switch p.role {
		case toonchar.VRMPartHair:
			if hairHex != 0xffffff {
				t := p.tintTex
				if t == nil {
					t = p.tex
				}
				partMats[i] = makeMat(fmt.Sprintf("vrm.hair.%d.%06x", i, hairHex), hairHex, t, 0)
			}
		case toonchar.VRMPartIris:
			if eyeHex != 0xffffff {
				t := p.tintTex
				if t == nil {
					t = p.tex
				}
				partMats[i] = makeMat(fmt.Sprintf("vrm.iris.%d.%06x", i, eyeHex), eyeHex, t, 0)
			}
		}
	}
	look := &vrmLookMats{partMats: partMats}
	r.vrmLooks[key] = look
	return look
}

// appendVRMCharacterDraws emits the VRM anime face/hair/skin submeshes paired with
// smooth cel-shaded fantasy RPG dress, boots, tiara, pauldrons, cloak, sash, and
// sculpted weapons all rendered through the unified charPipe anime cel-shader.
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
	look := r.resolveVRMLook(dev, wear.hairHex, wear.eyeHex)
	replaceModernClothes := r.vrmWardrobe != nil && len(r.vrmWardrobe.outfitPartsFor(wear.outfitModel)) > 0
	for i, part := range r.vrmParts {
		if replaceModernClothes && (part.role == toonchar.VRMPartSkin || part.role == toonchar.VRMPartTop || part.role == toonchar.VRMPartSkirt || part.role == toonchar.VRMPartShoes) {
			continue
		}
		mat := part.defaultMat
		if shielded && part.role != toonchar.VRMPartFaceDecal && part.role != toonchar.VRMPartIris {
			mat = r.matShieldChar
		} else if i < len(look.partMats) && look.partMats[i] != nil {
			mat = look.partMats[i]
		}
		r.charDraws = append(r.charDraws, toonchar.Draw{
			Mesh:        part.mesh,
			Material:    mat,
			SkinPalette: anim.palette,
			FlatFace:    part.flatFace,
			HairHalo:    part.role == toonchar.VRMPartHair,
		})
	}

	if r.vrmWardrobe != nil {
		wMats := resolveVRMWardrobeMats(r.cx, dev, r.charPipe, r.defaults, r.animeRampTex, r.vrmWardrobe, r.vrmWardrobeMats, wear, 0.0014, "world.wardrobe")
		r.charDraws = appendVRMWardrobeDraws(r.charDraws, r.vrmWardrobe, wMats, anim.palette, wear, shielded, r.matShieldChar)
	}
	return true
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
func (r *toonRenderer) drawAeloriaSkyWorld(elapsedSec float32, zone uint8, mode sceneViewMode, frustum viewFrustum) {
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
		cullRad := rad*1.8 + depth*0.6 + 6.0
		if withCastle {
			cullRad += 10.0
		}
		if !frustum.intersectsSphere(cx, y, cz, cullRad) {
			return
		}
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
		// Lightweight stylized trees perched on distant floating islands (55-100m away in the sky)
		// to avoid rendering ~190k close-up alpha-tested leaf triangles on distant sky props every frame.
		treeCount := 3
		if withCastle {
			treeCount = 4
		}
		for ti := range treeCount {
			ang := float64(ti)*(2*math.Pi/float64(treeCount)) + 0.4
			tr := rad * 0.68
			tx := cx + float32(math.Cos(ang))*tr
			tz := cz + float32(math.Sin(ang))*tr
			tsc := float32(0.55)
			if withCastle {
				tsc = 0.72
			}
			xf := math3d.Translate(math3d.Vec3{X: tx, Y: y + 0.08, Z: tz}).Mul(math3d.Scale(math3d.Vec3{X: tsc, Y: tsc, Z: tsc}))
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
		}
		if withCastle {
			if r.propCastle.valid() {
				castleXf := math3d.Translate(math3d.Vec3{X: cx, Y: y + 0.06, Z: cz}).
					Mul(math3d.RotateY(0.32)).
					Mul(math3d.Scale(math3d.Vec3{X: 1.15, Y: 1.15, Z: 1.15}))
				r.envDraws = appendWorldPropDraws(r.envDraws, r.propCastle, castleXf, false)
			} else {
				// Fallback geometric spires when world_castle.glb is unavailable.
				spires := [][4]float32{
					{0, 0, 2.8, 12.5},
					{-4.0, 2.2, 1.9, 8.8},
					{4.0, 2.0, 1.9, 9.2},
					{-2.8, -3.2, 1.7, 7.8},
					{3.2, -3.0, 1.8, 8.4},
				}
				for _, sp := range spires {
					sx, sz, sr, sh := cx+sp[0], cz+sp[1], sp[2], sp[3]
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

	// Main Sky Citadel floating island cleanly framed above the plaza horizon!
	drawFloatingIsland(-18, 28, -56, 12.0, 14.5, true, true)
	// Satellite floating islands (Windrise, Silverleaf, Amber Highlands, Thunder Gorge, Starfall).
	drawFloatingIsland(26, 26, -64, 6.2, 12, false, false)
	drawFloatingIsland(42, 16, -42, 4.8, 9.5, false, false)
	drawFloatingIsland(-44, 18, -36, 5.5, 10.5, false, true)
	drawFloatingIsland(4, 34, -92, 7.5, 14, false, false)
	drawFloatingIsland(-58, 28, -80, 6.5, 12.5, false, false)

	// 3. Sunken Temple glowing rune altar floating off the east coast.
	if zone == protocol.ZoneHub && frustum.intersectsSphere(20, 6.5, -30, 15.0) {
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
			if r.propPillar.valid() {
				yaw := float32(math.Atan2(float64(ax-px), float64(az-pz)))
				xf := math3d.Translate(math3d.Vec3{X: px, Y: ay, Z: pz}).Mul(math3d.RotateY(yaw)).Mul(math3d.Scale(math3d.Vec3{X: 0.95, Y: ph / 4.6, Z: 0.95}))
				r.envDraws = appendWorldPropDraws(r.envDraws, r.propPillar, xf, false)
			} else {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.columnMesh,
					Material:  r.matAltarStone,
					Transform: math3d.Translate(math3d.Vec3{X: px, Y: ay, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: ph / 5.0, Z: 0.75})),
					Blend:     toonchar.EnvOpaque,
				})
			}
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
		if !frustum.intersectsSphere(cl[0]+drift, cl[1], cl[2], cl[3]*1.6) {
			continue
		}
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.sphereMesh,
			Material:  r.matCloudWhite,
			Transform: math3d.Translate(math3d.Vec3{X: cl[0] + drift, Y: cl[1], Z: cl[2]}).Mul(math3d.Scale(math3d.Vec3{X: cl[3] * 1.45, Y: cl[3] * 0.78, Z: cl[3] * 0.92})),
			Blend:     toonchar.EnvAlpha,
		})
	}

	// 5. Glowing cream-gold rune showcase pedestal under the hero in Character Select / Create.
	if mode == sceneCharSelect || mode == sceneCharCreate {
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
