# Aether mounts

Five rideable mounts (`mount_steed.glb`, `mount_wolf.glb`, `mount_broom.glb`, `mount_sword.glb`, `mount_phoenix.glb`) are original designs built from the Kiln CAD sections in `assets_src/sanctuary.py`. Run `make build-sanctuary` to rebuild the static geometry, colour maps and metallic/roughness palettes. Models use metres with +Y up and +Z forward.

`mount_skyray.glb`, the Frostwing Skyray World Boss mount, is compiled by `kiln sculpt` from the SDF source `assets_src/mounts/mount_skyray.sculpt.yaml`, with the flags on that file's first line (`# kiln-flags: ...`); `make build-models` rebuilds it.

No external model, texture or reference art is used. The client skins every mount procedurally by vertex position (`pkg/toonchar/mount_rig.go`), so the models carry no bones.

`assets_src/mounts/pack_mount.go` is the normalizer that earlier, third-party mounts went through; it is kept for packing any future externally sourced model, and none of the models here use it.
