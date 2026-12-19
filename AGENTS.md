# Aether

A cel-shaded 3D dungeon MMORPG in pure Go on NSGo and NSGo Game. Read [ARCHITECTURE.md](ARCHITECTURE.md) before coding, then the relevant subject under `docs/architecture/`.

## Principles

- Keep the [boundaries](ARCHITECTURE.md#boundaries): pure Go without `cgo`, no NSGo UI/GPU imports in headless packages, and gameplay rules only in `pkg/sim`.
- Aether is an original setting. Never use a name from an existing game; follow [Naming](ARCHITECTURE.md#naming).
- Report NSGo or NSGo Game defects to `nsgo-dev/nsgo` or `nsgo-dev/nsgo-game` instead of silently working around them, and link the issue from the workaround.
- Before authoring, rebuilding or reviewing a model, read and follow [Kiln models](docs/architecture/kiln-models.md), including the renders a model PR must show.

## Verification

- Run the commands in the README's [Development](README.md#development) section that cover your change; CI runs them on every push.
- After changing game data, server flags or key bindings, regenerate the generated docs with `AETHER_WRITE_DOCS=1 go test ./internal/docscheck`.

## Documentation

- Update a document only when a fact its reader needs changes, and repair documents you touch instead of only appending.
- Write only what code and comments cannot show: purpose, boundaries and reasons, not names, fields, defaults or step-by-step behavior.
- Avoid labels and descriptions that restate a heading or value; let the layout explain.
- Keep each document within its budget (README 16 KiB, ARCHITECTURE 12 KiB, subjects 16 KiB, AGENTS 4 KiB) and trim it when over.
- Keep `README.md` and `docs/readme/README.zh-CN.md` equivalent; the player guide also has a Chinese version. Everything else, including code comments, is English.
- Record user-visible outcomes as one-sentence bullets (≤120 characters, with references such as `(#12 by @alice)`) in a kebab-case fragment under `changelog.d/`, headed by its Keep a Changelog type. Never edit `CHANGELOG.md` directly.
- At release time, rewrite `CHANGELOG.md` from `changelog.d/` as one flat, scannable release section.
- Do not keep roadmap files; track planned work in GitHub Issues.
- Keep documentation on the code branch and run `make docs-check` after editing docs.
