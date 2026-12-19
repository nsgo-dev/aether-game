//go:build !js

package main

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCaptureEnemyModelsInGame draws the Windrise enemy models through the game's own renderer (headless, on NSGo's software GPU) at one of their camps: the four together at gameplay distance, then each one beside the VRM hero, front and back. It writes 1280x760 PNGs to AETHER_ENEMY_CAPTURE_DIR for model review (AGENTS.md, Kiln Models).
func TestCaptureEnemyModelsInGame(t *testing.T) {
	outDir := os.Getenv("AETHER_ENEMY_CAPTURE_DIR")
	if outDir == "" {
		t.Skip("set AETHER_ENEMY_CAPTURE_DIR to capture the Windrise enemy models in game")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	camps := map[string]world.MonsterCampDef{}
	for _, c := range world.MonsterCamps {
		if et, ok := world.EnemyTypeOfCamp(c); ok && et.Biome == world.BiomeWindrise {
			if _, seen := camps[et.ID]; !seen {
				camps[et.ID] = c
			}
		}
	}
	ids := []string{"gale-slime", "ruin-scout", "void-adept", "storm-colossus"}
	for _, id := range ids {
		if _, ok := camps[id]; !ok {
			t.Fatalf("no Windrise camp for %s", id)
		}
	}
	type shot struct {
		name             string
		ids              []string
		yaw, pitch, dist float32
		facing           float32
	}
	shots := []shot{{name: "gameplay", ids: ids, pitch: .36, dist: 11, facing: 3.1416}}
	for _, id := range ids {
		dist := float32(4.6)
		if id == "storm-colossus" {
			dist = 7.4
		}
		shots = append(shots,
			shot{name: id + "-front", ids: []string{id}, yaw: .35, pitch: .1, dist: dist},
			shot{name: id + "-back", ids: []string{id}, yaw: .35, pitch: .1, dist: dist, facing: 3.1416})
	}

	// enemyAt places shot enemy i relative to the hero standing at (hx, hz).
	enemyAt := func(sh shot, i int, hx, hz float32) (x, z float32) {
		if len(sh.ids) == 1 {
			return hx + 1.7, hz - .6
		}
		x, z = hx+(float32(i)-1.5)*2.8, hz-7
		if sh.ids[i] == "storm-colossus" {
			z -= 1.5
		}
		return x, z
	}

	var renderer toonRenderer
	var setupErr, renderErr error
	var ready, placed bool
	var hx, hz float32
	cur := shots[0]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:      "enemy-capture-gpu",
			DepthFormat: gpu.FormatDepth24Plus,
			Style:       core.Style{Width: core.Pt(1280), Height: core.Pt(760)},
			OnReady: func(dev *gpu.Device) {
				setupErr = renderer.setup(cx, dev, "")
				ready = true
			},
			OnFrame: func(frame *gpu.Frame) {
				if setupErr != nil || renderErr != nil || !placed {
					return
				}
				terrain := renderer.terrain
				snap := protocol.Snapshot{
					Zone: protocol.ZoneHub,
					Players: []protocol.PlayerSnapshot{{
						PeerID: netplay.PeerID(1), Name: "旅行者",
						X: hx, Y: world.GroundHeight(terrain, hx, hz), Z: hz, Yaw: cur.facing,
						HP: 1200, MaxHP: 1200, Appearance: protocol.DefaultAppearance(0),
					}},
				}
				for i, id := range cur.ids {
					c := camps[id]
					x, z := enemyAt(cur, i, hx, hz)
					snap.Adds = append(snap.Adds, protocol.AddSnapshot{
						EntityID: uint32(10 + i), Kind: c.Kind, Element: c.Element, Level: c.Level, Name: c.Name,
						X: x, Y: world.GroundHeight(terrain, x, z), Z: z, Yaw: cur.facing, HP: int32(c.MaxHP), MaxHP: int32(c.MaxHP),
					})
				}
				renderer.sceneMode = sceneWorld
				renderErr = renderer.draw(frame, snap, netplay.PeerID(1), 0, cur.yaw, cur.pitch, cur.dist, 0, 0, 0, nil, renderer.startTime.Add(2*time.Second), false, 0, false)
			},
		})
	})
	for range 20 {
		if ready {
			break
		}
		app.Advance(32)
	}
	if setupErr != nil || !ready {
		t.Fatalf("setup: ready=%v err=%v", ready, setupErr)
	}
	// Stand the hero where, in the camera's own collision world (camera.go), every shot's eye sits at its full distance and sees each enemy without a prop or the terrain in between, so the captures show the models rather than a wall or a tree.
	cw, _ := renderer.cameraWorldFor(protocol.ZoneHub, 0)
	terrain := renderer.terrain
	clearSight := func(from, to math3d.Vec3) bool {
		d := to.Sub(from)
		l := d.Len()
		if l < 1e-3 {
			return true
		}
		yaw := float32(math.Atan2(float64(d.X), float64(d.Z)))
		pitch := float32(math.Asin(float64(d.Y / l)))
		return solveCameraDistance(from, yaw, pitch, l, cw) >= l-.3
	}
	open := func(x, z float32) bool {
		if world.DistrictAt(x, z) >= 0 {
			return false
		}
		if _, roof := world.DistrictRoof(terrain, x, z); roof {
			return false
		}
		p := math3d.Vec3{X: x, Y: world.GroundHeight(terrain, x, z) + 1, Z: z}
		for _, b := range cw.boxes {
			if expandAABB(b, 1.2).Contains(p) {
				return false
			}
		}
		return true
	}
	good := func(x, z float32) bool {
		if !open(x, z) {
			return false
		}
		for _, sh := range shots {
			focus := math3d.Vec3{X: x, Y: world.GroundHeight(terrain, x, z) + cameraLift, Z: z}
			pitch := clampCamPitch(sh.pitch)
			if sh.pitch <= 0 {
				pitch = clampCamPitch(cameraPitch)
			}
			want := clampZoom(sh.dist, cw)
			if solveCameraDistance(focus, sh.yaw, pitch, want, cw) < want-.05 {
				return false
			}
			eye := focus.Add(cameraDir(sh.yaw, pitch).Scale(want))
			for i := range sh.ids {
				ex, ez := enemyAt(sh, i, x, z)
				if !open(ex, ez) {
					return false
				}
				if !clearSight(math3d.Vec3{X: ex, Y: world.GroundHeight(terrain, ex, ez) + .8, Z: ez}, eye) {
					return false
				}
			}
		}
		return true
	}
	// Search outward from the Windrise camps for the nearest such spot.
	for r := float32(0); r <= 40 && !placed; r += 1.5 {
		for _, id := range ids {
			c := camps[id]
			steps := max(1, int(r*4))
			for k := 0; k < steps && !placed; k++ {
				a := float64(k) / float64(steps) * 2 * math.Pi
				x, z := c.X+r*float32(math.Cos(a)), c.Z+r*float32(math.Sin(a))
				if good(x, z) {
					hx, hz, placed = x, z, true
				}
			}
			if placed {
				break
			}
		}
	}
	if !placed {
		t.Fatal("no open spot near the Windrise camps for the capture")
	}
	t.Logf("capturing at (%.1f, %.1f)", hx, hz)

	for _, sh := range shots {
		cur = sh
		// Reset the gameplay camera so its first step snaps to the new pose instead of easing in (camera.go); a few frames let the scene settle. The software GPU takes tens of seconds per frame, so keep this short.
		renderer.camRig.reset()
		for range 3 {
			app.Advance(32)
		}
		if setupErr != nil {
			t.Fatalf("setup: %v", setupErr)
		}
		if renderErr != nil {
			t.Fatalf("render %s: %v", sh.name, renderErr)
		}
		for _, id := range sh.ids {
			if renderer.enemyModels[id] == nil {
				t.Fatalf("%s: enemy model %s not loaded", sh.name, id)
			}
		}
		img, err := app.GPUReadPixels("id:enemy-capture-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", sh.name, err)
		}
		f, err := os.Create(filepath.Join(outDir, fmt.Sprintf("ingame-%s.png", sh.name)))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
