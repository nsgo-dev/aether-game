<h1 align="center">Aether</h1>

<p align="center">
  <strong>English</strong> |
  <a href="docs/readme/README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
  <a href="https://nsgo.dev"><img alt="Website" src="https://img.shields.io/badge/Website-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="Sponsors" src="https://img.shields.io/badge/Sponsors-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  A cel-shaded 3D dungeon MMORPG in pure Go on <a href="https://github.com/nsgo-dev/nsgo">NSGo</a> and <a href="https://github.com/nsgo-dev/nsgo-game">NSGo Game</a>, from one codebase for macOS, Windows, Linux, iOS, Android and the web.
</p>

## Features

- **One authoritative stack**: solo play runs the dedicated server's simulation in-process, and `-ws` joins a real server.
- **Open world**: a 640 m × 640 m four-biome continent with 8 Aether Obelisks, 33 monster camps and 2 World Bosses.
- **Action combat**: three trinity classes with a 6-slot skill bar, 3-hit combos, elemental reactions and 18 class talents (`N`).
- **Dungeons and raids**: three 5-player wings and three 10-player raid bosses across 4 difficulty tiers.
- **Progression**: 58 quests, 127 item definitions, 11 forge recipes, `+0..+10` enhancement, professions and a merchant.
- **MMO social layer**: guilds, friends, whispers, parties, LFG and PvP queues, an Auction House, mail and leaderboards.
- **Accounts and live ops**: server-side accounts with up to 8 characters per account, bans, mutes, reports and an admin API.

## Run

Play locally with an embedded server and AI companions filling the party:

```sh
make dev-client
```

Play multiplayer against a local dedicated server. Start the server in one terminal, then one client per terminal (without `-room` clients join the open-world hub shards; with it they share a tagged room):

```sh
make run-server
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

Load a custom glTF/VRM hero with `cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`.

To host a public server, build the static binary with `make build-server` or the root `Dockerfile`, and follow the [operator runbook](docs/operations.md). The server refuses unsafe public setups (no account secret, no TLS or proxy, no allowed origins) instead of guessing. Saves live in one SQLite database at schema version 71, and older databases migrate on start.

## Getting started

1. Pick a class: `-class 0` Vanguard (tank), `-class 1` Cleric (healer) or `-class 2` Arcanist (damage).
2. Move with `WASD`, attack with the left mouse button or `1`, and cast with `2`–`6`. `Space` jumps and glides, `Shift` dashes.
3. Talk to the Sanctuary Town NPCs with `E` to pick up quests, then open the World Map with `M`.
4. Gather a party and enter a dungeon portal, or press `H` to switch between the hub and a dungeon.

The keyboard has 56 default key bindings, and controllers and touch screens are supported. The [player guide](docs/player-guide.md) covers every input, class, dungeon and system.

## Development

Requires Go (see `go.mod`); `go tool nsgo` and `go tool game` come with the module.

```sh
make test            # unit, loopback and WebSocket integration tests with -race
make test-headless   # headless client gameplay and 3D pixel render tests
make vet-all         # go vet for native, Linux, Windows and WebAssembly
make docs-check      # counts, flag and key tables in the docs against the code
make fuzz-protocol   # fuzz every pkg/protocol decoder
make loadtest-smoke  # real server with 24 WebSocket bots and a clean shutdown
make container-check # Docker image size, user, volume and SIGTERM checks
```

After changing game data, server flags or key bindings, regenerate the generated docs with `AETHER_WRITE_DOCS=1 go test ./internal/docscheck`. Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code and [AGENTS.md](AGENTS.md) for the working rules.

## Sponsors

<a href="https://blacksmith.sh"><img src=".github/sponsors/blacksmith-powered-wob.png" alt="CI powered by Blacksmith" width="300"></a>

## License

Aether is licensed under the [Apache License 2.0](LICENSE). Bundled third-party assets and Go modules keep their own licenses, listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
