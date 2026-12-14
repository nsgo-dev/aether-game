#!/usr/bin/env bash
# Coverage floors: runs the tests of the server-side packages and of the headless client with coverage profiles, prints the statement coverage of each, and fails when one falls below its floor.
#
#   pkg/sim, pkg/protocol, pkg/server, pkg/progression, pkg/auth   >= 75% each (PKG_FLOOR)
#   apps/client logic files                                        >= 50%      (CLIENT_FLOOR)
#
# The apps/client figure covers every non-test Go file of the package except the GPU render files listed in CLIENT_RENDER_FILES: those build meshes, materials, pipelines and draw lists against a gpu.Device and only run inside a frame callback, so their coverage depends on how many frames the software GPU of the headless tests draws rather than on the tested logic. Everything else (UI panels, input, settings, camera, i18n, saves, session and HUD state) counts.
#
#   scripts/coverage-check.sh
#   COVERAGE_ONLY=pkg scripts/coverage-check.sh       # only the five packages
#   COVERAGE_ONLY=client scripts/coverage-check.sh    # only apps/client
#   COVERAGE_VERBOSE=1 scripts/coverage-check.sh      # also print per-file apps/client coverage
#   COVERAGE_DIR=out scripts/coverage-check.sh        # keep the profiles in out/
set -euo pipefail

PKG_FLOOR="${PKG_FLOOR:-75}"
CLIENT_FLOOR="${CLIENT_FLOOR:-50}"
ONLY="${COVERAGE_ONLY:-all}"

# GPU render files of apps/client, excluded from the client logic figure (see above).
CLIENT_RENDER_FILES=(
	renderer.go       # toonRenderer: GPU setup, draw-list build and pass encoding
	particles_3d.go   # GPU-instanced particle emitters and uploads
	particles_world.go
	meshes.go         # procedural mesh generation for GPU upload
	world_props.go    # glTF prop upload and draw emission
	gltf_models.go
	mounts_3d.go      # skinned mount meshes and palettes
	pets_3d.go
	paperdoll_3d.go
	vrm_world.go      # VRM character GPU parts and draws
	kiln_bosses.go    # Kiln boss model upload and draws
	enemy_models.go
	scene_loader.go   # scene YAML to GPU static props and backdrop draws
	textures.go       # procedural texture painting for GPU upload
	main.go           # process entry point
)

cd "$(dirname "$0")/.."

out="${COVERAGE_DIR:-}"
if [ -z "$out" ]; then
	out="$(mktemp -d)"
	trap 'rm -rf "$out"' EXIT
fi
mkdir -p "$out"

fail=0
report() { # name percent floor
	if awk -v p="$2" -v f="$3" 'BEGIN { exit !(p + 0 < f + 0) }'; then
		printf 'FAIL  %-32s %6.1f%%  (floor %s%%)\n' "$1" "$2" "$3"
		fail=1
	else
		printf 'ok    %-32s %6.1f%%  (floor %s%%)\n' "$1" "$2" "$3"
	fi
}

if [ "$ONLY" = all ] || [ "$ONLY" = pkg ]; then
	for p in sim protocol server progression auth; do
		profile="$out/$p.out"
		if ! go test -count=1 -coverprofile="$profile" "./pkg/$p/" >"$out/$p.log" 2>&1; then
			cat "$out/$p.log"
			echo "coverage-check: tests of pkg/$p failed" >&2
			exit 1
		fi
		pct="$(go tool cover -func="$profile" | awk '/^total:/ { sub(/%/, "", $NF); print $NF }')"
		report "pkg/$p" "$pct" "$PKG_FLOOR"
	done
fi

if [ "$ONLY" = all ] || [ "$ONLY" = client ]; then
	profile="$out/client.out"
	# A few headless UI flows wait on wall-clock deadlines that coverage counters can push past on a loaded runner; one rerun keeps a timing flake from hiding the coverage figure. Correctness is still gated by the plain client test run of the test-and-vet job, and a second failure fails here.
	if ! go test -count=1 -timeout 30m -coverprofile="$profile" ./apps/client/ >"$out/client.log" 2>&1; then
		grep -E '^(--- FAIL|FAIL)' "$out/client.log" >&2 || true
		echo "coverage-check: apps/client tests failed under coverage; running them once more" >&2
		if ! go test -count=1 -timeout 30m -coverprofile="$profile" ./apps/client/ >"$out/client.log" 2>&1; then
			cat "$out/client.log"
			echo "coverage-check: tests of apps/client failed" >&2
			exit 1
		fi
	fi
	exclude="$(IFS=,; echo "${CLIENT_RENDER_FILES[*]}")"
	pct="$(awk -v verbose="${COVERAGE_VERBOSE:-0}" -v exclude="$exclude" '
		BEGIN { n = split(exclude, ex, ","); for (i = 1; i <= n; i++) skip[ex[i]] = 1 }
		NR == 1 { next }
		{
			split($1, loc, ":"); path = loc[1]; base = path; sub(/.*\//, "", base)
			stmts = $2; hit = ($3 > 0)
			if (base in skip) next
			total += stmts; files[base] += stmts
			if (hit) { covered += stmts; cov[base] += stmts }
		}
		END {
			if (verbose == 1) for (f in files) printf "      %-28s %6.1f%%  (%d statements)\n", f, 100 * cov[f] / files[f], files[f] > "/dev/stderr"
			if (total == 0) { print 0; exit }
			printf "%.1f\n", 100 * covered / total
		}' "$profile")"
	all="$(go tool cover -func="$profile" | awk '/^total:/ { sub(/%/, "", $NF); print $NF }')"
	report "apps/client (logic files)" "$pct" "$CLIENT_FLOOR"
	printf '      apps/client (all files, informational) %s%%\n' "$all"
fi

exit "$fail"
