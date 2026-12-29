#!/usr/bin/env bash
# Builds the release web client (go tool nsgo build -target web, the same build as `make build-web`) and fails when the bytes a browser must download before the login screen exceed the budget once gzip-compressed (gzip -9, what a static host serves with Content-Encoding: gzip).
#
# Everything the web page loads counts toward the login budget, except the zone downloads: apps/client/resources/zones/<zone>/ ships as <bundle>/zones/<zone>/, and the client fetches those files with cx.ReadAsset only after login (the hero zone's character model, the landscape zone's terrain, building and foliage sheets, the lobby zone's outfits, the world zone's enemies, pets and painted icons; see apps/client/scene_loader.go). They are reported separately. Background music has nothing to download: pkg/sfx synthesizes it at run time. The releases/ archive and the precompressed .gz/.br/.gzip siblings are not downloaded by the page and are skipped.
#
#   scripts/web-size-check.sh                  # 25 MiB budget
#   WEB_BUDGET_MIB=20 scripts/web-size-check.sh
#   WEB_DIST=apps/client/dist/web scripts/web-size-check.sh   # measure an existing build, skip building
set -euo pipefail

BUDGET_MIB="${WEB_BUDGET_MIB:-25}"
BUDGET=$((BUDGET_MIB * 1024 * 1024))

cd "$(dirname "$0")/.."

dist="${WEB_DIST:-}"
if [ -z "$dist" ]; then
	out="$(mktemp -d)"
	trap 'rm -rf "$out"' EXIT
	(cd apps/client && go tool nsgo build -target web -output "$out" >&2)
	dist="$out"
fi
if [ ! -d "$dist" ]; then
	echo "web-size-check: $dist is not a directory" >&2
	exit 1
fi

wasm_count=$(find "$dist" -type f -name '*.wasm' | wc -l | tr -d ' ')
if [ "$wasm_count" -eq 0 ]; then
	echo "web-size-check: no .wasm file under $dist; the web build layout changed" >&2
	exit 1
fi

login=0
lazy=0
largest=""
while IFS= read -r -d '' f; do
	rel="${f#"$dist"/}"
	case "$rel" in
	*.gz | *.br | *.gzip | releases/* | */releases/*) continue ;;
	esac
	size=$(gzip -9 -c "$f" | wc -c | tr -d ' ')
	case "$rel" in
	*resources/zones/* | zones/* | */zones/*)
		lazy=$((lazy + size))
		;;
	*)
		login=$((login + size))
		largest="$largest$size $rel"$'\n'
		;;
	esac
done < <(find "$dist" -type f -print0)

mib() { awk -v b="$1" 'BEGIN { printf "%.2f MiB", b / 1048576 }'; }

echo "web-size-check: login download $(mib "$login") gzip (budget $(mib "$BUDGET")); zone assets loaded later $(mib "$lazy") gzip"
echo "web-size-check: largest login files (gzip bytes):"
printf '%s' "$largest" | sort -rn | head -8 | sed 's/^/  /'
if [ "$login" -gt "$BUDGET" ]; then
	echo "web-size-check: FAIL: the login download is $(mib "$login"), over the $(mib "$BUDGET") budget" >&2
	exit 1
fi
echo "web-size-check: OK"
