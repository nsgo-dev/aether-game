# Kiln models

Every `.glb` model the client loads is built from a committed source under `assets_src/` with pinned tools, so any model can be rebuilt and reviewed. Output lands in `apps/client/assets/models/`, or in `apps/client/resources/zones/` for downloadable content, and the client decodes it with NSGo Game's pure-Go `pkg/gltf`.

## Sources

| Source | Builds | Command |
| --- | --- | --- |
| `field.py`, `districts.py` (standard-library Python CAD) | Field scenery, districts, field bosses, glider | `make build-field` |
| `sanctuary.py` | Town props, mounts, companions | `make build-sanctuary` |
| `*.sculpt.yaml` (SDF sculpts, per-file `# kiln-flags:` headers) | Enemies, raid bosses, biome props, the slime and tree canopy | `make build-models` |
| Wardrobe CAD sources | Wardrobe gear | `make build-wardrobe` |
| Go packers `pack_hero`, `pack_outfit`, or a Blender script | The VRM-rig hero and wardrobe outfits | `make pack-hero`, `make pack-outfit`, `make pack-wayfinder` |

`make build-models` runs every Kiln target, including the wardrobe, field and Sanctuary builds.

## Tool versions

- Build models only with the pinned Kiln (`KILN_VERSION` in the `Makefile`, installed into `bin/` by `make kiln-tool`).
- Bump Kiln in its own change and commit the rebuilt models with it.
- The hero and wardrobe outfits are skinned VRM-rig models that Kiln formats cannot express. They come from the Go packers or from a committed Blender script run with the pinned `BLENDER_VERSION`.
- For a packed model, commit the script, its inputs and the concept art under `assets_src/`, and list it in `vrmPackedModels` (`apps/client/model_provenance_test.go`). A rebuild must reproduce the committed `.glb`.

## Before authoring

Run `make install-kiln-skill` and read the `kiln` skill and `kiln spec sculpt` (or `cad`, `assembly`). Read these sections of Kiln's authoring guide (`docs/public/en/authoring.md` in `nsgo-dev/headless-kiln`): Crisp edges, Blend groups, Separate shells, Surface detail, Character detail and Common mistakes. Read a command's `-h` in full before its first use.

Start a creature or character from a concept turnaround (`kiln gen turnaround`, `kiln character`, or a drawn sheet). Keep it under `assets_src/concepts/<model>/` with its provenance sidecar, and check the model against it with `kiln reference` and `kiln compare`. The design must stay original (see [Naming](../../ARCHITECTURE.md#naming)).

## Quality bar

An enemy, boss, mount or companion must hold up next to the VRM hero at gameplay distance and in a sharp close-up. A stack of ellipsoids and capsules with colour patches does not pass.

- Use `detail` layers on large surfaces.
- Use `sharp: true` with `k: 0` for horns, claws, blades and armour plates.
- Use `surface: separate` groups for overlapping plates, feathers and membranes, and a small `colorBlend` at material seams.
- Size `resolution` so the finest feature spans at least two voxels. Reach the triangle budget with `-target-tris` plus baked maps, not by sculpting at a low resolution.
- Never use `-smooth` on hard-edged models.
- Bake multi-material models with `-color-texture` of at least 512.

## Shipping a model

1. `kiln check -budget desktop <model.glb>` passes.
2. `kiln views` shows every side.
3. A `kiln render -size 1200x1600 -ss 2` close-up and an in-game capture are reviewed at full resolution.
4. The PR shows those sharp renders before and after. Never judge or present a model from an upscaled crop.
