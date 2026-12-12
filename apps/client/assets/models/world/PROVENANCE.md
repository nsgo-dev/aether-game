# Aether world

Twelve structures, trees and landmarks (`world_castle`, `world_cottage`, `world_tavern`, `world_windmill`, `world_well`, `world_pillar`, `world_arch`, `world_torch`, `world_chest`, `world_tree_green`, `world_tree_sakura`, `world_bush`) are original designs built from the Kiln CAD sections in `assets_src/sanctuary.py`. Run `make build-sanctuary` to rebuild the static geometry, colour maps and metallic/roughness palettes. Models use metres with +Y up and +Z forward.

The nine biome signature props are original too: each is compiled by `kiln sculpt` from the SDF source `assets_src/world/<name>.sculpt.yaml`, with the flags on that file's first line (`# kiln-flags: ...`); `make build-models` rebuilds them, and a rerun leaves every file byte-identical. Their baked base-colour textures come from the sculpts' own materials.

| Model | Notes |
| --- | --- |
| `world_frost_spire.glb` | Dragonfrost prop: tapering ice crystals leaning out of a snow-capped boulder |
| `world_frost_pine.glb` | Dragonfrost prop: snow-laden conifer; the `leaves` material enables the client's wind sway |
| `world_frost_cairn.glb` | Dragonfrost prop: stacked waymarker cairn with a rune tablet and icicles |
| `world_amber_hoodoo.glb` | Amber Canyon prop: banded sandstone hoodoo with a capstone |
| `world_amber_shrub.glb` | Amber Canyon prop: dry desert shrub; the `bush` material enables the client's wind sway |
| `world_amber_obelisk.glb` | Amber Canyon prop: weathered carved obelisk on a stepped plinth |
| `world_wet_reeds.glb` | Emerald Wetlands prop: reed and cattail clump; the `bush` material enables the client's wind sway |
| `world_wet_lilypad.glb` | Emerald Wetlands prop: floating lily pads with a flower, placed on water surfaces |
| `world_wet_stilt_hut.glb` | Emerald Wetlands prop: reed-walled stilt hut with a thatch roof, deck and ladder |

No external model, texture or reference art is used. `apps/client/model_provenance_test.go` fails when a model here has neither a sculpt source nor a generator, or a sculpt source has no model.
