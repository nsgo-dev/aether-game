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
	mesh    *render3d.GPUSkinnedMesh
	tex     *render3d.GPUTexture
	slot    toonchar.WardrobeSlot
	tint    toonchar.WardrobeTintRole
	variant string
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
	offhands    map[string][]vrmWeaponGPUPart
}

type vrmWardrobeMatSet struct {
	outfitMats    []*render3d.GPUToonMaterial
	accessoryMats []*render3d.GPUToonMaterial
}

type vrmWardrobeCPUData struct {
	outfits     map[string][]toonchar.KilnWardrobePart
	accessories []toonchar.KilnWardrobePart
	weapons     map[string][]toonchar.KilnWeaponPart
	offhands    map[string][]toonchar.KilnWeaponPart
}

var (
	sharedWardrobeCPUOnce sync.Once
	sharedWardrobeCPU     *vrmWardrobeCPUData
)

func cachedVRMWardrobeCPU(base *toonchar.VRMAvatar) *vrmWardrobeCPUData {
	sharedWardrobeCPUOnce.Do(func() {
		d := &vrmWardrobeCPUData{
			outfits:  make(map[string][]toonchar.KilnWardrobePart, 6),
			weapons:  make(map[string][]toonchar.KilnWeaponPart, 10),
			offhands: make(map[string][]toonchar.KilnWeaponPart, 7),
		}
		for _, key := range []string{"royal", "tide", "starfall", "verdant", "sakura", "shino"} {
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
		for _, kind := range []string{"sword", "astral", "frost", "staff", "hammer", "bow", "dagger", "wand", "axe1h", "handbow"} {
			wRaw, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/weapon_" + kind + ".glb")
			if err != nil {
				continue
			}
			if parts, err := toonchar.LoadKilnWeaponGLB(wRaw, base, kind); err == nil && len(parts) > 0 {
				d.weapons[kind] = parts
			}
		}
		for _, kind := range []string{"round", "badge", "grimoire", "spikes", "square", "codex", "barbarian"} {
			oRaw, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/offhand_" + kind + ".glb")
			if err != nil {
				continue
			}
			if parts, err := toonchar.LoadKilnOffhandGLB(oRaw, base, kind); err == nil && len(parts) > 0 {
				d.offhands[kind] = parts
			}
		}
		if len(d.outfits) > 0 || len(d.accessories) > 0 || len(d.weapons) > 0 || len(d.offhands) > 0 {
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
	offhandKind   string
	headStyle     string // "hairpin", "wings", "headband", "bigbow", or "catears"
	cloakStyle    string // "halo", "backwings", or "backbow"
	showHelm      bool
	showNeck      bool
	showShoulders bool
	showCloak     bool
	showChest     bool
	showTabard    bool
	showWrists    bool
	showHands     bool
	showWaist     bool
	showLegs      bool
	showFeet      bool

	// Optional per-slot custom 3D colors driven by individual equipped items (0 = outfit default).
	helmHex         uint32
	helmTrimHex     uint32
	helmGemHex      uint32
	neckTrimHex     uint32
	neckGemHex      uint32
	shoulderHex     uint32
	shoulderTrimHex uint32
	shoulderGemHex  uint32
	cloakTrimHex    uint32
	cloakGemHex     uint32
	tabardTrimHex   uint32
	tabardGemHex    uint32
	bracerHex       uint32
	bracerTrimHex   uint32
	bracerGemHex    uint32
	gauntletHex     uint32
	gauntletTrimHex uint32
	beltHex         uint32
	beltTrimHex     uint32
	beltGemHex      uint32
	greaveHex       uint32
	greaveTrimHex   uint32
	bootWingHex     uint32
}

func (w vrmWearSpec) paletteKey() uint64 {
	var h uint64 = 1469598103934665603
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	for i := range len(w.outfitModel) {
		mix(uint64(w.outfitModel[i]))
	}
	for _, c := range [...]uint32{
		w.topHex, w.skirtHex, w.shoeHex, w.trimHex, w.cloakHex, w.gemHex,
		w.helmHex, w.helmTrimHex, w.helmGemHex,
		w.neckTrimHex, w.neckGemHex,
		w.shoulderHex, w.shoulderTrimHex, w.shoulderGemHex,
		w.cloakTrimHex, w.cloakGemHex,
		w.tabardTrimHex, w.tabardGemHex,
		w.bracerHex, w.bracerTrimHex, w.bracerGemHex,
		w.gauntletHex, w.gauntletTrimHex,
		w.beltHex, w.beltTrimHex, w.beltGemHex,
		w.greaveHex, w.greaveTrimHex,
		w.bootWingHex,
	} {
		mix(uint64(c))
	}
	return h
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

func pickHex(override, fallback uint32) uint32 {
	if override != 0 {
		return override
	}
	return fallback
}

func (w vrmWearSpec) tintHexFor(slot toonchar.WardrobeSlot, role toonchar.WardrobeTintRole) uint32 {
	switch slot {
	case toonchar.SlotHelm:
		switch role {
		case toonchar.TintGem:
			return pickHex(w.helmGemHex, w.gemHex)
		case toonchar.TintTrim:
			return pickHex(w.helmTrimHex, w.trimHex)
		default:
			return pickHex(w.helmHex, 0xffe2ee)
		}
	case toonchar.SlotNeck:
		if role == toonchar.TintGem {
			return pickHex(w.neckGemHex, w.gemHex)
		}
		return pickHex(w.neckTrimHex, w.trimHex)
	case toonchar.SlotShoulders:
		switch role {
		case toonchar.TintTrim:
			return pickHex(w.shoulderTrimHex, w.trimHex)
		case toonchar.TintGem:
			return pickHex(w.shoulderGemHex, w.gemHex)
		default:
			return pickHex(w.shoulderHex, w.cloakHex)
		}
	case toonchar.SlotCloak:
		if role == toonchar.TintGem {
			return pickHex(w.cloakGemHex, w.gemHex)
		}
		if role == toonchar.TintTrim {
			return pickHex(w.cloakTrimHex, w.trimHex)
		}
		return w.cloakHex
	case toonchar.SlotTabard:
		if role == toonchar.TintGem {
			return pickHex(w.tabardGemHex, w.gemHex)
		}
		return pickHex(w.tabardTrimHex, w.trimHex)
	case toonchar.SlotWrists:
		switch role {
		case toonchar.TintTrim:
			return pickHex(w.bracerTrimHex, w.trimHex)
		case toonchar.TintGem:
			return pickHex(w.bracerGemHex, w.gemHex)
		default:
			return pickHex(w.bracerHex, w.trimHex)
		}
	case toonchar.SlotHands:
		if role == toonchar.TintTrim {
			return pickHex(w.gauntletTrimHex, w.trimHex)
		}
		return pickHex(w.gauntletHex, w.cloakHex)
	case toonchar.SlotWaist:
		switch role {
		case toonchar.TintTrim:
			return pickHex(w.beltTrimHex, w.trimHex)
		case toonchar.TintGem:
			return pickHex(w.beltGemHex, w.gemHex)
		default:
			return pickHex(w.beltHex, w.skirtHex)
		}
	case toonchar.SlotLegs:
		if role == toonchar.TintTrim {
			return pickHex(w.greaveTrimHex, w.trimHex)
		}
		return pickHex(w.greaveHex, w.cloakHex)
	case toonchar.SlotFeet:
		return pickHex(w.bootWingHex, w.trimHex)
	default:
		return w.tintHex(role)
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
		offhands:    make(map[string][]vrmWeaponGPUPart, len(cpu.offhands)),
	}
	// Accessories are tiny untextured meshes (~1.8k tris total, 0 images) — upload immediately.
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
			mesh:    gm,
			tex:     gtex,
			slot:    p.Slot,
			tint:    p.Tint,
			variant: p.Variant,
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

func (wm *vrmWardrobeGPUMeshes) offhandPartsFor(kind string) []vrmWeaponGPUPart {
	if wm == nil || wm.cpu == nil || kind == "" {
		return nil
	}
	if p, ok := wm.offhands[kind]; ok {
		return p
	}
	src := wm.cpu.offhands[kind]
	if len(src) == 0 {
		return nil
	}
	gpuList := make([]vrmWeaponGPUPart, 0, len(src))
	for i, op := range src {
		gm, err := render3d.UploadSkinnedMesh(wm.cx, wm.dev, op.Mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("%s.offhand.%s.%d", wm.prefix, kind, i),
			Retained: true,
		})
		if err != nil {
			continue
		}
		var otex *render3d.GPUTexture
		if op.Albedo != nil {
			img := image.Image(op.Albedo)
			if wm.maxTexDim > 0 {
				img = cachedDownscaledRGBA(op.Albedo, wm.maxTexDim)
			}
			otex, _ = render3d.UploadTexture(wm.cx, wm.dev, img, render3d.TextureUpload{
				Label:    fmt.Sprintf("%s.offhand.tex.%s.%d", wm.prefix, kind, i),
				SRGB:     true,
				Mipmaps:  wm.mipmaps,
				Retained: true,
			})
		}
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{op.BaseColor[0], op.BaseColor[1], op.BaseColor[2], 1}
		m.BaseColorTexture = otex
		m.RampTexture = wm.rampTex
		m.ShadowColor = [3]float32{0.74, 0.78, 0.88}
		m.RimColor = [3]float32{0.44, 0.56, 0.76}
		m.RimThreshold = 0.72
		m.RimSmoothness = 0.14
		m.SpecularColor = [3]float32{0.32, 0.34, 0.40}
		m.SpecularThreshold = 0.82
		m.SpecularSmoothness = 0.08
		m.SpecularPower = 44
		m.OutlineWidth = wm.outlineW * 0.75
		m.OutlineColor = [4]float32{0.18, 0.20, 0.30, 1}
		m.OutlineClipSpace = wm.outlineW > 0
		gmat, err := wm.charPipe.NewMaterial(wm.cx, wm.dev, wm.defaults, m, fmt.Sprintf("%s.offhand.mat.%s.%d", wm.prefix, kind, i))
		if err != nil {
			continue
		}
		gpuList = append(gpuList, vrmWeaponGPUPart{mesh: gm, mat: gmat})
	}
	wm.offhands[kind] = gpuList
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
		rgb := hexToRGB3(wear.tintHexFor(part.slot, part.tint))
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
		isArmorAccessory := part.slot != toonchar.SlotBase && part.slot != toonchar.SlotChest
		if part.tint == toonchar.TintTrim || part.tint == toonchar.TintGem || isArmorAccessory {
			// Crisp metallic gold, sculpted armor plate, and gem highlights on accessories
			m.ShadowColor = [3]float32{0.72, 0.75, 0.85}
			m.RimColor = [3]float32{0.44, 0.50, 0.66}
			m.RimThreshold = 0.72
			m.SpecularColor = [3]float32{0.38, 0.37, 0.34}
			m.SpecularThreshold = 0.78
			m.SpecularSmoothness = 0.08
			m.SpecularPower = 44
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
			if p.variant != "" && wear.headStyle != "" && p.variant != wear.headStyle {
				continue
			}
		case toonchar.SlotNeck:
			if !wear.showNeck {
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
			if p.variant != "" && wear.cloakStyle != "" && p.variant != wear.cloakStyle {
				continue
			}
		case toonchar.SlotChest:
			if !wear.showChest {
				continue
			}
		case toonchar.SlotTabard:
			if !wear.showTabard {
				continue
			}
		case toonchar.SlotWrists:
			if !wear.showWrists {
				continue
			}
		case toonchar.SlotHands:
			if !wear.showHands {
				continue
			}
		case toonchar.SlotWaist:
			if !wear.showWaist {
				continue
			}
		case toonchar.SlotLegs:
			if !wear.showLegs {
				continue
			}
		case toonchar.SlotFeet:
			if !wear.showFeet {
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
	if wear.offhandKind != "" {
		for _, op := range meshes.offhandPartsFor(wear.offhandKind) {
			if op.mesh == nil || op.mat == nil {
				continue
			}
			dst = append(dst, toonchar.Draw{
				Mesh:        op.mesh,
				Material:    pick(op.mat),
				SkinPalette: skinPal,
			})
		}
	}
	return dst
}

func buildWearSpec(classIdx uint8, ap protocol.Appearance, gearVis uint16, inLobby bool, lobbyPreset int) vrmWearSpec {
	return buildWearSpecWithEquipped(classIdx, ap, gearVis, nil, inLobby, lobbyPreset)
}

func buildWearSpecWithEquipped(classIdx uint8, ap protocol.Appearance, gearVis uint16, equipped *[protocol.EquipSlots]string, inLobby bool, lobbyPreset int) vrmWearSpec {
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
	w := vrmWearSpec{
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
		offhandKind:   resolveEffectiveOffhand(gearVis, inLobby),
		headStyle:     "hairpin",
		cloakStyle:    "halo",
		showHelm:      gearVis&protocol.GearVisHasHelm != 0 && ap.CosmeticFlags&protocol.CosmeticHideHelm == 0,
		showShoulders: gearVis&protocol.GearVisHasShoulders != 0 && ap.CosmeticFlags&protocol.CosmeticHideShoulders == 0,
		showCloak:     gearVis&protocol.GearVisHasCloak != 0 && ap.CosmeticFlags&protocol.CosmeticHideCloak == 0,
		showChest:     gearVis&(protocol.GearVisHasChest|protocol.GearVisHasTabard) != 0,
		showTabard:    gearVis&protocol.GearVisHasTabard != 0,
		showWaist:     gearVis&protocol.GearVisHasBelt != 0,
		showWrists:    gearVis&protocol.GearVisHasArms != 0,
		showHands:     gearVis&protocol.GearVisHasArms != 0,
		showNeck:      gearVis&protocol.GearVisHasLower != 0,
		showLegs:      gearVis&protocol.GearVisHasLower != 0,
		showFeet:      gearVis&protocol.GearVisHasLower != 0,
	}
	if inLobby || equipped == nil {
		return w
	}

	// Exact per-slot visibility and distinct 3D colors for every equipped gear item.
	hideHelm := ap.CosmeticFlags&protocol.CosmeticHideHelm != 0
	hideShoulders := ap.CosmeticFlags&protocol.CosmeticHideShoulders != 0
	hideCloak := ap.CosmeticFlags&protocol.CosmeticHideCloak != 0

	// Chest armor (slot 1): resolve expanded VRoid outfits (sakura / shino) when not transmogged.
	if ap.CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
		outfitOverrideIdx := -1
		switch equipped[1] {
		case "sakura-kimono":
			outfitOverrideIdx = 8
		case "academy-sailor-dress":
			outfitOverrideIdx = 9
		case "rose-witch-gown":
			outfitOverrideIdx = 10
		case "azure-academy-uniform":
			outfitOverrideIdx = 11
		}
		if outfitOverrideIdx >= 0 && outfitOverrideIdx < len(aeloriaOutfits) {
			o := aeloriaOutfits[outfitOverrideIdx]
			w.outfitModel = o.modelKey
			w.topHex = o.topHex
			w.skirtHex = o.skirtHex
			w.shoeHex = o.shoeHex
			w.trimHex = o.trimHex
			w.cloakHex = o.cloakHex
			w.gemHex = o.gemHex
		}
	}

	// Mainhand weapon (slot 0): resolve expanded 3D weapon models when not weapon-transmogged.
	if ap.WeaponSkin == 0 {
		switch equipped[0] {
		case "starlight-wand":
			w.weaponKind = "wand"
		case "windcleaver-axe":
			w.weaponKind = "axe1h"
		case "silverwing-crossbow":
			w.weaponKind = "bow"
		case "gleam-handbow":
			w.weaponKind = "handbow"
		}
	}

	// Head (slot 3): 5 distinct feminine anime hair accessories!
	w.showHelm = equipped[3] != "" && !hideHelm
	switch equipped[3] {
	case "starlight-helm":
		// Asymmetrical side star-blossom & sakura-pearl ribbon hairpin
		w.headStyle = "hairpin"
		w.helmHex = 0xffdce8
		w.helmTrimHex = 0xf2d692
		w.helmGemHex = 0x5ccaff
	case "valkyrie-diadem":
		// Twin seraphic snow-pearl feather wing hair clips
		w.headStyle = "wings"
		w.helmHex = 0xf2f7ff
		w.helmTrimHex = 0xefd89a
		w.helmGemHex = 0x54f0d0
	case "astral-crown":
		// Sleek royal violet velvet headband + golden crescent moon & amethyst stars
		w.headStyle = "headband"
		w.helmHex = 0x4c3d72
		w.helmTrimHex = 0xffd86b
		w.helmGemHex = 0xdc8aff
	case "sakura-bow":
		// Oversized sakura silk ribbon hairbow + pearl star brooch
		w.headStyle = "bigbow"
		w.helmHex = 0xff92b6
		w.helmTrimHex = 0xf6d88c
		w.helmGemHex = 0xfff4fa
	case "cat-ear-band":
		// Cute midnight velvet cat-ear hairband with pastel pink inner ears & gold bells
		w.headStyle = "catears"
		w.helmHex = 0x2a2640
		w.helmTrimHex = 0xffd86a
		w.helmGemHex = 0xffadc8
	}

	// Neck (slot 4)
	w.showNeck = equipped[4] != ""
	switch equipped[4] {
	case "crescent-pendant":
		w.neckTrimHex = 0xdde8f8
		w.neckGemHex = 0x4aa4ff
	case "zephyr-amulet":
		w.neckTrimHex = 0xf4d276
		w.neckGemHex = 0x42e8a8
	}

	// Shoulders (slot 5)
	w.showShoulders = equipped[5] != "" && !hideShoulders
	switch equipped[5] {
	case "lionheart-pauldrons":
		w.shoulderHex = 0x2c9464
		w.shoulderTrimHex = 0xf4d270
		w.shoulderGemHex = 0xffe26a
	case "frostfang-pauldrons":
		w.shoulderHex = 0x86ccf8
		w.shoulderTrimHex = 0xe8f4ff
		w.shoulderGemHex = 0x54eeff
	}

	// Cloak / Backpiece (slot 6): 3 distinct 3D back silhouettes (halo, seraph wings, grand dress bow)
	w.showCloak = equipped[6] != "" && !hideCloak
	switch equipped[6] {
	case "windwing-cloak":
		w.cloakStyle = "halo"
		w.cloakTrimHex = 0xe86458
		w.cloakGemHex = 0xff4468
	case "seraphim-mantle":
		w.cloakStyle = "halo"
		w.cloakTrimHex = 0xffe084
		w.cloakGemHex = 0x7cf2ff
	case "seraph-wings":
		w.cloakStyle = "backwings"
		w.cloakHex = 0xf4f8ff
		w.cloakTrimHex = 0xf4d88c
		w.cloakGemHex = 0x6ae8ff
	case "ribbon-cape":
		w.cloakStyle = "backbow"
		w.cloakHex = 0xff7ca4
		w.cloakTrimHex = 0xf4d68c
		w.cloakGemHex = 0xffe678
	}

	// Tabard (slot 8)
	w.showTabard = equipped[8] != ""
	if equipped[8] == "aether-order-tabard" {
		w.tabardTrimHex = 0xf4d274
		w.tabardGemHex = 0x5274ff
	}

	// Wrist (slot 9)
	w.showWrists = equipped[9] != ""
	switch equipped[9] {
	case "mithril-bracers":
		w.bracerHex = 0xb8d2ec
		w.bracerTrimHex = 0xe6d296
		w.bracerGemHex = 0x62e6ff
	case "runic-vambraces":
		w.bracerHex = 0x664eb8
		w.bracerTrimHex = 0xf8d26e
		w.bracerGemHex = 0xe282ff
	}

	// Hands (slot 10)
	w.showHands = equipped[10] != ""
	switch equipped[10] {
	case "dragonscale-gauntlets":
		w.gauntletHex = 0xb83042
		w.gauntletTrimHex = 0xf2ce6a
	case "starforged-gauntlets":
		w.gauntletHex = 0xc8e4ff
		w.gauntletTrimHex = 0xf2f8ff
	}

	// Waist (slot 11)
	w.showWaist = equipped[11] != ""
	switch equipped[11] {
	case "obsidian-belt":
		w.beltHex = 0x363a4c
		w.beltTrimHex = 0xeec868
		w.beltGemHex = 0xffa836
	case "celestial-girdle":
		w.beltHex = 0xebe0c4
		w.beltTrimHex = 0xffd86a
		w.beltGemHex = 0x72eeff
	}

	// Legs (slot 12)
	w.showLegs = equipped[12] != ""
	switch equipped[12] {
	case "sanctum-greaves":
		w.greaveHex = 0x3458a8
		w.greaveTrimHex = 0xf0d278
	case "glacial-cuisses":
		w.greaveHex = 0x82caf4
		w.greaveTrimHex = 0xe4f2ff
	case "astral-greaves":
		w.greaveHex = 0xdcb24e
		w.greaveTrimHex = 0xfff0b8
	}

	// Feet (slot 13): distinct winged ankle crests + subtle boot tint
	w.showFeet = equipped[13] != ""
	switch equipped[13] {
	case "silverwing-boots":
		w.bootWingHex = 0xd2e8ff
		w.shoeHex = 0xdce8f8
	case "windstrider-boots":
		w.bootWingHex = 0xffd86c
		w.shoeHex = 0x90d8b2
	}

	// Offhand (slot 17): 7 distinct CC0 3D shields & spellbooks
	switch equipped[17] {
	case "":
		w.offhandKind = ""
	case "astral-aegis-shield":
		w.offhandKind = "round"
	case "radiant-aegis":
		w.offhandKind = "badge"
	case "aether-grimoire":
		w.offhandKind = "grimoire"
	case "windwood-buckler":
		w.offhandKind = "barbarian"
	case "thorned-bulwark":
		w.offhandKind = "spikes"
	case "celestial-codex":
		w.offhandKind = "codex"
	case "royal-tower-shield":
		w.offhandKind = "square"
	default:
		w.offhandKind = "round"
	}
	return w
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
