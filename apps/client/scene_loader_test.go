package main

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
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
		rel          string
		wantLayers   []string
		minDrawables int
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
		{
			rel:          "scenes/dungeon_frost.scene.yaml",
			wantLayers:   []string{"lights_and_cameras", "arena", "sky_backdrop"},
			minDrawables: 25,
		},
		{
			rel:          "scenes/dungeon_astral.scene.yaml",
			wantLayers:   []string{"lights_and_cameras", "arena", "sky_backdrop"},
			minDrawables: 20,
		},
	} {
		doc, err := loadSceneDoc(tc.rel)
		if err != nil {
			t.Fatalf("loadSceneDoc(%s): %v", tc.rel, err)
		}
		layerSeen := make(map[string]bool, len(doc.Layers))
		for _, l := range doc.Layers {
			layerSeen[l.Name] = true
			checkFieldObjects(t, l.Objects)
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
	var curWing uint8 = 0
	var view string
	gaitFrame := -1
	mode := os.Getenv("AETHER_AUDIT_GAIT")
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
					Zone:           curZone,
					EncounterIndex: curWing,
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
				distance, pitch, yaw := float32(12.5), float32(.28), float32(0)
				renderer.sceneMode = sceneWorld
				switch view {
				default:
					for _, spot := range world.FastTravelSpots[world.FirstDistrict:] {
						if view == spot.ID || view == spot.ID+"_vista" || view == spot.ID+"_street" || view == spot.ID+"_detail" {
							snap.Players[0].X, snap.Players[0].Z = spot.X, spot.Z
							snap.Players[0].Y = world.GroundHeight(renderer.terrain, spot.X, spot.Z)
							distance, pitch = 16, .21
							if view == spot.ID+"_detail" {
								// Use the placed building's local frontage so the audit follows edits to a district layout.
								model, front, rangeM := "canal_house", float32(4), float32(5.9)
								switch spot.ID {
								case "shrine":
									model, front, rangeM = "vermilion_gate", 1.8, 9.7
								case "fjord":
									model, front, rangeM = "red_cabin", 4.93, 3.82
								case "sun":
									model, front, rangeM = "lotus_column", 1.76, 3.74
								case "azure":
									model, front, rangeM = "white_villa", 3.68, 3.94
								}
								for _, prop := range world.DistrictLayouts[spot.ID] {
									if prop.Model != model {
										continue
									}
									sn, cs := math.Sincos(float64(prop.Yaw))
									hero := &snap.Players[0]
									hero.X = spot.X + prop.X + float32(sn)*front*prop.Scale
									hero.Z = spot.Z + prop.Z + float32(cs)*front*prop.Scale
									hero.Y = world.GroundHeight(renderer.terrain, hero.X, hero.Z)
									distance, pitch, yaw = rangeM*prop.Scale, .065, prop.Yaw+.12
									break
								}
							} else if view == spot.ID+"_street" {
								x, z := spot.X, spot.Z-8
								switch spot.ID {
								case "canal":
									x -= 6.8
								case "azure":
									x -= 3
								}
								snap.Players[0].X, snap.Players[0].Z = x, z
								snap.Players[0].Y = world.GroundHeight(renderer.terrain, x, z)
								distance, pitch, yaw = 6, .095, .46
							} else if view != spot.ID {
								distance, pitch, yaw = 34, .55, -.37
								snap.Players[0].Z -= 10
								snap.Players[0].Y += 3
								snap.Players[0].Flags |= protocol.PlayerFlagGliding
							}
							break
						}
					}
				case "actors":
					snap.Players = nil
					distance = 8.5
					snap.Adds = []protocol.AddSnapshot{
						{EntityID: 1, Kind: 2, X: -5.15, Element: protocol.ElementPyro},
						{EntityID: 2, Kind: 3, X: -3.43, Element: protocol.ElementCryo},
						{EntityID: 3, Kind: 4, X: -0.35},
						{EntityID: 4, Kind: 0, X: 1.85},
					}
					snap.Pets = []protocol.PetSnapshot{{EntityID: 5, Kind: protocol.PetKindSummon, ModelID: 4, X: -1.95, Z: 1.5}}
					snap.Drops = []protocol.LootDropSnapshot{{DropID: 1, X: -4.2, Z: 1.6, Rarity: 2}}
				case "cottage", "inn":
					x := float32(-21.1)
					distance, pitch, yaw = 12.2, .05, .56
					if view == "inn" {
						x = 24.5
						distance, pitch, yaw = 13, .24, 0
					}
					snap.Players[0].X, snap.Players[0].Y, snap.Players[0].Z = x, world.GroundHeight(world.OverworldTerrain(), x, -13), -13
				case "ore":
					snap.Players[0].X, snap.Players[0].Z = 11, 5.1
					distance = 3.6
				case "beasts":
					snap.Players = nil
					distance = 5.7
					for i := range 3 {
						snap.Pets = append(snap.Pets, protocol.PetSnapshot{EntityID: uint32(i + 1), Kind: protocol.PetKindHunterBeast, ModelID: uint8(i + 1), X: float32(i)*2.15 - 3.32, Yaw: .65})
					}
				case "glider":
					snap.Players[0].Flags |= protocol.PlayerFlagGliding
					snap.Players[0].Y = 4
					distance = 6.3
				case "vista":
					renderer.sceneMode = sceneVistaLauncher
				case "bosses":
					snap.Players = nil
					snap.Adds = []protocol.AddSnapshot{
						{EntityID: 6, Name: "【世界首领】龙脊霜龙守卫", Kind: 4, X: -4.5, Element: protocol.ElementCryo},
						{EntityID: 7, Name: "【世界首领】琥珀古岩巨像", Kind: 4, X: .8, Element: protocol.ElementPyro},
					}
					distance = 10.8
				}
				stamp := time.Duration(step) * 100 * time.Millisecond
				if gaitFrame >= 0 {
					// Fixed 24 fps timeline, independent of GPU readback and extra redraws.
					stamp = time.Duration(gaitFrame+1) * time.Second / 24
					hero := &snap.Players[0]
					t := float32(gaitFrame) / 24
					hero.X = -5 + 1.8*min(max(t-.25, 0), 1) + 5.6*min(max(t-1.25, 0), .75)
					hero.Z = 8 - 5.6*min(max(t-2, 0), 1.42)
					hero.Yaw = math.Pi / 2
					if t >= 2 {
						hero.Yaw = math.Pi
					}
					flight := min(max((t-2.45)/.75, 0), 1)
					hero.Y = 5.6 * flight * (1 - flight)
					distance, pitch, yaw = 3.45, .08, -.43
					if mode == "transitions" && gaitFrame >= 96 {
						snap.Tick = uint64(gaitFrame)
						hero.X, hero.Z, hero.Yaw = -13, 35+5.2*min(max(t-5.25, 0), 1.3), 0
						surface, depth, ok := world.WaterSurfaceAt(renderer.terrain, hero.X, hero.Z)
						if !ok || depth < .55 {
							renderErr = fmt.Errorf("swim path outside pond at %.2f, %.2f", hero.X, hero.Z)
							return
						}
						hero.MoveMode = protocol.MoveModeSwim
						hero.Y = surface - .55
						distance, pitch, yaw = 3.2, .21, 1.04
					} else if mode == "bridge" {
						hero.X, hero.Z = -69.65+2.3*min(max(t-.54, 0), 3.05), 190
						hero.Yaw = math.Pi / 2
						hero.Y = renderer.supportHeight(hero.X, hero.Z)
						distance, pitch, yaw = 3.72, .52, -.28
					}
				}
				renderErr = renderer.draw(
					frame, snap, netplay.PeerID(1), 0,
					yaw, pitch, distance,
					0, 0, 0, nil,
					renderer.startTime.Add(stamp),
					false, 0, false,
				)
			},
		})
	})

	type shot struct {
		name string
		zone uint8
		wing uint8
	}
	shots := []shot{
		{name: "ore", zone: protocol.ZoneHub},
		{name: "actors", zone: protocol.ZoneHub},
		{name: "hub", zone: protocol.ZoneHub, wing: 0},
		{name: "dungeon_0", zone: protocol.ZoneDungeon, wing: 0},
		{name: "dungeon_1", zone: protocol.ZoneDungeon, wing: 1},
		{name: "dungeon_2", zone: protocol.ZoneDungeon, wing: 2},
		{name: "dungeon_3", zone: protocol.ZoneDungeon, wing: 3},
		{name: "dungeon_4", zone: protocol.ZoneDungeon, wing: 4},
		{name: "dungeon_5", zone: protocol.ZoneDungeon, wing: 5},
		{name: "beasts", zone: protocol.ZoneHub},
		{name: "glider", zone: protocol.ZoneHub},
		{name: "vista", zone: protocol.ZoneHub},
		{name: "bosses", zone: protocol.ZoneHub},
		{name: "cottage", zone: protocol.ZoneHub},
		{name: "inn", zone: protocol.ZoneHub},
	}
	for _, spot := range world.FastTravelSpots[world.FirstDistrict:] {
		shots = append(shots, shot{name: spot.ID, zone: protocol.ZoneHub}, shot{name: spot.ID + "_vista", zone: protocol.ZoneHub}, shot{name: spot.ID + "_street", zone: protocol.ZoneHub}, shot{name: spot.ID + "_detail", zone: protocol.ZoneHub})
	}
	gaitStart := len(shots)
	if mode != "" {
		frames := 96
		if mode == "transitions" {
			frames += 96
		}
		for i := range frames {
			shots = append(shots, shot{name: fmt.Sprintf("gait_%03d", i), zone: protocol.ZoneHub})
		}
	}
	for idx, sh := range shots {
		if idx >= gaitStart {
			gaitFrame = idx - gaitStart
		}
		view = sh.name
		curZone = sh.zone
		curWing = sh.wing
		app.Advance(32)
		if gaitFrame < 0 {
			app.Advance(32)
		}
		if setupErr != nil {
			t.Fatalf("setup: %v", setupErr)
		}
		if renderErr != nil {
			t.Fatalf("render %s: %v", sh.name, renderErr)
		}
		if len(renderer.hubStaticProps) == 0 || len(renderer.hubBackdrop) == 0 {
			t.Fatalf("hub scene failed to load: static=%d backdrop=%d", len(renderer.hubStaticProps), len(renderer.hubBackdrop))
		}
		for w := range renderer.dungeonStaticProps {
			if len(renderer.dungeonStaticProps[w]) == 0 || len(renderer.dungeonBackdrop[w]) == 0 {
				t.Fatalf("dungeon wing %d failed to load: static=%d backdrop=%d", w, len(renderer.dungeonStaticProps[w]), len(renderer.dungeonBackdrop[w]))
			}
		}
		// Check the submitted meshes after batching and culling, including the distant view where no fine layers should survive.
		if strings.HasSuffix(view, "_detail") || strings.HasSuffix(view, "_vista") {
			var fine, mid, triangles int
			for _, d := range renderer.envDraws {
				for _, name := range districtProps {
					for level, part := range renderer.field[name].relief {
						if part.mesh != d.Mesh {
							continue
						}
						if level == 0 {
							mid++
						} else {
							fine++
						}
						triangles += int(d.Mesh.IndexCount() / 3)
					}
				}
			}
			if strings.HasSuffix(view, "_detail") && (fine == 0 || mid == 0) || strings.HasSuffix(view, "_vista") && fine != 0 {
				t.Fatalf("%s: unexpected relief draws mid=%d fine=%d", view, mid, fine)
			}
			t.Logf("%s: relief draws mid=%d fine=%d triangles=%d", view, mid, fine, triangles)
		}
		img, err := app.GPUReadPixels("id:scene-audit-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", sh.name, err)
		}
		outDir := os.Getenv("AETHER_CAPTURE_DIR")
		if outDir == "" {
			outDir = os.TempDir()
		}
		outPath := filepath.Join(outDir, "audit_scene_"+sh.name+".png")
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode %s: %v", outPath, err)
		}
		f.Close()
		t.Logf("rendered %s scene audit: %s (wing=%d dungStatic=%d dungBackdrop=%d)",
			sh.name, outPath, sh.wing, len(renderer.dungeonStaticProps[sh.wing%3]), len(renderer.dungeonBackdrop[sh.wing%3]))
	}
}
