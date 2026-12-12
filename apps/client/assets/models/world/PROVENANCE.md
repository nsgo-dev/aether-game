# Aether World Prop Provenance

Every model in this directory is original to this repository: each `world_<name>.glb` is compiled by `kiln sculpt` from the SDF source `assets_src/world/world_<name>.sculpt.yaml`, with the flags on that file's first line (`# kiln-flags: ...`). `make build-models` rebuilds all of them, and a rerun leaves every file byte-identical. No external model, texture or reference art is used; the baked base-colour textures come from the sculpts' own materials.

| Model | Source | Notes |
| --- | --- | --- |
| `world_castle.glb` | `world_castle.sculpt.yaml` | Keep, four round towers with cone roofs, crenellated curtain walls and gatehouse |
| `world_cottage.glb` | `world_cottage.sculpt.yaml` | Timber-framed cottage with gabled roof and chimney |
| `world_tavern.glb` | `world_tavern.sculpt.yaml` | Two-storey inn with hanging sign |
| `world_windmill.glb` | `world_windmill.sculpt.yaml` | Stone tower mill with cap, balcony and four cloth sails |
| `world_well.glb` | `world_well.sculpt.yaml` | Stone well with roof and winch |
| `world_pillar.glb` | `world_pillar.sculpt.yaml` | Fluted ruin column |
| `world_arch.glb` | `world_arch.sculpt.yaml` | Stone doorway arch |
| `world_torch.glb` | `world_torch.sculpt.yaml` | Wall torch with flame |
| `world_chest.glb` | `world_chest.sculpt.yaml` | Banded treasure chest |
| `world_tree_green.glb` | `world_tree_green.sculpt.yaml` | Broadleaf tree; the `leaves` material enables the client's alpha cut and wind sway |
| `world_tree_sakura.glb` | `world_tree_sakura.sculpt.yaml` | Blossom tree; the `blossom` material enables the client's alpha cut and wind sway |
| `world_bush.glb` | `world_bush.sculpt.yaml` | Flowering shrub (`bush` material) |
| `world_frost_spire.glb` | `world_frost_spire.sculpt.yaml` | Dragonfrost prop: tapering ice crystals leaning out of a snow-capped boulder |
| `world_frost_pine.glb` | `world_frost_pine.sculpt.yaml` | Dragonfrost prop: snow-laden conifer; the `leaves` material enables the client's wind sway |
| `world_frost_cairn.glb` | `world_frost_cairn.sculpt.yaml` | Dragonfrost prop: stacked waymarker cairn with a rune tablet and icicles |
| `world_amber_hoodoo.glb` | `world_amber_hoodoo.sculpt.yaml` | Amber Canyon prop: banded sandstone hoodoo with a capstone |
| `world_amber_shrub.glb` | `world_amber_shrub.sculpt.yaml` | Amber Canyon prop: dry desert shrub; the `bush` material enables the client's wind sway |
| `world_amber_obelisk.glb` | `world_amber_obelisk.sculpt.yaml` | Amber Canyon prop: weathered carved obelisk on a stepped plinth |
| `world_wet_reeds.glb` | `world_wet_reeds.sculpt.yaml` | Emerald Wetlands prop: reed and cattail clump; the `bush` material enables the client's wind sway |
| `world_wet_lilypad.glb` | `world_wet_lilypad.sculpt.yaml` | Emerald Wetlands prop: floating lily pads with a flower, placed on water surfaces |
| `world_wet_stilt_hut.glb` | `world_wet_stilt_hut.sculpt.yaml` | Emerald Wetlands prop: reed-walled stilt hut with a thatch roof, deck and ladder |

`apps/client/model_provenance_test.go` fails when a model here has no sculpt source, or a sculpt source has no model.
