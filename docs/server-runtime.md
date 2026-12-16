# Server runtime

How the dedicated server (`pkg/server`) keeps rooms isolated, moves players between rooms, enforces one session per character, stays inside its bandwidth budget, and how its performance is guarded in CI. Capacity numbers live in [loadtest.md](loadtest.md).

## Rooms

A server runs three kinds of rooms, all on one `gameserver.Host` goroutine plus one match per room:

- **Hub shards** (`kind=hub`): the open world. Quick-join (`Room ""`) fills them up to `HubCapacity` (default 50) and opens another shard when all are full.
- **Instances** (`kind=instance`): a party's own dungeon run, opened when the party leader enters a dungeon from a hub shard (`CmdEnterDungeon` or walking into a plaza portal).
- **Standalone rooms** (`kind=standalone`): tagged rooms joined by name, without the hub/instance split.

`Server.RoomCounts()` returns the live (not ended) rooms of each kind.

### Room panic isolation

Every room tick runs under a `recover` in `newMatch` (`pkg/server/server.go`). When a tick panics:

1. The room is marked poisoned; its later ticks do nothing.
2. `aether_room_panics_total` (and `Server.RoomPanics()`) is incremented and the panic is logged with room ID, kind, value and stack through `Config.Logf` (default `log.Printf`).
3. Every seated player is evacuated: an open trade is cancelled, the combat state is captured for carry-over, the profile is queued for saving, and the player is removed from the world. Each step runs under its own `recover`, so a corrupted world still gives up as many saves as it can. The save queue is then flushed.
4. The room's members are queued for re-homing and the room is ended. The host moves them to a fresh hub shard (or another hub shard with room when the room cap is reached); a player that cannot be placed anywhere is disconnected with `JoinRejectServerFull`.

Other rooms keep ticking throughout. `TestRoomPanicIsIsolatedSavedAndRehomed` injects a panic through `Config.BeforeStep` and checks all of the above.

### Instance grace period and seat holds

An instance whose last player left is not torn down at once. It keeps running for `Config.InstanceGrace` (default 90 s, minimum 60 s) so a party member whose connection dropped can return to the same run. After the grace period with nobody inside, the room ends. `New` raises `EmptyTimeout` and `IdleTimeout` to at least `InstanceGrace + 30 s` so the framework never stops an instance first.

A player who disconnects inside an instance (rather than being moved out by the server) gets a seat hold for `Config.SeatHold` (default 5 min). A quick-join (`Room ""`) by that character while the hold is valid and the instance is live goes back into the instance instead of the hub. Party membership survives the disconnect through the `SocialHub` registry.

All of these use `Config.Now` (default `time.Now`), which also drives `EmptyTimeout`, so tests advance a clock instead of sleeping.

Ended rooms stay listed until `EmptyTimeout` closes them, but they do not count toward the room hard cap (`2 × MaxRooms`). Their match has stopped and their players were saved and dropped, so counting them would let instance churn fill the cap with dead rooms and refuse new runs (`TestEndedInstancesDoNotFillTheRoomCap`).

### Arrival outside dungeon portals

Every seat in an open-world room ends with `World.SettleHubArrival`, which steps a player standing inside a plaza portal's trigger circle south and out of it. Without it, some spawn slots (for example the 12th and 13th player of a room) start inside the Aether Spire portal: a newcomer was pulled into an instance on its first tick, and a player returning from that instance was bounced straight back in.

### Carry-over between rooms

When a world removes a character, the server captures its `sim.CarryState`: current HP and mana, stamina, Elemental Energy, ability cooldowns and the global cooldown, potion, gadget and recall cooldowns, and timed buffs and debuffs with their remaining duration and stacks. The next world that seats the same character applies it. The state is stored by canonical name for `SeatHold`, so it also covers reconnects. Saved state (bag, quests, party and the rest) travels through the profile save. A carry never revives a dead character and never applies to another character. Starting an instance run keeps the carried state instead of refilling the party.

## One session per character

The server allows exactly one live session per character, across all transports and all servers that share one `NameLocks`. The policy is **reject the new session**: a second login while the character is online or still saving is refused with `JoinRejectNameOnline`, and the first session keeps playing. Of two simultaneous logins exactly one is seated.

When a session ends, `sim.World.EndSessionActions` cancels any trade the character was part of and tells the partner. Auction House actions are applied atomically when issued, so nothing is left in flight. `TestOneSessionPerCharacterAcrossTransports` covers a WebSocket and a loopback server sharing one save queue, with a locked trade that must not duplicate gold.

## Bandwidth budget

Budget for one client in a full 50-player hub shard: **at most 12 KB/s downstream on average and no snapshot larger than 16 KB**. `TestHubShardDownstreamBandwidthBudget` (`pkg/server/bandwidth_test.go`) measures everything the room sends a client over 10 s: snapshots and profile updates. The scene has 50 players, 40% clustered in town and the rest in groups of four at monster camps.

Three mechanisms keep it inside the budget:

- **AOI filtering** (`sim.HubAOI`): a client only receives players near it.
- **Delta compression** (`pkg/protocol/snapshot_delta.go`) uses the newest snapshot the client has acknowledged in this room. When the server advertises `ExtTagSnapshotAckOnInput` in its welcome, the client can append that tick as a little-endian uint64 to its next 27-byte input. Older servers and clients still use standalone `MsgSnapshotAck` packets. Polling without sending inputs for two ticks also flushes a pending receipt separately. The server keeps the last eight encodings for each client and sends a deflated XOR delta only when it has the acknowledged base and the result is smaller. Clients that never acknowledge keep receiving full snapshots.
- **10 Hz cadence in crowded hub shards** spreads snapshot encoding and sending over three ticks when a hub has more than 12 observers. Each peer receives a snapshot every third tick at a stable offset based on its ID. The simulation still ticks at 30 Hz, and smaller shards and instances send snapshots at 30 Hz.

Input loss recovery is separate from the downstream budget: when the server advertises `ExtTagInputRepeatOnInput` in its welcome, the client appends the immediately preceding input (when it carried movement or an action) to each `MsgInput`, growing the packet from 27 or 35 bytes to 61 bytes at the same one-per-tick cadence so a lost packet's step is recovered by the next one. The server applies the echoed input before the carrying one. Older servers and clients keep the legacy layout.

Measured on blackmac (Ryzen 9 3900X): about 10.0 KB/s per client on average, 16.0 KB/s for the busiest client, largest snapshot 4.0 KB, every snapshot after the first acknowledged one sent as a delta.

## Metrics

`server.RuntimeCollector(servers...)` exports, for `gameserver.Health.AddCollector`:

| Metric | Type | Meaning |
|---|---|---|
| `aether_room_panics_total` | counter | Room ticks that panicked and were recovered |
| `aether_rooms{kind}` | gauge | Live rooms by kind (`hub`, `instance`, `standalone`) |
| `aether_room_tick_seconds{quantile}` | summary | Duration of one room tick (p50, p95, p99) |
| `aether_snapshot_fanout_seconds{quantile}` | summary | Time from the end of a room's world step until its last snapshot was sent |

With several servers, counts are summed and each quantile is the worst server's. The quantiles come from a lock-free log-scale histogram (buckets 5% apart) covering the server's lifetime. `Server.TickStats`, `SnapshotStats` and `ResetLatencyStats` read and reset it in-process. `server.SaveQueueCollector` exports the save queue (`aether_save_queue_pending`, `aether_save_queue_inflight`, `aether_save_queue_failing`, `aether_save_writes_total`, `aether_save_write_failures_total`).

`cmd/server` has to register the runtime collector next to the save-queue collector: `health.AddCollector(server.RuntimeCollector(srv))`, passing every server it runs.

## Performance ceilings

Benchmarks with ceiling tests that fail CI on a regression. Ceilings are scaled 10× when the test binary runs under `-race`, and skipped with `-short`.

| Benchmark | Reference (blackmac, no race) | Ceiling |
|---|---|---|
| `BenchmarkWorldStepHub50`: one tick of a 50-player hub shard, everyone moving, open-world groups fighting | 64 µs, 9 allocs | 1 ms, 64 allocs |
| `BenchmarkWorldStepDungeonParty`: one tick of a trinity-party boss fight | 4 µs, 3 allocs | 100 µs, 64 allocs |
| `BenchmarkHubAOIQuery50`: AOI grid prepare plus filtering for all 50 observers | 6.6 µs, 0 allocs | 100 µs, 0 allocs |
| `BenchmarkEncodeSnapshotFullHub`: largest hub snapshot (32 players, 48 monsters, 16 events) | 1.6 µs, 0 allocs | 25 µs, 0 allocs |
| `BenchmarkSnapshotDeltaFullHub`: delta of that snapshot against the previous one | 10 µs, 0 allocs | 150 µs, 0 allocs |

The hub tick ceiling stays under the 3 ms budget of one 50-player shard tick. `TestBenchScenesDoRealWork` guards the scenes themselves, so a ceiling never passes because the benchmark world went idle. Run them with `go test -run 'Ceiling|BenchScenes' ./pkg/sim ./pkg/protocol`, or the raw numbers with `go test -bench . -run '^$' ./pkg/sim ./pkg/protocol`.

## Soak

`TestSoakChurnReturnsToBaseline` (`pkg/server/soak_test.go`) runs 12 bot slots over real WebSockets. Each slot repeatedly joins the hub and then leaves from the hub, chats, runs a dungeon instance and returns, or drops its connection inside the instance. One resident player keeps the hub alive. The server clock runs 10× faster so grace periods and seat holds expire during the run. After a warm-up of at least 15 s in which every bot slot plays each of its characters twice, and again after the churn, it waits until every instance has ended and closed, collects garbage, and requires the heap and goroutine count to be within 10% of the warm-up baseline and the live rooms to be back to the single hub.

It churns for 3 minutes by default (the CI variant, run by the `-race` test job) and is skipped with `-short`. Run the full soak with `go test -run Soak -timeout 40m ./pkg/server -args -soak 30m`.

Measured on blackmac without `-race`:

| Churn | Sessions | Heap baseline → after | Goroutines |
|---|---|---|---|
| 60 s | 422 | 4.4 → 4.6 MiB | 12 → 12 |
| 4 min | 1404 | 4.4 → 4.7 MiB | 12 → 12 |
| 30 min | 9939 | 4.4 → 4.7 MiB | 12 → 12 |

The 30-minute run seated 9939 sessions (4961 instance runs, 2474 of them dropped mid-run) and ended with the same rooms as its baseline.
