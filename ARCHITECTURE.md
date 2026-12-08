# Architecture

## Overview

Aether follows a strict server-authoritative architecture from day one while keeping solo iteration instant: running `apps/client` without `-ws` embeds the exact same `pkg/server.Server` and `pkg/sim.World` in-process over `netplay.LoopbackHub`, with optional AI companions filling missing Tank/Healer/DPS roles.

```text
+--------------------------------------+     +------------------------------------+
|       apps/client (NSGo App)         |     |    cmd/server (Dedicated Server)   |
|  3D Toon Renderer + 3D Combat VFX    |     |  WebSocket (:8443) + UDP (:8444)   |
|  Snapshot Interpolation + MMO HUD    |     |  HTTP /healthz /readyz /metrics    |
+------------------+-------------------+     +-----------------+------------------+
                   |                                           |
                   v                                           v
+--------------------------------------+     +------------------------------------+
|     pkg/client (Session Layer)       |     |   pkg/server (gameserver.Host)     |
|  Join handshake, Input seq, Lerp     |<--->|  Room routing, Guard, Runner       |
+--------------------------------------+     +-----------------+------------------+
         Loopback | WebSocket | UDP                            |
                                                               v
                                             +------------------------------------+
                                             |   pkg/sim (Authoritative World)    |
                                             |  30 Hz Step · Threat · 2-Phase AI  |
                                             |  Interrupt · Dispel · Stack Soak   |
                                             |  AI Trinity Bots (Tank/Heal/DPS)   |
                                             +-----------------+------------------+
                                                               |
                                                               v
                                             +------------------------------------+
                                             |    data/ (Embedded YAML Tables)    |
                                             |  stats.yaml · abilities.yaml · cls |
                                             +------------------------------------+
```

## Key Subsystems

1. **`data/`**: Embedded YAML data parsed through NSGo Game's `pkg/stats` (v2), `pkg/ability` (v2), `pkg/inventory` (v1 items + v1 `recipes.yaml`), `pkg/loot` (v1), and `pkg/quest` (v1), plus `classes.yaml` and `encounters.yaml` defining 12 role-specific skills across Tank (`Vanguard`), Healer (`Cleric`), and DPS (`Arcanist`) and two dungeon wings.
2. **`pkg/progression/`**: Character profiles tracking Level/XP, 16-slot bag & 3-slot equipment (`weapon`/`armor`/`trinket`), `Aether Shard` crafting recipes (`inventory.Book.Craft`), pity-protected 5★ boss drops, auto-chaining dungeon quests, combat stat bonuses, and `MemoryStore` / atomic `FileStore` persistence.
3. **`pkg/protocol/`**: Little-endian binary codec covering `Join`, `Welcome`, `Input`, `Snapshot` (Hub/Dungeon zone, multi-wing Boss & Frost Crystal Adds, interruptible/exposed/shielded flags, avoid/stack floor telegraphs, party stats, and `CombatEvent` stream), `Command` (auto-equip, slot equip, zone travel, shard crafting), `ProfileUpdate`, and room-scoped `ChatMessage`.
4. **`pkg/sim/`**: Deterministic fixed-step simulation (`30 Hz`) running Sanctuary Hub dual-portal travel, `HubAOI` spatial interest (`netplay.GridInterest`), party chat & `/roll`, shard crafting, role-specific abilities scaled by gear power, taunt threat overrides, smart/targeted ally healing, `RemoveEffectsByTag` curse dispels, cast interrupts, Phase 1/2 multi-wing Boss & Add mechanics, victory loot & quest rewards, and automatic AI trinity companions (`pkg/sim/bots.go`).
5. **`pkg/server/`**: Wraps `pkg/online/gameserver.Host` with tagged room matchmaking (`-room`), quick join, rate guard, persistent `progression.Store` integration, room chat broadcast, and per-room `sim.World` isolation.
6. **`pkg/sfx/`**: Pure-Go 16-bit mono WAV procedural combat SFX synthesizer (hit impact, heal shimmer, interrupt clang, dispel chime, taunt warhorn, phase boom, loot/craft fanfare) played via `pkg/sound.Mixer` with zero external audio assets.
7. **`pkg/toonchar/`**: Skinned cel-shaded character pipeline (`@group(3)` `GPUSkinPalette` + `SkinnedToonWGSL` / `SkinnedToonOutlineWGSL`, tracked upstream at [nsgo-dev/nsgo-game#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636)), procedural anime 1D ramp & face SDF shadow maps, 16-bone character rigs, and `anim3d.SpringBones` hair twin-tail & cape physics.
8. **`apps/client/`**: Combines `gpu.View` + `pkg/render3d.ToonRenderer` + `pkg/toonchar.Renderer` + `pkg/render3d.SkyboxPipeline` + `pkg/sfx.Bank` with a live 3D Character-Select Lobby (turntable anime preview, class selector, name/room/`-ws` fields) and native NSGo MMO HUD (party frames, quest tracker, character/bag drawer `B`, shard forging `K`, auto-equip `G`, hub/dungeon/wing switching `H`/`J`, Party Chat & `/roll` on `Enter`, boss & add frames, combat feed, and dynamic per-class 1–4 cooldown bars).

## Next Planned Milestones

- **glTF Character Import & Upstream Convergence**: Swap `pkg/toonchar`'s custom WGSL pipelines onto `nsgo-dev/game/pkg/render3d` once [#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636) lands, and add glTF anime character loading (`pkg/gltf` + `anim3d.SpringBonesFromGLTF`).
- **Large Open-World Zones**: Connect `HubAOI` spatial filtering to `pkg/world3d` streaming terrain chunks and cross-server realm routing for 100+ player shared hubs.
