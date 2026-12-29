# Third-Party Notices

Aether's own source code is licensed under the Apache License 2.0 (see `LICENSE`). The client embeds third-party assets under their own licenses, listed below. Per-directory details and the packing scripts are recorded in the `PROVENANCE.md` file next to each asset group.

The `THIRD_PARTY_NOTICES.txt` that `nsgo build` / `nsgo package` put into a packaged client covers linked Go modules only. `nsgo.yaml`'s `licenses.notices` bundles extra notice files only from inside `apps/client`, and this file lives at the repository root, so the asset sections below are not bundled yet. `internal/notices` checks the Go module table against `go.mod`.

## Go modules

Every module that `go.mod` requires, direct and indirect, with the license (SPDX expression) of the version pinned there. Some of them are only used by the `go tool nsgo` / `go tool game` build tooling and are not linked into the client or server binaries. The Go standard library and toolchain are BSD-3-Clause. `internal/notices` fails when this table and `go.mod` disagree, or when a declared license does not match the module's license file.

| Module | Version | License |
|---|---|---|
| `github.com/nsgo-dev/nsgo-game` | `v0.7.1-0.20261229110722-4c1c08229c47` | Apache-2.0 |
| `github.com/nsgo-dev/nsgo` | `v0.8.0` | Apache-2.0 |
| `go.yaml.in/yaml/v3` | `v3.0.6` | MIT AND Apache-2.0 |
| `golang.org/x/crypto` | `v0.61.0` | BSD-3-Clause |
| `golang.org/x/text` | `v0.45.0` | BSD-3-Clause |
| `modernc.org/sqlite` | `v1.64.0` | BSD-3-Clause |
| `cloud.google.com/go/compute/metadata` | `v0.10.0` | Apache-2.0 |
| `github.com/MoeForge/moego` | `v0.1.0-alpha.3` | MIT |
| `github.com/MoeForge/moejs` | `v0.2.0-alpha.5` | Apache-2.0 |
| `github.com/andybalholm/brotli` | `v1.3.0` | MIT |
| `github.com/clipperhouse/displaywidth` | `v0.11.0` | MIT |
| `github.com/clipperhouse/uax29/v2` | `v2.7.0` | MIT |
| `github.com/davecgh/go-spew` | `v1.1.1` | ISC |
| `github.com/dunglas/httpsfv` | `v1.1.1` | BSD-3-Clause |
| `github.com/dustin/go-humanize` | `v1.1.0` | MIT |
| `github.com/ebitengine/purego` | `v0.11.3` | Apache-2.0 |
| `github.com/evanw/esbuild` | `v0.28.2` | MIT |
| `github.com/gdamore/encoding` | `v1.0.1` | Apache-2.0 |
| `github.com/gdamore/tcell/v3` | `v3.6.0` | Apache-2.0 |
| `github.com/go-sourcemap/sourcemap` | `v2.1.4+incompatible` | BSD-2-Clause |
| `github.com/go-text/typesetting` | `v0.3.5` | Unlicense OR BSD-3-Clause |
| `github.com/google/jsonschema-go` | `v0.4.3` | MIT |
| `github.com/google/licenseclassifier/v2` | `v2.0.0` | Apache-2.0 |
| `github.com/google/pprof` | `v0.0.0-20261016150608-1facf8f91b50` | Apache-2.0 |
| `github.com/google/uuid` | `v1.6.0` | BSD-3-Clause |
| `github.com/hschendel/stl` | `v1.0.5` | MIT |
| `github.com/icza/bitio` | `v1.1.0` | Apache-2.0 |
| `github.com/klauspost/compress` | `v1.21.0` | BSD-3-Clause AND Apache-2.0 AND MIT |
| `github.com/lucasb-eyer/go-colorful` | `v1.4.1` | MIT |
| `github.com/makiuchi-d/gozxing` | `v0.1.1` | MIT |
| `github.com/mattn/go-isatty` | `v0.0.24` | MIT |
| `github.com/mewkiz/flac` | `v1.0.14` | Unlicense |
| `github.com/mewkiz/pkg` | `v0.0.0-20250417130911-3f050ff8c56d` | Unlicense |
| `github.com/mewpkg/term` | `v0.0.0-20241026122259-37a80af23985` | Unlicense |
| `github.com/modelcontextprotocol/go-sdk` | `v1.9.1` | Apache-2.0 AND MIT |
| `github.com/ncruces/go-strftime` | `v1.1.0` | MIT |
| `github.com/nsgo-dev/nsgo-tsx` | `v0.2.1-0.20261228182024-cefc32f8b32a` | Apache-2.0 |
| `github.com/quic-go/qpack` | `v0.6.0` | MIT |
| `github.com/quic-go/quic-go` | `v0.66.0` | MIT |
| `github.com/quic-go/webtransport-go` | `v0.13.0` | MIT |
| `github.com/remyoudompheng/bigfft` | `v0.0.0-20230129092748-24d4a6f8daec` | BSD-3-Clause |
| `github.com/richardlehane/mscfb` | `v1.0.9` | Apache-2.0 |
| `github.com/richardlehane/msoleps` | `v1.0.6` | Apache-2.0 |
| `github.com/segmentio/asm` | `v1.2.1` | MIT-0 |
| `github.com/segmentio/encoding` | `v0.5.4` | MIT |
| `github.com/sergi/go-diff` | `v1.4.5` | MIT |
| `github.com/thesyncim/gopus` | `v0.2.11` | BSD-3-Clause |
| `github.com/tiendc/go-deepcopy` | `v1.7.2` | MIT |
| `github.com/udhos/gwob` | `v1.1.0` | MIT |
| `github.com/xuri/efp` | `v0.0.3-0.20260924042702-217b81952dec` | BSD-3-Clause |
| `github.com/xuri/excelize/v2` | `v2.11.1` | BSD-3-Clause |
| `github.com/xuri/nfp` | `v0.0.2-0.20250530014748-2ddeb826f9a9` | BSD-3-Clause |
| `github.com/yosida95/uritemplate/v3` | `v3.0.2` | BSD-3-Clause |
| `github.com/yuin/goldmark` | `v1.8.7` | MIT |
| `golang.org/x/image` | `v0.49.0` | BSD-3-Clause |
| `golang.org/x/mod` | `v0.44.0` | BSD-3-Clause |
| `golang.org/x/net` | `v0.64.0` | BSD-3-Clause |
| `golang.org/x/oauth2` | `v0.38.0` | BSD-3-Clause |
| `golang.org/x/sync` | `v0.25.0` | BSD-3-Clause |
| `golang.org/x/sys` | `v0.51.0` | BSD-3-Clause |
| `golang.org/x/term` | `v0.49.0` | BSD-3-Clause |
| `golang.org/x/time` | `v0.16.0` | BSD-3-Clause |
| `golang.org/x/xerrors` | `v0.0.0-20240903120638-7835f813f4da` | BSD-3-Clause |
| `gopkg.in/yaml.v3` | `v3.0.1` | MIT AND Apache-2.0 |
| `modernc.org/libc` | `v1.80.1` | BSD-3-Clause |
| `modernc.org/mathutil` | `v1.7.1` | BSD-3-Clause |
| `modernc.org/memory` | `v1.12.1` | BSD-3-Clause |
| `rsc.io/qr` | `v0.2.0` | BSD-3-Clause |

Notes: `go.yaml.in/yaml/v3` and `gopkg.in/yaml.v3` keep their original MIT-licensed files alongside the Apache-2.0 remainder; `github.com/modelcontextprotocol/go-sdk` is mid-way through relicensing from MIT to Apache-2.0, so both apply; `modernc.org/sqlite` is a translation of SQLite, which is in the public domain; `modernc.org/libc` lists the third-party code it carries in its `LICENSE-3RD-PARTY.md`.

## CC0 1.0 Universal (public domain dedication)

No attribution is required; credited as a courtesy.

- Hero model and outfits (`apps/client/resources/zones/hero/aeloria_hero.glb`, `apps/client/resources/zones/lobby/wardrobe/outfit_*.glb`): derived from the Pixiv VRoid Project sample models Victoria Rubin, Vita, Darkness Shibu, Vivi, Sendagaya Shibu and Sendagaya Shino, recorded as CC0 in `apps/client/assets/models/wardrobe/PROVENANCE.md`.
- Animation (`apps/client/assets/anims/vrm_mocap.bin`): retargeted from the Quaternius Universal Animation Library.

## Original to this project

- The buildings, trees, mounts, pets, hunter panther and summons in the world, mounts and pets directories (`apps/client/assets/models/world/`, `apps/client/resources/zones/world/mounts/`, `apps/client/resources/zones/world/pets/`) are original Kiln models authored in `assets_src/sanctuary.py`. The former third-party meshes have been replaced. Attribution for earlier versions remains in their respective Git revisions.
- Kiln CAD models authored in `assets_src/field.py` and `assets_src/districts.py` (the original bosses, glider, field and district models), Kiln sculpts compiled from `assets_src/**/*.sculpt.yaml` by `make build-models` (slime, tree canopy, cloud, mountain ridge, the dungeon, raid and world bosses, the Frostwing Skyray mount, the biome signature props under `apps/client/assets/models/world/`, and the enemies under `apps/client/resources/zones/world/enemies/`), and the weapons, offhands and accessories under `apps/client/assets/models/wardrobe/` authored in `assets_src/wardrobe/`.
- The icons drawn in Go at run time (`apps/client/icons_gen.go`, `apps/client/gear_icons.go`, `apps/client/art_assets.go`) for items that have no illustration, and for every item, skill and empty equipment slot while the painted icons download or after their download fails.
- All sound effects and music, synthesized at runtime by `pkg/sfx`.

## Illustration and interface artwork

The client uses 140 original JPEG illustrations for embedded art and world icons. Of these, 25 are embedded from `apps/client/assets/art/`, the Frostspire and Astral dungeon floor mosaics ship in the landscape zone under `apps/client/resources/zones/landscape/`, and the 113 item, gear, skill and empty-slot icons ship in the world zone under `apps/client/resources/zones/world/icons/`, which the client downloads after the login screen appears. They comprise 93 inventory objects, 18 skill emblems, six class portraits, eight challenge medallions, four bags, the default equipment symbol, four terrain and building materials, three floor mosaics, a sky panorama and an original AI-generated title panorama (`dawn.jpg`). The item illustrations reference the game's equipment designs. The earlier JPEGs of undocumented origin from `5503db7` through `a855d51` are not included in this set.

The original three landscape sheets under `apps/client/resources/zones/landscape/` (`ground.jpg`, `craft.jpg` and `leaf.png`, added in #11) are new images for Aether, generated from text prompts with the image generation tool of the coding agent that built #11. They are the terrain finishes, the building finishes and the foliage cutouts the renderer projects onto Kiln geometry. `apps/client/resources/zones/landscape/PROVENANCE.md` records how each was produced. The additional `landmarks.png` sheet was generated from a text prompt for the sun gate and windmill in #55. The separately streamed tide sanctuary floor mosaic (`tides.jpg`) is an original illustration generated for Aether with the image generation tool.

The winged compass crest is drawn in `apps/client/assets/logo.svg`. The launcher icon is rasterized from the same vector source.
