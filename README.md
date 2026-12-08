# Aether

A cel-shaded 3D dungeon MMORPG built in pure Go on [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game) — one codebase across macOS, Windows, Linux, iOS, Android, and WebAssembly.

## Features in the Current Vertical Slice

- **Authoritative From Day One**: Solo local launches run the exact same `pkg/server` + `pkg/sim` stack in-process over `netplay` loopback; passing `-ws` connects to a standalone dedicated server.
- **Trinity Roles (12 YAML-Driven Skills)**:
  - **Vanguard (Tank, `-class 0`)**: `Shield Slam`, `Taunt Roar`, `Aegis Ward`, `Disrupt Bash` (interrupt)
  - **Cleric (Healer, `-class 1`)**: `Radiant Bolt`, `Holy Mend` (targeted/smart ally heal), `Purify Pulse` (curse dispel), `Sanctuary` (party shield + HoT)
  - **Arcanist (DPS, `-class 2`)**: `Arcane Bolt`, `Solar Burn` (stacking DoT), `Counterspell` (ranged interrupt), `Starfall` (burst)
- **Two YAML-Driven Dungeon Wings (`data/encounters.yaml`)**:
  - **Aether Spire (`Aether Sentinel`)**: Threat-driven melee, red `Solar Nova` avoid circle, interruptible `Void Bolt` (`Exposed` on interrupt; dispellable `Abyssal Curse` if missed), and Phase 2 gold `Aether Convergence` stack-share marker.
  - **Frostspire Sanctum (`Glacial Sovereign`)**: Frost arena theme, party-wide interruptible `Cryo Resonance`, and Phase 2 **Frost Crystal Adds** that shield the boss by 50% until players (and AI DPS) cycle `Tab` and shatter them, dropping exclusive frost gear.
- **AI Party Companions**: Missing Tank/Healer/DPS roles auto-fill with AI bots that dodge circles, soak stacks, target-switch to Adds, taunt, heal, dispel, and interrupt — and seamlessly yield when human players join.
- **Pity-Protected Boss Loot, Shard Crafting, Quests & Persistence**: Defeating bosses rolls `pkg/loot` tables (with soft/hard 5★ pity), awards items & `Aether Shards` into a `pkg/inventory` 16-slot bag + 3 equipment slots (`weapon`/`armor`/`trinket`), supports deterministic shard forging (`data/recipes.yaml`, press `K`), advances `pkg/quest` chains, and persists character saves atomically via `progression.FileStore`.
- **3D Character-Select Lobby, Party Chat & Procedural Combat SFX**: Launch straight into an interactive 3D turntable character-select screen (pass `-quick` to skip), chat with room party members or roll loot with `/roll` (`Enter`), and hear pure-Go procedural WAV combat SFX via `pkg/sound.Mixer` (`pkg/sfx`, zero external audio assets).
- **Sanctuary Hub, Dual Wing Portals & AOI**: Relax in the safe Sanctuary Hub plaza (framed by rolling meadow hills and stylized anime trees) and walk through either northern glowing portal — or press `H` / `J` to toggle Hub and dungeon wings; `sim.HubAOI` wraps `netplay.GridInterest` for large hub scaling.
- **3D Anime Toon Rendering + Native MMO HUD**: Skinned 16-bone anime characters (`pkg/toonchar`) with 1D subsurface cel ramps, anime face SDF shadow maps, `anim3d.SpringBones` hair twin-tail & cape physics, screen-space skinned outlines, anime gradient skybox, 3D skill & spark-burst VFX, snapshot interpolation, party frames (`F1`–`F3` ally select), boss & add frames, and dynamic per-class cooldown bar.
- **Headless Load Testing**: Run `cmd/loadtest` to drive concurrent simulated players across multiple dungeon rooms over WebSocket.

## Quick Start

### Play locally (embedded authoritative server + AI trinity)

```sh
make dev-client
```

Controls:
- `WASD` / Arrow keys: Move (moving interrupts active spell casts)
- Left mouse drag: Orbit camera
- `1`–`4`: Cast class abilities
- `Tab`: Target encounter boss · `F1`–`F3`: Select party member (for heals/dispels)
- `B`: Toggle Character / Bag / Equipment drawer · `G`: Auto-equip best gear · `K`: Forge gear from Aether Shards
- `Enter`: Party chat (supports `/roll` and `/roll <max>`) · `H`: Hub / Dungeon toggle · `J`: Next dungeon wing · `R`: Restart encounter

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
