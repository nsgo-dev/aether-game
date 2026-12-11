# Aether

A cel-shaded 3D dungeon MMORPG built in pure Go on [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game) — one codebase across macOS, Windows, Linux, iOS, Android, and WebAssembly.

## Features in the Current Vertical Slice

- **Authoritative From Day One**: Solo local launches run the exact same `pkg/server` + `pkg/sim` stack in-process over `netplay` loopback; passing `-ws` connects to a standalone dedicated server.
- **Genshin × WoW 6-Slot Skill System (18 YAML-Driven Skills, 3-Hit Combos, AoE & Elemental Bursts)**:
  - **Vanguard (Tank, `-class 0`)**: `Shield Slam` (3-hit combo), `Taunt Roar`, `Aegis Ward`, `Disrupt Bash` (interrupt), `Gale Shatter` (Anemo AoE), `Celestial Bastion` (100-energy Pyro Burst + party ward)
  - **Cleric (Healer, `-class 1`)**: `Radiant Bolt` (3-hit combo), `Holy Mend`, `Purify Pulse` (dispel), `Sanctuary`, `Radiant Bloom` (Cryo AoE heal + frost pulse), `Astral Benediction` (100-energy Anemo Burst party heal + cleanse)
  - **Arcanist (DPS, `-class 2`)**: `Arcane Bolt` (3-hit combo), `Solar Burn`, `Counterspell` (interrupt), `Starfall`, `Storm Nova` (Electro AoE), `Celestial Cataclysm` (100-energy Pyro guaranteed-crit meteor Burst)
  - **Skill Book & Upgrades (`V`)**: Level every active skill from `Lv.1` to `Lv.5` (`+12%` effectiveness per rank) using Gold & Aether Shards, with live Elemental Energy gauge (`0..100`) and 3-hit combo indicator on the 6-slot action bar.
- **640m × 640m Four-Biome Seamless Open World & Interactive Topographic Big Map (`M`)**: 8×8 chunked heightfield continent with real-time shader multi-biome splatting across **Windrise Plains** (Mondstadt Sanctuary Town), **Dragonfrost Peaks** (alpine snowfield & frozen sanctuary), **Amber Canyon** (terracotta mesas & monoliths), and **Emerald Wetlands** (giant turquoise lake & Sunken Temple); **8 Statues of The Seven / Waypoints**, **16 Treasure Chests**, **12 floating Anemoculi (`+10` permanent Max Stamina each)**, **6 authoritative Anemo Wind Currents**, and **24 wild monsters + 2 World Bosses**. Press `M` for the hillshaded contour **Continent World Map** with pan/zoom (`0.8×..3.0×`), region fog-of-war, click-to-teleport, and custom golden tracking pins shown on the top 3D compass.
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
- `1`–`6` (or click 6-slot action bar): `1`/LMB 3-hit combo, `2`–`4` core skills, `5` Elemental AoE, `6` 100-energy Elemental Burst · `V`: Skill Book & Upgrades · `Q`/`7`: Health/Mana Potions · `Tab`: Cycle Boss / Adds · `F1`–`F3`: Select ally
- Optional custom hero model: `cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`
- `B`: Graphical Character / Equipment / 16-Slot Bag & Forge · `L`: Quest Log · `M`: Expand Radar Minimap · `K`: Professions · `[` / `]`: Party / Guild
- `E`: Interact with Hub NPCs (Forgemaster / Quest Keeper) · `F`: Pick up loot · `G`: Fly toggle (hold `X` to descend) · `T`: Teleport waypoints · `8`: Auto-equip · `9`: Quick forge · `` ` ``: Auto-run
- `Enter`: Party chat (supports `/roll` and `/roll <max>`) · `H`: Hub / Dungeon toggle · `J`: Cycle 3 dungeon wings · `R`: Restart encounter
- Every default key drives exactly one action; all of them except movement, `Tab`, `F1`–`F3`, `Space`, `Shift`, `Enter` and `Esc` can be rebound in the UI Add-ons panel (`F7`).
- Game controller (standard layout): left stick move, right stick camera, `X`/Square attack, `LB` `RB` `LT` `RT` skills 2–5, right-stick click skill 6, `A` jump, `B` dash, `Y` interact, D-pad potions / target / loot, `Start` menu, `Back` map.
- Touch screens (iOS, Android, mobile web): floating move stick on the left, attack / jump / dash / interact / skill 2–6 / potion / target buttons on the right, one-finger drag on the world to orbit the camera. The controls appear on the first touch and hide again when a keyboard or controller is used.
- Saves: native builds keep characters in SQLite under the OS config directory; the web build keeps them in the browser's local storage. If neither can be opened, the lobby shows a warning that progress only lives in memory.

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
