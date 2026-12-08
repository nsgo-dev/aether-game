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

1. **`data/`**: Embedded YAML data parsed through NSGo Game's `pkg/stats` (v2), `pkg/ability` (v2), `pkg/inventory` (v1 items + v1 `recipes.yaml` with 5 recipes), `pkg/loot` (v1 with 3 boss tables & 4-clear hard pity), and `pkg/quest` (v1 with 6 quests), plus `classes.yaml` (12 role-specific skills across Tank/Healer/DPS) and `encounters.yaml` (3 dungeon wings: `Aether Spire`, `Frostspire Sanctum`, `Astral Citadel`).
2. **`pkg/progression/`**: Character profiles tracking Level/XP, 16-slot bag & 3-slot equipment (`weapon`/`armor`/`trinket`), `Aether Shard` crafting recipes (`inventory.Book.Craft`), pity-protected 5★ boss drops, auto-chaining dungeon quests, combat stat bonuses, and `MemoryStore` / atomic `FileStore` persistence (automatically wired to the OS user config directory for desktop solo play).
3. **`pkg/protocol/`**: Little-endian binary codec covering `Join`, `Welcome`, `Input`, `Snapshot` (Hub/Dungeon zone, 3-wing Boss & Frost Crystal / Astral Orb Adds, interruptible/exposed/shielded flags, avoid/stack floor telegraphs, party stats, and `CombatEvent` stream), `Command` (auto-equip, slot equip, zone travel, shard crafting), `ProfileUpdate`, and room-scoped `ChatMessage`.
4. **`pkg/sim/`**: Deterministic fixed-step simulation (`30 Hz`) running Sanctuary Hub triple-portal travel & town NPC coordinates, `HubAOI` spatial interest (`netplay.GridInterest`), party chat & `/roll`, shard crafting, role-specific abilities scaled by gear power, taunt threat overrides, smart/targeted ally healing, `RemoveEffectsByTag` curse dispels, cast interrupts, Phase 1/2 3-wing Boss & Add mechanics, victory loot & quest rewards, and automatic AI trinity companions (`pkg/sim/bots.go`).
5. **`pkg/server/`**: Wraps `pkg/online/gameserver.Host` with tagged room matchmaking (`-room`), quick join, rate guard, persistent `progression.Store` integration, room chat broadcast, and per-room `sim.World` isolation.
6. **`pkg/sfx/`**: Pure-Go 16-bit mono WAV procedural combat SFX and seamless looping zone BGM (Hub Lydian harp + Dungeon orchestral ostinato) played via `pkg/sound.Mixer` with zero external audio assets.
7. **`pkg/toonchar/`**: Skinned cel-shaded character pipeline (`@group(3)` `GPUSkinPalette` + `SkinnedToonWGSL` / `SkinnedToonOutlineWGSL`, tracked upstream at [nsgo-dev/nsgo-game#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636)), procedural anime 1D ramp & face SDF shadow maps, 16-bone character rigs, and `anim3d.SpringBones` hair twin-tail & cape physics.
8. **`apps/client/`**: Maximized Chinese-first GUI with custom Aether star-crest vector logo (`assets/logo.svg` + `assets/Icon.png`), live 3D Character-Select Lobby, full orbit/pitch/zoom camera, real-time `core.Canvas` circular radar minimap (`M`), graphical Character / 3-slot Equipment / 4×4 16-slot Bag & 5-recipe Shard Forge modal (`B`), interactive 6-quest Quest Log (`L`) + compact tracker, interactive Hub Forgemaster & Quest Keeper anime NPCs (`E`), graphical Party/Boss/Player fill bars, clickable skill slots & system dock, and Party Chat `/roll` (`Enter`).

## Next Planned Milestones

- **glTF Character Import & Upstream Convergence**: Swap `pkg/toonchar`'s custom WGSL pipelines onto `nsgo-dev/game/pkg/render3d` once [#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636) lands, and add glTF anime character loading (`pkg/gltf` + `anim3d.SpringBonesFromGLTF`).
- **Large Open-World Zones**: Connect `HubAOI` spatial filtering to `pkg/world3d` streaming terrain chunks and cross-server realm routing for 100+ player shared hubs.
