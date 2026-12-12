package main

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
)

func genIconPixels(t *testing.T, kind, id string, src func(string) (img *image.RGBA)) *image.RGBA {
	t.Helper()
	img := src(id)
	if img == nil || img.Bounds().Dx() != genIconSize || img.Bounds().Dy() != genIconSize {
		t.Fatalf("%s %s: icon missing or not %dx%d", kind, id, genIconSize, genIconSize)
	}
	return checkIconDrawn(t, kind, id, img)
}

// checkIconDrawn fails unless img is a lit, opaque icon with real tonal range, painted or generated.
func checkIconDrawn(t *testing.T, kind, id string, img *image.RGBA) *image.RGBA {
	t.Helper()
	if img == nil || img.Bounds().Empty() {
		t.Fatalf("%s %s: icon missing", kind, id)
	}
	var lo, hi uint8 = 255, 0
	opaque, px := 0, 0
	for i := 0; i < len(img.Pix); i += 4 {
		px++
		if img.Pix[i+3] == 255 {
			opaque++
		}
		lo, hi = min(lo, img.Pix[i+1]), max(hi, img.Pix[i+1])
	}
	if opaque < px*3/4 || hi-lo < 80 {
		t.Fatalf("%s %s: icon looks blank (opaque %d of %d, green range %d..%d)", kind, id, opaque, px, lo, hi)
	}
	return img
}

// uiItemIconPixels is the icon every UI surface (bag, paperdoll, tooltips, shop, trade, auction, loot, HUD potions) shows for an item.
func uiItemIconPixels(id string) *image.RGBA { return itemIconSource(id).Pixels }
func itemIconPixels(id string) *image.RGBA   { return itemIcon(id).Pixels }

// TestPaintedIconArtShips checks every painted item illustration and class skill emblem the lookups name is embedded under assets/art.
func TestPaintedIconArtShips(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for id, file := range itemIconFiles {
		if !b.Items.Has(id) {
			t.Errorf("itemIconFiles maps %s, which is not in items.yaml", id)
		}
		if _, err := embeddedArtFS.ReadFile("assets/art/" + file); err != nil {
			t.Errorf("item %s: painted icon %s is not embedded: %v", id, file, err)
		}
		if _, ladder := proceduralGearIcons[id]; ladder {
			t.Errorf("%s has both painted art and a procedural ladder icon", id)
		}
	}
	for cls := range len(b.Classes.Classes) {
		for slot := range 6 {
			name := fmt.Sprintf("skill_c%d_%d.jpg", cls%3, slot)
			if _, err := embeddedArtFS.ReadFile("assets/art/" + name); err != nil {
				t.Errorf("class %d slot %d: skill emblem %s is not embedded: %v", cls, slot, name, err)
			}
		}
	}
}

// TestEveryItemAndSkillHasADistinctIcon covers every item in items.yaml and every class skill through the lookups the UI uses (itemIconSource, skillIconSource): each resolves to a drawn icon, items that share an equipment slot (or, for unequippable items, a first tag) never render identical pixels, no two skills do, and the same id always renders the same cached icon.
func TestEveryItemAndSkillHasADistinctIcon(t *testing.T) {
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
			imgs[i] = checkIconDrawn(t, "item", id, uiItemIconPixels(id))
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
	// Items without painted art or a ladder painter come straight from the icons_gen.go generator.
	for _, def := range b.Items.Items() {
		if _, painted := itemIconFiles[def.ID]; painted {
			continue
		}
		if _, ladder := proceduralGearIcons[def.ID]; ladder {
			continue
		}
		genIconPixels(t, "item", def.ID, uiItemIconPixels)
		if !bytes.Equal(uiItemIconPixels(def.ID).Pix, renderItemIcon(def.ID).Pix) {
			t.Errorf("itemIconSource(%s) is not the icons_gen.go icon", def.ID)
		}
	}

	// Every ability in abilities.yaml is some class's skill, and the action bar shows a distinct emblem for it.
	slotOf := map[string][2]int{}
	for ci, cls := range b.Classes.Classes {
		for si, sk := range cls.Skills {
			slotOf[sk.ID] = [2]int{ci, si}
		}
	}
	var skills []string
	var skillImgs []*image.RGBA
	for _, ab := range b.Abilities.Abilities {
		pos, ok := slotOf[ab.ID]
		if !ok {
			t.Errorf("ability %s is on no class's action bar", ab.ID)
			continue
		}
		img := checkIconDrawn(t, "skill", ab.ID, skillIconSource(uint8(pos[0]), pos[1]).Pixels)
		if again := skillIconSource(uint8(pos[0]), pos[1]).Pixels; again != img {
			t.Errorf("skill icon of %s is not cached", ab.ID)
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

// TestItemIconSilhouettesFollowTheItemKind spot-checks the shape choice that makes a generated icon read as its item.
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
}
