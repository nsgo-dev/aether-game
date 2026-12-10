# Aether Wardrobe 3D Asset Provenance

All 3D wardrobe outfits, celestial accessories, and fantasy weapons in this directory are freely licensed for commercial and open-source distribution:

## Heroine Character Model (`../aeloria_hero.glb`)
- **`aeloria_hero.glb`** — High-craft studio anime head, sparkling jewel eyes, sculpted eyelashes, blush, and layered blonde-to-rose hair with emerald bow converted from **Victoria Rubin** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed) via `assets_src/wardrobe/pack_hero.go` (25-bone rig with SpringBone hair/skirt chains, 16 merged draw calls).

## Fantasy Outfits (`outfit_*.glb`)
Assembled and fitted to `aeloria_hero.glb`'s 25-bone VRoid humanoid rig using `kiln assemble` (`hideMaterials`, `-exclude`) and `assets_src/wardrobe/pack_outfit.go`:

- **`outfit_royal.glb`** — Clothing & body-stocking mesh extracted from **Victoria Rubin** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_tide.glb`** — Clothing & cyber-fantasy tunic mesh extracted from **Vita** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_starfall.glb`** — Clothing & botanical gothic gown mesh extracted from **Darkness Shibu** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_verdant.glb`** — Clothing & forest ranger apron dress + laced boots extracted from **Vivi** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_sakura.glb`** — Clothing & pastel academy cardigan-skirt dress extracted from **Sendagaya Shibu** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_shino.glb`** — Clothing & academy sailor ribbon dress extracted from **Sendagaya Shino** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).

## Fantasy Weapons & Offhands (`weapon_*.glb`, `offhand_*.glb`)
Hand-painted stylized 3D RPG weapons and offhands packed via `kiln assemble` from **KayKit Character Pack: Adventurers 1.0** (`KayKit-Game-Assets/KayKit-Character-Pack-Adventures-1.0`, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed):
- `weapon_sword.glb` (`sword_1handed.gltf`), `weapon_astral.glb` (`sword_2handed_color.gltf`), `weapon_frost.glb` (`sword_2handed.gltf`), `weapon_staff.glb` (`staff.gltf`), `weapon_hammer.glb` (`axe_2handed.gltf`), `weapon_bow.glb` (`crossbow_2handed.gltf`), `weapon_dagger.glb` (`dagger.gltf`), `weapon_wand.glb` (`wand.gltf`), `weapon_axe1h.glb` (`axe_1handed.gltf`), `weapon_handbow.glb` (`crossbow_1handed.gltf`).
- `offhand_round.glb` (`shield_round_color.gltf`), `offhand_badge.glb` (`shield_badge_color.gltf`), `offhand_grimoire.glb` (`spellbook_open.gltf`), `offhand_spikes.glb` (`shield_spikes_color.gltf`), `offhand_square.glb` (`shield_square_color.gltf`), `offhand_codex.glb` (`spellbook_closed.gltf`), `offhand_barbarian.glb` (`shield_round_barbarian.gltf`).

## Celestial & Armor Accessories (`hero_accessories.glb`)
Original parametric CAD hair accessories (star-blossom ribbon hairpin, twin feather wing hair clips, velvet crescent headband, oversized side ribbon bow, cat-ear lace headband), backpieces (celestial halo, seraphic 6-feather wings, grand dress waist bow), sculpted pauldrons, jeweled waist belt, twin bracers/gauntlet cuffs, knee greaves, winged boot crests, and collarbone amulet authored for Aether Game in `assets_src/wardrobe/` and compiled via `kiln cad` / `kiln assemble`.
