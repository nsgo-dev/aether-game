package main

import (
	"image"
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// proceduralGearIconPrefix marks an itemIconFiles entry whose icon is drawn in code by proceduralGearIconSource instead of loaded from assets/art.
const proceduralGearIconPrefix = "proc-gear:"

// gearIconSpec describes one procedurally drawn equipment icon: a slot silhouette, its main material color and an accent color (gem, trim, buckle or emblem).
type gearIconSpec struct {
	shape string
	pri   uint32
	sec   uint32
}

// proceduralGearIcons are the itemization-ladder pieces without painted art: each gets its own silhouette and palette, so no two gear items share an icon.
var proceduralGearIcons = map[string]gearIconSpec{
	// Trinkets
	"gale-chime-talisman":  {shape: "talisman", pri: 0x5eead4, sec: 0xf0fdfa},
	"frostbloom-reliquary": {shape: "reliquary", pri: 0x93c5fd, sec: 0xf9a8d4},
	"riverstone-locket":    {shape: "locket", pri: 0x94a3b8, sec: 0x22d3ee},
	"rimefire-idol":        {shape: "idol", pri: 0x7dd3fc, sec: 0xf97316},
	// Head, legs, cloak
	"wayfarer-hood":     {shape: "hood", pri: 0x8b5e34, sec: 0xd6b48a},
	"wayfarer-leggings": {shape: "leggings", pri: 0x7c5a3a, sec: 0xc9a27c},
	"wayfarer-cloak":    {shape: "cloak", pri: 0x6b4f2e, sec: 0xe7c07a},
	// Shoulders, hands, waist, feet, wrists
	"spire-scout-spaulders":  {shape: "spaulders", pri: 0x2dd4bf, sec: 0xe2e8f0},
	"glacierguard-spaulders": {shape: "spaulders", pri: 0x60a5fa, sec: 0xbfdbfe},
	"spire-scout-gloves":     {shape: "gloves", pri: 0x14b8a6, sec: 0xcbd5e1},
	"glacierguard-grips":     {shape: "gloves", pri: 0x3b82f6, sec: 0xe0f2fe},
	"spire-scout-sash":       {shape: "sash", pri: 0x0d9488, sec: 0xfacc15},
	"glacierguard-cinch":     {shape: "cinch", pri: 0x475569, sec: 0x7dd3fc},
	"spire-scout-treads":     {shape: "boots", pri: 0x0f766e, sec: 0xd1fae5},
	"glacierguard-sabatons":  {shape: "boots", pri: 0x64748b, sec: 0x93c5fd},
	"spire-scout-cuffs":      {shape: "bracer", pri: 0x115e59, sec: 0x5eead4},
	"glacierguard-bindings":  {shape: "bracer", pri: 0x334155, sec: 0xbae6fd},
	// Neck and rings
	"gale-knot-choker":    {shape: "choker", pri: 0xa7f3d0, sec: 0x10b981},
	"orbit-heart-pendant": {shape: "pendant", pri: 0xc4b5fd, sec: 0xf472b6},
	"tidewatch-band":      {shape: "ring", pri: 0x38bdf8, sec: 0x0ea5e9},
	"starcore-seal":       {shape: "seal", pri: 0xfbbf24, sec: 0xa855f7},
	"copper-loop":         {shape: "ring", pri: 0xc2410c, sec: 0xfdba74},
	"frostlace-ring":      {shape: "seal", pri: 0xe2e8f0, sec: 0x67e8f9},
	// Shirts and tabards
	"linen-undershirt":       {shape: "shirt", pri: 0xe7dcc8, sec: 0xa8a29e},
	"spidersilk-undershirt":  {shape: "shirt", pri: 0xd4d4d8, sec: 0x818cf8},
	"astral-silk-undershirt": {shape: "shirt", pri: 0x6d28d9, sec: 0xfde68a},
	"militia-tabard":         {shape: "tabard", pri: 0xb91c1c, sec: 0xf5f5f4},
	"spire-warden-tabard":    {shape: "tabard", pri: 0x0e7490, sec: 0xfde047},
	"arbiter-tabard":         {shape: "tabard", pri: 0x4c1d95, sec: 0xfbbf24},
	// Healer and caster weapon and offhands
	"willow-focus-rod": {shape: "rod", pri: 0x84cc16, sec: 0xfef08a},
	"apprentice-focus": {shape: "focus", pri: 0x818cf8, sec: 0xe0e7ff},
	"tideglass-orb":    {shape: "orb", pri: 0x06b6d4, sec: 0xecfeff},
	"frostlight-tome":  {shape: "tome", pri: 0x1e3a8a, sec: 0x7dd3fc},
}

func init() {
	for id := range proceduralGearIcons {
		itemIconFiles[id] = proceduralGearIconPrefix + id
	}
}

// proceduralGearIconSource draws (once, then caches) the 64x64 icon of a proceduralGearIcons item: a shaded slot silhouette with a dark outline and accent details on a vignetted backdrop tinted by the accent color.
func proceduralGearIconSource(itemID string) core.ImageSource {
	key := proceduralGearIconPrefix + itemID
	artSourceMu.RLock()
	if src, ok := artSourceCache[key]; ok {
		artSourceMu.RUnlock()
		return src
	}
	artSourceMu.RUnlock()

	sp, ok := proceduralGearIcons[itemID]
	if !ok {
		return artImageSource("icon_weapon.jpg")
	}
	const sz = 64
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	pr, pg, pb := rgbParts(sp.pri)
	sr, sg, sb := rgbParts(sp.sec)
	for y := range sz {
		for x := range sz {
			px, py := float64(x)+0.5, float64(y)+0.5
			// Backdrop: deep slate with a soft accent-colored halo and a darker frame.
			dist := math.Hypot(px-32, py-32) / 32
			halo := math.Exp(-dist * dist * 2.2)
			r := 16 + sr*0.20*halo
			g := 18 + sg*0.20*halo
			b := 28 + sb*0.20*halo
			if edge := math.Min(math.Min(px, py), math.Min(sz-px, sz-py)); edge < 2.5 {
				r, g, b = r*0.55+sr*0.18, g*0.55+sg*0.18, b*0.55+sb*0.18
			}

			body, accent := gearShapeSDF(sp.shape, px, py)
			if cov := sdfCoverage(body + 1.6); cov > 0 {
				// Outline band, then the shaded body inside it.
				or, og, ob := pr*0.22, pg*0.22, pb*0.22
				r, g, b = mix(r, or, cov), mix(g, og, cov), mix(b, ob, cov)
			}
			if cov := sdfCoverage(body); cov > 0 {
				shade := 0.62 + 0.55*(1-py/sz)
				glint := math.Exp(-((px-22)*(px-22) + (py-18)*(py-18)) / 90)
				rim := math.Max(0, 1-math.Abs(body+2.6)/1.4) * 0.35
				br := math.Min(255, pr*shade+120*glint+pr*rim)
				bg := math.Min(255, pg*shade+120*glint+pg*rim)
				bb := math.Min(255, pb*shade+130*glint+pb*rim)
				r, g, b = mix(r, br, cov), mix(g, bg, cov), mix(b, bb, cov)
			}
			if cov := sdfCoverage(accent); cov > 0 {
				ashade := 0.85 + 0.3*(1-py/sz)
				r, g, b = mix(r, math.Min(255, sr*ashade+40), cov), mix(g, math.Min(255, sg*ashade+40), cov), mix(b, math.Min(255, sb*ashade+40), cov)
			}
			off := y*img.Stride + x*4
			img.Pix[off+0] = uint8(max(0, min(255, int(r))))
			img.Pix[off+1] = uint8(max(0, min(255, int(g))))
			img.Pix[off+2] = uint8(max(0, min(255, int(b))))
			img.Pix[off+3] = 255
		}
	}
	src := core.ImageSource{Pixels: img}
	artSourceMu.Lock()
	defer artSourceMu.Unlock()
	if existing, ok := artSourceCache[key]; ok {
		return existing
	}
	artSourceCache[key] = src
	return src
}

func rgbParts(c uint32) (float64, float64, float64) {
	return float64((c >> 16) & 0xff), float64((c >> 8) & 0xff), float64(c & 0xff)
}

func mix(a, b, t float64) float64 { return a + (b-a)*t }

// sdfCoverage turns a signed distance (negative inside, in pixels) into anti-aliased pixel coverage.
func sdfCoverage(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d)) }

func gearSDCircle(px, py, cx, cy, r float64) float64 { return math.Hypot(px-cx, py-cy) - r }

func gearSDRing(px, py, cx, cy, r, half float64) float64 {
	return math.Abs(math.Hypot(px-cx, py-cy)-r) - half
}

// gearSDBox is a box centered at (cx, cy) with half extents hw, hh and corner radius rad.
func gearSDBox(px, py, cx, cy, hw, hh, rad float64) float64 {
	qx := math.Abs(px-cx) - hw + rad
	qy := math.Abs(py-cy) - hh + rad
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	return out + math.Min(math.Max(qx, qy), 0) - rad
}

// sdCapsule is a segment from (ax, ay) to (bx, by) thickened by r.
func sdCapsule(px, py, ax, ay, bx, by, r float64) float64 {
	pax, pay := px-ax, py-ay
	bax, bay := bx-ax, by-ay
	h := math.Max(0, math.Min(1, (pax*bax+pay*bay)/(bax*bax+bay*bay)))
	return math.Hypot(pax-bax*h, pay-bay*h) - r
}

// sdDiamond is a rhombus centered at (cx, cy) with half diagonals hw and hh.
func sdDiamond(px, py, cx, cy, hw, hh float64) float64 {
	return (math.Abs(px-cx)/hw + math.Abs(py-cy)/hh - 1) * math.Min(hw, hh) * 0.7
}

// sdTrapezoid is a vertical trapezoid from y0 (half width w0) to y1 (half width w1), centered on cx.
func sdTrapezoid(px, py, cx, y0, y1, w0, w1 float64) float64 {
	t := math.Max(0, math.Min(1, (py-y0)/(y1-y0)))
	return math.Max(math.Abs(px-cx)-(w0+(w1-w0)*t), math.Max(y0-py, py-y1))
}

// gearShapeSDF returns the signed distances of a slot silhouette and of its accent details at (px, py) in the 64x64 icon.
func gearShapeSDF(shape string, px, py float64) (body, accent float64) {
	switch shape {
	case "talisman":
		body = math.Min(gearSDCircle(px, py, 32, 40, 13), sdCapsule(px, py, 32, 20, 32, 34, 7))
		body = math.Min(body, gearSDRing(px, py, 32, 13, 4, 1.4))
		accent = math.Min(gearSDCircle(px, py, 32, 40, 5), sdCapsule(px, py, 26, 50, 38, 50, 1.2))
	case "reliquary":
		body = math.Min(gearSDBox(px, py, 32, 38, 13, 14, 4), gearSDCircle(px, py, 32, 24, 9))
		accent = math.Min(gearSDBox(px, py, 32, 38, 1.8, 8, 0.8), gearSDBox(px, py, 32, 35, 6, 1.8, 0.8))
	case "locket":
		body = math.Min(gearSDCircle(px, py, 32, 38, 14), gearSDRing(px, py, 32, 18, 5, 1.5))
		accent = math.Min(gearSDRing(px, py, 32, 38, 8, 1.6), gearSDCircle(px, py, 32, 38, 3))
	case "idol":
		body = math.Min(sdCapsule(px, py, 32, 30, 32, 46, 10), gearSDCircle(px, py, 32, 18, 8))
		body = math.Min(body, gearSDBox(px, py, 32, 52, 13, 3, 1))
		accent = math.Min(gearSDCircle(px, py, 29, 18, 1.8), gearSDCircle(px, py, 35, 18, 1.8))
		accent = math.Min(accent, sdDiamond(px, py, 32, 36, 5, 7))
	case "hood":
		dome := math.Max(gearSDCircle(px, py, 32, 32, 19), py-46)
		body = math.Max(dome, -gearSDCircle(px, py, 32, 38, 9))
		accent = math.Max(gearSDRing(px, py, 32, 38, 10.5, 1.4), py-46)
	case "leggings":
		body = math.Min(gearSDBox(px, py, 25, 38, 6.5, 16, 3), gearSDBox(px, py, 39, 38, 6.5, 16, 3))
		body = math.Min(body, gearSDBox(px, py, 32, 22, 14, 4, 2))
		accent = math.Min(gearSDBox(px, py, 32, 22, 14, 1.4, 0.6), math.Min(gearSDCircle(px, py, 25, 40, 3), gearSDCircle(px, py, 39, 40, 3)))
	case "cloak":
		body = math.Min(sdTrapezoid(px, py, 32, 15, 54, 9, 21), gearSDBox(px, py, 32, 15, 13, 3, 2))
		accent = math.Min(gearSDCircle(px, py, 32, 16, 3.5), sdCapsule(px, py, 22, 52, 42, 52, 1.2))
	case "spaulders":
		left := math.Max(gearSDCircle(px, py, 20, 32, 12), py-36)
		right := math.Max(gearSDCircle(px, py, 44, 32, 12), py-36)
		body = math.Min(left, right)
		accent = math.Min(sdCapsule(px, py, 12, 30, 26, 24, 1.4), sdCapsule(px, py, 52, 30, 38, 24, 1.4))
		accent = math.Min(accent, math.Min(gearSDCircle(px, py, 20, 33, 2), gearSDCircle(px, py, 44, 33, 2)))
	case "gloves":
		body = gearSDBox(px, py, 32, 36, 10, 10, 4)
		for i := range 4 {
			fx := 24.5 + float64(i)*5
			body = math.Min(body, sdCapsule(px, py, fx, 28, fx, 16+math.Abs(float64(i)-1.5)*2.5, 2.4))
		}
		body = math.Min(body, sdCapsule(px, py, 22, 38, 15, 30, 2.8))
		body = math.Min(body, gearSDBox(px, py, 32, 50, 11, 4, 1.5))
		accent = gearSDBox(px, py, 32, 50, 11, 1.4, 0.6)
	case "sash":
		body = math.Min(gearSDBox(px, py, 32, 30, 23, 6, 3), sdCapsule(px, py, 38, 34, 44, 52, 3))
		accent = math.Max(gearSDBox(px, py, 32, 30, 6, 7.5, 1.5), -gearSDBox(px, py, 32, 30, 3, 4.5, 0.8))
	case "cinch":
		body = gearSDBox(px, py, 32, 32, 24, 7, 2)
		accent = math.Max(gearSDBox(px, py, 32, 32, 7, 9, 1.5), -gearSDBox(px, py, 32, 32, 3.5, 5.5, 0.8))
		accent = math.Min(accent, math.Min(gearSDCircle(px, py, 14, 32, 1.8), gearSDCircle(px, py, 50, 32, 1.8)))
	case "boots":
		body = math.Min(gearSDBox(px, py, 27, 30, 8, 16, 3), gearSDBox(px, py, 35, 44, 14, 6, 3))
		accent = math.Min(gearSDBox(px, py, 35, 49, 14, 1.4, 0.6), gearSDBox(px, py, 27, 17, 8, 2, 1))
	case "bracer":
		body = gearSDBox(px, py, 32, 32, 15, 11, 5)
		accent = math.Min(sdCapsule(px, py, 21, 26, 21, 38, 1.2), sdCapsule(px, py, 43, 26, 43, 38, 1.2))
		accent = math.Min(accent, sdDiamond(px, py, 32, 32, 5, 6))
	case "choker":
		body = math.Max(gearSDRing(px, py, 32, 20, 17, 2.2), 20-py)
		body = math.Min(body, sdDiamond(px, py, 32, 42, 6, 8))
		accent = math.Min(gearSDCircle(px, py, 32, 42, 2.8), math.Min(gearSDCircle(px, py, 20, 31, 2), gearSDCircle(px, py, 44, 31, 2)))
	case "pendant":
		body = math.Max(gearSDRing(px, py, 32, 16, 16, 1.4), 16-py)
		body = math.Min(body, gearSDRing(px, py, 32, 42, 9, 2.4))
		accent = math.Min(gearSDCircle(px, py, 32, 42, 4.5), sdCapsule(px, py, 32, 30, 32, 33, 1.5))
	case "ring":
		body = gearSDRing(px, py, 32, 36, 13, 3.2)
		accent = math.Min(gearSDCircle(px, py, 32, 22, 5), sdCapsule(px, py, 22, 46, 42, 46, 0.9))
	case "seal":
		body = math.Min(gearSDRing(px, py, 32, 38, 12, 3.2), gearSDBox(px, py, 32, 22, 9, 6, 2))
		accent = math.Min(sdDiamond(px, py, 32, 22, 6, 4.5), gearSDCircle(px, py, 32, 38, 2))
	case "shirt":
		body = math.Min(gearSDBox(px, py, 32, 38, 12, 15, 2), gearSDBox(px, py, 32, 26, 21, 5, 2))
		body = math.Max(body, -gearSDCircle(px, py, 32, 20, 5))
		accent = math.Min(gearSDBox(px, py, 32, 52, 12, 1.3, 0.5), gearSDRing(px, py, 32, 20, 6, 1.1))
	case "tabard":
		body = math.Min(gearSDBox(px, py, 32, 30, 12, 18, 2), sdDiamond(px, py, 32, 48, 12, 8))
		body = math.Max(body, -gearSDCircle(px, py, 32, 12, 4))
		accent = math.Min(sdDiamond(px, py, 32, 32, 7, 9), gearSDBox(px, py, 32, 16, 12, 1.3, 0.5))
	case "rod":
		body = sdCapsule(px, py, 16, 52, 42, 20, 2.6)
		body = math.Min(body, gearSDRing(px, py, 45, 16, 7, 1.6))
		accent = math.Min(gearSDCircle(px, py, 45, 16, 4.5), sdCapsule(px, py, 22, 45, 26, 40, 3.4))
	case "focus":
		body = math.Min(sdDiamond(px, py, 32, 28, 10, 18), gearSDBox(px, py, 32, 50, 11, 3.5, 1.5))
		accent = math.Min(sdDiamond(px, py, 32, 28, 4, 8), sdCapsule(px, py, 22, 50, 42, 50, 1))
	case "orb":
		body = math.Min(gearSDCircle(px, py, 32, 29, 14), gearSDBox(px, py, 32, 49, 10, 3.5, 1.5))
		body = math.Min(body, sdTrapezoid(px, py, 32, 41, 46, 4, 7))
		accent = math.Min(math.Max(gearSDRing(px, py, 32, 29, 8, 1.6), px-32), gearSDCircle(px, py, 36, 26, 3))
	case "tome":
		body = gearSDBox(px, py, 33, 33, 14, 18, 2)
		accent = math.Min(gearSDBox(px, py, 20.5, 33, 2.6, 18, 1), gearSDCircle(px, py, 34, 30, 5.5))
		accent = math.Min(accent, gearSDBox(px, py, 47, 33, 2.5, 4, 0.8))
	default:
		body = gearSDCircle(px, py, 32, 32, 16)
		accent = gearSDCircle(px, py, 32, 32, 5)
	}
	return body, accent
}
