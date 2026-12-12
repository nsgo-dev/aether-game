package main

import (
	"hash/fnv"
	"image"
	"math"
	"strings"
	"sync"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/nsgo/core"
)

// Procedural item and skill icons, shown for items without a painted illustration and, until the world zone delivers the painted icons (art_assets.go), for every item, skill emblem and empty slot. Every icon is drawn here from committed code: a signed-distance silhouette picked from the item's equipment kind, tags and name (or the skill's kind), tinted by its element or theme, framed by rarity, and marked with a small rune derived from a hash of its id so no two catalog entries share pixels.

const genIconSize = 64

var (
	genIconMu    sync.Mutex
	genIconCache = map[string]core.ImageSource{}
	iconBundle   = sync.OnceValues(data.Load)
)

// itemIcon returns the procedural icon of item id (cached). Unknown ids still get a deterministic generic icon.
func itemIcon(id string) core.ImageSource {
	return cachedGenIcon("item:"+id, func() *image.RGBA { return renderItemIcon(id) })
}

// skillIcon returns the procedural icon of the class skill whose ability id is id (cached).
func skillIcon(id string) core.ImageSource {
	return cachedGenIcon("skill:"+id, func() *image.RGBA { return renderSkillIcon(id) })
}

// emptySlotGlyphSource is the faint silver silhouette an empty equipment slot shows (cached under key name).
func emptySlotGlyphSource(name, shape string) core.ImageSource {
	return cachedGenIcon("slot:"+name, func() *image.RGBA { return drawSlotGlyph(iconShapes[shape]) })
}

// drawSlotGlyph renders shape as a muted engraving on a dark tile, so an empty slot reads as "nothing equipped" next to the saturated item icons.
func drawSlotGlyph(shape iconShape) *image.RGBA {
	if shape == nil {
		shape = iconShapes["shard"]
	}
	img := image.NewRGBA(image.Rect(0, 0, genIconSize, genIconSize))
	const px = genIconSize / 2.0
	for y := range genIconSize {
		for x := range genIconSize {
			p := iv2{(float64(x)+0.5)/px - 1, (float64(y)+0.5)/px - 1}
			r := 16 + 8*(1-p.y)
			g := 18 + 8*(1-p.y)
			b := 26 + 10*(1-p.y)
			q := iv2{p.x / 0.82, p.y / 0.82}
			d := shape(q) * 0.82
			if cover := smooth01(0.5 - d*px); cover > 0 {
				edge := smooth01(0.5 - math.Abs(d*px+1.2))
				fill := 58 + 26*edge
				r, g, b = r*(1-cover)+fill*cover, g*(1-cover)+(fill+4)*cover, b*(1-cover)+(fill+14)*cover
			}
			off := y*img.Stride + x*4
			img.Pix[off+0] = uint8(math.Min(255, r))
			img.Pix[off+1] = uint8(math.Min(255, g))
			img.Pix[off+2] = uint8(math.Min(255, b))
			img.Pix[off+3] = 255
		}
	}
	return img
}

func cachedGenIcon(key string, render func() *image.RGBA) core.ImageSource {
	genIconMu.Lock()
	defer genIconMu.Unlock()
	if src, ok := genIconCache[key]; ok {
		return src
	}
	src := core.ImageSource{Pixels: render()}
	genIconCache[key] = src
	return src
}

// ---- geometry ----

type iv2 struct{ x, y float64 }

func (a iv2) sub(b iv2) iv2 { return iv2{a.x - b.x, a.y - b.y} }
func (a iv2) length() float64 {
	return math.Hypot(a.x, a.y)
}

func irot(p iv2, ang float64) iv2 {
	s, c := math.Sincos(ang)
	return iv2{c*p.x + s*p.y, -s*p.x + c*p.y}
}

func sdCircle(p, c iv2, r float64) float64 { return p.sub(c).length() - r }

func sdRing(p, c iv2, r, w float64) float64 { return math.Abs(p.sub(c).length()-r) - w }

// sdBox is a box centred on c with half extents hx, hy, rotated by rot radians and rounded by rr.
func sdBox(p, c iv2, hx, hy, rot, rr float64) float64 {
	q := irot(p.sub(c), rot)
	dx, dy := math.Abs(q.x)-hx+rr, math.Abs(q.y)-hy+rr
	out := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
	return out + math.Min(math.Max(dx, dy), 0) - rr
}

// sdSeg is a capsule of radius r around the segment a-b.
func sdSeg(p, a, b iv2, r float64) float64 {
	pa, ba := p.sub(a), b.sub(a)
	h := math.Max(0, math.Min(1, (pa.x*ba.x+pa.y*ba.y)/(ba.x*ba.x+ba.y*ba.y)))
	return iv2{pa.x - ba.x*h, pa.y - ba.y*h}.length() - r
}

func unionSD(ds ...float64) float64 {
	m := ds[0]
	for _, d := range ds[1:] {
		m = math.Min(m, d)
	}
	return m
}

func cutSD(a, b float64) float64 { return math.Max(a, -b) }

type iconShape func(p iv2) float64

// iconShapes are the silhouettes in a unit square [-1, 1]² with y pointing down.
var iconShapes = map[string]iconShape{
	"sword": func(p iv2) float64 {
		return unionSD(sdSeg(p, iv2{-0.42, 0.42}, iv2{0.52, -0.52}, 0.1), sdSeg(p, iv2{-0.5, 0.2}, iv2{-0.2, 0.5}, 0.07), sdCircle(p, iv2{-0.62, 0.62}, 0.1))
	},
	"greatsword": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0.08, -0.1}, 0.62, 0.14, math.Pi/4, 0.04), sdSeg(p, iv2{-0.62, 0.22}, iv2{-0.22, 0.62}, 0.08), sdCircle(p, iv2{-0.66, 0.66}, 0.11))
	},
	"staff": func(p iv2) float64 {
		return unionSD(sdSeg(p, iv2{-0.6, 0.66}, iv2{0.3, -0.3}, 0.06), sdCircle(p, iv2{0.42, -0.42}, 0.2), sdRing(p, iv2{0.42, -0.42}, 0.3, 0.035))
	},
	"axe": func(p iv2) float64 {
		head := cutSD(sdCircle(p, iv2{0.2, -0.3}, 0.42), sdCircle(p, iv2{-0.18, -0.02}, 0.36))
		return unionSD(sdSeg(p, iv2{-0.55, 0.62}, iv2{0.3, -0.45}, 0.07), head)
	},
	"bow": func(p iv2) float64 {
		arc := cutSD(sdRing(p, iv2{-0.25, 0}, 0.62, 0.07), sdBox(p, iv2{-0.65, 0}, 0.4, 1, 0, 0))
		return unionSD(arc, sdSeg(p, iv2{0.04, -0.55}, iv2{0.04, 0.55}, 0.025), sdSeg(p, iv2{-0.5, 0}, iv2{0.65, 0}, 0.04))
	},
	"crossbow": func(p iv2) float64 {
		arc := cutSD(sdRing(p, iv2{0, 0.25}, 0.62, 0.07), sdBox(p, iv2{0, 0.65}, 1, 0.4, 0, 0))
		return unionSD(arc, sdBox(p, iv2{0, 0.1}, 0.09, 0.6, 0, 0.04), sdSeg(p, iv2{-0.55, -0.08}, iv2{0.55, -0.08}, 0.03))
	},
	"wand": func(p iv2) float64 {
		star := unionSD(sdBox(p, iv2{0.36, -0.36}, 0.24, 0.06, 0, 0.03), sdBox(p, iv2{0.36, -0.36}, 0.06, 0.24, 0, 0.03), sdBox(p, iv2{0.36, -0.36}, 0.17, 0.05, math.Pi/4, 0.03), sdBox(p, iv2{0.36, -0.36}, 0.05, 0.17, math.Pi/4, 0.03))
		return unionSD(sdSeg(p, iv2{-0.55, 0.55}, iv2{0.22, -0.22}, 0.055), star)
	},
	"armor": func(p iv2) float64 {
		torso := unionSD(sdBox(p, iv2{0, 0.12}, 0.4, 0.52, 0, 0.12), sdSeg(p, iv2{-0.55, -0.3}, iv2{0.55, -0.3}, 0.17))
		return cutSD(torso, sdCircle(p, iv2{0, -0.5}, 0.2))
	},
	"robe": func(p iv2) float64 {
		body := unionSD(sdBox(p, iv2{0, -0.1}, 0.3, 0.42, 0, 0.1), sdBox(p, iv2{0, 0.42}, 0.56, 0.24, 0, 0.12), sdSeg(p, iv2{-0.48, -0.36}, iv2{0.48, -0.36}, 0.13))
		return cutSD(body, sdCircle(p, iv2{0, -0.58}, 0.17))
	},
	"tabard": func(p iv2) float64 {
		return cutSD(unionSD(sdBox(p, iv2{0, 0.06}, 0.36, 0.66, 0, 0.06), sdSeg(p, iv2{-0.5, -0.5}, iv2{0.5, -0.5}, 0.11)), sdRing(p, iv2{0, 0.05}, 0.17, 0.035))
	},
	"cloak": func(p iv2) float64 {
		cape := unionSD(sdBox(p, iv2{0, -0.05}, 0.42, 0.45, 0, 0.1), sdCircle(p, iv2{0, 0.3}, 0.48))
		return cutSD(unionSD(cape, sdSeg(p, iv2{-0.4, -0.55}, iv2{0.4, -0.55}, 0.09)), sdBox(p, iv2{0, 0.75}, 0.12, 0.25, math.Pi/4, 0))
	},
	"wings": func(p iv2) float64 {
		l := cutSD(sdCircle(p, iv2{-0.32, -0.05}, 0.48), sdCircle(p, iv2{-0.55, 0.38}, 0.42))
		r := cutSD(sdCircle(p, iv2{0.32, -0.05}, 0.48), sdCircle(p, iv2{0.55, 0.38}, 0.42))
		return unionSD(l, r, sdCircle(p, iv2{0, 0.05}, 0.12))
	},
	"helm": func(p iv2) float64 {
		dome := unionSD(sdCircle(p, iv2{0, 0}, 0.52), sdBox(p, iv2{0, 0.3}, 0.52, 0.3, 0, 0.06))
		return cutSD(dome, sdBox(p, iv2{0, 0.12}, 0.34, 0.06, 0, 0.03))
	},
	"crown": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0.3}, 0.6, 0.16, 0, 0.05), sdBox(p, iv2{-0.42, 0.02}, 0.11, 0.24, -0.25, 0.04), sdBox(p, iv2{0, -0.08}, 0.12, 0.3, 0, 0.04), sdBox(p, iv2{0.42, 0.02}, 0.11, 0.24, 0.25, 0.04), sdCircle(p, iv2{0, -0.42}, 0.1))
	},
	"ribbon": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{-0.32, -0.08}, 0.3, 0.2, 0.35, 0.1), sdBox(p, iv2{0.32, -0.08}, 0.3, 0.2, -0.35, 0.1), sdCircle(p, iv2{0, -0.05}, 0.14), sdSeg(p, iv2{-0.08, 0.05}, iv2{-0.25, 0.6}, 0.07), sdSeg(p, iv2{0.08, 0.05}, iv2{0.25, 0.6}, 0.07))
	},
	"ears": func(p iv2) float64 {
		band := cutSD(sdRing(p, iv2{0, 0.45}, 0.62, 0.07), sdBox(p, iv2{0, 0.9}, 1, 0.42, 0, 0))
		return unionSD(band, sdBox(p, iv2{-0.36, -0.28}, 0.15, 0.24, -0.4, 0.05), sdBox(p, iv2{0.36, -0.28}, 0.15, 0.24, 0.4, 0.05))
	},
	"pendant": func(p iv2) float64 {
		chain := cutSD(sdRing(p, iv2{0, -0.2}, 0.46, 0.04), sdBox(p, iv2{0, 0.3}, 0.2, 0.3, 0, 0))
		return unionSD(chain, sdBox(p, iv2{0, 0.36}, 0.2, 0.2, math.Pi/4, 0.05))
	},
	"pauldron": func(p iv2) float64 {
		return unionSD(cutSD(sdCircle(p, iv2{-0.32, 0.12}, 0.34), sdBox(p, iv2{-0.32, 0.55}, 0.5, 0.2, 0, 0)), cutSD(sdCircle(p, iv2{0.32, 0.12}, 0.34), sdBox(p, iv2{0.32, 0.55}, 0.5, 0.2, 0, 0)), sdBox(p, iv2{0, -0.1}, 0.2, 0.1, 0, 0.04))
	},
	"bracer": func(p iv2) float64 {
		return cutSD(sdBox(p, iv2{0, 0}, 0.3, 0.55, 0.2, 0.12), sdBox(p, iv2{0, 0}, 0.34, 0.04, 0.2, 0))
	},
	"glove": func(p iv2) float64 {
		palm := sdBox(p, iv2{0, 0.25}, 0.32, 0.36, 0, 0.12)
		return unionSD(palm, sdSeg(p, iv2{-0.24, 0}, iv2{-0.26, -0.5}, 0.08), sdSeg(p, iv2{-0.08, 0}, iv2{-0.08, -0.6}, 0.08), sdSeg(p, iv2{0.08, 0}, iv2{0.1, -0.56}, 0.08), sdSeg(p, iv2{0.24, 0}, iv2{0.28, -0.42}, 0.08), sdSeg(p, iv2{0.3, 0.32}, iv2{0.55, 0.02}, 0.09))
	},
	"belt": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0}, 0.72, 0.15, 0, 0.06), sdRing(p, iv2{0, 0}, 0.24, 0.06))
	},
	"legs": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, -0.45}, 0.42, 0.14, 0, 0.06), sdSeg(p, iv2{-0.22, -0.32}, iv2{-0.26, 0.62}, 0.16), sdSeg(p, iv2{0.22, -0.32}, iv2{0.26, 0.62}, 0.16))
	},
	"boot": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{-0.12, -0.12}, 0.26, 0.46, 0, 0.1), sdBox(p, iv2{0.12, 0.42}, 0.5, 0.16, 0, 0.1))
	},
	"ring": func(p iv2) float64 {
		return unionSD(sdRing(p, iv2{0, 0.15}, 0.4, 0.09), sdBox(p, iv2{0, -0.35}, 0.18, 0.18, math.Pi/4, 0.04))
	},
	"charm": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0.12}, 0.36, 0.36, math.Pi/4, 0.08), sdRing(p, iv2{0, -0.52}, 0.12, 0.035))
	},
	"chalice": func(p iv2) float64 {
		cup := cutSD(sdCircle(p, iv2{0, -0.3}, 0.46), sdBox(p, iv2{0, -0.65}, 0.6, 0.35, 0, 0))
		return unionSD(cup, sdBox(p, iv2{0, 0.25}, 0.06, 0.3, 0, 0.02), sdBox(p, iv2{0, 0.58}, 0.32, 0.07, 0, 0.04))
	},
	"shield": func(p iv2) float64 {
		return cutSD(unionSD(sdBox(p, iv2{0, -0.2}, 0.5, 0.36, 0, 0.1), sdCircle(p, iv2{0, 0.12}, 0.5)), sdBox(p, iv2{0, 0.9}, 0.06, 0.32, math.Pi/4, 0))
	},
	"tower": func(p iv2) float64 {
		return cutSD(sdBox(p, iv2{0, 0}, 0.46, 0.68, 0, 0.18), sdBox(p, iv2{0, 0}, 0.04, 0.5, 0, 0))
	},
	"book": func(p iv2) float64 {
		return cutSD(sdBox(p, iv2{0.05, 0}, 0.48, 0.62, 0, 0.06), sdBox(p, iv2{-0.3, 0}, 0.03, 0.62, 0, 0))
	},
	"potion": func(p iv2) float64 {
		return unionSD(sdCircle(p, iv2{0, 0.2}, 0.45), sdBox(p, iv2{0, -0.4}, 0.14, 0.24, 0, 0.04), sdBox(p, iv2{0, -0.66}, 0.2, 0.06, 0, 0.03))
	},
	"flask": func(p iv2) float64 {
		body := unionSD(sdBox(p, iv2{0, 0.36}, 0.48, 0.26, 0, 0.12), sdBox(p, iv2{0, -0.25}, 0.12, 0.4, 0, 0.03))
		return unionSD(body, sdBox(p, iv2{0, 0.12}, 0.3, 0.22, 0, 0.06))
	},
	"dish": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0.36}, 0.7, 0.1, 0, 0.08), cutSD(sdCircle(p, iv2{0, 0.25}, 0.52), sdBox(p, iv2{0, 0.75}, 1, 0.45, 0, 0)), sdCircle(p, iv2{0, -0.32}, 0.08))
	},
	"skewer": func(p iv2) float64 {
		return unionSD(sdSeg(p, iv2{-0.62, 0.62}, iv2{0.62, -0.62}, 0.035), sdCircle(p, iv2{-0.28, 0.28}, 0.17), sdCircle(p, iv2{0, 0}, 0.18), sdCircle(p, iv2{0.28, -0.28}, 0.16))
	},
	"scroll": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0}, 0.42, 0.5, 0, 0.04), sdSeg(p, iv2{-0.55, -0.52}, iv2{0.55, -0.52}, 0.1), sdSeg(p, iv2{-0.55, 0.52}, iv2{0.55, 0.52}, 0.1))
	},
	"bomb": func(p iv2) float64 {
		return unionSD(sdCircle(p, iv2{-0.05, 0.15}, 0.48), sdBox(p, iv2{0.22, -0.36}, 0.1, 0.12, 0.5, 0.03), sdSeg(p, iv2{0.3, -0.48}, iv2{0.5, -0.66}, 0.04))
	},
	"rocket": func(p iv2) float64 {
		boot := unionSD(sdBox(p, iv2{-0.1, -0.2}, 0.24, 0.4, 0, 0.1), sdBox(p, iv2{0.12, 0.28}, 0.46, 0.14, 0, 0.1))
		return unionSD(boot, sdCircle(p, iv2{-0.32, 0.6}, 0.12), sdCircle(p, iv2{0.04, 0.66}, 0.1))
	},
	"hearth": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0}, 0.3, 0.52, 0, 0.3), sdRing(p, iv2{0, 0}, 0.62, 0.04))
	},
	"gem": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, -0.28}, 0.5, 0.14, 0, 0.04), cutSD(sdBox(p, iv2{0, 0.08}, 0.48, 0.48, math.Pi/4, 0.02), sdBox(p, iv2{0, -0.6}, 1, 0.38, 0, 0)))
	},
	"shard": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0}, 0.2, 0.6, 0.35, 0.04), sdBox(p, iv2{-0.32, 0.28}, 0.1, 0.3, -0.4, 0.03), sdBox(p, iv2{0.34, 0.3}, 0.09, 0.26, 0.6, 0.03))
	},
	"ore": func(p iv2) float64 {
		return unionSD(sdCircle(p, iv2{-0.22, 0.18}, 0.36), sdCircle(p, iv2{0.26, 0.12}, 0.32), sdCircle(p, iv2{0.02, -0.25}, 0.3))
	},
	"herb": func(p iv2) float64 {
		return unionSD(sdSeg(p, iv2{0, 0.7}, iv2{0, -0.1}, 0.04), sdBox(p, iv2{-0.25, -0.15}, 0.26, 0.12, -0.6, 0.11), sdBox(p, iv2{0.25, -0.05}, 0.26, 0.12, 0.6, 0.11), sdBox(p, iv2{0, -0.5}, 0.12, 0.24, 0, 0.11))
	},
	"fish": func(p iv2) float64 {
		body := sdBox(p, iv2{-0.08, 0}, 0.48, 0.24, 0, 0.23)
		return cutSD(unionSD(body, sdBox(p, iv2{0.52, 0}, 0.2, 0.2, math.Pi/4, 0.02)), sdCircle(p, iv2{-0.36, -0.06}, 0.05))
	},
	"meat": func(p iv2) float64 {
		return unionSD(sdCircle(p, iv2{-0.12, -0.1}, 0.44), sdSeg(p, iv2{0.15, 0.2}, iv2{0.55, 0.55}, 0.07), sdCircle(p, iv2{0.6, 0.48}, 0.09), sdCircle(p, iv2{0.48, 0.62}, 0.09))
	},
	"cog": func(p iv2) float64 {
		d := sdRing(p, iv2{0, 0}, 0.38, 0.12)
		for i := range 8 {
			ang := float64(i) * math.Pi / 4
			s, c := math.Sincos(ang)
			d = math.Min(d, sdBox(p, iv2{0.55 * c, 0.55 * s}, 0.1, 0.08, -ang, 0.02))
		}
		return d
	},
	"essence": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0}, 0.62, 0.08, 0, 0.06), sdBox(p, iv2{0, 0}, 0.08, 0.62, 0, 0.06), sdBox(p, iv2{0, 0}, 0.36, 0.07, math.Pi/4, 0.05), sdBox(p, iv2{0, 0}, 0.07, 0.36, math.Pi/4, 0.05), sdCircle(p, iv2{0, 0}, 0.2))
	},
	"whetstone": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0.15}, 0.58, 0.2, -0.25, 0.08), sdBox(p, iv2{0.25, -0.38}, 0.14, 0.14, math.Pi/4, 0.02))
	},
	// Skill silhouettes.
	"slash": func(p iv2) float64 {
		return cutSD(sdCircle(p, iv2{0, 0}, 0.66), sdCircle(p, iv2{0.22, -0.18}, 0.6))
	},
	"roar": func(p iv2) float64 {
		arcs := unionSD(sdRing(p, iv2{-0.5, 0}, 0.4, 0.06), sdRing(p, iv2{-0.5, 0}, 0.72, 0.06), sdRing(p, iv2{-0.5, 0}, 1.04, 0.06))
		return unionSD(cutSD(arcs, sdBox(p, iv2{-1, 0}, 0.55, 1, 0, 0)), sdCircle(p, iv2{-0.5, 0}, 0.18))
	},
	"ward": func(p iv2) float64 {
		return unionSD(sdRing(p, iv2{0, 0.02}, 0.58, 0.07), cutSD(unionSD(sdBox(p, iv2{0, -0.12}, 0.32, 0.24, 0, 0.06), sdCircle(p, iv2{0, 0.1}, 0.32)), sdBox(p, iv2{0, 0.6}, 0.05, 0.2, math.Pi/4, 0)))
	},
	"bolt": func(p iv2) float64 {
		return unionSD(sdSeg(p, iv2{0.2, -0.7}, iv2{-0.22, 0.02}, 0.09), sdSeg(p, iv2{-0.22, 0.02}, iv2{0.22, -0.04}, 0.09), sdSeg(p, iv2{0.22, -0.04}, iv2{-0.18, 0.72}, 0.09))
	},
	"cross": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0}, 0.2, 0.6, 0, 0.06), sdBox(p, iv2{0, 0}, 0.6, 0.2, 0, 0.06))
	},
	"cleanse": func(p iv2) float64 {
		return unionSD(sdRing(p, iv2{0, 0}, 0.52, 0.08), sdBox(p, iv2{0, 0}, 0.62, 0.07, -math.Pi/4, 0.04), sdCircle(p, iv2{0, 0}, 0.16))
	},
	"rally": func(p iv2) float64 {
		return unionSD(sdCircle(p, iv2{0, -0.32}, 0.22), sdCircle(p, iv2{-0.42, 0.3}, 0.2), sdCircle(p, iv2{0.42, 0.3}, 0.2), sdRing(p, iv2{0, 0.05}, 0.5, 0.04))
	},
	"burst": func(p iv2) float64 {
		d := sdCircle(p, iv2{0, 0}, 0.28)
		for i := range 8 {
			ang := float64(i) * math.Pi / 4
			s, c := math.Sincos(ang)
			d = math.Min(d, sdSeg(p, iv2{0.36 * c, 0.36 * s}, iv2{0.7 * c, 0.7 * s}, 0.06))
		}
		return d
	},
	"nova": func(p iv2) float64 {
		return unionSD(sdBox(p, iv2{0, 0}, 0.74, 0.1, 0, 0.08), sdBox(p, iv2{0, 0}, 0.1, 0.74, 0, 0.08), sdBox(p, iv2{0, 0}, 0.46, 0.08, math.Pi/4, 0.07), sdBox(p, iv2{0, 0}, 0.08, 0.46, math.Pi/4, 0.07), sdRing(p, iv2{0, 0}, 0.36, 0.05))
	},
}

// itemIconShapeName picks an item's silhouette: by name keyword first (bows, staves, shields, books, dresses...), then by equipment kind, then by consumable or material tag.
func itemIconShapeName(def itemIconDef) string {
	id := def.id
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(id, w) {
				return true
			}
		}
		return false
	}
	tag := func(t string) bool {
		for _, x := range def.tags {
			if x == t {
				return true
			}
		}
		return false
	}
	switch def.equip {
	case "weapon":
		switch {
		case has("crossbow"):
			return "crossbow"
		case has("bow"):
			return "bow"
		case has("staff"):
			return "staff"
		case has("wand"):
			return "wand"
		case has("axe"):
			return "axe"
		case has("greatsword"):
			return "greatsword"
		}
		return "sword"
	case "armor":
		if has("robe", "kimono", "dress", "gown", "uniform") {
			return "robe"
		}
		return "armor"
	case "shirt":
		return "robe"
	case "tabard":
		return "tabard"
	case "cloak":
		if has("wings") {
			return "wings"
		}
		return "cloak"
	case "head":
		switch {
		case has("crown", "diadem"):
			return "crown"
		case has("bow"):
			return "ribbon"
		case has("ear"):
			return "ears"
		}
		return "helm"
	case "neck":
		return "pendant"
	case "shoulder":
		return "pauldron"
	case "wrist":
		return "bracer"
	case "hands":
		return "glove"
	case "waist":
		return "belt"
	case "legs":
		return "legs"
	case "feet":
		return "boot"
	case "ring1", "ring2":
		return "ring"
	case "trinket", "trinket2":
		switch {
		case has("chalice"):
			return "chalice"
		case has("crown"):
			return "crown"
		}
		return "charm"
	case "offhand":
		switch {
		case has("grimoire", "codex"):
			return "book"
		case has("tower"):
			return "tower"
		}
		return "shield"
	}
	switch {
	case tag("gem"):
		return "gem"
	case tag("potion"):
		return "potion"
	case has("flask"):
		return "flask"
	case has("skewer"):
		return "skewer"
	case tag("food"):
		return "dish"
	case tag("scroll"):
		return "scroll"
	case has("bomb"):
		return "bomb"
	case has("rocket"):
		return "rocket"
	case has("hearth"):
		return "hearth"
	case has("whetstone"):
		return "whetstone"
	case tag("ore"):
		return "ore"
	case tag("herb"):
		return "herb"
	case tag("fish"):
		return "fish"
	case tag("food-mat"):
		return "meat"
	case has("gear"):
		return "cog"
	case has("essence"):
		return "essence"
	}
	return "shard"
}

type itemIconDef struct {
	id, equip string
	tags      []string
}

func lookupItemIconDef(id string) itemIconDef {
	out := itemIconDef{id: id}
	if b, err := iconBundle(); err == nil && b.Items != nil {
		if def, ok := b.Items.Item(id); ok {
			out.equip, out.tags = def.Equip, def.Tags
		}
	}
	return out
}

func iconHash(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

// iconThemeHue maps theme words in an id or its tags to a base hue in degrees, or -1 when none applies.
func iconThemeHue(id string, tags []string) float64 {
	text := id + " " + strings.Join(tags, " ")
	for _, th := range []struct {
		words []string
		hue   float64
	}{
		{[]string{"frost", "glaci", "ice", "azure", "sapphire", "mana"}, 200},
		{[]string{"astral", "arcane", "amethyst", "void", "grimoire", "lunar"}, 270},
		{[]string{"sakura", "rose", "ribbon", "cat-ear"}, 335},
		{[]string{"wind", "zephyr", "emerald", "herb", "sunleaf"}, 145},
		{[]string{"sun", "phoenix", "ember", "crimson", "ruby", "health", "fury", "meat", "bomb"}, 8},
		{[]string{"starlight", "star", "dawn", "radiant", "celestial", "topaz", "gold", "sovereign"}, 45},
		{[]string{"iron", "mithril", "obsidian", "knight", "sanctum", "whetstone"}, 215},
	} {
		for _, w := range th.words {
			if strings.Contains(text, w) {
				return th.hue
			}
		}
	}
	return -1
}

func iconRarityFrame(tags []string) uint32 {
	frame := uint32(0x9ca3af)
	for _, t := range tags {
		switch t {
		case "uncommon":
			frame = 0x22c55e
		case "rare":
			frame = 0x3b82f6
		case "epic":
			frame = 0xa855f7
		case "legendary":
			frame = 0xf59e0b
		}
	}
	return frame
}

func renderItemIcon(id string) *image.RGBA {
	def := lookupItemIconDef(id)
	seed := iconHash("item:" + id)
	hue := iconThemeHue(id, def.tags)
	if hue < 0 {
		hue = float64(seed % 360)
	}
	hue += float64(int(seed>>9%41) - 20)
	return drawGenIcon(iconShapes[itemIconShapeName(def)], hue, iconRarityFrame(def.tags), seed)
}

type skillIconDef struct {
	id, element string
	kind        data.SkillKind
	classIdx    int
}

func lookupSkillIconDef(id string) skillIconDef {
	out := skillIconDef{id: id, classIdx: -1}
	if b, err := iconBundle(); err == nil {
		for ci, cls := range b.Classes.Classes {
			for _, sk := range cls.Skills {
				if sk.ID == id {
					out.element, out.kind, out.classIdx = sk.Element, sk.Kind, ci
					return out
				}
			}
		}
	}
	return out
}

func skillIconShapeName(kind data.SkillKind) string {
	switch kind {
	case data.SkillTaunt:
		return "roar"
	case data.SkillSelfBuff:
		return "ward"
	case data.SkillInterrupt:
		return "bolt"
	case data.SkillHealAlly:
		return "cross"
	case data.SkillDispel:
		return "cleanse"
	case data.SkillPartyBuff:
		return "rally"
	case data.SkillAoE:
		return "burst"
	case data.SkillBurst:
		return "nova"
	}
	return "slash"
}

func renderSkillIcon(id string) *image.RGBA {
	def := lookupSkillIconDef(id)
	seed := iconHash("skill:" + id)
	hue := map[string]float64{"ember": 18, "frost": 192, "storm": 278, "gale": 152}[def.element]
	if def.element == "" {
		hue = float64(seed % 360)
	}
	hue += float64(int(seed>>9%31) - 15)
	frame := []uint32{0x60a5fa, 0xfbbf24, 0xc084fc}[max(def.classIdx, 0)%3]
	if def.kind == data.SkillBurst {
		frame = 0xf59e0b
	}
	return drawGenIcon(iconShapes[skillIconShapeName(def.kind)], hue, frame, seed)
}

func hsvRGB(h, s, v float64) (r, g, b float64) {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 60
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h, 2)-1))
	switch int(h) {
	case 0:
		r, g, b = c, x, 0
	case 1:
		r, g, b = x, c, 0
	case 2:
		r, g, b = 0, c, x
	case 3:
		r, g, b = 0, x, c
	case 4:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	m := v - c
	return (r + m) * 255, (g + m) * 255, (b + m) * 255
}

func smooth01(x float64) float64 { return math.Max(0, math.Min(1, x)) }

// drawGenIcon renders shape on a framed backdrop: hue tints the silhouette, frame colours the rarity border, and seed varies the tilt, the glow position and the rune in the lower-right corner.
func drawGenIcon(shape iconShape, hue float64, frame uint32, seed uint64) *image.RGBA {
	if shape == nil {
		shape = iconShapes["shard"]
	}
	img := image.NewRGBA(image.Rect(0, 0, genIconSize, genIconSize))
	tilt := (float64(seed>>17%21) - 10) * 0.012
	scale := 0.9 + float64(seed>>23%9)*0.012
	glowX := (float64(seed>>29%11) - 5) * 0.06
	pr, pg, pb := hsvRGB(hue, 0.62, 0.92)
	sr, sg, sb := hsvRGB(hue+28, 0.5, 0.35)
	fr, fg, fb := float64(frame>>16&0xff), float64(frame>>8&0xff), float64(frame&0xff)
	mark := seed >> 33 & 0x1ff
	if mark&(mark-1) == 0 { // keep at least two lit cells so the mark always shows
		mark |= 0x111
	}
	const px = genIconSize / 2.0
	for y := range genIconSize {
		for x := range genIconSize {
			p := iv2{(float64(x)+0.5)/px - 1, (float64(y)+0.5)/px - 1}
			// Rounded tile: transparent outside, rarity border band, dark gradient inside.
			tile := sdBox(p, iv2{0, 0}, 0.97, 0.97, 0, 0.2)
			alpha := smooth01(0.5 - tile*px)
			r := 14 + 10*(1-p.y)
			g := 18 + 8*(1-p.y)
			b := 30 + 12*(1-p.y)
			glow := math.Exp(-((p.x-glowX)*(p.x-glowX) + (p.y+0.1)*(p.y+0.1)) * 1.8)
			r, g, b = r+sr*glow*0.9, g+sg*glow*0.9, b+sb*glow*0.9

			q := irot(p, tilt)
			q = iv2{q.x / scale, q.y / scale}
			d := shape(q) * scale
			cover := smooth01(0.5 - d*px)
			if cover > 0 {
				light := 0.78 + 0.32*(-q.x-q.y)*0.5
				inner := smooth01(-d*px - 1.2)
				spec := math.Exp(-((q.x+0.3)*(q.x+0.3)+(q.y+0.32)*(q.y+0.32))*9) * 0.35
				cr := (pr*light+255*spec)*inner + pr*0.32*(1-inner)
				cg := (pg*light+255*spec)*inner + pg*0.32*(1-inner)
				cb := (pb*light+255*spec)*inner + pb*0.32*(1-inner)
				r, g, b = r*(1-cover)+cr*cover, g*(1-cover)+cg*cover, b*(1-cover)+cb*cover
			}

			// Maker's rune: a 3x3 grid of cells lit by the seed.
			cx, cy := int((p.x-0.5)/0.1), int((p.y-0.5)/0.1)
			if p.x >= 0.5 && p.y >= 0.5 && cx < 3 && cy < 3 && mark&(1<<(cy*3+cx)) != 0 {
				lx, ly := math.Mod(p.x-0.5, 0.1), math.Mod(p.y-0.5, 0.1)
				if lx > 0.02 && lx < 0.08 && ly > 0.02 && ly < 0.08 {
					r, g, b = fr*0.85+40, fg*0.85+40, fb*0.85+40
				}
			}

			band := smooth01(0.5 - (-tile-0.07)*px)
			r, g, b = r*(1-band)+fr*band, g*(1-band)+fg*band, b*(1-band)+fb*band

			off := y*img.Stride + x*4
			img.Pix[off+0] = uint8(math.Min(255, math.Max(0, r)) * alpha)
			img.Pix[off+1] = uint8(math.Min(255, math.Max(0, g)) * alpha)
			img.Pix[off+2] = uint8(math.Min(255, math.Max(0, b)) * alpha)
			img.Pix[off+3] = uint8(255 * alpha)
		}
	}
	return img
}
