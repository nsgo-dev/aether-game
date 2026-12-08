# Aether

A cel-shaded 3D dungeon MMORPG built in pure Go on [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/game) — one codebase across macOS, Windows, Linux, iOS, Android, and WebAssembly.

## Quick Start

### Play locally (embedded authoritative server)

No separate server process is required for solo testing; the client boots an in-process `pkg/server.Server` over `netplay` loopback automatically:

```sh
make dev-client
```

Controls:
- `WASD` / Arrow keys: Move (moving interrupts active spell casts)
- Left mouse drag: Orbit camera
- `1`–`4`: Cast abilities (`Arcane Bolt`, `Solar Burn`, `Aegis Ward`, `Radiant Mend`)
- `Tab`: Target encounter boss

### Play multiplayer against the dedicated server

Terminal 1 (start the authoritative server):

```sh
make run-server
```

Terminal 2+ (launch clients connected to the same room):

```sh
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

### Test & Verify

```sh
make test          # unit + loopback + WebSocket integration tests with -race
make test-headless # headless NSGo client end-to-end test
make vet-all       # native + Linux + Windows + WebAssembly go vet
make build-server  # pure-Go static dedicated server binary
```

See [ARCHITECTURE.md](ARCHITECTURE.md) for the monorepo design and [README.zh-CN.md](README.zh-CN.md) for Chinese documentation.
