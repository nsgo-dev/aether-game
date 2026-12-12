#!/usr/bin/env bash
# Builds the dedicated server image from the repository Dockerfile and checks what deploy/ relies on: the image is under the size budget (40 MB by default), runs as the distroless non-root user, declares the /data volume, answers /healthz once started, and exits 0 within the stop timeout when `docker stop` sends SIGTERM.
#
#   scripts/container-check.sh
#   IMAGE_BUDGET_MB=40 IMAGE=aether-server:ci scripts/container-check.sh
set -euo pipefail

IMAGE="${IMAGE:-aether-server:ci}"
BUDGET_MB="${IMAGE_BUDGET_MB:-40}"
NAME="aether-container-check-$$"

cd "$(dirname "$0")/.."

cleanup() { docker rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT INT TERM

docker build -t "$IMAGE" .

size=$(docker image inspect -f '{{.Size}}' "$IMAGE")
budget=$((BUDGET_MB * 1000 * 1000))
echo "container-check: image $IMAGE is $((size / 1000 / 1000)) MB (budget $BUDGET_MB MB)"
if [ "$size" -gt "$budget" ]; then
	echo "container-check: FAIL: the image is over the $BUDGET_MB MB budget" >&2
	exit 1
fi

user=$(docker image inspect -f '{{.Config.User}}' "$IMAGE")
case "$user" in
"" | root | 0 | 0:0)
	echo "container-check: FAIL: the image runs as root (User=\"$user\")" >&2
	exit 1
	;;
esac
if ! docker image inspect -f '{{json .Config.Volumes}}' "$IMAGE" | grep -q '"/data"'; then
	echo "container-check: FAIL: the image does not declare the /data volume" >&2
	exit 1
fi

# The metrics listener is bound inside the container's network namespace, so /healthz is probed from a published port.
# The secrets go through the environment, as in deploy/; a public listener needs each to be at least 32 bytes.
docker run -d --name "$NAME" -p 127.0.0.1:18081:8081 \
	-e AETHER_AUTH_SECRET=container-check-secret-0123456789abcdef \
	-e AETHER_ADMIN_TOKEN=container-check-token-0123456789abcdef "$IMAGE" \
	-allowed-origins http://localhost -behind-proxy \
	-metrics :8081 -shutdown-countdown 2s >/dev/null

healthy=""
for _ in $(seq 1 60); do
	if curl -fsS http://127.0.0.1:18081/healthz >/dev/null 2>&1; then
		healthy=1
		break
	fi
	if [ "$(docker inspect -f '{{.State.Running}}' "$NAME")" != true ]; then
		docker logs "$NAME" >&2 || true
		echo "container-check: FAIL: the server exited at startup" >&2
		exit 1
	fi
	sleep 0.5
done
if [ -z "$healthy" ]; then
	docker logs "$NAME" >&2 || true
	echo "container-check: FAIL: /healthz did not answer within 30 s" >&2
	exit 1
fi

docker stop -t 30 "$NAME" >/dev/null
code=$(docker inspect -f '{{.State.ExitCode}}' "$NAME")
if [ "$code" -ne 0 ]; then
	docker logs "$NAME" >&2 || true
	echo "container-check: FAIL: the server exited with status $code after SIGTERM" >&2
	exit 1
fi
echo "container-check: OK (user $user, /data volume, healthy, clean SIGTERM exit)"
