package main

import (
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/gpu"
)

type proceduralTextureSet struct {
	sky         *render3d.Cubemap
	skyWeathers [weatherCount]*render3d.Cubemap
	grass       image.Image
	plaza       image.Image
	frost       image.Image
	astral      image.Image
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
	lampGlow    *image.NRGBA
	rainStreak  *image.NRGBA
}

var (
	texCacheOnce sync.Once
	texCache     proceduralTextureSet
	texCacheErr  error
)

func cachedProceduralTextures() (*proceduralTextureSet, error) {
	texCacheOnce.Do(func() {
		skyImg, err := decodeEmbeddedArtImage("sky_windrise.jpg")
		if err != nil {
			texCacheErr = err
			return
		}
		texCache.sky, texCacheErr = render3d.CubemapFromEquirectangular(skyImg, 256, false)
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
		for _, floor := range []struct {
			file string
			dest *image.Image
		}{
			{"floor_plaza.jpg", &texCache.plaza},
			{"floor_frost.jpg", &texCache.frost},
			{"floor_astral.jpg", &texCache.astral},
			{"tex_stone.jpg", &texCache.masonry},
		} {
			img, err := decodeEmbeddedArtImage(floor.file)
			if err != nil {
				texCacheErr = err
				return
			}
			*floor.dest = img
		}
		texCache.bark = texTreeBark()
		texCache.leafGreen = texFoliage(
			[3]float64{0.22, 0.56, 0.42},
			[3]float64{0.38, 0.74, 0.36},
			[3]float64{0.62, 0.88, 0.38},
		)
		texCache.water = texWater()
		texCache.avoid = texTelegraphRing([3]float64{0.96, 0.26, 0.28}, [3]float64{0.86, 0.18, 0.24}, false)
		texCache.stack = texTelegraphRing([3]float64{0.98, 0.84, 0.34}, [3]float64{0.94, 0.74, 0.22}, true)
		texCache.shadow = texSoftShadow()
		texCache.portalAzure = texPortalVeil([3]float64{0.32, 0.78, 0.98}, [3]float64{0.88, 0.96, 1.00})
		texCache.portalFrost = texPortalVeil([3]float64{0.46, 0.88, 0.98}, [3]float64{0.82, 0.94, 1.00})
		texCache.portalGold = texPortalVeil([3]float64{0.96, 0.76, 0.32}, [3]float64{0.98, 0.88, 0.62})
		texCache.glowMote = texGlowOrb()
		texCache.lampGlow = texLampGlow()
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

// Bend the grain with periodic noise so bark wraps around the trunk without a seam.
func texTreeBark() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	dark := [3]float64{0.25, 0.12, 0.15}
	light := [3]float64{0.71, 0.43, 0.24}
	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			warp := smoothNoise2D(u, v, 4, 1009) - .5
			grain := math.Sin(2 * math.Pi * (u*13 + warp*.8))
			strips := smoothNoise2D(u*4+warp*.14, v, 5, 1013)
			tone := .18 + strips*.65 + grain*.12 - .22*smoothstep64(.83, 1, grain)
			col := mixRGB(dark, light, tone)
			img.SetNRGBA(x, y, rgb8(col[0], col[1], col[2]))
		}
	}
	return img
}

// Stagger the highlights along the sunlit edges of the leaf clusters.
func texFoliage(shadowCol, midCol, hiCol [3]float64) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			cluster := fbm2D(u, v, 6, 3, 1103)
			leaf := smoothNoise2D(u, v, 20, 1117)
			edge := leaf - smoothNoise2D(u+.008, v+.014, 20, 1117)
			h := .68*cluster + .32*leaf + edge*.42
			h += .08 * smoothstep64(.54, .60, h)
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
	deep := [3]float64{0.06, 0.43, 0.69}
	mid := [3]float64{0.28, 0.83, 0.82}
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
			shore := smoothstep64(0.82, 0.97, r+.06*(n1-.5))
			shore += .42 * (1 - smoothstep64(.004, .018, math.Abs(r-.75-.085*n1)))
			col = mixRGB(col, foam, shore*0.85)
			alpha := 0.84 * (1.0 - smoothstep64(0.95, 1.0, r))
			img.SetNRGBA(x, y, rgba8(col[0], col[1], col[2], alpha))
		}
	}
	return img
}

// texTelegraphRing paints a crisp translucent MMO boss floor rune circle
// so players see the plaza stone right through the interior hazard zone.
func texTelegraphRing(outerCol, innerCol [3]float64, stack bool) *image.NRGBA {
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
			// The outer circle stays at the simulation radius. The six chevrons point towards safety.
			phase := math.Remainder(ang, math.Pi/3)
			offset := .72 - r
			if stack {
				offset = -offset
			}
			chevrons := (1 - smoothstep64(.025, .048, math.Abs(offset+.13-.88*math.Abs(phase)))) * (1 - smoothstep64(.19, .24, math.Abs(phase)))
			inner := 1 - smoothstep64(.008, .024, math.Abs(r-.47))
			center := math.Max(math.Abs(nx), math.Abs(ny))
			accent := max(border, chevrons, inner*.68)
			if stack {
				accent = max(accent, 1-smoothstep64(.12, .16, math.Abs(nx)+math.Abs(ny)))
			} else if center < .18 {
				accent = max(accent, 1-smoothstep64(.035, .06, math.Abs(math.Abs(nx)-math.Abs(ny))))
			}
			col := mixRGB(innerCol, outerCol, accent)
			alpha := 0.22 + 0.68*accent
			img.SetNRGBA(x, y, rgba8(col[0], col[1], col[2], alpha))
		}
	}
	return img
}

// Combine a tight contact core with a wider cool penumbra, sampled at texel centres.
func texSoftShadow() *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		ny := (float64(y)+.5)*2/size - 1
		for x := range size {
			nx := (float64(x)+.5)*2/size - 1
			r2 := nx*nx + ny*ny
			contact := 1 - smoothstep64(0, .16, r2)
			skirt := clamp01(1 - r2)
			alpha := .20*contact + .27*skirt*skirt
			img.SetNRGBA(x, y, rgba8(0.12, 0.13, 0.30, alpha))
		}
	}
	return img
}

// texPortalVeil paints an ethereal translucent dungeon Gateway aurora curtain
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
			swirl := math.Pow(.5+.5*math.Sin(ang*5+r*12), 3)
			star := 1 - smoothstep64(.016, .032, math.Abs(r-.54-.115*math.Cos(ang*8)))
			dial := (1 - smoothstep64(.009, .019, math.Abs(r-.74))) * smoothstep64(-.8, -.5, math.Cos(ang*16))
			mist := fbm2D(u, v, 5, 3, 1409)
			edgeFade := 1.0 - smoothstep64(0.76, 1.0, r)
			rimGlow := smoothstep64(0.58, 0.82, r) * edgeFade
			col := mixRGB(tint, bright, clamp01(swirl*0.45+mist*0.35+rimGlow*0.75+(1.0-r)*0.35))
			alpha := edgeFade*(0.36+0.42*swirl*mist+0.32*rimGlow) + .58*star + .5*dial
			col = mixRGB(col, [3]float64{1, .94, .71}, .92*max(star, dial))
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
			glow := math.Pow(clamp01(1-r), 3) + .78*math.Exp(-145*math.Abs(nx*ny))*clamp01(1-r)
			img.SetNRGBA(x, y, rgba8(1.0, 0.98, 0.90, glow))
		}
	}
	return img
}

// A warm core and soft outer scatter for the additive sprites on lamps and torch bowls.
func texLampGlow() *image.NRGBA {
	const size = 96
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		v := (float64(y)+.5)*2/size - 1
		for x := range size {
			u := (float64(x)+.5)*2/size - 1
			r2 := u*u + v*v
			core := math.Exp(-68 * r2)
			halo := math.Exp(-5*r2) * clamp01(1-r2)
			img.SetNRGBA(x, y, rgba8(1, .36+.51*core, .075+.37*core, .25*halo+.74*core))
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
			head := math.Exp(-65 * (nx*nx + math.Pow(v-.83, 2)))
			alpha := vFade*hFade*(.32+.5*v) + .36*head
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

// Compute the aurora from directions on the sphere so it crosses cube seams.
func studioCubemap() (*render3d.Cubemap, error) {
	const n = 384
	cm, err := render3d.GradientSkyCubemap([3]float32{.012, .025, .10}, [3]float32{.046, .15, .23}, [3]float32{.005, .014, .064}, n)
	if err != nil {
		return nil, err
	}
	for face, img := range cm.Faces {
		for y := range n {
			for x := range n {
				dir := render3d.CubeFaceDirection(gpu.CubeFace(face), (float32(x)+.5)/n, (float32(y)+.5)/n)
				u := float64(dir.X + .45*dir.Z)
				v := float64(dir.Y) + .105 + .07*math.Sin(5*u)
				fold := v + .048*math.Sin(13*u+3*v)
				glow := .13/(1+44*v*v) + .075/(1+680*fold*fold)
				h := uint32((face*n+y)*n+x) * 2654435761
				h = (h ^ (h >> 16)) * 2246822519
				var starlight float64
				if h%691 == 0 {
					starlight = .2 + .68*float64(h>>24)/255
				}
				i := img.PixOffset(x, y)
				for k, tint := range [3]float64{.10, .87, .93} {
					light := glow*tint + starlight*[3]float64{1, .88, .7}[k]
					img.Pix[i+k] = uint8(min(255, float64(img.Pix[i+k])+255*light))
				}
			}
		}
	}
	return cm, nil
}
