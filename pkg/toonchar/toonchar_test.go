package toonchar_test

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

func TestAnimeRigAndSpringBonesRespondToMotion(t *testing.T) {
	bundle, err := toonchar.NewAnimeRig()
	if err != nil {
		t.Fatalf("NewAnimeRig: %v", err)
	}
	if got := bundle.Rig.JointCount(); got != toonchar.JointCount {
		t.Fatalf("JointCount = %d, want %d", got, toonchar.JointCount)
	}

	anim := toonchar.NewAnimator(bundle)
	dt := time.Second / 60

	// Step while accelerating forward so spring-bone hair and cape deflect from identity.
	var lastJoints []math3d.Mat4
	for i := range 30 {
		tm := float32(i) / 60.0
		world := math3d.Translate(math3d.Vec3{Z: tm * 6.0})
		lastJoints, _, _ = anim.Evaluate(toonchar.AnimState{Speed: 6.0, Time: tm}, world, dt)
	}

	if matDiff(lastJoints[toonchar.JointHairL1], math3d.Mat4Identity()) < 1e-3 {
		t.Fatalf("expected hair_l1 spring bone to deform under forward run + wind")
	}
	if matDiff(lastJoints[toonchar.JointCape1], math3d.Mat4Identity()) < 1e-3 {
		t.Fatalf("expected cape_1 spring bone to deform under forward run + wind")
	}
}

func TestVRMToonRenderOnSoftwareGPU(t *testing.T) {
	const w, h = 96, 96
	sr := gpu.NewSoftwareRenderer(w, h, gpu.FormatDepth24Plus)
	defer sr.Close()
	dev := sr.Device()

	camBuf, err := render3d.NewCameraBuffer(nil, dev)
	if err != nil {
		t.Fatalf("NewCameraBuffer: %v", err)
	}
	defaults, err := render3d.NewMaterialDefaults(nil, dev, render3d.MaterialDefaultsOptions{})
	if err != nil {
		t.Fatalf("NewMaterialDefaults: %v", err)
	}
	renderer, err := toonchar.NewRenderer(nil, dev, toonchar.RendererOptions{
		Label:        "test.toonchar",
		CameraLayout: camBuf.Layout(),
		DepthFormat:  gpu.FormatDepth24Plus,
	})
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}

	raw, err := os.ReadFile("../../apps/client/assets/models/aeloria_hero.glb")
	if err != nil {
		t.Fatalf("read aeloria_hero.glb: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatalf("LoadVRMAvatarBytes: %v", err)
	}

	rampTex, err := render3d.UploadTexture(nil, dev, toonchar.AnimeRampImage([3]float32{0.42, 0.36, 0.54}, [3]float32{0.92, 0.70, 0.66}), render3d.TextureUpload{Label: "ramp", SRGB: true})
	if err != nil {
		t.Fatalf("UploadTexture ramp: %v", err)
	}

	palette, err := render3d.NewGPUSkinPalette(nil, dev, render3d.SkinPaletteOptions{
		Label: "vrm.palette",
	})
	if err != nil {
		t.Fatalf("NewGPUSkinPalette: %v", err)
	}

	var draws []toonchar.Draw
	for i, part := range vrm.Parts {
		if part.FlatFace {
			continue
		}
		meshGPU, err := render3d.UploadSkinnedMesh(nil, dev, part.Mesh, render3d.MeshUpload{Label: "vrm.part"})
		if err != nil {
			t.Fatalf("UploadSkinnedMesh part %d: %v", i, err)
		}
		albedoTex, err := render3d.UploadTexture(nil, dev, part.Albedo, render3d.TextureUpload{Label: "vrm.tex", SRGB: true})
		if err != nil {
			t.Fatalf("UploadTexture part %d: %v", i, err)
		}
		matDef := render3d.DefaultToonMaterial()
		matDef.BaseColorFactor = [4]float32{1, 1, 1, 1}
		matDef.BaseColorTexture = albedoTex
		matDef.RampTexture = rampTex
		matDef.OutlineWidth = 0.004
		matDef.OutlineClipSpace = true
		mat, err := renderer.NewMaterial(nil, dev, defaults, matDef, "vrm.mat")
		if err != nil {
			t.Fatalf("NewMaterial part %d: %v", i, err)
		}
		draws = append(draws, toonchar.Draw{Mesh: meshGPU, Material: mat, SkinPalette: palette})
	}

	cam := scene3d.NewPerspectiveCamera(math3d.Vec3{X: 0, Y: 1.35, Z: 2.6}, 0.85, 1.0, 0.1, 50)
	cam.LookAt(math3d.Vec3{X: 0, Y: 1.05, Z: 0}, math3d.Vec3Up())
	camBuf.WriteCamera(cam)

	anim := toonchar.NewVRMAnimator(vrm.Rig)
	renderPose := func(st toonchar.AnimState, lightDir math3d.Vec3) []byte {
		joints := anim.Update(time.Second/60, math3d.Mat4Identity(), st)
		if err := palette.Update(dev, joints); err != nil {
			t.Fatalf("palette.Update: %v", err)
		}
		enc := dev.BeginEncoder()
		renderer.Begin()
		pass := enc.BeginRenderPass(gpu.RenderPassDesc{
			ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: core.RGB(0x101828)}},
			DepthStencil:     &gpu.DepthStencilAttachment{DepthLoadOp: gpu.LoadClear, DepthStoreOp: gpu.StoreDiscard, ClearDepth: 1},
		})
		light := render3d.ToonLight{
			Key:     render3d.DirectionalLight{Direction: lightDir.Norm(), Color: math3d.Vec3{X: 1, Y: 1, Z: 1}, Intensity: 1.0},
			Ambient: render3d.AmbientLight{Color: math3d.Vec3{X: 0.12, Y: 0.14, Z: 0.20}, Intensity: 1.0},
		}
		err = renderer.Draw(dev, pass, camBuf.BindGroup(), light, draws...)
		if err != nil {
			t.Fatalf("renderer.Draw: %v", err)
		}
		pass.End()
		dev.Submit(enc.Finish())
		sr.WaitIdle()
		if err := sr.LastError(); err != nil {
			t.Fatalf("software renderer: %v", err)
		}
		img := sr.Image()
		cp := make([]byte, len(img.Pix))
		copy(cp, img.Pix)
		return cp
	}

	frontLit := renderPose(toonchar.AnimState{Time: 0.1}, math3d.Vec3{X: 0, Y: -0.2, Z: -1})
	sideLit := renderPose(toonchar.AnimState{Time: 0.1}, math3d.Vec3{X: 1, Y: -0.2, Z: 0})
	if diffPixels(frontLit, sideLit) < 10 {
		t.Fatalf("expected cel shading to change between front and side light (diff=%d)", diffPixels(frontLit, sideLit))
	}
}

func TestLoadCustomAvatarGLBNormalizesHeightAndGrounds(t *testing.T) {
	av, err := toonchar.LoadCustomAvatarGLB("../../apps/client/assets/models/boss_colossus.glb")
	if err != nil {
		t.Fatalf("LoadCustomAvatarGLB: %v", err)
	}
	if err := av.Mesh.Validate(); err != nil {
		t.Fatalf("CustomAvatar SkinnedMesh.Validate: %v", err)
	}
	minY := float32(1e9)
	maxY := float32(-1e9)
	for _, p := range av.Mesh.Positions {
		if p.Y < minY {
			minY = p.Y
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	if math.Abs(float64(minY)) > 0.02 || math.Abs(float64(maxY-1.75)) > 0.02 {
		t.Fatalf("expected custom avatar normalized to [0, 1.75], got [%.3f, %.3f]", minY, maxY)
	}
	if _, err := toonchar.LoadCustomAvatarBytes([]byte("not-a-glb")); err == nil {
		t.Fatalf("expected LoadCustomAvatarBytes to fail on invalid data")
	}
}

func TestLoadVRMAvatarGLBAndAnimate(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/assets/models/aeloria_hero.glb")
	if err != nil {
		t.Fatalf("read aeloria_hero.glb: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatalf("LoadVRMAvatarBytes: %v", err)
	}
	if len(vrm.Parts) < 10 {
		t.Fatalf("expected >=10 VRM material parts, got %d", len(vrm.Parts))
	}
	for _, part := range vrm.Parts {
		if err := part.Mesh.Validate(); err != nil {
			t.Fatalf("VRM part %s Validate: %v", part.Name, err)
		}
		if part.Albedo == nil {
			t.Fatalf("VRM part %s missing decoded albedo texture", part.Name)
		}
	}
	anim := toonchar.NewVRMAnimator(vrm.Rig)
	mats := anim.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Speed: 3.5, Time: 0.4})
	if len(mats) != toonchar.VRMJointCount {
		t.Fatalf("expected %d skin matrices, got %d", toonchar.VRMJointCount, len(mats))
	}
}

func TestAppearancePalettesAndBodyScale(t *testing.T) {
	for scale := uint8(0); scale <= 4; scale++ {
		f := toonchar.BodyScaleFactor(scale)
		if f < 0.90 || f > 1.10 {
			t.Fatalf("BodyScaleFactor(%d) = %.3f out of [0.90, 1.10]", scale, f)
		}
	}
	if len(toonchar.HairPalettes) != 8 || len(toonchar.EyePalettes) != 8 || len(toonchar.SkinPalettes) != 4 {
		t.Fatalf("unexpected palette counts")
	}
}

func TestVRMWardrobeMeshesAndTexturesValidate(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/assets/models/aeloria_hero.glb")
	if err != nil {
		t.Skipf("embedded VRM not found: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatalf("LoadVRMAvatarBytes: %v", err)
	}
	for _, okKey := range []string{"royal", "tide", "starfall", "verdant"} {
		oRaw, err := os.ReadFile("../../apps/client/assets/models/wardrobe/outfit_" + okKey + ".glb")
		if err != nil {
			t.Fatalf("read CC0 outfit_%s.glb: %v", okKey, err)
		}
		oParts, err := toonchar.LoadKilnOutfitGLB(oRaw, vrm)
		if err != nil {
			t.Fatalf("LoadKilnOutfitGLB %q: %v", okKey, err)
		}
		if len(oParts) != 3 {
			t.Fatalf("outfit %q: expected 3 parts (body/dress/shoes), got %d", okKey, len(oParts))
		}
		for _, p := range oParts {
			if err := p.Mesh.Validate(); err != nil {
				t.Fatalf("outfit %q part %q Validate: %v", okKey, p.Name, err)
			}
			if p.Albedo == nil {
				t.Fatalf("outfit %q part %q missing embedded artist texture", okKey, p.Name)
			}
		}
	}
	accRaw, err := os.ReadFile("../../apps/client/assets/models/wardrobe/hero_accessories.glb")
	if err != nil {
		t.Fatalf("read Kiln hero_accessories.glb: %v", err)
	}
	accParts, err := toonchar.LoadKilnWardrobeGLB(accRaw, vrm)
	if err != nil {
		t.Fatalf("LoadKilnWardrobeGLB accessories: %v", err)
	}
	if len(accParts) < 4 {
		t.Fatalf("expected >=4 accessory submeshes, got %d", len(accParts))
	}
	for _, p := range accParts {
		if err := p.Mesh.Validate(); err != nil {
			t.Fatalf("accessory part %q Validate: %v", p.Name, err)
		}
	}
	for _, wk := range []string{"sword", "astral", "frost", "staff", "hammer", "bow", "dagger"} {
		wpRaw, err := os.ReadFile("../../apps/client/assets/models/wardrobe/weapon_" + wk + ".glb")
		if err != nil {
			t.Fatalf("read Kiln weapon_%s.glb: %v", wk, err)
		}
		parts, err := toonchar.LoadKilnWeaponGLB(wpRaw, vrm, wk)
		if err != nil {
			t.Fatalf("LoadKilnWeaponGLB %q: %v", wk, err)
		}
		for _, wp := range parts {
			if err := wp.Mesh.Validate(); err != nil {
				t.Fatalf("weapon %q part %q Validate: %v", wk, wp.Name, err)
			}
		}
	}
	if err := toonchar.BuildStudioPedestalMesh().Validate(); err != nil {
		t.Fatalf("BuildStudioPedestalMesh Validate: %v", err)
	}
	if img := toonchar.BuildStudioPedestalTexture(); img.Bounds().Dx() != 128 {
		t.Fatalf("unexpected pedestal texture width: %d", img.Bounds().Dx())
	}
}

func TestVRMMocapLibraryAndSpringBones(t *testing.T) {
	rawVRM, err := os.ReadFile("../../apps/client/assets/models/aeloria_hero.glb")
	if err != nil {
		t.Skipf("embedded VRM not found: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(rawVRM)
	if err != nil {
		t.Fatalf("LoadVRMAvatarBytes: %v", err)
	}
	rawMocap, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatalf("read vrm_mocap.bin: %v", err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(rawMocap)
	if err != nil {
		t.Fatalf("LoadVRMMocapBytes: %v", err)
	}
	for _, clipName := range []string{"idle", "walk", "jog", "sprint", "jump", "cast", "attack", "death"} {
		cl := lib.Clips[clipName]
		if cl == nil || len(cl.Frames) < 2 || cl.Duration <= 0 {
			t.Fatalf("mocap clip %q missing or degenerate", clipName)
		}
	}

	anim := toonchar.NewVRMAnimator(vrm.Rig)
	anim.SetMocap(lib)
	idleMats := append([]math3d.Mat4(nil), anim.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Time: 0.1})...)

	// Advance 40 frames of jogging + turning so mocap stride, ankle articulation, hair trail, and skirt flare engage.
	var runMats []math3d.Mat4
	for i := range 40 {
		tm := 0.1 + float32(i+1)/60.0
		runMats = anim.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{
			Speed:  4.2,
			YawVel: 1.8,
			Time:   tm,
		})
	}
	if len(runMats) != toonchar.VRMJointCount {
		t.Fatalf("expected %d joints, got %d", toonchar.VRMJointCount, len(runMats))
	}
	if matDiff(idleMats[toonchar.VRMLeftFoot], runMats[toonchar.VRMLeftFoot]) < 0.05 {
		t.Fatalf("expected mocap left foot ankle/stride to articulate during run")
	}
	if matDiff(idleMats[toonchar.VRMHairLower], runMats[toonchar.VRMHairLower]) < 0.05 {
		t.Fatalf("expected hair spring bone to trail dynamically during run + turn")
	}
	if matDiff(idleMats[toonchar.VRMSkirtFront], runMats[toonchar.VRMSkirtFront]) < 0.02 {
		t.Fatalf("expected skirt front spring flap to deflect dynamically during stride")
	}
}

func matDiff(a, b math3d.Mat4) float64 {
	var sum float64
	for i := range 16 {
		sum += math.Abs(float64(a[i] - b[i]))
	}
	return sum
}

func diffPixels(a, b []byte) int {
	changed := 0
	for i := 0; i+3 < len(a) && i+3 < len(b); i += 4 {
		dr := int(a[i]) - int(b[i])
		dg := int(a[i+1]) - int(b[i+1])
		db := int(a[i+2]) - int(b[i+2])
		if dr < 0 {
			dr = -dr
		}
		if dg < 0 {
			dg = -dg
		}
		if db < 0 {
			db = -db
		}
		if dr+dg+db > 12 {
			changed++
		}
	}
	return changed
}
