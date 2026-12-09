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

	var src core.ImageSource
	if rgba, err := decodeEmbeddedArtImage(name); err == nil && rgba != nil {
		src = core.ImageSource{Pixels: rgba}
	} else {
		raw, rerr := embeddedArtFS.ReadFile("assets/art/" + name)
		if rerr != nil {
			return core.ImageSource{}
		}
		src = core.ImageSource{Data: raw}
	}
	artSourceMu.Lock()
	if existing, ok := artSourceCache[name]; ok {
		artSourceMu.Unlock()
		return existing
	}
	artSourceCache[name] = src
	artSourceMu.Unlock()
	return src
}

func classPortraitSource(classIdx uint8) core.ImageSource {
	return classPortraitSourceForGender(classIdx, 0)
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

func itemIconSource(itemID string) core.ImageSource {
	switch itemID {
	case "health-potion":
		return artImageSource("icon_potion_hp.jpg")
	case "mana-potion":
		return artImageSource("icon_potion_mp.jpg")
	case "aether-shard":
		return artImageSource("icon_shard.jpg")
	case "starter-cuirass", "knight-cuirass", "starweave-robe", "aether-aegis-plate", "astral-plate":
		return artImageSource("gear_chest.jpg")
	case "starlight-helm", "crown-of-eternity", "valkyrie-diadem", "astral-crown":
		return artImageSource("gear_helm.jpg")
	case "crescent-pendant", "zephyr-amulet":
		return artImageSource("gear_neck.jpg")
	case "lionheart-pauldrons", "frostfang-pauldrons":
		return artImageSource("gear_shoulder.jpg")
	case "windwing-cloak", "frostweave-mantle", "seraphim-mantle":
		return artImageSource("gear_cloak.jpg")
	case "moonsilk-shirt":
		return artImageSource("gear_shirt.jpg")
	case "aether-order-tabard":
		return artImageSource("gear_tabard.jpg")
	case "mithril-bracers", "runic-vambraces":
		return artImageSource("gear_wrist.jpg")
	case "dragonscale-gauntlets", "starforged-gauntlets":
		return artImageSource("gear_hands.jpg")
	case "obsidian-belt", "celestial-girdle":
		return artImageSource("gear_waist.jpg")
	case "sanctum-greaves", "glacial-cuisses", "astral-greaves":
		return artImageSource("gear_legs.jpg")
	case "silverwing-boots", "windstrider-boots":
		return artImageSource("gear_feet.jpg")
	case "crimson-signet", "sunfire-band":
		return artImageSource("gear_ring1.jpg")
	case "amethyst-band", "windsong-signet", "lunaria-signet":
		return artImageSource("gear_ring2.jpg")
	case "starter-charm", "dawn-emblem", "sovereign-sigil":
		return artImageSource("gear_trinket1.jpg")
	case "phoenix-ember-charm", "starlight-chalice":
		return artImageSource("gear_trinket2.jpg")
	case "astral-aegis-shield", "radiant-aegis", "aether-grimoire":
		return artImageSource("gear_offhand.jpg")
	default:
		return artImageSource("icon_weapon.jpg")
	}
}
