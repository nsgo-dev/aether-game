package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/gpu"
)

// A caster above the center of a horizontal receiver moves out of the way
// while the player stands still. Only the shadow pass sees the caster.
func TestStationaryShadows(t *testing.T) {
	sr := gpu.NewSoftwareRendererWithConfig(32, 32, gpu.FormatRGBA8Unorm, gpu.FormatDepth32Float, 1)
	defer sr.Close()
	dev := sr.Device()
	var r toonRenderer
	if err := r.setup(nil, dev, ""); err != nil {
		t.Fatal(err)
	}
	cam := scene3d.NewPerspectiveCamera(math3d.Vec3{Y: 5}, .8, 1, .1, 20)
	cam.LookAt(math3d.Vec3{}, math3d.Vec3{Z: -1})
	r.camera.WriteCamera(cam)
	sf := sceneFrame{zone: protocol.ZoneHub, wb: weatherBlend{sunDir: math3d.Vec3{Y: -1}, shadowStrength: .7}}
	atmo := toonchar.EnvSceneAtmosphere{SunDirection: sf.wb.sunDir, SunColor: [3]float32{1, 1, 1}, SunIntensity: 1, SkyAmbient: [3]float32{.3, .3, .3}}
	ground := toonchar.EnvDraw{Mesh: r.discMesh, Material: r.matSandstone, Transform: math3d.Mat4Identity()}
	r.shadowCasters = []shadowCaster{{mesh: r.sphereMesh, transform: math3d.Translate(math3d.Vec3{Y: 3})}}
	draw := func(wantCasters int) int {
		t.Helper()
		r.stats.draws.shadow = 0
		enc := dev.BeginEncoder()
		if err := r.encodeShadows(dev, enc, sf); err != nil {
			t.Fatal(err)
		}
		if got := r.stats.draws.shadow; got != wantCasters {
			t.Fatalf("tick %d drew %d casters, want %d", r.shadowTick, got, wantCasters)
		}
		pass := enc.BeginRenderPass(gpu.RenderPassDesc{
			ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}},
			DepthStencil:     &gpu.DepthStencilAttachment{DepthLoadOp: gpu.LoadClear, DepthStoreOp: gpu.StoreDiscard, ClearDepth: 1},
		})
		r.envPipe.Begin()
		if err := r.envPipe.Draw(dev, pass, r.camera.BindGroup(), r.shadowMap.BindGroup(), atmo, toonchar.EnvOpaque, ground); err != nil {
			t.Fatal(err)
		}
		pass.End()
		dev.Submit(enc.Finish())
		sr.WaitIdle()
		if err := sr.LastError(); err != nil {
			t.Fatal(err)
		}
		return int(sr.Image().RGBAAt(16, 16).R)
	}
	shade := draw(1)
	draw(0) // Stable light and static geometry reuse the map even on an even tick.
	sf.movingCaster = true
	r.shadowCasters[0].transform[12] = 4
	draw(0)
	lit := draw(1)
	if shade <= 0 || lit-shade < lit/4 {
		t.Fatalf("expected ambient fill and a visible cast shadow, red channel shaded=%d lit=%d", shade, lit)
	}
	sf.movingCaster = false
	sf.wb.sunDir = math3d.Vec3{X: .1, Y: -1}.Norm()
	draw(0)
	draw(1)
	sf.wb.shadowStrength -= .1
	draw(0)
	draw(1)
	r.shadowsOff = true
	sf.movingCaster = true
	draw(0)
	draw(0)
	r.shadowsOff = false
	draw(1)

	// Keep the same receiver and shadow map while turning a lamp on, moving it behind the surface, then leaving its range.
	sf.movingCaster = false
	base := draw(0)
	atmo.PointLights = []render3d.PointLight{{Position: math3d.Vec3{Y: 2}, Color: math3d.Vec3{X: 1}, Intensity: 10, Range: 5}}
	if near := draw(0); near <= base+5 {
		t.Fatalf("point light did not illuminate the ground: base=%d lit=%d", base, near)
	}
	atmo.PointLights[0].Position.Y = -2
	if below := draw(0); below != base {
		t.Fatalf("lamp below the ground lit its top face: %d vs %d", below, base)
	}
	atmo.PointLights[0].Position.Y = 6
	if far := draw(0); far != base {
		t.Fatalf("light escaped its radius: %d vs %d", far, base)
	}
	atmo.PointLights[0].Position.Y = 2
	draw(0)
	atmo.PointLights = nil
	if off := draw(0); off != base {
		t.Fatalf("point light persisted after leaving the scene: %d vs %d", off, base)
	}
}

func TestPlazaLightsFadeAndCull(t *testing.T) {
	var r toonRenderer
	r.hubTorchAnchors = []math3d.Vec3{{X: 2, Y: 2}}
	r.hubLanternAnchors = []math3d.Vec3{{Y: 3, Z: 14}}
	var frustum viewFrustum
	origin := math3d.Vec3{}
	eye := math3d.Vec3{X: 2, Y: 1.75, Z: 10}
	if got := r.plazaLights(origin, eye, frustum, 0, 0); len(got) != 0 || len(r.envDraws) != 0 {
		t.Fatal("daylight must not submit any lamps or halos")
	}
	if got := r.plazaLights(origin, eye, frustum, 0, 1); len(got) != 3 || len(r.envDraws) != 2 {
		t.Fatalf("got %d lights and %d halos", len(got), len(r.envDraws))
	}
	if glow := r.envDraws[0].Transform; glow[12] != eye.X || glow[13] != eye.Y || glow[14] <= 0 {
		t.Fatal("the glow should sit on the camera side of the flame without drifting off center")
	}
	r.envDraws = r.envDraws[:0]
	r.vfxOff = true
	if got := r.plazaLights(origin, eye, frustum, 0, 1); len(got) != 3 || len(r.envDraws) != 0 {
		t.Fatal("disabling effects should keep the lighting and remove halos")
	}
	if got := r.plazaLights(math3d.Vec3{X: 40}, eye, frustum, 0, .5); len(got) != 3 || got[1].Intensity <= 0 || got[1].Intensity >= 4.5 {
		t.Fatal("distant lamps should fade smoothly at dusk")
	}
	if got := r.plazaLights(math3d.Vec3{X: 60}, eye, frustum, 0, 1); len(got) != 0 {
		t.Fatal("distant town lights should be culled")
	}
	frustum.planes[0] = [4]float32{1, 0, 0, -7.5}
	if got := r.plazaLights(origin, eye, frustum, 0, 1); len(got) != 1 || got[0].Position.X != r.hubTorchAnchors[0].X {
		t.Fatal("keep only the offscreen torch whose light reaches the visible ground")
	}
}
