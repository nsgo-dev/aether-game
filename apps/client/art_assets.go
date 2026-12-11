package main

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"math"
	"strings"
	"sync"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo/core"
)

//go:embed assets/art/*.jpg
var embeddedArtFS embed.FS

var (
	artSourceMu    sync.RWMutex
	artSourceCache = make(map[string]core.ImageSource)
)

func decodeEmbeddedArtImage(name string) (*image.RGBA, error) {
	raw, err := embeddedArtFS.ReadFile("assets/art/" + name)
	if err != nil {
		return nil, fmt.Errorf("read art %s: %w", name, err)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode art %s: %w", name, err)
	}
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	return rgba, nil
}

// artImageSource decodes each embedded JPEG once into premultiplied RGBA pixels
// and caches the *image.RGBA pointer. Returning core.ImageSource{Pixels: rgba}
// bypasses per-mount async ImageIO JPEG decoding and fade-in reloads on macOS
// (where NSGo's decodedImageCache skips ImageSource.Data), and preserves
// pointer identity for ImageSource.Same across repeated SourceFunc calls.
func artImageSource(name string) core.ImageSource {
	artSourceMu.RLock()
	if src, ok := artSourceCache[name]; ok {
		artSourceMu.RUnlock()
		return src
	}
	artSourceMu.RUnlock()

	rgba, err := decodeEmbeddedArtImage(name)
	if err != nil || rgba == nil {
		return core.ImageSource{}
	}
	src := core.ImageSource{Pixels: rgba}
	artSourceMu.Lock()
	if existing, ok := artSourceCache[name]; ok {
		artSourceMu.Unlock()
		return existing
	}
	artSourceCache[name] = src
	artSourceMu.Unlock()
	return src
}

func classPortraitSourceForGender(classIdx, gender uint8) core.ImageSource {
	if gender%2 == 1 {
		switch classIdx % 3 {
		case 0:
			return artImageSource("portrait_vanguard_m.jpg")
		case 1:
			return artImageSource("portrait_cleric_m.jpg")
		default:
			return artImageSource("portrait_arcanist_m.jpg")
		}
	}
	switch classIdx % 3 {
	case 0:
		return artImageSource("portrait_vanguard.jpg")
	case 1:
		return artImageSource("portrait_cleric.jpg")
	default:
		return artImageSource("portrait_arcanist.jpg")
	}
}

func skillIconSource(classIdx uint8, slotIdx int) core.ImageSource {
	if slotIdx < 0 {
		slotIdx = 0
	}
	if slotIdx > 5 {
		slotIdx = 5
	}
	return artImageSource(fmt.Sprintf("skill_c%d_%d.jpg", classIdx%3, slotIdx))
}

var itemIconFiles = map[string]string{
	// Consumables & Currency
	"health-potion":   "icon_potion_hp.jpg",
	"mana-potion":     "icon_potion_mp.jpg",
	"elixir-fury":     "icon_potion_hp.jpg",
	"elixir-aegis":    "icon_potion_mp.jpg",
	"feast-starlight": "icon_shard.jpg",
	"scroll-haste":    "gear_cloak.jpg",
	"potion-purify":   "icon_potion_mp.jpg",
	"crystal-hearth":  "icon_shard.jpg",
	"aether-shard":    "icon_shard.jpg",

	// Weapons (10 unique)
	"starter-blade":       "item_starter_blade.jpg",
	"zenith-blade":        "item_zenith_blade.jpg",
	"celestial-staff":     "item_celestial_staff.jpg",
	"glacier-blade":       "item_glacier_blade.jpg",
	"aether-relic-blade":  "item_aether_relic_blade.jpg",
	"astral-greatsword":   "item_astral_greatsword.jpg",
	"starlight-wand":      "item_starlight_wand.jpg",
	"windcleaver-axe":     "item_windcleaver_axe.jpg",
	"silverwing-crossbow": "item_silverwing_crossbow.jpg",
	"gleam-handbow":       "item_gleam_handbow.jpg",

	// Chest Armor & Robes (9 unique)
	"starter-cuirass":       "item_starter_cuirass.jpg",
	"knight-cuirass":        "item_knight_cuirass.jpg",
	"starweave-robe":        "item_starweave_robe.jpg",
	"aether-aegis-plate":    "item_aether_aegis_plate.jpg",
	"astral-plate":          "item_astral_plate.jpg",
	"sakura-kimono":         "item_sakura_kimono.jpg",
	"academy-sailor-dress":  "item_academy_sailor_dress.jpg",
	"rose-witch-gown":       "item_rose_witch_gown.jpg",
	"azure-academy-uniform": "item_azure_academy_uniform.jpg",

	// Cloaks & Backpieces (5 unique)
	"windwing-cloak":    "gear_cloak.jpg",
	"frostweave-mantle": "item_frostweave_mantle.jpg",
	"seraphim-mantle":   "item_seraphim_mantle.jpg",
	"seraph-wings":      "item_seraph_wings.jpg",
	"ribbon-cape":       "item_ribbon_cape.jpg",

	// Head Accessories (6 unique)
	"starlight-helm":    "gear_helm.jpg",
	"crown-of-eternity": "item_crown_of_eternity.jpg",
	"valkyrie-diadem":   "item_valkyrie_diadem.jpg",
	"astral-crown":      "item_astral_crown.jpg",
	"sakura-bow":        "item_sakura_bow.jpg",
	"cat-ear-band":      "item_cat_ear_band.jpg",

	// Neck (2 unique)
	"crescent-pendant": "gear_neck.jpg",
	"zephyr-amulet":    "item_zephyr_amulet.jpg",

	// Shoulders (2 unique)
	"lionheart-pauldrons": "gear_shoulder.jpg",
	"frostfang-pauldrons": "item_frostfang_pauldrons.jpg",

	// Shirt & Tabard (2 unique)
	"moonsilk-shirt":      "gear_shirt.jpg",
	"aether-order-tabard": "gear_tabard.jpg",

	// Wrists (2 unique)
	"mithril-bracers": "gear_wrist.jpg",
	"runic-vambraces": "item_runic_vambraces.jpg",

	// Hands (2 unique)
	"dragonscale-gauntlets": "gear_hands.jpg",
	"starforged-gauntlets":  "item_starforged_gauntlets.jpg",

	// Waist (2 unique)
	"obsidian-belt":    "gear_waist.jpg",
	"celestial-girdle": "item_celestial_girdle.jpg",

	// Legs (3 unique)
	"sanctum-greaves": "gear_legs.jpg",
	"glacial-cuisses": "item_glacial_cuisses.jpg",
	"astral-greaves":  "item_astral_greaves.jpg",

	// Feet (2 unique)
	"silverwing-boots":  "gear_feet.jpg",
	"windstrider-boots": "item_windstrider_boots.jpg",

	// Rings (5 unique)
	"crimson-signet":  "gear_ring1.jpg",
	"amethyst-band":   "gear_ring2.jpg",
	"windsong-signet": "item_windsong_signet.jpg",
	"sunfire-band":    "item_sunfire_band.jpg",
	"lunaria-signet":  "item_lunaria_signet.jpg",

	// Trinkets (5 unique)
	"starter-charm":       "gear_trinket1.jpg",
	"phoenix-ember-charm": "gear_trinket2.jpg",
	"dawn-emblem":         "item_dawn_emblem.jpg",
	"sovereign-sigil":     "item_sovereign_sigil.jpg",
	"starlight-chalice":   "item_starlight_chalice.jpg",

	// Offhands (7 unique)
	"astral-aegis-shield": "gear_offhand.jpg",
	"radiant-aegis":       "item_radiant_aegis.jpg",
	"aether-grimoire":     "item_aether_grimoire.jpg",
	"windwood-buckler":    "item_windwood_buckler.jpg",
	"thorned-bulwark":     "item_thorned_bulwark.jpg",
	"celestial-codex":     "item_celestial_codex.jpg",
	"royal-tower-shield":  "item_royal_tower_shield.jpg",
}

func itemIconSource(itemID string) core.ImageSource {
	if g, ok := progression.GemByItemID(itemID); ok {
		return gemIconSource(g)
	}
	if src, ok := professionItemIconSource(itemID); ok {
		return src
	}
	if fn, ok := itemIconFiles[itemID]; ok {
		if id, drawn := strings.CutPrefix(fn, proceduralGearIconPrefix); drawn {
			return proceduralGearIconSource(id)
		}
		return artImageSource(fn)
	}
	return artImageSource("icon_weapon.jpg")
}

// gemIconSource synthesizes and caches a crisp 64x64 faceted RPG jewel icon
// on a deep obsidian velvet backdrop so each of the 6 gems has distinct art.
func gemIconSource(g progression.GemDef) core.ImageSource {
	key := "proc:" + g.ItemID
	artSourceMu.RLock()
	if src, ok := artSourceCache[key]; ok {
		artSourceMu.RUnlock()
		return src
	}
	artSourceMu.RUnlock()

	const sz = 64
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	br := float64((g.ColorRGB >> 16) & 0xff)
	bg := float64((g.ColorRGB >> 8) & 0xff)
	bb := float64(g.ColorRGB & 0xff)
	cx, cy := float64(sz)*0.5, float64(sz)*0.5
	for y := range sz {
		for x := range sz {
			dx := (float64(x) + 0.5 - cx) / 22.0
			dy := (float64(y) + 0.5 - cy) / 25.0
			dist := math.Hypot(dx, dy)
			// Octagonal/diamond gem cut distance
			cut := math.Max(math.Abs(dx)*0.95+math.Abs(dy)*0.78, math.Max(math.Abs(dx)*1.08, math.Abs(dy)*0.92))
			// Dark velvet radial backdrop with subtle aura
			glow := math.Exp(-dist * dist * 1.4)
			r := 18.0 + br*0.24*glow
			gr := 16.0 + bg*0.24*glow
			b := 28.0 + bb*0.24*glow
			if cut <= 1.0 {
				// Facet shading based on quadrant & inner table facet
				shade := 0.72
				if cut < 0.52 {
					shade = 1.18 - cut*0.25
				} else if dx < 0 && dy < 0 {
					shade = 1.32
				} else if dx >= 0 && dy < 0 {
					shade = 0.96
				} else if dx < 0 && dy >= 0 {
					shade = 0.84
				} else {
					shade = 0.58
				}
				// Rim highlight
				rim := 0.0
				if cut > 0.88 {
					rim = (cut - 0.88) / 0.12
				}
				// Top-left specular glint
				spec := math.Exp(-((dx+0.26)*(dx+0.26) + (dy+0.34)*(dy+0.34)) * 22.0)
				r = math.Min(255, br*shade+210*spec+95*rim)
				gr = math.Min(255, bg*shade+215*spec+95*rim)
				b = math.Min(255, bb*shade+235*spec+110*rim)
			}
			off := y*img.Stride + x*4
			img.Pix[off+0] = uint8(max(0, min(255, int(r))))
			img.Pix[off+1] = uint8(max(0, min(255, int(gr))))
			img.Pix[off+2] = uint8(max(0, min(255, int(b))))
			img.Pix[off+3] = 255
		}
	}
	src := core.ImageSource{Pixels: img}
	artSourceMu.Lock()
	if existing, ok := artSourceCache[key]; ok {
		artSourceMu.Unlock()
		return existing
	}
	artSourceCache[key] = src
	artSourceMu.Unlock()
	return src
}

// professionItemIconSource synthesizes distinct 64x64 painted RPG icons for
// gathered raw materials and crafted cooking dishes.
func professionItemIconSource(itemID string) (core.ImageSource, bool) {
	type iconSpec struct {
		shape  string // "ore", "herb", "fish", "meat", "gear", "essence", "dish-fish", "dish-roast"
		priRGB uint32
		secRGB uint32
	}
	specs := map[string]iconSpec{
		"iron-ore":          {shape: "ore", priRGB: 0x94a3b8, secRGB: 0x38bdf8},
		"sunleaf-herb":      {shape: "herb", priRGB: 0x22c55e, secRGB: 0xfde047},
		"frost-fish":        {shape: "fish", priRGB: 0x38bdf8, secRGB: 0xe0f2fe},
		"wild-meat":         {shape: "meat", priRGB: 0xdc2626, secRGB: 0xfef2f2},
		"arcane-gear":       {shape: "gear", priRGB: 0xf59e0b, secRGB: 0x7c3aed},
		"starlight-essence": {shape: "essence", priRGB: 0xa855f7, secRGB: 0x38bdf8},
		"cooked-frostfish":  {shape: "dish-fish", priRGB: 0xf97316, secRGB: 0xfef3c7},
		"cooked-roast":      {shape: "dish-roast", priRGB: 0xb45309, secRGB: 0xfde68a},
		"cooked-skewers":    {shape: "skewers", priRGB: 0xdc2626, secRGB: 0xfde047},
		"feast-starlight":   {shape: "banquet", priRGB: 0xeab308, secRGB: 0xfffbeb},
		"feast-royal":       {shape: "banquet", priRGB: 0xf59e0b, secRGB: 0xfef08a},
		"flask-arcane":      {shape: "flask", priRGB: 0x7c3aed, secRGB: 0x38bdf8},
		"whetstone-star":    {shape: "whetstone", priRGB: 0x64748b, secRGB: 0xfbbf24},
		"arcane-bomb":       {shape: "bomb", priRGB: 0x2563eb, secRGB: 0xf97316},
		"rocket-boots":      {shape: "rocket", priRGB: 0xd97706, secRGB: 0x38bdf8},
		"scroll-haste":      {shape: "scroll", priRGB: 0xfef3c7, secRGB: 0x14b8a6},
		"crystal-hearth":    {shape: "hearth", priRGB: 0x38bdf8, secRGB: 0xfef08a},
	}
	sp, ok := specs[itemID]
	if !ok {
		return core.ImageSource{}, false
	}
	key := "proficon:" + itemID
	artSourceMu.RLock()
	if src, ok := artSourceCache[key]; ok {
		artSourceMu.RUnlock()
		return src, true
	}
	artSourceMu.RUnlock()

	const sz = 64
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	pr, pg, pb := float64((sp.priRGB>>16)&0xff), float64((sp.priRGB>>8)&0xff), float64(sp.priRGB&0xff)
	sr, sg, sb := float64((sp.secRGB>>16)&0xff), float64((sp.secRGB>>8)&0xff), float64(sp.secRGB&0xff)
	cx, cy := 32.0, 32.0
	for y := range sz {
		for x := range sz {
			dx := (float64(x) + 0.5 - cx) / 24.0
			dy := (float64(y) + 0.5 - cy) / 24.0
			d := math.Hypot(dx, dy)
			ang := math.Atan2(dy, dx)
			glow := math.Exp(-d * d * 1.5)
			r := 18.0 + pr*0.20*glow
			gr := 16.0 + pg*0.20*glow
			b := 26.0 + pb*0.22*glow
			hit := false
			useSec := false
			shade := 1.0 - 0.35*(dx*0.6+dy*0.8)

			switch sp.shape {
			case "ore":
				rad := 0.82 + 0.14*math.Sin(ang*5.0+0.6) + 0.08*math.Cos(ang*3.0)
				if d < rad {
					hit = true
					if math.Abs(dx-dy*0.6) < 0.12 && d < 0.68 {
						useSec = true
					}
				}
			case "herb":
				// 3 luminous leaves + golden bud
				leaf1 := math.Hypot((dx+0.28)*1.3, (dy+0.1)*0.85) < 0.48
				leaf2 := math.Hypot((dx-0.28)*1.3, (dy+0.1)*0.85) < 0.48
				leaf3 := math.Hypot(dx*1.4, (dy+0.34)*0.9) < 0.46
				stem := math.Abs(dx) < 0.09 && dy > 0.1 && dy < 0.85
				if leaf1 || leaf2 || leaf3 || stem {
					hit = true
					if d < 0.28 && dy < 0.0 {
						useSec = true
					}
				}
			case "fish", "dish-fish":
				// Sleek silver/golden fish silhouette + tail fin
				body := (dx*dx)/(0.62*0.62)+(dy*dy)/(0.32*0.32) < 1.0
				tail := dx > 0.45 && dx < 0.92 && math.Abs(dy) < (dx-0.38)*0.75
				plate := sp.shape == "dish-fish" && d < 0.92 && d > 0.72
				if plate {
					hit = true
					useSec = true
					shade *= 0.85
				} else if body || tail {
					hit = true
					if math.Hypot(dx+0.35, dy+0.05) < 0.09 {
						useSec = true
					}
				}
			case "meat", "dish-roast":
				roast := (dx*dx)/(0.74*0.74)+(dy*dy)/(0.56*0.56) < 1.0
				bone := math.Hypot(dx-0.25, dy+0.12) < 0.18
				if roast {
					hit = true
					if bone || (sp.shape == "dish-roast" && math.Sin(dx*14.0+dy*8.0) > 0.72) {
						useSec = true
					}
				}
			case "gear":
				teeth := 0.78 + 0.16*math.Copysign(1, math.Sin(ang*8.0))
				if d < teeth && d > 0.30 {
					hit = true
					if d < 0.46 {
						useSec = true
					}
				}
			case "essence":
				star := 0.56 + 0.34*math.Pow(math.Abs(math.Cos(ang*2.0)), 3.0)
				if d < star {
					hit = true
					if d < 0.36 {
						useSec = true
					}
				}
			case "flask":
				bulb := math.Hypot(dx, dy-0.22) < 0.56
				neck := math.Abs(dx) < 0.17 && dy > -0.78 && dy < -0.18
				rim := math.Abs(dx) < 0.28 && dy > -0.86 && dy < -0.70
				if bulb || neck || rim {
					hit = true
					if (bulb && dy > 0.10) || rim {
						useSec = true
					}
				}
			case "whetstone":
				// Diagonal honed sharpening block with golden star groove
				u := dx*0.75 + dy*0.66
				v := -dx*0.66 + dy*0.75
				if math.Abs(u) < 0.72 && math.Abs(v) < 0.34 {
					hit = true
					if math.Abs(v) < 0.08 || math.Abs(u) > 0.58 {
						useSec = true
					}
				}
			case "bomb":
				body := math.Hypot(dx, dy-0.12) < 0.58
				cap := math.Abs(dx) < 0.18 && dy > -0.62 && dy < -0.38
				spark := math.Hypot(dx-0.24, dy+0.68) < 0.20
				if body || cap || spark {
					hit = true
					if spark || (body && math.Hypot(dx, dy-0.12) < 0.22) {
						useSec = true
					}
				}
			case "rocket":
				// Twin booster cylinder + exhaust flame plume
				tube := math.Abs(dx) < 0.36 && dy > -0.68 && dy < 0.22
				nose := math.Hypot(dx*1.1, dy+0.64) < 0.34 && dy < -0.50
				flame := dy >= 0.22 && dy < 0.88 && math.Abs(dx) < (0.88-dy)*0.55
				if tube || nose || flame {
					hit = true
					if flame || math.Abs(dy+0.15) < 0.08 {
						useSec = true
					}
				}
			case "skewers":
				// Diagonal stick + 3 flame-roasted meat medallions
				u := dx*0.707 - dy*0.707
				v := dx*0.707 + dy*0.707
				stick := math.Abs(u) < 0.06 && math.Abs(v) < 0.88
				c1 := math.Hypot(u, v+0.40) < 0.24
				c2 := math.Hypot(u, v) < 0.26
				c3 := math.Hypot(u, v-0.40) < 0.24
				if stick || c1 || c2 || c3 {
					hit = true
					if stick && !(c1 || c2 || c3) || math.Hypot(u, v) < 0.10 {
						useSec = true
					}
				}
			case "banquet":
				// Golden royal feast platter with dome garnish & star crown
				platter := (dx*dx)/(0.88*0.88)+(dy-0.30)*(dy-0.30)/(0.26*0.26) < 1.0
				dome := (dx*dx)/(0.62*0.62)+(dy+0.02)*(dy+0.02)/(0.48*0.48) < 1.0 && dy < 0.28
				crown := math.Hypot(dx, dy+0.54) < 0.16
				if platter || dome || crown {
					hit = true
					if crown || (platter && !dome) {
						useSec = true
					}
				}
			case "scroll":
				// Unrolled parchment scroll with teal arcane wind band
				paper := math.Abs(dx) < 0.56 && math.Abs(dy) < 0.72
				topRoll := math.Abs(dx) < 0.72 && math.Abs(dy+0.68) < 0.16
				botRoll := math.Abs(dx) < 0.72 && math.Abs(dy-0.68) < 0.16
				if paper || topRoll || botRoll {
					hit = true
					if math.Abs(dy) < 0.14 || math.Abs(dx-dy*0.4) < 0.08 {
						useSec = true
					}
				}
			case "hearth":
				// Faceted diamond sanctuary homestone with golden spiral core
				dia := math.Abs(dx)*1.15 + math.Abs(dy)*0.92
				if dia < 0.84 {
					hit = true
					if math.Hypot(dx, dy) < 0.28 || math.Abs(math.Sin(ang*2.0+d*6.0)) > 0.86 && d < 0.52 {
						useSec = true
					}
				}
			}

			if hit {
				cr, cg, cb := pr, pg, pb
				if useSec {
					cr, cg, cb = sr, sg, sb
				}
				spec := math.Exp(-((dx+0.25)*(dx+0.25)+(dy+0.32)*(dy+0.32))*16.0) * 140.0
				r = math.Min(255, cr*shade+spec)
				gr = math.Min(255, cg*shade+spec)
				b = math.Min(255, cb*shade+spec)
			}
			off := y*img.Stride + x*4
			img.Pix[off+0] = uint8(max(0, min(255, int(r))))
			img.Pix[off+1] = uint8(max(0, min(255, int(gr))))
			img.Pix[off+2] = uint8(max(0, min(255, int(b))))
			img.Pix[off+3] = 255
		}
	}
	src := core.ImageSource{Pixels: img}
	artSourceMu.Lock()
	if existing, ok := artSourceCache[key]; ok {
		artSourceMu.Unlock()
		return existing, true
	}
	artSourceCache[key] = src
	artSourceMu.Unlock()
	return src, true
}
