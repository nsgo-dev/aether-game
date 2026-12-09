package main

import (
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// paperdollRenderer drives the dedicated embedded gpu.View inside the Character
// Window's center 3D model box. Because it owns its own CAMetalLayer/surface
// child of the Character Window, dragging the window moves the 3D studio
// atomically with zero lag, zero tearing, and a guaranteed pitch-black backdrop.
type paperdollCPULook struct {
	meshes    toonchar.CharacterMeshes
	outfitImg *image.NRGBA
	hairImg   *image.NRGBA
	faceImg   *image.NRGBA
}

var (
	paperdollCacheMu   sync.Mutex
	paperdollRigCache  *toonchar.RigBundle
	paperdollRampImg   *image.NRGBA
	paperdollSDFImg    *image.NRGBA
	paperdollLookCache = make(map[appearanceKey]paperdollCPULook)
)

func cachedPaperdollSharedCPU() (*toonchar.RigBundle, *image.NRGBA, *image.NRGBA, error) {
	paperdollCacheMu.Lock()
	defer paperdollCacheMu.Unlock()
	if paperdollRigCache == nil {
		rig, err := toonchar.NewAnimeRig()
		if err != nil {
			return nil, nil, nil, err
		}
		paperdollRigCache = rig
	}
	if paperdollRampImg == nil {
		paperdollRampImg = toonchar.AnimeRampImage([3]float32{0.58, 0.60, 0.78}, [3]float32{0.96, 0.84, 0.80})
	}
	if paperdollSDFImg == nil {
		paperdollSDFImg = toonchar.FaceSDFImage()
	}
	return paperdollRigCache, paperdollRampImg, paperdollSDFImg, nil
}

func cachedPaperdollCPULook(rig *toonchar.RigBundle, key appearanceKey) paperdollCPULook {
	paperdollCacheMu.Lock()
	if cached, ok := paperdollLookCache[key]; ok {
		paperdollCacheMu.Unlock()
		return cached
	}
	paperdollCacheMu.Unlock()

	cm := toonchar.BuildCharacterMeshesForAppearance(rig, key.classIdx, key.gender, key.ap)
	outfitImg := toonchar.AnimeOutfitAlbedoImage(key.classIdx)
	if key.ap.OutfitColor != 0 {
		outfitImg = toonchar.AnimeOutfitAlbedoImageCustom(key.classIdx, key.ap.OutfitColor)
	}
	hairImg := toonchar.AnimeHairAlbedoImage(toonchar.HairPalettes[key.ap.HairColor].RGB)
	faceImg := toonchar.AnimeFaceAlbedoImageCustom(key.gender, key.ap)
	look := paperdollCPULook{
		meshes:    cm,
		outfitImg: outfitImg,
		hairImg:   hairImg,
		faceImg:   faceImg,
	}

	paperdollCacheMu.Lock()
	paperdollLookCache[key] = look
	paperdollCacheMu.Unlock()
	return look
}

type paperdollRenderer struct {
	cx           *core.Scope
	charPipe     *toonchar.Renderer
	envPipe      *toonchar.EnvRenderer
	shadowMap    *render3d.DirectionalShadowMap
	camera       *render3d.CameraBuffer
	defaults     *render3d.MaterialDefaults
	rigBundle    *toonchar.RigBundle
	animeRampTex *render3d.GPUTexture
	faceSDFTex   *render3d.GPUTexture

	animator *toonchar.Animator
	palette  *render3d.GPUSkinPalette

	// VRM 1.0 VRoid anime hero assets + bone-attached 3D gear/costume studio assets.
	vrmAvatar    *toonchar.VRMAvatar
	vrmAnim      *toonchar.VRMAnimator
	vrmMeshes    []*render3d.GPUSkinnedMesh
	vrmTextures  []*render3d.GPUTexture
	vrmPalette   *render3d.GPUSkinPalette
	vrmMatCache  map[appearanceKey][]*render3d.GPUToonMaterial
	outfitEnv    map[uint64]*outfitEnvMatSet
	gearMeshes   gearAttachmentMeshes
	matWood      *toonchar.EnvMaterial
	matIvory     *toonchar.EnvMaterial
	matBlade     *toonchar.EnvMaterial
	matFrost     *toonchar.EnvMaterial
	matAstral    *toonchar.EnvMaterial

	hasLook    bool
	lookKey    appearanceKey
	lookAssets classGPUAssets

	customAvatarMesh *render3d.GPUSkinnedMesh
	customAvatarMat  *render3d.GPUToonMaterial

	startTime   time.Time
	lastDrawAt  time.Time
	lastYaw     float32
	lastZoom    float32
	lastGearVis uint16
	lastAp      protocol.Appearance
	frames      int
}

var (
	sharedVRMAvatarOnce sync.Once
	sharedVRMAvatar     *toonchar.VRMAvatar
	sharedVRMAvatarErr  error
)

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
	return r != nil && r.charPipe != nil && r.camera != nil && r.animator != nil && r.palette != nil && r.palette.Valid()
}

func (r *paperdollRenderer) setup(cx *core.Scope, dev *gpu.Device, avatarPath string) error {
	r.cx = cx
	r.startTime = time.Now()
	r.lastDrawAt = r.startTime
	r.hasLook = false

	cam, err := render3d.NewCameraBuffer(cx, dev)
	if err != nil {
		return fmt.Errorf("paperdoll camera: %w", err)
	}
	defaults, err := render3d.NewMaterialDefaults(cx, dev, render3d.MaterialDefaultsOptions{Retained: true})
	if err != nil {
		return fmt.Errorf("paperdoll defaults: %w", err)
	}
	charPipe, err := toonchar.NewRenderer(cx, dev, toonchar.RendererOptions{
		Label:           "aether.paperdoll.char",
		CameraLayout:    cam.Layout(),
		ColorFormat:     dev.SurfaceFormat(),
		DepthFormat:     gpu.FormatDepth24Plus,
		InitialCapacity: 12,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("paperdoll toon renderer: %w", err)
	}
	rigBundle, rampImg, sdfImg, err := cachedPaperdollSharedCPU()
	if err != nil {
		return fmt.Errorf("paperdoll anime rig: %w", err)
	}
	animeRampTex, err := render3d.UploadTexture(cx, dev,
		rampImg,
		render3d.TextureUpload{Label: "paperdoll.anime.ramp", SRGB: true, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("paperdoll anime ramp: %w", err)
	}
	faceSDFTex, err := render3d.UploadTexture(cx, dev,
		sdfImg,
		render3d.TextureUpload{Label: "paperdoll.face.sdf", SRGB: false, Retained: true},
	)
	if err != nil {
		return fmt.Errorf("paperdoll face sdf: %w", err)
	}
	pal, err := render3d.NewGPUSkinPalette(cx, dev, render3d.SkinPaletteOptions{
		Label:    "paperdoll.skin",
		Retained: true,
	})
	if err != nil {
		return fmt.Errorf("paperdoll skin palette: %w", err)
	}

	r.charPipe = charPipe
	r.camera = cam
	r.defaults = defaults
	r.rigBundle = rigBundle
	r.animeRampTex = animeRampTex
	r.faceSDFTex = faceSDFTex
	r.animator = toonchar.NewAnimator(rigBundle)
	r.palette = pal
	r.vrmMatCache = make(map[appearanceKey][]*render3d.GPUToonMaterial)
	r.outfitEnv = make(map[uint64]*outfitEnvMatSet)

	// Setup compact EnvRenderer + primitive meshes so 3D crown/pauldrons/cloak/weapons
	// render live inside the Character Window's 3D studio viewport identically to the world.
	shadowOpts := render3d.DefaultShadowMapOptions()
	shadowOpts.Resolution = 64
	shadowOpts.MaxCasters = 1
	shadowOpts.Retained = true
	if sm, err := render3d.NewDirectionalShadowMap(cx, dev, shadowOpts); err == nil {
		if ep, err := toonchar.NewEnvRenderer(cx, dev, toonchar.EnvRendererOptions{
			Label:           "aether.paperdoll.env",
			CameraLayout:    cam.Layout(),
			ShadowLayout:    sm.Layout(),
			ColorFormat:     dev.SurfaceFormat(),
			DepthFormat:     gpu.FormatDepth24Plus,
			InitialCapacity: 48,
			Retained:        true,
		}); err == nil {
			r.shadowMap = sm
			r.envPipe = ep
			upMesh := func(lbl string, m render3d.Mesh) *render3d.GPUMesh {
				gm, _ := render3d.UploadMesh(cx, dev, m, render3d.MeshUpload{Label: lbl, Retained: true})
				return gm
			}
			r.gearMeshes = gearAttachmentMeshes{
				box:      upMesh("pd.box", unitCubeMesh()),
				crystal:  upMesh("pd.crystal", crystalObeliskMesh()),
				thinRing: upMesh("pd.ring", torusMesh(1.0, 0.032, 24, 8)),
				sphere:   upMesh("pd.sphere", unitSphereMesh(10, 14)),
				cone:     upMesh("pd.cone", frustumMesh(0.55, 0.02, 1.0, 10, 1)),
			}
			mkEnv := func(lbl string, col [3]float32, em float32) *toonchar.EnvMaterial {
				m, _ := ep.NewMaterial(cx, dev, defaults, toonchar.EnvMaterialDesc{
					BaseColor:    [4]float32{col[0], col[1], col[2], 1},
					ShadowColor:  [3]float32{col[0] * 0.65, col[1] * 0.65, col[2] * 0.72},
					SpecStrength: 0.35,
					RimColor:     [3]float32{0.85, 0.90, 1.0},
					RimPower:     3.2,
					Emissive:     em,
					FogStrength:  0.0,
				}, lbl)
				return m
			}
			r.matWood = mkEnv("pd.wood", [3]float32{0.46, 0.28, 0.16}, 0.05)
			r.matIvory = mkEnv("pd.ivory", [3]float32{0.96, 0.94, 0.89}, 0.12)
			r.matBlade = mkEnv("pd.blade", [3]float32{0.78, 0.88, 0.96}, 0.20)
			r.matFrost = mkEnv("pd.frost", [3]float32{0.52, 0.90, 1.0}, 0.65)
			r.matAstral = mkEnv("pd.astral", [3]float32{0.76, 0.52, 1.0}, 0.65)
		}
	}

	if av, err := cachedVRMAvatarCPU(); err == nil && av != nil {
		r.vrmAvatar = av
		r.vrmAnim = toonchar.NewVRMAnimator(av.Rig)
		r.vrmMeshes = make([]*render3d.GPUSkinnedMesh, len(av.Parts))
		r.vrmTextures = make([]*render3d.GPUTexture, len(av.Parts))
		okAll := true
		for i, part := range av.Parts {
			mesh, err := render3d.UploadSkinnedMesh(cx, dev, part.Mesh, render3d.MeshUpload{
				Label:    fmt.Sprintf("paperdoll.vrm.mesh.%d", i),
				Retained: true,
			})
			if err != nil {
				okAll = false
				break
			}
			r.vrmMeshes[i] = mesh
			if part.Albedo != nil {
				tex, err := render3d.UploadTexture(cx, dev, part.Albedo, render3d.TextureUpload{
					Label:    fmt.Sprintf("paperdoll.vrm.tex.%d", i),
					SRGB:     true,
					Retained: true,
				})
				if err != nil {
					okAll = false
					break
				}
				r.vrmTextures[i] = tex
			}
		}
		if okAll {
			if vpal, err := render3d.NewGPUSkinPalette(cx, dev, render3d.SkinPaletteOptions{
				Label:    "paperdoll.vrm.skin",
				Retained: true,
			}); err == nil {
				r.vrmPalette = vpal
			}
		}
	}

	if avatarPath != "" {
		av, err := toonchar.LoadCustomAvatarGLB(avatarPath)
		if err != nil {
			return fmt.Errorf("paperdoll custom avatar: %w", err)
		}
		if r.customAvatarMesh, err = render3d.UploadSkinnedMesh(cx, dev, av.Mesh, render3d.MeshUpload{Label: "paperdoll.custom.avatar", Retained: true}); err != nil {
			return fmt.Errorf("paperdoll upload custom avatar: %w", err)
		}
		var avTex *render3d.GPUTexture
		if av.Albedo != nil {
			if avTex, err = render3d.UploadTexture(cx, dev, av.Albedo, render3d.TextureUpload{Label: "paperdoll.custom.avatar.tex", SRGB: true, Retained: true}); err != nil {
				return fmt.Errorf("paperdoll custom avatar tex: %w", err)
			}
		}
		if r.customAvatarMat, err = r.makeCharMat(dev, "paperdoll.custom.avatar.mat", [3]float32{1, 1, 1}, avTex, 0.0016); err != nil {
			return fmt.Errorf("paperdoll custom avatar mat: %w", err)
		}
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

func (r *paperdollRenderer) resolveLook(dev *gpu.Device, classIdx, gender uint8, ap protocol.Appearance) (classGPUAssets, error) {
	cls := classIdx % 3
	gen := gender % 2
	ap = ap.Normalize()
	key := appearanceKey{classIdx: cls, gender: gen, ap: ap}
	if r.hasLook && r.lookKey == key {
		return r.lookAssets, nil
	}

	accentCols := [3][3]float32{
		{0.18, 0.20, 0.30},
		{0.34, 0.28, 0.24},
		{0.20, 0.16, 0.34},
	}
	weaponCols := [3][3]float32{
		{0.86, 0.74, 0.36},
		{0.30, 0.84, 0.60},
		{0.92, 0.66, 0.90},
	}

	cpuLook := cachedPaperdollCPULook(r.rigBundle, key)
	cm := cpuLook.meshes
	var ca classGPUAssets
	var err error
	if ca.bodyMesh, err = render3d.UploadSkinnedMesh(r.cx, dev, cm.Body, render3d.MeshUpload{Label: "pd.body", Retained: true}); err != nil {
		return ca, err
	}
	if ca.skinMesh, err = render3d.UploadSkinnedMesh(r.cx, dev, cm.Skin, render3d.MeshUpload{Label: "pd.skin", Retained: true}); err != nil {
		return ca, err
	}
	if ca.accentsMesh, err = render3d.UploadSkinnedMesh(r.cx, dev, cm.Accents, render3d.MeshUpload{Label: "pd.accents", Retained: true}); err != nil {
		return ca, err
	}
	if ca.hairMesh, err = render3d.UploadSkinnedMesh(r.cx, dev, cm.Hair, render3d.MeshUpload{Label: "pd.hair", Retained: true}); err != nil {
		return ca, err
	}
	if ca.faceMesh, err = render3d.UploadSkinnedMesh(r.cx, dev, cm.Face, render3d.MeshUpload{Label: "pd.face", Retained: true}); err != nil {
		return ca, err
	}
	if ca.weaponMesh, err = render3d.UploadSkinnedMesh(r.cx, dev, cm.Weapon, render3d.MeshUpload{Label: "pd.weapon", Retained: true}); err != nil {
		return ca, err
	}

	outfitTex, err := render3d.UploadTexture(r.cx, dev, cpuLook.outfitImg, render3d.TextureUpload{Label: "pd.outfit.tex", SRGB: true, Retained: true})
	if err != nil {
		return ca, err
	}
	hairTex, err := render3d.UploadTexture(r.cx, dev, cpuLook.hairImg, render3d.TextureUpload{Label: "pd.hair.tex", SRGB: true, Retained: true})
	if err != nil {
		return ca, err
	}
	faceTex, err := render3d.UploadTexture(r.cx, dev, cpuLook.faceImg, render3d.TextureUpload{Label: "pd.face.tex", SRGB: true, Retained: true})
	if err != nil {
		return ca, err
	}

	if ca.bodyMat, err = r.makeCharMat(dev, "pd.body.mat", [3]float32{1, 1, 1}, outfitTex, 0.0018); err != nil {
		return ca, err
	}
	if ca.skinMat, err = r.makeCharMat(dev, "pd.skin.mat", toonchar.SkinPalettes[ap.SkinTone].MatRGB, nil, 0.0014); err != nil {
		return ca, err
	}
	if ca.accentsMat, err = r.makeCharMat(dev, "pd.accents.mat", accentCols[cls], nil, 0.0018); err != nil {
		return ca, err
	}
	if ca.hairMat, err = r.makeCharMat(dev, "pd.hair.mat", [3]float32{1, 1, 1}, hairTex, 0.0018); err != nil {
		return ca, err
	}
	if ca.weaponMat, err = r.makeCharMat(dev, "pd.weapon.mat", weaponCols[cls], nil, 0.0016); err != nil {
		return ca, err
	}

	faceDef := render3d.DefaultToonMaterial()
	faceDef.BaseColorFactor = [4]float32{1, 1, 1, 1}
	faceDef.BaseColorTexture = faceTex
	faceDef.RampTexture = r.faceSDFTex
	faceDef.ShadowColor = [3]float32{0.78, 0.68, 0.72}
	faceDef.RimColor = [3]float32{0.20, 0.34, 0.48}
	faceDef.RimThreshold = 0.82
	faceDef.OutlineColor = [4]float32{0.20, 0.14, 0.18, 1}
	faceDef.OutlineWidth = 0.0014
	faceDef.OutlineClipSpace = true
	if ca.faceMat, err = r.charPipe.NewMaterial(r.cx, dev, r.defaults, faceDef, "pd.face.mat"); err != nil {
		return ca, err
	}

	r.lookKey = key
	r.lookAssets = ca
	r.hasLook = true
	return ca, nil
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
	for i, part := range r.vrmAvatar.Parts {
		tint := [3]float32{1, 1, 1}
		switch part.Role {
		case toonchar.VRMPartHair:
			tint = hairRGB
		case toonchar.VRMPartIris:
			tint = eyeRGB
		case toonchar.VRMPartTop:
			tint = topRGB
		case toonchar.VRMPartSkirt:
			tint = skirtRGB
		case toonchar.VRMPartShoes:
			tint = shoeRGB
		}
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{tint[0], tint[1], tint[2], 1}
		m.BaseColorTexture = r.vrmTextures[i]
		m.RampTexture = r.animeRampTex
		m.ShadowColor = [3]float32{0.80, 0.78, 0.86}
		m.SpecularColor = [3]float32{0.20, 0.22, 0.28}
		m.SpecularThreshold = 0.80
		m.RimColor = [3]float32{0.34, 0.56, 0.88}
		m.RimThreshold = 0.72
		m.OutlineColor = [4]float32{0.18, 0.14, 0.24, 1}
		m.OutlineWidth = 0
		m.OutlineClipSpace = false
		if part.FlatFace {
			m.ShadowColor = [3]float32{0.92, 0.86, 0.88}
			m.RimColor = [3]float32{0.14, 0.16, 0.22}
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

func (r *paperdollRenderer) resolveOutfitEnvMats(dev *gpu.Device, wear vrmWearSpec) *outfitEnvMatSet {
	key := (uint64(wear.cloakHex) << 32) ^ (uint64(wear.trimHex) << 16) ^ uint64(wear.gemHex) ^ uint64(wear.topHex)
	if cached, ok := r.outfitEnv[key]; ok {
		return cached
	}
	mk := func(label string, hex uint32, emissive float32) *toonchar.EnvMaterial {
		c := hexToRGB3(hex)
		m, _ := r.envPipe.NewMaterial(r.cx, dev, r.defaults, toonchar.EnvMaterialDesc{
			BaseColor:    [4]float32{c[0], c[1], c[2], 1},
			ShadowColor:  [3]float32{c[0] * 0.65, c[1] * 0.65, c[2] * 0.72},
			SpecStrength: 0.35,
			RimColor:     [3]float32{0.85, 0.90, 1.0},
			RimPower:     3.2,
			Emissive:     emissive,
			FogStrength:  0.0,
		}, label)
		return m
	}
	set := &outfitEnvMatSet{
		cloak: mk("pd.outfit.cloak", wear.cloakHex, 0.10),
		trim:  mk("pd.outfit.trim", wear.trimHex, 0.28),
		gem:   mk("pd.outfit.gem", wear.gemHex, 0.85),
		armor: mk("pd.outfit.armor", wear.topHex, 0.12),
	}
	r.outfitEnv[key] = set
	return set
}

func (r *paperdollRenderer) draw(frame *gpu.Frame, classIdx, gender uint8, ap protocol.Appearance, gearVis uint16, yaw, zoom float32, now time.Time) error {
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
	if r.frames > 0 && yaw == r.lastYaw && zoom == r.lastZoom && gearVis == r.lastGearVis && ap == r.lastAp && now.Sub(r.lastDrawAt) < 32*time.Millisecond {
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
	elapsedSec := float32(now.Sub(r.startTime).Seconds())
	bodyScale := toonchar.BodyScaleFactor(ap.BodyScale)
	dist := zoom
	if dist < 1.55 {
		dist = 1.55
	}
	if dist > 4.8 {
		dist = 4.8
	}
	focusY := float32(0.92) * bodyScale
	if dist < 2.25 {
		t := (2.25 - dist) / (2.25 - 1.55)
		focusY = (0.92 + 0.40*t) * bodyScale
	}

	pdCam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, 0.50, float32(w)/float32(h), 0.1, 30.0)
	orbit := scene3d.NewOrbitController(math3d.Vec3{Y: focusY}, dist*1.18)
	orbit.SetAngles(yaw, 0.03)
	orbit.Apply(pdCam)
	r.camera.WriteCamera(pdCam)

	worldMat := math3d.Scale(math3d.Vec3{X: bodyScale, Y: bodyScale, Z: bodyScale})
	wear := buildWearSpec(classIdx, ap, gearVis, false, -1)

	var draws []toonchar.Draw
	var envDraws []toonchar.EnvDraw
	if r.customAvatarMesh != nil && r.customAvatarMat != nil {
		joints, _, _ := r.animator.Evaluate(toonchar.AnimState{Time: elapsedSec}, worldMat, dt)
		if err := r.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
			return err
		}
		draws = []toonchar.Draw{{Mesh: r.customAvatarMesh, Material: r.customAvatarMat, SkinPalette: r.palette}}
	} else if r.vrmAvatar != nil && r.vrmAnim != nil && r.vrmPalette != nil && r.vrmPalette.Valid() {
		vrmScale := bodyScale * 1.04
		vrmWorld := math3d.Scale(math3d.Vec3{X: vrmScale, Y: vrmScale, Z: vrmScale})
		joints := r.vrmAnim.Update(dt, vrmWorld, toonchar.AnimState{Time: elapsedSec})
		if err := r.vrmPalette.Update(dev, joints); err != nil {
			return err
		}
		mats, err := r.resolveVRMStudioMats(dev, classIdx, gender, ap, wear)
		if err != nil {
			return err
		}
		draws = make([]toonchar.Draw, 0, len(r.vrmAvatar.Parts))
		for i, part := range r.vrmAvatar.Parts {
			if r.vrmMeshes[i] == nil || mats[i] == nil {
				continue
			}
			draws = append(draws, toonchar.Draw{
				Mesh:        r.vrmMeshes[i],
				Material:    mats[i],
				SkinPalette: r.vrmPalette,
				FlatFace:    part.FlatFace,
			})
		}
		if r.envPipe != nil && r.shadowMap != nil {
			envSet := r.resolveOutfitEnvMats(dev, wear)
			envDraws = appendGearAttachmentEnvDraws(
				nil,
				r.vrmAnim,
				elapsedSec,
				0,
				wear,
				r.gearMeshes,
				gearAttachmentMats{
					cloak:  envSet.cloak,
					trim:   envSet.trim,
					gem:    envSet.gem,
					armor:  envSet.armor,
					wood:   r.matWood,
					ivory:  r.matIvory,
					blade:  r.matBlade,
					frost:  r.matFrost,
					astral: r.matAstral,
				},
			)
		}
	} else {
		joints, headFwd, headRight := r.animator.Evaluate(toonchar.AnimState{Time: elapsedSec}, worldMat, dt)
		if err := r.palette.UpdateWithTransform(dev, worldMat, joints); err != nil {
			return err
		}
		ca, err := r.resolveLook(dev, classIdx, gender, ap)
		if err != nil {
			return err
		}
		draws = []toonchar.Draw{
			{Mesh: ca.bodyMesh, Material: ca.bodyMat, SkinPalette: r.palette},
			{Mesh: ca.skinMesh, Material: ca.skinMat, SkinPalette: r.palette},
			{Mesh: ca.accentsMesh, Material: ca.accentsMat, SkinPalette: r.palette},
			{Mesh: ca.hairMesh, Material: ca.hairMat, SkinPalette: r.palette},
			{Mesh: ca.weaponMesh, Material: ca.weaponMat, SkinPalette: r.palette},
			{
				Mesh:        ca.faceMesh,
				Material:    ca.faceMat,
				SkinPalette: r.palette,
				FaceSDF:     true,
				FaceSoft:    0.06,
				HeadForward: headFwd,
				HeadRight:   headRight,
			},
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
	if r.envPipe != nil {
		r.envPipe.Begin()
	}
	pass := frame.BeginRenderPass(gpu.RenderPassDesc{
		Label: "aether.paperdoll.studio",
		ColorAttachments: []gpu.ColorAttachment{{
			LoadOp:     gpu.LoadClear,
			StoreOp:    gpu.StoreStore,
			ClearColor: core.RGB(0x5da0de),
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
	if r.envPipe != nil && r.shadowMap != nil && len(envDraws) > 0 {
		atmo := toonchar.EnvSceneAtmosphere{
			SunDirection:  math3d.Vec3{X: -0.32, Y: -0.46, Z: -0.82}.Norm(),
			SunColor:      [3]float32{1.0, 0.99, 0.96},
			SunIntensity:  1.15,
			SkyAmbient:    [3]float32{0.56, 0.72, 0.94},
			GroundAmbient: [3]float32{0.42, 0.50, 0.65},
			FogColor:      [3]float32{0.36, 0.62, 0.87},
			FogSunColor:   [3]float32{0.95, 0.92, 0.86},
			FogDensity:    0,
			FogStart:      100,
			Time:          elapsedSec,
		}
		var opaque, add []toonchar.EnvDraw
		for _, ed := range envDraws {
			if ed.Blend == toonchar.EnvAdditive {
				add = append(add, ed)
			} else {
				opaque = append(opaque, ed)
			}
		}
		if len(opaque) > 0 {
			_ = r.envPipe.Draw(dev, pass, r.camera.BindGroup(), r.shadowMap.BindGroup(), atmo, toonchar.EnvOpaque, opaque...)
		}
		if len(add) > 0 {
			_ = r.envPipe.Draw(dev, pass, r.camera.BindGroup(), r.shadowMap.BindGroup(), atmo, toonchar.EnvAdditive, add...)
		}
	}
	pass.End()
	frame.Submit()
	r.frames++
	return nil
}
