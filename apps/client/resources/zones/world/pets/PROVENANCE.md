# Aether Pet, Hunter Beast & Combat Summon Provenance

These models are not embedded in the client: they are NSGo resources the client downloads with the world zone after login (`apps/client/scene_loader.go`).

Nine of the ten models in this directory are original to this repository: each is compiled by `kiln sculpt` from the SDF source `assets_src/pets/<name>.sculpt.yaml`, with the flags on that file's first line (`# kiln-flags: ...`). `make build-models` rebuilds them, and a rerun leaves every file byte-identical. No external model, texture or reference art is used.

1. **`pet_fox.glb`** (*星光幼狐*) — fox kit with a plume tail.
2. **`pet_owl.glb`** (*苍风灵枭*) — round wind owl.
3. **`pet_cub.glb`** (*冰晶小熊*, and scaled up as *岩甲巨熊*) — bear cub; its near-white coat takes the client's per-pet tints.
4. **`pet_dragon.glb`** (*炽焰雏龙*) — hatchling dragon.
5. **`pet_lotus.glb`** (*翡翠花灵*) — lotus sprite on lily pads.
6. **`pet_wisp.glb`** (*虚空星灵*) — floating star wisp.
7. **`beast_panther.glb`** (*星陨幽豹*) — prowling panther.
8. **`summon_elemental.glb`** (*星穹水元素*) — water elemental, light neutral grey so the in-engine azure tint reads cleanly.
9. **`summon_turret.glb`** (*奥术机枪炮台*) — arcane auto-turret on a tripod base.

The one exception, the only shipped model without a Kiln source or a committed packer (the allowlist in `apps/client/model_provenance_test.go`):

10. **`summon_totem.glb`** (*圣泉治疗图腾*) — *"Highmountain Tauren Shaman Totem"* by [Batuhan13](https://sketchfab.com/Batuhan13) (`objaverse:2c2d163a385b479b97d09f8daf0bf564`), CC-BY-4.0, fetched via `kiln assets` from Objaverse (ODC-By 1.0) / Sketchfab and normalized with `assets_src/mounts/pack_mount.go`.

Additionally:
- *霜牙战狼* reuses `apps/client/assets/models/mounts/mount_wolf.glb` with a frost tint and the live skeletal quadruped stride animation.
- *风翼猎隼* reuses `apps/client/assets/models/mounts/mount_phoenix.glb` with an emerald-gold wind tint and the live skeletal wing-flap animation.
- *暗影女武神* uses `apps/client/assets/models/boss_astral.glb` with dark-violet wings and a golden halo.
