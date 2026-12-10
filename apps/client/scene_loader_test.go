package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestWorldScenesYAMLValidAndBuild(t *testing.T) {
	assets := scenemodel.NewAssets(os.DirFS("."))
	for _, tc := range []struct {
		rel           string
		wantLayers    []string
		minDrawables  int
	}{
		{
			rel:          "scenes/hub.scene.yaml",
			wantLayers:   []string{"lights_and_cameras", "architecture", "fountain", "foliage", "sky_backdrop"},
			minDrawables: 200,
		},
		{
			rel:          "scenes/dungeon.scene.yaml",
			wantLayers:   []string{"lights_and_cameras", "arena", "sky_backdrop"},
			minDrawables: 45,
		},
	} {
		doc, err := loadSceneDoc(tc.rel)
		if err != nil {
			t.Fatalf("loadSceneDoc(%s): %v", tc.rel, err)
		}
		layerSeen := make(map[string]bool, len(doc.Layers))
		for _, l := range doc.Layers {
			layerSeen[l.Name] = true
		}
		for _, wl := range tc.wantLayers {
			if !layerSeen[wl] {
				t.Fatalf("%s missing expected layer %q", tc.rel, wl)
			}
		}

		root := scene3d.NewNode("root")
		built, err := scenemodel.Build(doc, root, assets)
		if err != nil {
			t.Fatalf("scenemodel.Build(%s): %v", tc.rel, err)
		}
		if len(built.Drawables) < tc.minDrawables {
			t.Fatalf("%s built %d drawables, want >= %d", tc.rel, len(built.Drawables), tc.minDrawables)
		}
		if len(built.Lights) == 0 || len(built.Cameras) == 0 {
			t.Fatalf("%s missing light (%d) or camera (%d)", tc.rel, len(built.Lights), len(built.Cameras))
		}
		t.Logf("%s OK: %d layers, %d drawables, %d lights, %d cameras",
			tc.rel, len(doc.Layers), len(built.Drawables), len(built.Lights), len(built.Cameras))
	}
}

func TestAuditScenesRenderGPU(t *testing.T) {
	if os.Getenv("AETHER_AUDIT_SCENES") == "" {
		t.Skip("set AETHER_AUDIT_SCENES=1 to render Hub & Dungeon .scene.yaml GPU audit frames")
	}

	var renderer toonRenderer
	var setupErr, renderErr error
	var curZone uint8 = protocol.ZoneHub
	baseNow := time.Now()
	step := 0

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:      "scene-audit-gpu",
			DepthFormat: gpu.FormatDepth24Plus,
			Style:       core.Style{Width: core.Pt(640), Height: core.Pt(380)},
			OnReady: func(dev *gpu.Device) {
				setupErr = renderer.setup(cx, dev, "")
			},
			OnFrame: func(frame *gpu.Frame) {
				if setupErr != nil || renderErr != nil {
					return
				}
				step++
				snap := protocol.Snapshot{
					Zone: curZone,
					Players: []protocol.PlayerSnapshot{
						{
							PeerID:     netplay.PeerID(1),
							Name:       "旅行者",
							X:          0,
							Y:          0,
							Z:          6.5,
							Yaw:        3.14,
							HP:         1200,
							MaxHP:      1200,
							Appearance: protocol.DefaultAppearance(0),
						},
					},
					Boss: protocol.BossSnapshot{
						X:     0,
						Y:     0,
						Z:     -5.5,
						Yaw:   0,
						HP:    8500,
						MaxHP: 10000,
					},
				}
				renderErr = renderer.draw(
					frame, snap, netplay.PeerID(1), 0,
					0, 0.28, 12.5,
					0, 0, 0, nil,
					baseNow.Add(time.Duration(step)*100*time.Millisecond),
					false, 0, false,
				)
			},
		})
	})

	shots := []struct {
		name string
		zone uint8
	}{
		{name: "hub", zone: protocol.ZoneHub},
		{name: "dungeon", zone: protocol.ZoneDungeon},
	}
	for _, sh := range shots {
		curZone = sh.zone
		app.Advance(32)
		app.Advance(32)
		if setupErr != nil {
			t.Fatalf("setup: %v", setupErr)
		}
		if renderErr != nil {
			t.Fatalf("render %s: %v", sh.name, renderErr)
		}
		if len(renderer.hubStaticProps) == 0 || len(renderer.hubBackdrop) == 0 {
			t.Fatalf("hub scene failed to load: static=%d backdrop=%d", len(renderer.hubStaticProps), len(renderer.hubBackdrop))
		}
		if len(renderer.dungeonStaticProps) == 0 || len(renderer.dungeonBackdrop) == 0 {
			t.Fatalf("dungeon scene failed to load: static=%d backdrop=%d", len(renderer.dungeonStaticProps), len(renderer.dungeonBackdrop))
		}
		img, err := app.GPUReadPixels("id:scene-audit-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", sh.name, err)
		}
		outPath := filepath.Join("/tmp", "audit_scene_"+sh.name+".png")
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", outPath, err)
		}
		f.Close()
		t.Logf("rendered %s scene audit: %s (hubStatic=%d hubBackdrop=%d dungStatic=%d dungBackdrop=%d)",
			sh.name, outPath, len(renderer.hubStaticProps), len(renderer.hubBackdrop), len(renderer.dungeonStaticProps), len(renderer.dungeonBackdrop))
	}
}
