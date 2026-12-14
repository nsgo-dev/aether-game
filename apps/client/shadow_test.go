package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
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
}
