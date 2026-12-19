package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/gpu"
)

// The 5x5 atlas holds 15 district finishes, nine landmark panels and one palette page.
const panel = 400

type landscapeAtlas struct {
	image *image.RGBA
	spots map[uint32]math3d.Vec2
}

func newLandscapeAtlas(sheets landscapeImages) (*landscapeAtlas, error) {
	a := &landscapeAtlas{image.NewRGBA(image.Rect(0, 0, 5*panel, 5*panel)), make(map[uint32]math3d.Vec2)}
	if err := a.paintTiles(sheets); err != nil {
		return nil, err
	}
	return a, nil
}

// Paint around the last cell so a late zone download preserves the palette.
func (a *landscapeAtlas) paintTiles(sheets landscapeImages) error {
	for i := range 24 {
		src, tile := sheets.craft, i
		switch {
		case i >= 15:
			src, tile = sheets.landmarks, i-15
		case i == 14:
			tile = 1
		case i >= 9:
			src, tile = sheets.ground, i-5
		}
		pitch := src.Bounds().Dx() / 3
		if pitch < panel || src.Bounds().Dy() != pitch*3 {
			return fmt.Errorf("invalid landscape grid %v", src.Bounds())
		}
		margin := (pitch - panel) / 2
		x, y := i%5*panel, i/5*panel
		draw.Draw(a.image, image.Rect(x, y, x+panel, y+panel), src, image.Pt(tile%3*pitch+margin, tile/3*pitch+margin), draw.Src)
	}
	return nil
}

// ---- Landscape sheets ----
//
// The landscape sheets download with the landscape zone (scene_loader.go) instead of being embedded, which keeps them out of the web download that reaches the login screen. Renderer setup paints placeholders of the same size, and syncLandscape uploads the real pixels into the same textures once they arrive, so no material or static draw has to be rebuilt.

// landscapeSheetSize is the edge in pixels of each landscape sheet: a 3x3 grid of 418-pixel cells.
const landscapeSheetSize = 1254

// landscapeImages are the landscape sheets, decoded.
type landscapeImages struct {
	ground, craft, leaf, landmarks, tides *image.RGBA
}

// downloadedLandscape decodes the landscape zone's sheets. It fails with errZoneAssetPending until the zone has delivered every sheet, and with a decode or size error for a damaged sheet.
func downloadedLandscape() (landscapeImages, error) {
	var out landscapeImages
	for _, s := range []struct {
		file string
		dst  **image.RGBA
	}{{"ground.jpg", &out.ground}, {"craft.jpg", &out.craft}, {"leaf.png", &out.leaf}, {"landmarks.png", &out.landmarks}, {"tides.jpg", &out.tides}} {
		raw, err := readZoneFile(s.file)
		if err != nil {
			return landscapeImages{}, err
		}
		img, err := decodeArtBytes(s.file, raw)
		if err != nil {
			return landscapeImages{}, err
		}
		if b := img.Bounds(); b.Dx() != landscapeSheetSize || b.Dy() != landscapeSheetSize {
			return landscapeImages{}, fmt.Errorf("landscape sheet %s is %dx%d, want %dx%d", s.file, b.Dx(), b.Dy(), landscapeSheetSize, landscapeSheetSize)
		}
		*s.dst = img
	}
	return out, nil
}

// placeholderLandscape is painted until the sheets download: flat meadow and plaster tones at the sheets' size, and fully transparent foliage, so the cutout leaf cards stay hidden rather than drawing as solid squares.
func placeholderLandscape() landscapeImages {
	rect := image.Rect(0, 0, landscapeSheetSize, landscapeSheetSize)
	fill := func(c color.RGBA) *image.RGBA {
		img := image.NewRGBA(rect)
		draw.Draw(img, rect, image.NewUniform(c), image.Point{}, draw.Src)
		return img
	}
	return landscapeImages{
		tides:     fill(color.RGBA{R: 0x57, G: 0x80, B: 0x95, A: 255}),
		ground:    fill(color.RGBA{R: 0x86, G: 0x9a, B: 0x6c, A: 0xff}),
		craft:     fill(color.RGBA{R: 0xcf, G: 0xc4, B: 0xa9, A: 0xff}),
		leaf:      image.NewRGBA(rect),
		landmarks: fill(color.RGBA{R: 0xc8, G: 0xb2, B: 0x91, A: 0xff}),
	}
}

// landscapeTextures are the GPU textures painted from the landscape sheets.
type landscapeTextures struct {
	// Placement transforms survive static batching until the district models arrive.
	pendingRelief map[string][]math3d.Mat4
	// sheets are the images setup painted: the downloaded sheets, or placeholderLandscape while they download.
	sheets landscapeImages
	// painted is set once the downloaded sheets are on the GPU, or once repainting failed (the placeholders then stay).
	painted bool
	// floorsPainted is painted's counterpart for the dungeon floor mosaics.
	floorsPainted bool
	frost         *render3d.GPUTexture // Frostspire floor mosaic
	astral        *render3d.GPUTexture // Astral floor mosaic, also the lobby studio's floor
	tides         *render3d.GPUTexture // full-disc sanctuary mosaic
	terrain       *render3d.GPUTexture // the ground sheet as is
	leaves        *render3d.GPUTexture // the leaf sheet as is
	atlas         *landscapeAtlas      // district finishes and swatches
	craft         *render3d.GPUTexture // atlas.image
	houses        []houseTexture       // the cottage and inn atlases, which carry two craft finishes
}

type houseTexture struct {
	image *image.RGBA
	tex   *render3d.GPUTexture
}

// newLandscapeTextures picks the sheets renderer setup paints: the downloaded ones when the zone already arrived, placeholders otherwise.
func newLandscapeTextures() *landscapeTextures {
	if imgs, err := downloadedLandscape(); err == nil {
		return &landscapeTextures{sheets: imgs, painted: true}
	} else if !errors.Is(err, errZoneAssetPending) {
		log.Printf("aether: landscape sheets: %v (using placeholder colours)", err)
	}
	return &landscapeTextures{sheets: placeholderLandscape()}
}

// repaintImages redraws the CPU-side atlases from imgs: the district atlas panels and the house craft regions. Swatches and every other region keep their pixels.
func (lt *landscapeTextures) repaintImages(imgs landscapeImages) error {
	if err := lt.atlas.paintTiles(imgs); err != nil {
		return err
	}
	for _, h := range lt.houses {
		paintHouseCraft(h.image, imgs.craft)
	}
	lt.sheets = imgs
	return nil
}

// repaint uploads imgs into every landscape texture in place.
func (lt *landscapeTextures) repaint(dev *gpu.Device, imgs landscapeImages) error {
	if err := lt.repaintImages(imgs); err != nil {
		return err
	}
	if err := lt.tides.UpdateImage(dev, imgs.tides); err != nil {
		return fmt.Errorf("sanctuary mosaic: %w", err)
	}
	if err := lt.terrain.UpdateImage(dev, imgs.ground); err != nil {
		return fmt.Errorf("terrain sheet: %w", err)
	}
	if err := lt.leaves.UpdateImage(dev, imgs.leaf); err != nil {
		return fmt.Errorf("leaf sheet: %w", err)
	}
	if err := lt.craft.UpdateImage(dev, lt.atlas.image); err != nil {
		return fmt.Errorf("district atlas: %w", err)
	}
	for _, h := range lt.houses {
		if err := h.tex.UpdateImage(dev, h.image); err != nil {
			return fmt.Errorf("house atlas: %w", err)
		}
	}
	return nil
}

// Paint the sheets even if a relief file failed. The base buildings remain
// visible while the download banner offers a retry for the missing files.
func (r *toonRenderer) syncLandscape(dev *gpu.Device) {
	lt := r.landscape
	if lt == nil || (lt.painted && lt.floorsPainted && len(lt.pendingRelief) == 0) {
		return
	}
	zoneLoader.request(zoneLandscape)
	if !lt.floorsPainted && landscapeFilesReady(dungeonFloorFiles) {
		lt.floorsPainted = true
		if err := lt.repaintFloors(dev); err != nil {
			log.Printf("aether: dungeon floors: %v (keeping placeholder colours)", err)
		}
	}
	// The sheets and the models can finish independently, including on retry.
	// Check the cache first so a missing sheet never causes per-frame decoding.
	upload := len(lt.pendingRelief) != 0 && landscapeFilesReady(districtReliefFiles)
	if upload {
		if err := r.uploadDistrictRelief(dev); err != nil {
			log.Printf("aether: district relief: %v", err)
		}
		lt.pendingRelief = nil
	}
	if !lt.painted && landscapeFilesReady(landscapeSheetFiles) {
		lt.painted = true
		imgs, err := downloadedLandscape()
		if err == nil {
			err = lt.repaint(dev, imgs)
		}
		if err == nil {
			return // repaint also uploaded the new palette swatches.
		}
		log.Printf("aether: landscape sheets: %v (keeping placeholder colours)", err)
	}
	if upload {
		if err := lt.craft.UpdateImage(dev, lt.atlas.image); err != nil {
			log.Printf("aether: relief swatches: %v", err)
		}
	}
}

// ---- Dungeon floor mosaics ----
//
// The Frostspire and Astral floor mosaics download with the landscape zone as well, keeping them out of the web download that reaches the login screen. Setup uploads flat placeholders in each mosaic's average tone, and syncLandscape repaints the same textures once the files arrive.

// dungeonFloorFiles are the landscape zone's dungeon floor mosaics.
var dungeonFloorFiles = []string{"floor_frost.jpg", "floor_astral.jpg"}

// dungeonFloorSize is the edge in pixels of each floor mosaic.
const dungeonFloorSize = 768

// dungeonFloorImages are the dungeon floor mosaics, decoded.
type dungeonFloorImages struct {
	frost, astral *image.RGBA
}

// downloadedDungeonFloors decodes the floor mosaics. It fails with errZoneAssetPending until the zone has delivered both, and with a decode or size error for a damaged file.
func downloadedDungeonFloors() (dungeonFloorImages, error) {
	var out dungeonFloorImages
	for _, s := range []struct {
		file string
		dst  **image.RGBA
	}{{"floor_frost.jpg", &out.frost}, {"floor_astral.jpg", &out.astral}} {
		raw, err := readZoneFile(s.file)
		if err != nil {
			return dungeonFloorImages{}, err
		}
		img, err := decodeArtBytes(s.file, raw)
		if err != nil {
			return dungeonFloorImages{}, err
		}
		if b := img.Bounds(); b.Dx() != dungeonFloorSize || b.Dy() != dungeonFloorSize {
			return dungeonFloorImages{}, fmt.Errorf("dungeon floor %s is %dx%d, want %dx%d", s.file, b.Dx(), b.Dy(), dungeonFloorSize, dungeonFloorSize)
		}
		*s.dst = img
	}
	return out, nil
}

// placeholderDungeonFloors are flat images in each mosaic's average tone, at the mosaics' size.
func placeholderDungeonFloors() dungeonFloorImages {
	rect := image.Rect(0, 0, dungeonFloorSize, dungeonFloorSize)
	fill := func(c color.RGBA) *image.RGBA {
		img := image.NewRGBA(rect)
		draw.Draw(img, rect, image.NewUniform(c), image.Point{}, draw.Src)
		return img
	}
	return dungeonFloorImages{
		frost:  fill(color.RGBA{R: 0x8b, G: 0xb3, B: 0xde, A: 0xff}),
		astral: fill(color.RGBA{R: 0x68, G: 0x59, B: 0x75, A: 0xff}),
	}
}

// newDungeonFloors picks the floor images setup uploads: the downloaded ones when the zone already arrived (painted is then true), placeholders otherwise.
func newDungeonFloors() (imgs dungeonFloorImages, painted bool) {
	if imgs, err := downloadedDungeonFloors(); err == nil {
		return imgs, true
	} else if !errors.Is(err, errZoneAssetPending) {
		log.Printf("aether: dungeon floors: %v (using placeholder colours)", err)
	}
	return placeholderDungeonFloors(), false
}

// repaintFloors uploads the downloaded floor mosaics into the floor textures in place.
func (lt *landscapeTextures) repaintFloors(dev *gpu.Device) error {
	imgs, err := downloadedDungeonFloors()
	if err != nil {
		return err
	}
	if err := lt.frost.UpdateImage(dev, imgs.frost); err != nil {
		return fmt.Errorf("frost floor: %w", err)
	}
	if err := lt.astral.UpdateImage(dev, imgs.astral); err != nil {
		return fmt.Errorf("astral floor: %w", err)
	}
	return nil
}

func landscapeFilesReady(files []string) bool {
	for _, file := range files {
		if _, ok := zoneAssets.get(file); !ok {
			return false
		}
	}
	return true
}

func finish(name string, col uint32) (tile int, meters float32) {
	// Match canal_masonry's deck slabs and coping to the slate approach. Leave the arch stones and recessed mortar distinct.
	if name == "moon_bridge" || name == "embankment" {
		switch col {
		case 0xc9ceca, 0xbdc4c5, 0xc2c9ca, 0xb4bdc6, 0x99aabd:
			return 9, 3.8
		}
	}
	if strings.HasSuffix(name, "_walk") {
		// Keep grout, border stones and inlay colours distinct from the painted walking surface.
		switch col {
		case 0x7889ad, 0xccd9eb, 0x99b7ca, 0xaa6241, 0xecc075:
		case 0xdbf2ff:
			return 13, 4
		case 0x7487a6:
			return 4, 3.6
		default:
			return -1, 1
		}
		switch name {
		case "slate_walk", "shrine_walk":
			return 9, 3.8
		case "tile_walk":
			return 10, 3.5
		case "wood_walk":
			return 1, 3
		case "gold_walk":
			return 5, 4
		}
	}
	switch col {
	case 0x223a4b:
		return 0, 3
	case 0x512d2c, 0xaa6241, 0x885039, 0x194b49:
		return 1, 2.8
	case 0xfffcee:
		if name == "white_villa" || name == "azure_dome" || name == "sail_mill" {
			return 2, 6
		}
		return 2, 5
	case 0xa3332d, 0xd63423:
		return 3, 3
	case 0x7487a6, 0x7889ad:
		return 4, 3
	case 0xecc075, 0xeab068, 0xf2c989, 0xd1995c:
		return 5, 4
	case 0x276578:
		if name == "tea_pavilion" {
			return 6, 3
		}
	case 0x2364d1:
		if name == "azure_dome" {
			return 6, 3
		}
		return 14, 1.68
	case 0xb75432:
		if name == "sail_mill" {
			return 7, 2.8
		}
	case 0xdbf2ff:
		return 13, 5
	// Kiln palette keys for the landmark sheet, in row order (districts.py).
	case 0x987632:
		return 15, 1
	case 0xddaa71:
		return 16, 3.7
	case 0x417c78:
		return 17, 2.6
	case 0xefe1cf:
		return 18, 3.2
	case 0xb2593b:
		return 19, 2.3
	case 0x794733:
		return 20, 2.1
	case 0xf2e1bf:
		return 21, 1.45
	case 0x456787:
		return 22, 1.6
	case 0xa64735:
		return 23, 2.2
	case 0x828383:
		return 11, 5
	case 0xc67a41:
		return 12, 6
	}
	return -1, 1
}

// Split UV seams where the dominant face axis changes. One tile index occupies a 64-unit interval in U, leaving local coordinates in [-32,32).
func (a *landscapeAtlas) project(name string, src render3d.Mesh, palette image.Image) (render3d.Mesh, error) {
	var out render3d.Mesh
	seen := make(map[[2]uint32]uint32, len(src.Positions))
	b := palette.Bounds()
	for i := 0; i < len(src.Indices); i += 3 {
		face := src.Indices[i : i+3]
		p := src.Positions[face[0]]
		n := src.Positions[face[1]].Sub(p).Cross(src.Positions[face[2]].Sub(p))
		nx, ny, nz := math.Abs(float64(n.X)), math.Abs(float64(n.Y)), math.Abs(float64(n.Z))
		axis := uint32(0)
		if ny > max(nx, nz) {
			axis = 1
		} else if nx > nz {
			axis = 2
		}
		for _, idx := range face {
			key := [2]uint32{idx, axis}
			if existing, ok := seen[key]; ok {
				out.Indices = append(out.Indices, existing)
				continue
			}
			uv := src.UVs[idx]
			c := palette.At(int(uv.X*float32(b.Dx())), int(uv.Y*float32(b.Dy())))
			r, g, bl, _ := c.RGBA()
			col := r>>8<<16 | g>>8<<8 | bl>>8
			pos := src.Positions[idx]
			if tile, size := finish(name, col); tile >= 0 {
				u, v := pos.X, -pos.Y
				if axis == 1 {
					v = pos.Z
				} else if axis == 2 {
					u = pos.Z
				}
				if tile == 15 {
					// One complete mural per tower. Mirror the right bird toward the opening.
					u = .5 + (5.29-float32(math.Abs(float64(pos.X))))/3.44
					v = (6.55 - pos.Y) / 4.8
				}
				uv = math3d.Vec2{X: (float32(tile)+.5)*64 + u/size, Y: v / size}
			} else {
				var ok bool
				if uv, ok = a.spots[col]; !ok {
					j := len(a.spots)
					if j >= 400 {
						return out, fmt.Errorf("landscape swatches exhausted at %s", name)
					}
					x, y := 4*panel+j%20*20, 4*panel+j/20*20
					draw.Draw(a.image, image.Rect(x, y, x+20, y+20), image.NewUniform(c), image.Point{}, draw.Src)
					uv = math3d.Vec2{X: float32(x+10) / (5 * panel), Y: float32(y+10) / (5 * panel)}
					a.spots[col] = uv
				}
			}
			seen[key] = uint32(len(out.Positions))
			out.Indices = append(out.Indices, seen[key])
			out.Positions = append(out.Positions, pos)
			out.Normals = append(out.Normals, src.Normals[idx])
			if len(src.LinearColors) != 0 {
				out.LinearColors = append(out.LinearColors, src.LinearColors[idx])
			}
			out.UVs = append(out.UVs, uv)
		}
	}
	return out, nil
}

// The environment layout has position, normal and UV. Carry the palette's scalar visibility in normal length, leaving direction unchanged for lighting.
func craftNormal(n math3d.Vec3, visibility float32) math3d.Vec3 {
	return n.Scale(max(.04, min(1, visibility)))
}

// The roof test covers a prop's origin. Reserve the full approach as well so the sides of a rock cluster cannot intrude on a porch.
func blocksEntrance(layout []world.DistrictProp, x, z, radius float32) bool {
	for _, b := range layout {
		var front float32
		switch b.Model {
		case "red_cabin":
			front = 2.87
		case "timber_hall":
			front = 4.15
		case "white_villa", "azure_dome", "canal_house":
			front = 2.45
		default:
			continue
		}
		dx, dz := x-b.X, z-b.Z
		sn, cs := math.Sincos(float64(b.Yaw))
		u := dx*float32(cs) - dz*float32(sn)
		v := dx*float32(sn) + dz*float32(cs)
		du := max(0, max(u, -u)-1.58*b.Scale)
		dv := max(0, front*b.Scale-v, v-(front+3.1)*b.Scale)
		if du*du+dv*dv <= radius*radius {
			return true
		}
	}
	return false
}

// Populate slopes and street edges in local metres, keeping the walkable approaches clear. Only decorative, pass-through geometry belongs here.
func (r *toonRenderer) plantLandscape(dst *[]staticProp) {
	add := func(p staticProp) { *dst = append(*dst, p) }
	for index, s := range world.FastTravelSpots {
		if index != 0 && index < world.FirstDistrict {
			continue
		}
		rng := rand.New(rand.NewPCG(1847, uint64(index+1)))
		unit := rng.Float32
		plant := func(name string, u, v, size float32) {
			x, z := s.X+u, s.Z+v
			y := world.GroundHeight(r.terrain, x, z)
			if _, _, wet := world.WaterSurfaceAt(r.terrain, x, z); wet {
				return
			}
			if roof, hit := world.DistrictRoof(r.terrain, x, z); hit && roof > y+.24 {
				return
			}
			xf := composeNodeMat(x, y, z, 0, unit()*6.28, 0, math3d.Vec3{X: size, Y: size, Z: size})
			prop := r.field[name]
			if prop.valid() && (name == "drift" || name == "granite" || name == "sandstone" || name == "oats") {
				bounds := prop.parts[0].mesh.Bounds()
				center := xf.TransformPoint(bounds.Center())
				ext := bounds.HalfExtents()
				if blocksEntrance(world.DistrictLayouts[s.ID], center.X-s.X, center.Z-s.Z, size*float32(math.Hypot(float64(ext.X), float64(ext.Z)))) {
					return
				}
			}
			addStaticWorldProp(add, prop, x, y, z, 6*size, 91, xf, size > .72)
		}
		bed := func(name string, u, v, width, depth, size float32, count int) {
			for range count {
				plant(name, u+width*(unit()-.5), v+depth*(unit()-.5), size*(.61+.71*unit()))
			}
		}
		switch s.ID {
		case "canal":
			plant("willow", 7.2, 1.5, 1.23)
			plant("willow", -8, -15.7, .91)
			plant("willow", 13, -22, 1.42)
			plant("willow", -21, 2, 1.38)
			for _, side := range []float32{-1, 1} {
				bed("grassland", side*7.8, 4, 8, 5, 1.08, 38)
				bed("lupine", side*5.7, 3, 4.8, 3, .79, 24)
				bed("scrub", side*10, -13, 2, 9, 1.27, 14)
				bed("granite", side*15, -22, 14, 3, 1.15, 9)
				bed("grassland", side*4.54, -10, .57, 15, .55, 27)
			}
			bed("grassland", 0, 5, 7, 4, .36, 10)
			bed("copse", 1, -45, 34, 8, 1.09, 9)
		case "shrine":
			for _, side := range []float32{-1, 1} {
				bed("granite", side*8, -10, 7.8, 25, .9, 17)
				bed("scrub", side*6, -8, 6, 24, 1.21, 53)
				bed("grassland", side*4, -8, 3.8, 26, .93, 67)
				bed("lupine", side*3.7, -8, 3.2, 26, .93, 43)
				bed("petals", side*6, 2, 6, 10, .91, 13)
				bed("copse", side*23, -17, 10, 40, 1.39, 12)
			}
			bed("flower_cherry", 1, -36, 36, 5, 1.06, 9)
		case "fjord":
			bed("snow_spruce", -3, -39, 46, 9, 1.42, 19)
			bed("snow_spruce", 24, -17, 9, 49, 1.39, 15)
			bed("snow_spruce", -25, -13, 8, 47, 1.31, 16)
			for _, side := range []float32{-1, 1} {
				bed("drift", side*6.1, -10, 5, 27, .78, 22)
				bed("drift", side*19, -15, 11, 37, 2.22, 12)
				bed("oats", side*5, -8, 4, 23, .52, 37)
			}
		case "sun":
			bed("sandstone", 17, -12, 9, 21, 1.68, 13)
			bed("sandstone", -22, -3, 9, 25, 2.41, 11)
			bed("sandstone", -4, -5, 3, 20, .49, 14)
			bed("oats", -5, -5, 4, 18, .85, 32)
			bed("oats", 9, -6, 8, 22, 1.12, 46)
			bed("scrub", 8, -1, 4, 6, .87, 16)
			bed("sandstone", 6.6, 2, 6, 6, .61, 14)
			plant("date_palm", -8, -8, 1.34)
		case "azure":
			bed("granite", -15, -14, 4, 34, 1.61, 14)
			bed("granite", 6, -12, 3, 30, .83, 11)
			bed("granite", -5.4, -4, .72, 13, .39, 8)
			bed("lupine", -5, -9, 2, 25, .83, 28)
			bed("grassland", 3, 2, 5, 8, .76, 29)
			bed("scrub", -6, -12, 1.7, 26, 1.23, 26)
			bed("copse", -22, -10, 6, 38, 1.21, 7)
			bed("copse", -5, -34, 26, 7, 1.2, 6)
			bed("lupine", 2.21, -5, 1.2, 13, .83, 20)
		case "ft-sanctuary":
			for i := range 35 {
				a := float64(i) * 2.4
				sn, cs := math.Sincos(a)
				radius := 16 + unit()*8
				u, v := float32(sn)*radius, float32(cs)*radius-4.5
				if math.Abs(sn) < .17 || math.Abs(cs) < .14 {
					continue
				}
				if v < -16 && (u < -19 || u > 19) {
					continue
				}
				bed("grassland", u, v, 6, 6, .89, 14)
				bed("lupine", u, v, 5, 5, .93, 9)
				bed("scrub", u, v, 6, 6, 1.4, 8)
				if i%3 == 1 {
					plant("granite", u, v, 1.31)
				}
				if i%4 == 1 {
					plant("copse", u, v, 1.13)
				}
			}
			bed("copse", -1, -42, 78, 13, 1.41, 18)
			for _, house := range world.SanctuaryHouses {
				x, z, yaw, k := house.X, house.Z, house.Yaw, house.Scale
				y := world.GroundHeight(r.terrain, x, z)
				prop := r.propCottage
				if house.Model == "tavern" {
					prop = r.propTavern
				}
				xf := composeNodeMat(x, y, z, 0, yaw, 0, math3d.Vec3{X: k, Y: k, Z: k})
				addStaticWorldProp(add, prop, x, y, z, 10, 130, xf, true)
				bed("scrub", x, z-4, 12, 4, 1.59, 17)
			}
		}
	}
}
