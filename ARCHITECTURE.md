# Aether architecture

Aether is a server-authoritative MMORPG. One headless simulation (`pkg/sim`) decides everything; the dedicated server (`cmd/server`) hosts it in rooms, and the NSGo client (`apps/client`) only sends input and renders snapshots. Solo play embeds the same server in the client process over a loopback transport, so offline and online play run the same code.

```text
apps/client (NSGo UI, 3D renderer, HUD)        cmd/server (WebSocket, UDP, account API, admin)
        |                                                  |
pkg/client (handshake, input, interpolation) <--> pkg/server (hub shards, instances, transfers)
        loopback | WebSocket | UDP                         |
                                                  pkg/sim (worlds, LiveOpsHub, SocialHub)
                                                           |
                                      data/ (embedded YAML, Yarn)   pkg/progression (store)
```

## Code map

| Path | Responsibility |
| --- | --- |
| `data/` | Embedded, cross-validated gameplay tables (classes, skills, items, loot, quests, encounters, talents, shop, NPC dialogue) |
| `pkg/world/` | The deterministic 640 m × 640 m continent: heightmap, biomes, towns, districts, waypoints, collectibles, camps and NPC placement |
| `pkg/sim/` | Authoritative simulation: movement, combat, reactions, bosses, dungeons, AI companions, world roles, live ops and the social hub |
| `pkg/protocol/` | Binary wire protocol with strict bounds and finite-float checks |
| `pkg/server/` | Multi-room host on `pkg/online/gameserver.Host`: hub shards, per-party instances, tagged rooms, transfers and AOI filtering |
| `pkg/client/` | Transport-agnostic client session: handshake, input sequencing, snapshot interpolation, chat and transfers |
| `pkg/progression/` | Characters, inventory, guilds, mail and accounts, persisted by `SQLStore` or `MemoryStore` behind a write-behind `SaveQueue` |
| `pkg/auth/` | Accounts, session and join tokens, login throttling, and the client the login screen uses |
| `pkg/sfx/` | Procedural SFX and looping BGM rendered in Go |
| `pkg/toonchar/` | Cel-shaded environment and skinned character renderer, rigs and custom `.glb` avatars |
| `apps/client/` | The NSGo game client: UI panels, 3D scenes, input, art and downloadable resource zones |
| `cmd/server/`, `cmd/loadtest/` | Dedicated server binary and the WebSocket load-test bots |
| `assets_src/` | Kiln and packer sources for every `.glb` model under `apps/client` |
| `internal/` | Repository checks: architecture, docs, naming denylist, third-party notices and upstream issue links |
| `deploy/` | Compose, Caddy and systemd deployments of the server |

## Boundaries

- Keep the repository pure Go with no `cgo`, buildable for macOS, Windows, Linux, iOS, Android and `js/wasm`.
- `data/`, `pkg/protocol`, `pkg/sim`, `pkg/server`, `pkg/client` and `pkg/auth` never import NSGo UI or GPU packages, so servers and headless tests build fast.
- Gameplay rules live only in `pkg/sim`: movement validation, cast timers, cooldowns, mana, threat, damage and telegraphs. `apps/client` reads `pkg/sim` constants and types but never calls the simulation.
- `pkg/world` is shared by the simulation and the renderer, so terrain, collisions and placement cannot drift between them.
- Every model is built from a committed source under `assets_src/` with the pinned tools; see [Kiln models](docs/architecture/kiln-models.md).
- Report NSGo or NSGo Game defects upstream and link the issue from any comment about working around them.

## Core flows

**Solo and online.** Without `-ws`, the client starts `pkg/server` with `pkg/sim` in-process over `netplay` loopback, and AI companions fill missing Tank, Healer and DPS roles. With `-ws`, the same `pkg/client` session talks to a dedicated server over WebSocket or UDP.

**Rooms.** A dedicated server quick-joins players into open-world hub shards. Entering a dungeon portal asks the server to move the party into a fresh per-party instance, and leaving moves it back to a shard. Tagged rooms (`-room`) stay standalone and switch between the open world and a dungeon together. See [Server runtime](docs/architecture/server-runtime.md).

**Login.** The account API (`pkg/auth`) checks passwords and issues a session token, then signs a join token per character. The game server verifies that token on `Join`.

**Social and live ops.** One `LiveOpsHub` per server owns the `SocialHub` (presence, guilds, friends, whispers, Auction House escrow, queues, leaderboards) and the mail courier, shared by every room.

## Data and state

- The server keeps all persistent state in one database: characters, accounts, guilds, friends, auction listings, mail, sanctions, reports and the admin audit log. The stock binary ships pure-Go SQLite in WAL mode.
- Schema migrations run on open and are idempotent; a binary refuses a database newer than itself.
- Commands never wait on the database: `SaveQueue` writes behind, and shutdown flushes it before exit.
- Leaderboards are recomputed from saved characters, never stored.
- The client keeps local saves in SQLite under the OS config directory, or in browser storage on the web.
- Gameplay data is embedded in both binaries. The hero, enemy models, pets, outfits, painted icons, terrain sheets and dungeon floors ship in resource zones under `apps/client/resources/zones/`, downloaded after login.

## Naming

Aether is an original setting. Every place, character, element, reaction, item and system name is our own and never borrowed from an existing game:

- Elements: `Ember` (火), `Frost` (冰), `Storm` (雷), `Gale` (风), `Tide` (水).
- Reactions: `Steamburst` (蒸爆, Ember + Frost), `Flashfire` (闪燃, Ember + Storm), `Brittlecharge` (脆雷, Frost + Storm), `Galespread` (风散, Gale + any).
- World: the `Windrise` (风起) plains around Sanctuary Town, `Aether Obelisks` (以太方尖碑) as waypoints, `Skyseeds` (灵种) as stamina collectibles and `Gale Updrafts` for gliding.
- Systems: `Mythic Ascent` (史诗秘境) keystone dungeons, `秘法战技` / `奥义爆发` for the elemental skill and burst slots, and the `Sanctuary Homestone` (归乡石) recall item.

`internal/repocheck` fails when a denied name appears in code, data, assets or docs. Renamed save IDs are remapped on load only in `data/items.yaml` `renamed:` and `pkg/progression/legacy_ids.go`, the only places allowed to spell the old names.

## Verification

- `pkg/*` tests cover the simulation, protocol fuzzing, loopback and WebSocket integration, persistence and benchmark ceilings.
- `apps/client` headless tests drive gameplay through the UI and compare 3D pixel renders.
- `internal/archcheck` enforces the import boundaries above, and `internal/docscheck` checks documented counts, the server flag table and key tables against the code (`docs/facts.yaml` lists every count).
- `internal/notices` keeps `THIRD_PARTY_NOTICES.md` in step with `go.mod`, and `internal/upstreamcheck` requires an issue link on every upstream workaround.
- Visual quality of models and scenes, and play on iOS, Android and real networks, still need manual review.

## Subjects

| Document | When to read |
| --- | --- |
| [Server runtime](docs/architecture/server-runtime.md) | Changing rooms, transfers, sessions, bandwidth or performance ceilings |
| [Kiln models](docs/architecture/kiln-models.md) | Authoring, rebuilding or reviewing any `.glb` model |

Operators read the [runbook](docs/operations.md), [backups](docs/backup.md) and [load testing](docs/loadtest.md); players read the [player guide](docs/player-guide.md).
