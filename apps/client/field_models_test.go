package main

import (
	"embed"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/sceneformat"
)

func TestFieldModelCatalog(t *testing.T) {
	// The full catalog includes lazy pet draws, scenery with animated material overrides and the original root-level boss slots.
	files := make(map[string]bool)
	for _, kb := range kilnBossModels {
		files[kb.file] = true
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

func TestSanctuaryModels(t *testing.T) {
	for _, group := range []struct {
		dir   string
		fs    embed.FS
		count int
	}{
		{"pets", embeddedPetsFS, 10},
		{"mounts", embeddedMountsFS, 5},
		{"world", embeddedWorldFS, 12},
	} {
		dir := "assets/models/" + group.dir
		entries, err := group.fs.ReadDir(dir)
		if err != nil || len(entries) != group.count {
			t.Fatalf("%s: %d embedded assets, expected %d: %v", dir, len(entries), group.count, err)
		}
		for _, entry := range entries {
			t.Run(entry.Name(), func(t *testing.T) {
				raw, err := group.fs.ReadFile(dir + "/" + entry.Name())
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
