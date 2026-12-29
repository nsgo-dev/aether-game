package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo-game/pkg/scenemodel"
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
						{EntityID: 1, Kind: 2, X: -5.15, Element: protocol.ElementEmber},
						{EntityID: 2, Kind: 3, X: -3.43, Element: protocol.ElementFrost},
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
						{EntityID: 6, Name: "【世界首领】龙脊霜龙守卫", Kind: 4, X: -4.5, Element: protocol.ElementFrost},
						{EntityID: 7, Name: "【世界首领】琥珀古岩巨像", Kind: 4, X: .8, Element: protocol.ElementEmber},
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

// testResourceRoot is where the app's resources/ tree lives for this test process. Headless go test runs in the package directory, so it is resources/ there. Under 'nsgo test -target', the tests run inside a packaged app whose resources sit where NSGo's ReadAsset looks for them: Contents/Resources of the macOS bundle, the executable's directory elsewhere.
func testResourceRoot() string {
	if st, err := os.Stat("resources"); err == nil && st.IsDir() {
		return "resources"
	}
	exe, err := os.Executable()
	if err != nil {
		return "resources"
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(filepath.Dir(exe), "..", "Resources")
	}
	return filepath.Dir(exe)
}

// preloadZoneAssetsFromDisk fills store with every zone file from resources/zones, as if each zone had finished downloading. TestMain runs it on the client's store.
func preloadZoneAssetsFromDisk(store *zoneAssetStore) error {
	root := testResourceRoot()
	for _, z := range lazyAssetZones() {
		for _, f := range z.files {
			data, err := os.ReadFile(filepath.Join(root, "zones", z.id, filepath.FromSlash(f)))
			if err != nil {
				return err
			}
			store.put(f, data)
		}
	}
	return nil
}

// diskZoneReader stands in for cx.ReadAsset: it answers from resources/ on disk, but only on flush, so callbacks arrive after the request returns as they do in the engine. missing lists asset paths ("zones/world/pets/pet_fox.glb") to fail as not found.
type diskZoneReader struct {
	queue   []func()
	urls    []string
	missing map[string]bool
}

func (d *diskZoneReader) read(uri string, done func([]byte, error)) {
	d.urls = append(d.urls, uri)
	d.queue = append(d.queue, func() {
		rel := strings.TrimPrefix(uri, "asset:")
		if d.missing[rel] {
			done(nil, fmt.Errorf("%w: %s", core.ErrAssetNotFound, uri))
			return
		}
		done(os.ReadFile(filepath.Join("resources", filepath.FromSlash(rel))))
	})
}

func (d *diskZoneReader) flush() {
	for len(d.queue) > 0 {
		q := d.queue
		d.queue = nil
		for _, f := range q {
			f()
		}
	}
}

// The zone manifest and resources/zones must agree file for file, and no zone file may also be embedded (it would count against the login download twice).
func TestZoneManifestMatchesResources(t *testing.T) {
	listed := map[string]bool{}
	for _, z := range lazyAssetZones() {
		if len(z.files) == 0 {
			t.Errorf("zone %s lists no files", z.id)
		}
		for _, f := range z.files {
			p := filepath.Join("resources", "zones", z.id, filepath.FromSlash(f))
			listed[filepath.ToSlash(p)] = true
			if _, err := os.Stat(p); err != nil {
				t.Errorf("zone %s lists %s, which is not shipped: %v", z.id, f, err)
			}
			if _, err := readEmbeddedModel(f); err == nil {
				t.Errorf("zone %s file %s is also embedded in the binary", z.id, f)
			}
		}
	}
	err := filepath.WalkDir(filepath.Join("resources", "zones"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "PROVENANCE.md" {
			return err
		}
		if !listed[filepath.ToSlash(p)] {
			t.Errorf("%s ships under resources/zones but no zone manifest lists it, so nothing downloads it", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Every model the client code names, by string literal or through its model tables, must either be embedded or be in a zone manifest, or it can never load.
func TestEveryCodeReferencedModelIsEmbeddedOrInAZone(t *testing.T) {
	known := map[string]bool{}
	for _, fsys := range []embed.FS{embeddedModelsFS, embeddedWorldFS} {
		err := fs.WalkDir(fsys, "assets/models", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".glb") {
				known[strings.TrimPrefix(p, "assets/models/")] = true
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for f := range zoneOfModelFile() {
		known[f] = true
	}
	knownBase := map[string]bool{}
	for f := range known {
		knownBase[path.Base(f)] = true
	}

	var dynamic []string
	for _, et := range world.EnemyTypes {
		dynamic = append(dynamic, enemyModelFile(et.ID))
	}
	for _, key := range outfitModelKeys {
		if !isKnownOutfitKey(key) {
			t.Errorf("outfit key %q is not drawable (isKnownOutfitKey)", key)
		}
		dynamic = append(dynamic, outfitModelFile(key))
	}
	for _, spec := range mountVisualSpecs {
		if spec.fileName != "" {
			dynamic = append(dynamic, "mounts/"+spec.fileName)
		}
	}
	for _, kb := range kilnBossModels {
		dynamic = append(dynamic, kb.file)
	}
	for _, f := range dynamic {
		if !known[f] {
			t.Errorf("model %s is used by the client but neither embedded nor in a zone manifest", f)
		}
	}

	lit := regexp.MustCompile(`"([A-Za-z0-9_./-]+\.glb)"`)
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	scenes, err := filepath.Glob("scenes/*.scene.yaml")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, src := range append(sources, scenes...) {
		if strings.HasSuffix(src, "_test.go") {
			continue
		}
		body, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range lit.FindAllStringSubmatch(string(body), -1) {
			name := strings.TrimPrefix(m[1], "assets/models/")
			if name == ".glb" {
				continue // a suffix concatenated onto a computed name, covered by the tables above
			}
			if strings.HasPrefix(name, "aether.") {
				continue // a GPU resource label ("aether.canopy.glb" in renderer.go's uploadGLB), not a model file name
			}
			checked++
			if strings.Contains(name, "/") {
				if !known[name] {
					t.Errorf("%s names model %s, which is neither embedded nor in a zone manifest", src, m[1])
				}
			} else if !knownBase[name] {
				t.Errorf("%s names model %s, which is neither embedded nor in a zone manifest", src, m[1])
			}
		}
	}
	if checked < 20 {
		t.Fatalf("found only %d model literals; the scan pattern no longer matches how the client names models", checked)
	}
}

// Each zone downloads asynchronously through ReadAsset, reports file and byte progress, reaches 100%, and serves its models afterwards.
func TestZoneLoaderReachesFullProgressForEachZone(t *testing.T) {
	store := newZoneAssetStore()
	l := newZoneAssetLoader(store, lazyAssetZones())
	reader := &diskZoneReader{}
	notified := 0
	l.listen(func() { notified++ })

	// The first zone is requested before a reader exists (as the renderer requests the landscape zone before it attaches) and starts on attach; the loop below then finds it started but not yet delivered.
	first := lazyAssetZones()[0].id
	l.request(first)
	if st := l.state(first); st.started || len(reader.urls) != 0 {
		t.Fatalf("zone %s started before a reader was attached: %+v", first, st)
	}
	l.attach(reader.read)

	for _, z := range lazyAssetZones() {
		l.request(z.id)
		st := l.state(z.id)
		if !st.started || st.complete() || st.percent() != 0 || zoneProgressLabel(st) == "" {
			t.Fatalf("zone %s right after request: %+v (label %q)", z.id, st, zoneProgressLabel(st))
		}
		gen := l.generation()
		reader.flush()
		st = l.state(z.id)
		if !st.complete() || st.percent() != 100 || st.filesDone != len(z.files) || st.err != nil {
			t.Fatalf("zone %s after its reads: %+v", z.id, st)
		}
		var want int64
		for _, f := range z.files {
			data, ok := store.get(f)
			if !ok {
				t.Fatalf("zone %s did not store %s", z.id, f)
			}
			want += int64(len(data))
		}
		if st.bytes != want || want == 0 {
			t.Errorf("zone %s reports %d bytes, downloaded %d", z.id, st.bytes, want)
		}
		if l.generation() == gen {
			t.Errorf("zone %s finished without bumping the loader generation", z.id)
		}
		if zoneProgressLabel(st) != "" {
			t.Errorf("finished zone %s still shows %q", z.id, zoneProgressLabel(st))
		}
	}
	if notified == 0 {
		t.Error("the loader never notified its listeners")
	}
	urls := len(reader.urls)
	l.request(zoneWorld)
	l.request(zoneLobby)
	if len(reader.urls) != urls {
		t.Errorf("re-requesting finished zones fetched again: %v", reader.urls[urls:])
	}
	for _, u := range reader.urls {
		if !strings.HasPrefix(u, "asset:zones/") {
			t.Errorf("zone file fetched from %s, outside resources/zones", u)
		}
	}
}

// A zone file that cannot be fetched leaves the zone failed with an error naming the file, keeps the progress short of 100%, shows the error on screen, lets the loading screen through to the fallback looks, and recovers on retry.
func TestZoneLoaderSurfacesMissingAsset(t *testing.T) {
	store := newZoneAssetStore()
	l := newZoneAssetLoader(store, lazyAssetZones())
	missing := "zones/world/pets/pet_fox.glb"
	reader := &diskZoneReader{missing: map[string]bool{missing: true}}
	l.attach(reader.read)
	l.request(zoneWorld)
	reader.flush()

	st := l.state(zoneWorld)
	if st.err == nil || !errors.Is(st.err, core.ErrAssetNotFound) || !strings.Contains(st.err.Error(), "pets/pet_fox.glb") {
		t.Fatalf("missing file not reported: %+v", st)
	}
	if st.complete() || st.percent() >= 100 || st.filesDone != st.filesTotal-1 {
		t.Fatalf("failed zone reports %d/%d (%d%%), complete=%v", st.filesDone, st.filesTotal, st.percent(), st.complete())
	}
	label := zoneProgressLabel(st)
	if !strings.Contains(label, "下载失败") || !strings.Contains(label, "pet_fox.glb") {
		t.Errorf("banner line for the failure is %q", label)
	}
	if got := worldLoadingStageLabel(st); !strings.Contains(got, "下载失败") || !strings.Contains(got, "简化模型") {
		t.Errorf("loading screen line for the failure is %q", got)
	}

	delete(reader.missing, missing)
	before := len(reader.urls)
	l.retry(zoneWorld)
	if fetched := reader.urls[before:]; len(fetched) != 1 || fetched[0] != "asset:"+missing {
		t.Fatalf("retry fetched %v, want only the missing file", fetched)
	}
	reader.flush()
	if st := l.state(zoneWorld); !st.complete() || st.err != nil {
		t.Fatalf("zone after retry: %+v", st)
	}
}

// Until its zone arrives a lazy model reads as pending (so caches retry instead of remembering a miss); embedded models read at once and unknown models are not found.
func TestReadModelAssetPendingUntilDownloaded(t *testing.T) {
	saved := zoneAssets
	t.Cleanup(func() { zoneAssets = saved })
	zoneAssets = newZoneAssetStore()

	outfit := outfitModelFile("royal")
	if _, err := readModelAsset(outfit); !errors.Is(err, errZoneAssetPending) {
		t.Fatalf("undownloaded outfit: err = %v, want errZoneAssetPending", err)
	}
	if !outfitModelPending("not-an-outfit") {
		t.Error("an unknown outfit key draws royal, which is still downloading")
	}
	if _, err := loadEmbeddedGLBMesh(enemyModelFile(world.EnemyTypes[0].ID)); !errors.Is(err, errZoneAssetPending) {
		t.Errorf("undownloaded enemy mesh: err = %v, want errZoneAssetPending", err)
	}
	if _, err := loadKilnBossCPU(0); !errors.Is(err, errZoneAssetPending) {
		t.Errorf("undownloaded boss model: err = %v, want errZoneAssetPending", err)
	}
	if _, err := readModelAsset("mounts/" + mountVisualSpecs[1].fileName); !errors.Is(err, errZoneAssetPending) {
		t.Errorf("undownloaded mount model: err = %v, want errZoneAssetPending", err)
	}
	if data, err := readModelAsset("glider.glb"); err != nil || len(data) == 0 {
		t.Errorf("embedded model: %d bytes, err %v", len(data), err)
	}
	if _, err := readModelAsset("pets/no_such_pet.glb"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unknown model: err = %v, want fs.ErrNotExist", err)
	}

	l := newZoneAssetLoader(zoneAssets, lazyAssetZones())
	reader := &diskZoneReader{}
	l.attach(reader.read)
	l.request(zoneLobby)
	reader.flush()
	if data, err := readModelAsset(outfit); err != nil || len(data) == 0 {
		t.Fatalf("downloaded outfit: %d bytes, err %v", len(data), err)
	}
	if outfitModelPending("royal") {
		t.Error("royal still pending after the lobby zone downloaded")
	}
}

// Entry progress includes preloaded files and remains monotonic when the first zone finishes.
func TestWorldLoadingBarFollowsTheWorldZone(t *testing.T) {
	downloading := zoneLoadState{label: "野外怪物与伙伴", started: true, filesDone: 7, filesTotal: 29, bytes: 3 << 20}
	landscape := zoneLoadState{started: true, filesDone: 10, filesTotal: 11}
	if got := worldLoadingBarPercent(landscape, downloading); got != 42 {
		t.Errorf("17/40 files ready, got %d%%", got)
	}
	landscape.filesDone++
	if got := worldLoadingBarPercent(landscape, downloading); got != 45 {
		t.Errorf("18/40 files ready after landscape, got %d%%", got)
	}
	if got := worldLoadingStageLabel(downloading); got != "正在下载野外怪物与伙伴 7/29 · 3.0 MB" {
		t.Errorf("label while downloading: %q", got)
	}
	done := downloading
	done.filesDone = done.filesTotal
	if got := worldLoadingBarPercent(landscape, done); got != 100 {
		t.Errorf("bar after the download: %d, want 100", got)
	}
	if got := worldLoadingStageLabel(done); got != "正在进入世界" {
		t.Errorf("label after the download: %q", got)
	}
}

// startZoneBanner mounts the lobby's download banner over a loader reading through the renderer's reader, with read serving the assets.
func startZoneBanner(t *testing.T, stage int, read func(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error)) *nsgotest.App {
	t.Helper()
	savedLoader, savedStore := zoneLoader, zoneAssets
	t.Cleanup(func() { zoneLoader, zoneAssets = savedLoader, savedStore })
	zoneAssets = newZoneAssetStore()
	zoneLoader = newZoneAssetLoader(zoneAssets, lazyAssetZones())
	return nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &clientApp{inLobby: core.NewSignal(cx, true), entryStage: core.NewSignal(cx, stage)}
		zoneLoader.request(zoneHero)
		attachZoneReader(cx)
		return a.zoneDownloadBanner()
	}, nsgotest.Size(640, 360), nsgotest.NoGPU(), nsgotest.AssetReader(read))
}

// waitZone steps app until zone id has downloaded or failed.
func waitZone(t *testing.T, app *nsgotest.App, id string) zoneLoadState {
	t.Helper()
	for range 200 {
		app.Clock.Advance(16 * time.Millisecond)
		app.Settle()
		if st := zoneLoader.state(id); st.complete() || st.err != nil {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	return zoneLoader.state(id)
}

// ReadAsset ends a read when the owner that asked reruns or is disposed. The banner's effect reruns on every progress change, so the outfits it asks for must not belong to it.
func TestZoneRequestedByBannerEffectArrives(t *testing.T) {
	app := startZoneBanner(t, entryLogin, func(context.Context, string, func(loaded, total int64)) ([]byte, error) {
		return []byte("data"), nil
	})
	for _, id := range []string{zoneHero, zoneLobby} {
		if st := waitZone(t, app, id); !st.complete() {
			t.Errorf("%s stopped at %d/%d, err %v", id, st.filesDone, st.filesTotal, st.err)
		}
	}
}

// Pressing retry clears the error, which removes the button that asked for the read.
func TestZoneRetryButtonDownloadsHero(t *testing.T) {
	var mu sync.Mutex
	reads := 0
	app := startZoneBanner(t, entryLauncher, func(context.Context, string, func(loaded, total int64)) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if reads++; reads == 1 {
			return nil, errors.New("connection reset")
		}
		return []byte("data"), nil
	})
	if st := waitZone(t, app, zoneHero); st.err == nil {
		t.Fatalf("the first read did not fail: %d/%d", st.filesDone, st.filesTotal)
	}
	app.Press("id:zone-download-retry")
	if st := waitZone(t, app, zoneHero); !st.complete() {
		t.Fatalf("after the retry: %d/%d, err %v", st.filesDone, st.filesTotal, st.err)
	}
}
