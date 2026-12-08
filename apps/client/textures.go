package main

import (
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

type proceduralTextureSet struct {
	sky        *render3d.Cubemap
	grass      *image.NRGBA
	plaza      *image.NRGBA
	frost      *image.NRGBA
	astral     *image.NRGBA
	masonry    *image.NRGBA
	timber     *image.NRGBA
	roof       *image.NRGBA
	bark       *image.NRGBA
	leafGreen  *image.NRGBA
	leafFrost  *image.NRGBA
	leafAstral *image.NRGBA
	water      *image.NRGBA
	avoid      *image.NRGBA
	stack      *image.NRGBA
	shadow     *image.NRGBA
}

var (
	texCacheOnce sync.Once
	texCache     proceduralTextureSet
	texCacheErr  error
)

func cachedProceduralTextures(sunDir math3d.Vec3) (*proceduralTextureSet, error) {
	texCacheOnce.Do(func() {
		texCache.sky, texCacheErr = buildAnimeSkyCubemap(sunDir)
		if texCacheErr != nil {
			return
		}
		texCache.grass = texGrassMeadow()
		texCache.plaza = texCobblePlaza()
		texCache.frost = texFrostPlaza()
		texCache.astral = texAstralPlaza()
		texCache.masonry = texStoneMasonry()
		texCache.timber = texTimberWall()
		texCache.roof = texRoofShingles()
		texCache.bark = texTreeBark()
		texCache.leafGreen = texFoliage(
			[3]float64{0.16, 0.40, 0.24},
			[3]float64{0.28, 0.60, 0.28},
			[3]float64{0.48, 0.76, 0.34},
		)
		texCache.leafFrost = texFoliage(
			[3]float64{0.26, 0.44, 0.66},
			[3]float64{0.48, 0.70, 0.88},
			[3]float64{0.76, 0.88, 0.96},
		)
		texCache.leafAstral = texFoliage(
			[3]float64{0.54, 0.34, 0.14},
			[3]float64{0.80, 0.56, 0.20},
			[3]float64{0.96, 0.78, 0.34},
		)
		texCache.water = texWater()
		texCache.avoid = texTelegraphRing([3]float64{0.92, 0.20, 0.20}, [3]float64{0.46, 0.10, 0.14})
		texCache.stack = texTelegraphRing([3]float64{0.96, 0.78, 0.22}, [3]float64{0.52, 0.38, 0.10})
		texCache.shadow = texContactShadow()
	})
	return &texCache, texCacheErr
}

// hash2D returns a deterministic pseudo-random float in [0, 1] for tileable coordinates.
func hash2D(ix, iy, period int, seed uint32) float64 {
	if period > 0 {
		ix = ((ix % period) + period) % period
		iy = ((iy % period) + period) % period
	}
	h := uint32(ix)*374761393 ^ uint32(iy)*668265263 ^ seed*1274126177
	h = (h ^ (h >> 13)) * 1274126177
	h ^= h >> 16
	return float64(h&0xffffff) / float64(0xffffff)
}

func smoothNoise2D(u, v float64, freq int, seed uint32) float64 {
	x := u * float64(freq)
	y := v * float64(freq)
	ix := int(math.Floor(x))
	iy := int(math.Floor(y))
	fx := x - float64(ix)
	fy := y - float64(iy)
	sx := fx * fx * (3 - 2*fx)
	sy := fy * fy * (3 - 2*fy)
	n00 := hash2D(ix, iy, freq, seed)
	n10 := hash2D(ix+1, iy, freq, seed)
	n01 := hash2D(ix, iy+1, freq, seed)
	n11 := hash2D(ix+1, iy+1, freq, seed)
	nx0 := n00 + (n10-n00)*sx
	nx1 := n01 + (n11-n01)*sx
	return nx0 + (nx1-nx0)*sy
}

func fbm2D(u, v float64, baseFreq int, octaves int, seed uint32) float64 {
	sum := 0.0
	amp := 0.5
	norm := 0.0
	f := baseFreq
	for o := range octaves {
		sum += smoothNoise2D(u, v, f, seed+uint32(o)*97) * amp
		norm += amp
		amp *= 0.5
		f *= 2
	}
	return sum / norm
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func rgb8(r, g, b float64) color.NRGBA {
	return color.NRGBA{
		R: uint8(math.Round(clamp01(r) * 255)),
		G: uint8(math.Round(clamp01(g) * 255)),
		B: uint8(math.Round(clamp01(b) * 255)),
		A: 255,
	}
}

func mixRGB(a, b [3]float64, t float64) [3]float64 {
	t = clamp01(t)
	return [3]float64{
		a[0] + (b[0]-a[0])*t,
		a[1] + (b[1]-a[1])*t,
		a[2] + (b[2]-a[2])*t,
	}
}

// buildAnimeSkyCubemap paints a stylized Genshin-inspired azure sky panorama
// with a warm sunlit horizon, golden sun halo, and cel-shaded cumulus clouds.
func buildAnimeSkyCubemap(sunDir math3d.Vec3) (*render3d.Cubemap, error) {
	const w, h = 256, 128
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	sun := sunDir.Norm()

	zenith := [3]float64{0.12, 0.39, 0.84}
	midSky := [3]float64{0.34, 0.68, 0.96}
	horizon := [3]float64{0.78, 0.92, 0.99}
	ground := [3]float64{0.38, 0.58, 0.48}
	cloudLit := [3]float64{1.00, 0.99, 0.96}
	cloudShade := [3]float64{0.66, 0.78, 0.93}

	for y := range h {
		v := (float64(y) + 0.5) / float64(h)
		theta := v * math.Pi // 0 = +Y zenith, Pi = -Y nadir
		sinT := math.Sin(theta)
		cosT := math.Cos(theta)
		for x := range w {
			u := (float64(x) + 0.5) / float64(w)
			phi := (u - 0.5) * 2 * math.Pi
			dx := float32(sinT * math.Cos(phi))
			dy := float32(cosT)
			dz := float32(sinT * math.Sin(phi))

			var col [3]float64
			if dy >= 0 {
				elev := math.Pow(float64(dy), 0.55)
				if elev < 0.42 {
					col = mixRGB(horizon, midSky, elev/0.42)
				} else {
					col = mixRGB(midSky, zenith, (elev-0.42)/0.58)
				}
			} else {
				col = mixRGB(horizon, ground, clamp01(float64(-dy)*4.5))
			}

			// Warm golden sun disc and atmospheric scatter halo.
			sunDot := float64(dx*sun.X + dy*sun.Y + dz*sun.Z)
			if sunDot > 0 {
				halo := math.Pow(sunDot, 10) * 0.45
				core := math.Pow(sunDot, 220) * 0.95
				col[0] += halo*1.00 + core*1.00
				col[1] += halo*0.86 + core*0.95
				col[2] += halo*0.58 + core*0.78
			}

			// Stylized cel-shaded cumulus cloud belt hovering above the horizon.
			if dy > 0.04 && dy < 0.54 {
				band := math.Sin(clamp01((float64(dy)-0.04)/0.50) * math.Pi)
				cu := u
				cv := clamp01((float64(dy) - 0.04) / 0.50)
				n := fbm2D(cu, cv*0.5, 6, 4, 41)
				cloudMask := clamp01((n*band - 0.28) * 5.2)
				if cloudMask > 0.02 {
					// Step cloud shading softly for painterly anime cumulus volume.
					litFrac := clamp01(0.35 + cv*0.85 + math.Max(0, sunDot)*0.25)
					stepped := 0.25 + 0.75*clamp01((litFrac-0.42)*4.0)
					cCol := mixRGB(cloudShade, cloudLit, stepped)
					col = mixRGB(col, cCol, cloudMask*0.92)
				}
			}

			c := rgb8(col[0], col[1], col[2])
			img.SetRGBA(x, y, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
		}
	}
	return render3d.CubemapFromEquirectangular(img, 64, false)
}

// texGrassMeadow generates a seamless 256x256 painterly Mondstadt meadow texture.
func texGrassMeadow() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	deepGrass := [3]float64{0.22, 0.50, 0.22}
	midGrass := [3]float64{0.34, 0.66, 0.28}
	sunGrass := [3]float64{0.52, 0.78, 0.32}
	flowerGold := [3]float64{0.96, 0.85, 0.34}
	flowerWhite := [3]float64{0.95, 0.96, 0.92}

	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			macro := fbm2D(u, v, 4, 3, 101)
			// Directional brush-stroke grass blade grain.
			blades := smoothNoise2D(u*1.0, v*0.35, 24, 211)
			col := mixRGB(deepGrass, midGrass, clamp01(macro*1.35))
			col = mixRGB(col, sunGrass, clamp01((blades-0.45)*1.7)*0.55)

			// Tiny scattered wildflowers across the meadow.
			cellX := int(u * 16)
			cellY := int(v * 16)
			fx := u*16 - float64(cellX)
			fy := v*16 - float64(cellY)
			pick := hash2D(cellX, cellY, 16, 307)
			if pick > 0.84 {
				cx := 0.25 + 0.5*hash2D(cellX, cellY, 16, 311)
				cy := 0.25 + 0.5*hash2D(cellX, cellY, 16, 313)
				d := math.Hypot(fx-cx, fy-cy)
				if d < 0.14 {
					if pick > 0.92 {
						col = flowerGold
					} else {
						col = flowerWhite
					}
				}
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texCobblePlaza generates a 512x512 radial limestone Sanctuary Plaza texture with
// concentric stone blocks, golden compass inlay rings, and a central Aether star.
func texCobblePlaza() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	stoneWarm := [3]float64{0.74, 0.68, 0.58}
	stoneCool := [3]float64{0.62, 0.58, 0.52}
	mortar := [3]float64{0.36, 0.33, 0.32}
	goldInlay := [3]float64{0.86, 0.70, 0.30}
	azureInlay := [3]float64{0.28, 0.62, 0.84}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)
			if ang < 0 {
				ang += 2 * math.Pi
			}

			u := float64(x) / float64(size)
			v := float64(y) / float64(size)
			grain := fbm2D(u, v, 8, 3, 501)

			// Concentric radial flagstones.
			ringIdx := int(r * 11)
			ringFrac := r*11 - float64(ringIdx)
			segCount := max(8, (ringIdx+1)*6)
			angNorm := (ang / (2 * math.Pi)) * float64(segCount)
			segIdx := int(angNorm)
			segFrac := angNorm - float64(segIdx)

			tileTint := hash2D(segIdx, ringIdx, 64, 523)
			col := mixRGB(stoneCool, stoneWarm, 0.3+0.7*tileTint)
			col = mixRGB(col, [3]float64{col[0] * 0.9, col[1] * 0.9, col[2] * 0.92}, grain*0.35)

			// Crisp flagstone seams.
			if ringFrac < 0.065 || ringFrac > 0.935 || segFrac < 0.045 || segFrac > 0.955 {
				col = mortar
			}

			// Decorative golden sanctuary rune rings and 8-point compass spokes.
			if math.Abs(r-0.93) < 0.025 || math.Abs(r-0.62) < 0.018 || math.Abs(r-0.28) < 0.016 {
				col = goldInlay
			}
			// Central 8-point star crest medallion.
			if r < 0.27 {
				starAngle := math.Mod(ang, math.Pi/4) - math.Pi/8
				starEdge := 0.25 * math.Cos(math.Pi/8) / math.Cos(starAngle)
				if r < starEdge*0.72 {
					col = mixRGB(azureInlay, goldInlay, clamp01(1-r/0.22))
				}
			}
			// Subtle outer ring darkening for clean edge framing against grass.
			if r > 0.96 {
				col = mixRGB(col, mortar, clamp01((r-0.96)/0.04))
			}

			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texFrostPlaza generates a crystalline ice-and-slate floor for Frostspire Sanctum.
func texFrostPlaza() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	iceLight := [3]float64{0.62, 0.78, 0.90}
	iceDeep := [3]float64{0.34, 0.52, 0.72}
	runeCyan := [3]float64{0.42, 0.86, 0.98}
	seam := [3]float64{0.20, 0.30, 0.46}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			u := float64(x) / float64(size)
			v := float64(y) / float64(size)
			n := fbm2D(u, v, 6, 3, 601)
			col := mixRGB(iceDeep, iceLight, n)
			if math.Abs(r-0.88) < 0.025 || math.Abs(r-0.52) < 0.02 {
				col = runeCyan
			} else if math.Abs(math.Mod(r*8, 1.0)) < 0.06 {
				col = seam
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texAstralPlaza generates an obsidian-and-gold celestial floor for Astral Citadel.
func texAstralPlaza() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	marbleDark := [3]float64{0.18, 0.16, 0.30}
	marbleMid := [3]float64{0.30, 0.25, 0.46}
	gold := [3]float64{0.92, 0.74, 0.30}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)
			u := float64(x) / float64(size)
			v := float64(y) / float64(size)
			n := fbm2D(u, v, 5, 3, 701)
			col := mixRGB(marbleDark, marbleMid, n)
			if math.Abs(r-0.90) < 0.024 || math.Abs(r-0.60) < 0.018 || math.Abs(r-0.30) < 0.016 {
				col = gold
			}
			spoke := math.Abs(math.Sin(ang * 4))
			if spoke < 0.028 && r > 0.30 && r < 0.90 {
				col = gold
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texStoneMasonry generates weathered Mondstadt castle limestone blocks.
func texStoneMasonry() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	light := [3]float64{0.76, 0.72, 0.64}
	mid := [3]float64{0.60, 0.57, 0.53}
	mortar := [3]float64{0.34, 0.33, 0.34}
	moss := [3]float64{0.30, 0.48, 0.28}

	for y := range size {
		v := float64(y) / float64(size)
		row := int(v * 8)
		rf := v*8 - float64(row)
		for x := range size {
			u := float64(x) / float64(size)
			offset := 0.0
			if row%2 == 1 {
				offset = 0.5
			}
			cx := u*4 + offset
			colIdx := int(math.Floor(cx))
			cf := cx - float64(colIdx)

			tint := hash2D(colIdx, row, 16, 809)
			n := fbm2D(u, v, 8, 3, 811)
			col := mixRGB(mid, light, 0.25+0.75*tint)
			col = mixRGB(col, mid, n*0.30)
			if rf < 0.07 || cf < 0.04 {
				col = mortar
			}
			// Soft mossy weathering near the base of pillars/walls.
			if v > 0.78 {
				mossW := clamp01((v - 0.78) / 0.22 * n * 1.4)
				col = mixRGB(col, moss, mossW*0.55)
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texTimberWall generates Mondstadt half-timbered cream plaster with dark oak framing
// and warm sunlit leaded cottage windows.
func texTimberWall() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	plaster := [3]float64{0.85, 0.80, 0.70}
	plasterShade := [3]float64{0.74, 0.69, 0.60}
	oak := [3]float64{0.32, 0.21, 0.14}
	stoneBase := [3]float64{0.56, 0.54, 0.50}
	windowWarm := [3]float64{0.96, 0.76, 0.38}
	windowDeep := [3]float64{0.76, 0.52, 0.22}

	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			n := fbm2D(u, v, 8, 2, 901)
			col := mixRGB(plasterShade, plaster, n)

			// Stone foundation along bottom quarter.
			if v > 0.76 {
				col = mixRGB(stoneBase, [3]float64{0.44, 0.42, 0.40}, n*0.6)
			}

			// Dark oak timber frame beams (vertical posts, horizontal rails, diagonal braces).
			inPost := u < 0.07 || u > 0.93 || math.Abs(u-0.5) < 0.035
			inRail := v < 0.07 || math.Abs(v-0.46) < 0.035 || math.Abs(v-0.76) < 0.04
			if inPost || inRail {
				col = oak
			}

			// Warm glowing arched window on upper half left & right bays.
			for _, wx := range [2]float64{0.28, 0.72} {
				dx := math.Abs(u - wx)
				if dx < 0.11 && v > 0.16 && v < 0.39 {
					if dx > 0.095 || v < 0.18 || v > 0.37 || dx < 0.012 || math.Abs(v-0.275) < 0.012 {
						col = oak
					} else {
						glow := clamp01(1.0 - math.Hypot(dx/0.11, (v-0.27)/0.12)*0.55)
						col = mixRGB(windowDeep, windowWarm, glow)
					}
				}
			}

			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texRoofShingles generates warm terracotta medieval roof tiles.
func texRoofShingles() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	tileA := [3]float64{0.68, 0.28, 0.20}
	tileB := [3]float64{0.54, 0.21, 0.16}
	seam := [3]float64{0.30, 0.12, 0.11}

	for y := range size {
		v := float64(y) / float64(size)
		row := int(v * 10)
		rf := v*10 - float64(row)
		for x := range size {
			u := float64(x) / float64(size)
			off := 0.0
			if row%2 == 1 {
				off = 0.5
			}
			cx := u*8 + off
			colIdx := int(math.Floor(cx))
			cf := cx - float64(colIdx)
			tint := hash2D(colIdx, row, 16, 977)
			col := mixRGB(tileB, tileA, 0.3+0.7*tint)
			// Scalloped bottom shadow edge per shingle row.
			if rf > 0.84 || cf < 0.06 {
				col = seam
			} else if rf < 0.16 {
				col = mixRGB(col, [3]float64{0.82, 0.42, 0.30}, 0.35)
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texTreeBark generates furrowed warm chestnut wood bark.
func texTreeBark() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	dark := [3]float64{0.24, 0.15, 0.10}
	light := [3]float64{0.44, 0.29, 0.19}
	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			ridge := smoothNoise2D(u*2.0, v*0.4, 12, 1009)
			col := mixRGB(dark, light, ridge)
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texFoliage generates layered painterly anime leaf clusters for tree canopies.
func texFoliage(shadowCol, midCol, hiCol [3]float64) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			cluster := fbm2D(u, v, 8, 3, 1103)
			leaf := smoothNoise2D(u, v, 24, 1117)
			// Quantized painterly steps for stylized Genshin foliage.
			h := cluster*0.65 + leaf*0.35
			var col [3]float64
			switch {
			case h < 0.42:
				col = shadowCol
			case h < 0.64:
				col = midCol
			default:
				col = hiCol
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texWater generates shimmering cerulean lake water with stylized painted caustics.
func texWater() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	deep := [3]float64{0.10, 0.42, 0.68}
	mid := [3]float64{0.18, 0.60, 0.82}
	foam := [3]float64{0.76, 0.94, 0.99}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		v := float64(y) / float64(size)
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			u := float64(x) / float64(size)
			r := math.Hypot(nx, ny)
			n1 := fbm2D(u, v, 6, 3, 1201)
			n2 := smoothNoise2D(u*1.5, v*1.5, 16, 1213)
			col := mixRGB(deep, mid, clamp01(n1*1.3))
			// Crisp caustic highlight ribbons.
			if math.Abs(n2-0.52) < 0.055 {
				col = mixRGB(col, foam, 0.65)
			}
			// Stylized white shoreline foam edge.
			if r > 0.86 {
				col = mixRGB(col, foam, clamp01((r-0.86)/0.14)*0.85)
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texTelegraphRing generates a crisp WoW/Genshin floor mechanic rune ring texture.
func texTelegraphRing(outerCol, innerCol [3]float64) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)
			col := innerCol
			if r > 0.86 && r <= 1.0 {
				col = outerCol
			} else if math.Abs(r-0.78) < 0.025 && math.Sin(ang*12) > 0 {
				col = outerCol
			} else if r < 0.14 {
				col = outerCol
			} else {
				// Subtle radial scanline shading inside the hazard area.
				col = mixRGB(innerCol, outerCol, 0.18*clamp01(r))
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texContactShadow generates a dark-slate grounded shadow disc texture.
func texContactShadow() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			shade := 0.16 + 0.16*clamp01(r)
			img.SetNRGBA(x, y, rgb8(shade*0.85, shade*0.92, shade*1.15))
		}
	}
	return img
}
