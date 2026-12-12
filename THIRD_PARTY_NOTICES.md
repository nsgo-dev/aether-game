# Third-Party Notices

Aether's own source code is licensed under the Apache License 2.0 (see `LICENSE`). The client embeds third-party assets under their own licenses, listed below. Per-directory details and the packing scripts are recorded in the `PROVENANCE.md` file next to each asset group.

## CC0 1.0 Universal (public domain dedication)

No attribution is required; credited as a courtesy.

- Hero model and outfits (`apps/client/assets/models/aeloria_hero.glb`, `apps/client/assets/models/wardrobe/outfit_*.glb`): derived from the Pixiv VRoid Project sample models Victoria Rubin, Vita, Darkness Shibu, Vivi, Sendagaya Shibu and Sendagaya Shino, recorded as CC0 in `apps/client/assets/models/wardrobe/PROVENANCE.md`.
- Animation (`apps/client/assets/anims/vrm_mocap.bin`): retargeted from the Quaternius Universal Animation Library.

## Original to this project

- The buildings, trees, mounts, pets, hunter panther and summons in the world, mounts and pets directories are original Kiln models authored in `assets_src/sanctuary.py`. The former third-party meshes have been replaced. Attribution for earlier versions remains in their respective Git revisions.

- Kiln CAD models authored in `assets_src/field.py` (bosses, glider and field models), Kiln sculpts in `assets_src/*.sculpt.yaml` (slime, tree canopy, cloud and mountain ridge), and the weapons, offhands and accessories under `apps/client/assets/models/wardrobe/` authored in `assets_src/wardrobe/`.
- All sound effects and music, synthesized at runtime by `pkg/sfx`.

## Illustration and interface artwork

The current 139 JPEGs under `apps/client/assets/art/` are new illustrations for Aether. They comprise 93 inventory objects, 18 skill emblems, six class portraits, eight challenge medallions, four bags, the default equipment symbol, four terrain and building materials, three floor mosaics and a sky panorama. The item illustrations reference the game's equipment designs. The earlier JPEGs of undocumented origin from `5503db7` through `a855d51` are not included in this set.

The winged compass crest is drawn in `apps/client/assets/logo.svg`. The launcher icon is rasterized from the same vector source.
