package main

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// The 4x4 sheet combines nine building finishes, six ground finishes and a page of exact Kiln swatches for small details.
const panel = 400

type landscapeAtlas struct {
	image *image.RGBA
	spots map[uint32]math3d.Vec2
}

func newLandscapeAtlas(ground *image.RGBA) (*landscapeAtlas, error) {
	craft, err := decodeArt("assets/landscape/craft.jpg")
	if err != nil {
		return nil, err
	}
	a := &landscapeAtlas{image.NewRGBA(image.Rect(0, 0, 4*panel, 4*panel)), make(map[uint32]math3d.Vec2)}
	for i, tile := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 4, 5, 6, 7, 1, 3} {
		src := craft
		if i >= 9 {
			src = ground
		}
		pitch := src.Bounds().Dx() / 3
		if pitch < panel || src.Bounds().Dy() != pitch*3 {
			return nil, fmt.Errorf("invalid landscape grid %v", src.Bounds())
		}
		margin := (pitch - panel) / 2
		x, y := i%4*panel, i/4*panel
		draw.Draw(a.image, image.Rect(x, y, x+panel, y+panel), src, image.Pt(tile%3*pitch+margin, tile/3*pitch+margin), draw.Src)
	}
	return a, nil
}

func finish(name string, col uint32) (tile int, meters float32) {
	if strings.HasSuffix(name, "_walk") {
		switch name {
		case "slate_walk":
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
			return 10, 9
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
			out.UVs = append(out.UVs, uv)
		}
	}
	return out, nil
}

// Each spray bends along its midrib. Rotating around the branch keeps the crown full when seen from above or from street level.
func botanicalMesh(name string) render3d.Mesh {
	var m render3d.Mesh
	vec := func(x, y, z float64) math3d.Vec3 { return math3d.Vec3{X: float32(x), Y: float32(y), Z: float32(z)} }
	spray := func(tile int, base math3d.Vec3, angle, width, height, reach, arch float64) {
		side := vec(math.Cos(angle), 0, -math.Sin(angle))
		along := vec(math.Sin(angle), 0, math.Cos(angle))
		root := uint32(len(m.Positions))
		for row := range 4 {
			t := float64(row) / 3
			center := base.Add(along.Scale(float32(reach * t))).Add(vec(0, t*height+4*arch*t*(1-t), 0))
			for j := range 3 {
				k := float64(j - 1)
				normal := along.Scale(.48).Add(side.Scale(float32(k * .4))).Add(vec(0, .85-t*.3, 0)).Norm()
				pos := center.Add(side.Scale(float32(width * k * .5))).Add(normal.Scale(float32(-.08 * k * k * width)))
				m.Positions = append(m.Positions, pos)
				m.Normals = append(m.Normals, normal)
				m.UVs = append(m.UVs, math3d.Vec2{X: (float32(tile%3) + .01 + .49*float32(j)) / 3, Y: (float32(tile/3) + .99 - .98*float32(t)) / 3})
				if row > 0 && j > 0 {
					n := root + uint32(row*3+j)
					m.Indices = append(m.Indices, n-4, n-3, n, n-4, n, n-1)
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
				spray(tile, center.Add(vec(.53*math.Sin(b), -.93, .53*math.Cos(b))), b, 3.35, 2.29+.52*math.Sin(5*b), 1.19, .47)
				if name == "willow" && j%2 == 0 {
					spray(5, center.Add(vec(math.Sin(b), .6, math.Cos(b))), b, 2.15, -3.13, 1.08, .21)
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
				spray(1, vec(2.43-.98*x, 3.83, 2.58), a*.13, 1.63, -.67-2*math.Pow(1-x/3, 3), .44, .5)
			} else {
				spray(1, vec(x-1.5, .28, 0), a, 1.24, 1.11+.27*math.Sin(x*4), .65, .16)
			}
		}
	case "grassland", "lupine", "oats", "petals", "scrub":
		tile := map[string]int{"grassland": 6, "lupine": 7, "oats": 8, "petals": 0, "scrub": 2}[name]
		for i := range 6 {
			a := golden * float64(i)
			spray(tile, vec(.38*math.Cos(a), -.09, .38*math.Sin(a)), a, 1.44, .73+.22*math.Sin(2*a), .49, .06)
		}
	}
	return m
}
