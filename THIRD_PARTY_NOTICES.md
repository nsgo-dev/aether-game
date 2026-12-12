# Third-Party Notices

Aether's own source code is licensed under the Apache License 2.0 (see `LICENSE`). The client embeds third-party assets under their own licenses, listed below. Per-directory details and the packing scripts are recorded in the `PROVENANCE.md` file next to each asset group.

## Creative Commons Attribution 4.0 (CC BY 4.0)

License text: https://creativecommons.org/licenses/by/4.0/

These models were obtained via Objaverse (dataset under ODC-By 1.0) from Sketchfab. They were modified for Aether: reoriented to +Z, grounded and centered, decimated, baseColor textures downscaled, and some recolored or tinted in-engine (`assets_src/mounts/pack_mount.go`). Their use here does not imply endorsement by the authors.

### Mounts (`apps/client/assets/models/mounts/`)

| File | Work | Author | Source |
|---|---|---|---|
| `mount_steed.glb` | "Armored Horse" | naminoff (https://sketchfab.com/naminoff) | `objaverse:98c3f1c40a6b422dba76bf5403e0a3d8` |
| `mount_wolf.glb` | "Alpha wolf" | PrinceAli (https://sketchfab.com/PrinceAli) | `objaverse:eabfb1220f3d4c4c88f3216bcf3d3bd0` |
| `mount_broom.glb` | "CT4012 Witchs Broom Stick, vehicle Design" | JordanBrayne (https://sketchfab.com/JordanBrayne) | `objaverse:0c6ec6e488b147349f6e1da7a316174d` |
| `mount_sword.glb` | "Fantasy Greatsword pbr" | MarcHoogkamp (https://sketchfab.com/MarcHoogkamp) | `objaverse:4cbd365f08054b8eb25ea667963abb23` |
| `mount_phoenix.glb` | "phoenix bird" | NORBERTO-3D (https://sketchfab.com/norberto3d) | `objaverse:844ba0cf144a413ea92c779f18912042` |

### Pets, hunter beasts and summons (`apps/client/assets/models/pets/`)

| File | Work | Author | Source |
|---|---|---|---|
| `pet_fox.glb` | "Low Poly Fox Model" | par0xysmArt (https://sketchfab.com/par0xysmArt) | `objaverse:7282c3e80999432abf39faec737c234b` |
| `pet_owl.glb` | "Red Eagle [bird model]" | zoracalyx (https://sketchfab.com/zoracalyx) | `objaverse:f39aba52e20347b5868ae137dd9c85eb` |
| `pet_cub.glb` | "Polar bear" | Gatotron (https://sketchfab.com/Gatotron) | `objaverse:53720baedd98448a8c71395a0a23cc5d` |
| `pet_dragon.glb` | "Baby Dragon Character" | xeratdragons (https://sketchfab.com/xeratdragons) | `objaverse:4b5e7f88645f4c0aa282d5c8f1c8b9d8` |
| `pet_lotus.glb` | "Hand Painted Lotus Plant" | Sarath K (https://sketchfab.com/sarathk) | `objaverse:aeceb2d45fb84a69a394363d437c20d7` |
| `pet_wisp.glb` | "Friendly Ghost" | LunarStrawberry (https://sketchfab.com/LunarStrawberry) | `objaverse:22cc9cdbaafc4f5fa00b482d55e079b3` |
| `beast_panther.glb` | "Leopard001-attack03" | opiats (https://sketchfab.com/opiats) | `objaverse:0d9cce56f413419fbf01b691f6bf4dfa` |
| `summon_elemental.glb` | "Desert Rock Elemental" | Tramicful (https://sketchfab.com/Tramicful) | `objaverse:ffcfbc6d0a3c479a97b928c47f4b861a` |
| `summon_turret.glb` | "Sentry Turret - 'Darwin' Auto Cannon" | seangorman (https://sketchfab.com/seangorman) | `objaverse:17840b0ce9754d78b0610e525a7a7ef5` |
| `summon_totem.glb` | "Highmountain Tauren Shaman Totem" | Batuhan13 (https://sketchfab.com/Batuhan13) | `objaverse:2c2d163a385b479b97d09f8daf0bf564` |

`pet_dragon.glb` is also drawn, recolored and scaled up, as the Dragonfrost World Boss.

## CC0 1.0 Universal (public domain dedication)

No attribution is required; credited as a courtesy.

- World architecture and nature (`apps/client/assets/models/world/`): KayKit Medieval Hexagon Pack 1.0 and KayKit Dungeon Remastered 1.0 by Kay Lousberg; Stylized Nature MegaKit by Quaternius.
- Hero model and outfits (`apps/client/assets/models/aeloria_hero.glb`, `apps/client/assets/models/wardrobe/outfit_*.glb`): derived from the Pixiv VRoid Project sample models Victoria Rubin, Vita, Darkness Shibu, Vivi, Sendagaya Shibu and Sendagaya Shino, recorded as CC0 in `apps/client/assets/models/wardrobe/PROVENANCE.md`.
- Animation (`apps/client/assets/anims/vrm_mocap.bin`): retargeted from the Quaternius Universal Animation Library.

## Original to this project

- Kiln CAD models authored in `assets_src/field.py` (bosses, glider and field models), Kiln sculpts in `assets_src/*.sculpt.yaml` (slime, tree canopy, cloud and mountain ridge), and the weapons, offhands and accessories under `apps/client/assets/models/wardrobe/` authored in `assets_src/wardrobe/`.
- All sound effects and music, synthesized at runtime by `pkg/sfx`.

## Illustration and interface artwork

The current 139 JPEGs under `apps/client/assets/art/` are new illustrations for Aether. They comprise 93 inventory objects, 18 skill emblems, six class portraits, eight challenge medallions, four bags, the default equipment symbol, four terrain and building materials, three floor mosaics and a sky panorama. The item illustrations reference the game's equipment designs. The earlier JPEGs of undocumented origin from `5503db7` through `a855d51` are not included in this set.

The winged compass crest is drawn in `apps/client/assets/logo.svg`. The launcher icon is rasterized from the same vector source.
