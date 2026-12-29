package main

import (
	"errors"
	"fmt"
	"image"
	"math"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// sceneViewMode selects camera framing for the world and character studio.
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
	grips       map[*render3d.GPUSkinnedMesh]*render3d.GPUSkinnedMesh
	accessories []vrmWardrobeGPUPart
	weapons     map[string][]vrmWeaponGPUPart
	offhands    map[string][]vrmWeaponGPUPart
	texCache    map[*image.RGBA]*render3d.GPUTexture
}

type vrmWardrobeMatSet struct {
	outfitMats    []*render3d.GPUToonMaterial
	accessoryMats []*render3d.GPUToonMaterial
	outfitPending bool // built before the lobby zone delivered the outfit
}

type weaponAnchor struct {
	mid    math3d.Vec3
	tip    math3d.Vec3
	radius float32
	valid  bool
}

type vrmWardrobeCPUData struct {
	mu             sync.Mutex
	base           *toonchar.VRMAvatar
	rWrist         math3d.Vec3
	lWrist         math3d.Vec3
	outfits        map[string][]toonchar.KilnWardrobePart
	accessories    []toonchar.KilnWardrobePart
	weapons        map[string][]toonchar.KilnWeaponPart
	offhands       map[string][]toonchar.KilnWeaponPart
	weaponAnchors  map[string]weaponAnchor
	offhandAnchors map[string]weaponAnchor
}

func isKnownOutfitKey(key string) bool {
	switch key {
	case "royal", "tide", "starfall", "verdant", "sakura", "shino", "wayfinder":
		return true
	}
	return false
}

func (d *vrmWardrobeCPUData) outfitParts(key string) (string, []toonchar.KilnWardrobePart) {
	if !isKnownOutfitKey(key) {
		key = "royal"
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if parts, ok := d.outfits[key]; ok {
		return key, parts
	}
	// Outfits download with the lobby zone (readModelAsset); a pending outfit is not cached, so the next frame picks it up once it arrives.
	raw, err := readModelAsset(outfitModelFile(key))
	if errors.Is(err, errZoneAssetPending) {
		return key, nil
	}
	if err == nil {
		if parts, err := toonchar.LoadKilnOutfitGLB(raw, d.base); err == nil && len(parts) > 0 {
			d.outfits[key] = parts
			return key, parts
		}
	}
	d.outfits[key] = nil
	return key, nil
}

func (d *vrmWardrobeCPUData) weaponParts(kind string) ([]toonchar.KilnWeaponPart, weaponAnchor) {
	if kind == "" {
		return nil, weaponAnchor{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if parts, ok := d.weapons[kind]; ok {
		return parts, d.weaponAnchors[kind]
	}
	wRaw, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/weapon_" + kind + ".glb")
	if err == nil {
		if parts, err := toonchar.LoadKilnWeaponGLB(wRaw, d.base, kind); err == nil && len(parts) > 0 {
			anc := computeWeaponAnchor(parts, d.rWrist)
			d.weapons[kind] = parts
			d.weaponAnchors[kind] = anc
			return parts, anc
		}
	}
	d.weapons[kind] = nil
	return nil, weaponAnchor{}
}

func (d *vrmWardrobeCPUData) offhandParts(kind string) ([]toonchar.KilnWeaponPart, weaponAnchor) {
	if kind == "" {
		return nil, weaponAnchor{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if parts, ok := d.offhands[kind]; ok {
		return parts, d.offhandAnchors[kind]
	}
	oRaw, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/offhand_" + kind + ".glb")
	if err == nil {
		if parts, err := toonchar.LoadKilnOffhandGLB(oRaw, d.base, kind); err == nil && len(parts) > 0 {
			anc := computeWeaponAnchor(parts, d.lWrist)
			d.offhands[kind] = parts
			d.offhandAnchors[kind] = anc
			return parts, anc
		}
	}
	d.offhands[kind] = nil
	return nil, weaponAnchor{}
}

// drawKilnDungeonBoss draws a dungeon or raid boss with its own skinned Kiln model, playing the boss clip of its snapshot state (idle, attack, cast, phase transition, death), plus the wing's rune rings while it lives. It returns false when the model is not loaded, or once a dead boss has lain for its corpse time.
func (r *toonRenderer) drawKilnDungeonBoss(dev *gpu.Device, idx int, snap protocol.Snapshot, elapsedSec float32, dt time.Duration, bossFlash bool) bool {
	state, stateSec := r.anims.bossState, r.anims.bossSince
	if bossCorpseGone(state, stateSec) {
		return false
	}
	flash := bossFlash || snap.Boss.Flags&protocol.BossFlagShielded != 0
	if !r.drawKilnBoss(dev, idx, snap.Boss.X, snap.Boss.Y, snap.Boss.Z, snap.Boss.Yaw, state, stateSec, dt, flash && snap.Boss.HP > 0) {
		return false
	}
	r.addSoftShadow(snap.Boss.X, snap.Boss.Y, snap.Boss.Z, 2.4)
	if snap.Boss.HP <= 0 {
		return true
	}
	ringMat, outerRingMat := r.matCrystal, r.matPortalFrost
	if snap.EncounterIndex%3 == 2 {
		ringMat, outerRingMat = r.matGoldFX, r.matArcaneFX
	}
	r.envDraws = append(r.envDraws, toonchar.EnvDraw{
		Mesh:      r.thinRingMesh,
		Material:  ringMat,
		Transform: groundRingMat4(snap.Boss.X, 0.09, snap.Boss.Z, 3.2, -elapsedSec*0.5),
		Blend:     toonchar.EnvAdditive,
	})
	if outerRingMat != nil {
		r.envDraws = append(r.envDraws, toonchar.EnvDraw{
			Mesh:      r.thinRingMesh,
			Material:  outerRingMat,
			Transform: groundRingMat4(snap.Boss.X, 0.10, snap.Boss.Z, 4.1, elapsedSec*0.35),
			Blend:     toonchar.EnvAdditive,
		})
	}
	return true
}

// bossOffhandKind returns the offhand model key (an embedded assets/models/wardrobe/offhand_<kind>.glb) a dungeon wing's boss holds: the Glacial Monarch's radiant badge shield, the Astral Arbiter's codex and the Tide Siren's grimoire.
func bossOffhandKind(wing int) string {
	switch wing % 3 {
	case 1:
		return "badge"
	case 2:
		return "codex"
	default:
		return "grimoire"
	}
}

func computeWeaponAnchor(parts []toonchar.KilnWeaponPart, wristPos math3d.Vec3) weaponAnchor {
	var tip math3d.Vec3
	var maxDistSq float32 = -1
	var sum math3d.Vec3
	var count int
	for _, p := range parts {
		for _, v := range p.Mesh.Positions {
			sum = sum.Add(v)
			count++
			d := v.Sub(wristPos)
			d2 := d.X*d.X + d.Y*d.Y + d.Z*d.Z
			if d2 > maxDistSq {
				maxDistSq = d2
				tip = v
			}
		}
	}
	if count == 0 {
		return weaponAnchor{}
	}
	centroid := sum.Scale(1.0 / float32(count))
	// Place mid point slightly toward the blade/head tip so particles hug the weapon edge/orb, not the grip.
	mid := centroid.Lerp(tip, 0.42)
	span := tip.Sub(mid).Len()
	radius := max(float32(0.08), min(float32(0.32), span*0.55))
	return weaponAnchor{mid: mid, tip: tip, radius: radius, valid: true}
}

var (
	sharedWardrobeCPUOnce sync.Once
	sharedWardrobeCPU     *vrmWardrobeCPUData
)

func cachedVRMWardrobeCPU(base *toonchar.VRMAvatar) *vrmWardrobeCPUData {
	sharedWardrobeCPUOnce.Do(func() {
		var rWrist, lWrist math3d.Vec3
		if base != nil && base.Rig != nil {
			rWrist = base.Rig.RestWorld[toonchar.VRMRightHand].TransformPoint(math3d.Vec3{})
			lWrist = base.Rig.RestWorld[toonchar.VRMLeftHand].TransformPoint(math3d.Vec3{})
		}
		d := &vrmWardrobeCPUData{
			base:           base,
			rWrist:         rWrist,
			lWrist:         lWrist,
			outfits:        make(map[string][]toonchar.KilnWardrobePart, 6),
			weapons:        make(map[string][]toonchar.KilnWeaponPart, 10),
			offhands:       make(map[string][]toonchar.KilnWeaponPart, 7),
			weaponAnchors:  make(map[string]weaponAnchor, 10),
			offhandAnchors: make(map[string]weaponAnchor, 7),
		}
		// Only accessories are uploaded upfront; outfits, weapons, and offhands are
		// parsed lazily on demand to avoid decoding ~23 unused GLB/PNG files at startup.
		if rawAcc, err := embeddedModelsFS.ReadFile("assets/models/wardrobe/hero_accessories.glb"); err == nil {
			if parts, err := toonchar.LoadKilnWardrobeGLB(rawAcc, base); err == nil {
				d.accessories = parts
			}
		}
		sharedWardrobeCPU = d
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
		outfits:     make(map[string][]vrmWardrobeGPUPart, 6),
		grips:       make(map[*render3d.GPUSkinnedMesh]*render3d.GPUSkinnedMesh),
		accessories: make([]vrmWardrobeGPUPart, 0, len(cpu.accessories)),
		weapons:     make(map[string][]vrmWeaponGPUPart, 10),
		offhands:    make(map[string][]vrmWeaponGPUPart, 7),
		texCache:    make(map[*image.RGBA]*render3d.GPUTexture, 32),
	}
	// Accessories share ~7 cached painterly textures (deduped via texCache) — upload immediately.
	wm.accessories = wm.uploadParts("acc", cpu.accessories)
	return wm
}

func (wm *vrmWardrobeGPUMeshes) uploadSharedTex(label string, src *image.RGBA) *render3d.GPUTexture {
	if src == nil {
		return nil
	}
	if cached, ok := wm.texCache[src]; ok {
		return cached
	}
	img := image.Image(src)
	if wm.maxTexDim > 0 {
		img = cachedDownscaledRGBA(src, wm.maxTexDim)
	}
	tex, err := render3d.UploadTexture(wm.cx, wm.dev, img, render3d.TextureUpload{
		Label:    label,
		SRGB:     true,
		Mipmaps:  wm.mipmaps,
		Retained: true,
	})
	if err != nil {
		return nil
	}
	wm.texCache[src] = tex
	return tex
}

// The embedded body remains visible while the lobby downloads the selected outfit. Keep a closed hand for each body and share the original materials and palette.
func (wm *vrmWardrobeGPUMeshes) uploadGrip(open *render3d.GPUSkinnedMesh, src render3d.SkinnedMesh) {
	if wm == nil {
		return
	}
	posed, ok := wm.cpu.base.RightGripMesh(src)
	if !ok {
		return
	}
	grip, err := render3d.UploadSkinnedMesh(wm.cx, wm.dev, posed, render3d.MeshUpload{
		Label: fmt.Sprintf("%s.grip.%d", wm.prefix, len(wm.grips)), Retained: true,
	})
	if err == nil {
		wm.grips[open] = grip
	}
}

func (wm *vrmWardrobeGPUMeshes) meshForWeapon(open *render3d.GPUSkinnedMesh, kind string) *render3d.GPUSkinnedMesh {
	if wm != nil && kind != "" {
		if grip := wm.grips[open]; grip != nil && len(wm.weaponPartsFor(kind)) > 0 {
			return grip
		}
	}
	return open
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
		if p.Name == "outfit_body" {
			wm.uploadGrip(gm, p.Mesh)
		}
		gtex := wm.uploadSharedTex(fmt.Sprintf("%s.%s.tex.%d.%s", wm.prefix, tag, i, p.Name), p.Albedo)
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
	if !isKnownOutfitKey(modelKey) {
		modelKey = "royal"
	}
	if p, ok := wm.outfits[modelKey]; ok {
		return p
	}
	modelKey, src := wm.cpu.outfitParts(modelKey)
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
	src, _ := wm.cpu.weaponParts(kind)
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
		wtex := wm.uploadSharedTex(fmt.Sprintf("%s.weap.tex.%s.%d", wm.prefix, kind, i), wp.Albedo)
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
	src, _ := wm.cpu.offhandParts(kind)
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
		otex := wm.uploadSharedTex(fmt.Sprintf("%s.offhand.tex.%s.%d", wm.prefix, kind, i), op.Albedo)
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
	if set, ok := cache[key]; ok && (!set.outfitPending || outfitModelPending(wear.outfitModel)) {
		return set
	}
	buildMat := func(label string, part vrmWardrobeGPUPart) *render3d.GPUToonMaterial {
		rgb := hexToRGB3(wear.tintHexFor(part.slot, part.tint))
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{rgb[0], rgb[1], rgb[2], 1}
		m.BaseColorTexture = part.tex
		m.RampTexture = rampTex
		// Pure matte MToon cel-shading on cloth & skin (ZERO plastic specular glare!)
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
	// A set built while the outfit is still downloading has no outfit materials; it is marked so the lookup above rebuilds it once the outfit arrives.
	set.outfitPending = len(outfitParts) == 0 && outfitModelPending(wear.outfitModel)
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
			Mesh:        meshes.meshForWeapon(p.mesh, wear.weaponKind),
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

func buildWearSpec(classIdx uint8, ap protocol.Appearance, gearVis uint16, equipped *[protocol.EquipSlots]string, inLobby bool, lobbyPreset int) vrmWearSpec {
	ap = ap.Normalize()
	hairHex := toonchar.HairPalettes[ap.HairColor].Hex
	eyeHex := toonchar.EyePalettes[ap.EyeColor].Hex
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
		BaseColor: [4]float32{1.04, 1.08, 1.16, 0.72}, ShadowColor: [3]float32{0.62, 0.74, 0.98}, Emissive: 0.16, RimColor: [3]float32{0.62, 0.73, 0.96}, RimPower: 2.2, FogStrength: 0.65,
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
	r.landscape.tides, err = uploadSRGB("landscape.tides", r.landscape.sheets.tides)
	if err != nil {
		return fmt.Errorf("upload tide sanctuary: %w", err)
	}
	if r.matAltarFloor, err = makeEnv("ae.altar.floor", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{1, 1, 1, 1}, BaseTexture: r.landscape.tides, ShadowColor: [3]float32{.5, .65, .79}, SpecStrength: .10, FogStrength: .35,
	}); err != nil {
		return err
	}
	if r.matWaterfall, err = makeEnv("ae.waterfall", toonchar.EnvMaterialDesc{
		BaseColor: [4]float32{0.42, 0.91, 1.0, 0.70}, ShadowColor: [3]float32{0.35, 0.65, 0.96}, Emissive: 0.22, RimColor: [3]float32{0.62, 0.87, 1.0}, RimPower: 2.8, FogStrength: 0.46,
	}); err != nil {
		return err
	}

	// The hero downloads in its own zone, so syncHero uploads it once it has arrived.
	r.loadHero = func() error { return r.uploadHero(cx, dev, defaults, animeRampTex, uploadSRGB) }
	zoneLoader.request(zoneHero)
	return r.syncHero(time.Now())
}

// heroRetryDelay is how long a failed hero download waits before it is tried again.
const heroRetryDelay = 3 * time.Second

// syncHero uploads the hero model once its zone has downloaded. Until then characters are not drawn, and the world has no retry button, so a failed download is tried again by itself.
func (r *toonRenderer) syncHero(now time.Time) error {
	if r.loadHero == nil {
		return nil
	}
	if modelAssetPending(heroModelFile) {
		switch {
		case zoneLoader.state(zoneHero).err == nil:
			r.heroRetryAt = time.Time{}
		case r.heroRetryAt.IsZero():
			r.heroRetryAt = now.Add(heroRetryDelay)
		case !now.Before(r.heroRetryAt):
			r.heroRetryAt = time.Time{}
			zoneLoader.retry(zoneHero)
		}
		return nil
	}
	load := r.loadHero
	r.loadHero = nil
	return load()
}

func (r *toonRenderer) uploadHero(
	cx *core.Scope,
	dev *gpu.Device,
	defaults *render3d.MaterialDefaults,
	animeRampTex *render3d.GPUTexture,
	uploadSRGB func(string, image.Image) (*render3d.GPUTexture, error),
) error {
	// Share the single cached CPU VRM avatar across World and Character Paperdoll
	// so opening Character Window (C) never re-parses the 3.6 MB GLB & 16 PNGs.
	vrm, err := cachedVRMAvatarCPU()
	if err != nil || vrm == nil {
		return fmt.Errorf("load VRM hero: %w", err)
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
		if part.Role == toonchar.VRMPartSkin {
			r.vrmWardrobe.uploadGrip(gpuMesh, part.Mesh)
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
		if part.NoOutline {
			outlineW = 0
		}
		vm := portraitMaterial(part.Role, part.FlatFace, tex, animeRampTex, [3]float32{1, 1, 1}, outlineW)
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
	makeMat := func(label string, hex uint32, tex *render3d.GPUTexture, p vrmGPUPart) *render3d.GPUToonMaterial {
		mat := portraitMaterial(p.role, p.flatFace, tex, r.animeRampTex, dyeLinear(hex), 0)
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
				partMats[i] = makeMat(fmt.Sprintf("vrm.hair.%d.%06x", i, hairHex), hairHex, t, p)
			}
		case toonchar.VRMPartIris:
			if eyeHex != 0xffffff {
				t := p.tintTex
				if t == nil {
					t = p.tex
				}
				partMats[i] = makeMat(fmt.Sprintf("vrm.iris.%d.%06x", i, eyeHex), eyeHex, t, p)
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
func (wm *vrmWardrobeGPUMeshes) weaponWorldPoints(kind string, joints []math3d.Mat4) (mid, tip math3d.Vec3, radius float32, ok bool) {
	if wm == nil || wm.cpu == nil || kind == "" || len(joints) <= toonchar.VRMRightHand {
		return math3d.Vec3{}, math3d.Vec3{}, 0, false
	}
	_, a := wm.cpu.weaponParts(kind)
	if !a.valid {
		return math3d.Vec3{}, math3d.Vec3{}, 0, false
	}
	m := joints[toonchar.VRMRightHand]
	mid = m.TransformPoint(a.mid)
	tip = m.TransformPoint(a.tip)
	// Scale emission radius proportionally if character is scaled (e.g. 3.4x Giant Boss).
	worldSpan := tip.Sub(mid).Len()
	radius = max(float32(0.06), worldSpan*0.55)
	return mid, tip, radius, true
}

func (wm *vrmWardrobeGPUMeshes) offhandWorldPoint(kind string, joints []math3d.Mat4) (pos math3d.Vec3, ok bool) {
	if wm == nil || wm.cpu == nil || kind == "" || len(joints) <= toonchar.VRMLeftHand {
		return math3d.Vec3{}, false
	}
	_, a := wm.cpu.offhandParts(kind)
	if !a.valid {
		return math3d.Vec3{}, false
	}
	return joints[toonchar.VRMLeftHand].TransformPoint(a.mid), true
}

// NPCs can supply speed without a clip state. Ignore continuous changes within the same gait, but never hold a clip restart or a change of pose.
func vrmPoseTransition(prev, next toonchar.AnimState) bool {
	return prev.State != next.State || next.StateTime < prev.StateTime || prev.Emote != next.Emote ||
		prev.Airborne != next.Airborne || prev.Swimming != next.Swimming || prev.Flying != next.Flying ||
		prev.Casting != next.Casting || prev.Down != next.Down || prev.MountPose != next.MountPose ||
		prev.Weapon != next.Weapon || prev.Offhand != next.Offhand ||
		(prev.Speed > walkSpeedMin) != (next.Speed > walkSpeedMin) || (prev.Speed > runSpeedMin) != (next.Speed > runSpeedMin)
}

func (r *toonRenderer) updateVRMPose(anim *peerAnimState, worldMat math3d.Mat4, st toonchar.AnimState, dt time.Duration, distantLOD bool) []math3d.Mat4 {
	if anim.vrmAnim == nil {
		anim.vrmAnim = toonchar.NewVRMAnimator(r.vrmRig)
	}
	// Stagger fast displays by actor. Advance on pose evaluation even when the frame is built without encoding shadows. A 9 ms window tolerates 120 Hz jitter while keeping 60 and 90 Hz motion at full cadence.
	const maxPoseHold = 9 * time.Millisecond
	hold := anim.lodPhase && distantLOD && len(anim.lastJoints) != 0 && dt > 0 && dt <= maxPoseHold
	anim.lodPhase = !anim.lodPhase
	if (hold || anim.lodAccumDT > 0) && vrmPoseTransition(anim.lastVRMInput, st) {
		hold = false
		if anim.lodAccumDT > 0 {
			// The deferred interval belongs to the old distant pose. Replaying it with the new input would advance the new blend twice.
			anim.vrmAnim.UpdateOnGround(anim.lodAccumDT, anim.lastVRMRoot, anim.lastVRMInput, nil)
			anim.lodAccumDT = 0
		}
	}
	anim.lastVRMInput = st
	if hold {
		// Keep the current position, rotation and mount transform even when the local pose is held.
		anim.lodAccumDT += dt
		if worldMat == anim.lastVRMRoot {
			return anim.lastJoints
		}
		anim.lastJoints = anim.vrmAnim.PlacePose(worldMat)
	} else {
		stepDT := dt + anim.lodAccumDT
		anim.lodAccumDT = 0
		var height func(float32, float32) float32
		if !distantLOD && st.OnTerrain {
			height = r.supportHeight
		}
		anim.lastJoints = anim.vrmAnim.UpdateOnGround(stepDT, worldMat, st, height)
	}
	anim.lastVRMRoot = worldMat
	anim.paletteDirty = true
	return anim.lastJoints
}

func (r *toonRenderer) appendVRMCharacterDraws(
	dev *gpu.Device,
	anim *peerAnimState,
	worldMat math3d.Mat4,
	st toonchar.AnimState,
	dt time.Duration,
	wear vrmWearSpec,
	shielded bool,
	distantLOD bool,
) []math3d.Mat4 {
	if r.vrmRig == nil || len(r.vrmParts) == 0 {
		return nil
	}
	st.Weapon = toonchar.WeaponStanceForKind(wear.weaponKind)
	st.Offhand = toonchar.OffhandStanceForKind(wear.offhandKind)
	joints := r.updateVRMPose(anim, worldMat, st, dt, distantLOD)
	start := len(r.charDraws)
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
			Mesh:        r.vrmWardrobe.meshForWeapon(part.mesh, wear.weaponKind),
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
	if start < len(r.charDraws) {
		r.vrmRanges = append(r.vrmRanges, vrmDrawRange{start: start, end: len(r.charDraws), anim: anim})
	}
	return joints
}

type vrmDrawRange struct {
	start, end int
	anim       *peerAnimState
}

// Preserve layer order within each actor. A gap or a different material ends the current run, but later actors can still batch at a nonzero slot.
func (r *toonRenderer) packVRMLayers(group []vrmDrawRange) []toonchar.Draw {
	out := r.vrmScratch[:0]
	palette := group[0].anim.palette
	for layer := 0; ; layer++ {
		start := len(out)
		for i, actor := range group {
			if actor.start+layer >= actor.end {
				continue
			}
			d := r.charDraws[actor.start+layer]
			d.SkinPalette = palette
			if len(out) > start {
				prev := &out[len(out)-1]
				n := max(1, prev.VRMInstances)
				if prev.VRMFirst+n == uint32(i) {
					d.VRMFirst, d.VRMInstances = prev.VRMFirst, prev.VRMInstances
					if *prev == d {
						prev.VRMInstances = n + 1
						continue
					}
				}
			}
			d.VRMFirst, d.VRMInstances = uint32(i), 0
			out = append(out, d)
		}
		if len(out) == start {
			break
		}
	}
	r.vrmScratch = out
	return out
}

// Only the leader's palette receives this group's poses. A follower keeps its own dirty flag until its own buffer is updated, even if it becomes a singleton during a skipped LOD tick.
func (r *toonRenderer) batchVRMCharacters(dev *gpu.Device) error {
	const stride = toonchar.VRMJointCount
	const limit = render3d.MaxSkinJoints / stride
	draws := r.charDraws
	read, write := 0, 0
	for i := 0; i < len(r.vrmRanges); {
		next := i + 1
		for next < len(r.vrmRanges) && next-i < limit && r.vrmRanges[next].start == r.vrmRanges[next-1].end {
			next++
		}
		group := r.vrmRanges[i:next]
		i = next
		leader := group[0].anim
		if len(group) == 1 && !leader.paletteDirty {
			continue
		}
		for j, actor := range group {
			if len(actor.anim.lastJoints) != stride {
				return fmt.Errorf("VRM pose has %d joints, want %d", len(actor.anim.lastJoints), stride)
			}
			copy(r.vrmJoints[j*stride:], actor.anim.lastJoints)
		}
		if err := leader.palette.Update(dev, r.vrmJoints[:len(group)*stride]); err != nil {
			return err
		}
		leader.paletteDirty = false
		if len(group) == 1 {
			continue
		}
		start, end := group[0].start, group[len(group)-1].end
		packed := r.packVRMLayers(group)
		write += copy(draws[write:], draws[read:start])
		write += copy(draws[write:], packed)
		read = end
	}
	if read > 0 {
		write += copy(draws[write:], draws[read:])
		r.charDraws = draws[:write]
	}
	return nil
}

func vrmWeaponForClass(classIdx uint8, presetIdx int) string {
	// The character-creation preset (one per protocol class) when set, otherwise the protocol class.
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

// drawAeloriaSkyWorld emits the data-driven sky backdrop (azure ocean, floating
// sky islands, Sky Citadel castle, waterfalls, horizon landmarks, cumulus clouds)
// loaded from scenes/hub.scene.yaml or scenes/dungeon.scene.yaml.
func (r *toonRenderer) drawAeloriaSkyWorld(elapsedSec float32, zone uint8, encounterIdx uint8, frustum viewFrustum) {
	if r.matCastleWhite == nil {
		return
	}
	if zone == protocol.ZoneDungeon {
		wing := int(encounterIdx) % len(r.dungeonBackdrop)
		r.emitBackdropNodes(r.dungeonBackdrop[wing], frustum, elapsedSec)
	} else {
		r.emitBackdropNodes(r.hubBackdrop, frustum, elapsedSec)
	}

}

// drawAeloriaSunkenTempleArena renders the dynamic themed Giant VRM Boss and
// her rotating rune ring on top of the active dungeon wing's .scene.yaml arena.
func (r *toonRenderer) drawAeloriaSunkenTempleArena(dev *gpu.Device, snap protocol.Snapshot, elapsedSec float32, dt time.Duration, bossFlash bool) {
	// Every encounter's boss has its own Kiln model; the VRM character below only stands in when that model failed to load.
	if idx := dungeonKilnBoss(snap.EncounterIndex); r.kilnBoss(idx) != nil {
		r.drawKilnDungeonBoss(dev, idx, snap, elapsedSec, dt, bossFlash)
		return
	}
	if snap.Boss.HP > 0 && r.vrmRig != nil {
		if animSt, err := r.getPeerAnim(dev, netplay.PeerID(999999)); err == nil {
			bob := float32(math.Sin(float64(elapsedSec*1.8))) * 0.22
			bossMat := math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: snap.Boss.Y + 0.25 + bob, Z: snap.Boss.Z}).
				Mul(math3d.RotateY(snap.Boss.Yaw)).
				Mul(math3d.Scale(math3d.Vec3{X: 3.4, Y: 3.4, Z: 3.4}))

			wing := int(snap.EncounterIndex) % 3
			var bossWear vrmWearSpec
			ringMat := r.matCrystal
			var outerRingMat *toonchar.EnvMaterial
			switch wing {
			case 1:
				// Wing 1: Frostspire Sanctum — Glacial Monarch (极寒主宰)
				bossWear = vrmWearSpec{
					outfitModel: "starfall",
					hairHex:     0xd6eeff, eyeHex: 0x56d8ff,
					topHex: 0xdff4ff, skirtHex: 0x2a69a8, shoeHex: 0x1e4c7a,
					trimHex: 0xa6ecff, cloakHex: 0x3b86cc, gemHex: 0xbef5ff,
					weaponKind: "frost", offhandKind: bossOffhandKind(1),
					headStyle: "wings", cloakStyle: "backwings",
					showHelm: true, showShoulders: true, showCloak: true, showChest: true,
					showWrists: true, showHands: true, showWaist: true, showFeet: true,
				}
				ringMat = r.matCrystal
				outerRingMat = r.matPortalFrost
			case 2:
				// Wing 2: Astral Citadel — Astral Arbiter (星穹裁决者)
				bossWear = vrmWearSpec{
					outfitModel: "royal",
					hairHex:     0x9e7ef5, eyeHex: 0xffd966,
					topHex: 0x4b2a88, skirtHex: 0x26154d, shoeHex: 0x1d103c,
					trimHex: 0xf7cf65, cloakHex: 0x5d35a3, gemHex: 0xffe280,
					weaponKind: "astral", offhandKind: bossOffhandKind(2),
					headStyle: "headband", cloakStyle: "halo",
					showHelm: true, showShoulders: true, showCloak: true, showChest: true,
					showWrists: true, showHands: true, showWaist: true, showFeet: true,
				}
				ringMat = r.matGoldFX
				outerRingMat = r.matArcaneFX
			default:
				// Wing 0: Aether Spire — Tide Siren Aetherin (潮汐女妖 · 艾瑟琳)
				bossWear = vrmWearSpec{
					outfitModel: "tide",
					hairHex:     0x2c8c84, eyeHex: 0x7de6f5,
					topHex: 0x1a567a, skirtHex: 0x163f5e, shoeHex: 0x12324d,
					trimHex: 0x7de6f5, cloakHex: 0x1f6b99, gemHex: 0x7ef2ff,
					weaponKind: "staff", offhandKind: bossOffhandKind(0),
					headStyle: "wings", cloakStyle: "backwings",
					showHelm: true, showShoulders: true, showCloak: true, showChest: true,
					showWrists: true, showHands: true, showWaist: true, showFeet: true,
				}
				ringMat = r.matCrystal
			}

			bossJoints := r.appendVRMCharacterDraws(
				dev, animSt, bossMat,
				toonchar.AnimState{Casting: snap.Boss.CastName != "", Time: elapsedSec},
				dt,
				bossWear,
				bossFlash || snap.Boss.Flags&protocol.BossFlagShielded != 0,
				false,
			)
			if r.particles != nil && r.vrmWardrobe != nil && len(bossJoints) > 0 {
				wMid, wTip, wRad, hasW := r.vrmWardrobe.weaponWorldPoints(bossWear.weaponKind, bossJoints)
				oPos, hasO := r.vrmWardrobe.offhandWorldPoint(bossWear.offhandKind, bossJoints)
				r.particles.UpdatePeerWeaponPose(netplay.PeerID(999999), bossWear.weaponKind, bossWear.offhandKind, 5, 3, wMid, wTip, wRad, hasW, oPos, hasO)
			}
			// Luminous rotating rune ring beneath the Boss (keeps Boss face/body unobstructed).
			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.thinRingMesh,
				Material:  ringMat,
				Transform: groundRingMat4(snap.Boss.X, 0.09, snap.Boss.Z, 3.2, -elapsedSec*0.5),
				Blend:     toonchar.EnvAdditive,
			})
			if outerRingMat != nil {
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  outerRingMat,
					Transform: groundRingMat4(snap.Boss.X, 0.10, snap.Boss.Z, 4.1, elapsedSec*0.35),
					Blend:     toonchar.EnvAdditive,
				})
			}
		}
	}
}
