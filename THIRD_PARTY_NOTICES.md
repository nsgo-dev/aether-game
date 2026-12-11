# Third-Party Notices

Aether's own source code is licensed under the Apache License 2.0 (see `LICENSE`). The client embeds third-party assets under their own licenses, listed below. Per-directory details and the packing scripts are recorded in the `PROVENANCE.md` file next to each asset group.

## Go modules

Every module that `go.mod` requires, direct and indirect, with the license (SPDX expression) of the version pinned there. Some of them are only used by the `go tool nsgo` / `go tool game` build tooling and are not linked into the client or server binaries. The Go standard library and toolchain are BSD-3-Clause. `internal/notices` fails when this table and `go.mod` disagree, or when a declared license does not match the module's license file.

| Module | Version | License |
|---|---|---|
| `github.com/nsgo-dev/game` | `v0.5.1-0.20261209143352-228011a1ac6d` | Apache-2.0 |
| `github.com/nsgo-dev/nsgo` | `v0.5.1-nightly.20261208.0.20261209142258-e23d9d421399` | Apache-2.0 |
| `go.yaml.in/yaml/v3` | `v3.0.6` | MIT AND Apache-2.0 |
| `golang.org/x/crypto` | `v0.59.0` | BSD-3-Clause |
| `golang.org/x/text` | `v0.44.0` | BSD-3-Clause |
| `modernc.org/sqlite` | `v1.64.0` | BSD-3-Clause |
| `cloud.google.com/go/compute/metadata` | `v0.10.0` | Apache-2.0 |
| `github.com/MoeForge/moego` | `v0.1.0-alpha.3` | MIT |
| `github.com/MoeForge/moejs` | `v0.1.1` | Apache-2.0 |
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
| `github.com/lucasb-eyer/go-colorful` | `v1.4.1` | MIT |
| `github.com/makiuchi-d/gozxing` | `v0.1.1` | MIT |
| `github.com/mattn/go-isatty` | `v0.0.24` | MIT |
| `github.com/modelcontextprotocol/go-sdk` | `v1.9.0` | Apache-2.0 AND MIT |
| `github.com/ncruces/go-strftime` | `v1.1.0` | MIT |
| `github.com/nsgo-dev/nsgo-tsx` | `v0.0.0-20261209112431-ae58df1c4950` | Apache-2.0 |
| `github.com/quic-go/qpack` | `v0.6.0` | MIT |
| `github.com/quic-go/quic-go` | `v0.66.0` | MIT |
| `github.com/quic-go/webtransport-go` | `v0.13.0` | MIT |
| `github.com/remyoudompheng/bigfft` | `v0.0.0-20230129092748-24d4a6f8daec` | BSD-3-Clause |
| `github.com/richardlehane/mscfb` | `v1.0.9` | Apache-2.0 |
| `github.com/richardlehane/msoleps` | `v1.0.6` | Apache-2.0 |
| `github.com/segmentio/asm` | `v1.2.1` | MIT-0 |
| `github.com/segmentio/encoding` | `v0.5.4` | MIT |
| `github.com/sergi/go-diff` | `v1.4.5` | MIT |
| `github.com/tiendc/go-deepcopy` | `v1.7.2` | MIT |
| `github.com/udhos/gwob` | `v1.1.0` | MIT |
| `github.com/xuri/efp` | `v0.0.3-0.20260924042702-217b81952dec` | BSD-3-Clause |
| `github.com/xuri/excelize/v2` | `v2.11.1` | BSD-3-Clause |
| `github.com/xuri/nfp` | `v0.0.2-0.20250530014748-2ddeb826f9a9` | BSD-3-Clause |
| `github.com/yosida95/uritemplate/v3` | `v3.0.2` | BSD-3-Clause |
| `github.com/yuin/goldmark` | `v1.8.7` | MIT |
| `golang.org/x/image` | `v0.48.0` | BSD-3-Clause |
| `golang.org/x/mod` | `v0.43.0` | BSD-3-Clause |
| `golang.org/x/net` | `v0.63.0` | BSD-3-Clause |
| `golang.org/x/oauth2` | `v0.38.0` | BSD-3-Clause |
| `golang.org/x/sync` | `v0.25.0` | BSD-3-Clause |
| `golang.org/x/sys` | `v0.50.0` | BSD-3-Clause |
| `golang.org/x/term` | `v0.48.0` | BSD-3-Clause |
| `golang.org/x/time` | `v0.16.0` | BSD-3-Clause |
| `golang.org/x/xerrors` | `v0.0.0-20240903120638-7835f813f4da` | BSD-3-Clause |
| `modernc.org/libc` | `v1.80.1` | BSD-3-Clause |
| `modernc.org/mathutil` | `v1.7.1` | BSD-3-Clause |
| `modernc.org/memory` | `v1.12.1` | BSD-3-Clause |
| `rsc.io/qr` | `v0.2.0` | BSD-3-Clause |

Notes: `go.yaml.in/yaml/v3` keeps its original MIT-licensed files alongside the Apache-2.0 remainder; `github.com/modelcontextprotocol/go-sdk` is mid-way through relicensing from MIT to Apache-2.0, so both apply; `modernc.org/sqlite` is a translation of SQLite, which is in the public domain; `modernc.org/libc` lists the third-party code it carries in its `LICENSE-3RD-PARTY.md`.

## Creative Commons Attribution 4.0 (CC BY 4.0)

License text: https://creativecommons.org/licenses/by/4.0/

These models were obtained via Objaverse (dataset under ODC-By 1.0) from Sketchfab. They were modified for Aether: reoriented to +Z, grounded and centered, decimated, baseColor textures downscaled, and some recolored or tinted in-engine (`assets_src/mounts/pack_mount.go`). Their use here does not imply endorsement by the authors.

### Mounts (`apps/client/assets/models/mounts/`)

| File | Work | Author | Source |
|---|---|---|---|
| `mount_steed.glb` | "Armored Horse" | naminoff (https://sketchfab.com/naminoff) | `objaverse:98c3f1c40a6b422dba76bf5403e0a3d8` |
| `mount_wolf.glb` | "Alpha wolf" | PrinceAli (https://sketchfab.com/PrinceAli) | `objaverse:eabfb1220f3d4c4c88f3216bcf3d3bd0` |
| `mount_broom.glb` | "CT4012 Witchs Broom Stick, vehicle Design" | JordanBrayne (https://sketchfab.com/JordanBrayne) | `objaverse:0c6ec6e488b147349f6e1da7a316174d` |
| `mount_sword.glb` | "Fantasy Greatsword pbr" | MarcHoogkamp (https://sketchfab.com/MarcHoogkamp) | `objaverse:4cbd365f08054b8eb25ea667963abb23` |
| `mount_phoenix.glb` | "phoenix bird" | NORBERTO-3D (https://sketchfab.com/norberto3d) | `objaverse:844ba0cf144a413ea92c779f18912042` |

`mount_wolf.glb` and `mount_phoenix.glb` are also reused, tinted, as hunter beasts.

### Pets, hunter beasts and summons (`apps/client/assets/models/pets/`)

| File | Work | Author | Source |
|---|---|---|---|
| `pet_fox.glb` | "Low Poly Fox Model" | par0xysmArt (https://sketchfab.com/par0xysmArt) | `objaverse:7282c3e80999432abf39faec737c234b` |
| `pet_owl.glb` | "Red Eagle [bird model]" | zoracalyx (https://sketchfab.com/zoracalyx) | `objaverse:f39aba52e20347b5868ae137dd9c85eb` |
| `pet_cub.glb` | "Polar bear" | Gatotron (https://sketchfab.com/Gatotron) | `objaverse:53720baedd98448a8c71395a0a23cc5d` |
| `pet_dragon.glb` | "Baby Dragon Character" | xeratdragons (https://sketchfab.com/xeratdragons) | `objaverse:4b5e7f88645f4c0aa282d5c8f1c8b9d8` |
| `pet_lotus.glb` | "Hand Painted Lotus Plant" | Sarath K (https://sketchfab.com/sarathk) | `objaverse:aeceb2d45fb84a69a394363d437c20d7` |
| `pet_wisp.glb` | "Friendly Ghost" | LunarStrawberry (https://sketchfab.com/LunarStrawberry) | `objaverse:22cc9cdbaafc4f5fa00b482d55e079b3` |
| `beast_panther.glb` | "Leopard001-attack03" | opiats (https://sketchfab.com/opiats) | `objaverse:0d9cce56f413419fbf01b691f6bf4dfa` |
| `summon_elemental.glb` | "Desert Rock Elemental" | Tramicful (https://sketchfab.com/Tramicful) | `objaverse:ffcfbc6d0a3c479a97b928c47f4b861a` |
| `summon_turret.glb` | "Sentry Turret - 'Darwin' Auto Cannon" | seangorman (https://sketchfab.com/seangorman) | `objaverse:17840b0ce9754d78b0610e525a7a7ef5` |
| `summon_totem.glb` | "Highmountain Tauren Shaman Totem" | Batuhan13 (https://sketchfab.com/Batuhan13) | `objaverse:2c2d163a385b479b97d09f8daf0bf564` |

`pet_dragon.glb` is also drawn, recolored and scaled up, as the Dragonfrost World Boss.

## CC0 1.0 Universal (public domain dedication)

No attribution is required; credited as a courtesy.

- World architecture and nature (`apps/client/assets/models/world/`): KayKit Medieval Hexagon Pack 1.0 and KayKit Dungeon Remastered 1.0 by Kay Lousberg; Stylized Nature MegaKit by Quaternius.
- Hero model and outfits (`apps/client/assets/models/aeloria_hero.glb`, `apps/client/assets/models/wardrobe/outfit_*.glb`): derived from the Pixiv VRoid Project sample models Victoria Rubin, Vita, Darkness Shibu, Vivi, Sendagaya Shibu and Sendagaya Shino, recorded as CC0 in `apps/client/assets/models/wardrobe/PROVENANCE.md`.
- Animation (`apps/client/assets/anims/vrm_mocap.bin`): retargeted from the Quaternius Universal Animation Library.

## Original to this project

- Kiln-sculpted models compiled from `assets_src/*.sculpt.yaml` (`boss_*.glb`, `slime.glb`, `glider.glb`, `tree_canopy.glb`) and the weapons, offhands and accessories under `apps/client/assets/models/wardrobe/` authored in `assets_src/wardrobe/`.
- All sound effects and music, synthesized at runtime by `pkg/sfx`.

## Provenance unknown

The 110 JPEG images in `apps/client/assets/art/` (sky and terrain textures, class portraits, dungeon art, equipment and item icons, bag icons) were added without any recorded source, author or license (first added in commit `5503db7`, expanded through `a855d51`). Until their provenance is established they must be treated as unlicensed for redistribution; replace or document them before any public release.
