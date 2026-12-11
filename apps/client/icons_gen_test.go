package main

import (
	"bytes"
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

func itemIconPixels(id string) *image.RGBA  { return itemIcon(id).Pixels }
func skillIconPixels(id string) *image.RGBA { return skillIcon(id).Pixels }

// TestEveryItemAndSkillHasADistinctProceduralIcon covers every item in items.yaml and every class skill: each gets a drawn 64x64 icon, items that share an equipment slot (or, for unequippable items, a first tag) never render identical pixels, no two skills do, and the same id always renders the same icon.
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
	if len(groups) < 10 {
		t.Fatalf("only %d item groups; the catalog did not load", len(groups))
	}
	for slot, ids := range groups {
		imgs := make([]*image.RGBA, len(ids))
		for i, id := range ids {
			imgs[i] = genIconPixels(t, "item", id, itemIconPixels)
			for j := range i {
				if bytes.Equal(imgs[i].Pix, imgs[j].Pix) {
					t.Errorf("slot %s: %s and %s render identical icons", slot, id, ids[j])
				}
			}
		}
	}

	var skills []string
	var skillImgs []*image.RGBA
	for _, cls := range b.Classes.Classes {
		for _, sk := range cls.Skills {
			img := genIconPixels(t, "skill", sk.ID, skillIconPixels)
			for j, other := range skillImgs {
				if bytes.Equal(img.Pix, other.Pix) {
					t.Errorf("skills %s and %s render identical icons", sk.ID, skills[j])
				}
			}
			skills, skillImgs = append(skills, sk.ID), append(skillImgs, img)
		}
	}
	if len(skills) < 18 {
		t.Fatalf("only %d class skills", len(skills))
	}

	if !bytes.Equal(renderItemIcon("zenith-blade").Pix, itemIconPixels("zenith-blade").Pix) || !bytes.Equal(renderSkillIcon(skills[0]).Pix, skillIconPixels(skills[0]).Pix) {
		t.Fatal("icons are not deterministic")
	}
	if itemIcon("zenith-blade").Pixels != itemIcon("zenith-blade").Pixels {
		t.Fatal("itemIcon does not cache its image, so ImageSource identity changes every frame")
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
