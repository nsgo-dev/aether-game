# Aether Mount Provenance

Every mount in this directory is original to this repository: each `mount_<name>.glb` is compiled by `kiln sculpt` from the SDF source `assets_src/mounts/mount_<name>.sculpt.yaml`, with the flags on that file's first line (`# kiln-flags: ...`). `make build-models` rebuilds all of them, and a rerun leaves every file byte-identical. No external model, texture or reference art is used.

1. **`mount_steed.glb`** — armoured riding horse with barding and saddle.
2. **`mount_wolf.glb`** — great wolf with saddle blanket.
3. **`mount_broom.glb`** — flying broom with bristle bundle and brass bands.
4. **`mount_sword.glb`** — ridable flying greatsword.
5. **`mount_phoenix.glb`** — flame bird with spread wings and tail plumes.
6. **`mount_skyray.glb`** — the Frostwing Skyray.

The steed and wolf sculpts use half-brightness base colours because `pkg/toonchar` multiplies those two mounts by a bright-boost factor when shading them. The client skins every mount procedurally by vertex position (`pkg/toonchar/mount_rig.go`), so the sculpts carry no bones.

`assets_src/mounts/pack_mount.go` is the normalizer that earlier, third-party mounts went through; it is kept for packing any future externally sourced model, and none of the models here use it.
