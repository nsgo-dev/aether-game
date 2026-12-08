# Aether

A cel-shaded 3D dungeon MMORPG built in pure Go on [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game) — one codebase across macOS, Windows, Linux, iOS, Android, and WebAssembly.

## Features in the Current Vertical Slice

- **Authoritative From Day One**: Solo local launches run the exact same `pkg/server` + `pkg/sim` stack in-process over `netplay` loopback; passing `-ws` connects to a standalone dedicated server.
- **Trinity Roles (12 YAML-Driven Skills)**:
  - **Vanguard (Tank, `-class 0`)**: `Shield Slam`, `Taunt Roar`, `Aegis Ward`, `Disrupt Bash` (interrupt)
  - **Cleric (Healer, `-class 1`)**: `Radiant Bolt`, `Holy Mend` (targeted/smart ally heal), `Purify Pulse` (curse dispel), `Sanctuary` (party shield + HoT)
  - **Arcanist (DPS, `-class 2`)**: `Arcane Bolt`, `Solar Burn` (stacking DoT), `Counterspell` (ranged interrupt), `Starfall` (burst)
- **160m × 160m Open World (`Windrise Plains`) & Genshin Action Movement**: Shared `world3d.Heightmap` terrain with Mondstadt-inspired Sanctuary Town (half-timbered cottages, fountain, rotating windmill, street lanterns, stepped stone roads), Eastern Ancient Ruins colonnade, Emerald Lake wooden pier, Windcliff gliding ridge, and **3 authoritative Anemo Wind Current updrafts** that launch gliding players skyward; full 3D gravity, **Jump (`Space`)**, **Wind-Gliding (`Space` mid-air with deployed glider wings)**, **Dodge-Dash (`Shift` with i-frames)**, regenerating Stamina bar, **6 Treasure Chests**, **3 Teleport Waypoints**, and **10 roaming wild monsters** (Slimes, Ruin Stalkers, Abyss Mages, World Elites) dropping Gold/XP/Shards.
- **Genshin Elemental Reactions, Critical Hits & Floating Combat Numbers**: Skills apply `Pyro`, `Cryo`, `Electro`, and `Anemo` auras that detonate into **Melt**, **Overload**, **Superconduct** (DEF expose), and **Swirl**, paired with critical hits and 3D-projected floating combat popups.
- **WoW Mythic+ Dungeon Wings (`Normal / Heroic / Mythic`), Talents, Enhancement & Shop**:
  - **Three Dungeon Wings (`data/encounters.yaml`)**: `Aether Spire` (`Aether Sentinel`), `Frostspire Sanctum` (`Glacial Sovereign` + Frost Crystals), and `Astral Citadel` (`Astral Arbiter` + Astral Orbs), all scalable across `Normal` (1.0×), `Heroic` (1.5×), and `Mythic` (2.2×) difficulty.
  - **18 Class Talents (`N`)**: 6 investable talents across 2 specialization branches per class (1 point per level, full reset supported).
  - **Equipment Enhancement (`+0..+10`), Consumable Potions (`Q`/`6`) & Merchant Shop**: Spend Gold & Shards to enhance weapon/armor/trinket slots, buy potions & gear from Merchant Katheryne, and drink Health/Mana Potions mid-combat.
  - **Yarn Spinner Branching NPC Dialogue (`E`)**: 4 living anime Town NPCs powered by `pkg/dialogue.Runner` (`data/npc.yarn`) launching Forge, Shop, Quests, World Map, or Mythic Dungeons.
- **Complete Graphical MMO UI**: Real-time circular Canvas radar minimap + **Interactive Full World Map (`M`)** with click-to-teleport Waypoints, **Character/Equip/Enhancement/16-Slot Bag & Forge (`B`)**, **6-Quest Log (`L`)**, **Combat DPS/HPS Meter (`P`)**, Party Chat (`/roll`/`/ready`/`/help`), Server Room Browser (`MsgRoomList`), live `HubAOI` spatial filtering, procedural SFX + seamless looping Hub/Dungeon BGM (`pkg/sfx`), maximized Chinese GUI, custom Aether crest logo, and automatic local save persistence.
- **Genshin Cel-Shaded 3D Engine + Hand-Painted Art & Custom `.glb` Avatars**: Real-time **3×3 PCF directional shadow mapping**, Genshin aerial perspective distance fog, vertex wind sway, embedded hand-painted sky/world textures, anime class portraits, and RPG item icons (`apps/client/assets/art/`), `PostStack3D` (SSAO + Bloom), 6-part sculpted 16-bone anime heroes (`pkg/toonchar`) with Face SDF shading & `anim3d.SpringBones` hair/cape physics, optional **`-avatar <model.glb>`** custom glTF/VRM hero import, LMB quick-attack + hit camera shake + 12-particle elemental bursts, and dramatic Boss Phase/Reaction banners.
- **Headless Load Testing**: Run `cmd/loadtest` to drive concurrent simulated players across multiple dungeon rooms over WebSocket.

## Quick Start

### Play locally (embedded authoritative server + AI trinity)

```sh
make dev-client
```

Controls:
- `WASD` / Arrow keys: Move (moving interrupts active spell casts)
- Left mouse click: Basic attack · Left mouse drag: Orbit & pitch camera · Mouse wheel: Zoom camera
- `Space`: Jump / deploy Wind Glider mid-air (soar higher inside emerald Anemo Wind Currents) · `Shift`: Dodge-Dash with i-frames
- `1`–`4` (or click skill bar): Cast class abilities · `Q`/`6`: Health/Mana Potions · `Tab`: Cycle Boss / Adds · `F1`–`F3` (or click party frame): Select ally
- Optional custom hero model: `cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`
- `B`: Graphical Character / Equipment / 16-Slot Bag & Forge · `L`: Quest Log · `M`: Expand Radar Minimap
- `E`: Interact with Hub NPCs (Forgemaster / Quest Keeper) · `G`: Auto-equip · `K`: Quick forge
- `Enter`: Party chat (supports `/roll` and `/roll <max>`) · `H`: Hub / Dungeon toggle · `J`: Cycle 3 dungeon wings · `R`: Restart encounter

### Play multiplayer against the dedicated server

Terminal 1 (start the authoritative server):

```sh
make run-server
```

Terminal 2+ (launch clients connected to the same room):

```sh
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Cleric -class 1
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

### Test & Verify

```sh
make test          # unit + loopback + WebSocket integration tests with -race
make test-headless # headless NSGo client gameplay & 3D Toon pixel render tests
make vet-all       # native + Linux + Windows + WebAssembly go vet
make build-server  # pure-Go static dedicated server binary
```

See [ARCHITECTURE.md](ARCHITECTURE.md) for the monorepo design and [README.zh-CN.md](README.zh-CN.md) for Chinese documentation.
