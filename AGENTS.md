# Aether Game Monorepo

A cel-shaded 3D dungeon MMORPG built in pure Go with [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game).

## Monorepo Layout

- `data/` — Shared, schema-validated YAML & Yarn gameplay tables (`stats.yaml`, `abilities.yaml`, `classes.yaml`, `items.yaml`, `recipes.yaml`, `loot.yaml`, `quests.yaml`, `encounters.yaml`, `talents.yaml`, `shop.yaml`, `npc.yarn`) embedded into both server and client.
- `pkg/world/` — Shared 160m × 160m deterministic `world3d.Heightmap` overworld (`Windrise Plains`), Sanctuary Town safe zone, 3 teleport waypoints, 6 overworld treasure chests, 4 interactive Town NPCs, and 10 roaming monster camps (zero UI/GPU deps).
- `pkg/progression/` — Character level/XP, Gold (`Mora`), `pkg/inventory` 16-slot bag & 3-slot equipment + `+0..+10` slot enhancement, 18 class talents, merchant shop, consumable potions, chests/waypoints, `pkg/loot` pity-protected drop tables, `pkg/quest` progression, and atomic `FileStore` / `MemoryStore` persistence (v2 schema with v1 migration).
- `pkg/protocol/` — Pure-Go binary wire protocol (`Join`, `Welcome`, `Input` with Jump/Glide/Dash/Potions, `Snapshot` with Stamina/Difficulty/Elements/Wild Mobs, `Command`, `Profile`, `Chat`, `RoomList`) with strict bounds and finite-float checks.
- `pkg/sim/` — Pure-Go authoritative simulation (zero NSGo UI/GPU dependencies): 160m 3D heightfield physics (Jump, Wind-Gliding, Dodge-Dash i-frames, Stamina), roaming overworld monsters with aggro/respawn, Genshin elemental reactions (`Melt`/`Overload`/`Superconduct`/`Swirl`) & critical hits, WoW Mythic+ difficulty scaling (`Normal`/`Heroic`/`Mythic`), 3 dungeon wings (`Aether Spire`, `Frostspire Sanctum`, `Astral Citadel`), `HubAOI` spatial interest (`netplay.GridInterest`), party chat (`/roll`/`/ready`/`/help`), and AI trinity companions.
- `pkg/server/` — Multi-room authoritative host backed by `pkg/online/gameserver.Host`, live `HubAOI` spatial snapshot filtering for large hubs, `MsgRoomList` room browser, and an in-process `LoopbackTransport`.
- `pkg/client/` — Transport-agnostic client session layer handling handshakes, input sequencing, snapshot interpolation, profile updates, room chat, and room list queries.
- `pkg/sfx/` — Pure-Go procedural WAV combat SFX (hit/crit/reaction/heal/interrupt/dispel/taunt/phase/loot) & seamless looping zone BGM synthesizer wired to NSGo Game's `pkg/sound.Mixer` (zero external audio files).
- `pkg/toonchar/` — Stylized anime skeletal character pipeline: skinned cel shading + skinned inverted-hull outlines (`SkinnedToonWGSL`, tracked upstream at `nsgo-dev/nsgo-game#3636`), anime face SDF shadow maps, 16-bone procedural rigs, and `anim3d.SpringBones` hair/cape secondary physics.
- `cmd/server/` — Standalone headless dedicated server binary (`WebSocket`, `UDP`, and `/healthz` `/readyz` `/metrics`).
- `cmd/loadtest/` — Headless multi-room WebSocket load-test bot runner for concurrency and snapshot throughput verification.
- `assets_src/` — Declarative Kiln SDF sculpt source files (`*.sculpt.yaml`) compiled via `make build-models` (`kiln sculpt`) into watertight, UV-unwrapped `.glb` models embedded under `apps/client/assets/models/`.
- `apps/client/` — Cross-platform 3D Toon NSGo client: maximized Chinese GUI by default, custom Aether star-crest vector logo & app icon, painterly procedural sRGB world/outfit/hair textures & anime cloud skybox, Kiln-sculpted `.glb` models loaded via `pkg/gltf`, `PostStack3D` (SSAO + Bloom), GPU additive 3D ribbon trails (`render3d.TrailRenderer`), Mondstadt Sanctuary Town architecture (cottages, fountain, rotating windmill, Gothic portal arches), 3D-projected world nameplates & floating combat numbers, close-up 3D Character-Select Lobby, real-time Canvas radar minimap & full interactive World Map (`M`), graphical Bag/Equipment/Enhancement/Forge (`B`), Class Talent Tree (`N`), Quest Log (`L`), Merchant Shop, Yarn Spinner NPC Dialogue (`E`), Combat DPS/HPS Meter (`P`), WoW Target & Target-of-Target frames, procedural SFX/BGM, and local persistent saves.

## Engineering Rules

- Keep the entire repository pure Go with zero hand-written C / `cgo`, maintaining cross-target compatibility across macOS, Windows, Linux, iOS, Android, and WebAssembly (`GOOS=js GOARCH=wasm`).
- Keep `data/`, `pkg/protocol/`, `pkg/sim/`, `pkg/server/`, and `pkg/client/` completely free of NSGo UI/GPU imports so dedicated servers and headless tests build fast without graphics dependencies.
- Never duplicate gameplay rules in the client: movement validation, cast timers, cooldowns, mana, threat, damage, and boss telegraphs are strictly server-authoritative in `pkg/sim`.
- Report any upstream NSGo or NSGo Game framework bugs/gaps (such as skinned toon shading in `pkg/render3d`) to `nsgo-dev/nsgo` or `nsgo-dev/game` rather than silently working around them without tracking.
