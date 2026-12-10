package main

import (
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/nsgo-dev/game/pkg/render3d"
)

type proceduralTextureSet struct {
	sky         *render3d.Cubemap
	skyWeathers [weatherCount]*render3d.Cubemap
	grass       image.Image
	plaza       *image.NRGBA
	frost       *image.NRGBA
	astral      *image.NRGBA
	masonry     image.Image
	bark        *image.NRGBA
	leafGreen   *image.NRGBA
	water       *image.NRGBA
	avoid       *image.NRGBA
	stack       *image.NRGBA
	shadow      *image.NRGBA
	portalAzure *image.NRGBA
	portalFrost *image.NRGBA
	portalGold  *image.NRGBA
	glowMote    *image.NRGBA
	rainStreak  *image.NRGBA
}

var (
	texCacheOnce sync.Once
	texCache     proceduralTextureSet
	texCacheErr  error
)

func cachedProceduralTextures() (*proceduralTextureSet, error) {
	texCacheOnce.Do(func() {
		skyImg, err := decodeEmbeddedArtImage("sky_mondstadt.jpg")
		if err != nil {
			texCacheErr = err
			return
		}
		texCache.sky, texCacheErr = render3d.CubemapFromEquirectangular(skyImg, 128, false)
		if texCacheErr != nil {
			return
		}
		texCache.skyWeathers[WeatherClear] = texCache.sky
		texCache.skyWeathers[WeatherCloudy] = gradeSkyCubemap(texCache.sky, [3]float64{0.84, 0.87, 0.92}, [3]float64{0.68, 0.74, 0.82}, 0.28, 0.48)
		texCache.skyWeathers[WeatherRain] = gradeSkyCubemap(texCache.sky, [3]float64{0.58, 0.66, 0.78}, [3]float64{0.34, 0.44, 0.58}, 0.40, 0.42)
		texCache.skyWeathers[WeatherStorm] = gradeSkyCubemap(texCache.sky, [3]float64{0.34, 0.38, 0.54}, [3]float64{0.18, 0.22, 0.36}, 0.52, 0.38)
		texCache.skyWeathers[WeatherSnow] = gradeSkyCubemap(texCache.sky, [3]float64{0.92, 0.96, 1.02}, [3]float64{0.78, 0.86, 0.96}, 0.35, 0.36)
		grassImg, err := decodeEmbeddedArtImage("tex_grass.jpg")
		if err != nil {
			texCacheErr = err
			return
		}
		texCache.grass = grassImg
		texCache.plaza = texCobblePlaza()
		texCache.frost = texFrostPlaza()
		texCache.astral = texAstralPlaza()
		stoneImg, err := decodeEmbeddedArtImage("tex_stone.jpg")
		if err != nil {
			texCacheErr = err
			return
		}
		texCache.masonry = stoneImg
		texCache.bark = texTreeBark()
		texCache.leafGreen = texFoliage(
			[3]float64{0.22, 0.56, 0.42},
			[3]float64{0.38, 0.74, 0.36},
			[3]float64{0.62, 0.88, 0.38},
		)
		texCache.water = texWater()
		texCache.avoid = texTelegraphRing([3]float64{0.96, 0.26, 0.28}, [3]float64{0.86, 0.18, 0.24})
		texCache.stack = texTelegraphRing([3]float64{0.98, 0.84, 0.34}, [3]float64{0.94, 0.74, 0.22})
		texCache.shadow = texSoftShadow()
		texCache.portalAzure = texPortalVeil([3]float64{0.32, 0.78, 0.98}, [3]float64{0.88, 0.96, 1.00})
		texCache.portalFrost = texPortalVeil([3]float64{0.46, 0.88, 0.98}, [3]float64{0.82, 0.94, 1.00})
		texCache.portalGold = texPortalVeil([3]float64{0.96, 0.76, 0.32}, [3]float64{0.98, 0.88, 0.62})
		texCache.glowMote = texGlowOrb()
		texCache.rainStreak = texRainStreak()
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

// texRainStreak paints a slender tapered vertical raindrop streak sprite.
func texRainStreak() *image.NRGBA {
	const w, h = 16, 64
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		v := float64(y) / float64(h-1) // 0=top tail, 1=bottom drop head
		vFade := smoothstep64(0.0, 0.35, v) * (1.0 - smoothstep64(0.84, 1.0, v))
		for x := range w {
			nx := (float64(x)/float64(w-1))*2 - 1
			hFade := math.Pow(clamp01(1.0-math.Abs(nx)), 1.8)
			alpha := vFade * hFade * 0.78
			img.SetNRGBA(x, y, rgba8(0.82, 0.92, 1.0, alpha))
		}
	}
	return img
}

// gradeSkyCubemap derives an atmospheric weather skybox cubemap from src by
// adjusting saturation, brightness multiplier, and overcast/storm horizon tint.
func gradeSkyCubemap(src *render3d.Cubemap, mult, tint [3]float64, tintMix, sat float64) *render3d.Cubemap {
	if src == nil {
		return nil
	}
	dst := &render3d.Cubemap{SRGB: src.SRGB}
	for face := range 6 {
		in := src.Faces[face]
		if in == nil {
			continue
		}
		b := in.Bounds()
		out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				off := y*in.Stride + x*4
				r := float64(in.Pix[off+0]) / 255.0
				g := float64(in.Pix[off+1]) / 255.0
				bl := float64(in.Pix[off+2]) / 255.0
				luma := 0.299*r + 0.587*g + 0.114*bl
				r = (luma + (r-luma)*sat) * mult[0]
				g = (luma + (g-luma)*sat) * mult[1]
				bl = (luma + (bl-luma)*sat) * mult[2]
				r = r*(1-tintMix) + tint[0]*tintMix
				g = g*(1-tintMix) + tint[1]*tintMix
				bl = bl*(1-tintMix) + tint[2]*tintMix
				oOff := y*out.Stride + x*4
				out.Pix[oOff+0] = uint8(clamp01(r) * 255.0)
				out.Pix[oOff+1] = uint8(clamp01(g) * 255.0)
				out.Pix[oOff+2] = uint8(clamp01(bl) * 255.0)
				out.Pix[oOff+3] = 255
			}
		}
		dst.Faces[face] = out
	}
	return dst
}
