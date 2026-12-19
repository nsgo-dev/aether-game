# Load testing

`cmd/loadtest` drives headless clients against a dedicated server over WebSocket and fails (exit status 1) when a capacity threshold is breached. Runtime mechanisms and the benchmark ceilings are described in [server-runtime.md](architecture/server-runtime.md).

## Running it

Against an in-process server and account service, wired as `cmd/server -auth-secret` wires them (memory character and account store behind the same write-behind save queue `cmd/server` uses, a random join-token secret, room cap sized for the bots). Every bot registers its own account, creates its character and joins with that character's join token; anonymous joins are refused:

```sh
go run ./cmd/loadtest -local -hub -clients 200 -duration 120s
```

To exercise the SQLite store, use `-local-sqlite` in place of `-local`. Each run creates a temporary database, stops the local services, closes the database and reopens it to verify each bot's character before deleting the temporary directory.

```sh
go run ./cmd/loadtest -local-sqlite -hub -clients 200 -duration 120s
```

Allow at least one full second of gameplay per bot after joining. The check requires recorded play time, the expected owner and class, and at least the level, experience, clears, kills and play time last reported to the client. A level increase can reset experience. A missing or regressed save fails the run.

Against a running dedicated server:

```sh
go run ./cmd/loadtest -ws ws://host:8443 -hub -clients 200 -duration 120s -metrics-url http://host:8081/metrics
```

| Flag | Default | Meaning |
|---|---|---|
| `-local` | off | Start an in-process server and account service instead of dialing `-ws`; every bot logs in through the account API |
| `-bcrypt-cost` | production minimum | With `-local`, the account service's bcrypt cost (logins finish before the measured window) |
| `-hub` | off | Quick-join every bot into the open-world hub shards; without it bots spread over `-rooms` tagged rooms |
| `-walk` | off | Bots hold one direction for 45 steps, stop for 5 and reverse for 10, repeating (even bots along X, odd bots along Z), instead of turning every step |
| `-dungeon-share` | 0.3 | With `-hub`, the fraction of bots that leave the hub for their own dungeon instance once seated |
| `-clients`, `-duration`, `-rate` | 12, 10s, 30 | Bots, run length, input rate per bot (Hz) |
| `-metrics-url` | none | Remote `/metrics` to read tick quantiles, room counts and save-queue gauges from |
| `-max-tick-p99` | 20ms | Fail when the room tick p99 exceeds it (0 disables) |
| `-max-snapshot-p99` | 250ms | Fail when the snapshot latency p99 exceeds it (0 disables) |
| `-max-disconnects` | 0 | Fail when more seated bots than this disconnect unexpectedly |
| `-stall-after` | 5s | A seated bot counts as disconnected after this long without fresh snapshots or progress on acknowledged inputs |
| `-auth-url`, `-account-prefix`, `-password` | none, `loadbot`, `loadbot-password` | Log every bot into its own account on a remote server with `-auth-secret` (`-local` uses its own account service and the prefix and password) |

All account logins finish before the run starts. Local runs allow up to 16 concurrent account setups and then up to 16 concurrent WebSocket handshakes during warm-up to avoid overflowing the loopback listener backlog. Each successful connection stays open while the remaining bots connect. Remote runs start all connection attempts together. A failed dial counts as an error.

A bot that receives "login busy" (`JoinRejectRateLimited`) retries its Join after a backoff of 250 ms doubling up to 4 s, at most 10 times, as the game client does. Any other refusal leaves the bot outside the connected count and prints the reason. Every bot walks in circles and casts at its target (or, with `-walk`, holds a straight line for 45 steps, stops for 5 and reverses for 10 so consecutive same-direction moves and stop overrides reach the server). Dungeon bots send `CmdEnterDungeon` once seated in the hub (repeating every 3 s until they are moved) and fight the boss for the rest of the run. Hub bots that walk into a plaza portal start a run of their own too, so the number of bots in instances can exceed the dungeon share.

## What it reports and checks

- **Snapshot receipts** count how often a bot acknowledged the newest snapshot in its next input packet and how often it sent a separate acknowledgement. The server uses these receipts to choose a compression base.
- **Transport errors** distinguish a failed WebSocket connection, a failed session step (join or input) and a failed dungeon command.
- **Snapshot latency** p50/p95/p99/max: for every Input a bot sends inside the measured window, the wall time from sending it to the arrival of the first snapshot whose input acknowledgement (`ExtTagInputAck`, the sequence number of the newest input the server applied before the snapshot) covers it. It is the end-to-end delay a player sees between pressing a key and the server's answer: the trip to the server, the wait for the next room tick and for the room's next snapshot send, and the trip back. Inputs sent while the bot is being moved between rooms, or in a room that does not acknowledge it (more players than `MaxInputAcks`), are not counted. Bots send inputs at `-rate` and drain their connection every 5 ms in between, so arrivals are timed to 5 ms.
- **Snapshots**: count, bytes, how many arrived delta-compressed, and the inter-arrival time between new snapshots per bot (p50/p95/p99/max), timed to the same 5 ms poll. Crowded hub shards send at 10 Hz (100 ms) and instances at 30 Hz.
- **Server room tick** p50/p95/p99/max and snapshot fan-out p99. With `-local` these cover exactly the measured window (the first 5 s, or a quarter of a shorter run, are warm-up). With `-metrics-url` they cover the server's lifetime.
- **Unexpected disconnects** include send failures and seated bots waiting longer than `-stall-after` for a fresh world snapshot or for outstanding inputs to advance on servers that acknowledge them. Chat, duplicate snapshots and packets from the previous room do not reset the timer.
- **Save queue** reports the sampled peak of pending characters and failed writes. Both local modes time the interval from the last client closing to the server releasing all player seats and finishing all pending and in-flight writes. More pending characters than bots, failed writes, or a drain time over 10 seconds fail the local run.
- **Room mix**: live hub, instance and standalone rooms, and how many bots ended the run inside an instance. Fewer dungeon bots in instances than requested is a breach.

Breaches are printed as `BREACH:` lines.

## Reference run: 200 authenticated bots for 120 s

`go run ./cmd/loadtest -local -hub -dungeon-share 0.3 -clients 200 -duration 120s` on blackmac (AMD Ryzen 9 3900X, 12 cores / 24 threads, 32 GB, macOS 26 x86_64, Go 1.27.5, no `-race`), run on 2026-12-12. Server, account service and bots share the machine. Every bot registered its account at the production bcrypt cost, created its character and joined with its join token.

| Measure | Result |
|---|---|
| Bots logged in through the account API / connected / errors / unexpected disconnects | 200 / 200 / 0 / 0 |
| Join refusals / "login busy" retries | 0 / 0 (an earlier run of the same command needed 1 retry) |
| Rooms at the end | 4 hub shards, 102 instances (60 dungeon bots plus hub bots that walked into a portal) |
| Room tick p50 / p95 / p99 / max | 70 µs / 194 µs / 1.92 ms / 25.6 ms (364,128 ticks) |
| Snapshot fan-out p99 | 1.75 ms |
| Snapshot latency p50 / p95 / p99 / max | 30 ms / 95 ms / 106 ms / 3.04 s (689,730 inputs) |
| Snapshot inter-arrival p50 / p95 / p99 / max | 35 ms / 100 ms / 105 ms / 210 ms |
| Snapshots / delta-compressed | 478,236 / 472,982 |
| Average snapshot size, downstream per bot | 402 B, about 8 KB/s |
| Save queue | peak 0 pending, 0 failures, drained after the bots left |

The p99 tick is under 10% of the 20 ms budget. The snapshot latency p99 of about 105 ms is set by the 10 Hz snapshot cadence of crowded hub shards (an input waits up to 100 ms for the next hub snapshot); bots in instances get 30 Hz snapshots. The maximum is a single outlier beyond the 99.9th percentile that appeared in every 120 s run; its cause is not known yet.

## CI gate

`TestLoadtestCapacity50BotsMixedRooms` (`cmd/loadtest/main_test.go`) runs 50 bots for 20 s against an in-process server and account service (every bot registers, creates its character and joins with its join token; the test uses the minimum bcrypt cost to keep account creation fast), 30% of them in dungeon instances, and requires no breach: room tick p99 at most 20 ms, snapshot latency p99 at most 250 ms, no unexpected disconnect, a healthy save queue, at least 15 instances next to a populated hub, mostly delta-compressed snapshots, a snapshot inter-arrival p99 under 1 s and no gap longer than 5 s. CI runs the suite under `-race`, which slows the snapshot fan-out tail most (1.2 ms p99 without it, 31 to 38 ms with it on the same host), so under `-race` the tick limit is scaled 4×, the snapshot latency is reported but not enforced (with every package's `-race` tests sharing a busy host it measured 1 to 2.7 s at p99, because it includes the instrumented bots' own scheduling delay), the bots poll at their input rate instead of every 5 ms (so they do not starve the server they share the host with), and only gross regressions fail. The 20 ms and 250 ms targets themselves are checked by running the test without `-race`; on blackmac that run measured tick p99 1.83 ms and snapshot latency p50 / p95 / p99 30 / 90 / 90 ms. It is skipped with `-short`.
