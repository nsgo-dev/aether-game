package main

import (
	"bytes"
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Client frame budget gate: a crowded hub (50 players, 30 monsters, live combat VFX and particles) must build each frame's draw lists, nameplates and minimap in at most frameBudgetP95 of CPU time at the 95th percentile, and the Low graphics preset must issue at least 30% fewer draw calls than High.
const (
	frameBudgetP95      = 8 * time.Millisecond
	frameBudgetWarmup   = 20
	frameBudgetFrames   = 240
	frameBudgetPlayers  = 50
	frameBudgetMonsters = 30
	// lowPresetDrawRatio is the most draw calls Low may issue as a fraction of High.
	lowPresetDrawRatio = 0.70
	// frameBudgetRaceSlowdown scales the budget when the test binary runs under the race detector, which instruments every memory access of the frame build (the same approach as cmd/loadtest's capacity gate); the 8 ms target itself is checked by the plain run of the headless client CI job.
	frameBudgetRaceSlowdown = 8
	// frameBudgetCoverSlowdown scales the budget when the binary is built with coverage counters (scripts/coverage-check.sh).
	frameBudgetCoverSlowdown = 2
)

func testRaceEnabled() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}
	return false
}

// frameBudgetLimit is the p95 limit for this test binary.
func frameBudgetLimit() time.Duration {
	limit := frameBudgetP95
	if testRaceEnabled() {
		limit *= frameBudgetRaceSlowdown
	}
	if testing.CoverMode() != "" {
		limit *= frameBudgetCoverSlowdown
	}
	return limit
}

// crowdedHubSnapshot builds a hub snapshot around the plaza: the local player plus players-1 others in rings out to 40 m (some mounted, gliding, shielded or buffed), monsters camps in front of the camera (some casting or enraged), and the town NPCs at their posts.
func crowdedHubSnapshot(players, monsters int, tick uint64) protocol.Snapshot {
	terrain := world.OverworldTerrain()
	t := float64(tick) / 20
	snap := protocol.Snapshot{Tick: tick, Zone: protocol.ZoneHub}
	for i := range players {
		var x, z float32
		if i > 0 {
			ring := 3 + float64(i%5)*8
			ang := float64(i)*2.399 + t*0.15
			x = float32(math.Cos(ang) * ring)
			z = float32(math.Sin(ang)*ring) - 6
		} else {
			x, z = 4+float32(t)*0.4, 8
		}
		p := protocol.PlayerSnapshot{
			PeerID:     netplay.PeerID(i + 1),
			Name:       fmt.Sprintf("旅人%d", i+1),
			Class:      uint8(i % 3),
			Gender:     uint8(i % 2),
			Appearance: protocol.DefaultAppearance(uint8(i % 3)),
			X:          x,
			Y:          world.GroundHeight(terrain, x, z),
			Z:          z,
			Yaw:        float32(i) * 0.7,
			HP:         900, MaxHP: 1000, Mana: 400, MaxMana: 500,
		}
		p.Appearance.HairColor = uint8(i % 8)
		p.Appearance.OutfitColor = uint8(i % 12)
		switch i % 10 {
		case 3:
			p.MountID = uint8(1 + i%5)
		case 5:
			p.Flags |= protocol.PlayerFlagShielded
			p.Buffs = []protocol.BuffView{{Kind: 1, Stacks: 1, RemainingSec: 12}}
		case 7:
			p.Flags |= protocol.PlayerFlagGliding
			p.Y += 3
		}
		if i%4 == 1 {
			p.CastingSlot = 1
			p.CastProgress = 0.5
		}
		snap.Players = append(snap.Players, p)
	}
	for i := range monsters {
		ang := float64(i) * 0.4
		dist := 18 + float64(i%6)*5
		x := float32(math.Sin(ang)*dist) + 4
		z := 8 - float32(math.Cos(ang*0.5)*dist)
		add := protocol.AddSnapshot{
			EntityID: uint32(5000 + i),
			Kind:     uint8(1 + i%4),
			Element:  uint8(1 + i%5),
			Level:    uint8(5 + i%20),
			Name:     fmt.Sprintf("怪物%d", i),
			X:        x,
			Y:        world.GroundHeight(terrain, x, z),
			Z:        z,
			Yaw:      float32(i) * 0.9,
			HP:       700, MaxHP: 1000,
		}
		switch i % 5 {
		case 1:
			add.AIState, add.CastProgress = protocol.MobAICast, 0.4
		case 2:
			add.AIState = protocol.MobAIEnrage
		}
		snap.Adds = append(snap.Adds, add)
	}
	for i, npc := range world.TownNPCs {
		snap.NPCs = append(snap.NPCs, protocol.NPCSnapshot{NPCIdx: uint8(i), X: npc.X, Y: world.GroundHeight(terrain, npc.X, npc.Z), Z: npc.Z, Yaw: npc.Yaw})
	}
	return snap
}

// crowdedHubCombat returns n combat events between the crowd and the monsters, cycling through hits, crits, heals, reactions and bursts.
func crowdedHubCombat(snap protocol.Snapshot, n int, base uint32) []protocol.CombatEvent {
	kinds := []uint8{protocol.EventCastHit, protocol.EventCritHit, protocol.EventHeal, protocol.EventReaction, protocol.EventSkillBurst, protocol.EventCritHeal}
	evs := make([]protocol.CombatEvent, 0, n)
	for i := range n {
		p := snap.Players[i%len(snap.Players)]
		m := snap.Adds[i%len(snap.Adds)]
		evs = append(evs, protocol.CombatEvent{
			ID: base + uint32(i), Kind: kinds[i%len(kinds)], SourcePeer: uint32(p.PeerID), TargetID: m.EntityID,
			FromX: p.X, FromZ: p.Z, ToX: m.X, ToZ: m.Z, Value: int32(100 + i), Label: "flame",
		})
	}
	return evs
}

// startFrameBudgetHub starts the headless client in the hub (software GPU) and returns it once the renderer has drawn a frame.
func startFrameBudgetHub(t *testing.T) *clientApp {
	t.Helper()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "frame-budget",
			name:          "旅行者",
			classIdx:      1,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(160, 90), nsgotest.ManualFrames())
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		app.Advance(time.Second / 30)
		if snap, ok := state.session.Snapshot(); ok && snap.Zone == protocol.ZoneHub && state.renderer.frames > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !state.renderer.ready() || state.renderer.frames == 0 || state.renderer.dev == nil {
		t.Fatalf("hub renderer did not draw: ready=%v frames=%d status=%q", state.renderer.ready(), state.renderer.frames, state.gpuStatus.Get())
	}
	state.renderer.sceneMode = sceneWorld
	return state
}

type frameBudgetResult struct {
	p50, p95, max time.Duration
	drawCalls     float64
}

// runFrameBudget applies preset, then builds frameBudgetFrames crowded-hub frames (after a warm-up) and returns their CPU build times; drawFrames of them are fully encoded and submitted to the software GPU to read the real per-pass draw-call counts.
func runFrameBudget(t *testing.T, state *clientApp, preset string, drawFrames int) frameBudgetResult {
	t.Helper()
	s := state.settingsSnapshot()
	if !applyPreset(&s, preset) {
		t.Fatalf("unknown preset %q", preset)
	}
	state.applySettings(s, false)
	r := &state.renderer
	dev := r.dev
	terrain := world.OverworldTerrain()
	local := netplay.PeerID(1)
	var plates []worldPlate
	var mm minimapSnapshot
	now := time.Now()
	var vfx []activeVFX
	builds := make([]time.Duration, 0, frameBudgetFrames)
	for i := range frameBudgetWarmup + frameBudgetFrames {
		now = now.Add(time.Second / 60)
		snap := crowdedHubSnapshot(frameBudgetPlayers, frameBudgetMonsters, uint64(i))
		// A steady stream of combat: 6 new events a frame, each alive for 0.6 s (about 220 live effects).
		for _, ev := range crowdedHubCombat(snap, 6, uint32(i*6)) {
			vfx = append(vfx, activeVFX{ev: ev, startedAt: now, duration: 600 * time.Millisecond})
			if r.particles != nil && !r.vfxOff {
				r.particles.SpawnCombatEvent(ev)
			}
		}
		vfx = slices.DeleteFunc(vfx, func(v activeVFX) bool { return now.Sub(v.startedAt) > v.duration })

		start := time.Now()
		if _, err := r.buildScene(dev, 1280, 720, snap, local, 0, 0.4, 0.34, 11.8, 0, 0xff, 0, vfx, now, false, 0, false); err != nil {
			t.Fatalf("buildScene: %v", err)
		}
		plates = buildWorldPlatesInto(plates, snap, local, terrain)
		buildMinimapSnapshotInto(&mm, snap, local, 0, 0.4)
		elapsed := time.Since(start)
		// Hand the frame's buffer uploads to the device so they do not pile up between measured frames; this is outside the timed section.
		f := dev.BeginFrame(now)
		dev.EndFrame(f)
		if i >= frameBudgetWarmup {
			builds = append(builds, elapsed)
		}
	}

	var draws int
	for i := range drawFrames {
		now = now.Add(time.Second / 60)
		snap := crowdedHubSnapshot(frameBudgetPlayers, frameBudgetMonsters, uint64(frameBudgetWarmup+frameBudgetFrames+i))
		f := dev.BeginFrame(now)
		if err := r.draw(f, snap, local, 0, 0.4, 0.34, 11.8, 0, 0xff, 0, vfx, now, false, 0, false); err != nil {
			t.Fatalf("draw: %v", err)
		}
		dev.EndFrame(f)
		draws += r.stats.draws.total()
		original, commands := 0, 0
		for _, d := range r.charDraws {
			if d.Mesh == nil || !d.Mesh.Valid() || d.Material == nil || d.SkinPalette == nil {
				continue
			}
			passes := 1
			if d.Material.HasOutline() {
				passes++
			}
			commands += passes
			original += passes * max(1, int(d.VRMInstances))
		}
		if commands != r.stats.draws.character || commands >= original {
			t.Errorf("character commands = %d, expected %d from %d unbatched", r.stats.draws.character, commands, original)
		}
		objects := countEnvDraws(r.envDraws, toonchar.EnvAdditive)
		if preset == "high" && (r.stats.draws.additive == 0 || r.stats.draws.additive >= objects) {
			t.Errorf("expected additive batching, got %d commands for %d objects", r.stats.draws.additive, objects)
		}
		t.Logf("%s frame %d draw calls: %+v total=%d additive objects=%d unbatched character=%d", preset, i, r.stats.draws, r.stats.draws.total(), objects, original)
	}

	slices.Sort(builds)
	pct := func(q float64) time.Duration { return builds[min(len(builds)-1, int(q*float64(len(builds))))] }
	return frameBudgetResult{p50: pct(0.50), p95: pct(0.95), max: builds[len(builds)-1], drawCalls: float64(draws) / float64(max(1, drawFrames))}
}

func TestCrowdedHubFrameBudgetAndLowPresetDrawCalls(t *testing.T) {
	if testing.Short() {
		t.Skip("frame budget gate builds hundreds of crowded frames")
	}
	state := startFrameBudgetHub(t)
	limit := frameBudgetLimit()

	high := runFrameBudget(t, state, "high", 4)
	low := runFrameBudget(t, state, "low", 4)
	t.Logf("high: build p50=%v p95=%v max=%v, %.1f draw calls/frame", high.p50, high.p95, high.max, high.drawCalls)
	t.Logf("low:  build p50=%v p95=%v max=%v, %.1f draw calls/frame", low.p50, low.p95, low.max, low.drawCalls)

	if high.p95 > limit {
		t.Errorf("High preset CPU frame build p95 = %v, budget %v (50 players, 30 monsters, live VFX)", high.p95, limit)
	}
	if low.p95 > limit {
		t.Errorf("Low preset CPU frame build p95 = %v, budget %v", low.p95, limit)
	}
	if high.drawCalls == 0 {
		t.Fatal("High preset issued no draw calls; the crowded hub did not render")
	}
	if low.drawCalls > lowPresetDrawRatio*high.drawCalls {
		t.Errorf("Low preset issues %.1f draw calls/frame, High %.1f: Low must issue at most %.0f%% of High", low.drawCalls, high.drawCalls, lowPresetDrawRatio*100)
	}
}

func TestSceneDrawCallsCountsEachPass(t *testing.T) {
	high := sceneDrawCalls(nil, 7, 12, 30, true, true, false, nil, renderSettings{Bloom: true, SSAO: true}, true)
	if got, want := high.total(), 30+12+7+1+1+1+1+1+1; got != want {
		t.Fatalf("high total = %d (%+v), want %d", got, high, want)
	}
	low := sceneDrawCalls(nil, 7, 12, 0, false, true, false, nil, renderSettings{}, true)
	if low.additive != 0 || low.trails != 0 || low.shadow != 0 {
		t.Fatalf("VFX-off frame counted additive/trail/shadow draws: %+v", low)
	}
	if got, want := low.total(), 12+1+1+1; got != want {
		t.Fatalf("low total = %d (%+v), want %d", got, low, want)
	}
}

// Compare actual pixels against one submission per object, including a second batch with a nonzero instance offset.
func TestAdditiveInstances(t *testing.T) {
	const format = gpu.FormatRGBA8Unorm
	sr := gpu.NewSoftwareRendererWithConfig(96, 64, format, gpu.FormatDepth24Plus, 1)
	defer sr.Close()
	dev := sr.Device()
	cam, err := render3d.NewCameraBuffer(nil, dev)
	if err != nil {
		t.Fatal(err)
	}
	eye := scene3d.NewPerspectiveCamera(math3d.Vec3{Z: 3}, .85, 1.5, .1, 50)
	eye.LookAt(math3d.Vec3{}, math3d.Vec3Up())
	cam.WriteCamera(eye)
	opts := render3d.DefaultShadowMapOptions()
	opts.Resolution = 64
	shadow, err := render3d.NewDirectionalShadowMap(nil, dev, opts)
	if err != nil {
		t.Fatal(err)
	}
	defaults, err := render3d.NewMaterialDefaults(nil, dev, render3d.MaterialDefaultsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := toonchar.NewEnvRenderer(nil, dev, toonchar.EnvRendererOptions{CameraLayout: cam.Layout(), ShadowLayout: shadow.Layout(), ColorFormat: format, DepthFormat: gpu.FormatDepth24Plus})
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := render3d.UploadMesh(nil, dev, verticalDiscMesh(16), render3d.MeshUpload{})
	if err != nil {
		t.Fatal(err)
	}
	var draws []toonchar.EnvDraw
	for i, col := range [][4]float32{{1, .15, .05, .7}, {.1, .25, 1, .7}} {
		mat, err := pipe.NewMaterial(nil, dev, defaults, toonchar.EnvMaterialDesc{Emissive: 1 - .3*float32(i), BaseColor: col}, "glow")
		if err != nil {
			t.Fatal(err)
		}
		for j := range 4 {
			yaw := float32(.25)
			if j == 3 {
				yaw = -.6
			}
			xf := trsYMat4(float32(j)*.8-1.2, float32(i)-.5, 0, yaw, .26, .26, .26)
			draws = append(draws, toonchar.EnvDraw{Mesh: mesh, Material: mat, Transform: xf, Blend: toonchar.EnvAdditive})
		}
	}
	// Interleave both materials so the test also exercises the stable material sort.
	draws = []toonchar.EnvDraw{draws[0], draws[4], draws[1], draws[5], draws[2], draws[6], draws[3], draws[7]}
	render := func(single bool) []byte {
		pipe.Begin()
		enc := dev.BeginEncoder()
		pass := enc.BeginRenderPass(gpu.RenderPassDesc{
			ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: core.RGB(0)}},
			DepthStencil:     &gpu.DepthStencilAttachment{DepthLoadOp: gpu.LoadClear, DepthStoreOp: gpu.StoreDiscard, ClearDepth: 1},
		})
		submit := func(ds []toonchar.EnvDraw) {
			if err := pipe.Draw(dev, pass, cam.BindGroup(), shadow.BindGroup(), toonchar.EnvSceneAtmosphere{SunDirection: math3d.Vec3{Y: -1}}, toonchar.EnvAdditive, ds...); err != nil {
				t.Fatal(err)
			}
		}
		if single {
			for i := range draws {
				submit(draws[i : i+1])
			}
		} else {
			submit(draws)
		}
		pass.End()
		dev.Submit(enc.Finish())
		sr.WaitIdle()
		if err := sr.LastError(); err != nil {
			t.Fatal(err)
		}
		return bytes.Clone(sr.Image().Pix)
	}
	want := render(true)
	if got := pipe.AdditiveDrawCalls(); got != len(draws) {
		t.Fatalf("reference submitted %d draws", got)
	}
	var bright int
	for i := 0; i < len(want); i += 4 {
		if want[i] > 0 || want[i+2] > 0 {
			bright++
		}
	}
	if bright < 100 {
		t.Fatalf("only %d visible pixels", bright)
	}
	if got := render(false); !bytes.Equal(got, want) {
		t.Fatalf("instancing changed the rendered discs (%d lit pixels in reference)", bright)
	}
	// The unlit discs can share a batch across rotations. The last lit disc needs a different normal matrix.
	if got := pipe.AdditiveDrawCalls(); got != 3 {
		t.Fatalf("submitted %d draws, want 3", got)
	}
}

func TestVRMCharacterBatchBoundaries(t *testing.T) {
	sr := gpu.NewSoftwareRendererWithConfig(32, 32, gpu.FormatRGBA8Unorm, gpu.FormatDepth24Plus, 1)
	defer sr.Close()
	dev := sr.Device()
	var r toonRenderer
	var palettes []*render3d.GPUSkinPalette
	for i := range 8 {
		pal, err := render3d.NewGPUSkinPalette(nil, dev, render3d.SkinPaletteOptions{})
		if err != nil {
			t.Fatal(err)
		}
		palettes = append(palettes, pal)
		if i == 6 {
			r.charDraws = append(r.charDraws, toonchar.Draw{FaceSDF: true})
		}
		start := len(r.charDraws)
		r.charDraws = append(r.charDraws, toonchar.Draw{SkinPalette: pal, FlatFace: true}, toonchar.Draw{SkinPalette: pal, HairHalo: i == 2}, toonchar.Draw{SkinPalette: pal, FaceSoft: .04})
		joints := make([]math3d.Mat4, toonchar.VRMJointCount)
		for j := range joints {
			joints[j] = math3d.Mat4Identity()
		}
		r.vrmRanges = append(r.vrmRanges, vrmDrawRange{start: start, end: len(r.charDraws), anim: &peerAnimState{palette: pal, lastJoints: joints, paletteDirty: true}})
	}
	if err := r.batchVRMCharacters(dev); err != nil {
		t.Fatal(err)
	}
	// The third layer must batch again after the second layer diverges. Keep the singleton and the unrelated draw before the final pair.
	want := []int{0, 0, 0, 0, 0, 5, 5, 5, -1, 6, 6, 6}
	slots := []uint32{0, 0, 2, 3, 0, 0, 0, 0, 0, 0, 0, 0}
	counts := []uint32{5, 2, 0, 2, 5, 0, 0, 0, 0, 2, 2, 2}
	if len(r.charDraws) != len(want) {
		t.Fatalf("draw count = %d, want %d", len(r.charDraws), len(want))
	}
	for i, d := range r.charDraws {
		if d.VRMFirst != slots[i] || d.VRMInstances != counts[i] || (want[i] < 0 && !d.FaceSDF) || (want[i] >= 0 && d.SkinPalette != palettes[want[i]]) || d.HairHalo != (i == 2) {
			t.Fatalf("unexpected part %d: %+v", i, d)
		}
	}
	for i, pal := range palettes {
		wantJoints := []int{5, 0, 0, 0, 0, 1, 2, 0}[i] * toonchar.VRMJointCount
		if pal.JointCount() != wantJoints {
			t.Fatalf("actor %d uploaded %d joints, want %d", i, pal.JointCount(), wantJoints)
		}
	}
	// The third actor leaves the group without evaluating a new pose.
	follower := r.vrmRanges[2].anim
	r.charDraws = []toonchar.Draw{{SkinPalette: follower.palette}}
	r.vrmRanges = []vrmDrawRange{{start: 0, end: 1, anim: follower}}
	if err := r.batchVRMCharacters(dev); err != nil {
		t.Fatal(err)
	}
	if follower.paletteDirty || follower.palette.JointCount() != toonchar.VRMJointCount {
		t.Fatal("singleton reused a stale palette")
	}

}
