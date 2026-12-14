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
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/gpu"
)

// The 4x4 sheet combines nine building finishes, six ground finishes and a page of exact Kiln swatches for small details.
const panel = 400

type landscapeAtlas struct {
	image *image.RGBA
	spots map[uint32]math3d.Vec2
}

func newLandscapeAtlas(ground, craft *image.RGBA) (*landscapeAtlas, error) {
	a := &landscapeAtlas{image.NewRGBA(image.Rect(0, 0, 4*panel, 4*panel)), make(map[uint32]math3d.Vec2)}
	if err := a.paintTiles(ground, craft); err != nil {
		return nil, err
	}
	return a, nil
}

// paintTiles copies the fifteen finish panels from the ground and craft sheets. The sixteenth panel holds the Kiln swatches project adds, which it leaves alone, so the renderer repaints a projected atlas in place once the real sheets download.
func (a *landscapeAtlas) paintTiles(ground, craft *image.RGBA) error {
	for i, tile := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 4, 5, 6, 7, 1, 1} {
		src := craft
		if i >= 9 && i < 14 {
			src = ground
		}
		pitch := src.Bounds().Dx() / 3
		if pitch < panel || src.Bounds().Dy() != pitch*3 {
			return fmt.Errorf("invalid landscape grid %v", src.Bounds())
		}
		margin := (pitch - panel) / 2
		x, y := i%4*panel, i/4*panel
		draw.Draw(a.image, image.Rect(x, y, x+panel, y+panel), src, image.Pt(tile%3*pitch+margin, tile/3*pitch+margin), draw.Src)
	}
	return nil
}

// ---- Landscape sheets ----
//
// The ground, craft and leaf sheets download with the landscape zone (scene_loader.go) instead of being embedded, which keeps them out of the web download that reaches the login screen. Renderer setup paints placeholders of the same size, and syncLandscape uploads the real pixels into the same textures once they arrive, so no material or static draw has to be rebuilt.

// landscapeSheetSize is the edge in pixels of each landscape sheet: a 3x3 grid of 418-pixel cells.
const landscapeSheetSize = 1254

// landscapeImages are the three landscape sheets, decoded.
type landscapeImages struct {
	ground, craft, leaf *image.RGBA
}

// downloadedLandscape decodes the landscape zone's sheets. It fails with errZoneAssetPending until the zone has delivered all three, and with a decode or size error for a damaged sheet.
func downloadedLandscape() (landscapeImages, error) {
	var out landscapeImages
	for _, s := range []struct {
		file string
		dst  **image.RGBA
	}{{"ground.jpg", &out.ground}, {"craft.jpg", &out.craft}, {"leaf.png", &out.leaf}} {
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
		ground: fill(color.RGBA{R: 0x86, G: 0x9a, B: 0x6c, A: 0xff}),
		craft:  fill(color.RGBA{R: 0xcf, G: 0xc4, B: 0xa9, A: 0xff}),
		leaf:   image.NewRGBA(rect),
	}
}

// landscapeTextures are the GPU textures painted from the landscape sheets.
type landscapeTextures struct {
	// sheets are the images setup painted: the downloaded sheets, or placeholderLandscape while they download.
	sheets landscapeImages
	// painted is set once the downloaded sheets are on the GPU, or once repainting failed (the placeholders then stay).
	painted bool
	terrain *render3d.GPUTexture // the ground sheet as is
	leaves  *render3d.GPUTexture // the leaf sheet as is
	atlas   *landscapeAtlas      // district finishes and swatches
	craft   *render3d.GPUTexture // atlas.image
	houses  []houseTexture       // the cottage and inn atlases, which carry two craft finishes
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
	if err := lt.atlas.paintTiles(imgs.ground, imgs.craft); err != nil {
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

// syncLandscape runs every frame until the landscape sheets are painted: it keeps the landscape zone requested and, once the zone has downloaded, uploads the real sheets over the placeholders. A failed download leaves the placeholders until the player retries it from the download banner.
func (r *toonRenderer) syncLandscape(dev *gpu.Device) {
	lt := r.landscape
	if lt == nil || lt.painted {
		return
	}
	zoneLoader.request(zoneLandscape)
	if !zoneLoader.state(zoneLandscape).complete() {
		return
	}
	lt.painted = true
	imgs, err := downloadedLandscape()
	if err == nil {
		err = lt.repaint(dev, imgs)
	}
	if err != nil {
		log.Printf("aether: landscape sheets: %v (keeping placeholder colours)", err)
	}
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
	case 0x987632:
		return 8, 1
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
				if tile == 8 {
					u = (pos.X-float32(math.Copysign(5.29, float64(pos.X))))/4.2 + .5
					v = (6.9 - pos.Y) / 4.2
				}
				uv = math3d.Vec2{X: (float32(tile)+.5)*64 + u/size, Y: v / size}
			} else {
				var ok bool
				if uv, ok = a.spots[col]; !ok {
					j := len(a.spots)
					if j >= 400 {
						return out, fmt.Errorf("landscape swatches exhausted at %s", name)
					}
					x, y := 3*panel+j%20*20, 3*panel+j/20*20
					draw.Draw(a.image, image.Rect(x, y, x+20, y+20), image.NewUniform(c), image.Point{}, draw.Src)
					uv = math3d.Vec2{X: float32(x+10) / (4 * panel), Y: float32(y+10) / (4 * panel)}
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

// Each spray bends along its midrib. Rotating around the branch keeps the crown full when seen from above or from street level.
func botanicalMesh(name string) render3d.Mesh {
	var m render3d.Mesh
	vec := func(x, y, z float64) math3d.Vec3 { return math3d.Vec3{X: float32(x), Y: float32(y), Z: float32(z)} }
	spray := func(tile int, base math3d.Vec3, angle, width, height, reach, arch float64) {
		side := vec(math.Cos(angle), 0, -math.Sin(angle))
		along := vec(math.Sin(angle), 0, math.Cos(angle))
		root := uint32(len(m.Positions))
		rows, cols := 4, 3
		if name == "willow" && tile == 5 {
			rows, cols = 5, 2
		} else if tile >= 6 || name == "scrub" || name == "petals" || width < 1.05 {
			rows, cols = 2, 2
		}
		for row := range rows {
			t := float64(row) / float64(rows-1)
			center := base.Add(along.Scale(float32(reach * t))).Add(vec(0, t*height+4*arch*t*(1-t), 0))
			spread := 1.0
			if rows > 2 {
				// Curl the tips and taper the extremities without squeezing the middle of the leaf cluster.
				spread = .73 + .35*math.Sin(t*math.Pi)
				center = center.Add(side.Scale(float32(.14 * width * t * t * math.Sin(angle*3.3))))
			}
			for j := range cols {
				k := 2*float64(j)/float64(cols-1) - 1
				normal := along.Scale(.48).Add(side.Scale(float32(k * .4))).Add(vec(0, .85-t*.3, 0)).Norm()
				pos := center.Add(side.Scale(float32(width * spread * k * .5))).Add(normal.Scale(float32(-.08 * k * k * width)))
				m.Positions = append(m.Positions, pos)
				m.Normals = append(m.Normals, normal)
				m.UVs = append(m.UVs, math3d.Vec2{X: (float32(tile%3) + .01 + .49*float32(k+1)) / 3, Y: (float32(tile/3) + .99 - .98*float32(t)) / 3})
				if row > 0 && j > 0 {
					n := root + uint32(row*cols+j)
					prev := n - uint32(cols)
					m.Indices = append(m.Indices, prev-1, prev, n, prev-1, n, n-1)
				}
			}
		}
	}
	const golden = 2.39996323
	switch name {
	case "flower_cherry", "willow", "copse":
		for i := range 9 {
			a := float64(i) * 2.4
			radius := 2.35 - .46*float64(max(i-5, 0))
			y := 3.75 + float64(i)*.33
			center := vec(radius*math.Cos(a), y, radius*math.Sin(a))
			for j := range 8 {
				b := float64(j)*golden + a
				tile := 0
				if name != "flower_cherry" {
					tile = 2
				}
				size := .91 + .16*math.Sin(3.3*b+a)
				offset := vec(math.Sin(b), 0, math.Cos(b))
				spray(tile, center.Add(offset.Scale(.53)).Add(vec(0, -.83, 0)), b, 3.26*size, 2.13+.61*math.Sin(5*b), 1.19, .47)
				if name == "flower_cherry" && j%2 == 0 {
					tip := center.Add(offset.Scale(1.66))
					spray(0, tip, b+.46, .97, .51+.41*math.Sin(7*b), .84, .28)
					spray(0, tip, b-.37, .81, -.63+.35*math.Sin(4*b), .73, .12)
				}
				if name == "willow" && j%2 == 0 {
					for strand := range 3 {
						theta := b + float64(strand-1)*.43
						root := center.Add(vec(1.4*math.Sin(theta), .61, 1.4*math.Cos(theta)))
						spray(5, root, theta, .88+.19*math.Sin(8*theta), -2.85-.87*math.Cos(theta*4+a), .61+.31*math.Sin(theta*5), .31)
					}
				}
			}
		}
	case "snow_spruce", "cypress":
		for i := range 63 {
			t := float64(i) / 63
			a := golden * float64(i)
			if name == "snow_spruce" {
				r := .43 + (1-t)*(2.21+.27*math.Sin(a*4))
				spray(3, vec(0, 1.52+t*7.21, 0), a, r*1.23, t*1.91-.86, r, .44)
			} else {
				spray(2, vec(0, 1.37+5.81*t, 0), a, 1.16-.64*t, 1.55, 1.1-.9*t, .1)
			}
		}
	case "date_palm":
		for i := range 27 {
			a := float64(i) * golden
			t := float64(i) / 27
			spray(4, vec(.55, 4.72, 0), a, 1.86, 4.86*t-1.64, 3.86-2.37*t*t, 1.13)
		}
	case "white_villa", "bougainvillea":
		for i := range 21 {
			a := golden * float64(i)
			x := float64(i) / 7
			if name == "white_villa" {
				trail := .56 + 1.97*math.Pow(1-x/3, 3) + .21*math.Sin(a*4)
				spray(1, vec(2.43-.98*x, 3.83, 2.58), .33*math.Sin(a), 1.16, -trail, .38, .36)
				spray(1, vec(2.43-.98*x, 4.18-trail, 2.94), .52*math.Cos(a), .54, -.77-.24*math.Cos(a*2), .11, .06)
			} else {
				spray(1, vec(x-1.5, .28, 0), a, 1.24, 1.11+.27*math.Sin(x*4), .65, .16)
			}
		}
	case "grassland", "lupine", "oats", "petals", "scrub":
		tile := map[string]int{"grassland": 6, "lupine": 7, "oats": 8, "petals": 0, "scrub": 2}[name]
		for i := range 6 {
			a := golden * float64(i)
			if name == "petals" {
				spray(0, vec(.34*math.Cos(a), .034, .34*math.Sin(a)), a, .38+.12*math.Cos(3*a), .012, .48, .025)
			} else {
				spray(tile, vec(.38*math.Cos(a), -.09, .38*math.Sin(a)), a, 1.23, .71+.23*math.Sin(2*a), .47, .08)
				if i%2 == 0 {
					spray(tile, vec(.17*math.Sin(a), -.045, .14*math.Cos(a)), a+.45, .53, .54+.19*math.Sin(4*a), .31, .045)
				}
			}
		}
	}
	return m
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
