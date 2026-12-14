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
- **640 m × 640 m Four-Biome Open World & World Map (`M`)**: 8×8 chunked heightfield continent with shader multi-biome splatting across **Windrise Plains** (Sanctuary Town), **Dragonfrost Peaks**, **Amber Canyon**, and **Emerald Wetlands** (lake & Sunken Temple); **8 Aether Obelisks / Waypoints**, **16 Treasure Chests**, **12 Skyseeds (`+10` permanent Max Stamina each)**, **6 Gale Updrafts**, **16 gathering nodes**, **33 wild monster camps + 2 World Bosses**, and **five walled travel districts** (canal town, mountain shrine, fjord village, desert temple city, white-walled bay) with walkable roofs, bridges and canal decks. `M` opens the contour **World Map** with pan/zoom (`0.8×..3.0×`), region fog-of-war, click-to-teleport, direct travel to the districts, and custom tracking pins shown on the top compass.
- **Elemental Reactions, Critical Hits & Floating Combat Numbers**: Skills apply `Ember`, `Frost`, `Storm`, and `Gale` auras that detonate into **Steamburst**, **Flashfire**, **Brittlecharge** (DEF expose), and **Galespread**, paired with critical hits and 3D-projected floating combat popups.
- **Dungeons, Raids and Four Difficulty Tiers**:
  - **Three 5-player dungeon wings and three 10-player raid bosses (`data/encounters.yaml`)**: `Aether Spire` (`Aether Sentinel`), `Frostspire Sanctum` (`Glacial Sovereign`), `Astral Citadel` (`Astral Arbiter`), and the Abyssal Sanctum raid (`Abyssal Warden`, `Frostfire Twins`, `Eclipse Emperor`). Every boss has its own signature mechanic and a phase-2 rotation built from data-driven primitives (nova, interrupt, stack soak, tank buster, donut, explosive orbs, summoned adds).
  - **Four difficulty tiers**: `Normal` (1.0× HP), `Heroic` (1.5×), `Mythic` (2.2×), and `Mythic Ascent` (2.8× HP with keystone levels and rotating affixes), with matching reward multipliers.
  - **18 Class Talents (`N`)**: 6 investable talents across 2 specialization branches per class (1 point per level, full reset supported).
  - **Equipment Enhancement (`+0..+10`), Consumables (`Q` / `7`) & Merchant Shop**: 127 item definitions (`data/items.yaml`) and 11 forge recipes (`data/recipes.yaml`); spend Gold & Shards to enhance equipment slots, buy potions & gear from Merchant Liora, and drink Health/Mana Potions mid-combat.
  - **58 quests** across main story, side quests (including a three-leg continental expedition chain through Dragonfrost Peaks, Amber Canyon, and Emerald Wetlands), daily and weekly commissions (including a weekly Abyssal Sanctum raid quest), and world bounties.
  - **Yarn Spinner Branching NPC Dialogue (`E`)**: 10 NPCs, six in Sanctuary Town (Forgemaster, Quest Keeper, Merchant, Dungeon Guide, Class Trainer, Sanctuary Guard) and one outpost quest giver in each of the four biomes, powered by `pkg/dialogue.Runner` (`data/npc.yarn`).
- **MMO Social Layer**: A server-wide `SocialHub` shared by every room provides online presence, guilds (ranks, perks, shop, guild chat), friends (requests, gifts, block list), whispers, cross-room LFG and PvP queues, leaderboards, an Auction House whose listed items are held in escrow until sold or returned, and a mail courier that delivers letters to characters in any room or offline. Live operations (announcements, player reports, bans and mutes persisted in the store, anti-cheat alerts) run through the `LiveOpsHub` and the token-protected `/admin/*` HTTP API.
- **Accounts**: `pkg/auth` implements account registration and login (bcrypt password hashes, HMAC-signed session tokens, per-IP login throttling with trusted-proxy support, up to 8 characters per account) and signs the join tokens the game server verifies. The client shows a login screen when connecting to a dedicated server; `-auth-url` overrides the account API address (default: the server host on port 8445) and `-auth-token` joins directly with a pre-issued token.
- **Complete Graphical MMO UI**: Real-time radar minimap + World Map (`M`), Character / Equipment panel (`C`), 48-slot Bag, Enhancement & Forge (`B`), Quest Log (`L`), Combat DPS/HPS Meter (`P`), Friends (`O`), Party (`[`), Guild (`]`), Auction House (`Y`), Group Finder (`I`), Professions (`K`), chat channels with slash commands (`/roll`, `/ready`, `/help`, `/friend add`), Server Room Browser (`MsgRoomList`), procedural SFX for every combat event kind and seamless looping hub, dungeon, and boss BGM (`pkg/sfx`; the client plays the boss theme while a dungeon boss is engaged), maximized Chinese GUI, custom Aether crest logo, and automatic local save persistence.
- **Cel-Shaded 3D Renderer + Hand-Painted Art & Custom `.glb` Avatars**: Real-time **3×3 PCF directional shadow mapping**, aerial perspective distance fog, vertex wind sway, an embedded sky panorama, grass, stone, roof and timber textures, class portraits, dungeon banners and bag art (`apps/client/assets/art/`), painted item and skill icons and terrain, building and foliage sheets downloaded after login (`apps/client/resources/zones/`), with item and skill icons drawn as vector art by Go code (`apps/client/icons_gen.go`) until the painted ones arrive, half-resolution Bloom + FXAA post-processing (`PostStack3D` with SSAO disabled), 6-part sculpted 16-bone anime heroes (`pkg/toonchar`) with `anim3d.SpringBones` hair/cape physics, optional **`-avatar <model.glb>`** custom glTF/VRM hero import, LMB quick-attack + hit camera shake + 12-particle elemental bursts, and Boss Phase/Reaction banners.
- **Headless Load Testing**: Run `cmd/loadtest` to drive concurrent simulated players across multiple rooms over WebSocket.

## Quick Start

### Play locally (embedded authoritative server + AI trinity)

```sh
make dev-client
```

Controls (the [player guide](docs/player-guide.md) covers every input device, class, dungeon and system in depth):
- Mouse: left click is the basic attack, left drag orbits and pitches the camera, the wheel zooms. Moving interrupts an active cast.
- `1`–`6` (or click the 6-slot action bar): `1`/LMB 3-hit combo, `2`–`4` core skills, `5` Elemental AoE, `6` 100-energy Elemental Burst. `Space` jumps and deploys the glider mid-air (soar higher inside Gale Updrafts); `Shift` is a dodge-dash with i-frames.
- Optional custom hero model: `cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`. A single skin with a recognizable hip joint and up to 128 joints can play baked skeletal clips named `idle`, `walk`, `run`, `jump`, `swim`, `fly`, `cast` and `down`. Use baked hair and skirt animation for secondary motion. Missing actions use the procedural rig. The server controls travel and jump height.
- Game controller (standard layout): left stick move, right stick camera, `X`/Square attack, `LB` `RB` `LT` `RT` skills 2–5, right-stick click skill 6, `A` jump, `B` dash, `Y` interact, D-pad potions / target / loot, `Start` menu, `Back` map.
- Touch screens (iOS, Android, mobile web): floating move stick on the left, attack / jump / dash / interact / skill 2–6 / potion / target buttons on the right, one-finger drag on the world to orbit the camera. The controls appear on the first touch and hide again when a keyboard or controller is used.
- Saves: native builds keep characters in SQLite under the OS config directory; the web build keeps them in the browser's local storage. If neither can be opened, the lobby shows a warning that progress only lives in memory.

The keyboard has 56 default key bindings. Each key drives exactly one action; everything except movement, targeting, jump, dash, chat and `Esc` can be rebound in the UI Add-ons panel. The table is generated from `apps/client/ui_addons.go`:

<details>
<summary>Default keyboard bindings</summary>

<!-- generated:keys begin (internal/docscheck) -->
| Key | Action | Rebindable |
|---|---|---|
| `A` / `←` | Move left | no |
| `D` / `→` | Move right | no |
| `W` / `↑` | Move forward | no |
| `S` / `↓` | Move back | no |
| `Tab` | Cycle target | no |
| `F1` | Select party member 1 | no |
| `F2` | Select party member 2 | no |
| `F3` | Select party member 3 | no |
| `Space` | Jump / glide | no |
| `Shift` | Dodge-dash | no |
| `Enter` | Chat | no |
| `Esc` | Cancel / menu | no |
| `1` | Skill slot 1 (combo attack) | yes |
| `2` | Skill slot 2 (core skill) | yes |
| `3` | Skill slot 3 (shield / mitigation) | yes |
| `4` | Skill slot 4 (interrupt / control) | yes |
| `5` | Skill slot 5 (elemental skill) | yes |
| `6` | Skill slot 6 (burst) | yes |
| `Q` | Health potion | yes |
| `7` | Mana potion | yes |
| `R` | Restart the encounter | yes |
| `Z` | Summon / dismiss mount | yes |
| `E` | Interact / talk / gather | yes |
| `F` | Pick up loot | yes |
| `G` | Fly / land | yes |
| `X` | Descend while flying (hold) | yes |
| `` ` `` | Auto-run | yes |
| `/` | Walk / run | yes |
| `T` | Waypoint teleport | yes |
| `8` | Equip better gear | yes |
| `9` | Quick forge | yes |
| `H` | Hub / dungeon | yes |
| `J` | Next dungeon wing | yes |
| `.` | Set / clear focus target | yes |
| `C` | Character | yes |
| `B` | Bag & enhancement | yes |
| `V` | Skill book | yes |
| `N` | Talents | yes |
| `L` | Quest log | yes |
| `M` | World map | yes |
| `P` | Damage meter | yes |
| `,` | Combat log | yes |
| `O` | Friends | yes |
| `[` | Party | yes |
| `]` | Guild | yes |
| `Y` | Auction House | yes |
| `I` | Group Finder | yes |
| `U` | Shop | yes |
| `K` | Professions | yes |
| `F4` | Companions & summons | yes |
| `F5` | Achievements & titles | yes |
| `F6` | Events & season | yes |
| `F7` | UI add-ons & keybinds | yes |
| `F8` | Operations & safety | yes |
| `F9` | Hall of Glory (PvP, reputation, homestead, leaderboards, codex) | yes |
| `F10` | Help & guides | yes |
<!-- generated:keys end -->

</details>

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

`cmd/server` is a single static binary (`make build-server`, `CGO_ENABLED=0`). It refuses unsafe public configurations instead of guessing: a non-loopback `-ws`, `-udp` or `-auth-addr` requires `-auth-secret` (or the development-only `-allow-anonymous`), `-gm-users` requires `-auth-secret`, a public authenticated `-ws` requires `-allowed-origins`, a non-loopback `-metrics` requires `-admin-token`, and a non-loopback WebSocket, account or metrics listener requires TLS (`-tls-cert`/`-tls-key`) or `-behind-proxy`. On `SIGTERM` or `SIGINT` it stops accepting logins, broadcasts a `-shutdown-countdown` to online players, then stops the rooms and flushes every save before exiting.

Saves go to `<save-dir>/aether.db` (pure-Go SQLite in WAL mode) unless `-db` names another SQLite path. `pkg/progression` also understands `postgres://` DSNs, but the stock binary does not register a PostgreSQL driver, so such a DSN fails at startup. With both empty, saves live in memory only. The save database is at schema version 71; older databases are migrated forward on start.

### Listeners and flags

Every flag of `aether-server` (this table is generated from `aether-server -h`, and `internal/docscheck` fails when it drifts from the flag definitions in `cmd/server/main.go`):

<!-- generated:server-flags begin (internal/docscheck) -->
| Flag | Default | Purpose |
|---|---|---|
| `-admin-token` | `""` | required bearer/X-Admin-Token for /admin/* endpoints (empty denies all /admin/* requests; required when -metrics is not loopback, then at least 32 bytes). Prefer -admin-token-file or AETHER_ADMIN_TOKEN: command-line arguments are visible to every local user |
| `-admin-token-file` | `""` | read -admin-token from this file (surrounding whitespace trimmed) |
| `-afk-kick-after` | `0s` | save and disconnect a player idle this long (0: 5 minutes after -afk-timeout) |
| `-afk-timeout` | `15m0s` | flag a player idle this long as AFK: out of the group finders, no World Boss or PvP credit |
| `-allow-anonymous` | `false` | development only: allow joining without accounts on non-loopback addresses when -auth-secret is empty |
| `-allow-any-origin` | `false` | development only: accept WebSockets from any web page on a public authenticated -ws without -allowed-origins |
| `-allowed-origins` | `""` | comma-separated browser Origins (scheme://host) allowed to open WebSockets and call the account API cross-origin; required for a public authenticated -ws unless -allow-any-origin |
| `-auth-addr` | `":8445"` | HTTP listen address for the account API: POST /auth/register, /auth/login, /auth/password, GET/POST /auth/characters, POST /auth/characters/delete and /auth/characters/restore (empty disables) |
| `-auth-secret` | `""` | HMAC-SHA256 secret for account sessions and signed MsgJoin tokens; required on non-loopback addresses unless -allow-anonymous, then at least 32 bytes. Prefer -auth-secret-file or AETHER_AUTH_SECRET: command-line arguments are visible to every local user |
| `-auth-secret-file` | `""` | read -auth-secret from this file (surrounding whitespace trimmed) |
| `-backup-dir` | `""` | directory for online SQLite backups taken by -backup-interval and POST /admin/backup (empty disables backups) |
| `-backup-interval` | `0s` | take a scheduled backup into -backup-dir this often (0 disables the schedule) |
| `-backup-keep` | `14` | number of newest backups to keep in -backup-dir |
| `-bcrypt-cost` | `10` | bcrypt work factor for new password hashes (10..31) |
| `-behind-proxy` | `false` | the WebSocket, account and metrics listeners sit behind a TLS-terminating reverse proxy: allow plaintext on non-loopback addresses (without it, or -tls-cert/-tls-key, the server refuses to start) |
| `-bots` | `true` | fill missing Tank/Healer/DPS roles with AI party companions |
| `-cheat-lockout` | `10m0s` | how long a character kicked by the anti-cheat escalation may not log in |
| `-cheat-strikes` | `5` | anti-cheat strikes within -cheat-window that kick a player |
| `-cheat-window` | `1m0s` | window in which -cheat-strikes anti-cheat strikes escalate to a temporary kick |
| `-db` | `""` | database DSN or SQLite path (e.g. ./saves/aether.db, sqlite://..., or postgres://...) |
| `-gm-users` | `""` | comma-separated list of authorized GM character names (default: none) |
| `-heartbeat-timeout` | `15s` | drop a WebSocket or UDP connection that answers no heartbeat ping for this long (3s..30s; the server pings every third of it) |
| `-hub` | `true` | quick-join large open-world hub shards and run every dungeon in its own per-party instance room (false: legacy dungeon-only rooms) |
| `-hub-size` | `50` | maximum players per open-world hub shard (with -hub) |
| `-idle` | `2m0s` | stop an empty room's encounter after this duration |
| `-instance-size` | `10` | maximum players per dungeon/raid instance room (with -hub) |
| `-log-json` | `false` | write logs as JSON lines instead of text |
| `-log-level` | `"info"` | minimum log level: debug, info, warn or error |
| `-max-instance-rooms` | `0` | maximum concurrent dungeon/raid instance rooms, counted separately from -max-rooms; parties entering while it is reached wait in a queue (0: instances are limited by -max-rooms only) |
| `-max-rooms` | `64` | maximum concurrent active rooms (DoS protection) |
| `-metrics` | `"127.0.0.1:8081"` | HTTP listen address for /healthz, /readyz, /metrics, and /admin/* (empty disables) |
| `-min-client-version` | `2` | oldest client protocol version accepted (this server speaks v3; clients without a version field count as v2) |
| `-motd-file` | `""` | JSON file with the login message and version notes ({"text":{"zh-CN":…,"en":…},"notes":{…},"version":…}), applied at startup; POST /admin/motd edits it live |
| `-rate` | `30` | fixed authoritative simulation tick rate in Hz (10..120) |
| `-register-limit` | `20` | account registrations allowed per client IP per hour |
| `-room-size` | `5` | maximum players per tagged (private lobby) room |
| `-save-dir` | `"./saves"` | directory for default SQLite DB (empty uses in-memory store unless -db is set) |
| `-shutdown-countdown` | `10s` | on SIGTERM/SIGINT, refuse new logins and broadcast a shutdown countdown to online players for this long before the rooms stop and every save is flushed |
| `-tls-cert` | `""` | PEM certificate for wss:// and https:// on the WebSocket, account and non-loopback metrics listeners (requires -tls-key) |
| `-tls-key` | `""` | PEM private key matching -tls-cert |
| `-token-prefix` | `""` | optional required handshake token prefix |
| `-trusted-proxies` | `""` | comma-separated CIDRs or IPs of reverse proxies in front of the account API; only their X-Forwarded-For names the client for login throttling |
| `-udp` | `":8444"` | UDP listen address (empty disables UDP; UDP sessions are always encrypted) |
| `-ws` | `":8443"` | WebSocket listen address (empty disables WebSocket) |
<!-- generated:server-flags end -->

### TLS and reverse-proxy layout

Either terminate TLS in the server with `-tls-cert`/`-tls-key`, or run it on private addresses behind a reverse proxy (nginx, Caddy, a cloud load balancer) that terminates TLS, and pass `-behind-proxy`:

```text
                       +---------------------------+        +-------------------------------+
 browser / client ---> | reverse proxy (TLS, :443) | -----> | aether-server                 |
   wss://play.example.com/      -> ws://10.0.0.5:8443        |  -ws 10.0.0.5:8443            |
   https://play.example.com/auth/ -> http://10.0.0.5:8445    |  -auth-addr 10.0.0.5:8445     |
                       +---------------------------+        |  -metrics 127.0.0.1:8081      |
 native client --------- UDP :8444 (netplay encrypts every session) --> -udp :8444          |
                                                            +-------------------------------+
```

- `wss://play.example.com/` → `ws://10.0.0.5:8443` (pass the WebSocket upgrade headers through).
- `https://play.example.com/auth/` → `http://10.0.0.5:8445` (set `-trusted-proxies` to the proxy's address so login throttling sees real client IPs).
- UDP `:8444` goes straight to the server; netplay encrypts every UDP session, so it needs no proxy.
- Keep `-metrics` on loopback or a private network and scrape it from there; only expose it together with `-admin-token` and TLS, and never route `/admin/*` through the public proxy.

A typical public start behind a proxy at 10.0.0.2:

```sh
# AETHER_AUTH_SECRET and AETHER_ADMIN_TOKEN (32+ random bytes each) are read from the environment; -auth-secret-file / -admin-token-file read them from files.
aether-server -behind-proxy \
  -allowed-origins https://play.example.com -trusted-proxies 10.0.0.2 \
  -ws 10.0.0.5:8443 -auth-addr 10.0.0.5:8445 -save-dir /var/lib/aether
```

Clients connect with `-ws wss://play.example.com` and find the account API on the same host at port 8445 unless `-auth-url https://play.example.com` says otherwise. When the proxy serves the account API on 443 (as in the layout above and `deploy/Caddyfile`), pass `-auth-url https://play.example.com`.

### Docker, Compose and systemd

The root `Dockerfile` is a multi-stage build: a `golang` stage compiles the static `CGO_ENABLED=0` binary, and the runtime stage is `gcr.io/distroless/static-debian12:nonroot` (no shell, runs as the non-root user 65532, about 21 MB). Saves and backups live on the `/data` volume, and `docker stop` sends `SIGTERM`, which runs the shutdown countdown and flushes saves; give it a stop timeout longer than `-shutdown-countdown`. `scripts/container-check.sh` (run by CI) builds the image and fails when it is 40 MB or larger, runs as root, lacks the `/data` volume, or does not exit cleanly on `SIGTERM`.

```sh
docker build -t aether-server .
docker run --stop-timeout 60 -p 8443:8443 -p 8444:8444/udp -p 8445:8445 \
  -e AETHER_AUTH_SECRET -v aether-data:/data -v /etc/aether/tls:/tls:ro aether-server \
  -tls-cert /tls/fullchain.pem -tls-key /tls/privkey.pem \
  -allowed-origins https://play.example.com
```

Two complete deployments are committed under `deploy/`:

- `deploy/docker-compose.yml` with `deploy/Caddyfile`: Caddy terminates TLS with automatic certificates and proxies `/auth/*` and every WebSocket upgrade to the server, which runs with `-behind-proxy` on the compose network; only UDP `8444` is published directly, and the metrics/admin listener only on the host's loopback (`127.0.0.1:8081`). Set `AETHER_DOMAIN`, `AETHER_AUTH_SECRET` and `AETHER_ADMIN_TOKEN` in `deploy/.env`, then `docker compose -f deploy/docker-compose.yml up -d`. Clients connect with `-ws wss://<domain> -auth-url https://<domain>`. The service has a 40 s `stop_grace_period`, enough for the default countdown and the final save flush.
- `deploy/aether-server.service`: a hardened systemd unit for a bare-metal or VM install behind nginx or Caddy on the same host. It runs as the `aether` user with saves in `/var/lib/aether`, reads secrets from `/etc/aether/aether.env`, keeps the WebSocket, account and metrics listeners on loopback, takes a backup every 6 hours, and stops with `SIGTERM` and a 30 s countdown.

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
make docs-check    # README / ARCHITECTURE / AGENTS / player guide counts, flag and key tables against the code
make fuzz-protocol # every pkg/protocol decoder fuzzed for FUZZTIME (default 30s) each
make loadtest-smoke # real server + 24 WebSocket bots, then a clean SIGTERM shutdown
make web-size      # gzip size of the js/wasm build against the 25 MB login budget
make container-check # Docker image: distroless, non-root, /data volume, under 40 MB, clean SIGTERM
```

CI (`.github/workflows/ci.yml`) runs all of these except `make web-size` on every push and pull request (the web build is about 33 MB gzip today because every model is embedded in the wasm, so that budget is not enforced yet), plus `gofmt -l` and `go vet` for the native, `linux`, `windows`, `darwin`, `js/wasm`, `android` and `ios` targets. After changing game data, flags or keybinds, regenerate the generated docs with `AETHER_WRITE_DOCS=1 go test ./internal/docscheck`.

See [ARCHITECTURE.md](ARCHITECTURE.md) for the monorepo design and [README.zh-CN.md](README.zh-CN.md) for Chinese documentation.
