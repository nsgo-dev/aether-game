# Aether Wardrobe 3D Asset Provenance

All 3D wardrobe outfits, celestial accessories, and fantasy weapons in this directory are freely licensed for commercial and open-source distribution:

## Heroine Character Model (`aeloria_hero.glb`, in `apps/client/resources/zones/hero/`, downloaded with the hero zone)
- **`aeloria_hero.glb`** — High-craft studio anime head, sparkling jewel eyes, sculpted eyelashes, blush, and layered blonde-to-rose hair with emerald bow converted from **Victoria Rubin** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed) via `assets_src/wardrobe/pack_hero.go` (25-bone rig with SpringBone hair/skirt chains, 16 merged draw calls).

The new iris and embroidered dress artwork uses the original UVs and opacity masks. The source skeleton, expression bindings and joint weights are unchanged.

## Fantasy Outfits (`outfit_*.glb`, in `apps/client/resources/zones/lobby/wardrobe/`, downloaded with the lobby zone after login)
Assembled and fitted to `aeloria_hero.glb`'s 25-bone VRoid humanoid rig using `kiln assemble` (`hideMaterials`, `-exclude`) and `assets_src/wardrobe/pack_outfit.go`:

- **`outfit_royal.glb`** — Clothing & body-stocking mesh extracted from **Victoria Rubin** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_tide.glb`** — Clothing & cyber-fantasy tunic mesh extracted from **Vita** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_starfall.glb`** — Clothing & botanical gothic gown mesh extracted from **Darkness Shibu** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_verdant.glb`** — Clothing & forest ranger apron dress + laced boots extracted from **Vivi** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_sakura.glb`** — Clothing & pastel academy cardigan-skirt dress extracted from **Sendagaya Shibu** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).
- **`outfit_shino.glb`** — Clothing & academy sailor ribbon dress extracted from **Sendagaya Shino** (official Pixiv VRoid Project sample model, license: **CC0 1.0 Universal / Public Domain**, commercial use allowed).

- **`outfit_wayfinder.glb`** (星径游侠) — Original Aether design. The body and costume were modelled with Blender scripts, the cloth was painted by projecting `gpt-image-2` paint-overs of our own renders (`assets_src/concepts/wayfinder/`, prompts in `provenance.yaml`) with `kiln project`, and `assets_src/wardrobe/wayfinder/build_outfit.py` (`make pack-wayfinder`) refits it onto `aeloria_hero.glb`'s rig.

Aether repaints the outfit UVs with cobalt and ivory compass embroidery, emerald vine borders, plum moonflowers, teal filigree, red blossoms and a winged academy star. The original clothing silhouettes and alpha masks are retained.

## Fantasy Weapons & Offhands (`weapon_*.glb`, `offhand_*.glb`)
Original high-craft multi-material cel-shaded anime-style 3D RPG weapons, ornate enameled shields, and illuminated grimoires authored in `assets_src/wardrobe/` and compiled with UV unwrapping + Loop subdivision & Taubin smoothing via `kiln cad -unwrap-uv` and `kiln mesh -subdivide 1 -smooth 1`:
- `weapon_sword.glb`, `weapon_astral.glb`, `weapon_frost.glb`, `weapon_staff.glb`, `weapon_hammer.glb`, `weapon_bow.glb`, `weapon_dagger.glb`, `weapon_wand.glb`, `weapon_axe1h.glb`, `weapon_handbow.glb`.
- `offhand_round.glb`, `offhand_badge.glb`, `offhand_grimoire.glb`, `offhand_spikes.glb`, `offhand_square.glb`, `offhand_codex.glb`, `offhand_barbarian.glb`.

## Celestial & Armor Accessories (`hero_accessories.glb`)
Original parametric CAD hair accessories (star-blossom ribbon hairpin, twin feather wing hair clips, velvet crescent headband, oversized side ribbon bow, cat-ear lace headband), backpieces (celestial halo, seraphic 6-feather wings, grand dress waist bow), sculpted pauldrons, jeweled waist belt, twin bracers/gauntlet cuffs, knee greaves, winged boot crests, and collarbone amulet authored for Aether Game in `assets_src/wardrobe/`, compiled via `kiln cad` / `kiln assemble`, and Loop-subdivided + Taubin-smoothed + UV-unwrapped via `kiln mesh -subdivide 1 -smooth 2 -unwrap-uv`.
