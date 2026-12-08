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

1. **`data/`**: Embedded YAML data parsed through NSGo Game's `pkg/stats` (v2) and `pkg/ability` (v2), plus `classes.yaml` defining 12 role-specific skills across Tank (`Vanguard`), Healer (`Cleric`), and DPS (`Arcanist`).
2. **`pkg/protocol/`**: Little-endian binary codec covering `Join`, `Welcome`, `Input` (including friendly `AllyTarget` and restart), `Snapshot` (2-phase Boss, interruptible/exposed flags, avoid/stack floor telegraphs, party stats, and short-lived `CombatEvent` stream).
3. **`pkg/sim/`**: Deterministic fixed-step simulation (`30 Hz`) running role-specific abilities, taunt threat overrides, smart/targeted ally healing, `RemoveEffectsByTag` curse dispels, cast interrupts applying `boss-exposed`, Phase 1/2 Boss encounter mechanics (`Solar Nova` avoid circle, interruptible `Void Bolt` + `Abyssal Curse`, Phase 2 `Aether Convergence` stack-share marker), victory/wipe lifecycle, and automatic AI trinity companions (`pkg/sim/bots.go`) that seamlessly yield to joining human players.
4. **`pkg/server/`**: Wraps `pkg/online/gameserver.Host` with tagged room matchmaking (`-room`), quick join, rate guard, and per-room `sim.World` isolation.
5. **`apps/client/`**: Combines `gpu.View` + `pkg/render3d.ToonRenderer` (3-band cel shading, specular, Fresnel rim, screen-space smooth-normal outlines, role silhouettes, avoid/stack telegraphs, and 3D skill VFX) with native NSGo Views for party frames, interruptible boss cast bar, combat feed, and dynamic per-class 1–4 cooldown action bars.

## Next Planned Milestones

- **Skinned Toon Pipeline**: Add `ToonSkinnedWGSL` (binding `GPUSkinPalette` at `@group(3)`) and face SDF shadow maps in `nsgo-dev/game/pkg/render3d`, then import glTF anime characters with `pkg/anim3d/springbones.go`.
- **World Sync & Progression**: Adopt `pkg/online/netplay/worldsync`, add equipment loot drops (`pkg/loot` + `pkg/inventory`), quest progression (`pkg/quest`), and SQLite/Postgres character persistence.
- **Shared Hub & Open Zones**: Integrate `pkg/online/netplay` `GridInterest` AOI for shared hub towns and `pkg/world3d` streaming terrain.
