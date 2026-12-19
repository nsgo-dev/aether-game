package toonchar

import (
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"math"
)

// BotanicalMesh builds textured sprays for a landscape prop. Each spray bends along its midrib. Rotating around the branch keeps the crown full when seen from above or from street level.
func BotanicalMesh(name string) render3d.Mesh {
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
