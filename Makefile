.PHONY: kiln-tool install-kiln-skill preview-hub preview-districts build-server build-loadtest build-models build-field build-sanctuary build-wardrobe pack-hero pack-outfit pack-wayfinder pack-mount pack-world-prop bake-mocap run-server dev-client dev-web build-web package-macos package-windows package-linux package-desktop vet-android vet-ios vet-mobile test test-headless vet-all gofmt-check docs-check fuzz-protocol loadtest-smoke web-size container-check tidy clean

WARDROBE_SRC := assets_src/wardrobe
WARDROBE_OUT := apps/client/assets/models/wardrobe
# Intermediate meshes between `kiln cad` / `kiln assemble` and the final `kiln mesh` pass (under the git-ignored bin/).
MODEL_TMP := bin/kiln-models
WEAPON_CAD := $(wildcard $(WARDROBE_SRC)/weapon_*.cad.yaml) $(wildcard $(WARDROBE_SRC)/offhand_*.cad.yaml)
# The gear_* parts are not shipped on their own: hero_accessories.assembly.yaml assembles them, skinned to the hero rig, into hero_accessories.glb.
GEAR_CAD := $(wildcard $(WARDROBE_SRC)/gear_*.cad.yaml)

# Every model is built with this pinned Kiln, installed into the git-ignored bin/ on first use, so `make build-models` reproduces the committed .glb files byte for byte on any machine. Bump KILN_VERSION, run `make build-models` and commit the rebuilt models together. KILN=<path> overrides it for one run.
KILN_VERSION := e8f2a060bb6a
KILN_PINNED := bin/kiln-$(KILN_VERSION)
KILN ?= $(KILN_PINNED)
PREVIEW_KILN := $(KILN)
FIELD_OUT := apps/client/assets/models/field
# The cloud and mountain ridge sculpts compile into the field scenery set (build-field), not by the generic loop below.
FIELD_SCULPT := assets_src/cloud.sculpt.yaml assets_src/ridge.sculpt.yaml

# Every other assets_src/<dir>/<name>.sculpt.yaml compiles with the flags on its first line ("# kiln-flags: ..."), so a new sculpt needs no Makefile edit. Models the login screen needs go to apps/client/assets/models/<dir>/<name>.glb, embedded into the binary; enemies, bosses and mounts go to apps/client/resources/zones/world/<dir>/<name>.glb, which the client downloads after login (apps/client/scene_loader.go lists each zone's files). The Python generators (field.py, districts.py, sanctuary.py) build the bosses, glider, field scenery, Sanctuary buildings, mounts and pets with kiln cad; sanctuary.py writes the pets and mounts into the world zone too. kiln is deterministic: with the pinned KILN_VERSION, rerunning this target leaves every .glb byte-identical (apps/client/model_provenance_test.go checks the source/model pairing).
SCULPT_SRC := $(filter-out $(FIELD_SCULPT),$(sort $(shell find assets_src -name '*.sculpt.yaml')))
MODEL_OUT := apps/client/assets/models
WORLD_ZONE_OUT := apps/client/resources/zones/world

$(KILN_PINNED):
	@mkdir -p bin/.kiln-gobin
	GOBIN=$(CURDIR)/bin/.kiln-gobin go install github.com/nsgo-dev/kiln-app/apps/kiln/cmd/kiln@$(KILN_VERSION)
	mv bin/.kiln-gobin/kiln $@

# Installs the pinned Kiln unless KILN points somewhere else.
kiln-tool: $(if $(filter $(KILN_PINNED),$(KILN)),$(KILN_PINNED))

# Installs the agent skill that matches the pinned Kiln into the Claude Code and Codex skills directories (AGENTS.md: read it before authoring a model). Re-run after bumping KILN_VERSION.
install-kiln-skill: kiln-tool
	@for d in $(HOME)/.claude/skills $(HOME)/.codex/skills; do \
		rm -rf $$d/kiln && mkdir -p $$d/kiln && $(KILN) skill > $$d/kiln/SKILL.md && echo "installed $$d/kiln"; \
	done

preview-districts: kiln-tool
	go run ./cmd/kilnhub -kiln "$(PREVIEW_KILN)" -district all

preview-hub: kiln-tool
	go run ./cmd/kilnhub -kiln "$(PREVIEW_KILN)" -o bin/hub.png

build-models: kiln-tool build-wardrobe build-field build-sanctuary
	@for f in $(SCULPT_SRC); do \
		rel=$${f#assets_src/}; out=$(MODEL_OUT)/$${rel%.sculpt.yaml}.glb; \
		case $$rel in enemies/* | boss_* | mounts/*) out=$(WORLD_ZONE_OUT)/$${rel%.sculpt.yaml}.glb ;; esac; \
		flags=$$(sed -n 's/^# kiln-flags: //p' $$f); \
		test -n "$$flags" || { echo "$$f: missing '# kiln-flags:' header"; exit 1; }; \
		mkdir -p $$(dirname $$out); \
		echo "$(KILN) sculpt $$flags -o $$out $$f"; \
		$(KILN) sculpt $$flags -o $$out $$f >/dev/null || exit 1; \
	done

build-sanctuary: kiln-tool
	KILN="$(KILN)" python3 -B assets_src/sanctuary.py

build-field: kiln-tool
	KILN="$(KILN)" python3 assets_src/field.py
	KILN="$(KILN)" python3 -B assets_src/districts.py
	KILN="$(KILN)" python3 -B assets_src/architecture.py
	$(KILN) sculpt -smooth 2 -target-tris 480 -unwrap-uv -o $(FIELD_OUT)/cloud.glb assets_src/cloud.sculpt.yaml
	$(KILN) sculpt -target-tris 620 -unwrap-uv -o $(FIELD_OUT)/ridge.glb assets_src/ridge.sculpt.yaml

# Wardrobe weapons, offhands and the hero accessories, with the flags apps/client/assets/models/wardrobe/PROVENANCE.md records.
build-wardrobe: kiln-tool $(GEAR_CAD)
	mkdir -p $(WARDROBE_OUT) $(MODEL_TMP)
	$(KILN) assemble -o $(MODEL_TMP)/hero_accessories.glb $(WARDROBE_SRC)/hero_accessories.assembly.yaml
	$(KILN) mesh -subdivide 1 -smooth 2 -unwrap-uv -o $(WARDROBE_OUT)/hero_accessories.glb $(MODEL_TMP)/hero_accessories.glb
	for f in $(WEAPON_CAD); do \
		n=$$(basename $$f .cad.yaml); \
		$(KILN) cad -unwrap-uv -o $(MODEL_TMP)/$$n.glb $$f && \
		$(KILN) mesh -subdivide 1 -smooth 1 -o $(WARDROBE_OUT)/$$n.glb $(MODEL_TMP)/$$n.glb || exit 1; \
	done

# The Go packers under assets_src normalize third-party source models; they read files that are not in the repository, so each target takes IN=<source file> (and OUT where the destination varies). PACK_FLAGS passes extra packer flags.
pack-hero:
	@test -n "$(IN)" || { echo "usage: make pack-hero IN=<Victoria_Rubin.glb>"; exit 2; }
	go run ./assets_src/wardrobe/pack_hero.go -in $(IN) -out apps/client/resources/zones/hero/aeloria_hero.glb $(PACK_FLAGS)

pack-outfit:
	@test -n "$(IN)" -a -n "$(OUT)" || { echo "usage: make pack-outfit IN=<kiln assemble -exclude hero output .glb> OUT=apps/client/resources/zones/lobby/wardrobe/outfit_<name>.glb"; exit 2; }
	go run ./assets_src/wardrobe/pack_outfit.go -in $(IN) -out $(OUT) $(PACK_FLAGS)

# Blender-authored outfits are rebuilt only on demand (not part of build-models), with the Blender version pinned here.
BLENDER_VERSION := 5.2
BLENDER ?= blender

pack-wayfinder:
	@$(BLENDER) --version | head -1 | grep -q "^Blender $(BLENDER_VERSION)" || { echo "pack-wayfinder needs Blender $(BLENDER_VERSION) (set BLENDER=<path>)"; exit 2; }
	$(BLENDER) -b --factory-startup --python assets_src/wardrobe/wayfinder/build_outfit.py -- --seren assets_src/wardrobe/wayfinder/seren.blend --tex assets_src/wardrobe/wayfinder/tex --hero apps/client/resources/zones/hero/aeloria_hero.glb --out apps/client/resources/zones/lobby/wardrobe/outfit_wayfinder.glb

pack-mount:
	@test -n "$(IN)" -a -n "$(OUT)" || { echo "usage: make pack-mount IN=<raw .glb> OUT=apps/client/resources/zones/world/mounts/<name>.glb [PACK_FLAGS=...]"; exit 2; }
	go run ./assets_src/mounts/pack_mount.go -in $(IN) -out $(OUT) $(PACK_FLAGS)

pack-world-prop:
	@test -n "$(IN)" -a -n "$(OUT)" || { echo "usage: make pack-world-prop IN=<raw .glb> OUT=apps/client/assets/models/world/<name>.glb [PACK_FLAGS=...]"; exit 2; }
	go run ./assets_src/world/pack_world_prop.go -in $(IN) -out $(OUT) $(PACK_FLAGS)

bake-mocap:
	@test -n "$(IN)" || { echo "usage: make bake-mocap IN=<AnimationLibrary_Godot_Standard.gltf>"; exit 2; }
	go run ./assets_src/anims/bake_mocap.go -in $(IN) -out apps/client/assets/anims/vrm_mocap.bin $(PACK_FLAGS)

build-server:
	CGO_ENABLED=0 go build -o bin/aether-server ./cmd/server

build-loadtest:
	CGO_ENABLED=0 go build -o bin/aether-loadtest ./cmd/loadtest

run-server:
	go run ./cmd/server -ws 127.0.0.1:8443 -udp :8444 -auth-addr 127.0.0.1:8445 -metrics 127.0.0.1:8081 -allow-anonymous

dev-client:
	cd apps/client && go tool nsgo dev

dev-web:
	cd apps/client && go tool nsgo dev -target web

# Release web bundle in apps/client/dist: nsgo release builds link with -s -w, -trimpath and the nsgo_release tag (no dev client), and ship .br/.gz siblings; the wasm is about 3.8 MB smaller than a plain go build.
build-web:
	cd apps/client && go tool nsgo build -target web

# Desktop client packages, built by `nsgo build` from apps/client/nsgo.yaml (name, version and apps/client/assets/Icon.png, the raster of the Aether crest logo). Every target compiles with CGO_ENABLED=0 and cross-builds from any host, except the macOS bundle, which needs macOS's codesign for its ad hoc signature. Installers (DMG, setup.exe, .deb/AppImage) are left out; drop -installers=false to make them.
PACKAGE_DIR := $(CURDIR)/dist/packages
MACOS_TARGET ?= macos_arm64
NSGO_PACKAGE = cd apps/client && go tool nsgo build -installers=false -open=false

# macOS: dist/packages/macos/以太之境-<version>-macos_arm64/以太之境.app (Contents/MacOS binary, Info.plist, AppIcon.icns, ad hoc signed). MACOS_TARGET=macos_x64 builds for Intel Macs.
package-macos:
	$(NSGO_PACKAGE) -target $(MACOS_TARGET) -output $(PACKAGE_DIR)/macos

# Windows: dist/packages/windows/以太之境-<version>-windows_x64/以太之境.exe with the app icon and version resources linked in (-H=windowsgui), plus THIRD_PARTY_NOTICES.txt.
package-windows:
	$(NSGO_PACKAGE) -target windows_x64 -output $(PACKAGE_DIR)/windows

# Linux: dist/packages/linux/以太之境-<version>-linux_x64/以太之境, a static linux/amd64 binary with its .desktop entry, icon and THIRD_PARTY_NOTICES.txt beside it.
package-linux:
	$(NSGO_PACKAGE) -target linux_x64 -output $(PACKAGE_DIR)/linux

package-desktop: package-macos package-windows package-linux

# Mobile type checks. Android (pure Go, CGO_ENABLED=0) vets on any host; ios/arm64 always links through cgo, so go vet needs the iOS SDK, which `nsgo check` finds through Xcode (vet-ios runs on macOS only).
vet-android:
	GOOS=android GOARCH=arm64 CGO_ENABLED=0 go vet ./apps/client/...

vet-ios:
	cd apps/client && go tool nsgo check -target ios

vet-mobile: vet-android vet-ios

test:
	go test -race ./data/... ./pkg/... ./cmd/... ./internal/...

test-headless:
	go tool nsgo test ./apps/client/...

vet-all:
	go vet ./data/... ./pkg/... ./cmd/... ./apps/client/...
	GOOS=linux CGO_ENABLED=0 go vet ./data/... ./pkg/... ./cmd/... ./apps/client/...
	GOOS=windows CGO_ENABLED=0 go vet ./data/... ./pkg/... ./cmd/... ./apps/client/...
	GOOS=js GOARCH=wasm go vet ./data/... ./pkg/... ./apps/client/...
	$(MAKE) vet-android

gofmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt -l lists unformatted files:"; echo "$$out"; exit 1; fi

# Doc counts, the server flag table and the key tables against the code. AETHER_WRITE_DOCS=1 regenerates docs/facts.yaml and the generated blocks.
docs-check:
	go test ./internal/docscheck

# Every pkg/protocol decoder fuzz target for FUZZTIME each (default 30s); CI runs it on every push to main.
fuzz-protocol:
	scripts/fuzz-protocol.sh

loadtest-smoke:
	scripts/loadtest-smoke.sh

web-size:
	scripts/web-size-check.sh

container-check:
	scripts/container-check.sh

tidy:
	go mod tidy

clean:
	rm -rf bin dist apps/client/dist
