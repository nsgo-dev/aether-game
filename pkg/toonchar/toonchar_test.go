package toonchar_test

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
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
	front, side := renderToonLighting(t, gpu.FormatRGBA8Unorm)
	srgb, _ := renderToonLighting(t, gpu.FormatRGBA8UnormSRGB)
	if diffPixels(front, side) < 10 {
		t.Fatalf("expected cel shading to change between front and side light (diff=%d)", diffPixels(front, side))
	}
	// Compare only light-responsive pixels, excluding the clear color and outline.
	for i := 0; i < len(front); i += 4 {
		if front[i] == side[i] && front[i+1] == side[i+1] && front[i+2] == side[i+2] {
			continue
		}
		for c := i; c < i+4; c++ {
			if delta := int(front[c]) - int(srgb[c]); delta < -1 || delta > 1 {
				t.Fatalf("pixel %d differs between UNORM %v and sRGB %v", i/4, front[i:i+4], srgb[i:i+4])
			}
		}
	}
}

func renderToonLighting(t *testing.T, format gpu.TextureFormat) ([]byte, []byte) {
	t.Helper()
	const w, h = 96, 96
	sr := gpu.NewSoftwareRendererWithConfig(w, h, format, gpu.FormatDepth24Plus, 1)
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

	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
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
	renderList := func(draws []toonchar.Draw, lightDir math3d.Vec3) []byte {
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

	renderPose := func(st toonchar.AnimState, lightDir math3d.Vec3) []byte {
		joints := anim.Update(time.Second/60, math3d.Mat4Identity(), st)
		if err := palette.Update(dev, joints); err != nil {
			t.Fatalf("palette.Update: %v", err)
		}
		return renderList(draws, lightDir)
	}
	if format == gpu.FormatRGBA8Unorm {
		crowd := toonchar.NewVRMAnimator(vrm.Rig)
		var separate []toonchar.Draw
		var packed []math3d.Mat4
		const count = render3d.MaxSkinJoints / toonchar.VRMJointCount
		for i := range count {
			pal, err := render3d.NewGPUSkinPalette(nil, dev, render3d.SkinPaletteOptions{})
			if err != nil {
				t.Fatal(err)
			}
			pose := crowd.Update(time.Second/30, math3d.Translate(math3d.Vec3{X: float32(i-count/2) * .44}), toonchar.AnimState{Time: float32(i) * .13})
			if err := pal.Update(dev, pose); err != nil {
				t.Fatal(err)
			}
			packed = append(packed, pose...)
			for _, d := range draws {
				d.SkinPalette = pal
				separate = append(separate, d)
			}
		}
		dir := math3d.Vec3{Y: -.2, Z: -1}
		want := renderList(separate, dir)
		if renderer.DrawCalls() != 2*len(separate) {
			t.Fatalf("individual draws = %d", renderer.DrawCalls())
		}
		if err := palette.Update(dev, packed); err != nil {
			t.Fatal(err)
		}
		batched := append([]toonchar.Draw(nil), draws...)
		for i := range batched {
			batched[i].VRMInstances = count
		}
		got := renderList(batched, dir)
		if renderer.DrawCalls() != 2*len(draws) || !bytes.Equal(want, got) {
			t.Fatalf("batched draws = %d, pixel differences = %d", renderer.DrawCalls(), diffPixels(want, got))
		}
		// A different material can split one layer into an individual draw and a later run, both using nonzero palette slots.
		var split []toonchar.Draw
		for _, d := range draws {
			for _, span := range [][2]uint32{{0, 2}, {2, 1}, {3, 2}} {
				d.VRMFirst, d.VRMInstances = span[0], span[1]
				split = append(split, d)
			}
		}
		got = renderList(split, dir)
		if renderer.DrawCalls() != 2*len(split) || !bytes.Equal(want, got) {
			t.Fatalf("split draws = %d, pixel differences = %d", renderer.DrawCalls(), diffPixels(want, got))
		}

	}
	frontLit := renderPose(toonchar.AnimState{Time: 0.1}, math3d.Vec3{X: 0, Y: -0.2, Z: -1})
	sideLit := renderPose(toonchar.AnimState{Time: 0.1}, math3d.Vec3{X: 1, Y: -0.2, Z: 0})
	return frontLit, sideLit
}

func TestLoadCustomAvatarGLBNormalizesHeightAndGrounds(t *testing.T) {
	av, err := toonchar.LoadCustomAvatarGLB("../../apps/client/resources/zones/world/boss_colossus.glb")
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

func TestLoadCustomAvatarMapsVRMSkinOntoRigBySide(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatalf("read aeloria_hero.glb: %v", err)
	}
	av, err := toonchar.LoadCustomAvatarBytes(raw)
	if err != nil {
		t.Fatalf("LoadCustomAvatarBytes: %v", err)
	}
	if av.Mapping != "vrm-humanoid" {
		t.Fatalf("mapping %q, want vrm-humanoid", av.Mapping)
	}
	if err := av.Mesh.Validate(); err != nil {
		t.Fatalf("SkinnedMesh.Validate: %v", err)
	}
	// Every vertex dominated by a paired limb joint must sit on that joint's side of the rig (the rig's L joints are at -X).
	type tally struct{ ok, total int }
	sides := map[uint16]*tally{toonchar.JointArmL: {}, toonchar.JointArmR: {}, toonchar.JointLegL: {}, toonchar.JointLegR: {}}
	used := map[uint16]bool{}
	for i, j := range av.Mesh.Joints {
		w := av.Mesh.Weights[i]
		ws := [4]float32{w.X, w.Y, w.Z, w.W}
		best := 0
		for k := range 4 {
			if ws[k] > ws[best] {
				best = k
			}
		}
		dom := j[best]
		used[dom] = true
		tl, paired := sides[dom]
		if !paired {
			continue
		}
		tl.total++
		x := av.Mesh.Positions[i].X
		if (dom == toonchar.JointArmL || dom == toonchar.JointLegL) == (x < 0) {
			tl.ok++
		}
	}
	for j, tl := range sides {
		if tl.total == 0 {
			t.Errorf("no vertices bound to limb joint %d", j)
			continue
		}
		if frac := float64(tl.ok) / float64(tl.total); frac < 0.95 {
			t.Errorf("limb joint %d: only %.0f%% of its %d vertices are on its side", j, 100*frac, tl.total)
		}
	}
	for _, j := range []uint16{toonchar.JointHips, toonchar.JointSpine, toonchar.JointChest, toonchar.JointHead} {
		if !used[j] {
			t.Errorf("no vertices bound to torso/head joint %d", j)
		}
	}
}

func TestLoadVRMAvatarGLBAndAnimate(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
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
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Skipf("embedded VRM not found: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatalf("LoadVRMAvatarBytes: %v", err)
	}
	for _, okKey := range []string{"royal", "tide", "starfall", "verdant"} {
		oRaw, err := os.ReadFile("../../apps/client/resources/zones/lobby/wardrobe/outfit_" + okKey + ".glb")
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
	rawVRM, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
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
	for _, clipName := range []string{"idle", "walk", "jog", "sprint", "jump", "cast", "attack", "death", "takeoff", "land", "tread", "swim"} {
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

func TestVRMWeaponAndOffhandStancesProduceDistinctPoses(t *testing.T) {
	rawVRM, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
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

	evalStance := func(w toonchar.WeaponStance, off toonchar.OffhandStance, casting bool) []math3d.Mat4 {
		anim := toonchar.NewVRMAnimator(vrm.Rig)
		anim.SetMocap(lib)
		st := toonchar.AnimState{Time: 0.25, Weapon: w, Offhand: off, Casting: casting}
		if casting {
			var mats []math3d.Mat4
			for range 18 {
				mats = anim.Update(time.Second/60, math3d.Mat4Identity(), st)
				st.Time += 1.0 / 60.0
			}
			return append([]math3d.Mat4(nil), mats...)
		}
		return append([]math3d.Mat4(nil), anim.Update(0, math3d.Mat4Identity(), st)...)
	}

	stances := []struct {
		name   string
		stance toonchar.WeaponStance
	}{
		{"unarmed", toonchar.WeaponStanceUnarmed},
		{"onehand", toonchar.WeaponStanceOneHand},
		{"twohand", toonchar.WeaponStanceTwoHand},
		{"staff", toonchar.WeaponStanceStaff},
		{"wand", toonchar.WeaponStanceWand},
		{"dagger", toonchar.WeaponStanceDagger},
		{"bow", toonchar.WeaponStanceBow},
		{"crossbow", toonchar.WeaponStanceCrossbow},
	}

	poses := make([][]math3d.Mat4, len(stances))
	for i, tc := range stances {
		poses[i] = evalStance(tc.stance, toonchar.OffhandStanceNone, false)
	}
	// Every pair of weapon stances must produce a meaningfully distinct upper-body/right-hand pose.
	for i := 0; i < len(stances); i++ {
		for j := i + 1; j < len(stances); j++ {
			diff := matDiff(poses[i][toonchar.VRMRightHand], poses[j][toonchar.VRMRightHand]) +
				matDiff(poses[i][toonchar.VRMChest], poses[j][toonchar.VRMChest])
			if diff < 0.08 {
				t.Fatalf("stances %q and %q too similar (rightHand+chest diff=%.4f)", stances[i].name, stances[j].name, diff)
			}
		}
	}

	// Offhand shield and grimoire must each produce distinct left-hand postures vs no offhand.
	bareLeft := evalStance(toonchar.WeaponStanceOneHand, toonchar.OffhandStanceNone, false)[toonchar.VRMLeftHand]
	shieldLeft := evalStance(toonchar.WeaponStanceOneHand, toonchar.OffhandStanceShield, false)[toonchar.VRMLeftHand]
	grimLeft := evalStance(toonchar.WeaponStanceStaff, toonchar.OffhandStanceGrimoire, false)[toonchar.VRMLeftHand]
	if matDiff(bareLeft, shieldLeft) < 0.10 {
		t.Fatalf("expected shield offhand stance to visibly raise left hand (diff=%.4f)", matDiff(bareLeft, shieldLeft))
	}
	if matDiff(shieldLeft, grimLeft) < 0.08 {
		t.Fatalf("expected grimoire offhand stance to differ from shield stance (diff=%.4f)", matDiff(shieldLeft, grimLeft))
	}

	// Combat casting/attack must differentiate melee (attack clip) vs staff (cast clip) vs bow (aim draw).
	meleeHit := evalStance(toonchar.WeaponStanceOneHand, toonchar.OffhandStanceNone, true)
	staffCast := evalStance(toonchar.WeaponStanceStaff, toonchar.OffhandStanceNone, true)
	bowAim := evalStance(toonchar.WeaponStanceBow, toonchar.OffhandStanceNone, true)
	if matDiff(meleeHit[toonchar.VRMRightHand], staffCast[toonchar.VRMRightHand]) < 0.15 {
		t.Fatalf("expected melee attack pose to differ from staff cast pose")
	}
	if matDiff(staffCast[toonchar.VRMRightHand], bowAim[toonchar.VRMRightHand]) < 0.15 {
		t.Fatalf("expected bow aim pose to differ from staff cast pose")
	}

	// Live weapon swap must smoothly interpolate across frames without snapping.
	anim := toonchar.NewVRMAnimator(vrm.Rig)
	anim.SetMocap(lib)
	p0 := append([]math3d.Mat4(nil), anim.Update(0, math3d.Mat4Identity(), toonchar.AnimState{Weapon: toonchar.WeaponStanceOneHand})...)
	p1 := append([]math3d.Mat4(nil), anim.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Weapon: toonchar.WeaponStanceTwoHand})...)
	var pEnd []math3d.Mat4
	for range 30 {
		pEnd = append([]math3d.Mat4(nil), anim.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Weapon: toonchar.WeaponStanceTwoHand})...)
	}
	step1 := matDiff(p0[toonchar.VRMRightHand], p1[toonchar.VRMRightHand])
	total := matDiff(p0[toonchar.VRMRightHand], pEnd[toonchar.VRMRightHand])
	if step1 <= 0 || step1 >= total*0.6 {
		t.Fatalf("expected smooth weapon stance blend (step1=%.4f total=%.4f)", step1, total)
	}
}

func TestVRMMountPosesDifferAndBlendSmoothly(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatalf("read aeloria_hero.glb: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatalf("LoadVRMAvatarBytes: %v", err)
	}
	mocapRaw, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatalf("read vrm_mocap.bin: %v", err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(mocapRaw)
	if err != nil {
		t.Fatalf("LoadVRMMocapBytes: %v", err)
	}

	evalMount := func(mp toonchar.MountPose) []math3d.Mat4 {
		a := toonchar.NewVRMAnimator(vrm.Rig)
		a.SetMocap(lib)
		return append([]math3d.Mat4(nil), a.Update(0, math3d.Mat4Identity(), toonchar.AnimState{
			Speed:     8.5,
			MountPose: mp,
			Time:      1.0,
		})...)
	}

	onFoot := evalMount(toonchar.MountPoseNone)
	straddle := evalMount(toonchar.MountPoseStraddle)
	swordSurf := evalMount(toonchar.MountPoseSwordSurf)

	if matDiff(onFoot[toonchar.VRMLeftUpperLeg], straddle[toonchar.VRMLeftUpperLeg]) < 0.35 {
		t.Fatalf("expected straddle mount pose to distinctly flex thighs compared to on-foot pose")
	}
	if matDiff(straddle[toonchar.VRMLeftUpperLeg], swordSurf[toonchar.VRMLeftUpperLeg]) < 0.35 {
		t.Fatalf("expected sword-surf mount pose to distinctly differ from straddle mount pose")
	}
	if matDiff(onFoot[toonchar.VRMHips], swordSurf[toonchar.VRMHips]) < 0.25 {
		t.Fatalf("expected sword-surf mount pose to rotate hips into sideways surf stance")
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

func TestNormalMatrixOfMatchesInverseTranspose(t *testing.T) {
	m := math3d.Translate(math3d.Vec3{X: 12.5, Y: -3.2, Z: 44.0}).
		Mul(math3d.RotateY(0.73)).
		Mul(math3d.RotateX(-0.41)).
		Mul(math3d.Scale(math3d.Vec3{X: 1.8, Y: 0.65, Z: 2.4}))
	got := toonchar.NormalMatrixOf(m)
	inv, ok := m.Inverse()
	if !ok {
		t.Fatal("expected invertible TRS matrix")
	}
	var want math3d.Mat4
	want[0], want[1], want[2] = inv[0], inv[4], inv[8]
	want[4], want[5], want[6] = inv[1], inv[5], inv[9]
	want[8], want[9], want[10] = inv[2], inv[6], inv[10]
	want[15] = 1
	if d := matDiff(got, want); d > 1e-5 {
		t.Fatalf("NormalMatrixOf mismatch (max diff %g):\ngot = %v\nwant = %v", d, got, want)
	}
}

func TestImageToRGBAInPlacePremultipliesNRGBA(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	src.SetNRGBA(1, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	src.SetNRGBA(2, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 0})

	got := toonchar.ImageToRGBAInPlace(src)
	if &got.Pix[0] != &src.Pix[0] {
		t.Fatalf("expected zero-copy Pix reuse for NRGBA at origin")
	}
	if p := got.RGBAAt(0, 0); p != (color.RGBA{R: 200, G: 100, B: 50, A: 255}) {
		t.Fatalf("opaque pixel = %+v", p)
	}
	if p := got.RGBAAt(1, 0); p.A != 128 || p.R != 100 || p.G != 50 || p.B != 25 {
		t.Fatalf("half-alpha pixel = %+v, want {100 50 25 128}", p)
	}
	if p := got.RGBAAt(2, 0); p != (color.RGBA{R: 0, G: 0, B: 0, A: 0}) {
		t.Fatalf("transparent pixel = %+v, want zero", p)
	}
}

func BenchmarkVRMAnimatorUpdate(b *testing.B) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		b.Fatalf("read aeloria_hero.glb: %v", err)
	}
	vrm, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		b.Fatalf("LoadVRMAvatarBytes: %v", err)
	}
	anim := toonchar.NewVRMAnimator(vrm.Rig)
	world := math3d.Translate(math3d.Vec3{X: 12, Y: 0.5, Z: -8}).Mul(math3d.RotateY(0.75))
	dt := time.Second / 60
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		st := toonchar.AnimState{
			Speed:  5.4,
			Time:   float32(i) / 60.0,
			Weapon: toonchar.WeaponStanceOneHand,
		}
		_ = anim.Update(dt, world, st)
	}
}

func BenchmarkLoadVRMAvatarBytes(b *testing.B) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		b.Fatalf("read aeloria_hero.glb: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := toonchar.LoadVRMAvatarBytes(raw); err != nil {
			b.Fatal(err)
		}
	}
}

func TestJumpStartsFromTakeoffAndRecovers(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	jump := func(delay int) (math3d.Mat4, float32, float32) {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		step := func(air bool) { a.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Airborne: air}) }
		for range delay {
			step(false)
		}
		for range 35 {
			step(true)
		}
		knee := a.JointWorld(toonchar.VRMLeftLowerLeg)
		for range 7 {
			step(false)
		}
		landing := a.JointWorld(toonchar.VRMHips)[13]
		for range 29 {
			step(false)
		}
		return knee, landing, a.JointWorld(toonchar.VRMHips)[13]
	}
	first, low, rest := jump(30)
	other, _, _ := jump(100)
	if diff := matDiff(first, other); diff > .005 {
		t.Fatalf("airborne pose depends on idle duration: %v", diff)
	}
	if rest-low < .035 {
		t.Fatalf("missing landing compression and recovery: %f, %f", low, rest)
	}
}

func TestVRMTransitionClips(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	legacy := &toonchar.VRMMocapLibrary{Clips: map[string]*toonchar.VRMMocapClip{}}
	for name, clip := range lib.Clips {
		switch name {
		case "takeoff", "land", "tread", "swim":
			if clip.Loop != (name == "swim" || name == "tread") {
				t.Errorf("incorrect loop mode for %s", name)
			}
		default:
			legacy.Clips[name] = clip
		}
	}
	// Compare both paths at the same elapsed time, including the waterline in the server's root space.
	sample := func(l *toonchar.VRMMocapLibrary, fps int, scale float32) [4]math3d.Mat4 {
		root := math3d.Scale(math3d.Vec3{X: scale, Y: scale, Z: scale})
		elapsed := 0
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(l)
		play := func(st toonchar.AnimState, frames int) math3d.Mat4 {
			prev := a.JointWorld(toonchar.VRMHips)[13]
			for i := range frames {
				elapsed++
				st.Time = float32(elapsed) / float32(fps)
				a.Update(time.Second/time.Duration(fps), root, st)
				hip := a.JointWorld(toonchar.VRMHips)[13]
				if math.IsNaN(float64(hip)) || (prev > 0 && math.Abs(float64(hip-prev))*float64(fps) > 6) {
					t.Fatalf("hip discontinuity at %d Hz frame %d: %.3f to %.3f", fps, i, prev, hip)
				}
				prev = hip
			}
			return a.JointWorld(toonchar.VRMLeftHand)
		}
		play(toonchar.AnimState{}, fps)
		ts := play(toonchar.AnimState{Airborne: true}, fps/10)
		play(toonchar.AnimState{Airborne: true}, fps*4/10)
		if l == lib {
			left, right := a.JointWorld(toonchar.VRMLeftHand), a.JointWorld(toonchar.VRMRightHand)
			if math.Abs(float64(left[14]-right[14])) < .18 || math.Abs(float64(left[13]-right[13])) < .06 {
				t.Errorf("airborne arms locked in a horizontal pose at %d Hz: dy %.3f dz %.3f", fps, left[13]-right[13], left[14]-right[14])
			}
		}
		land := play(toonchar.AnimState{}, fps/10)
		play(toonchar.AnimState{}, fps)
		var water [2]math3d.Mat4
		for i, speed := range []float32{0, 5.2} {
			st := toonchar.AnimState{Swimming: true, Speed: speed}
			play(st, fps)
			var high, low [2]bool
			for range 2 * fps {
				water[i] = play(st, 1)
				for side, bone := range []int{toonchar.VRMLeftHand, toonchar.VRMRightHand} {
					y := a.JointWorld(bone)[13]
					high[side] = high[side] || y > .57
					low[side] = low[side] || y < .53
				}
				if l == lib {
					hip, head := a.JointWorld(toonchar.VRMHips)[13], a.JointWorld(toonchar.VRMHead)[13]
					if hip > .64 || hip < .2 || head < .55 {
						t.Fatalf("waterline mismatch at %.1f m/s: hips %.3f head %.3f", speed, hip, head)
					}
				}
			}
			if l == lib && speed > 0 && (high != [2]bool{true, true} || low != [2]bool{true, true}) {
				t.Errorf("missing stroke contact at scale %.2f: high %v, low %v", scale, high, low)
			}
		}
		return [4]math3d.Mat4{ts, land, water[0], water[1]}
	}
	old, reference := sample(legacy, 60, 1), sample(lib, 60, 1)
	sample(lib, 60, toonchar.BodyScaleFactor(0))
	sample(lib, 60, toonchar.BodyScaleFactor(4))
	for i, name := range []string{"takeoff", "land", "tread", "swim"} {
		if matDiff(old[i], reference[i]) < .01 {
			t.Errorf("%s unchanged from legacy fallback", name)
		}
	}
	for _, fps := range []int{30, 120} {
		for i, m := range sample(lib, fps, 1) {
			if d := matDiff(m, reference[i]); d > .15 {
				t.Errorf("phase %d differs at %d Hz by %.3f", i, fps, d)
			}
		}
	}
}

func TestVRMFeetOnTerrain(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	makeAnimator := func() *toonchar.VRMAnimator {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		return a
	}
	const s float32 = 1.17
	root := math3d.Translate(math3d.Vec3{X: 20, Y: 3, Z: 40}).Mul(math3d.RotateY(1.2)).Mul(math3d.Scale(math3d.Vec3{X: s, Y: s, Z: s}))
	ground := func(x, z float32) float32 { return 3 + .29*(x-20) - .17*(z-40) }
	for _, fps := range []int{30, 60, 120} {
		a := makeAnimator()
		for range fps {
			a.UpdateOnGround(time.Second/time.Duration(fps), root, toonchar.AnimState{}, ground)
		}
		for _, joint := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
			foot := a.JointWorld(joint)
			err := foot[13] - ground(foot[12], foot[14]) - s*avatar.Rig.RestWorld[joint][13]
			if math.Abs(float64(err)) > .006 {
				t.Errorf("%d fps ankle %d clearance error %.4f", fps, joint, err)
			}
		}
	}
	for _, st := range []toonchar.AnimState{{Airborne: true}, {Swimming: true}, {Flying: true}, {Down: true}, {MountPose: toonchar.MountPoseStraddle}} {
		a := makeAnimator()
		a.UpdateOnGround(time.Second/60, root, st, func(float32, float32) float32 { t.Fatal("sampled terrain for excluded pose"); return 0 })
	}
	// A low step under the toe must support the sole even when both sides of the ankle are over the lower tread.
	for _, fps := range []int{30, 60, 120} {
		a := makeAnimator()
		curb := func(x, z float32) float32 {
			if z > -.13 {
				return .09
			}
			return 0
		}
		for range fps {
			a.UpdateOnGround(time.Second/time.Duration(fps), math3d.Mat4Identity(), toonchar.AnimState{}, curb)
		}
		for _, joint := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
			foot := a.JointWorld(joint)
			toe := foot.TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[joint][13], Z: .155})
			if joint == toonchar.VRMRightFoot {
				ball := foot.TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[joint][13], Z: .065})
				t.Logf("%d Hz step toe %.5f m ball %.5f m", fps, toe.Y, ball.Y)
				if ball.Z <= -.13 || math.Abs(float64(ball.Y-.09)) > .003 {
					t.Errorf("unsupported ball: %+v", ball)
				}
			}
			if toe.Z <= -.13 || toe.Y < .087 {
				t.Errorf("%d Hz foot %d misses step: toe=%+v ankle=%g,%g", fps, joint, toe, foot[13], foot[14])
			}
		}
	}
	// A discontinuity under one foot must not pull the character onto a neighbouring roof.
	a, b := makeAnimator(), makeAnimator()
	for range 30 {
		a.UpdateOnGround(time.Second/60, root, toonchar.AnimState{}, func(x, z float32) float32 { return 12 })
		b.Update(time.Second/60, root, toonchar.AnimState{})
	}
	if matDiff(a.JointWorld(toonchar.VRMLeftFoot), b.JointWorld(toonchar.VRMLeftFoot)) > 1e-5 {
		t.Fatal("snapped to a distant surface")
	}
	// Compare the same contact window on the unmodified clip and the grounded clip.
	a, b = makeAnimator(), makeAnimator()
	var start, rawStart float32
	for i := 0; i <= 148; i++ {
		walk := toonchar.AnimState{Speed: 1.65}
		transform := math3d.Translate(math3d.Vec3{Z: float32(i) * walk.Speed / 60})
		a.UpdateOnGround(time.Second/60, transform, walk, func(float32, float32) float32 { return 0 })
		b.Update(time.Second/60, transform, walk)
		if i == 138 {
			start = a.JointWorld(toonchar.VRMLeftFoot)[14]
			rawStart = b.JointWorld(toonchar.VRMLeftFoot)[14]
		}
	}
	slip := math.Abs(float64(a.JointWorld(toonchar.VRMLeftFoot)[14] - start))
	rawSlip := math.Abs(float64(b.JointWorld(toonchar.VRMLeftFoot)[14] - rawStart))
	t.Logf("stance drift before %.5f m, after %.5f m", rawSlip, slip)
	if slip > .008 || slip >= rawSlip {
		t.Errorf("stance drift %.5f vs raw %.5f", slip, rawSlip)
	}
}

func TestVRMGaitClock(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	// Far characters solve the same pose on alternate frames. Compare actual feet after one second of sprinting.
	feet := func(hz int) [2]math3d.Vec3 {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		for i := 1; i <= hz; i++ {
			a.Update(time.Second/time.Duration(hz), math3d.Mat4Identity(), toonchar.AnimState{Time: float32(i) / float32(hz), Speed: 7.5})
		}
		return [2]math3d.Vec3{a.JointWorld(toonchar.VRMLeftFoot).TransformPoint(math3d.Vec3{}), a.JointWorld(toonchar.VRMRightFoot).TransformPoint(math3d.Vec3{})}
	}
	referenceFeet := feet(60)
	for i, foot := range feet(10) {
		if d := foot.Sub(referenceFeet[i]).Len(); d > .01 {
			t.Errorf("foot %d moved %.4f m under reduced update rate", i, d)
		}
	}
	// A pause must not replay a backlog of contacts on the first resumed frame.
	a := toonchar.NewVRMAnimator(avatar.Rig)
	a.SetMocap(lib)
	sprint := toonchar.AnimState{Speed: 9, BodyScale: .92}
	root := math3d.Scale(math3d.Vec3{X: .92, Y: .92, Z: .92})
	for range 60 {
		a.Update(time.Second/60, root, sprint)
	}
	phase := a.StepPhase()
	a.Update(0, root, sprint)
	if a.StepPhase() != phase {
		t.Fatal("a zero duration advanced the gait clock")
	}
	a.Update(5*time.Second, root, sprint)
	if delta := math.Mod(1+float64(a.StepPhase()-phase), 1); delta < .4 || delta >= .5 {
		t.Fatalf("unexpected catch-up of %.4f cycles", delta)
	}

	sample := func(scale float32, hz int) []float64 {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		root := math3d.Scale(math3d.Vec3{X: scale, Y: scale, Z: scale})
		var phases []float64
		for _, speed := range []float32{0, 1, 4, 7.5, 0} {
			for range hz {
				a.Update(time.Second/time.Duration(hz), root, toonchar.AnimState{Speed: speed, BodyScale: scale})
			}
			phases = append(phases, float64(a.StepPhase()))
		}
		return phases
	}
	for _, scale := range []float32{.92, 1, 1.08} {
		reference := sample(scale, 120)
		for _, hz := range []int{10, 15, 20, 24, 30, 50, 60, 90, 144} {
			for i, v := range sample(scale, hz) {
				if d := math.Abs(math.Remainder(v-reference[i], 1)); d > .008 {
					t.Errorf("scale %g at %d Hz, stage %d: %.4f cycle drift", scale, hz, i, d)
					break
				}
			}
		}
	}
	for _, scale := range []float32{.92, 1, 1.08} {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		st := toonchar.AnimState{Speed: 1, BodyScale: scale}
		root := math3d.Scale(math3d.Vec3{X: scale, Y: scale, Z: scale})
		for range 60 {
			a.Update(time.Second/60, root, st)
		}
		start := a.StepPhase()
		for range 30 {
			a.Update(time.Second/60, root, st)
		}
		cycles := math.Mod(float64(a.StepPhase()-start)+1, 1)
		if distance := cycles * 1.32 * float64(scale); math.Abs(distance-.5) > .002 {
			t.Errorf("scale %g: %.4f m of stride for 0.5 m travel", scale, distance)
		}
	}
}

func TestVRMStandingTurn(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	// Starting a walk halfway through the pivot should not instantly drop the lifted shoe.
	t.Run("interrupt", func(t *testing.T) {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		flat := func(float32, float32) float32 { return 0 }
		var last [2]math3d.Vec3
		for i := -60; i <= 11; i++ {
			st := toonchar.AnimState{Time: float32(i+60) / 60}
			if i > 0 {
				st.YawVel = math.Pi / 2
			}
			if i == 11 {
				st.Speed = 1.5
			}
			a.UpdateOnGround(time.Second/60, math3d.RotateY(float32(max(0, i))*math.Pi/120), st, flat)
			for k, j := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
				p := a.JointWorld(j).TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[j][13], Z: .065})
				if i == 11 && p.Sub(last[k]).Len() > .03 {
					t.Errorf("foot %d jumped %.4f m on walk start", k, p.Sub(last[k]).Len())
				}
				last[k] = p
			}
		}
	})
	t.Run("incline", func(t *testing.T) {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		ground := func(x, z float32) float32 { return .16*x - .12*z }
		for i := -60; i <= 120; i++ {
			yaw := float32(max(i, 0)) * math.Pi / 120
			if i > 60 {
				yaw = math.Pi - yaw
			}
			a.UpdateOnGround(time.Second/60, math3d.RotateY(yaw), toonchar.AnimState{Time: float32(i+60) / 60}, ground)
			if i < 0 {
				continue
			}
			for _, j := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
				for _, z := range []float32{-.065, .065, .155} {
					p := a.JointWorld(j).TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[j][13], Z: z})
					if clearance := p.Y - ground(p.X, p.Z); clearance < -.006 {
						t.Fatalf("foot %d sunk %.4f m into slope at frame %d", j, -clearance, i)
					}
				}
			}
		}
	})
	for _, hz := range []int{20, 60, 120} {
		for _, rate := range []float32{-2 * math.Pi, -math.Pi / 2, math.Pi / 2, 2 * math.Pi} {
			a := toonchar.NewVRMAnimator(avatar.Rig)
			a.SetMocap(lib)
			dt := time.Second / time.Duration(hz)
			flat := func(x, z float32) float32 { return 0 }
			var prev, baseline [2]math3d.Vec3
			var peaks [2]float32
			var slip float32
			for i := -hz; i <= 2*hz; i++ {
				yaw := float32(3.05) + rate*float32(min(max(i, 0), hz))/float32(hz)
				velocity := float32(0)
				if i > 0 && i <= hz {
					velocity = rate
				}
				root := math3d.RotateY(yaw)
				a.UpdateOnGround(dt, root, toonchar.AnimState{Time: float32(i+hz) / float32(hz), YawVel: velocity}, flat)
				var motion [2]float32
				for k, j := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
					p := a.JointWorld(j).TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[j][13], Z: .065})
					if i == 0 {
						baseline[k] = p
					}
					if i > 0 {
						peaks[k] = max(peaks[k], p.Y-baseline[k].Y)
						motion[k] = float32(math.Hypot(float64(p.X-prev[k].X), float64(p.Z-prev[k].Z)))
						if i == 2*hz && math.Abs(float64(p.Y-baseline[k].Y)) > .01 {
							t.Errorf("foot %d did not settle: %v", k, p)
						}
					}
					prev[k] = p
				}
				if i > 0 && i <= hz {
					slip += min(motion[0], motion[1])
				}
			}
			t.Logf("%d Hz rad/s %.2f support travel %.5f lifts %v", hz, rate, slip, peaks)
			if slip > .04 || min(peaks[0], peaks[1]) < .02 {
				t.Errorf("turn missing support or alternating steps at %d Hz", hz)
			}
		}
	}
}

func TestVRMStopRecovery(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	flat := func(float32, float32) float32 { return 0 }
	t.Run("jumpDuringStop", func(t *testing.T) {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		for i := -120; i <= 10; i++ {
			speed := float32(7.5)
			if i > 0 {
				speed *= float32(math.Exp(-20 * float64(i) / 60))
			}
			a.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Speed: speed, Time: float32(i+120) / 60})
		}
		before := a.JointWorld(toonchar.VRMHips)
		a.Update(time.Second/60, math3d.Mat4Identity(), toonchar.AnimState{Airborne: true, Time: 131.0 / 60})
		after := a.JointWorld(toonchar.VRMHips)
		if rise := after[13] - before[13]; rise > .06 {
			t.Fatalf("hip popped %.4f m at takeoff", rise)
		}
	})
	for _, hz := range []int{20, 60, 120} {
		a := toonchar.NewVRMAnimator(avatar.Rig)
		a.SetMocap(lib)
		dt := time.Second / time.Duration(hz)
		var loaded math3d.Vec3
		for i := -2 * hz; i <= hz; i++ {
			speed := float32(7.5)
			if i > 0 {
				speed = 7.5 * float32(math.Exp(-20*float64(i)/float64(hz)))
			}
			root := math3d.Translate(math3d.Vec3{Z: min(0, float32(i)*7.5/float32(hz))})
			a.UpdateOnGround(dt, root, toonchar.AnimState{Speed: speed, Time: float32(i)/float32(hz) + 2}, flat)
			hips := a.JointWorld(toonchar.VRMHips).TransformPoint(math3d.Vec3{})
			if i == hz/5 {
				loaded = hips
			}
			if i >= hz/5 {
				for _, idx := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
					foot := a.JointWorld(idx)
					for _, z := range []float32{-.065, .065, .155} {
						probe := foot.TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[idx][13], Z: z})
						if probe.Y < -.005 {
							t.Fatalf("%d Hz frame %d foot %d below ground: %.5f", hz, i, idx, probe.Y)
						}
					}
				}
			}
			if i == hz {
				drop, shift := hips.Y-loaded.Y, hips.Z-loaded.Z
				t.Logf("%d Hz drop %.4f m, shift %.4f m", hz, drop, shift)
				if drop < .025 || drop > .11 || shift < .012 || shift > .07 {
					t.Errorf("%d Hz missing or excessive braking response", hz)
				}
			}
		}
	}
}

func TestVRMLaunch(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	flat := func(float32, float32) float32 { return 0 }
	for _, hz := range []int{20, 60, 120} {
		for _, speed := range []float32{1.65, 4, 7.5} {
			a := toonchar.NewVRMAnimator(avatar.Rig)
			a.SetMocap(lib)
			dt := time.Second / time.Duration(hz)
			var start [2]math3d.Vec3
			var idleHip float32
			for i := -hz; i <= hz/5; i++ {
				sec := float32(max(i, 0)) / float32(hz)
				// Match the client speed filter while the root already travels at the requested velocity.
				v := speed * float32(1-math.Exp(-20*float64(sec)))
				root := math3d.Translate(math3d.Vec3{Z: sec * speed})
				a.UpdateOnGround(dt, root, toonchar.AnimState{Speed: v, Time: float32(i)/float32(hz) + 1}, flat)
				var displacement, height [2]float32
				for k, j := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
					p := a.JointWorld(j).TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[j][13], Z: .065})
					if i == 0 {
						start[k] = p
					}
					displacement[k] = p.Z - start[k].Z
					height[k] = p.Y
				}
				if i == hz/20 && (math.Abs(float64(displacement[0])) > .04 || height[0] > .025 || height[1] < .01) {
					t.Errorf("%d Hz %.2f m/s at 50 ms: slide %.4f, support %.4f, swing %.4f", hz, speed, displacement[0], height[0], height[1])
				}
				hip := a.JointWorld(toonchar.VRMHips)[14] - sec*speed
				if i == 0 {
					idleHip = hip
				}
				if speed == 7.5 {
					if i == hz/20 && (hip-idleHip < .02 || hip-idleHip > .045) {
						t.Errorf("%d Hz: sprint weight transfer %.4f", hz, hip-idleHip)
					}
					if i == hz/5 && (height[0] < .1 || math.Abs(float64(hip-idleHip)) > .005) {
						t.Errorf("%d Hz: foot or pelvis held past push-off, lift %.4f hip offset %.4f", hz, height[0], hip-idleHip)
					}
				}
			}
		}
	}
}

// Measure the same forefoot marker while it stays near the floor, including turns that cross the yaw seam. Also check the toe through the release.
func TestVRMWalkingTurn(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	flat := func(x, z float32) float32 { return 0 }
	const speed float32 = 1.65
	for _, hz := range []int{20, 30, 60, 120} {
		for _, rate := range []float32{-3, -1.57, 1.57, 3} {
			a := toonchar.NewVRMAnimator(avatar.Rig)
			a.SetMocap(lib)
			var prev [2][2]math3d.Vec3
			var slip, peak, low float32
			var samples int
			for i := 0; i <= 4*hz; i++ {
				sec := float32(i) / float32(hz)
				theta := float64(rate * sec)
				pos := math3d.Vec3{X: speed / rate * float32(1-math.Cos(theta)), Z: speed / rate * float32(math.Sin(theta))}
				root := math3d.Translate(pos).Mul(math3d.RotateY(float32(theta)))
				a.UpdateOnGround(time.Second/time.Duration(hz), root, toonchar.AnimState{Speed: speed, YawVel: rate, Time: sec}, flat)
				for k, j := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
					m := a.JointWorld(j)
					for idx, z := range []float32{.065, .155} {
						q := m.TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[j][13], Z: z})
						last := prev[k][idx]
						prev[k][idx] = q
						if i <= hz {
							continue
						}
						low = min(low, q.Y)
						if max(q.Y, last.Y) > .006 {
							continue
						}
						d := float32(math.Hypot(float64(q.X-last.X), float64(q.Z-last.Z)))
						if idx == 0 {
							slip += d
							samples++
						} else {
							peak = max(peak, d)
						}
					}
				}
			}
			if samples < hz/3 || slip > .14 || peak > .036 || low < -.001 {
				t.Errorf("%d Hz turn %g: %d forefoot samples, drift %.4f m, toe peak %.4f m, floor %.4f m", hz, rate, samples, slip, peak, low)
			}
		}
	}
}

// Check both ends of the rolling sole in world space. A solver that never lands or that drags both feet along the ground must fail too.
func TestVRMRunningContacts(t *testing.T) {
	raw, err := os.ReadFile("../../apps/client/resources/zones/hero/aeloria_hero.glb")
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := toonchar.LoadVRMAvatarBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../apps/client/assets/anims/vrm_mocap.bin")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := toonchar.LoadVRMMocapBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, hz := range []int{30, 60, 120} {
		for _, tc := range []struct{ speed, rate, scale, grade, cross float32 }{
			{3.2, 1.57, 1, 0, 0}, {4.2, 0, 1, 0, 0}, {4.2, 1.57, 1, 0, 0}, {4.2, -1.57, .92, 0, 0}, {7.5, 1.57, 1.08, 0, 0},
			{4.2, 3, 1, 0, 0}, {4.2, -3, 1, 0, 0},
			{4.2, 0, 1, .12, 0}, {4.2, 0, 1, -.12, 0}, {4.2, -1.57, .92, -.12, 0}, {4.2, 1.57, 1, .12, 0}, {4.2, 1.57, 1, .20, 0},
			{7.5, 1.57, 1.08, .12, 0}, {7.5, 1.57, 1, 0, -.20}, {7.5, -1.57, 1, 0, .20},
		} {
			ground := func(x, z float32) float32 { return tc.grade*z + tc.cross*x }
			a := toonchar.NewVRMAnimator(avatar.Rig)
			a.SetMocap(lib)
			var prev [2][2]math3d.Vec3
			var slip, low, flight float32
			var contacts [2]int
			for i := 0; i <= 4*hz; i++ {
				sec := float32(i) / float32(hz)
				theta := float64(tc.rate * sec)
				pos := math3d.Vec3{Z: tc.speed * sec}
				if tc.rate != 0 {
					r := tc.speed / tc.rate
					pos = math3d.Vec3{X: r * float32(1-math.Cos(theta)), Z: r * float32(math.Sin(theta))}
				}
				pos.Y = ground(pos.X, pos.Z)
				root := math3d.Translate(pos).Mul(math3d.RotateY(float32(theta))).Mul(math3d.Scale(math3d.Vec3{X: tc.scale, Y: tc.scale, Z: tc.scale}))
				a.UpdateOnGround(time.Second/time.Duration(hz), root, toonchar.AnimState{Speed: tc.speed, YawVel: tc.rate, Time: sec, BodyScale: tc.scale}, ground)
				gap := float32(math.MaxFloat32)
				for k, j := range []int{toonchar.VRMLeftFoot, toonchar.VRMRightFoot} {
					m := a.JointWorld(j)
					for idx, z := range []float32{-.065, .155} {
						q := m.TransformPoint(math3d.Vec3{Y: -avatar.Rig.RestWorld[j][13], Z: z})
						q.Y -= ground(q.X, q.Z)
						last := prev[k][idx]
						prev[k][idx] = q
						gap = min(gap, q.Y)
						if i > hz && max(q.Y, last.Y) <= .006 {
							contacts[k]++
							slip += float32(math.Hypot(float64(q.X-last.X), float64(q.Z-last.Z)))
						}
					}
				}
				if i > hz {
					low = min(low, gap)
					flight = max(flight, gap)
				}
			}
			if min(contacts[0], contacts[1]) < 1 || slip > .025 || low < -.0005 || flight < .10 {
				t.Errorf("%d Hz %+v: contacts %v, drift %.4f m, floor %.4f m, flight %.4f m", hz, tc, contacts, slip, low, flight)
			}
		}
	}
}
