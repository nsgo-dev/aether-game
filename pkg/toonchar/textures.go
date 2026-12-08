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

// FaceSDFImage generates a 64x64 stylized anime face shadow threshold map.
func FaceSDFImage() *image.NRGBA {
	const size = 64
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			cheekCurve := 0.08 * math.Sin(v*math.Pi)
			noseBump := 0.06 * math.Exp(-math.Pow((u-0.50)/0.08, 2)) * math.Exp(-math.Pow((v-0.54)/0.14, 2))
			foreheadLift := 0.05 * math.Exp(-math.Pow((v-0.20)/0.18, 2))
			threshold := 0.12 + 0.78*(1.0-u) + cheekCurve + noseBump + foreheadLift
			if threshold < 0.05 {
				threshold = 0.05
			}
			if threshold > 0.95 {
				threshold = 0.95
			}
			g := toU8(float32(threshold))
			img.SetNRGBA(x, y, color.NRGBA{R: g, G: g, B: g, A: 255})
		}
	}
	return img
}

// AnimeFaceAlbedoImage generates a crisp 256x256 Genshin-style anime face texture:
// luminous porcelain skin, large expressive almond eyes with swept upper lashes,
// jewel-like vertical iris gradient + lower crescent glow + twin starlight catchlights,
// AnimeFaceAlbedoImage renders a high-resolution 256x256 Genshin-inspired anime
// female face texture. Use AnimeFaceAlbedoImageForGender to render male or female faces.
func AnimeFaceAlbedoImage(eyeColor [3]uint8) *image.NRGBA {
	return AnimeFaceAlbedoImageForGender(eyeColor, GenderFemale)
}

// AnimeFaceAlbedoImageForGender renders a 256x256 anime face texture tailored to
// feminine (larger almond eyes, coral blush) or masculine (sharper brows, crisp narrow eyes) proportions.
func AnimeFaceAlbedoImageForGender(eyeColor [3]uint8, gender uint8) *image.NRGBA {
	isMale := gender%2 == GenderMale
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	skin := color.NRGBA{R: 254, G: 236, B: 224, A: 255}
	if isMale {
		skin = color.NRGBA{R: 248, G: 226, B: 210, A: 255}
	}
	lash := color.NRGBA{R: 48, G: 36, B: 58, A: 255}
	brow := color.NRGBA{R: 92, G: 76, B: 102, A: 255}
	if isMale {
		brow = color.NRGBA{R: 62, G: 52, B: 74, A: 255}
	}
	blush := color.NRGBA{R: 250, G: 176, B: 176, A: 255}
	mouth := color.NRGBA{R: 210, G: 126, B: 126, A: 255}
	if isMale {
		mouth = color.NRGBA{R: 176, G: 118, B: 112, A: 255}
	}
	nose := color.NRGBA{R: 226, G: 190, B: 178, A: 255}

	eyeDeep := color.NRGBA{
		R: uint8(int(eyeColor[0]) * 38 / 100),
		G: uint8(int(eyeColor[1]) * 38 / 100),
		B: uint8(int(eyeColor[2]) * 48 / 100),
		A: 255,
	}
	eyeMid := color.NRGBA{R: eyeColor[0], G: eyeColor[1], B: eyeColor[2], A: 255}
	eyeGlow := color.NRGBA{
		R: uint8(min(255, int(eyeColor[0])+95)),
		G: uint8(min(255, int(eyeColor[1])+95)),
		B: uint8(min(255, int(eyeColor[2])+95)),
		A: 255,
	}

	blushAlpha := 0.42
	eyeRy := 0.086
	irisRy := 0.072
	browThick := 0.008
	if isMale {
		blushAlpha = 0.08
		eyeRy = 0.064
		irisRy = 0.056
		browThick = 0.0125
	}

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			c := skin

			// Soft warm peach cheek blush under both eyes (minimal on male face).
			for _, cx := range [2]float64{0.30, 0.70} {
				dx := (u - cx) / 0.095
				dy := (v - 0.62) / 0.038
				d2 := dx*dx + dy*dy
				if d2 < 1.0 {
					w := float32(math.Pow(1.0-d2, 1.5) * blushAlpha)
					c = blendNRGBA(c, blush, w)
				}
			}

			// Eyebrows (delicate curve on female, sharper confident straight brow on male).
			for idx, cx := range [2]float64{0.34, 0.66} {
				side := float64(1)
				if idx == 0 {
					side = -1
				}
				du := u - cx
				if math.Abs(du) < 0.092 {
					archV := 0.375 + 0.014*math.Pow(du/0.088, 2) + side*du*0.04
					if isMale {
						archV = 0.398 - side*du*0.08
					}
					if math.Abs(v-archV) < browThick {
						c = blendNRGBA(c, brow, 0.88)
					}
				}
			}

			// Expressive Genshin almond eyes.
			for idx, cx := range [2]float64{0.345, 0.655} {
				side := float64(1)
				if idx == 0 {
					side = -1
				}
				ex := (u - cx) / 0.096
				ey := (v - 0.51) / eyeRy
				if ex*ex+ey*ey <= 1.0 {
					scl := color.NRGBA{R: 252, G: 252, B: 255, A: 255}
					if v < 0.475 {
						scl = color.NRGBA{R: 222, G: 228, B: 242, A: 255}
					}
					c = scl
				}
				ix := (u - cx) / 0.064
				iy := (v - 0.515) / irisRy
				ir2 := ix*ix + iy*iy
				if ir2 <= 1.0 {
					t := float32(math.Max(0, math.Min(1, (v-0.445)/0.14)))
					ic := blendNRGBA(eyeDeep, eyeMid, t)
					// Luminous anime lower iris crescent glow
					if v > 0.535 && ir2 < 0.72 {
						glowW := float32((v - 0.535) / 0.055)
						if glowW > 1 {
							glowW = 1
						}
						ic = blendNRGBA(ic, eyeGlow, glowW*0.75)
					}
					// Dark outer iris ring
					if ir2 > 0.82 {
						ic = blendNRGBA(ic, lash, 0.65)
					}
					c = ic
				}
				// Soft deep pupil
				px := (u - cx) / 0.025
				py := (v - 0.512) / 0.030
				if px*px+py*py <= 1.0 {
					c = eyeDeep
				}
				// Swept dark upper eyelash curve with winged outer corner
				du := u - cx
				if math.Abs(du) < 0.105 {
					lashV := 0.432 + 0.032*math.Pow(du/0.105, 2) - side*du*0.035
					thick := 0.015 * (1.0 - 0.35*math.Abs(du)/0.105)
					if math.Abs(v-lashV) < thick {
						c = lash
					}
				}
				// Twin crisp anime starlight catchlights
				h1x := (u - (cx - 0.028)) / 0.021
				h1y := (v - 0.476) / 0.021
				h2x := (u - (cx + 0.026)) / 0.011
				h2y := (v - 0.552) / 0.011
				if h1x*h1x+h1y*h1y <= 1.0 || h2x*h2x+h2y*h2y <= 1.0 {
					c = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
				}
			}

			// Minimal anime nose highlight/shadow dot
			nx := (u - 0.50) / 0.008
			ny := (v - 0.615) / 0.010
			if nx*nx+ny*ny <= 1.0 {
				c = nose
			}

			// Gentle curved anime smile
			du := u - 0.50
			if math.Abs(du) < 0.046 {
				smileV := 0.718 - 0.008*math.Pow(du/0.046, 2)
				if math.Abs(v-smileV) < 0.0075 {
					c = mouth
				}
			}

			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// AnimeOutfitAlbedoImage generates a clean, tailored 256x256 Genshin-style fabric
// texture with smooth vertical shading, subtle pleated silk fold variation, and
// delicate bottom-hem gold embroidery (NO repeating zebra stripes on limbs).
func AnimeOutfitAlbedoImage(classIdx uint8) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	var topCol, botCol, foldCol, goldCol color.NRGBA
	switch classIdx % 3 {
	case 0: // Vanguard: Favonius ivory-white blouse + royal cerulean knight coat & champagne gold trim
		topCol = color.NRGBA{R: 238, G: 242, B: 248, A: 255}
		botCol = color.NRGBA{R: 52, G: 108, B: 192, A: 255}
		foldCol = color.NRGBA{R: 34, G: 72, B: 142, A: 255}
		goldCol = color.NRGBA{R: 230, G: 194, B: 104, A: 255}
	case 1: // Cleric: Mondstadt ivory & soft celadon-emerald sanctuary gown with pale gold hem
		topCol = color.NRGBA{R: 246, G: 248, B: 242, A: 255}
		botCol = color.NRGBA{R: 66, G: 172, B: 132, A: 255}
		foldCol = color.NRGBA{R: 42, G: 124, B: 96, A: 255}
		goldCol = color.NRGBA{R: 234, G: 204, B: 112, A: 255}
	default: // Arcanist: Mona/Liyue twilight-amethyst & rose-plum silk mantle with starry gold hem
		topCol = color.NRGBA{R: 128, G: 84, B: 192, A: 255}
		botCol = color.NRGBA{R: 62, G: 42, B: 122, A: 255}
		foldCol = color.NRGBA{R: 40, G: 26, B: 88, A: 255}
		goldCol = color.NRGBA{R: 238, G: 206, B: 118, A: 255}
	}

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			grad := float32(math.Min(1, math.Max(0, (v-0.18)/0.62)))
			c := blendNRGBA(topCol, botCol, grad)

			// Soft anime fabric pleats along U.
			pleat := 0.5 + 0.5*math.Sin(u*math.Pi*16)
			if pleat < 0.35 {
				c = blendNRGBA(c, foldCol, float32((0.35-pleat)*0.55))
			}
			// Delicate golden embroidery trim only along the very bottom hem.
			if v > 0.90 && v < 0.955 {
				c = goldCol
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// AnimeHairAlbedoImage generates a silky 256x256 Genshin hair texture with smooth
// root-to-tip gradient, fine vertical strand highlights, and a luminous anime angel ring.
func AnimeHairAlbedoImage(base [3]uint8) *image.NRGBA {
	const size = 256
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	root := color.NRGBA{R: uint8(int(base[0]) * 82 / 100), G: uint8(int(base[1]) * 80 / 100), B: uint8(int(base[2]) * 90 / 100), A: 255}
	mid := color.NRGBA{R: base[0], G: base[1], B: base[2], A: 255}
	tip := color.NRGBA{R: uint8(min(255, int(base[0])+34)), G: uint8(min(255, int(base[1])+30)), B: uint8(min(255, int(base[2])+38)), A: 255}
	ring := color.NRGBA{R: uint8(min(255, int(base[0])+76)), G: uint8(min(255, int(base[1])+74)), B: uint8(min(255, int(base[2])+78)), A: 255}

	for y := range size {
		v := float64(y) / float64(size-1)
		for x := range size {
			u := float64(x) / float64(size-1)
			c := blendNRGBA(root, mid, float32(math.Min(1, v*1.25)))
			if v > 0.62 {
				c = blendNRGBA(c, tip, float32((v-0.62)/0.38)*0.65)
			}
			strand := 0.5 + 0.5*math.Sin(u*math.Pi*36+math.Sin(v*5)*0.5)
			if strand > 0.68 {
				c = blendNRGBA(c, tip, 0.24)
			} else if strand < 0.24 {
				c = blendNRGBA(c, root, 0.16)
			}
			// Soft undulating anime angel-ring specular halo.
			ringV := 0.34 + 0.025*math.Sin(u*math.Pi*12)
			if math.Abs(v-ringV) < 0.042 {
				w := float32(1.0 - math.Abs(v-ringV)/0.042)
				c = blendNRGBA(c, ring, w*w*0.62)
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
