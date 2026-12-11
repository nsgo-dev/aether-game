# Aether 3D Mount Assets Provenance

Mounts 1 to 5 in this directory are artist-modeled **CC-BY-4.0** assets fetched via `kiln assets` from Objaverse (ODC-By 1.0) / Sketchfab and normalized (oriented to `+Z`, grounded `minY=0`, centered `XZ=0`, baseColor textures downscaled to 512px PNG) via `assets_src/mounts/pack_mount.go`:

1. **`mount_steed.glb`** — *"Armored Horse"* by [naminoff](https://sketchfab.com/naminoff) (`objaverse:98c3f1c40a6b422dba76bf5403e0a3d8`), CC-BY-4.0.
2. **`mount_wolf.glb`** — *"Alpha wolf"* by [PrinceAli](https://sketchfab.com/PrinceAli) (`objaverse:eabfb1220f3d4c4c88f3216bcf3d3bd0`), CC-BY-4.0.
3. **`mount_broom.glb`** — *"CT4012 Witchs Broom Stick, vehicle Design"* by [JordanBrayne](https://sketchfab.com/JordanBrayne) (`objaverse:0c6ec6e488b147349f6e1da7a316174d`), CC-BY-4.0 (stylized wood/straw/violet/gold material palette applied during packing).
4. **`mount_sword.glb`** — *"Fantasy Greatsword pbr"* by [MarcHoogkamp](https://sketchfab.com/MarcHoogkamp) (`objaverse:4cbd365f08054b8eb25ea667963abb23`), CC-BY-4.0.
5. **`mount_phoenix.glb`** — *"phoenix bird"* by [NORBERTO-3D](https://sketchfab.com/norberto3d) (`objaverse:844ba0cf144a413ea92c779f18912042`), CC-BY-4.0.

Mount 6 is original to this repository:

6. **`mount_skyray.glb`** — the Frostwing Skyray, sculpted from the SDF source `assets_src/mounts/mount_skyray.sculpt.yaml` and compiled with `kiln sculpt -center -ground -smooth 3 -target-tris 1400 -unwrap-uv` (`make build-models`). No external model, texture or reference art.
