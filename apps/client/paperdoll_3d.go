package main

import (
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// paperdollRenderer drives the dedicated embedded gpu.View inside the Character
// Window's center 3D model box. Because it owns its own CAMetalLayer/surface
// child of the Character Window, dragging the window moves the 3D studio
// atomically with zero lag, zero tearing, and a guaranteed clean backdrop.
var (
	paperdollRampOnce sync.Once
	paperdollRampImg  *image.NRGBA
)

func cachedPaperdollRampImg() *image.NRGBA {
	paperdollRampOnce.Do(func() {
		paperdollRampImg = toonchar.AnimeRampImage([3]float32{0.58, 0.60, 0.78}, [3]float32{0.96, 0.84, 0.80})
	})
	return paperdollRampImg
}

type paperdollRenderer struct {
	cx           *core.Scope
	charPipe     *toonchar.Renderer
	camera       *render3d.CameraBuffer
	defaults     *render3d.MaterialDefaults
	animeRampTex *render3d.GPUTexture

	// VRM 1.0 VRoid anime hero + unified smooth cel-shaded fantasy wardrobe & pedestal.
	vrmAvatar       *toonchar.VRMAvatar
	vrmAnim         *toonchar.VRMAnimator
	vrmMeshes       []*render3d.GPUSkinnedMesh
	vrmTextures     []*render3d.GPUTexture
	vrmTintTextures []*render3d.GPUTexture
	vrmPalette      *render3d.GPUSkinPalette
	vrmMatCache     map[appearanceKey][]*render3d.GPUToonMaterial
	vrmWardrobe     *vrmWardrobeGPUMeshes
	vrmWardrobeMats map[uint64]*vrmWardrobeMatSet
	weaponPS        *particleSystem3D
	weaponEnhance   uint8
	weaponEnchant   uint8
	pedestalMesh    *render3d.GPUSkinnedMesh
	pedestalMat     *render3d.GPUToonMaterial
	pedestalPalette *render3d.GPUSkinPalette

	// Optional -avatar override resources (allocated lazily when avatarPath != "").
	avatarClips      *toonchar.AvatarClips
	animator         *toonchar.Animator
	palette          *render3d.GPUSkinPalette
	customAvatarMesh *render3d.GPUSkinnedMesh
	customAvatarMat  *render3d.GPUToonMaterial

	startTime       time.Time
	lastDrawAt      time.Time
	lastYaw         float32
	lastZoom        float32
	lastGearVis     uint16
	lastAp          protocol.Appearance
	lastEquipped    [protocol.EquipSlots]string
	hasLastEquipped bool
	frames          int
}

var (
	sharedVRMAvatarOnce sync.Once
	sharedVRMAvatar     *toonchar.VRMAvatar
	sharedVRMAvatarErr  error

	paperdollDownscaleMu    sync.Mutex
	paperdollDownscaleCache = make(map[downscaleKey]*image.RGBA)
)

type downscaleKey struct {
	src    image.Image
	maxDim int
}

// cachedDownscaledRGBA caches a compact *image.RGBA copy (exact GPU upload layout)
// for the 264x413 Character Paperdoll viewport, cutting per-C-open texture upload
// bandwidth by ~10-15x (from ~60 MB of 1024px textures to ~4.5 MB).
func cachedDownscaledRGBA(src image.Image, maxDim int) *image.RGBA {
	if src == nil {
		return nil
	}
	key := downscaleKey{src: src, maxDim: maxDim}
	paperdollDownscaleMu.Lock()
	if cached, ok := paperdollDownscaleCache[key]; ok {
		paperdollDownscaleMu.Unlock()
		return cached
	}
	paperdollDownscaleMu.Unlock()

	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := sw, sh
	if maxDim > 0 && (sw > maxDim || sh > maxDim) {
		if sw >= sh {
			dw = maxDim
			dh = max(1, sh*maxDim/sw)
		} else {
			dh = maxDim
			dw = max(1, sw*maxDim/sh)
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if srcRGBA, ok := src.(*image.RGBA); ok && dw == sw && dh == sh && b.Min == (image.Point{}) {
		copy(dst.Pix, srcRGBA.Pix)
	} else if srcRGBA, ok := src.(*image.RGBA); ok {
		// Fast 2x2 / bilinear-like box downsample directly over RGBA bytes.
		for y := range dh {
			sy := b.Min.Y + y*sh/dh
			rowOff := (sy - b.Min.Y) * srcRGBA.Stride
			dstOff := y * dst.Stride
			for x := range dw {
				sx := b.Min.X + x*sw/dw
				so := rowOff + (sx-b.Min.X)*4
				do := dstOff + x*4
				dst.Pix[do+0] = srcRGBA.Pix[so+0]
				dst.Pix[do+1] = srcRGBA.Pix[so+1]
				dst.Pix[do+2] = srcRGBA.Pix[so+2]
				dst.Pix[do+3] = srcRGBA.Pix[so+3]
			}
		}
	} else {
		for y := range dh {
			sy := b.Min.Y + y*sh/dh
			dstOff := y * dst.Stride
			for x := range dw {
				sx := b.Min.X + x*sw/dw
				r, g, bl, a := src.At(sx, sy).RGBA()
				do := dstOff + x*4
				dst.Pix[do+0] = uint8(r >> 8)
				dst.Pix[do+1] = uint8(g >> 8)
				dst.Pix[do+2] = uint8(bl >> 8)
				dst.Pix[do+3] = uint8(a >> 8)
			}
		}
	}

	paperdollDownscaleMu.Lock()
	paperdollDownscaleCache[key] = dst
	paperdollDownscaleMu.Unlock()
	return dst
}

func cachedVRMAvatarCPU() (*toonchar.VRMAvatar, error) {
	sharedVRMAvatarOnce.Do(func() {
		raw, err := embeddedModelsFS.ReadFile("assets/models/aeloria_hero.glb")
		if err != nil {
			sharedVRMAvatarErr = err
			return
		}
		sharedVRMAvatar, sharedVRMAvatarErr = toonchar.LoadVRMAvatarBytes(raw)
	})
	return sharedVRMAvatar, sharedVRMAvatarErr
}

func (r *paperdollRenderer) ready() bool {
	return r != nil && r.charPipe != nil && r.camera != nil && r.vrmAvatar != nil && r.vrmAnim != nil && r.vrmPalette != nil && r.vrmPalette.Valid()
}

func (r *paperdollRenderer) setup(cx *core.Scope, dev *gpu.Device, avatarPath string) error {
	r.cx = cx
	r.startTime = time.Now()
	r.lastDrawAt = r.startTime

	cam, err := render3d.NewCameraBuffer(cx, dev)
	if err != nil {
		return fmt.Errorf("paperdoll camera: %w", err)
	}
	defaults, err := render3d.NewMaterialDefaults(cx, dev, render3d.MaterialDefaultsOptions{Retained: true})
	if err != nil {
		return fmt.Errorf("paperdoll defaults: %w", err)
	}
	sampleCount := render3d.ClampSampleCount(dev, 4)
	charPipe, err := toonchar.NewRenderer(cx, dev, toonchar.RendererOptions{
		Label:           "aether.paperdoll.char",
		CameraLayout:    cam.Layout(),
		ColorFormat:     dev.SurfaceFormat(),
		DepthFormat:     gpu.FormatDepth24Plus,
		SampleCount:     sampleCount,
		InitialCapacity: 12,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("paperdoll toon renderer: %w", err)
	}
	if wps, err := newParticleSystem3DWithSamples(cx, dev, cam.Layout(), dev.SurfaceFormat(), gpu.FormatDepth24Plus, sampleCount); err == nil {
		r.weaponPS = wps
	}
	animeRampTex, err := render3d.UploadTexture(cx, dev,
		cachedPaperdollRampImg(),
		render3d.TextureUpload{Label: "paperdoll.anime.ramp", SRGB: true, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("paperdoll anime ramp: %w", err)
	}

	r.charPipe = charPipe
	r.camera = cam
	r.defaults = defaults
	r.animeRampTex = animeRampTex
	r.vrmMatCache = make(map[appearanceKey][]*render3d.GPUToonMaterial)
	r.vrmWardrobeMats = make(map[uint64]*vrmWardrobeMatSet)

	// Upload sanctuary marble & gold studio pedestal rendered via the same charPipe cel-shader.
	if pm, err := render3d.UploadSkinnedMesh(cx, dev, toonchar.BuildStudioPedestalMesh(), render3d.MeshUpload{
		Label:    "paperdoll.pedestal",
		Retained: true,
	}); err == nil {
		r.pedestalMesh = pm
		pedPal, err := render3d.NewGPUSkinPalette(cx, dev, render3d.SkinPaletteOptions{
			Label:    "paperdoll.pedestal.skin",
			Retained: true,
		})
		if err == nil {
			r.pedestalPalette = pedPal
		}
		pedTex, _ := render3d.UploadTexture(cx, dev, toonchar.BuildStudioPedestalTexture(), render3d.TextureUpload{
			Label:    "paperdoll.pedestal.tex",
			SRGB:     true,
			Mipmaps:  true,
			Retained: true,
		})
		pedMatDef := render3d.DefaultToonMaterial()
		pedMatDef.BaseColorFactor = [4]float32{1, 1, 1, 1}
		pedMatDef.BaseColorTexture = pedTex
		pedMatDef.RampTexture = animeRampTex
		pedMatDef.ShadowColor = [3]float32{0.62, 0.66, 0.80}
		pedMatDef.RimColor = [3]float32{0.86, 0.74, 0.44}
		pedMatDef.RimThreshold = 0.62
		pedMatDef.SpecularColor = [3]float32{0.35, 0.34, 0.30}
		pedMatDef.OutlineWidth = 0
		if pmat, err := charPipe.NewMaterial(cx, dev, defaults, pedMatDef, "paperdoll.pedestal.mat"); err == nil {
			r.pedestalMat = pmat
		}
	}

	av, err := cachedVRMAvatarCPU()
	if err != nil || av == nil {
		return fmt.Errorf("paperdoll load VRM hero: %w", err)
	}
	r.vrmAvatar = av
	r.vrmAnim = toonchar.NewVRMAnimator(av.Rig)
	r.vrmMeshes = make([]*render3d.GPUSkinnedMesh, len(av.Parts))
	r.vrmTextures = make([]*render3d.GPUTexture, len(av.Parts))
	r.vrmTintTextures = make([]*render3d.GPUTexture, len(av.Parts))
	wardrobeCPU := cachedVRMWardrobeCPU(av)
	hasWardrobeOutfits := wardrobeCPU != nil && len(wardrobeCPU.outfits) > 0
	for i, part := range av.Parts {
		// Skip uploading base VRM body/clothes meshes & textures that are always replaced by CC0 wardrobe outfits.
		if hasWardrobeOutfits && (part.Role == toonchar.VRMPartSkin || part.Role == toonchar.VRMPartTop || part.Role == toonchar.VRMPartSkirt || part.Role == toonchar.VRMPartShoes) {
			continue
		}
		mesh, err := render3d.UploadSkinnedMesh(cx, dev, part.Mesh, render3d.MeshUpload{
			Label:    fmt.Sprintf("paperdoll.vrm.mesh.%d", i),
			Retained: true,
		})
		if err != nil {
			return fmt.Errorf("paperdoll upload VRM mesh %d: %w", i, err)
		}
		r.vrmMeshes[i] = mesh
		if part.Albedo != nil {
			maxDim := 1024
			if part.Role == toonchar.VRMPartFaceDecal {
				maxDim = 512
			}
			tex, err := render3d.UploadTexture(cx, dev, cachedDownscaledRGBA(part.Albedo, maxDim), render3d.TextureUpload{
				Label:    fmt.Sprintf("paperdoll.vrm.tex.%d", i),
				SRGB:     true,
				Mipmaps:  true,
				Retained: true,
			})
			if err != nil {
				return fmt.Errorf("paperdoll upload VRM tex %d: %w", i, err)
			}
			r.vrmTextures[i] = tex
		}
	}
	vpal, err := render3d.NewGPUSkinPalette(cx, dev, render3d.SkinPaletteOptions{
		Label:    "paperdoll.vrm.skin",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("paperdoll VRM skin palette: %w", err)
	}
	r.vrmPalette = vpal
	r.vrmWardrobe = newVRMWardrobeGPUMeshes(cx, dev, charPipe, defaults, animeRampTex, av, 0, true, 1024, "pd.wardrobe")

	// A bad -avatar file falls back to the default paperdoll model (the 3D world renderer logs the reason).
	if customAv, _ := loadOptionalAvatar(avatarPath); customAv != nil {
		rigBundle, err := toonchar.NewAnimeRig()
		if err != nil {
			return fmt.Errorf("paperdoll custom avatar rig: %w", err)
		}
		pal, err := render3d.NewGPUSkinPalette(cx, dev, render3d.SkinPaletteOptions{
			Label:    "paperdoll.custom.skin",
			Retained: true,
		})
		if err != nil {
			return fmt.Errorf("paperdoll custom avatar skin palette: %w", err)
		}
		if r.customAvatarMesh, err = render3d.UploadSkinnedMesh(cx, dev, customAv.Mesh, render3d.MeshUpload{Label: "paperdoll.custom.avatar", Retained: true}); err != nil {
			return fmt.Errorf("paperdoll upload custom avatar: %w", err)
		}
		var avTex *render3d.GPUTexture
		if customAv.Albedo != nil {
			if avTex, err = render3d.UploadTexture(cx, dev, customAv.Albedo, render3d.TextureUpload{Label: "paperdoll.custom.avatar.tex", SRGB: true, Retained: true}); err != nil {
				return fmt.Errorf("paperdoll custom avatar tex: %w", err)
			}
		}
		if r.customAvatarMat, err = r.makeCharMat(dev, "paperdoll.custom.avatar.mat", [3]float32{1, 1, 1}, avTex, 0.0016); err != nil {
			return fmt.Errorf("paperdoll custom avatar mat: %w", err)
		}
		r.avatarClips = customAv.Clips
		r.animator = toonchar.NewAnimator(rigBundle)
		r.palette = pal
	}
	return nil
}

func (r *paperdollRenderer) makeCharMat(dev *gpu.Device, label string, base [3]float32, tex *render3d.GPUTexture, outline float32) (*render3d.GPUToonMaterial, error) {
	m := render3d.DefaultToonMaterial()
	m.BaseColorFactor = [4]float32{base[0], base[1], base[2], 1}
	m.BaseColorTexture = tex
	m.RampTexture = r.animeRampTex
	m.SpecularColor = [3]float32{0.16, 0.18, 0.22}
	m.SpecularThreshold = 0.78
	m.RimColor = [3]float32{0.24, 0.42, 0.66}
	m.RimThreshold = 0.76
	m.OutlineColor = [4]float32{0.16, 0.12, 0.20, 1}
	m.OutlineWidth = outline
	m.OutlineClipSpace = outline > 0
	return r.charPipe.NewMaterial(r.cx, dev, r.defaults, m, label)
}

func (r *paperdollRenderer) resolveVRMStudioMats(dev *gpu.Device, classIdx, gender uint8, ap protocol.Appearance, wear vrmWearSpec) ([]*render3d.GPUToonMaterial, error) {
	ap = ap.Normalize()
	key := appearanceKey{classIdx: classIdx % 8, gender: gender % 2, ap: ap}
	if mats, ok := r.vrmMatCache[key]; ok {
		return mats, nil
	}
	hairRGB := hexToRGB3(wear.hairHex)
	eyeRGB := hexToRGB3(wear.eyeHex)
	topRGB := hexToRGB3(wear.topHex)
	skirtRGB := hexToRGB3(wear.skirtHex)
	shoeRGB := hexToRGB3(wear.shoeHex)
	mats := make([]*render3d.GPUToonMaterial, len(r.vrmAvatar.Parts))
	ensureTintTex := func(i int, part toonchar.VRMPart) *render3d.GPUTexture {
		if r.vrmTintTextures[i] != nil {
			return r.vrmTintTextures[i]
		}
		if part.TintAlbedo == nil {
			return r.vrmTextures[i]
		}
		if ttex, err := render3d.UploadTexture(r.cx, dev, cachedDownscaledRGBA(part.TintAlbedo, 512), render3d.TextureUpload{
			Label:    fmt.Sprintf("paperdoll.vrm.tint.%d", i),
			SRGB:     true,
			Mipmaps:  false,
			Retained: true,
		}); err == nil {
			r.vrmTintTextures[i] = ttex
			return ttex
		}
		return r.vrmTextures[i]
	}
	for i, part := range r.vrmAvatar.Parts {
		if r.vrmMeshes[i] == nil {
			continue
		}
		tint := [3]float32{1, 1, 1}
		tex := r.vrmTextures[i]
		switch part.Role {
		case toonchar.VRMPartHair:
			if wear.hairHex != 0xffffff {
				tint = hairRGB
				tex = ensureTintTex(i, part)
			}
		case toonchar.VRMPartIris:
			if wear.eyeHex != 0xffffff {
				tint = eyeRGB
				tex = ensureTintTex(i, part)
			}
		case toonchar.VRMPartTop:
			tint = topRGB
		case toonchar.VRMPartSkirt:
			tint = skirtRGB
		case toonchar.VRMPartShoes:
			tint = shoeRGB
		}
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{tint[0], tint[1], tint[2], 1}
		m.BaseColorTexture = tex
		m.RampTexture = r.animeRampTex
		m.ShadowColor = [3]float32{0.84, 0.85, 0.92}
		m.SpecularColor = [3]float32{0, 0, 0}
		m.RimColor = [3]float32{0.20, 0.26, 0.38}
		m.RimThreshold = 0.80
		outlineW := float32(0.0009)
		if part.NoOutline || part.Role == toonchar.VRMPartHair {
			outlineW = 0
		}
		m.OutlineColor = [4]float32{0.20, 0.17, 0.28, 1}
		m.OutlineWidth = outlineW
		m.OutlineClipSpace = outlineW > 0
		if part.FlatFace {
			m.ShadowColor = [3]float32{0.93, 0.88, 0.90}
			m.RimColor = [3]float32{0.10, 0.12, 0.16}
		}
		gm, err := r.charPipe.NewMaterial(r.cx, dev, r.defaults, m, fmt.Sprintf("pd.vrm.mat.%d", i))
		if err != nil {
			return nil, err
		}
		mats[i] = gm
	}
	r.vrmMatCache[key] = mats
	return mats, nil
}

func (r *paperdollRenderer) draw(frame *gpu.Frame, classIdx, gender uint8, ap protocol.Appearance, gearVis uint16, equipped *[protocol.EquipSlots]string, yaw, zoom float32, now time.Time) error {
	if !r.ready() {
		return nil
	}
	dev := frame.Device()
	w, h := frame.Size()
	if w <= 8 || h <= 8 {
		return nil
	}

	// Cap idle paperdoll animation to ~30fps; orbit/zoom/outfit/gear changes render immediately!
	ap = ap.Normalize()
	var eqVal [protocol.EquipSlots]string
	hasEq := equipped != nil
	if hasEq {
		eqVal = *equipped
	}
	if r.frames > 0 && yaw == r.lastYaw && zoom == r.lastZoom && gearVis == r.lastGearVis && ap == r.lastAp &&
		hasEq == r.hasLastEquipped && (!hasEq || eqVal == r.lastEquipped) && now.Sub(r.lastDrawAt) < 32*time.Millisecond {
		return nil
	}

	dt := now.Sub(r.lastDrawAt)
	if dt <= 0 || dt > 120*time.Millisecond {
		dt = 16 * time.Millisecond
	}
	r.lastDrawAt = now
	r.lastYaw = yaw
	r.lastZoom = zoom
	r.lastGearVis = gearVis
	r.lastAp = ap
	r.hasLastEquipped = hasEq
	r.lastEquipped = eqVal
	elapsedSec := float32(now.Sub(r.startTime).Seconds())
	bodyScale := toonchar.BodyScaleFactor(ap.BodyScale)
	dist := zoom
	if dist < 1.55 {
		dist = 1.55
	}
	if dist > 4.8 {
		dist = 4.8
	}
	focusY := float32(0.88) * bodyScale
	if dist < 2.25 {
		t := (2.25 - dist) / (2.25 - 1.55)
		focusY = (0.88 + 0.42*t) * bodyScale
	}

	pdCam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, 0.50, float32(w)/float32(h), 0.1, 30.0)
	orbit := scene3d.NewOrbitController(math3d.Vec3{Y: focusY}, dist*1.16)
	orbit.SetAngles(yaw, 0.05)
	orbit.Apply(pdCam)
	r.camera.WriteCamera(pdCam)

	worldMat := math3d.Scale(math3d.Vec3{X: bodyScale, Y: bodyScale, Z: bodyScale})
	wear := buildWearSpec(classIdx, ap, gearVis, equipped, false, -1)

	var draws []toonchar.Draw
	if r.customAvatarMesh != nil && r.customAvatarMat != nil {
		state := toonchar.AnimState{Time: elapsedSec}
		joints, _, _ := r.animator.Evaluate(state, worldMat, dt)
		joints = r.avatarClips.Palette(joints, state, dt)
		if offset, data := r.avatarClips.MorphUpdate(); len(data) > 0 {
			dev.WriteBuffer(r.customAvatarMesh.VertexBuffer(), offset, data)
		}
		if err := r.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
			return err
		}
		draws = []toonchar.Draw{{Mesh: r.customAvatarMesh, Material: r.customAvatarMat, SkinPalette: r.palette}}
	} else {
		vrmScale := bodyScale * 1.04
		vrmWorld := math3d.Scale(math3d.Vec3{X: vrmScale, Y: vrmScale, Z: vrmScale})
		joints := r.vrmAnim.Update(dt, vrmWorld, toonchar.AnimState{
			Time:    elapsedSec,
			Weapon:  toonchar.WeaponStanceForKind(wear.weaponKind),
			Offhand: toonchar.OffhandStanceForKind(wear.offhandKind),
		})
		if err := r.vrmPalette.Update(dev, joints); err != nil {
			return err
		}
		mats, err := r.resolveVRMStudioMats(dev, classIdx, gender, ap, wear)
		if err != nil {
			return err
		}
		draws = make([]toonchar.Draw, 0, len(r.vrmAvatar.Parts)+8)
		// Ground the heroine on a sculpted sanctuary dais pedestal.
		if r.pedestalMesh != nil && r.pedestalMat != nil && r.pedestalPalette != nil && r.pedestalPalette.Valid() {
			var pedJoints [toonchar.VRMJointCount]math3d.Mat4
			for i := range pedJoints {
				pedJoints[i] = vrmWorld
			}
			if err := r.pedestalPalette.Update(dev, pedJoints[:]); err == nil {
				draws = append(draws, toonchar.Draw{
					Mesh:        r.pedestalMesh,
					Material:    r.pedestalMat,
					SkinPalette: r.pedestalPalette,
				})
			}
		}
		replaceModernClothes := r.vrmWardrobe != nil && len(r.vrmWardrobe.outfitPartsFor(wear.outfitModel)) > 0
		for i, part := range r.vrmAvatar.Parts {
			if replaceModernClothes && (part.Role == toonchar.VRMPartSkin || part.Role == toonchar.VRMPartTop || part.Role == toonchar.VRMPartSkirt || part.Role == toonchar.VRMPartShoes) {
				continue
			}
			if r.vrmMeshes[i] == nil || mats[i] == nil {
				continue
			}
			draws = append(draws, toonchar.Draw{
				Mesh:        r.vrmMeshes[i],
				Material:    mats[i],
				SkinPalette: r.vrmPalette,
				FlatFace:    part.FlatFace,
				HairHalo:    part.Role == toonchar.VRMPartHair,
			})
		}
		if r.vrmWardrobe != nil {
			wMats := resolveVRMWardrobeMats(r.cx, dev, r.charPipe, r.defaults, r.animeRampTex, r.vrmWardrobe, r.vrmWardrobeMats, wear, 0.0009, "pd.wardrobe")
			draws = appendVRMWardrobeDraws(draws, r.vrmWardrobe, wMats, r.vrmPalette, wear, false, nil)
			if r.weaponPS != nil {
				wMid, wTip, wRad, hasW := r.vrmWardrobe.weaponWorldPoints(wear.weaponKind, joints)
				oPos, hasO := r.vrmWardrobe.offhandWorldPoint(wear.offhandKind, joints)
				enh := max(uint8(2), r.weaponEnhance)
				r.weaponPS.UpdatePeerWeaponPose(netplay.PeerID(1), wear.weaponKind, wear.offhandKind, enh, r.weaponEnchant, wMid, wTip, wRad, hasW, oPos, hasO)
				if basis, ok := render3d.NewCameraBasis(pdCam.ViewMatrix(), pdCam.ProjMatrix()); ok {
					r.weaponPS.StepAndUploadPedestalOnly(dev, dt, math3d.Vec3{}, netplay.PeerID(1), basis.Right, basis.Up, false)
				}
			}
		}
	}

	studioLight := render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: math3d.Vec3{X: -0.32, Y: -0.46, Z: -0.82}.Norm(),
			Color:     math3d.Vec3{X: 1.0, Y: 0.99, Z: 0.96},
			Intensity: 1.18,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.56, Y: 0.62, Z: 0.78},
			Intensity: 0.98,
		},
	}

	r.charPipe.Begin()
	pass := frame.BeginRenderPass(gpu.RenderPassDesc{
		Label: "aether.paperdoll.studio",
		ColorAttachments: []gpu.ColorAttachment{{
			LoadOp:     gpu.LoadClear,
			StoreOp:    gpu.StoreStore,
			ClearColor: core.RGB(0xC6D8EC),
		}},
		DepthStencil: &gpu.DepthStencilAttachment{
			DepthLoadOp:  gpu.LoadClear,
			ClearDepth:   1.0,
			DepthStoreOp: gpu.StoreStore,
		},
	})
	if err := r.charPipe.Draw(dev, pass, r.camera.BindGroup(), studioLight, draws...); err != nil {
		pass.End()
		return err
	}
	if r.weaponPS != nil {
		r.weaponPS.DrawAlpha(pass, r.camera.BindGroup())
		r.weaponPS.DrawAdditive(pass, r.camera.BindGroup())
	}
	pass.End()
	frame.Submit()
	r.frames++
	return nil
}
