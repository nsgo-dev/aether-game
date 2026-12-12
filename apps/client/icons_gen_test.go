package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo/core"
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
func skillIconPixels(id string) *image.RGBA  { return skillIcon(id).Pixels }

// useIconZone gives the rest of the test a fresh art cache and a zone store in which the world zone's painted icons have downloaded or not.
func useIconZone(t *testing.T, downloaded bool) {
	t.Helper()
	savedStore := zoneAssets
	artSourceMu.Lock()
	savedCache := artSourceCache
	artSourceCache = make(map[string]core.ImageSource)
	artSourceMu.Unlock()
	t.Cleanup(func() {
		zoneAssets = savedStore
		artSourceMu.Lock()
		artSourceCache = savedCache
		artSourceMu.Unlock()
	})
	zoneAssets = newZoneAssetStore()
	if !downloaded {
		return
	}
	for _, f := range iconArtFiles() {
		raw, err := os.ReadFile(filepath.Join("resources", "zones", zoneWorld, filepath.FromSlash(iconArtDir+f)))
		if err != nil {
			t.Fatal(err)
		}
		zoneAssets.put(iconArtDir+f, raw)
	}
}

// TestPaintedIconArtShipsInTheWorldZone checks every painted item illustration, skill emblem and empty-slot picture the lookups name ships in the world zone and is not embedded, and that the login download keeps only the non-icon art.
func TestPaintedIconArtShipsInTheWorldZone(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for id := range itemIconFiles {
		if !b.Items.Has(id) {
			t.Errorf("itemIconFiles maps %s, which is not in items.yaml", id)
		}
		if _, ladder := proceduralGearIcons[id]; ladder {
			t.Errorf("%s has both painted art and a procedural ladder icon", id)
		}
	}
	if len(b.Classes.Classes) > 3 {
		t.Errorf("%d classes, but skill emblems exist for 3", len(b.Classes.Classes))
	}
	inWorld := map[string]bool{}
	for _, z := range lazyAssetZones() {
		for _, f := range z.files {
			inWorld[f] = z.id == zoneWorld
		}
	}
	for _, f := range iconArtFiles() {
		if !inWorld[iconArtDir+f] {
			t.Errorf("%s is not in the world zone manifest", f)
		}
		if _, err := os.Stat(filepath.Join("resources", "zones", zoneWorld, "icons", f)); err != nil {
			t.Errorf("painted icon %s does not ship: %v", f, err)
		}
		if _, err := embeddedArtFS.ReadFile("assets/art/" + f); err == nil {
			t.Errorf("painted icon %s is still embedded in the login download", f)
		}
	}
	entries, err := embeddedArtFS.ReadDir("assets/art")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no embedded art")
	}
}

// TestEveryItemAndSkillHasADistinctIcon covers every item in items.yaml and every class skill through the lookups the UI uses (itemIconSource, skillIconSource), both before the world zone's painted icons download (the icons drawn in Go) and after (the painted art): each resolves to a drawn icon, items that share an equipment slot (or, for unequippable items, a first tag) never render identical pixels, no two skills do, and the same id always returns the same cached image.
func TestEveryItemAndSkillHasADistinctIcon(t *testing.T) {
	for _, painted := range []bool{false, true} {
		name := "drawn"
		if painted {
			name = "painted"
		}
		t.Run(name, func(t *testing.T) {
			useIconZone(t, painted)
			checkEveryItemAndSkillIcon(t, painted)
		})
	}
}

func checkEveryItemAndSkillIcon(t *testing.T, painted bool) {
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
	for _, def := range b.Items.Items() {
		fn, hasArt := itemIconFiles[def.ID]
		got := uiItemIconPixels(def.ID)
		switch {
		case hasArt && painted:
			// A downloaded illustration replaces the drawn icon.
			want, err := decodeArtBytes(fn, mustZoneFile(t, iconArtDir+fn))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("itemIconSource(%s) is not its painted %s", def.ID, fn)
			}
		default:
			// Otherwise the item shows the icon drawn in Go: gems, profession goods and ladder gear by their painters, the rest by the icons_gen.go generator.
			if got != drawnItemIconSource(def.ID).Pixels {
				t.Errorf("itemIconSource(%s) is not the drawn icon", def.ID)
			}
			_, ladder := proceduralGearIcons[def.ID]
			_, gem := progression.GemByItemID(def.ID)
			_, prof := professionItemIconSource(def.ID)
			if !ladder && !gem && !prof {
				genIconPixels(t, "item", def.ID, uiItemIconPixels)
				if !bytes.Equal(got.Pix, renderItemIcon(def.ID).Pix) {
					t.Errorf("itemIconSource(%s) is not the icons_gen.go icon", def.ID)
				}
			}
		}
	}

	// Every ability in abilities.yaml is some class's skill, and the action bar shows a distinct emblem for it: the painted one once downloaded, the generated one before.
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
		if painted {
			fn := skillEmblemFile(uint8(pos[0]), pos[1])
			want, err := decodeArtBytes(fn, mustZoneFile(t, iconArtDir+fn))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(img.Pix, want.Pix) {
				t.Errorf("action bar slot %d of class %d does not show the painted %s", pos[1], pos[0], fn)
			}
		} else {
			if img != genIconPixels(t, "skill", ab.ID, skillIconPixels) {
				t.Errorf("action bar slot %d of class %d does not show the generated icon of %s", pos[1], pos[0], ab.ID)
			}
			if !bytes.Equal(img.Pix, renderSkillIcon(ab.ID).Pix) {
				t.Errorf("skill icon of %s is not deterministic", ab.ID)
			}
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

func mustZoneFile(t *testing.T, file string) []byte {
	t.Helper()
	raw, err := readZoneFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestEmptySlotArt checks the empty paperdoll and forge slots: a glyph drawn in code, one per slot silhouette, until the painted slot art downloads, then that art.
func TestEmptySlotArt(t *testing.T) {
	t.Run("drawn", func(t *testing.T) {
		useIconZone(t, false)
		for name, shape := range emptySlotGlyphs {
			if _, ok := iconShapes[shape]; !ok {
				t.Errorf("slot glyph %s uses unknown silhouette %q", name, shape)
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
	})
	t.Run("painted", func(t *testing.T) {
		useIconZone(t, true)
		for name := range emptySlotGlyphs {
			want, err := decodeArtBytes(name, mustZoneFile(t, iconArtDir+name))
			if err != nil {
				t.Fatal(err)
			}
			if got := artImageSource(name).Pixels; got == nil || !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("empty slot %s does not show its painted art after the download", name)
			}
		}
	})
}

// TestItemIconSilhouettesFollowTheItemKind spot-checks the shape choice that makes a generated icon read as its item or skill.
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
