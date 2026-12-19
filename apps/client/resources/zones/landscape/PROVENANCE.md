# Aether landscape assets

## District relief

The Kiln CAD generator in `assets_src/architecture.py` produces the models in `relief/` during `make build-field`. Each kit has a middle-distance layer and a `_fine.glb` layer that adds small details up close. The client downloads both layers with this zone and places them on the embedded buildings.

## Painted sheets

These sheets are not embedded in the client: they are NSGo resources the client downloads with the landscape zone once the login screen is up (`apps/client/scene_loader.go`). Until they arrive the renderer paints flat placeholder colours of the same size and then uploads the sheets into the same textures (`apps/client/landscape.go`).

The first three sheets are new images made for Aether in #11, generated from text prompts with the image generation tool of the coding agent that built that change.

- `ground.jpg`: a 3x3 grid of nine seamless terrain finishes. The generated 1254x1254 PNG was re-encoded as a JPEG (quality 94, 4:4:4 chroma) with ImageMagick.
- `craft.jpg`: a 3x3 grid of nine seamless building finishes. Re-encoded the same way.
- `leaf.png`: a 3x3 grid of nine foliage clusters on a transparent background, used as alpha-cutout leaf cards. It is the generated RGBA PNG, unchanged.
- `landmarks.png` was generated for Aether from a text prompt with the image generation tool. Its rows contain a falcon mural, sandstone and verdigris, then limewash, terracotta and walnut, then canvas, indigo wood and red cloth. The two towers mirror the same falcon toward the doorway.

`apps/client/landscape.go` reads each of the material sheets above as a 3x3 grid of 418-pixel cells and keeps the central 400 pixels of each cell; every sheet must stay 1254x1254.

## Tide sanctuary

`tides.jpg` is an original top-down floor mosaic generated from a text prompt with the coding agent's image generation tool. The design combines slate pavers, a compass rose and a wave border. The full 1254 px square maps onto the arena disc. It ships with the landscape download.

## Dungeon floors

`floor_frost.jpg` and `floor_astral.jpg` are the Frostspire and Astral dungeon floor mosaics, part of the original illustrations described in `THIRD_PARTY_NOTICES.md`. They ship with the landscape download rather than with the client.
