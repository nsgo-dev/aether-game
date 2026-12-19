package main

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/sceneformat"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Each biome carries its own look: a ground palette, a sky/fog/ambient tint, at least three prop models found nowhere else, and its own ambient particles.
func TestEveryBiomeHasItsOwnVisualIdentity(t *testing.T) {
	seenProp := map[string]world.BiomeID{}
	for i, id := range biomeIdentities {
		if id.id != world.BiomeID(i) {
			t.Fatalf("biomeIdentities[%d] is biome %d", i, id.id)
		}
		if len(id.props) < 3 {
			t.Errorf("biome %d has %d prop types, want at least 3", i, len(id.props))
		}
		for _, p := range id.props {
			if other, dup := seenProp[p]; dup {
				t.Errorf("prop %s belongs to biomes %d and %d", p, other, i)
			}
			seenProp[p] = world.BiomeID(i)
			if _, err := embeddedWorldFS.ReadFile("assets/models/world/" + p + ".glb"); err != nil {
				t.Errorf("biome %d prop %s has no model: %v", i, p, err)
			}
		}
		if id.ambient.name == "" || id.ambient.rate <= 0 || id.ambient.sizeMax <= 0 {
			t.Errorf("biome %d has no ambient particles: %+v", i, id.ambient)
		}
		for j := range i {
			o := biomeIdentities[j]
			if rgbDist(id.ground, o.ground) < 0.15 {
				t.Errorf("biomes %d and %d share a ground palette: %v vs %v", i, j, id.ground, o.ground)
			}
			if id.atmo == o.atmo {
				t.Errorf("biomes %d and %d share a sky/fog tint", i, j)
			}
			if id.ambient.c0 == o.ambient.c0 && id.ambient.c1 == o.ambient.c1 {
				t.Errorf("biomes %d and %d share ambient particle colors", i, j)
			}
		}
	}
}

// The scattered biome props land only inside their own biome, on the ground (or afloat on a lake), clear of gameplay points, the same way on every run, with at least three distinct prop types per outer biome. The Windrise props (windmill, cottages, well) are hand-placed in the town scene.
func TestBiomePropsAreScatteredInsideTheirBiome(t *testing.T) {
	hm := world.OverworldTerrain()
	pls := biomePropPlacements(hm)
	if len(pls) == 0 {
		t.Fatal("no biome props were placed")
	}
	again := biomePropPlacements(hm)
	if len(again) != len(pls) {
		t.Fatalf("placement is not deterministic: %d vs %d props", len(pls), len(again))
	}
	types := map[world.BiomeID]map[string]int{}
	for i, pl := range pls {
		if pl != again[i] {
			t.Fatalf("placement %d differs between runs: %+v vs %+v", i, pl, again[i])
		}
		if got := world.BiomeAt(pl.x, pl.z).ID; got != pl.biome {
			t.Errorf("%s at (%.1f, %.1f) lies in biome %d, want %d", pl.model, pl.x, pl.z, got, pl.biome)
		}
		if !biomePropClear(pl.x, pl.z) {
			t.Errorf("%s at (%.1f, %.1f) sits on a gameplay point", pl.model, pl.x, pl.z)
		}
		surface, _, wet := world.WaterSurfaceAt(hm, pl.x, pl.z)
		if biomePropSpecs[pl.spec].onWater {
			if !wet || math.Abs(float64(pl.y-surface)) > 0.05 {
				t.Errorf("%s at (%.1f, %.1f) is not afloat: y=%.2f surface=%.2f wet=%v", pl.model, pl.x, pl.z, pl.y, surface, wet)
			}
		} else {
			if wet {
				t.Errorf("%s at (%.1f, %.1f) stands in water", pl.model, pl.x, pl.z)
			}
			if g := world.GroundHeight(hm, pl.x, pl.z); pl.y > g+0.01 || pl.y < g-3 {
				t.Errorf("%s at (%.1f, %.1f) base y=%.2f, ground %.2f", pl.model, pl.x, pl.z, pl.y, g)
			}
		}
		if types[pl.biome] == nil {
			types[pl.biome] = map[string]int{}
		}
		types[pl.biome][pl.model]++
	}
	for _, b := range []world.BiomeID{world.BiomeDragonfrost, world.BiomeAmberCanyon, world.BiomeWetlands} {
		if len(types[b]) < 3 {
			t.Errorf("biome %d has %d scattered prop types (%v), want at least 3", b, len(types[b]), types[b])
		}
		for model := range types[b] {
			found := false
			for _, p := range biomeIdentities[b].props {
				found = found || p == model
			}
			if !found {
				t.Errorf("%s is scattered in biome %d but is not one of its identity props", model, b)
			}
		}
	}
	hub, err := loadSceneDoc("scenes/hub.scene.yaml")
	if err != nil {
		t.Fatal(err)
	}
	inScene := map[string]bool{}
	var walk func([]sceneformat.ObjectDoc)
	walk = func(objs []sceneformat.ObjectDoc) {
		for i := range objs {
			if objs[i].Model != "" {
				inScene[objs[i].Model] = true
			}
			walk(objs[i].Children)
		}
	}
	for li := range hub.Layers {
		walk(hub.Layers[li].Objects)
	}
	for _, p := range biomeIdentities[world.BiomeWindrise].props {
		if !inScene["assets/models/world/"+p+".glb"] {
			t.Errorf("Windrise prop %s is not placed in the town scene", p)
		}
	}
}

// biomeFrameStats is one rendered frame's mean color and normalised per-channel histogram.
type biomeFrameStats struct {
	mean [3]float64
	hist [3][biomeHistBins]float64
}

const biomeHistBins = 16

func biomeStatsOf(img image.Image) biomeFrameStats {
	var s biomeFrameStats
	b := img.Bounds()
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			ch := [3]uint32{r >> 8, g >> 8, bl >> 8}
			for c := range 3 {
				s.mean[c] += float64(ch[c])
				s.hist[c][ch[c]*biomeHistBins/256]++
			}
			n++
		}
	}
	for c := range 3 {
		s.mean[c] /= float64(n)
		for i := range s.hist[c] {
			s.hist[c][i] /= float64(n)
		}
	}
	return s
}

// histDistance is the summed L1 distance of the three channel histograms (0 for identical frames, at most 6).
func (s biomeFrameStats) histDistance(o biomeFrameStats) float64 {
	d := 0.0
	for c := range 3 {
		for i := range s.hist[c] {
			d += math.Abs(s.hist[c][i] - o.hist[c][i])
		}
	}
	return d
}

func (s biomeFrameStats) meanDistance(o biomeFrameStats) float64 {
	d := 0.0
	for c := range 3 {
		d += (s.mean[c] - o.mean[c]) * (s.mean[c] - o.mean[c])
	}
	return math.Sqrt(d)
}

const (
	// biomeMinHistDistance and biomeMinMeanDistance are how different any two biomes' frames must be: a summed L1 histogram distance (of at most 6) and a mean RGB distance in 0..255 units.
	biomeMinHistDistance = 1.0
	biomeMinMeanDistance = 20
)

// One headless frame per biome, rendered at noon in clear weather through the real renderer, must differ from every other biome's frame in both its color histogram and its mean color. Set AETHER_BIOME_RENDER_DIR to keep the frames as PNGs.
func TestBiomeFramesLookDifferent(t *testing.T) {
	var renderer toonRenderer
	var setupErr, renderErr error
	baseNow := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	step := 0
	var spot struct{ x, y, z, yaw float32 }

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:      "biome-render-gpu",
			DepthFormat: gpu.FormatDepth24Plus,
			Style:       core.Style{Width: core.Pt(192), Height: core.Pt(120)},
			OnReady: func(dev *gpu.Device) {
				setupErr = renderer.setup(cx, dev, "")
			},
			OnFrame: func(frame *gpu.Frame) {
				if setupErr != nil || renderErr != nil {
					return
				}
				step++
				snap := protocol.Snapshot{
					Zone: protocol.ZoneHub,
					Players: []protocol.PlayerSnapshot{{
						PeerID: netplay.PeerID(1), Name: "旅行者",
						X: spot.x, Y: spot.y, Z: spot.z, Yaw: spot.yaw,
						HP: 1200, MaxHP: 1200,
						Appearance: protocol.DefaultAppearance(0),
					}},
				}
				renderErr = renderer.draw(frame, snap, netplay.PeerID(1), 0,
					spot.yaw, 0.42, 14,
					0, 0, 0, nil,
					baseNow.Add(time.Duration(step)*100*time.Millisecond),
					false, 0, false)
			},
		})
	})

	// The world clock stands at noon with clear skies everywhere, so only the biome changes between frames.
	local := baseNow
	clock := &fakeWorldClock{
		view: protocol.WorldClockView{DayLengthSec: 2880, Phase: 32768, Weather: []uint8{protocol.WeatherClear, protocol.WeatherClear, protocol.WeatherClear, protocol.WeatherClear}},
		at:   local, server: local,
	}
	dir := os.Getenv("AETHER_BIOME_RENDER_DIR")
	var stats [len(world.Biomes)]biomeFrameStats
	for bi, b := range world.Biomes {
		x, z, yaw := biomeRenderSpot(b)
		// The hero stands on the ground from the first frame, so the camera snaps straight to the new spot instead of gliding up out of the terrain.
		spot.x, spot.y, spot.z, spot.yaw = x, world.GroundHeight(world.OverworldTerrain(), x, z), z, yaw
		app.Advance(32)
		if setupErr != nil {
			t.Fatalf("setup: %v", setupErr)
		}
		ws := weatherOn(clock, &local)
		for range 80 {
			ws.Step(0.25, protocol.ZoneHub, 0, b.ID)
		}
		renderer.weather = ws.current
		renderer.hasWeather = true
		for range 4 {
			app.Advance(32)
		}
		if renderErr != nil {
			t.Fatalf("render %s: %v", b.Key, renderErr)
		}
		img, err := app.GPUReadPixels("id:biome-render-gpu")
		if err != nil {
			t.Fatalf("read pixels %s: %v", b.Key, err)
		}
		stats[bi] = biomeStatsOf(img)
		t.Logf("%s at (%.0f, %.0f): mean RGB %.1f %.1f %.1f", b.Key, x, z, stats[bi].mean[0], stats[bi].mean[1], stats[bi].mean[2])
		if dir != "" {
			if err := writeBiomePNG(filepath.Join(dir, "biome_"+b.Key+".png"), img); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := range stats {
		for j := range i {
			hd, md := stats[i].histDistance(stats[j]), stats[i].meanDistance(stats[j])
			t.Logf("%s vs %s: histogram L1 %.3f, mean distance %.1f", world.Biomes[i].Key, world.Biomes[j].Key, hd, md)
			if hd < biomeMinHistDistance || md < biomeMinMeanDistance {
				t.Errorf("%s and %s render alike: histogram L1 %.3f (want >= %.2f), mean distance %.1f (want >= %.0f)", world.Biomes[i].Key, world.Biomes[j].Key, hd, biomeMinHistDistance, md, float64(biomeMinMeanDistance))
			}
		}
	}
}

// biomeRenderSpot is the flattest dry spot deep inside the biome (so a peak or cliff never fills the frame or pushes the camera into the hero), looking back toward the continent centre so the frame shows the biome's ground, props and sky.
func biomeRenderSpot(b world.BiomeDef) (x, z, yaw float32) {
	if b.ID == world.BiomeWindrise {
		// The plaza fountain sits at the centre; stand on the meadow south of town.
		x, z = 0, 30
	} else {
		hm := world.OverworldTerrain()
		props := biomePropPlacements(hm)
		best := float32(math.MaxFloat32)
		for gx := -4; gx <= 4; gx++ {
			for gz := -4; gz <= 4; gz++ {
				cx, cz := b.CenterX+float32(gx)*10, b.CenterZ+float32(gz)*10
				if world.BiomeWeights(cx, cz)[b.ID] < 0.95 || biomePropNearWater(cx, cz, 18) {
					continue
				}
				// Keep the camera boom clear of props, which would pull the camera in against the hero.
				crowded := false
				for _, p := range props {
					dx, dz := p.x-cx, p.z-cz
					crowded = crowded || dx*dx+dz*dz < 20*20
				}
				if crowded {
					continue
				}
				h := world.GroundHeight(hm, cx, cz)
				rough := float32(0)
				for a := range 8 {
					ang := float64(a) * math.Pi / 4
					d := world.GroundHeight(hm, cx+16*float32(math.Cos(ang)), cz+16*float32(math.Sin(ang))) - h
					rough = max(rough, float32(math.Abs(float64(d))))
				}
				// Prefer the biome's heartland over its fringes, where the ground blends toward shore sand or the neighbour's palette.
				rough += 0.04 * float32(math.Hypot(float64(gx*10), float64(gz*10)))
				if rough < best {
					best, x, z = rough, cx, cz
				}
			}
		}
	}
	yaw = float32(math.Atan2(float64(-x), float64(-z)))
	return x, z, yaw
}

func writeBiomePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return fmt.Errorf("encode %s: %w", path, err)
	}
	return f.Close()
}

func rgbDist(a, b [3]float32) float32 {
	dr, dg, db := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return float32(math.Sqrt(float64(dr*dr + dg*dg + db*db)))
}
