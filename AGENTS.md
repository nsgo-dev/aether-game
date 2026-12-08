# Aether Game Monorepo

A cel-shaded 3D dungeon MMORPG built in pure Go with [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game).

## Monorepo Layout

- `data/` — Shared, schema-validated YAML gameplay tables (`stats.yaml`, `abilities.yaml`, `classes.yaml`, `items.yaml`, `recipes.yaml`, `loot.yaml`, `quests.yaml`, `encounters.yaml`) embedded into both server and client.
- `pkg/progression/` — Character level/XP, `pkg/inventory` bag, equipment slots & shard crafting (`Book`/`Craft`), `pkg/loot` pity-protected drop tables, `pkg/quest` progression, and atomic `FileStore` / `MemoryStore` persistence.
- `pkg/protocol/` — Pure-Go binary wire protocol (`Join`, `Welcome`, `Input`, `Snapshot`, `Command`, `Profile`, `Chat`) with strict bounds and finite-float checks.
- `pkg/sim/` — Pure-Go authoritative encounter simulation (zero NSGo UI/GPU dependencies): Sanctuary Hub triple portals & town NPC coordinates, `HubAOI` spatial interest (`netplay.GridInterest`), 3 dungeon wings (`Aether Spire`, `Frostspire Sanctum`, `Astral Citadel` with Frost Crystal / Astral Orb Adds), party chat + `/roll`, shard crafting, `pkg/ability` + `pkg/stats` + `pkg/tags` skill execution, threat table, and AI trinity companions.
- `pkg/server/` — Multi-room authoritative dungeon host backed by `pkg/online/gameserver.Host`, plus an in-process `LoopbackTransport` so single-player local launches execute the exact same server code as production.
- `pkg/client/` — Transport-agnostic client session layer handling handshakes, input sequencing, snapshot interpolation, profile updates, and room chat.
- `pkg/sfx/` — Pure-Go procedural WAV combat SFX & looping zone BGM synthesizer wired to NSGo Game's `pkg/sound.Mixer` (zero external audio files, safe no-op in headless tests).
- `pkg/toonchar/` — Stylized anime skeletal character pipeline: skinned cel shading + skinned inverted-hull outlines (`SkinnedToonWGSL`, tracked upstream at `nsgo-dev/nsgo-game#3636`), anime face SDF shadow maps, 16-bone procedural rigs, and `anim3d.SpringBones` hair/cape secondary physics.
- `cmd/server/` — Standalone headless dedicated server binary (`WebSocket`, `UDP`, and `/healthz` `/readyz` `/metrics`).
- `cmd/loadtest/` — Headless multi-room WebSocket load-test bot runner for concurrency and snapshot throughput verification.
- `apps/client/` — Cross-platform 3D Toon NSGo client (maximized Chinese GUI by default, custom Aether star-crest vector logo & app icon, 3D Character-Select Lobby, orbit/pitch/zoom camera, real-time Canvas radar minimap `M`, graphical Character/Equipment/16-slot Bag & Forge modal `B`, interactive 6-quest Quest Log `L`, interactive Hub NPCs `E`, clickable MMO HUD dock, procedural SFX/BGM, and local persistent saves).

## Engineering Rules

- Keep the entire repository pure Go with zero hand-written C / `cgo`, maintaining cross-target compatibility across macOS, Windows, Linux, iOS, Android, and WebAssembly (`GOOS=js GOARCH=wasm`).
- Keep `data/`, `pkg/protocol/`, `pkg/sim/`, `pkg/server/`, and `pkg/client/` completely free of NSGo UI/GPU imports so dedicated servers and headless tests build fast without graphics dependencies.
- Never duplicate gameplay rules in the client: movement validation, cast timers, cooldowns, mana, threat, damage, and boss telegraphs are strictly server-authoritative in `pkg/sim`.
- Report any upstream NSGo or NSGo Game framework bugs/gaps (such as skinned toon shading in `pkg/render3d`) to `nsgo-dev/nsgo` or `nsgo-dev/game` rather than silently working around them without tracking.
