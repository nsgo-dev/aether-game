#!/usr/bin/env bash
# Runs every native Go fuzz target in pkg/protocol for FUZZTIME each (default 30s), one target at a time because `go test -fuzz` accepts a single target per run. A crash leaves its failing input under pkg/protocol/testdata/fuzz/<target>/ and fails the script.
#
#   scripts/fuzz-protocol.sh            # 30 s per target (CI on main)
#   FUZZTIME=5s scripts/fuzz-protocol.sh # short smoke (CI on pull requests)
#   scripts/fuzz-protocol.sh FuzzDecodeProfile FuzzDecodeChat   # only the named targets
set -euo pipefail

FUZZTIME="${FUZZTIME:-30s}"
PKG=./pkg/protocol

cd "$(dirname "$0")/.."

if [ "$#" -gt 0 ]; then
	targets="$*"
else
	targets=$(go test -list '^Fuzz' "$PKG" | grep '^Fuzz' || true)
fi
if [ -z "$targets" ]; then
	echo "fuzz-protocol: no fuzz targets found in $PKG" >&2
	exit 1
fi

count=0
for t in $targets; do
	echo "fuzz-protocol: $t for $FUZZTIME"
	go test -run '^$' -fuzz "^${t}\$" -fuzztime "$FUZZTIME" "$PKG"
	count=$((count + 1))
done
echo "fuzz-protocol: $count targets passed ($FUZZTIME each)"
