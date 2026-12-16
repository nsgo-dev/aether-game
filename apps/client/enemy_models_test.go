package main

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/gltf"
)

// TestEveryEnemyTypeHasAnEmbeddedModel checks that every enemy type has a style and an embedded Kiln model that parses into a non-empty mesh, and that the snapshot name of every open-world camp resolves to its type while World Bosses and dungeon adds keep their own models.
func TestEveryEnemyTypeHasAnEmbeddedModel(t *testing.T) {
	for _, et := range world.EnemyTypes {
		if _, ok := enemyModelStyles[et.ID]; !ok {
			t.Fatalf("enemy type %s has no model style", et.ID)
		}
		m, err := loadEmbeddedGLBMesh(enemyModelFile(et.ID))
		if err != nil {
			t.Fatalf("enemy type %s: %v", et.ID, err)
		}
		if len(m.Positions) == 0 || len(m.Indices) < 3*200 {
			t.Fatalf("enemy model %s is nearly empty: %d vertices, %d indices", et.ID, len(m.Positions), len(m.Indices))
		}
	}
	if len(enemyModelStyles) != len(world.EnemyTypes) {
		t.Fatalf("%d model styles for %d enemy types", len(enemyModelStyles), len(world.EnemyTypes))
	}
	for _, c := range world.MonsterCamps {
		add := protocol.AddSnapshot{Kind: c.Kind, Name: c.Name}
		et, ok := enemyTypeForAdd(protocol.ZoneHub, add)
		if strings.HasPrefix(c.ID, "worldboss-") {
			if ok {
				t.Fatalf("World Boss %s must keep its boss model, got %s", c.Name, et.ID)
			}
			continue
		}
		want, _ := world.EnemyTypeOfCamp(c)
		if !ok || et.ID != want.ID {
			t.Fatalf("camp %s (%s) draws as %q, want %q", c.ID, c.Name, et.ID, want.ID)
		}
		if _, ok := enemyTypeForAdd(protocol.ZoneDungeon, add); ok {
			t.Fatalf("a dungeon add named %s must not use an open-world model", c.Name)
		}
	}
}

// An enemy model compiled with a baked colour texture hands that texture to its material; one without keeps its style colour, and one whose primitives use different textures is refused.
func TestEnemyModelTexture(t *testing.T) {
	for _, et := range world.EnemyTypes {
		doc, err := embeddedGLB(enemyModelFile(et.ID))
		if err != nil {
			t.Fatal(err)
		}
		img, err := enemyModelTexture(doc)
		if err != nil || img == nil || img.Bounds().Dx() < 64 {
			t.Fatalf("%s: has texture %v, err %v; every enemy model is compiled with a baked colour texture", et.ID, img != nil, err)
		}
	}
	doc, err := embeddedGLB(enemyModelFile(world.EnemyTypes[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	mixed := *doc
	mixed.Meshes = append([]gltf.Mesh(nil), doc.Meshes...)
	mixed.Meshes[0].Primitives = append(append([]gltf.Primitive(nil), doc.Meshes[0].Primitives...), doc.Meshes[0].Primitives[0])
	mixed.Meshes[0].Primitives[len(mixed.Meshes[0].Primitives)-1].Material = -1
	if _, err := enemyModelTexture(&mixed); err == nil {
		t.Fatal("primitives with and without the colour texture must be refused")
	}
	plain := *doc
	plain.Materials = append([]gltf.Material(nil), doc.Materials...)
	for i := range plain.Materials {
		plain.Materials[i].BaseColorTexture = nil
	}
	if img, err := enemyModelTexture(&plain); err != nil || img != nil {
		t.Fatalf("model without a colour texture: has texture %v, err %v", img != nil, err)
	}
}
