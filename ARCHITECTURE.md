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

1. **`data/`**: Embedded YAML & Yarn data parsed through NSGo Game's `pkg/stats` (v2), `pkg/ability` (v2), `pkg/inventory` (v1 items + v1 `recipes.yaml`), `pkg/loot` (v1 with 3 boss tables & 4-clear hard pity), `pkg/quest` (v1 with 6 quests), and `pkg/dialogue` (`npc.yarn` Yarn Spinner script), plus `classes.yaml` (12 skills), `encounters.yaml` (3 wings), `talents.yaml` (18 class talents), and `shop.yaml` (merchant catalog).
2. **`pkg/world/`**: Shared deterministic 640m × 640m four-biome `world3d.Heightmap` continent (`Windrise Plains`, `Dragonfrost Peaks`, `Amber Canyon`, `Emerald Wetlands`) used identically by both `pkg/sim` physics and `apps/client` 8×8 chunked terrain rendering, defining Sanctuary Town, 6 Anemo Wind Current updrafts, 8 Statues of The Seven / Teleport Waypoints, 16 Treasure Chests, 12 collectible Anemoculi, 4 Town NPCs, and 24 open-world roaming monster camps + 2 World Bosses.
3. **`pkg/progression/`**: Character profiles (schema v3) tracking Level/XP, Gold (`Mora`), 48-slot bag & 18-slot equipment + `+0..+10` enhancement, 18-node class talent trees, 6-slot active skill upgrades (`Lv.1..Lv.5`), consumable potions, merchant purchases, 16 chests / 8 waypoints / 12 Anemoculi (`+10` permanent Max Stamina each), guilds, friends, 5-player parties, shard crafting, pity-protected drops, auto-chaining quests, and `SQLStore` / `MemoryStore` persistence.
4. **`pkg/protocol/`**: Little-endian binary codec covering `Join`, `Welcome`, `Input` (6-slot skills / Jump / Glide / Dash / Potions / AllyTarget), `Snapshot` (3D position, Stamina, Elemental Energy `0..100`, 3-hit `ComboStep`, Difficulty, Elemental Auras, Boss/Adds/Wild Mobs, CombatEvent stream including `EventSkillBurst`), `Command` (equip, enhance, upgrade skill, talent, shop, craft, chest, waypoint teleport, difficulty, zone travel), `ProfileUpdate` (`OculiMask`, `SkillRanks`), `ChatMessage`, and `RoomList`.
5. **`pkg/sim/`**: Deterministic 30 Hz authoritative simulation running 640m 3D heightfield gravity/Jump/Wind-Gliding/Anemo Updrafts/Dodge-Dash i-frames, Stamina + Anemoculus scaling, 6-slot Genshin × WoW Skill System (3-hit normal combo finisher, Elemental AoE skills, 100-energy Elemental Bursts, Lv.1..Lv.5 skill rank scaling), 24 open-world monsters + 2 World Bosses, Genshin Elemental Reactions (`Melt`/`Overload`/`Superconduct`/`Swirl`) + Critical Hits, WoW Mythic+ difficulty scaling (`Normal`/`Heroic`/`Mythic`), 3-wing Boss & Add encounters, `HubAOI` spatial partitioning, slash commands (`/roll`/`/ready`/`/help`), and AI trinity companions.
6. **`pkg/server/`**: Wraps `pkg/online/gameserver.Host` with tagged room matchmaking, `MsgRoomList` server room browser, rate guard, persistent `progression.Store`, room chat broadcast, and live `HubAOI` (`netplay.GridInterest`) spatial snapshot filtering for large hub populations.
7. **`pkg/sfx/`**: Pure-Go 16-bit mono WAV procedural combat SFX (including Crit & Elemental Reaction bursts) and seamless looping zone BGM (Hub Lydian harp + Dungeon orchestral ostinato) played via `pkg/sound.Mixer`.
8. **`pkg/toonchar/`**: Stylized Genshin environment renderer (`EnvRenderer` with real-time 3×3 PCF directional shadow mapping via `render3d.ShadowWGSL`, aerial perspective distance fog, hemisphere sky/ground ambient, GPU vertex wind sway, soft Filmic tone mapping, and opaque/alpha/additive passes), skinned cel-shaded character pipeline (`@group(3)` `GPUSkinPalette` + `SkinnedToonWGSL` / `SkinnedToonOutlineWGSL`, tracked upstream at [nsgo-dev/nsgo-game#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636)), procedural anime 1D ramp & face SDF shadow maps, 6-part sculpted 16-bone anime character rigs with `anim3d.SpringBones` hair twin-tail & cape physics, and pure-Go custom `.glb` avatar loading (`LoadCustomAvatarGLB` via `-avatar`).
9. **`assets_src/` & Kiln `.glb` Pipeline**: Declarative SDF/Metaball sculpt sources (`boss_colossus.sculpt.yaml`, `boss_frost.sculpt.yaml`, `boss_astral.sculpt.yaml`, `slime.sculpt.yaml`, `tree_canopy.sculpt.yaml`, `glider.sculpt.yaml`) exported via `kiln sculpt` (`make build-models`) into watertight, smooth-normal, UV-unwrapped binary `.glb` assets under `apps/client/assets/models/` and decoded at runtime via NSGo Game's pure-Go `pkg/gltf`.
10. **`apps/client/`**: Maximized Chinese-first GUI with custom Aether star-crest vector logo (`assets/logo.svg` + `Icon.png`), embedded hand-painted Genshin art assets (`assets/art/`: cloud sky panorama, meadow grass, castle limestone, half-timbered cottages, terracotta roof tiles, 3 anime class portraits, RPG equipment/potion icons), real-time 3×3 PCF directional shadows (`render3d.DirectionalShadowMap`), optional `-avatar <file.glb>` custom glTF/VRM hero support, close-up 3D Character-Select Lobby, Mondstadt Sanctuary Town & Windrise Plains landmarks (half-timbered cottages, fountain, rotating windmill, street lanterns, stepped stone roads, Anemo Wind Current updrafts, Eastern Ancient Ruins colonnade, Emerald Lake wooden pier), LMB quick-attack + hit camera shake + 12-particle elemental bursts + Boss phase/reaction banners, `render3d.PostStack3D` (SSAO + Bloom), `render3d.TrailRenderer` additive 3D motion ribbons, 160m heightfield terrain + Kiln-sculpted Bosses/Slimes/Canopies/Gliders, 3D-projected world nameplates & floating combat numbers, WoW Target & Target-of-Target frames, circular Canvas radar minimap + full interactive World Map (`M`), graphical Character / Equipment / Enhancement / 16-slot Bag & Forge (`B`), Class Talent Tree (`N`), Quest Log (`L`), Merchant Shop, Yarn Spinner NPC Dialogue (`E`), Combat DPS/HPS Meter (`P`), Party Chat (`/roll`/`/ready`), and local persistent saves.

## Next Planned Milestones

- **glTF Character Import & Upstream Convergence**: Swap `pkg/toonchar`'s custom WGSL pipelines onto `nsgo-dev/game/pkg/render3d` once [#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636) lands, and add glTF anime character loading (`pkg/gltf` + `anim3d.SpringBonesFromGLTF`).
- **Large Open-World Zones**: Connect `HubAOI` spatial filtering to `pkg/world3d` streaming terrain chunks and cross-server realm routing for 100+ player shared hubs.
