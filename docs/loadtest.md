# Load testing

`cmd/loadtest` drives headless clients against a dedicated server over WebSocket and fails (exit status 1) when a capacity threshold is breached. Runtime mechanisms and the benchmark ceilings are described in [server-runtime.md](server-runtime.md).

## Running it

Against an in-process server (memory character store behind the same write-behind save queue `cmd/server` uses, room cap sized for the bots):

```sh
go run ./cmd/loadtest -local -hub -clients 200 -duration 120s
```

Against a running dedicated server:

```sh
go run ./cmd/loadtest -ws ws://host:8443 -hub -clients 200 -duration 120s -metrics-url http://host:8081/metrics
```

| Flag | Default | Meaning |
|---|---|---|
| `-local` | off | Start an in-process server instead of dialing `-ws` |
| `-hub` | off | Quick-join every bot into the open-world hub shards; without it bots spread over `-rooms` tagged rooms |
| `-dungeon-share` | 0.3 | With `-hub`, the fraction of bots that leave the hub for their own dungeon instance once seated |
| `-clients`, `-duration`, `-rate` | 12, 10s, 30 | Bots, run length, input rate per bot (Hz) |
| `-metrics-url` | none | Remote `/metrics` to read tick quantiles, room counts and save-queue gauges from |
| `-max-tick-p99` | 20ms | Fail when the room tick p99 exceeds it (0 disables) |
| `-max-disconnects` | 0 | Fail when more seated bots than this disconnect unexpectedly |
| `-stall-after` | 5s | A seated bot that hears nothing from the server for this long counts as disconnected |
| `-auth-url`, `-account-prefix`, `-password` | none | Log every bot into its own account on a server with `-auth-secret` (remote only) |

Every bot walks in circles and casts at its target. Dungeon bots send `CmdEnterDungeon` once seated in the hub (repeating every 3 s until they are moved) and fight the boss for the rest of the run. Hub bots that walk into a plaza portal start a run of their own too, so the number of bots in instances can exceed the dungeon share.

## What it reports and checks

- **Snapshots**: count, bytes, how many arrived delta-compressed, and the inter-arrival time between new snapshots per bot (p50/p95/p99/max). It is sampled at the bot's input rate, so the resolution is about 33 ms. Crowded hub shards send at 10 Hz (100 ms) and instances at 30 Hz.
- **Server room tick** p50/p95/p99/max and snapshot fan-out p99. With `-local` these cover exactly the measured window (the first 5 s, or a quarter of a shorter run, are warm-up). With `-metrics-url` they cover the server's lifetime.
- **Unexpected disconnects**: a seated bot whose send fails, or which hears nothing from the server for `-stall-after`.
- **Save queue**: peak pending characters, failed writes, and (with `-local`) whether the queue drains within 10 s after the bots leave. The queue holds at most one entry per character, so it cannot grow without bound; more pending characters than bots, failed writes, or a queue that does not drain are breaches.
- **Room mix**: live hub, instance and standalone rooms, and how many bots ended the run inside an instance. Fewer dungeon bots in instances than requested is a breach.

Breaches are printed as `BREACH:` lines.

## Reference run: 200 bots for 120 s

`go run ./cmd/loadtest -local -hub -dungeon-share 0.3 -clients 200 -duration 120s` on blackmac (AMD Ryzen 9 3900X, 12 cores / 24 threads, 32 GB, macOS 26 x86_64, Go 1.27.5, no `-race`). Server and bots share the machine.

| Measure | Result |
|---|---|
| Bots connected / errors / unexpected disconnects | 200 / 0 / 0 |
| Rooms at the end | 4 hub shards, 99 instances (60 dungeon bots plus hub bots that walked into a portal) |
| Room tick p50 / p95 / p99 / max | 35 µs / 81 µs / 1.30 ms / 3.7 ms (355,140 ticks) |
| Snapshot fan-out p99 | 1.24 ms |
| Snapshot inter-arrival p50 / p95 / p99 / max | 33 ms / 100 ms / 100 ms / 167 ms |
| Snapshots / delta-compressed | 474,157 / 473,062 |
| Average snapshot size, downstream per bot | 371 B, about 7.3 KB/s |
| Save queue | peak 0 pending, 0 failures, drained after the bots left |

The p99 tick is 6% of the 20 ms budget. The 100 ms inter-arrival is the deliberate 10 Hz cadence of crowded hub shards; bots in instances receive 30 Hz.

## CI gate

`TestLoadtestCapacity50BotsMixedRooms` (`cmd/loadtest/main_test.go`) runs 50 bots for 20 s against an in-process server, 30% of them in dungeon instances, and requires no breach: room tick p99 at most 20 ms, no unexpected disconnect, a healthy save queue, at least 15 instances next to a populated hub, mostly delta-compressed snapshots, a snapshot inter-arrival p99 under 1 s and no gap longer than 5 s. CI runs the suite under `-race`, which slows the snapshot fan-out tail most (1.2 ms p99 without it, 31 to 38 ms with it on the same host), so under `-race` the tick limit is scaled 4× and only gross regressions fail. The 20 ms target itself is checked by running the test without `-race`. It is skipped with `-short`.
