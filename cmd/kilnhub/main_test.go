package main

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/sceneformat"
	"github.com/nsgo-dev/game/pkg/world3d"
)

func TestHubTerrainRoundTrip(t *testing.T) {
	root := t.TempDir()
	read := func(file string) []byte {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, name := range []string{"scenes/hub.scene.yaml", "resources/zones/landscape/ground.jpg", "assets/art/floor_plaza.jpg"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, read(filepath.Join("..", "..", "apps", "client", name)), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "stage"), 0755); err != nil {
		t.Fatal(err)
	}
	original := read(filepath.Join(root, "scenes", "hub.scene.yaml"))
	if err := stageHub(root, "stage"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, read(filepath.Join(root, "scenes", "hub.scene.yaml"))) {
		t.Fatal("source scene changed")
	}
	doc, err := sceneformat.Parse(read(filepath.Join(root, "stage", "hub.scene.yaml")))
	if err != nil {
		t.Fatal(err)
	}
	terrain, err := world3d.ParseTerrain(read(filepath.Join(root, doc.Layers[len(doc.Layers)-1].Objects[0].Terrain)))
	if err != nil {
		t.Fatal(err)
	}
	decode := func(name string) image.Image {
		img, err := png.Decode(bytes.NewReader(read(filepath.Join(root, name))))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	plaza := doc.Layers[len(doc.Layers)-1].Objects[1]
	if plaza.ScaleX == nil || plaza.ScaleZ == nil || *plaza.ScaleX != world.PlazaRadius*2 || *plaza.ScaleX != *plaza.ScaleZ || plaza.Material == "" {
		t.Fatal("incorrect plaza size or material")
	}
	tile := decode("stage/plaza.png")
	_, _, _, edge := tile.At(0, 0).RGBA()
	_, _, _, center := tile.At(tile.Bounds().Dx()/2, tile.Bounds().Dy()/2).RGBA()
	if edge != 0 || center != 65535 {
		t.Fatal("plaza footprint must be circular")
	}
	images := world3d.TerrainImages{Heightmap: decode(terrain.Heightmap)}
	for _, name := range terrain.SplatMaps {
		images.SplatMaps = append(images.SplatMaps, decode(name))
	}
	restored, err := terrain.BuildHeightmap(images)
	if err != nil {
		t.Fatal(err)
	}
	actual := world.OverworldTerrain()
	if restored.Cols != actual.Cols || restored.Rows != actual.Rows || restored.CellSize != actual.CellSize || restored.Origin.X != actual.Origin.X || restored.Origin.Z != actual.Origin.Z {
		t.Fatal("world bounds changed")
	}
	var maxDelta float64
	for row := range actual.Rows {
		for col := range actual.Cols {
			maxDelta = max(maxDelta, math.Abs(float64(restored.SampleHeight(col, row)-actual.SampleHeight(col, row))))
		}
	}
	t.Logf("maximum height error %.7f m", maxDelta)
	if maxDelta > .001 {
		t.Fatal("terrain differs by more than one millimetre")
	}
	if len(terrain.Layers) != 5 {
		t.Fatal("missing biome or road layer")
	}
	for _, l := range terrain.Layers {
		if decode(l.Albedo).Bounds().Empty() {
			t.Fatal(l.Name)
		}
	}
}
