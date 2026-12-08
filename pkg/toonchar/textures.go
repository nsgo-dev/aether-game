package toonchar

import (
	"image"
	"image/color"
	"math"
)

// AnimeRampImage generates a 64x1 stylized anime cel-shading ramp texture with
// a cool atmospheric shadow tint, subtle warm peach subsurface terminator line,
// and bright sunlit highlight band.
func AnimeRampImage(shadowTint [3]float32, warmBand [3]float32) *image.NRGBA {
	const w = 64
	img := image.NewNRGBA(image.Rect(0, 0, w, 1))
	for x := range w {
		u := float32(x) / float32(w-1)
		var r, g, b float32
		switch {
		case u < 0.36:
			// Deep cool shadow band.
			r, g, b = shadowTint[0], shadowTint[1], shadowTint[2]
		case u < 0.48:
			// Warm subsurface scattering terminator line (signature anime skin/fabric glow).
			t := (u - 0.36) / 0.12
			r = lerp(shadowTint[0], warmBand[0], t)
			g = lerp(shadowTint[1], warmBand[1], t)
			b = lerp(shadowTint[2], warmBand[2], t)
		case u < 0.56:
			// Crisp transition into lit zone.
			t := (u - 0.48) / 0.08
			r = lerp(warmBand[0], 0.96, t)
			g = lerp(warmBand[1], 0.96, t)
			b = lerp(warmBand[2], 0.97, t)
		default:
			// Clean bright lit plateau.
			t := (u - 0.56) / 0.44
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

// FaceSDFImage generates a 64x64 stylized anime face shadow threshold map.
// Higher grayscale values stay lit at steeper side-light angles; lower values
// enter shadow earlier (temple -> cheek -> nose bridge -> opposite cheek).
// The shader flips U horizontally when the key light is on the right side.
func FaceSDFImage() *image.NRGBA {
	const size = 64
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		v := float64(y) / float64(size-1) // 0=top forehead, 1=chin
		for x := range size {
			u := float64(x) / float64(size-1) // 0=left temple, 1=right temple

			// Smooth monotonic horizontal sweep across the face with gentle nose/cheek curvature.
			cheekCurve := 0.08 * math.Sin(v*math.Pi)
			noseBump := 0.06 * math.Exp(-math.Pow((u-0.50)/0.08, 2)) * math.Exp(-math.Pow((v-0.54)/0.14, 2))
			foreheadLift := 0.05 * math.Exp(-math.Pow((v-0.20)/0.18, 2))

			threshold := 0.10 + 0.80*(1.0-u) + cheekCurve + noseBump + foreheadLift
			if threshold < 0.04 {
				threshold = 0.04
			}
			if threshold > 0.96 {
				threshold = 0.96
			}
			g := toU8(float32(threshold))
			img.SetNRGBA(x, y, color.NRGBA{R: g, G: g, B: g, A: 255})
		}
	}
	return img
}

// AnimeFaceAlbedoImage generates a 128x128 anime face diffuse texture with
// clean cel skin, stylized large eyes (iris tinted by eyeColor), bright eye
// catchlights, gentle cheek blush, and a minimal mouth line.
func AnimeFaceAlbedoImage(eyeColor [3]uint8) *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	skin := color.NRGBA{R: 253, G: 232, B: 218, A: 255}
	lash := color.NRGBA{R: 42, G: 36, B: 58, A: 255}
	blush := color.NRGBA{R: 248, G: 178, B: 176, A: 255}
	mouth := color.NRGBA{R: 196, G: 118, B: 116, A: 255}
	eyeDark := color.NRGBA{
		R: uint8(int(eyeColor[0]) / 2),
		G: uint8(int(eyeColor[1]) / 2),
		B: uint8(int(eyeColor[2]) / 2),
		A: 255,
	}
	eyeBright := color.NRGBA{
		R: uint8(min(255, int(eyeColor[0])+55)),
		G: uint8(min(255, int(eyeColor[1])+55)),
		B: uint8(min(255, int(eyeColor[2])+55)),
		A: 255,
	}

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			c := skin

			// Soft cheek blush ellipses under both eyes.
			for _, cx := range [2]float64{0.31, 0.69} {
				dx := (u - cx) / 0.085
				dy := (v - 0.61) / 0.036
				d2 := dx*dx + dy*dy
				if d2 < 1.0 {
					w := float32((1.0 - d2) * 0.45)
					c = blendNRGBA(c, blush, w)
				}
			}

			// Stylized anime eyes (left and right).
			for _, cx := range [2]float64{0.34, 0.66} {
				// Sclera oval.
				ex := (u - cx) / 0.095
				ey := (v - 0.50) / 0.085
				if ex*ex+ey*ey <= 1.0 {
					c = color.NRGBA{R: 252, G: 252, B: 255, A: 255}
				}
				// Iris oval with vertical anime gradient.
				ix := (u - cx) / 0.068
				iy := (v - 0.505) / 0.072
				if ix*ix+iy*iy <= 1.0 {
					t := float32(math.Max(0, math.Min(1, (v-0.44)/0.13)))
					c = blendNRGBA(eyeDark, eyeBright, t)
				}
				// Pupil center.
				px := (u - cx) / 0.026
				py := (v - 0.505) / 0.030
				if px*px+py*py <= 1.0 {
					c = lash
				}
				// Upper eyelash arc.
				lx := (u - cx) / 0.105
				ly := (v - 0.425) / 0.024
				if lx*lx+ly*ly <= 1.0 && v < 0.45 {
					c = lash
				}
				// Bright specular catchlight dot.
				hx := (u - (cx - 0.026)) / 0.020
				hy := (v - 0.475) / 0.020
				if hx*hx+hy*hy <= 1.0 {
					c = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
				}
			}

			// Subtle anime mouth smile.
			mx := (u - 0.50) / 0.055
			my := (v - 0.72) / 0.012
			if mx*mx+my*my <= 1.0 {
				c = mouth
			}

			img.SetNRGBA(x, y, c)
		}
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

// AnimeOutfitAlbedoImage generates a 128x128 painterly class costume texture
// with layered fabric shading, leather belt, gold trim bands, and lapel folds.
func AnimeOutfitAlbedoImage(classIdx uint8) *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	var primary, secondary, trim, belt color.NRGBA
	switch classIdx % 3 {
	case 0: // Vanguard: Favonius-style royal cobalt & silver armor with gold trim
		primary = color.NRGBA{R: 48, G: 96, B: 176, A: 255}
		secondary = color.NRGBA{R: 222, G: 228, B: 238, A: 255}
		trim = color.NRGBA{R: 232, G: 190, B: 74, A: 255}
		belt = color.NRGBA{R: 54, G: 40, B: 46, A: 255}
	case 1: // Cleric: ivory & emerald sanctuary vestments with gold filigree
		primary = color.NRGBA{R: 234, G: 238, B: 230, A: 255}
		secondary = color.NRGBA{R: 46, G: 158, B: 112, A: 255}
		trim = color.NRGBA{R: 234, G: 196, B: 82, A: 255}
		belt = color.NRGBA{R: 62, G: 94, B: 78, A: 255}
	default: // Arcanist: starry midnight-violet & rose-magenta mage robes
		primary = color.NRGBA{R: 78, G: 48, B: 138, A: 255}
		secondary = color.NRGBA{R: 182, G: 72, B: 146, A: 255}
		trim = color.NRGBA{R: 240, G: 204, B: 96, A: 255}
		belt = color.NRGBA{R: 42, G: 28, B: 74, A: 255}
	}

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			// Vertical gradient gives rich anime cloth depth.
			c := blendNRGBA(secondary, primary, float32(math.Min(1, math.Max(0, (v-0.12)/0.65))))

			// Subtle vertical pleat shading across fabric.
			pleat := 0.5 + 0.5*math.Sin(u*math.Pi*12)
			if pleat < 0.28 {
				c = blendNRGBA(c, belt, 0.14)
			}

			// Collar gold trim near top edge.
			if v < 0.09 {
				c = trim
			}
			// Waist belt & central gold clasp.
			if v > 0.44 && v < 0.55 {
				c = belt
				if math.Abs(u-0.5) < 0.08 {
					c = trim
				}
			}
			// Lower hem embroidery border.
			if v > 0.86 && v < 0.94 {
				c = trim
			}
			// Front vertical seam stripe.
			if math.Abs(u-0.5) < 0.028 && v >= 0.09 && v <= 0.86 {
				c = blendNRGBA(c, trim, 0.72)
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// AnimeHairAlbedoImage generates a 128x128 anime hair texture with strand shading
// and a soft sunlit horizontal angel-ring highlight band.
func AnimeHairAlbedoImage(base [3]uint8) *image.NRGBA {
	const size = 128
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	root := color.NRGBA{R: uint8(int(base[0]) * 78 / 100), G: uint8(int(base[1]) * 75 / 100), B: uint8(int(base[2]) * 86 / 100), A: 255}
	mid := color.NRGBA{R: base[0], G: base[1], B: base[2], A: 255}
	tip := color.NRGBA{R: uint8(min(255, int(base[0])+26)), G: uint8(min(255, int(base[1])+24)), B: uint8(min(255, int(base[2])+32)), A: 255}
	ring := color.NRGBA{R: uint8(min(255, int(base[0])+70)), G: uint8(min(255, int(base[1])+68)), B: uint8(min(255, int(base[2])+72)), A: 255}

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			c := blendNRGBA(root, mid, float32(math.Min(1, v*1.3)))
			if v > 0.65 {
				c = blendNRGBA(c, tip, float32((v-0.65)/0.35)*0.55)
			}
			// Subtle anime hair strand streaks.
			strand := 0.5 + 0.5*math.Sin(u*math.Pi*26+math.Sin(v*4)*0.6)
			if strand > 0.72 {
				c = blendNRGBA(c, tip, 0.22)
			} else if strand < 0.22 {
				c = blendNRGBA(c, root, 0.20)
			}
			// Signature wavy anime angel-ring highlight across upper crown.
			ringV := 0.34 + 0.03*math.Sin(u*math.Pi*10)
			if math.Abs(v-ringV) < 0.045 {
				w := float32(1.0 - math.Abs(v-ringV)/0.045)
				c = blendNRGBA(c, ring, w*0.58)
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}
