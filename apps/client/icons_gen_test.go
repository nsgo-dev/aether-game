package main

import (
	"bytes"
	"image"
	"io/fs"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func genIconPixels(t *testing.T, kind, id string, src func(string) (img *image.RGBA)) *image.RGBA {
	t.Helper()
	img := src(id)
	if img == nil || img.Bounds().Dx() != genIconSize || img.Bounds().Dy() != genIconSize {
		t.Fatalf("%s %s: icon missing or not %dx%d", kind, id, genIconSize, genIconSize)
	}
	// The silhouette must actually be drawn: a lit, opaque icon with real tonal range.
	var lo, hi uint8 = 255, 0
	opaque := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i+3] == 255 {
			opaque++
		}
		lo, hi = min(lo, img.Pix[i+1]), max(hi, img.Pix[i+1])
	}
	if opaque < genIconSize*genIconSize*3/4 || hi-lo < 80 {
		t.Fatalf("%s %s: icon looks blank (opaque %d, green range %d..%d)", kind, id, opaque, lo, hi)
	}
	return img
}

// uiItemIconPixels is the icon every UI surface (bag, paperdoll, tooltips, shop, trade, auction, loot, HUD potions) shows for an item.
func uiItemIconPixels(id string) *image.RGBA { return itemIconSource(id).Pixels }
func itemIconPixels(id string) *image.RGBA   { return itemIcon(id).Pixels }
func skillIconPixels(id string) *image.RGBA  { return skillIcon(id).Pixels }

// nonIconArtPrefixes are the only raster files the client ships under assets/art: the sky and ground textures, class portraits, dungeon wing banners and bag pouch art. Item and skill icons are never among them.
var nonIconArtPrefixes = []string{"sky_", "tex_", "portrait_", "dungeon_", "bag_pouch_"}

// TestNoRasterItemOrSkillIconsShip fails when an item, gear or skill icon image is added back under assets/art: every such icon is drawn by Go code.
func TestNoRasterItemOrSkillIconsShip(t *testing.T) {
	entries, err := fs.ReadDir(embeddedArtFS, "assets/art")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		ok := false
		for _, p := range nonIconArtPrefixes {
			ok = ok || strings.HasPrefix(e.Name(), p)
		}
		if !ok {
			t.Errorf("assets/art/%s is not sky, ground, portrait, dungeon or bag art; item and skill icons are generated in icons_gen.go, gear_icons.go and art_assets.go", e.Name())
		}
	}
}

// TestEveryItemAndSkillHasADistinctProceduralIcon covers every item in items.yaml and every ability in abilities.yaml through the lookups the UI uses (itemIconSource, skillIconSource): each resolves to a drawn 64x64 icon, items that share an equipment slot (or, for unequippable items, a first tag) never render identical pixels, no two skills do, and the same id always renders the same icon.
func TestEveryItemAndSkillHasADistinctProceduralIcon(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	groups := map[string][]string{}
	for _, def := range b.Items.Items() {
		slot := def.Equip
		if slot == "" && len(def.Tags) > 0 {
			slot = "tag:" + def.Tags[0]
		}
		groups[slot] = append(groups[slot], def.ID)
		if _, ok := iconShapes[itemIconShapeName(lookupItemIconDef(def.ID))]; !ok {
			t.Errorf("item %s maps to an unknown silhouette", def.ID)
		}
	}
	if len(groups) < 10 || len(b.Items.Items()) < 100 {
		t.Fatalf("only %d items in %d groups; the catalog did not load", len(b.Items.Items()), len(groups))
	}
	for slot, ids := range groups {
		imgs := make([]*image.RGBA, len(ids))
		for i, id := range ids {
			imgs[i] = genIconPixels(t, "item", id, uiItemIconPixels)
			for j := range i {
				if bytes.Equal(imgs[i].Pix, imgs[j].Pix) {
					t.Errorf("slot %s: %s and %s render identical icons", slot, id, ids[j])
				}
			}
			if again := itemIconSource(id); again.Pixels != imgs[i] {
				t.Errorf("itemIconSource(%s) does not cache its image, so ImageSource identity changes every frame", id)
			}
		}
	}
	// Items without a dedicated painter (gems, profession goods, ladder gear) come straight from the icons_gen.go generator.
	for _, def := range b.Items.Items() {
		if _, ladder := proceduralGearIcons[def.ID]; ladder {
			continue
		}
		_, gem := progression.GemByItemID(def.ID)
		if _, prof := professionItemIconSource(def.ID); prof || gem {
			continue
		}
		if !bytes.Equal(uiItemIconPixels(def.ID).Pix, renderItemIcon(def.ID).Pix) {
			t.Errorf("itemIconSource(%s) is not the icons_gen.go icon", def.ID)
		}
	}

	// Every ability in abilities.yaml is some class's skill, and the action bar shows its generated icon.
	slotOf := map[string][2]int{}
	for ci, cls := range b.Classes.Classes {
		for si, sk := range cls.Skills {
			slotOf[sk.ID] = [2]int{ci, si}
		}
	}
	var skills []string
	var skillImgs []*image.RGBA
	for _, ab := range b.Abilities.Abilities {
		img := genIconPixels(t, "skill", ab.ID, skillIconPixels)
		pos, ok := slotOf[ab.ID]
		if !ok {
			t.Errorf("ability %s is on no class's action bar", ab.ID)
		} else if bar := skillIconSource(uint8(pos[0]), pos[1]).Pixels; bar != img {
			t.Errorf("action bar slot %d of class %d does not show the generated icon of %s", pos[1], pos[0], ab.ID)
		}
		if !bytes.Equal(img.Pix, renderSkillIcon(ab.ID).Pix) {
			t.Errorf("skill icon of %s is not deterministic", ab.ID)
		}
		for j, other := range skillImgs {
			if bytes.Equal(img.Pix, other.Pix) {
				t.Errorf("skills %s and %s render identical icons", ab.ID, skills[j])
			}
		}
		skills, skillImgs = append(skills, ab.ID), append(skillImgs, img)
	}
	if len(skills) < 18 {
		t.Fatalf("only %d abilities", len(skills))
	}

	if !bytes.Equal(renderItemIcon("zenith-blade").Pix, itemIconPixels("zenith-blade").Pix) {
		t.Fatal("icons are not deterministic")
	}
}

// TestEmptySlotGlyphsAreGenerated checks the empty paperdoll and forge slot glyphs the panels request by name are drawn in code, one per slot silhouette.
func TestEmptySlotGlyphsAreGenerated(t *testing.T) {
	for name, shape := range emptySlotGlyphs {
		if _, ok := iconShapes[shape]; !ok {
			t.Errorf("slot glyph %s uses unknown silhouette %q", name, shape)
		}
		if _, err := embeddedArtFS.ReadFile("assets/art/" + name); err == nil {
			t.Errorf("slot glyph %s still ships as a raster file", name)
		}
		img := artImageSource(name).Pixels
		if img == nil || img.Bounds().Dx() != genIconSize {
			t.Fatalf("slot glyph %s is not drawn", name)
		}
		if artImageSource(name).Pixels != img {
			t.Errorf("slot glyph %s is not cached", name)
		}
	}
	if bytes.Equal(artImageSource("gear_helm.jpg").Pixels.Pix, artImageSource("gear_feet.jpg").Pixels.Pix) {
		t.Error("helm and feet slot glyphs are identical")
	}
}

// TestItemIconSilhouettesFollowTheItemKind spot-checks the shape choice that makes an icon read as its item.
func TestItemIconSilhouettesFollowTheItemKind(t *testing.T) {
	for id, want := range map[string]string{
		"zenith-blade": "sword", "celestial-staff": "staff", "gleam-handbow": "bow", "silverwing-crossbow": "crossbow",
		"windcleaver-axe": "axe", "knight-cuirass": "armor", "sakura-kimono": "robe", "seraph-wings": "wings",
		"crown-of-eternity": "crown", "cat-ear-band": "ears", "aether-grimoire": "book", "royal-tower-shield": "tower",
		"health-potion": "potion", "gem-ruby": "gem", "iron-ore": "ore", "frost-fish": "fish", "cooked-skewers": "skewer",
		"arcane-gear": "cog", "starlight-chalice": "chalice", "aether-shard": "shard",
	} {
		if got := itemIconShapeName(lookupItemIconDef(id)); got != want {
			t.Errorf("%s silhouette %q, want %q", id, got, want)
		}
	}
	for kind, want := range map[data.SkillKind]string{data.SkillDamage: "slash", data.SkillHealAlly: "cross", data.SkillBurst: "nova", data.SkillTaunt: "roar"} {
		if got := skillIconShapeName(kind); got != want {
			t.Errorf("skill kind %s silhouette %q, want %q", kind, got, want)
		}
	}
}
