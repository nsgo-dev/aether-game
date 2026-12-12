# VRM Humanoid Motion-Capture Animation Provenance

`vrm_mocap.bin` contains retargeted 18-bone VRM humanoid locomotion and combat clips (`idle`, `walk`, `jog`, `sprint`, `jump`, `cast`, `attack`, `death`) baked from **Quaternius Universal Animation Library** (`AnimationLibrary_Godot_Standard.gltf`, mirror: `J-Ponzo/gltf-universal-animation-library`), released under **CC0 1.0 Universal (Public Domain)** via `assets_src/anims/bake_mocap.go`.

The source pair is pinned at `J-Ponzo/gltf-universal-animation-library@e24c23cf2a1323488a3faa226ea7ea21f644b73e`. The bake adds Aether-specific breathing, head turns, arm silhouettes and torso follow-through on the eight clips. Root motion, lower-body keys, duration and loop timing are preserved. Supply the standard glTF alongside its binary buffer named `ual.bin` to `make bake-mocap IN=path/to/ual.gltf`.
