# Architecture

## Overview

Aether follows a strict server-authoritative architecture from day one while keeping single-player iteration instant: running `apps/client` without `-ws` embeds the exact same `pkg/server.Server` and `pkg/sim.World` in-process over `netplay.LoopbackHub`.

```text
+--------------------------------------+     +------------------------------------+
|       apps/client (NSGo App)         |     |    cmd/server (Dedicated Server)   |
|  3D Toon Renderer (render3d.Toon)    |     |  WebSocket (:8443) + UDP (:8444)   |
|  Native NSGo MMO HUD (party/boss/CD) |     |  HTTP /healthz /readyz /metrics    |
+------------------+-------------------+     +-----------------+------------------+
                   |                                           |
                   v                                           v
+--------------------------------------+     +------------------------------------+
|     pkg/client (Session Layer)       |     |   pkg/server (gameserver.Host)     |
|  Join handshake, Input seq, Snapshot |<--->|  Room routing, Guard, Runner       |
+--------------------------------------+     +-----------------+------------------+
         Loopback | WebSocket | UDP                            |
                                                               v
                                             +------------------------------------+
                                             |   pkg/sim (Authoritative World)    |
                                             |  Fixed 30 Hz step, Threat table    |
                                             |  ability + stats + tags + Boss AI  |
                                             +-----------------+------------------+
                                                               |
                                                               v
                                             +------------------------------------+
                                             |    data/ (Embedded YAML Tables)    |
                                             |  stats.yaml, abilities.yaml, class |
                                             +------------------------------------+
```

## Key Subsystems

1. **`data/`**: Embedded YAML data parsed through NSGo Game's `pkg/stats` (v2) and `pkg/ability` (v2), plus `classes.yaml` defining Tank (`Vanguard`), Healer (`Cleric`), and DPS (`Arcanist`) roles.
2. **`pkg/protocol/`**: Little-endian binary codec enforcing max string/player limits and rejecting NaN/Inf floats at the network boundary.
3. **`pkg/sim/`**: Deterministic fixed-step simulation (`30 Hz`) running player movement, cast-on-move interruption, ability cooldowns/casts/effects via `ability.Caster` and `stats.Sheet`, threat accumulation, boss chase/melee, and telegraphed `Solar Nova` AOE zones.
4. **`pkg/server/`**: Wraps `pkg/online/gameserver.Host` with tagged room matchmaking (`-room`) and quick join, isolating one `sim.World` goroutine per active dungeon room.
5. **`apps/client/`**: Combines `gpu.View` + `pkg/render3d.ToonRenderer` (3-band cel shading, specular, Fresnel rim, screen-space smooth-normal outlines) with native NSGo Views for party frames, boss cast bar, and 1-4 cooldown action bar.

## Next Planned Milestones

- **Skinned Toon Pipeline**: Add `ToonSkinnedWGSL` (binding `GPUSkinPalette` at `@group(3)`) and face SDF shadow maps in `nsgo-dev/game/pkg/render3d`, then wire glTF characters with `pkg/anim3d/springbones.go`.
- **Dungeon Encounter Depth**: Add `pkg/online/netplay/worldsync`, multi-phase boss scripts, interrupt/dispel tags, and healer friendly targeting.
- **Persistent Hub & Progression**: Integrate `pkg/online/netplay` `GridInterest` AOI for shared hub towns, `pkg/world3d` streaming terrain, and `pkg/inventory` / `pkg/loot` / `pkg/quest` persistence.
