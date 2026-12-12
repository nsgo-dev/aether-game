# Architecture

## Overview

Aether follows a strict server-authoritative architecture from day one while keeping solo iteration instant: running `apps/client` without `-ws` embeds the exact same `pkg/server.Server` and `pkg/sim.World` in-process over `netplay` loopback, with optional AI companions filling missing Tank/Healer/DPS roles. A dedicated server splits its population into open-world hub shards and per-party dungeon/raid instances that share one social layer, one live-ops hub, and one database.

```text
+--------------------------------------+     +------------------------------------------+
|       apps/client (NSGo App)         |     |      cmd/server (Dedicated Server)       |
|  3D Toon Renderer + 3D Combat VFX    |     |  WebSocket :8443 · UDP :8444             |
|  Login screen (pkg/auth client)      |     |  Account API :8445 (pkg/auth)            |
|  Snapshot Interpolation + MMO HUD    |     |  /healthz /readyz /metrics /admin/*      |
+------------------+-------------------+     +--------------------+---------------------+
                   |                                              |
                   v                                              v
+--------------------------------------+     +------------------------------------------+
|     pkg/client (Session Layer)       |     |      pkg/server (gameserver.Host)        |
|  Join handshake, Input seq, Lerp     |<--->|  Hub shards (-hub-size) · Instances      |
+--------------------------------------+     |  (-instance-size) · Room transfers       |
         Loopback | WebSocket | UDP          |  Name locks · Chat hub · Save queue      |
                                             +--------------------+---------------------+
                                                                  |
                                                                  v
                                             +------------------------------------------+
                                             |      pkg/sim (Authoritative Worlds)      |
                                             |  30 Hz Step · Threat · Boss rotations    |
                                             |  LiveOpsHub → SocialHub · Mail courier   |
                                             +--------------------+---------------------+
                                                                  |
                                     +----------------------------+----------------------------+
                                     v                                                         v
                     +--------------------------------+                    +--------------------------------------+
                     |  data/ (Embedded YAML & Yarn)  |                    |  pkg/progression (SQLite / Memory)   |
                     +--------------------------------+                    +--------------------------------------+
```

## Key Subsystems

1. **`data/`**: Embedded YAML & Yarn data parsed through NSGo Game's `pkg/stats`, `pkg/ability`, `pkg/inventory` (items + `recipes.yaml`, 11 tier-ordered shard recipes), `pkg/loot` (6 boss tables plus legendary sub-tables with hard pity, and wild-mob tables), `pkg/quest` (58 quests across main, side, daily, weekly, and world categories), and `pkg/dialogue` (`npc.yarn`), plus `classes.yaml` (3 classes, 18 skills), `encounters.yaml` (3 five-player wings + 3 ten-player raid bosses, each with a signature mechanic and phase-specific rotations built from 7 mechanic primitives), `talents.yaml` (18 class talents), and `shop.yaml` (merchant catalog). Load cross-validates every reference, and data tests check quest targets, boss coverage, phase variety, and loot depth.
2. **`pkg/world/`**: Shared deterministic 640 m × 640 m four-biome `world3d.Heightmap` continent (`Windrise Plains`, `Dragonfrost Peaks`, `Amber Canyon`, `Emerald Wetlands`) used identically by `pkg/sim` physics and `apps/client` 8×8 chunked terrain rendering, defining Sanctuary Town, 6 Gale updrafts, 8 Aether Obelisks / waypoints, 16 treasure chests, 12 Skyseeds, 16 gathering nodes, 10 NPCs, 33 open-world monster camps + 2 World Bosses, and five walled travel districts with walkable roofs, bridges and canal decks (`DistrictAt`, `DistrictRoof`, `FastTravelSpots`) that the World Map travels to directly.
3. **`pkg/progression/`**: Character profiles tracking Level/XP, Gold, 48-slot bag and bank, 18-slot equipment with `+0..+10` enhancement, talents, skill ranks, professions, quests, achievements, guild membership, friends, parties, and mail; `SQLStore` (pure-Go SQLite in WAL mode; PostgreSQL DSNs are recognized but need a registered driver) and `MemoryStore` persistence, with a write-behind `SaveQueue` so commands never wait on the database. The same store holds accounts, sanctions, and the social registries.
4. **`pkg/auth/`**: Account service (bcrypt passwords, HMAC-signed session tokens, per-IP login throttling with trusted proxies, 8 characters per account), the signed join-token verifier the game server uses, and the HTTP client the game client uses for its login screen (`-auth-url`, `-auth-token`).
5. **`pkg/protocol/`**: Little-endian binary codec with strict bounds and finite-float checks covering `Join`, `Welcome`, `Input`, `Snapshot` (3D positions, stamina, elemental energy, combo step, difficulty, auras, boss/adds/wild mobs, a combat event stream), `Command`, `ProfileUpdate`, chat, room transfers, and `RoomList`.
6. **`pkg/sim/`**: Deterministic 30 Hz authoritative simulation: 3D heightfield movement (jump, gliding, updrafts, dodge i-frames, mounts, flight), the 6-slot skill system, elemental reactions and crits, 33 roaming monster camps + 2 World Bosses, data-driven boss rotations across 4 difficulty tiers (`Normal`, `Heroic`, `Mythic`, `Mythic Ascent` with keystone affixes), 3 dungeon wings + 3 raid bosses, `HubAOI` spatial interest, chat and slash commands, and AI trinity companions. World roles split rooms into hub shards (`RoleHub`, never leave the open world), per-party instances (`RoleInstance`, leader-gated), and standalone tagged rooms; shard and instance transfers are requested by the World and carried out by the server. The `LiveOpsHub` (announcements, reports, persisted bans and mutes, anti-cheat alerts) owns the server-wide `SocialHub` (presence, guilds, friends, whispers and guild chat, Auction House with escrowed listings, leaderboards, PvP and LFG queues) and the mail courier that delivers letters to characters in any room or offline.
7. **`pkg/server/`**: Wraps `pkg/online/gameserver.Host` with quick-join hub shards (`-hub-size`, default 50), per-party instance rooms (`-instance-size`, default 10), tagged standalone rooms, room transfers between them, `MsgRoomList`, a rate guard, cross-transport name locks and chat hub, the shared save queue, and `HubAOI` (`netplay.GridInterest`) snapshot filtering once a shard passes 12 players.
8. **`pkg/sfx/`**: Pure-Go 16-bit mono WAV procedural SFX with a cue for every protocol combat event kind (hits, crits, heals, player hurt, dodge, cast fail, absorb, HoT/DoT ticks, phase changes, loot, achievements) and seamless looping BGM for the hub, dungeons, and boss fights selected by `SetZoneKey` (`SetZoneBGM(bool)` still switches hub/dungeon), played via `pkg/sound.Mixer`. On js/wasm the tracks render in per-bar chunks that yield to the browser.
9. **`pkg/toonchar/`**: Stylized environment renderer (`EnvRenderer` with 3×3 PCF directional shadow mapping, aerial perspective fog, hemisphere ambient, GPU vertex wind sway, Filmic tone mapping, and opaque/alpha/additive passes), skinned cel-shaded character pipeline (`SkinnedToonWGSL` / `SkinnedToonOutlineWGSL`, tracked upstream at [nsgo-dev/nsgo-game#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636)), procedural anime 1D ramps, 6-part sculpted 16-bone character rigs with `anim3d.SpringBones` hair and cape physics, and pure-Go custom `.glb` avatar loading (`LoadCustomAvatarGLB` via `-avatar`).
10. **`assets_src/` & Kiln `.glb` Pipeline**: `make build-field` runs the standard-library Python authoring scripts (`field.py`, `districts.py`) and Kiln to produce the field, district, boss and glider GLBs. It needs a [Kiln build](https://github.com/nsgo-dev/headless-kiln/pull/251) with `cad -palette-atlas`, `pathScales` and `profileAxis`. `make build-sanctuary` rebuilds the town props, mounts and companions (`sanctuary.py`). `make build-models` includes both targets, the wardrobe and the remaining SDF/Metaball sculpt sources (`kiln sculpt`, with per-file `# kiln-flags:` headers) for the enemies, the skinned raid bosses, biome props and the remaining mount. The client decodes the checked-in assets with pure-Go `pkg/gltf`; enemy models, pets and outfits ship in downloadable resource zones rather than the binary.
11. **`apps/client/`**: Maximized Chinese-first GUI with the Aether crest logo, embedded hand-painted art (`assets/art/`: sky panorama, grass, stone, roof and timber textures, floor mosaics, class portraits, dungeon banners, bag art), painted skill emblems and item icons downloaded after login with the world zone (`resources/zones/world/icons/`) and terrain, building and foliage sheets with the landscape zone (`resources/zones/landscape/`), icons drawn as vector art by Go code (`icons_gen.go`) for items without painted art and until the painted icons arrive, 3×3 PCF directional shadows, `render3d.PostStack3D` with half-resolution Bloom (SSAO disabled for performance) followed by FXAA, `render3d.TrailRenderer` ribbons, Sanctuary Town and Windrise Plains landmarks, Kiln-sculpted bosses and props, 3D-projected nameplates and floating combat numbers, a login screen for dedicated servers, character select, radar minimap and World Map (`M`), Character (`C`), 48-slot Bag/Enhancement/Forge (`B`), Talents (`N`), Quest Log (`L`), social, party, guild, auction, LFG and profession panels, Yarn NPC dialogue (`E`), DPS/HPS meter (`P`), and local persistent saves.
12. **`cmd/server/` & `cmd/loadtest/`**: The dedicated server binary (flags, TLS, origin allow-list, admin API, and deployment notes in the README's "Running a server" section; `Dockerfile` at the repository root) and a headless multi-room WebSocket load-test runner.

## Next Planned Milestones

- **Upstream Renderer Convergence**: Move `pkg/toonchar`'s custom WGSL pipelines onto `nsgo-dev/game/pkg/render3d` once [#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636) lands.
- **Larger Open-World Population**: Connect `HubAOI` spatial filtering to `pkg/world3d` streaming terrain chunks and route hub shards across server processes for 100+ player shared hubs.
