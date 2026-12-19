// Command kilnhub renders the sanctuary or a fast travel district on the procedural overworld terrain using Kiln.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/resource"
	"github.com/nsgo-dev/nsgo-game/pkg/sceneformat"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
)

func main() {
	kiln := flag.String("kiln", "kiln", "Kiln executable")
	out := flag.String("o", "", "output PNG")
	size := flag.String("size", "1280x720", "output WxH")
	district := flag.String("district", "", "fast travel district ID or all")
	flag.Parse()
	if err := renderHub(*kiln, *out, *size, *district); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func renderHub(kiln, out, size, district string) error {
	if district == "all" {
		if out != "" {
			return fmt.Errorf("-o requires a single district")
		}
		for _, spot := range world.FastTravelSpots[world.FirstDistrict:] {
			if err := renderHub(kiln, "", size, spot.ID); err != nil {
				return err
			}
		}
		return nil
	}
	if _, ok := districtViews[district]; district != "" && !ok {
		return fmt.Errorf("unknown district %q", district)
	}
	if out == "" {
		out = "bin/hub.png"
		if district != "" {
			out = "bin/" + district + ".png"
		}
	}
	root := filepath.Join("apps", "client")
	dir, err := os.MkdirTemp(root, ".kiln-hub-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = stageHub(root, filepath.Base(dir), district); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, kiln, "render", filepath.Join(dir, "hub.scene.yaml"), "-asset-root", root, "-shading", "anime", "-size", size, "-ss", "2", "-o", out)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func stageHub(root, folder, district string) error {
	src, err := os.ReadFile(filepath.Join(root, "scenes", "hub.scene.yaml"))
	if err != nil {
		return err
	}
	doc, err := sceneformat.Parse(src)
	if err != nil {
		return err
	}
	atlasData, err := os.ReadFile(filepath.Join(root, "resources", "zones", "landscape", "ground.jpg"))
	if err != nil {
		return err
	}
	atlas, err := jpeg.Decode(bytes.NewReader(atlasData))
	if err != nil {
		return err
	}
	hm := world.OverworldTerrain()
	normalized := *hm
	normalized.Heights = slices.Clone(hm.Heights)
	lo, hi := slices.Min(hm.Heights), slices.Max(hm.Heights)
	// Keep negative valleys and mountain peaks within the unsigned 16-bit heightmap.
	for i, h := range hm.Heights {
		normalized.Heights[i] = (h - lo) / (hi - lo)
	}
	terrain := world3d.TerrainDoc{Version: 1, Name: "Overworld", Origin: &[3]float32{hm.Origin.X, hm.Origin.Y + lo*hm.HeightScale, hm.Origin.Z}, CellSize: hm.CellSize, HeightScale: (hi - lo) * hm.HeightScale, Heightmap: folder + "/height.png", SplatMaps: []string{folder + "/biomes.png", folder + "/roads.png"}}
	write := func(path string, data []byte) error {
		return os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), data, 0644)
	}
	writePNG := func(name string, img image.Image) error {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
		return write(name, buf.Bytes())
	}
	if err = writePNG(terrain.Heightmap, normalized.ToGray16()); err != nil {
		return err
	}
	biomes, roads := surfaceWeights(hm)
	if err = writePNG(terrain.SplatMaps[0], biomes); err != nil {
		return err
	}
	if err = writePNG(terrain.SplatMaps[1], roads); err != nil {
		return err
	}
	for _, cell := range []struct {
		name  string
		x, y  int
		scale float32
	}{
		{"plains", 0, 0, 1}, {"frost", 1, 0, 1}, {"canyon", 2, 0, 1}, {"wetlands", 2, 2, 1}, {"paving", 2, 1, 1.8},
	} {
		tex := folder + "/" + cell.name + ".png"
		if err = writePNG(tex, groundTile(atlas, cell.x, cell.y)); err != nil {
			return err
		}
		repeat := float32(hm.Cols-1) * hm.CellSize * cell.scale / (2 * 6.7)
		terrain.Layers = append(terrain.Layers, world3d.TerrainLayerDoc{Name: cell.name, Albedo: tex, UVScale: &[2]float32{repeat, repeat}})
	}
	data, err := world3d.EncodeTerrain(&terrain)
	if err != nil {
		return err
	}
	terrainPath := folder + "/hub.terrain.yaml"
	if err = write(terrainPath, data); err != nil {
		return err
	}
	objects := []sceneformat.ObjectDoc{{ID: "overworld_ground", Terrain: terrainPath}}
	if district != "" {
		if err := districtScene(doc, hm, district, root, folder, write, writePNG); err != nil {
			return err
		}
	} else {
		floor, err := os.ReadFile(filepath.Join(root, "assets", "art", "floor_plaza.jpg"))
		if err != nil {
			return err
		}
		img, err := jpeg.Decode(bytes.NewReader(floor))
		if err != nil {
			return err
		}
		// A masked plane has the same radial UV mapping as the client's unit disc.
		tile := image.NewNRGBA(img.Bounds())
		for y := range tile.Rect.Dy() {
			for x := range tile.Rect.Dx() {
				u, v := (float64(x)+.5)*2/float64(tile.Rect.Dx())-1, (float64(y)+.5)*2/float64(tile.Rect.Dy())-1
				if u*u+v*v <= 1 {
					tile.Set(x, y, img.At(x, y))
				}
			}
		}
		if err = writePNG(folder+"/plaza.png", tile); err != nil {
			return err
		}
		stone, err := resource.Encode(&resource.Material{Header: resource.NewHeader(resource.KindMaterial), Texture: folder + "/plaza.png", Alpha: resource.AlphaSettings{Mode: "cutout"}})
		if err != nil {
			return err
		}
		mat := folder + "/plaza.material.yaml"
		if err = write(mat, stone); err != nil {
			return err
		}
		diameter := float32(world.PlazaRadius * 2)
		objects = append(objects, sceneformat.ObjectDoc{ID: "sanctuary_paving", Mesh: "plane", Material: mat, ScaleX: &diameter, ScaleZ: &diameter, Y: .022, CastShadow: "off", Properties: map[string]any{"animeKind": "gouache_ground"}})
	}
	doc.Layers = append(doc.Layers, sceneformat.LayerDoc{Name: "Overworld", Objects: objects})
	data, err = sceneformat.Encode(doc)
	if err != nil {
		return err
	}
	return write(folder+"/hub.scene.yaml", data)
}

// Match the inset and mirrored repeat of surface() in pkg/toonchar/env_pipeline.go.
func groundTile(atlas image.Image, col, row int) image.Image {
	cell := atlas.Bounds().Dx() / 3
	pad := int(math.Round(.04 * float64(cell)))
	n := cell - 2*pad
	dst := image.NewRGBA(image.Rect(0, 0, 2*n, 2*n))
	for y := range n {
		for x := range n {
			c := atlas.At(col*cell+pad+x, row*cell+pad+y)
			dst.Set(x, y, c)
			dst.Set(2*n-1-x, y, c)
			dst.Set(x, 2*n-1-y, c)
			dst.Set(2*n-1-x, 2*n-1-y, c)
		}
	}
	return dst
}

func surfaceWeights(h *world3d.Heightmap) (*image.NRGBA, *image.NRGBA) {
	biomes := image.NewNRGBA(image.Rect(0, 0, h.Cols, h.Rows))
	roads := image.NewNRGBA(biomes.Bounds())
	channel := func(w float32) uint8 { return uint8(min(max(w, 0), 1)*255 + .5) }
	for row := range h.Rows {
		z := h.Origin.Z + float32(row)*h.CellSize
		for col := range h.Cols {
			x := h.Origin.X + float32(col)*h.CellSize
			w := world.BiomeWeights(x, z)
			fade := min(max((float32(math.Hypot(float64(x), float64(z)))-13)/5, 0), 1)
			road := world.RoadWeight(x, z) * fade * fade * (3 - 2*fade) * .72
			for i := range w {
				w[i] *= 1 - road
			}
			biomes.SetNRGBA(col, row, color.NRGBA{R: channel(w[0]), G: channel(w[1]), B: channel(w[2]), A: channel(w[3])})
			roads.SetNRGBA(col, row, color.NRGBA{R: channel(road), A: 255})
		}
	}
	return biomes, roads
}
