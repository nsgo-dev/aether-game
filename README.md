# Aether

A cel-shaded 3D dungeon MMORPG built in pure Go on [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game) — one codebase across macOS, Windows, Linux, iOS, Android, and WebAssembly.

## Features in the Current Vertical Slice

- **Authoritative From Day One**: Solo local launches run the exact same `pkg/server` + `pkg/sim` stack in-process over `netplay` loopback; passing `-ws` connects to a standalone dedicated server.
- **Trinity Roles (12 YAML-Driven Skills)**:
  - **Vanguard (Tank, `-class 0`)**: `Shield Slam`, `Taunt Roar`, `Aegis Ward`, `Disrupt Bash` (interrupt)
  - **Cleric (Healer, `-class 1`)**: `Radiant Bolt`, `Holy Mend` (targeted/smart ally heal), `Purify Pulse` (curse dispel), `Sanctuary` (party shield + HoT)
  - **Arcanist (DPS, `-class 2`)**: `Arcane Bolt`, `Solar Burn` (stacking DoT), `Counterspell` (ranged interrupt), `Starfall` (burst)
- **Three YAML-Driven Dungeon Wings (`data/encounters.yaml`)**:
  - **Aether Spire (`Aether Sentinel`)**: Threat-driven melee, red `Solar Nova` avoid circle, interruptible `Void Bolt` (`Exposed` on interrupt; dispellable `Abyssal Curse` if missed), and Phase 2 gold `Aether Convergence` stack-share marker.
  - **Frostspire Sanctum (`Glacial Sovereign`)**: Frost arena theme, party-wide interruptible `Cryo Resonance`, and Phase 2 **Frost Crystal Adds** that shield the boss by 50% until players (and AI DPS) cycle `Tab` and shatter them.
  - **Astral Citadel (`Astral Arbiter`)**: Celestial golden-marble arena, interruptible `Astral Judgment`, `Starlight Convergence`, **Astral Orb Adds**, and exclusive 5★ Astral gear (`Astral Greatsword`, `Astral Plate`, `Crown of Eternity`).
- **AI Party Companions**: Missing Tank/Healer/DPS roles auto-fill with AI bots that dodge circles, soak stacks, target-switch to Adds, taunt, heal, dispel, and interrupt — and seamlessly yield when human players join.
- **Graphical MMO UI (Minimap, Equipment, 16-Slot Bag, Forge & Quest Log)**:
  - **Real-Time Canvas Radar Minimap (`M`)**: Circular compass showing arena boundary, camera FOV cone, player arrow, party blips, Boss/Add markers, active telegraphs, Hub portals & NPCs.
  - **Character, 3-Slot Equipment & 4×4 Bag Modal (`B`)**: Rarity-colored borders (3★/4★/5★), click-to-inspect & equip (`CmdEquipBagSlot`), one-click Auto-Equip (`G`), and integrated 5-recipe Shard Forge tab (`data/recipes.yaml`).
  - **Interactive Quest Log (`L`) + Compact Tracker**: Full 6-quest chain with live objectives, descriptions, and item/XP reward previews.
  - **Maximized Chinese GUI, Custom Crest Logo & Clickable HUD Dock**: Starts maximized with custom Aether star-crest vector logo (`assets/logo.svg` + `Icon.png`), graphical HP/MP/Boss/Cast bars, clickable 1–4 skills & system dock, and persistent local saves (`progression.FileStore`).
- **3D Character-Select Lobby, Party Chat `/roll` & Procedural SFX/BGM**: Live 3D turntable lobby (pass `-quick` to skip), room party chat & `/roll` (`Enter`), and zero-asset pure-Go procedural combat SFX + looping Hub/Dungeon BGM (`pkg/sfx`).
- **Sanctuary Hub, Triple Portals, Interactive NPCs & AOI**: Walk through three northern wing portals or press `E` beside the Forgemaster / Quest Keeper anime NPCs in the plaza; `sim.HubAOI` wraps `netplay.GridInterest` for large hub scaling.
- **3D Anime Toon Rendering + Native MMO HUD**: Skinned 16-bone anime characters (`pkg/toonchar`) with 1D subsurface cel ramps, anime face SDF shadow maps, `anim3d.SpringBones` hair twin-tail & cape physics, screen-space skinned outlines, anime gradient skybox, 3D skill & spark-burst VFX, snapshot interpolation, party frames (`F1`–`F3` ally select), boss & add frames, and dynamic per-class cooldown bar.
- **Headless Load Testing**: Run `cmd/loadtest` to drive concurrent simulated players across multiple dungeon rooms over WebSocket.

## Quick Start

### Play locally (embedded authoritative server + AI trinity)

```sh
make dev-client
```

Controls:
- `WASD` / Arrow keys: Move (moving interrupts active spell casts)
- Left mouse drag: Orbit & pitch camera · Mouse wheel: Zoom camera
- `1`–`4` (or click skill bar): Cast class abilities · `Tab`: Cycle Boss / Adds · `F1`–`F3` (or click party frame): Select ally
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
