# Operator runbook

How to deploy, configure, watch and moderate the dedicated server (`cmd/server`), and what to do when something breaks. Backups and character rollback are covered in more detail in [backup.md](backup.md); room internals and capacity in [server-runtime.md](server-runtime.md) and [loadtest.md](loadtest.md).

## Listeners

One process serves four listeners:

| Listener | Flag (default) | Serves |
| --- | --- | --- |
| Game WebSocket | `-ws` (`:8443`) | Browser and desktop clients (`ws://` or `wss://`) |
| Game UDP | `-udp` (`:8444`) | Native clients; always encrypted end to end by the server |
| Account API | `-auth-addr` (`:8445`) | `/auth/register`, `/auth/login`, `/auth/password`, `/auth/characters` (+ `/delete`, `/restore`), `/auth/info`, and `GET /auth/motd` (login message) |
| Metrics and admin | `-metrics` (`127.0.0.1:8081`) | `/healthz`, `/readyz`, `/metrics`, `/admin/*` |

The server refuses to start with an unsafe public setup: a non-loopback WebSocket, account or metrics listener without TLS (`-tls-cert`/`-tls-key`) or `-behind-proxy`; an authenticated public WebSocket without `-allowed-origins`; a non-loopback metrics listener without `-admin-token`; a non-loopback game listener without `-auth-secret` (unless `-allow-anonymous`); an `-auth-secret` shorter than 32 bytes on a public game or account listener, or an `-admin-token` shorter than 32 bytes on a public metrics listener.

Pass the secrets through the environment (`AETHER_AUTH_SECRET`, `AETHER_ADMIN_TOKEN`) or files (`-auth-secret-file`, `-admin-token-file`), not as `-auth-secret`/`-admin-token` arguments: every local user can read a process's command line. An address that sends 10 bad admin tokens within a minute gets `429` until the oldest failure is a minute old.

## Deploy

### Binary

```sh
make build-server                     # CGO_ENABLED=0 go build -o bin/aether-server ./cmd/server
export AETHER_AUTH_SECRET AETHER_ADMIN_TOKEN   # 32+ random bytes each, e.g. from a secrets manager
./bin/aether-server \
  -save-dir /var/lib/aether \
  -tls-cert /etc/aether/tls/fullchain.pem -tls-key /etc/aether/tls/privkey.pem \
  -allowed-origins https://play.example.com \
  -backup-dir /var/lib/aether/backups -backup-interval 6h -backup-keep 28 \
  -log-json
```

The binary is pure Go (no cgo) and embeds the gameplay data. Run it under a supervisor that sends `SIGTERM` to stop (systemd `KillSignal=SIGTERM`, `TimeoutStopSec=40`): on `SIGTERM` or `SIGINT` the server refuses new logins, broadcasts a countdown for `-shutdown-countdown` (default 10 s), stops the rooms and writes every queued character, social, sanction and report write within 10 s. It exits with status 1 if the writes did not finish.

For local development, `make run-server` starts an anonymous server on loopback.

### Docker

The `Dockerfile` builds a distroless image that runs as a non-root user and keeps the SQLite database and backups on the `/data` volume:

```sh
docker build -t aether-server .
docker run -d --name aether --stop-timeout 40 -p 8443:8443 -p 8444:8444/udp -p 8445:8445 \
  -e AETHER_AUTH_SECRET -v aether-data:/data -v /etc/aether/tls:/tls:ro aether-server \
  -tls-cert /tls/fullchain.pem -tls-key /tls/privkey.pem \
  -allowed-origins https://play.example.com
```

The image entrypoint already sets `-save-dir=/data -ws=:8443 -udp=:8444 -auth-addr=:8445 -backup-dir=/data/backups -backup-interval=6h -backup-keep=28 -log-json`; arguments after the image name are appended. Give `docker stop` enough time for the shutdown flush: `docker stop -t 40 aether`.

### Reverse proxy and TLS

`deploy/docker-compose.yml` with `deploy/Caddyfile` is the reference production layout. Caddy obtains and renews certificates automatically and proxies `/auth/*` to the account API and every WebSocket upgrade (on `/`, `/ws` or any other path) to the game WebSocket; `/admin/*` answers 404 publicly. Both the WebSocket and the account API are on port 443 there, so clients connect with `-ws wss://play.example.com -auth-url https://play.example.com` (without `-auth-url` the client looks for the account API on port 8445, which this layout does not publish). The compose file gives the server a 40 s `stop_grace_period`, so `docker compose down` or `restart` lets the countdown finish and every save flush before Docker sends `SIGKILL`. The server runs with `-behind-proxy -trusted-proxies=172.16.0.0/12` so it accepts plaintext from the proxy and takes the client address for login throttling from `X-Forwarded-For` only when the request comes from the proxy.

```sh
cd deploy
cat > .env <<'EOF'
AETHER_DOMAIN=play.example.com
AETHER_AUTH_SECRET=<32+ random bytes, base64>
AETHER_ADMIN_TOKEN=<32+ random bytes, base64>
EOF
docker compose up -d
```

UDP is published directly (`8444/udp`) because the proxy does not carry it; it needs no TLS. To use another proxy (nginx, HAProxy), forward WebSocket upgrades for the game path, set `X-Forwarded-For`, keep idle timeouts above `-heartbeat-timeout`, and never route `/admin/*` or `/metrics` publicly. The compose file publishes the metrics and admin listener on the host's loopback only (`127.0.0.1:8081`): call it from the host (`curl -H "Authorization: Bearer $AETHER_ADMIN_TOKEN" http://127.0.0.1:8081/admin/ops`) or through an SSH tunnel (`ssh -L 8081:127.0.0.1:8081 host`). The image is distroless and has no shell or curl, so `docker compose exec` cannot reach it.

Without a proxy, pass `-tls-cert` and `-tls-key`: the WebSocket, account and non-loopback metrics listeners then serve `wss://` and `https://`. Reload a renewed certificate by restarting the server.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-ws` | `:8443` | WebSocket listen address; empty disables |
| `-udp` | `:8444` | UDP listen address; empty disables |
| `-auth-addr` | `:8445` | Account API listen address; empty disables |
| `-metrics` | `127.0.0.1:8081` | Health, metrics and admin listen address; empty disables |
| `-admin-token` | empty | Bearer token (`Authorization: Bearer` or `X-Admin-Token`) for `/admin/*`; empty denies every admin request; required when `-metrics` is not loopback |
| `-gm-users` | empty | Comma-separated character names allowed to use in-game GM tools (`/gm`, GM panel) |
| `-auth-secret` | empty | HMAC secret for account sessions and join tokens; required on non-loopback addresses unless `-allow-anonymous` |
| `-allow-anonymous` | `false` | Development only: join without accounts on non-loopback addresses |
| `-tls-cert`, `-tls-key` | empty | PEM certificate and key for `wss://` and `https://` |
| `-behind-proxy` | `false` | Listeners sit behind a TLS-terminating proxy: allow plaintext on non-loopback addresses |
| `-allowed-origins` | empty | Comma-separated browser Origins allowed to open WebSockets and call the account API (and `/auth/motd`) cross-origin |
| `-allow-any-origin` | `false` | Development only: accept WebSockets from any Origin |
| `-trusted-proxies` | empty | CIDRs or IPs whose `X-Forwarded-For` is trusted for login throttling |
| `-bcrypt-cost` | production minimum | bcrypt work factor for new password hashes |
| `-register-limit` | package default | Account registrations allowed per client IP per hour |
| `-token-prefix` | empty | Optional required handshake token prefix |
| `-room-size` | `5` | Players per tagged (private lobby) room |
| `-hub-size` | `50` | Players per open-world hub shard |
| `-instance-size` | raid size | Players per dungeon/raid instance room |
| `-max-rooms` | `64` | Concurrent active rooms |
| `-max-instance-rooms` | `0` | Concurrent instance rooms; parties wait in a queue when reached (`0`: only `-max-rooms` limits them) |
| `-shutdown-countdown` | `10s` | Countdown shown to players before a stop |
| `-rate` | `30` | Simulation tick rate (Hz) |
| `-bots` | `true` | Fill missing party roles with AI companions |
| `-hub` | `true` | Open-world hub shards plus per-party instances (`false`: legacy dungeon-only rooms) |
| `-save-dir` | `./saves` | Directory of the default SQLite database `aether.db`; empty with no `-db` keeps characters in memory only |
| `-db` | empty | Database DSN or SQLite path (`./saves/aether.db`, `sqlite://…`). PostgreSQL DSNs need a binary built with a PostgreSQL driver registered; the stock binary only ships SQLite |
| `-backup-dir` | empty | Directory for online SQLite backups; enables the backup admin routes |
| `-backup-interval` | `0` | Scheduled backup period (`0`: none) |
| `-backup-keep` | `14` | Newest backups kept |
| `-log-level` | `info` | `debug`, `info`, `warn` or `error` |
| `-log-json` | `false` | JSON log lines |
| `-idle` | `2m` | Stop an empty room's encounter after this long |
| `-heartbeat-timeout` | `15s` | Drop a WebSocket or UDP connection that answers no heartbeat for this long (3 s to 30 s; the server pings every third of it) |
| `-afk-timeout` | `15m` | Flag a player idle this long as AFK: removed from the dungeon finder, role queue and PvP queue; no World Boss or PvP credit until it acts |
| `-afk-kick-after` | `0` | Save and disconnect a player idle this long (`0`: 5 minutes after `-afk-timeout`) |
| `-cheat-strikes` | `5` | Anti-cheat strikes within `-cheat-window` that kick a player |
| `-cheat-window` | `1m` | Window for counting strikes |
| `-cheat-lockout` | `10m` | How long a kicked player may not log in |
| `-min-client-version` | `2` | Oldest client protocol version accepted (clients without a version field count as v2; this server speaks v3) |
| `-motd-file` | empty | JSON login message applied at startup (format below); `POST /admin/motd` changes it live |

`aether-server -h` prints the same list with the exact defaults of the build.

## Backup and restore

SQLite deployments take consistent online backups (`VACUUM INTO`) with `-backup-dir`, on a schedule (`-backup-interval`) or on demand:

```sh
curl -s -X POST -H "Authorization: Bearer $AETHER_ADMIN_TOKEN" -H "X-Admin-Actor: alice" http://127.0.0.1:8081/admin/backup
curl -s -H "Authorization: Bearer $AETHER_ADMIN_TOKEN" http://127.0.0.1:8081/admin/backups
```

Copy backup files off the host on your own schedule. To restore the whole database: stop the server, move `aether.db`, `aether.db-wal` and `aether.db-shm` aside, copy the backup in as `aether.db` (no `-wal`/`-shm`), start the server with the same flags, and check `GET /admin/stats` (`schemaVersion`) and a known character with `GET /admin/character?name=…`. To roll back one character from a backup use `POST /admin/character/restore`. Details, including deleted-character recovery, are in [backup.md](backup.md).

Everything the server persists lives in that one database: characters (with bag, mail, raid and dungeon lockouts), accounts, guilds, friends and friend requests, block lists, Auction House listings and letters, bans and mutes, player reports, the login message, and the admin audit log. Leaderboards are not stored; the server recomputes them from the saved characters at startup and periodically. `TestSocialStateSurvivesServerRestart` checks that all of this is equal after a restart on the same database.

## Upgrade and migration

The schema is versioned; migrations run automatically when the server opens the database and are idempotent. A binary refuses a database whose schema is newer than itself (`progression: database schema is newer than this binary`), so a downgrade needs a backup taken before the upgrade.

1. Take a backup: `POST /admin/backup` (or copy the stopped database).
2. Note the current schema version: `GET /admin/stats` → `schemaVersion`.
3. Stop the old server (`SIGTERM`, wait for exit).
4. Start the new binary or image with the same flags. It logs `store.open` with the new `schema`.
5. Check `/readyz`, `GET /admin/stats` (`schemaVersion` raised if the release added migrations) and a test login.

Client compatibility: the client announces its protocol version in `Join`. A server accepts clients from `-min-client-version` up to its own version; older and newer clients are refused with reject codes `0x80` (too old) and `0x81` (too new) and an update message in the client's language. Legacy clients that send no version count as v2 and keep working until you raise `-min-client-version` to 3, which forces everyone onto a client that announces its version. Raise it only after the new client is available to players. `GET /auth/motd` also returns `protocolVersion` and `minClientVersion` so a login screen can tell an outdated client to update before it joins.

## Monitoring

Point a Prometheus scraper at `http://<metrics>/metrics` (on the private network). `/healthz` answers while the process runs; `/readyz` fails when the store does not answer a ping within its timeout, when a server's network loop has not drained its transport, or when a running room has gone 2 s without starting a tick. Route load balancers on `/readyz`.

| Metric | Type | Meaning | Alert when |
| --- | --- | --- | --- |
| `aether_players_online` | gauge | Characters seated in a room | Drops to 0 outside maintenance, or falls by more than half in 5 minutes |
| `aether_rooms{kind}` | gauge | Live rooms by kind (`hub`, `instance`, `standalone`) | `instance` stays at `-max-instance-rooms` for 10 minutes |
| `aether_instance_queue_waiting` | gauge | Parties waiting for a free instance room | Above 0 for 5 minutes (raise `-max-instance-rooms` or add capacity) |
| `aether_room_tick_duration_seconds` | histogram | One room tick (input, step, fan-out, snapshots) | p99 above 0.033 s (one tick at 30 Hz) for 5 minutes |
| `aether_room_tick_seconds{quantile}` | summary | Same tick duration as quantiles | p99 above 0.033 s for 5 minutes |
| `aether_snapshot_fanout_seconds{quantile}` | summary | End of world step to last snapshot sent | p99 above 0.010 s for 5 minutes |
| `aether_room_panics_total` | counter | Room ticks that panicked and were recovered | Any increase (page; see Room stall) |
| `aether_snapshot_bytes_sent_total` | counter | Snapshot bytes sent | Rate per player above 12 KB/s (bandwidth budget) |
| `aether_save_queue_pending` | gauge | Characters waiting to be written | Above 100 for 5 minutes |
| `aether_save_queue_inflight` | gauge | Profile writes running | Informational |
| `aether_save_queue_failing` | gauge | Characters whose last write failed and is being retried | Above 0 for 2 minutes (page; see Database full) |
| `aether_save_writes_total` | counter | Successful profile writes | Rate 0 for 10 minutes while players are online |
| `aether_save_write_failures_total` | counter | Failed profile writes | Any sustained increase |
| `aether_social_queue_pending` | gauge | Guild, friend, Auction House and block writes waiting | Above 100 for 5 minutes |
| `aether_social_queue_failing` | gauge | 1 while the oldest social write is failing | 1 for 2 minutes (page) |
| `aether_social_write_failures_total` | counter | Failed social writes | Any sustained increase |
| `aether_auth_failures_total{kind}` | counter | Refused join tokens, logins and password changes | `login` rate above 10/s for 5 minutes (credential stuffing) |
| `aether_anticheat_flags_total` | counter | Anti-cheat violations flagged | Rate 5x above its weekly baseline |
| `aether_anticheat_kicks_total` | counter | Strike escalations that kicked and locked out a player | More than 10 in 10 minutes (check for a false positive after a deploy) |
| `aether_input_packets_dropped_total` | counter | Input packets above 2x the tick rate, dropped | Sustained rate from many players at once (client bug or network burst) |
| `aether_command_packets_dropped_total` | counter | Commands above their kind's per-second limit, dropped | Same as above |
| `aether_afk_kicks_total` | counter | Idle players saved and disconnected | Informational |
| `aether_reports_open` | gauge | Player reports waiting for a moderator | Above 20, or any report older than a day (moderation backlog) |
| `aether_gold_in_circulation`, `aether_gold_holders` | gauge | Gold held by online characters | Jumps by more than 10x within an hour (duplication exploit) |

Logs: with `-log-json` every line carries `event`, and `account`, `player` and `room` where relevant. Passwords, session tokens, join tokens and the admin token are never logged. Useful events: `room.panic`, `save.error`, `shutdown.*`, `sanction.ban`, `sanction.mute`, `sanction.cheat_kick`, `store.open`.

## Admin API

All routes live on the `-metrics` listener and need the admin token. `X-Admin-Actor` names the operator in the audit log. Every change is recorded in the audit log (`GET /admin/audit`) with the operator, target and details. Errors are JSON: `{"error":"<code>","message":"…"}`.

```sh
A="Authorization: Bearer $AETHER_ADMIN_TOKEN"; W="X-Admin-Actor: alice"; M=http://127.0.0.1:8081

curl -s -H "$A" $M/admin/ops                       # overview: announcements, reports, sanctions, alerts
curl -s -H "$A" $M/admin/stats                     # players, rooms, save queue, schema version
curl -s -H "$A" "$M/admin/players"                 # who is online and where
curl -s -H "$A" "$M/admin/character?name=Hero"     # level, gold, gear, bag, sanctions, location
curl -s -H "$A" "$M/admin/audit?page=1&size=50"    # audit log

curl -s -H "$A" -H "$W" -X POST $M/admin/announce -d '{"kind":1,"title":"维护","body":"今晚 22 点维护"}'
curl -s -H "$A" -H "$W" -X POST $M/admin/kick     -d '{"name":"Hero","reason":"stuck"}'
curl -s -H "$A" -H "$W" -X POST $M/admin/ban      -d '{"target":"Griefer","reason":"griefing","minutes":1440}'
curl -s -H "$A" -H "$W" -X POST $M/admin/ban      -d '{"target":"Botter","reason":"bot","permanent":true}'
curl -s -H "$A" -H "$W" -X POST $M/admin/unban    -d '{"target":"Griefer","reason":"appeal accepted"}'
curl -s -H "$A" -H "$W" -X POST $M/admin/mute     -d '{"target":"Spammer","reason":"spam","minutes":60}'
curl -s -H "$A" -H "$W" -X POST $M/admin/unmute   -d '{"target":"Spammer"}'
curl -s -H "$A" -H "$W" -X POST $M/admin/mail     -d '{"to":"Hero","subject":"补偿","body":"维护补偿","gold":500}'
curl -s -H "$A" -H "$W" -X POST $M/admin/character/undelete -d '{"name":"Hero"}'
curl -s -H "$A" -H "$W" -X POST $M/admin/character/restore  -d '{"name":"Hero","backup":"aether-20261212T031500.000000000Z.db"}'
curl -s -H "$A" -H "$W" -X POST $M/admin/backup
curl -s -H "$A" $M/admin/backups

# Moderation
curl -s -H "$A" "$M/admin/reports?status=open&page=1&size=50"   # newest first, with the captured chat lines
curl -s -H "$A" -H "$W" -X POST $M/admin/reports/resolve -d '{"id":42,"action":"uphold","note":"confirmed spam","banMinutes":1440}'
curl -s -H "$A" -H "$W" -X POST $M/admin/reports/resolve -d '{"id":43,"action":"dismiss","note":"no violation"}'
curl -s -H "$A" "$M/admin/alerts"                         # anti-cheat strikes and kicks, newest first
curl -s -H "$A" "$M/admin/alerts?action=temporary_kick"   # only the kicks

# Login message (no restart needed)
curl -s -H "$A" $M/admin/motd
curl -s -H "$A" -H "$W" -X POST $M/admin/motd -d '{"text":{"zh-CN":"今晚 22 点维护","en":"Maintenance at 22:00"},"notes":{"zh-CN":"冰霜副本平衡调整","en":"Frost wing rebalanced"},"version":"3.3.0"}'
curl -s "https://play.example.com/auth/motd?locale=en"   # what the login screen shows (public, no token)
```

The login message has a `text` and optional `notes` per locale (`zh-CN`, `en`; a locale left empty falls back to the other), and an optional `version` label. Each text is at most one chat line (`protocol.MaxChatLen` bytes). A character entering the world receives the message and the notes as system chat lines in its client's language, once per connection; the login screen reads them from `GET /auth/motd?locale=…`. The same JSON is accepted by `-motd-file`.

## Moderation workflow

Players report another player for abusive chat, cheating or an offensive name from that player's row in the Social panel (friend list and block list: Report, then the reason) or with `/report <name> <chat|cheating|name> [note]`. The server captures the reported player's last 20 chat lines it logged (say, yell, world, trade, party, raid, guild and whispers, as the server accepted them), stores the report and lists it in the admin API. A reporter can file at most 5 reports per hour; the limit survives restarts.

Daily routine:

1. List open reports: `GET /admin/reports?status=open`. Each report has the reporter, target, category, the player's note and `chatLog` with timestamps and channels.
2. Check the target: `GET /admin/character?name=<target>` (prior sanctions, level, location), and for cheating reports `GET /admin/alerts` for the same player.
3. Resolve every report: `uphold` (bans the target; `banMinutes`, default one day) or `dismiss`. Use the `note` to record the evidence. A resolved report cannot be resolved again (409).
4. For a severe case, ban permanently with `/admin/ban` (`"permanent":true`) instead of the report's ban, and mention the report ID in the reason.
5. Watch `aether_reports_open`; keep it near zero.

Anti-cheat: the server drops input packets above twice the tick rate and commands above their per-kind limit, corrects moves faster than the server physics allows (a single step more than 4x the legal distance counts as a teleport), and rejects invalid input vectors. Each detector counts at most one strike per second per player; `-cheat-strikes` strikes within `-cheat-window` kick the player and lock it out for `-cheat-lockout` (rejoin refused with reject code `0x83`). Every strike and kick is listed in `GET /admin/alerts`. A kick is not a ban: review the alerts, then ban with `/admin/ban` if the evidence holds. A burst of kicks right after a deploy points to a false positive (a client and server physics mismatch); raise `-cheat-strikes` and roll back if needed.

AFK: players idle for `-afk-timeout` are flagged AFK (out of the finders, no World Boss or PvP credit); after `-afk-kick-after` they are saved and disconnected (reject code `0x82`). Dead connections are dropped by the heartbeat within `-heartbeat-timeout`.

## Incidents

### Room stall

Symptoms: `/readyz` failing with a room message, `aether_room_tick_duration_seconds` p99 far above 33 ms, players in one shard frozen while others play, or `aether_room_panics_total` increasing.

1. Check the logs for `room.panic` (room ID, tick, stack). A panicking room is already handled: its players were saved and moved to a fresh hub shard and the room ended. Keep the stack for the bug report.
2. If ticks are slow but not panicking, find the room: `GET /admin/players` shows where players are; `GET /admin/stats` shows rooms and the save queue. A slow store (save queue growing) also slows ticks; see Database full.
3. Kick the players of the stuck room (`POST /admin/kick`): they are saved and can rejoin a healthy shard.
4. If the whole process is stuck (`/healthz` still answers but `/readyz` fails for every room), take a goroutine dump if you can (`kill -QUIT <pid>` writes stacks to stderr; this terminates the process), then restart. Characters are saved on graceful stop; a crash loses at most the progress since each character's last save (writes are coalesced to at most one per 5 seconds per character).

### Database full or unwritable

Symptoms: `aether_save_queue_failing` above 0, `aether_save_write_failures_total` and `aether_social_write_failures_total` rising, `save.error` logs (`disk full`, `database or disk is full`, permission errors), backups failing.

1. Do not restart: the server keeps every failed write in memory and retries it with backoff, and players keep playing. A restart drops what is still queued.
2. Free space on the volume holding the database: delete old backups beyond what you need (`-backup-keep`), rotate logs, or grow the volume. SQLite needs free space of about the database size for checkpoints and `VACUUM INTO`.
3. Watch `aether_save_queue_failing` and `aether_social_queue_failing` return to 0 and `aether_save_queue_pending` drain. The retries need no action.
4. Take a backup once writes succeed again, and copy it off the host.
5. If the volume cannot be fixed in place, stop the server gracefully (it flushes what it can within 10 s and reports failures), move the database to a healthy volume, and start it there.

### Bad deploy: roll back

Symptoms after an upgrade: crashes, panics, mass anti-cheat kicks, clients refused, gameplay regressions.

1. Stop the new version (`SIGTERM`).
2. If the release added no migrations (`schemaVersion` unchanged, see Upgrade step 2), start the previous binary or image tag on the same database and flags.
3. If it did, the previous binary refuses the newer schema. Restore the backup taken before the upgrade (Backup and restore), accepting the loss of progress made on the new version, then start the previous binary. Alternatively keep the new schema and roll forward with a fixed build.
4. If clients were updated together with the server, older clients may be refused by `-min-client-version`; lower it to the version the previous server speaks.
5. Announce the rollback with `POST /admin/motd` and `POST /admin/announce`, and compensate affected players with `POST /admin/mail`.
