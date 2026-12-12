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

`apps/client/model_provenance_test.go` fails when a model here has no sculpt source, or a sculpt source has no model.
