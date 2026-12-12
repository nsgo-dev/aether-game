package main

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
)

//go:embed assets/art/*.jpg assets/landscape/*
var embeddedArtFS embed.FS

var (
	artSourceMu    sync.RWMutex
	artSourceCache = make(map[string]core.ImageSource)
)

func decodeEmbeddedArtImage(name string) (*image.RGBA, error) {
	return decodeArt("assets/art/" + name)
}

func decodeArt(name string) (*image.RGBA, error) {
	raw, err := embeddedArtFS.ReadFile(name)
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

// skillIconSource is the painted emblem of class classIdx's skill in slot slotIdx (0..5), shared by the action bar and the skill book.
func skillIconSource(classIdx uint8, slotIdx int) core.ImageSource {
	if slotIdx < 0 {
		slotIdx = 0
	}
	if slotIdx > 5 {
		slotIdx = 5
	}
	return artImageSource(fmt.Sprintf("skill_c%d_%d.jpg", classIdx%3, slotIdx))
}

// itemIconFiles maps items to their painted illustration under assets/art/.
var itemIconFiles = map[string]string{
	// Consumables & Currency
	"health-potion":     "icon_potion_hp.jpg",
	"mana-potion":       "icon_potion_mp.jpg",
	"iron-ore":          "iron-ore.jpg",
	"sunleaf-herb":      "sunleaf-herb.jpg",
	"frost-fish":        "frost-fish.jpg",
	"wild-meat":         "wild-meat.jpg",
	"arcane-gear":       "arcane-gear.jpg",
	"starlight-essence": "starlight-essence.jpg",
	"cooked-frostfish":  "cooked-frostfish.jpg",
	"cooked-roast":      "cooked-roast.jpg",
	"cooked-skewers":    "cooked-skewers.jpg",
	"feast-starlight":   "feast-starlight.jpg",
	"feast-royal":       "feast-royal.jpg",
	"flask-arcane":      "flask-arcane.jpg",
	"whetstone-star":    "whetstone-star.jpg",
	"arcane-bomb":       "arcane-bomb.jpg",
	"rocket-boots":      "rocket-boots.jpg",
	"scroll-haste":      "scroll-haste.jpg",
	"crystal-hearth":    "crystal-hearth.jpg",
	"elixir-fury":       "elixir-fury.jpg",
	"elixir-aegis":      "elixir-aegis.jpg",
	"potion-purify":     "potion-purify.jpg",
	"gem-ruby":          "gem-ruby.jpg",
	"gem-sapphire":      "gem-sapphire.jpg",
	"gem-emerald":       "gem-emerald.jpg",
	"gem-topaz":         "gem-topaz.jpg",
	"gem-amethyst":      "gem-amethyst.jpg",
	"gem-diamond":       "gem-diamond.jpg",
	"aether-shard":      "icon_shard.jpg",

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

// itemIconSource is the one icon lookup every UI surface uses for an item: its painted illustration (itemIconFiles) when it has one, otherwise an icon drawn by committed Go code: the itemization-ladder gear in gear_icons.go by proceduralGearIconSource, and every other item (and any unknown id) by the generator in icons_gen.go.
func itemIconSource(itemID string) core.ImageSource {
	if fn, ok := itemIconFiles[itemID]; ok {
		return artImageSource(fn)
	}
	if _, ok := proceduralGearIcons[itemID]; ok {
		return proceduralGearIconSource(itemID)
	}
	return itemIcon(itemID)
}
