# Aether

A cel-shaded 3D dungeon MMORPG built in pure Go on [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game) — one codebase across macOS, Windows, Linux, iOS, Android, and WebAssembly.

## Features in the Current Vertical Slice

- **Authoritative From Day One**: Solo local launches run the exact same `pkg/server` + `pkg/sim` stack in-process over `netplay` loopback; passing `-ws` connects to a standalone dedicated server.
- **Open-World Hub Shards and Per-Party Instances**: With `-hub` (the default) the dedicated server quick-joins players into open-world hub shards of up to `-hub-size` players (default 50) and runs every dungeon or raid in its own instance room of up to `-instance-size` players (default 10). Entering a dungeon portal moves the party into a fresh instance; leaving moves everyone back to a hub shard. Tagged rooms (`-room <tag>`) stay standalone rooms that switch the whole room between the open world and a dungeon together.
- **Action-Combat × Trinity-MMO 6-Slot Skill System (18 YAML-Driven Skills, 3-Hit Combos, AoE & Elemental Bursts)**:
  - **Vanguard (Tank, `-class 0`)**: `Shield Slam` (3-hit combo), `Taunt Roar`, `Aegis Ward`, `Disrupt Bash` (interrupt), `Gale Shatter` (Gale AoE), `Celestial Bastion` (100-energy Ember Burst + party ward)
  - **Cleric (Healer, `-class 1`)**: `Radiant Bolt` (3-hit combo), `Holy Mend`, `Purify Pulse` (dispel), `Sanctuary`, `Radiant Bloom` (Frost AoE heal + frost pulse), `Astral Benediction` (100-energy Gale Burst party heal + cleanse)
  - **Arcanist (DPS, `-class 2`)**: `Arcane Bolt` (3-hit combo), `Solar Burn`, `Counterspell` (interrupt), `Starfall`, `Storm Nova` (Storm AoE), `Celestial Cataclysm` (100-energy Ember guaranteed-crit meteor Burst)
  - **Skill Book & Upgrades (`V`)**: Level every active skill from `Lv.1` to `Lv.5` (`+12%` effectiveness per rank) using Gold & Aether Shards, with live Elemental Energy gauge (`0..100`) and 3-hit combo indicator on the 6-slot action bar.
- **640 m × 640 m Four-Biome Open World & World Map (`M`)**: 8×8 chunked heightfield continent with shader multi-biome splatting across **Windrise Plains** (Sanctuary Town), **Dragonfrost Peaks**, **Amber Canyon**, and **Emerald Wetlands** (lake & Sunken Temple); **8 Aether Obelisks / Waypoints**, **16 Treasure Chests**, **12 Skyseeds (`+10` permanent Max Stamina each)**, **6 Gale Updrafts**, **12 gathering nodes**, and **27 wild monster camps + 2 World Bosses**. `M` opens the contour **World Map** with pan/zoom (`0.8×..3.0×`), region fog-of-war, click-to-teleport, and custom tracking pins shown on the top compass.
- **Elemental Reactions, Critical Hits & Floating Combat Numbers**: Skills apply `Ember`, `Frost`, `Storm`, and `Gale` auras that detonate into **Steamburst**, **Flashfire**, **Brittlecharge** (DEF expose), and **Galespread**, paired with critical hits and 3D-projected floating combat popups.
- **Dungeons, Raids and Four Difficulty Tiers**:
  - **Three 5-player dungeon wings and three 10-player raid bosses (`data/encounters.yaml`)**: `Aether Spire` (`Aether Sentinel`), `Frostspire Sanctum` (`Glacial Sovereign`), `Astral Citadel` (`Astral Arbiter`), and the Abyssal Sanctum raid (`Abyssal Warden`, `Frostfire Twins`, `Eclipse Emperor`). Every boss has its own signature mechanic and a phase-2 rotation built from data-driven primitives (nova, interrupt, stack soak, tank buster, donut, explosive orbs, summoned adds).
  - **Four difficulty tiers**: `Normal` (1.0× HP), `Heroic` (1.5×), `Mythic` (2.2×), and `Mythic Ascent` (2.8× HP with keystone levels and rotating affixes), with matching reward multipliers.
  - **18 Class Talents (`N`)**: 6 investable talents across 2 specialization branches per class (1 point per level, full reset supported).
  - **Equipment Enhancement (`+0..+10`), Consumables (`Q` / `7`) & Merchant Shop**: Spend Gold & Shards to enhance equipment slots, buy potions & gear from Merchant Liora, and drink Health/Mana Potions mid-combat.
  - **24 quests** across main story, side quests (including a three-leg continental expedition chain through Dragonfrost Peaks, Amber Canyon, and Emerald Wetlands), daily and weekly commissions (including a weekly Abyssal Sanctum raid quest), and world bounties.
  - **Yarn Spinner Branching NPC Dialogue (`E`)**: 6 Town NPCs (Forgemaster, Quest Keeper, Merchant, Dungeon Guide, Class Trainer, Sanctuary Guard) powered by `pkg/dialogue.Runner` (`data/npc.yarn`).
- **MMO Social Layer**: A server-wide `SocialHub` shared by every room provides online presence, guilds (ranks, perks, shop, guild chat), friends (requests, gifts, block list), whispers, cross-room LFG and PvP queues, leaderboards, an Auction House whose listed items are held in escrow until sold or returned, and a mail courier that delivers letters to characters in any room or offline. Live operations (announcements, player reports, bans and mutes persisted in the store, anti-cheat alerts) run through the `LiveOpsHub` and the token-protected `/admin/*` HTTP API.
- **Accounts**: `pkg/auth` implements account registration and login (bcrypt password hashes, HMAC-signed session tokens, per-IP login throttling with trusted-proxy support, up to 8 characters per account) and signs the join tokens the game server verifies. The client shows a login screen when connecting to a dedicated server; `-auth-url` overrides the account API address (default: the server host on port 8445) and `-auth-token` joins directly with a pre-issued token.
- **Complete Graphical MMO UI**: Real-time radar minimap + World Map (`M`), Character / Equipment panel (`C`), 48-slot Bag, Enhancement & Forge (`B`), Quest Log (`L`), Combat DPS/HPS Meter (`P`), Friends (`O`), Party (`[`), Guild (`]`), Auction House (`Y`), Group Finder (`I`), Professions (`K`), chat channels with slash commands (`/roll`, `/ready`, `/help`, `/friend add`), Server Room Browser (`MsgRoomList`), procedural SFX for every combat event kind and seamless looping hub, dungeon, and boss BGM (`pkg/sfx`; the client plays the boss theme while a dungeon boss is engaged), maximized Chinese GUI, custom Aether crest logo, and automatic local save persistence.
- **Cel-Shaded 3D Renderer + Hand-Painted Art & Custom `.glb` Avatars**: Real-time **3×3 PCF directional shadow mapping**, aerial perspective distance fog, vertex wind sway, embedded hand-painted sky panorama, grass and stone textures, anime class portraits, and RPG item icons (`apps/client/assets/art/`), half-resolution Bloom + FXAA post-processing (`PostStack3D` with SSAO disabled), 6-part sculpted 16-bone anime heroes (`pkg/toonchar`) with `anim3d.SpringBones` hair/cape physics, optional **`-avatar <model.glb>`** custom glTF/VRM hero import, LMB quick-attack + hit camera shake + 12-particle elemental bursts, and Boss Phase/Reaction banners.
- **Headless Load Testing**: Run `cmd/loadtest` to drive concurrent simulated players across multiple rooms over WebSocket.

## Quick Start

### Play locally (embedded authoritative server + AI trinity)

```sh
make dev-client
```

Controls:
- `WASD` / Arrow keys: Move (moving interrupts active spell casts)
- Left mouse click: Basic attack · Left mouse drag: Orbit & pitch camera · Mouse wheel: Zoom camera
- `Space`: Jump / deploy Wind Glider mid-air (soar higher inside Gale Updrafts) · `Shift`: Dodge-Dash with i-frames
- `1`–`6` (or click the 6-slot action bar): `1`/LMB 3-hit combo, `2`–`4` core skills, `5` Elemental AoE, `6` 100-energy Elemental Burst · `V`: Skill Book & Upgrades · `Q` / `7`: Health / Mana Potions · `Tab`: Cycle Boss / Adds · `F1`–`F3`: Select ally
- Optional custom hero model: `cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`
- `C`: Character & Equipment · `B`: 48-slot Bag, Enhancement & Forge · `L`: Quest Log · `M`: World Map · `K`: Professions · `O`: Friends · `[` / `]`: Party / Guild · `Y`: Auction House · `I`: Group Finder
- `E`: Interact with Town NPCs and gathering nodes · `F`: Pick up loot · `Z`: Mount · `G`: Fly toggle (hold `X` to descend) · `T`: Teleport waypoints · `8`: Auto-equip · `9`: Quick forge · `` ` ``: Auto-run
- `Enter`: Chat (supports `/roll` and `/roll <max>`) · `H`: Hub / Dungeon toggle · `J`: Cycle dungeon wings · `R`: Restart encounter
- Every default key drives exactly one action; all of them except movement, `Tab`, `F1`–`F3`, `Space`, `Shift`, `Enter` and `Esc` can be rebound in the UI Add-ons panel (`F7`).
- Game controller (standard layout): left stick move, right stick camera, `X`/Square attack, `LB` `RB` `LT` `RT` skills 2–5, right-stick click skill 6, `A` jump, `B` dash, `Y` interact, D-pad potions / target / loot, `Start` menu, `Back` map.
- Touch screens (iOS, Android, mobile web): floating move stick on the left, attack / jump / dash / interact / skill 2–6 / potion / target buttons on the right, one-finger drag on the world to orbit the camera. The controls appear on the first touch and hide again when a keyboard or controller is used.
- Saves: native builds keep characters in SQLite under the OS config directory; the web build keeps them in the browser's local storage. If neither can be opened, the lobby shows a warning that progress only lives in memory.

### Play multiplayer against a local dedicated server

Terminal 1 (start the authoritative server on loopback without accounts):

```sh
make run-server
```

Terminal 2+ (launch clients; without `-room` they join the open-world hub shards, with `-room` they share a tagged room):

```sh
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -name Cleric -class 1
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

## Running a server

`cmd/server` is a single static binary (`make build-server`, `CGO_ENABLED=0`). It refuses unsafe public configurations instead of guessing: a non-loopback `-ws`, `-udp` or `-auth-addr` requires `-auth-secret` (or the development-only `-allow-anonymous`), `-gm-users` requires `-auth-secret`, and a non-loopback `-metrics` requires `-admin-token`.

### Listeners and flags

| Flag | Default | Purpose |
|---|---|---|
| `-ws` | `:8443` | Game WebSocket (`ws://`, or `wss://` with `-tls-cert`/`-tls-key`). Empty disables. |
| `-udp` | `:8444` | Game UDP transport for native clients. Empty disables. |
| `-auth-addr` | `:8445` | Account API: `POST /auth/register`, `POST /auth/login`, `GET/POST /auth/characters`, `POST /auth/characters/delete`, `GET /auth/info`. Empty disables. |
| `-metrics` | `127.0.0.1:8081` | `/healthz`, `/readyz` (fails when a room loop stalls or the store stops answering), `/metrics` (Prometheus text, including save-queue and social-queue backlog), and the `/admin/*` live-ops API. |
| `-auth-secret` | empty | HMAC-SHA256 secret for session tokens and signed join tokens. Keep it stable across restarts or every session is invalidated. |
| `-admin-token` | empty | Bearer token (`Authorization: Bearer …` or `X-Admin-Token`) for `/admin/ops`, `/admin/announce`, `/admin/ban`, `/admin/unban`. Empty denies every admin request. |
| `-allowed-origins` | empty (any) | Comma-separated browser origins (`https://play.example.com`) allowed to open WebSockets and call the account API. The server logs a WARNING when `-auth-secret` is set and this is empty on a non-loopback `-ws`. |
| `-trusted-proxies` | empty | CIDRs/IPs of reverse proxies whose `X-Forwarded-For` names the client for login throttling. |
| `-tls-cert` / `-tls-key` | empty | PEM pair used by the WebSocket, account, and non-loopback metrics listeners. |
| `-hub` | `true` | Open-world hub shards + per-party instances (`false`: legacy dungeon-only rooms). |
| `-hub-size` / `-instance-size` | `50` / `10` | Player caps per hub shard and per dungeon/raid instance. |
| `-room-size` / `-max-rooms` | `5` / `64` | Player cap of tagged rooms and the total active-room cap. |
| `-gm-users` | empty | Comma-separated GM character names. |
| `-save-dir` / `-db` | `./saves` / empty | Saves go to `<save-dir>/aether.db` (pure-Go SQLite in WAL mode) unless `-db` names another SQLite path. `pkg/progression` also understands `postgres://` DSNs, but the stock binary does not register a PostgreSQL driver, so such a DSN fails at startup. With both empty, saves live in memory only. |
| `-bots` / `-rate` / `-idle` | `true` / 30 Hz / `2m` | AI role fill-ins, simulation tick rate, empty-room encounter timeout. |

### TLS and reverse-proxy layout

Either terminate TLS in the server with `-tls-cert`/`-tls-key`, or run it on private addresses behind a reverse proxy (nginx, Caddy, a cloud load balancer) that terminates TLS and forwards:

- `wss://play.example.com/` → `ws://10.0.0.5:8443` (WebSocket upgrade headers passed through)
- `https://play.example.com/auth/` → `http://10.0.0.5:8445` (set `-trusted-proxies` to the proxy's address so login throttling sees real client IPs)
- Keep `-metrics` on loopback or a private network and scrape it from there; only expose it publicly together with `-admin-token` and TLS.

A typical public start:

```sh
aether-server -auth-secret "$AETHER_AUTH_SECRET" -admin-token "$AETHER_ADMIN_TOKEN" \
  -allowed-origins https://play.example.com -trusted-proxies 10.0.0.2 \
  -save-dir /var/lib/aether
```

Clients connect with `-ws wss://play.example.com` and find the account API on the same host at port 8445 unless `-auth-url https://play.example.com` says otherwise.

### Docker

The repository ships a minimal multi-stage `Dockerfile` for the dedicated server (static binary on a distroless non-root image, saves under `/data`):

```sh
docker build -t aether-server .
docker run -p 8443:8443 -p 8444:8444/udp -p 8445:8445 -v aether-data:/data aether-server \
  -auth-secret "$AETHER_AUTH_SECRET" -allowed-origins https://play.example.com
```

### Backups

All persistent state (characters, accounts, guilds, auction listings, mail, friends, sanctions) lives in the one database. For SQLite, take online backups with `sqlite3 /data/aether.db ".backup '/backups/aether-$(date +%F).db'"` (safe while the server runs in WAL mode) or copy the `aether.db`, `aether.db-wal` and `aether.db-shm` files together while the server is stopped. Restore by stopping the server and putting the backup in place of `aether.db`.

## Naming

Aether is an original setting. Every place, character, element, reaction, item and system name in the game is our own and must not borrow names from existing games:

- Elements: `Ember` (火), `Frost` (冰), `Storm` (雷), `Gale` (风), `Tide` (水). Reactions: `Steamburst` (蒸爆, Ember + Frost), `Flashfire` (闪燃, Ember + Storm), `Brittlecharge` (脆雷, Frost + Storm), `Galespread` (风散, Gale + any).
- World: the `Windrise` (风起) plains around Sanctuary Town, `Aether Obelisks` (以太方尖碑) as teleport waypoints, `Skyseeds` (灵种) as the stamina collectibles, `Gale Updrafts` for the glider currents.
- Systems: `Mythic Ascent` (史诗秘境) keystone dungeons with `秘境钥石` keystones, `秘法战技` / `奥义爆发` for the elemental skill and burst slots, the `Sanctuary Homestone` (归乡石) recall item.

`internal/repocheck` enforces this: its denylist test fails when a known name from another game appears in code, data, assets or docs. Old save IDs that were renamed are remapped on load (`data/items.yaml` `renamed:` and `pkg/progression/legacy_ids.go`), which are the only places allowed to spell them.

## Test & Verify

```sh
make test          # unit + loopback + WebSocket integration tests with -race
make test-headless # headless NSGo client gameplay & 3D Toon pixel render tests
make vet-all       # native + Linux + Windows + WebAssembly go vet
make build-server  # pure-Go static dedicated server binary
```

See [ARCHITECTURE.md](ARCHITECTURE.md) for the monorepo design and [README.zh-CN.md](README.zh-CN.md) for Chinese documentation.
