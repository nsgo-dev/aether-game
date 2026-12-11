.PHONY: build-server build-loadtest build-models run-server dev-client dev-web build-web test test-headless vet-all tidy clean

build-models:
	kiln sculpt -center -ground -smooth 3 -target-tris 1600 -unwrap-uv -o apps/client/assets/models/boss_colossus.glb assets_src/boss_colossus.sculpt.yaml
	kiln sculpt -center -ground -smooth 3 -target-tris 1600 -unwrap-uv -o apps/client/assets/models/boss_frost.glb assets_src/boss_frost.sculpt.yaml
	kiln sculpt -center -ground -smooth 3 -target-tris 1800 -unwrap-uv -o apps/client/assets/models/boss_astral.glb assets_src/boss_astral.sculpt.yaml
	kiln sculpt -center -ground -smooth 3 -target-tris 900 -unwrap-uv -o apps/client/assets/models/slime.glb assets_src/slime.sculpt.yaml
	kiln sculpt -smooth 3 -target-tris 1100 -unwrap-uv -o apps/client/assets/models/tree_canopy.glb assets_src/tree_canopy.sculpt.yaml
	kiln sculpt -center -smooth 3 -target-tris 1000 -unwrap-uv -o apps/client/assets/models/glider.glb assets_src/glider.sculpt.yaml
	mkdir -p apps/client/assets/models/wardrobe
	kiln assemble assets_src/wardrobe/hero_wardrobe.assembly.yaml -exclude hero -o apps/client/assets/models/wardrobe/hero_wardrobe.glb
	for w in sword astral frost staff hammer bow dagger; do kiln cad assets_src/wardrobe/weapon_$$w.cad.yaml -o apps/client/assets/models/wardrobe/weapon_$$w.glb; done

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
