.PHONY: build-server build-loadtest build-models build-field build-wardrobe pack-hero pack-outfit pack-mount pack-world-prop bake-mocap run-server dev-client dev-web build-web test test-headless vet-all tidy clean

WARDROBE_SRC := assets_src/wardrobe
WARDROBE_OUT := apps/client/assets/models/wardrobe
# Intermediate meshes between `kiln cad` / `kiln assemble` and the final `kiln mesh` pass (under the git-ignored bin/).
MODEL_TMP := bin/kiln-models
WEAPON_CAD := $(wildcard $(WARDROBE_SRC)/weapon_*.cad.yaml) $(wildcard $(WARDROBE_SRC)/offhand_*.cad.yaml)
# The gear_* parts are not shipped on their own: hero_accessories.assembly.yaml assembles them, skinned to the hero rig, into hero_accessories.glb.
GEAR_CAD := $(wildcard $(WARDROBE_SRC)/gear_*.cad.yaml)

KILN ?= kiln
FIELD_OUT := apps/client/assets/models/field

build-field:
	KILN="$(KILN)" python3 assets_src/field.py
	$(KILN) sculpt -smooth 2 -target-tris 480 -unwrap-uv -o $(FIELD_OUT)/cloud.glb assets_src/cloud.sculpt.yaml
	$(KILN) sculpt -target-tris 620 -unwrap-uv -o $(FIELD_OUT)/ridge.glb assets_src/ridge.sculpt.yaml

build-models: build-wardrobe build-field
	kiln sculpt -center -ground -smooth 3 -target-tris 1600 -unwrap-uv -o apps/client/assets/models/boss_colossus.glb assets_src/boss_colossus.sculpt.yaml
	kiln sculpt -center -ground -smooth 3 -target-tris 1600 -unwrap-uv -o apps/client/assets/models/boss_frost.glb assets_src/boss_frost.sculpt.yaml
	kiln sculpt -center -ground -smooth 3 -target-tris 1800 -unwrap-uv -o apps/client/assets/models/boss_astral.glb assets_src/boss_astral.sculpt.yaml
	kiln sculpt -center -ground -smooth 3 -target-tris 900 -unwrap-uv -o apps/client/assets/models/slime.glb assets_src/slime.sculpt.yaml
	kiln sculpt -smooth 3 -target-tris 1100 -unwrap-uv -o apps/client/assets/models/tree_canopy.glb assets_src/tree_canopy.sculpt.yaml
	kiln sculpt -center -smooth 3 -target-tris 1000 -unwrap-uv -o apps/client/assets/models/glider.glb assets_src/glider.sculpt.yaml

# Wardrobe weapons, offhands and the hero accessories, with the flags apps/client/assets/models/wardrobe/PROVENANCE.md records.
build-wardrobe: $(GEAR_CAD)
	mkdir -p $(WARDROBE_OUT) $(MODEL_TMP)
	kiln assemble -o $(MODEL_TMP)/hero_accessories.glb $(WARDROBE_SRC)/hero_accessories.assembly.yaml
	kiln mesh -subdivide 1 -smooth 2 -unwrap-uv -o $(WARDROBE_OUT)/hero_accessories.glb $(MODEL_TMP)/hero_accessories.glb
	for f in $(WEAPON_CAD); do \
		n=$$(basename $$f .cad.yaml); \
		kiln cad -unwrap-uv -o $(MODEL_TMP)/$$n.glb $$f && \
		kiln mesh -subdivide 1 -smooth 1 -o $(WARDROBE_OUT)/$$n.glb $(MODEL_TMP)/$$n.glb || exit 1; \
	done

# The Go packers under assets_src normalize third-party source models; they read files that are not in the repository, so each target takes IN=<source file> (and OUT where the destination varies). PACK_FLAGS passes extra packer flags.
pack-hero:
	@test -n "$(IN)" || { echo "usage: make pack-hero IN=<Victoria_Rubin.glb>"; exit 2; }
	go run ./assets_src/wardrobe/pack_hero.go -in $(IN) -out apps/client/assets/models/aeloria_hero.glb $(PACK_FLAGS)

pack-outfit:
	@test -n "$(IN)" -a -n "$(OUT)" || { echo "usage: make pack-outfit IN=<kiln assemble -exclude hero output .glb> OUT=$(WARDROBE_OUT)/outfit_<name>.glb"; exit 2; }
	go run ./assets_src/wardrobe/pack_outfit.go -in $(IN) -out $(OUT) $(PACK_FLAGS)

pack-mount:
	@test -n "$(IN)" -a -n "$(OUT)" || { echo "usage: make pack-mount IN=<raw .glb> OUT=apps/client/assets/models/mounts/<name>.glb [PACK_FLAGS=...]"; exit 2; }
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
	go run ./cmd/server -ws :8443 -udp :8444 -metrics 127.0.0.1:8081 -allow-anonymous

dev-client:
	cd apps/client && go tool nsgo dev

dev-web:
	cd apps/client && go tool nsgo dev -target web

# Release web bundle in apps/client/dist: nsgo release builds link with -s -w, -trimpath and the nsgo_release tag (no dev client), and ship .br/.gz siblings; the wasm is about 3.8 MB smaller than a plain go build.
build-web:
	cd apps/client && go tool nsgo build -target web

test:
	go test -race ./data/... ./pkg/... ./cmd/...

test-headless:
	go tool nsgo test ./apps/client/...

vet-all:
	go vet ./data/... ./pkg/... ./cmd/... ./apps/client/...
	GOOS=linux CGO_ENABLED=0 go vet ./data/... ./pkg/... ./cmd/... ./apps/client/...
	GOOS=windows CGO_ENABLED=0 go vet ./data/... ./pkg/... ./cmd/... ./apps/client/...
	GOOS=js GOARCH=wasm go vet ./data/... ./pkg/... ./apps/client/...

tidy:
	go mod tidy

clean:
	rm -rf bin dist apps/client/dist
