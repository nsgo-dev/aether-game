package toonchar

import (
	"image"
	"image/color"
	"math"
)

// AnimeRampImage generates a 64x1 stylized Genshin anime cel-shading ramp with
// a luminous cool-periwinkle shadow tint, warm peach subsurface terminator line,
// and clean bright sunlit highlight band.
func AnimeRampImage(shadowTint [3]float32, warmBand [3]float32) *image.NRGBA {
	const w = 64
	img := image.NewNRGBA(image.Rect(0, 0, w, 1))
	for x := range w {
		u := float32(x) / float32(w-1)
		var r, g, b float32
		switch {
		case u < 0.38:
			r, g, b = shadowTint[0], shadowTint[1], shadowTint[2]
		case u < 0.50:
			t := (u - 0.38) / 0.12
			r = lerp(shadowTint[0], warmBand[0], t)
			g = lerp(shadowTint[1], warmBand[1], t)
			b = lerp(shadowTint[2], warmBand[2], t)
		case u < 0.60:
			t := (u - 0.50) / 0.10
			r = lerp(warmBand[0], 0.96, t)
			g = lerp(warmBand[1], 0.96, t)
			b = lerp(warmBand[2], 0.97, t)
		default:
			t := (u - 0.60) / 0.40
			r = lerp(0.96, 1.0, t)
			g = lerp(0.96, 1.0, t)
			b = lerp(0.97, 1.0, t)
		}
		img.SetNRGBA(x, 0, color.NRGBA{
			R: toU8(r),
			G: toU8(g),
			B: toU8(b),
			A: 255,
		})
	}
	return img
}

func lerp(a, b, t float32) float32 {
	return a + (b-a)*t
}

func toU8(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(math.Round(float64(v) * 255))
}

func blendNRGBA(a, b color.NRGBA, t float32) color.NRGBA {
	return color.NRGBA{
		R: uint8(float32(a.R)*(1-t) + float32(b.R)*t),
		G: uint8(float32(a.G)*(1-t) + float32(b.G)*t),
		B: uint8(float32(a.B)*(1-t) + float32(b.B)*t),
		A: 255,
	}
}
