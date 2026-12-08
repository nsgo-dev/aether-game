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
	sky         *render3d.Cubemap
	grass       image.Image
	plaza       *image.NRGBA
	frost       *image.NRGBA
	astral      *image.NRGBA
	masonry     image.Image
	timber      image.Image
	roof        image.Image
	bark        *image.NRGBA
	leafGreen   *image.NRGBA
	leafFrost   *image.NRGBA
	leafAstral  *image.NRGBA
	water       *image.NRGBA
	avoid       *image.NRGBA
	stack       *image.NRGBA
	shadow      *image.NRGBA
	portalAzure *image.NRGBA
	portalFrost *image.NRGBA
	portalGold  *image.NRGBA
	glowMote    *image.NRGBA
}

var (
	texCacheOnce sync.Once
	texCache     proceduralTextureSet
	texCacheErr  error
)

func cachedProceduralTextures(sunDir math3d.Vec3) (*proceduralTextureSet, error) {
	texCacheOnce.Do(func() {
		// Prefer hand-painted Genshin studio artwork embedded under assets/art/.
		if skyImg, err := decodeEmbeddedArtImage("sky_mondstadt.jpg"); err == nil {
			texCache.sky, texCacheErr = render3d.CubemapFromEquirectangular(skyImg, 128, false)
		} else {
			texCache.sky, texCacheErr = buildAnimeSkyCubemap(sunDir)
		}
		if texCacheErr != nil {
			return
		}
		if img, err := decodeEmbeddedArtImage("tex_grass.jpg"); err == nil {
			texCache.grass = img
		} else {
			texCache.grass = texGrassMeadow()
		}
		texCache.plaza = texCobblePlaza()
		texCache.frost = texFrostPlaza()
		texCache.astral = texAstralPlaza()
		if img, err := decodeEmbeddedArtImage("tex_stone.jpg"); err == nil {
			texCache.masonry = img
		} else {
			texCache.masonry = texStoneMasonry()
		}
		if img, err := decodeEmbeddedArtImage("tex_timber.jpg"); err == nil {
			texCache.timber = img
		} else {
			texCache.timber = texTimberWall()
		}
		if img, err := decodeEmbeddedArtImage("tex_roof.jpg"); err == nil {
			texCache.roof = img
		} else {
			texCache.roof = texRoofShingles()
		}
		texCache.bark = texTreeBark()
		texCache.leafGreen = texFoliage(
			[3]float64{0.22, 0.56, 0.42},
			[3]float64{0.38, 0.74, 0.36},
			[3]float64{0.62, 0.88, 0.38},
		)
		texCache.leafFrost = texFoliage(
			[3]float64{0.38, 0.58, 0.80},
			[3]float64{0.62, 0.80, 0.94},
			[3]float64{0.86, 0.94, 1.00},
		)
		texCache.leafAstral = texFoliage(
			[3]float64{0.68, 0.46, 0.24},
			[3]float64{0.90, 0.70, 0.32},
			[3]float64{0.99, 0.88, 0.52},
		)
		texCache.water = texWater()
		texCache.avoid = texTelegraphRing([3]float64{0.96, 0.26, 0.28}, [3]float64{0.86, 0.18, 0.24})
		texCache.stack = texTelegraphRing([3]float64{0.98, 0.84, 0.34}, [3]float64{0.94, 0.74, 0.22})
		texCache.shadow = texSoftShadow()
		texCache.portalAzure = texPortalVeil([3]float64{0.32, 0.78, 0.98}, [3]float64{0.88, 0.96, 1.00})
		texCache.portalFrost = texPortalVeil([3]float64{0.46, 0.88, 0.98}, [3]float64{0.82, 0.94, 1.00})
		texCache.portalGold = texPortalVeil([3]float64{0.96, 0.76, 0.32}, [3]float64{0.98, 0.88, 0.62})
		texCache.glowMote = texGlowOrb()
	})
	return &texCache, texCacheErr
}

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

func smoothstep64(e0, e1, x float64) float64 {
	t := clamp01((x - e0) / math.Max(e1-e0, 1e-6))
	return t * t * (3 - 2*t)
}

func rgba8(r, g, b, a float64) color.NRGBA {
	return color.NRGBA{
		R: uint8(math.Round(clamp01(r) * 255)),
		G: uint8(math.Round(clamp01(g) * 255)),
		B: uint8(math.Round(clamp01(b) * 255)),
		A: uint8(math.Round(clamp01(a) * 255)),
	}
}

func rgb8(r, g, b float64) color.NRGBA { return rgba8(r, g, b, 1) }

func mixRGB(a, b [3]float64, t float64) [3]float64 {
	t = clamp01(t)
	return [3]float64{
		a[0] + (b[0]-a[0])*t,
		a[1] + (b[1]-a[1])*t,
		a[2] + (b[2]-a[2])*t,
	}
}

// buildAnimeSkyCubemap paints a luminous Genshin Mondstadt sky with airy azure
// zenith, warm pastel cream horizon, golden sun glow, and soft painterly clouds.
func buildAnimeSkyCubemap(sunDir math3d.Vec3) (*render3d.Cubemap, error) {
	const w, h = 256, 128
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	sun := sunDir.Norm()

	zenith := [3]float64{0.16, 0.46, 0.88}
	midSky := [3]float64{0.42, 0.74, 0.98}
	horizon := [3]float64{0.84, 0.94, 0.99}
	ground := [3]float64{0.58, 0.80, 0.86}
	cloudLit := [3]float64{1.00, 0.99, 0.97}
	cloudShade := [3]float64{0.78, 0.88, 0.97}

	for y := range h {
		v := (float64(y) + 0.5) / float64(h)
		theta := v * math.Pi
		sinT, cosT := math.Sin(theta), math.Cos(theta)
		for x := range w {
			u := (float64(x) + 0.5) / float64(w)
			phi := (u - 0.5) * 2 * math.Pi
			dx := float32(sinT * math.Cos(phi))
			dy := float32(cosT)
			dz := float32(sinT * math.Sin(phi))

			var col [3]float64
			if dy >= 0 {
				elev := math.Pow(float64(dy), 0.52)
				if elev < 0.44 {
					col = mixRGB(horizon, midSky, elev/0.44)
				} else {
					col = mixRGB(midSky, zenith, (elev-0.44)/0.56)
				}
			} else {
				col = mixRGB(horizon, ground, clamp01(float64(-dy)*3.5))
			}

			sunDot := float64(dx*sun.X + dy*sun.Y + dz*sun.Z)
			if sunDot > 0 {
				halo := math.Pow(sunDot, 7) * 0.42
				core := math.Pow(sunDot, 180) * 0.85
				col[0] += halo*1.00 + core*1.00
				col[1] += halo*0.92 + core*0.97
				col[2] += halo*0.72 + core*0.84
			}

			// Dreamy fluffy Genshin cumulus cloud belt hovering near the horizon.
			if dy > 0.03 && dy < 0.52 {
				band := math.Sin(clamp01((float64(dy)-0.03)/0.49) * math.Pi)
				cv := clamp01((float64(dy) - 0.03) / 0.49)
				n := fbm2D(u, cv*0.45, 5, 4, 41)
				cloudMask := smoothstep64(0.30, 0.52, n*band)
				if cloudMask > 0.01 {
					litFrac := clamp01(0.40 + cv*0.75 + math.Max(0, sunDot)*0.22)
					cCol := mixRGB(cloudShade, cloudLit, smoothstep64(0.38, 0.72, litFrac))
					col = mixRGB(col, cCol, cloudMask*0.88)
				}
			}

			c := rgb8(col[0], col[1], col[2])
			img.SetRGBA(x, y, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
		}
	}
	return render3d.CubemapFromEquirectangular(img, 64, false)
}

// texGrassMeadow paints a luminous spring Mondstadt meadow (warm chartreuse sunlit
// tops flowing into fresh emerald and cool teal shadows — zero harsh white dots).
func texGrassMeadow() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	tealShade := [3]float64{0.26, 0.58, 0.36}
	emeraldMid := [3]float64{0.42, 0.74, 0.34}
	sunChartreuse := [3]float64{0.62, 0.84, 0.36}

	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			macro := fbm2D(u, v, 3, 3, 101)
			strokes := smoothNoise2D(u, v*0.4, 20, 211)
			col := mixRGB(tealShade, emeraldMid, smoothstep64(0.25, 0.75, macro))
			col = mixRGB(col, sunChartreuse, smoothstep64(0.45, 0.85, macro*0.6+strokes*0.4)*0.65)
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texCobblePlaza paints a smooth, high-resolution 512x512 pale Mondstadt
// ivory-limestone sanctuary plaza with whisper-soft mortar joints and refined
// champagne-gold compass inlay (NO dark pixelated brown brick blocks).
func texCobblePlaza() *image.NRGBA {
	const size = 512
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	ivoryWarm := [3]float64{0.92, 0.89, 0.82}
	ivoryCool := [3]float64{0.84, 0.82, 0.77}
	softSeam := [3]float64{0.71, 0.68, 0.63}
	goldInlay := [3]float64{0.88, 0.76, 0.44}
	azureInlay := [3]float64{0.54, 0.78, 0.90}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		v := float64(y) / float64(size)
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			u := float64(x) / float64(size)
			r := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)
			if ang < 0 {
				ang += 2 * math.Pi
			}

			grain := fbm2D(u, v, 6, 3, 501)
			// Fine, clean radial limestone rings (16 rings -> delicate architectural scale).
			ringF := r * 16.0
			ringIdx := int(ringF)
			ringDist := math.Min(ringF-float64(ringIdx), 1.0-(ringF-float64(ringIdx)))

			segCount := max(12, (ringIdx+1)*6)
			angF := (ang / (2 * math.Pi)) * float64(segCount)
			segIdx := int(angF)
			segDist := math.Min(angF-float64(segIdx), 1.0-(angF-float64(segIdx)))

			tint := hash2D(segIdx, ringIdx, 96, 523)
			col := mixRGB(ivoryCool, ivoryWarm, 0.35+0.65*tint)
			col = mixRGB(col, ivoryCool, grain*0.20)

			// Smooth antialiased hairline stone joints (soft low-contrast seam).
			seamW := 1.0 - smoothstep64(0.012, 0.042, math.Min(ringDist, segDist*0.75))
			col = mixRGB(col, softSeam, seamW*0.65)

			// Refined thin champagne-gold compass circles.
			goldRing := 0.0
			for _, gr := range [3]float64{0.94, 0.64, 0.30} {
				d := math.Abs(r - gr)
				goldRing = math.Max(goldRing, 1.0-smoothstep64(0.004, 0.011, d))
			}
			col = mixRGB(col, goldInlay, goldRing*0.88)

			// Delicate pastel-azure & gold central Mondstadt star crest medallion.
			if r < 0.295 {
				starAngle := math.Mod(ang, math.Pi/4) - math.Pi/8
				starEdge := 0.25 * math.Cos(math.Pi/8) / math.Cos(starAngle)
				starFill := 1.0 - smoothstep64(starEdge*0.72, starEdge*0.76, r)
				medallion := mixRGB(azureInlay, goldInlay, clamp01(1.0-r/0.24)*0.55)
				col = mixRGB(col, medallion, starFill*0.62)
			}

			// Soft feather fade at outer circle edge so stone meets meadow grass organically.
			alpha := 1.0 - smoothstep64(0.96, 1.00, r)
			img.SetNRGBA(x, y, rgba8(col[0], col[1], col[2], alpha))
		}
	}
	return img
}

// texFrostPlaza paints a luminous pale-sapphire glacier marble arena floor.
func texFrostPlaza() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	iceLight := [3]float64{0.84, 0.92, 0.98}
	iceMid := [3]float64{0.62, 0.78, 0.92}
	runeCyan := [3]float64{0.46, 0.88, 0.98}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		v := float64(y) / float64(size)
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			u := float64(x) / float64(size)
			r := math.Hypot(nx, ny)
			n := fbm2D(u, v, 5, 3, 601)
			col := mixRGB(iceMid, iceLight, n)
			ring := math.Max(1.0-smoothstep64(0.006, 0.016, math.Abs(r-0.88)), 1.0-smoothstep64(0.006, 0.016, math.Abs(r-0.52)))
			col = mixRGB(col, runeCyan, ring*0.85)
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texAstralPlaza paints an elegant twilight-indigo & champagne-gold celestial marble floor.
func texAstralPlaza() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	marbleDark := [3]float64{0.26, 0.25, 0.44}
	marbleMid := [3]float64{0.38, 0.36, 0.58}
	gold := [3]float64{0.92, 0.80, 0.46}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		v := float64(y) / float64(size)
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			u := float64(x) / float64(size)
			r := math.Hypot(nx, ny)
			n := fbm2D(u, v, 5, 3, 701)
			col := mixRGB(marbleDark, marbleMid, n)
			ring := math.Max(1.0-smoothstep64(0.006, 0.015, math.Abs(r-0.90)), 1.0-smoothstep64(0.006, 0.015, math.Abs(r-0.56)))
			col = mixRGB(col, gold, ring*0.9)
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texStoneMasonry paints airy sunlit Mondstadt ivory-limestone masonry with subtle joints.
func texStoneMasonry() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	light := [3]float64{0.92, 0.90, 0.84}
	mid := [3]float64{0.82, 0.79, 0.74}
	mortar := [3]float64{0.68, 0.65, 0.61}
	moss := [3]float64{0.46, 0.68, 0.44}

	for y := range size {
		v := float64(y) / float64(size)
		row := int(v * 8)
		rf := v*8 - float64(row)
		for x := range size {
			u := float64(x) / float64(size)
			off := 0.0
			if row%2 == 1 {
				off = 0.5
			}
			cx := u*4 + off
			colIdx := int(math.Floor(cx))
			cf := cx - float64(colIdx)

			tint := hash2D(colIdx, row, 16, 809)
			n := fbm2D(u, v, 6, 3, 811)
			col := mixRGB(mid, light, 0.35+0.65*tint)
			col = mixRGB(col, mid, n*0.18)

			seam := 1.0 - smoothstep64(0.015, 0.055, math.Min(math.Min(rf, 1-rf), math.Min(cf, 1-cf)))
			col = mixRGB(col, mortar, seam*0.55)
			if v > 0.80 {
				col = mixRGB(col, moss, clamp01((v-0.80)/0.20)*n*0.42)
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texTimberWall paints refined Mondstadt cream-stucco cottages with slim chestnut
// beams and soft sky-lit leaded cottage windows.
func texTimberWall() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	plaster := [3]float64{0.95, 0.91, 0.84}
	plasterShade := [3]float64{0.87, 0.82, 0.74}
	chestnut := [3]float64{0.48, 0.34, 0.25}
	stoneBase := [3]float64{0.78, 0.75, 0.70}
	winGlass := [3]float64{0.62, 0.80, 0.90}
	winWarm := [3]float64{0.98, 0.88, 0.62}

	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			n := fbm2D(u, v, 6, 2, 901)
			col := mixRGB(plasterShade, plaster, n)

			if v > 0.78 {
				col = mixRGB(stoneBase, [3]float64{0.68, 0.66, 0.62}, n*0.35)
			}
			// Refined slim chestnut timber frame (NOT chunky black bars).
			inPost := u < 0.045 || u > 0.955 || math.Abs(u-0.5) < 0.022
			inRail := v < 0.045 || math.Abs(v-0.48) < 0.022 || math.Abs(v-0.78) < 0.026
			if inPost || inRail {
				col = chestnut
			}

			// Soft warm sunlit arched cottage windows.
			for _, wx := range [2]float64{0.27, 0.73} {
				dx := math.Abs(u - wx)
				if dx < 0.105 && v > 0.16 && v < 0.39 {
					if dx > 0.092 || v < 0.175 || v > 0.375 || dx < 0.008 || math.Abs(v-0.275) < 0.008 {
						col = chestnut
					} else {
						glow := clamp01((v - 0.17) / 0.21)
						col = mixRGB(winGlass, winWarm, glow*0.75)
					}
				}
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texRoofShingles paints warm sunlit pastel-terracotta Mondstadt roof tiles.
func texRoofShingles() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	tileA := [3]float64{0.80, 0.42, 0.30}
	tileB := [3]float64{0.70, 0.34, 0.25}
	seam := [3]float64{0.52, 0.24, 0.20}

	for y := range size {
		v := float64(y) / float64(size)
		row := int(v * 12)
		rf := v*12 - float64(row)
		for x := range size {
			u := float64(x) / float64(size)
			off := 0.0
			if row%2 == 1 {
				off = 0.5
			}
			cx := u*10 + off
			colIdx := int(math.Floor(cx))
			cf := cx - float64(colIdx)
			tint := hash2D(colIdx, row, 20, 977)
			col := mixRGB(tileB, tileA, 0.35+0.65*tint)
			if rf > 0.86 || cf < 0.05 {
				col = seam
			}
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texTreeBark paints warm smooth chestnut bark.
func texTreeBark() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	dark := [3]float64{0.38, 0.26, 0.19}
	light := [3]float64{0.56, 0.40, 0.29}
	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			ridge := smoothNoise2D(u*2.0, v*0.4, 10, 1009)
			col := mixRGB(dark, light, ridge)
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texFoliage paints luminous painterly Genshin leaf canopy clusters.
func texFoliage(shadowCol, midCol, hiCol [3]float64) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			cluster := fbm2D(u, v, 6, 3, 1103)
			leaf := smoothNoise2D(u, v, 20, 1117)
			h := cluster*0.65 + leaf*0.35
			col := mixRGB(shadowCol, midCol, smoothstep64(0.28, 0.56, h))
			col = mixRGB(col, hiCol, smoothstep64(0.56, 0.82, h))
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// texWater paints shimmering translucent cerulean lake & fountain water with foam edge.
func texWater() *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	deep := [3]float64{0.20, 0.62, 0.86}
	mid := [3]float64{0.34, 0.78, 0.94}
	foam := [3]float64{0.88, 0.98, 1.00}

	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		v := float64(y) / float64(size)
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			u := float64(x) / float64(size)
			r := math.Hypot(nx, ny)
			n1 := fbm2D(u, v, 5, 3, 1201)
			n2 := smoothNoise2D(u*1.5, v*1.5, 14, 1213)
			col := mixRGB(deep, mid, clamp01(n1*1.3))
			caustic := 1.0 - smoothstep64(0.015, 0.06, math.Abs(n2-0.52))
			col = mixRGB(col, foam, caustic*0.58)
			shore := smoothstep64(0.84, 0.96, r)
			col = mixRGB(col, foam, shore*0.85)
			alpha := 0.84 * (1.0 - smoothstep64(0.95, 1.0, r))
			img.SetNRGBA(x, y, rgba8(col[0], col[1], col[2], alpha))
		}
	}
	return img
}

// texTelegraphRing paints a crisp translucent WoW/Genshin boss floor rune circle
// so players see the plaza stone right through the interior hazard zone.
func texTelegraphRing(outerCol, innerCol [3]float64) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)
			if r > 1.0 {
				img.SetNRGBA(x, y, color.NRGBA{})
				continue
			}
			border := smoothstep64(0.86, 0.93, r) * (1.0 - smoothstep64(0.96, 1.0, r))
			ticks := (1.0 - smoothstep64(0.01, 0.025, math.Abs(r-0.78))) * smoothstep64(0.1, 0.5, math.Sin(ang*16))
			coreRing := 1.0 - smoothstep64(0.12, 0.16, r)
			accent := math.Max(border, math.Max(ticks*0.85, coreRing*0.7))
			col := mixRGB(innerCol, outerCol, accent)
			alpha := 0.22 + 0.68*accent
			img.SetNRGBA(x, y, rgba8(col[0], col[1], col[2], alpha))
		}
	}
	return img
}

// texSoftShadow paints a smooth feathered transparent contact shadow disc.
func texSoftShadow() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			falloff := clamp01(1.0 - r*r)
			alpha := falloff * falloff * 0.34
			img.SetNRGBA(x, y, rgba8(0.16, 0.20, 0.34, alpha))
		}
	}
	return img
}

// texPortalVeil paints an ethereal translucent Genshin Domain Gateway aurora curtain
// with swirling stardust filaments fading smoothly to transparent edges.
func texPortalVeil(tint, bright [3]float64) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		v := float64(y) / float64(size)
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			u := float64(x) / float64(size)
			r := math.Hypot(nx, ny)
			if r >= 1.0 {
				img.SetNRGBA(x, y, color.NRGBA{})
				continue
			}
			ang := math.Atan2(ny, nx)
			swirl := 0.5 + 0.5*math.Sin(ang*3.0+r*7.0)
			mist := fbm2D(u, v, 5, 3, 1409)
			edgeFade := 1.0 - smoothstep64(0.76, 1.0, r)
			rimGlow := smoothstep64(0.58, 0.82, r) * edgeFade
			col := mixRGB(tint, bright, clamp01(swirl*0.45+mist*0.35+rimGlow*0.75+(1.0-r)*0.35))
			alpha := edgeFade * (0.36 + 0.42*swirl*mist + 0.32*rimGlow)
			img.SetNRGBA(x, y, rgba8(col[0], col[1], col[2], alpha))
		}
	}
	return img
}

// texGlowOrb paints a soft radial luminous particle sprite for wind motes & magic sparks.
func texGlowOrb() *image.NRGBA {
	const size = 64
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		ny := (float64(y)/float64(size))*2 - 1
		for x := range size {
			nx := (float64(x)/float64(size))*2 - 1
			r := math.Hypot(nx, ny)
			glow := math.Pow(clamp01(1.0-r), 2.2)
			img.SetNRGBA(x, y, rgba8(1.0, 0.98, 0.90, glow))
		}
	}
	return img
}
