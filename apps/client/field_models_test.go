package main

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/sceneformat"
)

func TestFieldModelCatalog(t *testing.T) {
	// The full catalog includes lazy pet draws, scenery with animated material overrides and the original root-level boss slots.
	files := make(map[string]bool)
	for _, kb := range kilnBossModels {
		// The dungeon, raid and world bosses sculpted with kiln sculpt are not palette models; model_provenance_test.go covers them.
		if fieldPyModels[kb.file] {
			files[kb.file] = true
		}
	}
	for _, name := range fieldProps {
		files[fieldFile(name)] = true
	}
	for _, name := range fieldScenery {
		files["field/"+name+".glb"] = name != "cloud"
	}
	for _, name := range []string{"frostwolf", "rockbear", "falcon", "bough", "prism", "beam", "ridge"} {
		files["field/"+name+".glb"] = name != "ridge"
	}
	entries, err := embeddedModelsFS.ReadDir("assets/models/field")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if _, ok := files["field/"+entry.Name()]; !ok {
			t.Errorf("unregistered field asset %q", entry.Name())
		}
	}
	for file, palette := range files {
		t.Run(file, func(t *testing.T) {
			doc, err := embeddedGLB(file)
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Meshes) != 1 || len(doc.Meshes[0].Primitives) != 1 {
				t.Fatal("expected one primitive")
			}
			p := doc.Meshes[0].Primitives[0]
			if len(p.Positions) == 0 || len(p.Positions) > 10000 || len(p.Normals) != len(p.Positions) || len(p.TexCoords0) != len(p.Positions) || len(p.Indices) == 0 || len(p.Indices)%3 != 0 || len(p.Indices) > 15000 {
				t.Fatalf("unexpected mesh streams: %d vertices, %d indices", len(p.Positions), len(p.Indices))
			}
			for _, idx := range p.Indices {
				if int(idx) >= len(p.Positions) {
					t.Fatalf("bad index %d", idx)
				}
			}
			for i, v := range p.Positions {
				n, uv := p.Normals[i], p.TexCoords0[i]
				sum := float64(v.X + v.Y + v.Z + n.X + n.Y + n.Z + uv.X + uv.Y)
				if math.IsNaN(sum) || math.IsInf(sum, 0) || uv.X < 0 || uv.X > 1 || uv.Y < 0 || uv.Y > 1 {
					t.Fatalf("invalid vertex %d or UV %v", i, uv)
				}
			}
			if palette {
				_, img, err := paletteModel(file)
				if err != nil {
					t.Fatal(err)
				}
				if img.Bounds().Empty() || doc.Materials[0].MetallicRoughnessTexture == nil {
					t.Fatal("missing palette maps")
				}
			}
		})
	}
}

func TestGatherModels(t *testing.T) {
	want := map[string]string{"iron-ore": "ore", "sunleaf-herb": "sunleaf", "frost-fish": "silverfish", "arcane-gear": "gear", "wild-meat": "provisions", "starlight-essence": "essence"}
	for _, node := range world.GatherNodes {
		full, spent := gatherModel(node, false), gatherModel(node, true)
		if full != want[node.ItemID] || full == spent || !slices.Contains(fieldProps, full) || !slices.Contains(fieldProps, spent) {
			t.Errorf("%s: %s / %s", node.ID, full, spent)
		}
	}
}

func checkFieldObjects(t *testing.T, objects []sceneformat.ObjectDoc) {
	t.Helper()
	for _, o := range objects {
		switch prim := scenePropString(o.Properties, "prim"); prim {
		case "", "thinRing", "disc", "stylizedTree":
		default:
			t.Errorf("%s: unexpected scene primitive %q", o.ID, prim)
		}
		if strings.HasPrefix(o.Model, fieldPath) {
			name := strings.TrimSuffix(strings.TrimPrefix(o.Model, fieldPath), ".glb")
			if !slices.Contains(fieldProps, name) && !slices.Contains(fieldScenery, name) {
				t.Errorf("%s: %q has no GPU model binding", o.ID, o.Model)
			}
			if slices.Contains(fieldScenery, name) && scenePropString(o.Properties, "mat") == "" {
				t.Errorf("%s: shared material missing", o.ID)
			}
		}
		checkFieldObjects(t, o.Children)
	}
}

// TestSanctuaryModels checks the models assets_src/sanctuary.py builds: the pets download with the world zone, the mounts and world props are embedded next to the Kiln sculpts that share their directories.
func TestSanctuaryModels(t *testing.T) {
	for _, group := range []struct {
		dir   string
		count int
	}{
		{"pets", 10},
		{"mounts", 5},
		{"world", 12},
	} {
		var names []string
		for _, m := range shippedModels(t) {
			dir, name, _ := strings.Cut(m, "/")
			if dir == group.dir && sanctuaryModels[m] {
				names = append(names, name)
			}
		}
		if len(names) != group.count {
			t.Fatalf("%s: %d sanctuary.py models shipped, expected %d", group.dir, len(names), group.count)
		}
		for _, name := range names {
			t.Run(name, func(t *testing.T) {
				raw, err := readModelFile(group.dir + "/" + name)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := gltf.Load(raw, nil)
				if err != nil {
					t.Fatal(err)
				}
				if len(doc.Meshes) != 1 || len(doc.Meshes[0].Primitives) != 1 || len(doc.Materials) != 1 || doc.Materials[0].BaseColorTexture == nil || doc.Materials[0].MetallicRoughnessTexture == nil {
					t.Fatal("expected one textured palette primitive")
				}
				mesh := doc.Meshes[0].Primitives[0]
				if len(mesh.Indices) == 0 || len(mesh.Indices) > 15000 || len(mesh.Positions) != len(mesh.Normals) || len(mesh.Positions) != len(mesh.TexCoords0) {
					t.Fatalf("invalid vertex streams or triangle budget (%d triangles)", len(mesh.Indices)/3)
				}
				for i := range doc.Images {
					if _, err := doc.DecodeImage(i); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func TestHouseAtlasCoverage(t *testing.T) {
	layer := func(y float32) int {
		if y < .5 {
			return 0
		}
		if y < .875 {
			return 1
		}
		return 2
	}
	for _, name := range []string{"world_cottage.glb", "world_tavern.glb"} {
		raw, err := embeddedWorldFS.ReadFile("assets/models/world/" + name)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := gltf.Load(raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = houseAtlas(doc, name == "world_tavern.glb", placeholderLandscape().craft); err != nil {
			t.Fatal(err)
		}
		m := doc.Meshes[0].Primitives[0]
		var used [3]bool
		for i, index := range m.Indices {
			uv := m.TexCoords0[index]
			if !(uv.X >= 0 && uv.Y >= 0 && uv.X <= 1 && uv.Y <= 1) {
				t.Fatalf("%s: out of bounds UV %v", name, uv)
			}
			if layer(uv.Y) != layer(m.TexCoords0[m.Indices[i-i%3]].Y) {
				t.Fatalf("%s: triangle %d spans atlas regions", name, i/3)
			}
			used[layer(uv.Y)] = true
		}
		if !used[0] || !used[1] || !used[2] {
			t.Fatalf("%s: missing roof, wood or palette material: %v", name, used)
		}
	}
}

func TestPaintedDistrictMeshes(t *testing.T) {
	sheets := shippedLandscapeSheets(t)
	a, err := newLandscapeAtlas(sheets)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range districtProps {
		m, pal, err := paletteModel(fieldFile(name))
		if err != nil {
			t.Fatal(err)
		}
		painted, err := a.project(name, m, pal)
		if err != nil {
			t.Fatal(err)
		}
		if name == "moon_bridge" || name == "embankment" {
			if !slices.ContainsFunc(painted.UVs, func(uv math3d.Vec2) bool { return int(uv.X/64) == 9 }) {
				t.Fatalf("%s lost its slate finish", name)
			}
		}
		if strings.HasSuffix(name, "_walk") {
			paintedStone, detail := false, false
			for _, uv := range painted.UVs {
				paintedStone = paintedStone || uv.X > 1
				detail = detail || uv.X <= 1
			}
			if !paintedStone || !detail {
				t.Fatalf("%s lost its surface texture or inlay", name)
			}
		}
		switch name {
		case "moon_bridge", "embankment", "canal_house", "tea_pavilion", "lantern_rope", "vermilion_gate", "hill_pagoda", "timber_hall", "red_cabin", "sun_gate", "white_villa", "azure_dome", "sail_mill", "pergola":
			if len(painted.LinearColors) != len(painted.Positions) {
				t.Fatalf("missing vertex AO on %s", name)
			}
			lo, hi := float32(1), float32(0)
			for i, c := range painted.LinearColors {
				lo, hi = min(lo, c.X), max(hi, c.X)
				if c.X != c.Y || c.Y != c.Z || c.W != 1 || math.Abs(float64(craftNormal(painted.Normals[i], c.X).Len()-c.X)) > .001 {
					t.Fatalf("lost occlusion on %s vertex %d: %v", name, i, c)
				}
			}
			if hi < .95 || lo > .7 {
				t.Fatalf("missing exposed or occluded vertices on %s: %v..%v", name, lo, hi)
			}
		}
		if len(painted.Indices) != len(m.Indices) {
			t.Fatalf("lost geometry in %s", name)
		}
		if name == "sun_gate" {
			// The painted beak is on the right of the source image. On both
			// towers it must face the opening, with a full bird on each side.
			var inner, outer [2]bool
			for i, uv := range painted.UVs {
				if int(uv.X/64) != 15 {
					continue
				}
				x := painted.Positions[i].X
				side := 0
				if x > 0 {
					side = 1
				}
				u := uv.X - 15.5*64
				if u < -.001 || u > 1.001 || uv.Y < -.001 || uv.Y > 1.001 {
					t.Fatalf("mural spills outside its panel at %v", uv)
				}
				if math.Abs(float64(x)) < 5.29 {
					inner[side] = inner[side] || u > .99
				} else {
					outer[side] = outer[side] || u < .01
				}
			}
			if !inner[0] || !inner[1] || !outer[0] || !outer[1] {
				t.Fatal("both falcons must face the gate opening")
			}
		}
		for i, index := range painted.Indices {
			uv := painted.UVs[index]
			first := painted.UVs[painted.Indices[i-i%3]]
			if uv.X > 1 != (first.X > 1) || int(uv.X/64) != int(first.X/64) || uv.X < 0 || uv.X >= 24*64 {
				t.Fatalf("material seam on %s face %d: %v and %v", name, i/3, first, uv)
			}
		}
	}
	for _, name := range []string{"copse", "willow", "grassland", "scrub", "snow_spruce", "flower_cherry", "date_palm", "white_villa", "cypress", "bougainvillea", "oats", "lupine", "petals"} {
		m := toonchar.BotanicalMesh(name)
		if len(m.Indices)/3 > 1800 {
			t.Fatalf("%s exceeds the foliage budget: %d triangles", name, len(m.Indices)/3)
		}
		if len(m.Positions) == 0 || len(m.UVs) != len(m.Positions) || len(m.Normals) != len(m.Positions) || len(m.Indices)%3 != 0 {
			t.Fatalf("bad foliage streams for %s", name)
		}
		for _, idx := range m.Indices {
			uv := m.UVs[idx]
			if !(uv.X > 0 && uv.X < 1 && uv.Y > 0 && uv.Y < 1) {
				t.Fatalf("%s foliage UV %v", name, uv)
			}
		}
	}
}

func TestDistrictDetailDistance(t *testing.T) {
	p := staticProp{x: 3, y: 6, z: 9, detail: &detailRange{enterSq: 100, exitSq: 121}}
	for _, tc := range []struct {
		distance float32
		want     bool
	}{
		{11, false}, {10, true}, {10.5, true}, {11, true}, {11.1, false}, {10.5, false}, {9, true},
	} {
		if got := p.visibleDetail(math3d.Vec3{X: 3, Y: 6 + tc.distance, Z: 9}); got != tc.want {
			t.Fatalf("distance %v: visibility %v, want %v", tc.distance, got, tc.want)
		}
	}
}

func TestDistrictRelief(t *testing.T) {
	// The landscape sheets are a zone download; TestMain preloads the zone from disk.
	sheets, err := downloadedLandscape()
	if err != nil {
		t.Fatal(err)
	}
	atlas, err := newLandscapeAtlas(sheets)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range districtReliefFiles {
		m, _, err := paletteModel(file)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Positions) > 10000 || len(m.Indices) > 15000 {
			t.Fatalf("relief %s exceeds the mobile source budget", file)
		}
	}
	for _, name := range []string{"canal_house", "tea_pavilion", "hill_pagoda", "vermilion_gate", "red_cabin", "timber_hall", "lotus_column", "sun_gate", "sail_mill", "white_villa", "azure_dome"} {
		t.Run(name, func(t *testing.T) {
			kit := buildingRelief(name)
			if kit.near <= 0 || kit.mid <= kit.near*1.1 || len(kit.transforms) == 0 {
				t.Fatal("invalid detail ranges")
			}
			base, _, err := paletteModel(fieldFile(name))
			if err != nil {
				t.Fatal(err)
			}
			total := len(base.Indices) / 3
			for i, limit := range []int{30000, 150000} {
				mesh, err := kit.mesh(atlas, i == 1)
				if err != nil {
					t.Fatal(err)
				}
				if err := mesh.Validate(); err != nil {
					t.Fatal(err)
				}
				if name == "sail_mill" {
					var faces [4]bool
					for _, p := range mesh.Positions {
						// Rotation about the axle leaves the rotor's local depth unchanged.
						if p.Z >= world.MillHubForward-.16 {
							t.Fatalf("tier %d enters the rotor envelope at %v", i, p)
						}
						faces[0] = faces[0] || p.Z > 2
						faces[1] = faces[1] || p.X > 2
						faces[2] = faces[2] || p.Z < -2
						faces[3] = faces[3] || p.X < -2
					}
					if slices.Contains(faces[:], false) {
						t.Fatalf("tier %d missing mill windows: %v", i, faces)
					}
				}
				if name == "sun_gate" {
					checkPylonRelief(t, i, mesh.Positions, mesh.Indices)
				}
				if name == "tea_pavilion" {
					for _, p := range mesh.Positions {
						if p.Y < 2.7 && math.Abs(float64(p.X)) < 2.05 {
							t.Fatalf("tier %d obstructs the pavilion aisle at %v", i, p)
						}
					}
				}
				if name == "hill_pagoda" {
					// Both levels of detail must cover every facade on each of the four storeys.
					var faces [4]uint8
					for _, p := range mesh.Positions {
						floor := int(p.Y / 2.66)
						if floor < 0 || floor >= len(faces) {
							t.Fatalf("unexpected pagoda height %v", p)
						}
						switch {
						case p.Z > 1.7 && p.Z > p.X && p.Z > -p.X:
							faces[floor] |= 1
						case p.Z < -1.7 && -p.Z > p.X && -p.Z > -p.X:
							faces[floor] |= 2
						case p.X > 1.7 && p.X > p.Z && p.X > -p.Z:
							faces[floor] |= 4
						case p.X < -1.7 && -p.X > p.Z && -p.X > -p.Z:
							faces[floor] |= 8
						}
					}
					for floor, bits := range faces {
						if bits != 15 {
							t.Fatalf("tier %d storey %d facade mask = %04b", i, floor, bits)
						}
					}
				}
				total += len(mesh.Indices) / 3
				if total > limit {
					t.Fatalf("tier %d: %d triangles exceed %d", i, total, limit)
				}
				t.Logf("tier %d: %d triangles including the base", i, total)
				low, high := float32(1), float32(0)
				for _, n := range mesh.Normals {
					low, high = min(low, n.Len()), max(high, n.Len())
				}
				if low < .299 || low > .96 || high < .99 || high > 1.001 {
					t.Fatalf("invalid ambient visibility %f..%f", low, high)
				}
			}
		})
	}
}

func checkPylonRelief(t *testing.T, tier int, positions []math3d.Vec3, indices []uint32) {
	t.Helper()
	var left, right bool
	for i := 0; i < len(indices); i += 3 {
		a, b, c := positions[indices[i]], positions[indices[i+1]], positions[indices[i+2]]
		center := float32(5.29)
		if a.X < 0 {
			center = -center
		}
		// Keep each triangle's projected bounds outside the painted falcon.
		// Checking vertices alone would allow a face spanning the whole panel.
		x0, x1 := min(a.X, b.X, c.X)-center, max(a.X, b.X, c.X)-center
		y0, y1 := min(a.Y, b.Y, c.Y), max(a.Y, b.Y, c.Y)
		if x0 < 1.61 && x1 > -1.61 && y0 < 6.5 && y1 > 1.8 {
			t.Fatalf("tier %d triangle %d overlaps the falcon panel", tier, i/3)
		}
		if x0 < -3.1 || x1 > 3.1 || y0 < .35 || y1 > 8.87 || max(a.Z, b.Z, c.Z) > 2.25 || min(a.Z, b.Z, c.Z) < -2.25 {
			t.Fatalf("tier %d triangle %d leaves the pylon facade", tier, i/3)
		}
		left = left || center < 0
		right = right || center > 0
	}
	if !left || !right {
		t.Fatalf("tier %d missing pylon relief", tier)
	}
}

func TestDistrictEntryClearance(t *testing.T) {
	rotated := []world.DistrictProp{{Model: "red_cabin", X: 5, Z: 10, Yaw: math.Pi / 2, Scale: 2}}
	if !blocksEntrance(rotated, 13, 10, 0) || !blocksEntrance(rotated, 13, 14, 1) || blocksEntrance(rotated, 13, 14, .5) || blocksEntrance(rotated, -3, 10, 1) {
		t.Fatal("entrance clearance must follow the scaled porch and the radius of the decoration")
	}
	for id, layout := range world.DistrictLayouts {
		for _, prop := range layout {
			switch prop.Model {
			case "snow_fence", "cypress":
				span := float32(0)
				if prop.Model == "snow_fence" {
					span = 2.28 * prop.Scale
				}
				sn, cs := math.Sincos(float64(prop.Yaw))
				for i := -10; i <= 10; i++ {
					offset := float32(i) * span / 10
					if blocksEntrance(layout, prop.X+float32(cs)*offset, prop.Z-float32(sn)*offset, .18*prop.Scale) {
						t.Errorf("%s: %s at (%v,%v) blocks a doorway", id, prop.Model, prop.X, prop.Z)
						break
					}
				}
			}
		}
	}
}

func TestDistrictPaving(t *testing.T) {
	terrain := world.OverworldTerrain()
	seen := map[string]string{}
	for _, s := range world.FastTravelSpots[world.FirstDistrict:] {
		road := ""
		for _, obj := range world.DistrictLayouts[s.ID] {
			if !strings.HasSuffix(obj.Model, "_walk") {
				continue
			}
			if other := seen[obj.Model]; other != "" && other != s.ID {
				t.Fatalf("%s shares %s with %s", s.ID, obj.Model, other)
			}
			if road == "" {
				road = obj.Model
				seen[road] = s.ID
				mesh, _, err := paletteModel(fieldFile(road))
				if err != nil {
					t.Fatal(err)
				}
				var halfWidth, halfLength float32
				for _, p := range mesh.Positions {
					halfWidth = max(halfWidth, p.X, -p.X)
					halfLength = max(halfLength, p.Z, -p.Z)
				}
				if halfWidth != pavingHalfWidth(road) || halfLength != 2.5 {
					t.Errorf("%s footprint %.3f x %.3f", road, 2*halfWidth, 2*halfLength)
				}
				if len(mesh.Indices)/3 > 1800 {
					t.Errorf("%s exceeds 1800 triangles", road)
				}
			}
			if obj.Yaw != 0 || obj.Scale != 1 {
				t.Fatalf("unexpected paving transform %+v", obj)
			}
			x, z := s.X+obj.X, s.Z+obj.Z
			width := pavingHalfWidth(obj.Model)
			last := z - 2.5
			for _, xf := range pavingTransforms(terrain, x, z, width) {
				if math.Abs(float64(xf.TransformPoint(math3d.Vec3{Z: -2.5}).Z-last)) > .001 {
					t.Fatal("gap between paving sections")
				}
				for i := 0; i <= 10; i++ {
					for j := -4; j <= 4; j++ {
						p := xf.TransformPoint(math3d.Vec3{X: width * float32(j) / 4, Z: float32(i)*.5 - 2.5})
						if diff := p.Y - world.GroundHeight(terrain, p.X, p.Z); diff < -.007 || diff > .035 {
							t.Fatalf("%s at %.2f %.2f deviates from terrain by %.4f", obj.Model, p.X, p.Z, diff)
						}
						if _, _, wet := world.WaterSurfaceAt(terrain, p.X, p.Z); wet {
							t.Fatalf("submerged road %s", obj.Model)
						}
						last = p.Z
					}
				}
			}
			if math.Abs(float64(last-z-2.5)) > .001 {
				t.Fatal("short paving section")
			}
		}
		if road == "" {
			t.Fatalf("no paving in %s", s.ID)
		}
	}
}

func TestDistrictMotion(t *testing.T) {
	rotor, _, err := paletteModel(fieldFile("sail_rotor"))
	if err != nil {
		t.Fatal(err)
	}
	var radial float64
	for _, p := range rotor.Positions {
		radial = max(radial, math.Hypot(float64(p.X), float64(p.Y)))
		if p.Z < -.16 || p.Z > .28 {
			t.Fatalf("rotor leaves axle envelope at %v", p)
		}
	}
	if radial < 4.5 || radial > 4.7 {
		t.Fatalf("rotor swept radius %.4f", radial)
	}
	rest := composeNodeMat(17, 4, -25, 0, .58, 0, math3d.Vec3{X: .92, Y: .92, Z: .92})
	hub := millHub(rest)
	terrain := world.OverworldTerrain()
	for _, spot := range world.FastTravelSpots[world.FirstDistrict:] {
		for _, obj := range world.DistrictLayouts[spot.ID] {
			if obj.Model != "sail_mill" {
				continue
			}
			x, z := spot.X+obj.X, spot.Z+obj.Z
			size := obj.Scale
			bearing := millHub(composeNodeMat(x, world.GroundHeight(terrain, x, z), z, 0, obj.Yaw, 0, math3d.Vec3{X: size, Y: size, Z: size}))
			for i := -90; i <= 90; i++ {
				a := float64(i) * math.Pi / 180
				p := bearing.TransformPoint(math3d.Vec3{X: float32(radial * math.Sin(a)), Y: -float32(radial * math.Cos(a))})
				if clearance := p.Y - world.GroundHeight(terrain, p.X, p.Z); clearance < 2 {
					t.Fatalf("sail at %v has %.3fm clearance", p, clearance)
				}
			}
		}
	}
	axis := hub.TransformDir(math3d.Vec3{Z: 1})
	tip := math3d.Vec3{X: 4.53}
	prev := millSails.pose(hub, 0).TransformDir(tip)
	var low, high float32
	for i := 1; i <= 600; i++ {
		at := float32(i) / 30
		m := millSails.pose(hub, at)
		if m[12] != hub[12] || m[13] != hub[13] || m[14] != hub[14] || m.TransformDir(math3d.Vec3{Z: 1}) != axis {
			t.Fatal("mill axle moved")
		}
		next := m.TransformDir(tip)
		if prev.Cross(next).Dot(axis) <= 0 || math.Abs(float64(next.Len()-4.53*.92)) > 1e-5 {
			t.Fatal("rotor reversed or deformed")
		}
		prev = next
		boat := mooredPunt.pose(rest, at)
		if boat[12] != rest[12] || boat[14] != rest[14] || math.Abs(float64(boat[13]-rest[13])) > .044 {
			t.Fatal("punt left its mooring")
		}
		low, high = min(low, boat[13]-rest[13]), max(high, boat[13]-rest[13])
		for _, z := range []float32{-2.53, 2.5} {
			if math.Abs(float64(boat.TransformPoint(math3d.Vec3{Z: z}).Y-rest[13])) > .09 {
				t.Fatal("punt pitched clear of water")
			}
		}
	}
	if low > -.025 || high < .025 {
		t.Fatal("missing heave")
	}
}

// Check the rendered deck against the server surface, including the top of each abutment.
func TestMoonBridgeDeckContact(t *testing.T) {
	m, _, err := paletteModel(fieldFile("moon_bridge"))
	if err != nil {
		t.Fatal(err)
	}
	terrain := world.OverworldTerrain()
	var cx, cz float32
	for _, spot := range world.FastTravelSpots {
		if spot.ID == "canal" {
			for _, prop := range world.DistrictLayouts[spot.ID] {
				if prop.Model == "moon_bridge" {
					cx, cz = spot.X+prop.X, spot.Z+prop.Z
				}
			}
		}
	}
	base := world.GroundHeight(terrain, cx+6, cz)
	for i := range 191 {
		x := float32(i)*.0625 - 5.9375
		for _, z := range []float32{-.91, 0, .91} {
			want, ok := world.DistrictRoof(terrain, cx+x, cz+z)
			if !ok {
				t.Fatalf("missing walkable surface at %.3f, %.3f", x, z)
			}
			ray := math3d.Ray{Origin: math3d.Vec3{X: x, Y: 5, Z: z}, Dir: math3d.Vec3{Y: -1}}
			var top float32 = -5
			for j := 0; j < len(m.Indices); j += 3 {
				a, b, c := m.Positions[m.Indices[j]], m.Positions[m.Indices[j+1]], m.Positions[m.Indices[j+2]]
				if d, _, _, hit := ray.IntersectTriangle(a, b, c); hit {
					top = max(top, ray.Origin.Y-d)
				}
			}
			if math.Abs(float64(top+base-want)) > .008 {
				t.Fatalf("bridge at %.3f, %.3f: visible deck %.3f m, walkable surface %.3f m", x, z, top+base, want)
			}
		}
	}
	t.Logf("deck checked at 573 points, %d triangles", len(m.Indices)/3)
}

func TestCanalBankSpan(t *testing.T) {
	m, _, err := paletteModel(fieldFile("embankment"))
	if err != nil {
		t.Fatal(err)
	}
	// The six runs in DistrictLayouts join every five metres after rotating the model by a quarter turn.
	var left, right float32
	for _, v := range m.Positions {
		left, right = min(left, v.X), max(right, v.X)
	}
	if left != -2.5 || right != 2.5 {
		t.Fatalf("bank spans %.4f..%.4f, want -2.5..2.5", left, right)
	}
}
