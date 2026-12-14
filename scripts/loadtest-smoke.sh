#!/usr/bin/env bash
# Loadtest smoke: builds the dedicated server and the load tester with CGO_ENABLED=0, starts the server on loopback (no accounts, in-memory saves), and runs cmd/loadtest bots against it over WebSocket, reading the server's /metrics. cmd/loadtest exits 1 on any BREACH (tick p99, unexpected disconnects, save queue, room mix), which fails this script.
#
#   scripts/loadtest-smoke.sh
#   CLIENTS=50 DURATION=60s scripts/loadtest-smoke.sh
set -euo pipefail

CLIENTS="${CLIENTS:-24}"
DURATION="${DURATION:-20s}"
WS_PORT="${WS_PORT:-18443}"
METRICS_PORT="${METRICS_PORT:-18081}"

cd "$(dirname "$0")/.."

bin="$(mktemp -d)"
server_pid=""
cleanup() {
	if [ -n "$server_pid" ] && kill -0 "$server_pid" 2>/dev/null; then
		kill -TERM "$server_pid" 2>/dev/null || true
		wait "$server_pid" 2>/dev/null || true
	fi
	rm -rf "$bin"
}
trap cleanup EXIT INT TERM

CGO_ENABLED=0 go build -o "$bin/aether-server" ./cmd/server
CGO_ENABLED=0 go build -o "$bin/aether-loadtest" ./cmd/loadtest

"$bin/aether-server" -ws "127.0.0.1:$WS_PORT" -udp "" -auth-addr "" -metrics "127.0.0.1:$METRICS_PORT" -save-dir "" -shutdown-countdown 0s -log-level warn &
server_pid=$!

ready=""
for _ in $(seq 1 60); do
	if curl -fsS "http://127.0.0.1:$METRICS_PORT/readyz" >/dev/null 2>&1; then
		ready=1
		break
	fi
	if ! kill -0 "$server_pid" 2>/dev/null; then
		echo "loadtest-smoke: the server exited before it was ready" >&2
		exit 1
	fi
	sleep 0.5
done
if [ -z "$ready" ]; then
	echo "loadtest-smoke: the server was not ready after 30 s" >&2
	exit 1
fi

"$bin/aether-loadtest" -ws "ws://127.0.0.1:$WS_PORT" -hub -clients "$CLIENTS" -duration "$DURATION" -metrics-url "http://127.0.0.1:$METRICS_PORT/metrics"

# A clean SIGTERM shutdown is part of the smoke: the server must flush and exit 0.
kill -TERM "$server_pid"
status=0
wait "$server_pid" || status=$?
server_pid=""
if [ "$status" -ne 0 ]; then
	echo "loadtest-smoke: the server exited with status $status after SIGTERM" >&2
	exit 1
fi
echo "loadtest-smoke: OK"
