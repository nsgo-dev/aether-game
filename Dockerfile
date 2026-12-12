# Minimal multi-stage image for the Aether dedicated server (cmd/server).
# Build: docker build -t aether-server .
# Run with TLS terminated by the server (certificate and key mounted read-only):
#   docker run --stop-timeout 40 -p 8443:8443 -p 8444:8444/udp -p 8445:8445 -e AETHER_AUTH_SECRET -v aether-data:/data -v /etc/aether/tls:/tls:ro aether-server -tls-cert /tls/fullchain.pem -tls-key /tls/privkey.pem -allowed-origins https://play.example.com
# Run behind a TLS-terminating reverse proxy (see deploy/): add -behind-proxy -trusted-proxies <proxy CIDR> instead of the -tls-* flags.
# The server refuses to start with plaintext public listeners, an empty -allowed-origins on an authenticated public WebSocket, or a public admin listener without -admin-token.

FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# The server only needs the embedded data tables and the server-side packages; the client and its art assets stay out of the build context.
COPY data/ data/
COPY pkg/ pkg/
COPY cmd/ cmd/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/aether-server ./cmd/server && mkdir -p /out/data/backups

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/aether-server /aether-server
# Owned by the distroless nonroot user so a fresh named volume mounted here is writable.
COPY --from=build --chown=65532:65532 /out/data /data
# Saves (SQLite in WAL mode, /data/aether.db) and online backups (/data/backups, see docs/backup.md) live on the /data volume; mount it to keep characters across container restarts.
VOLUME ["/data"]
# WebSocket, UDP, account API. The metrics/admin listener stays on loopback unless -metrics and -admin-token are passed.
EXPOSE 8443 8444/udp 8445
# JSON logs for the container log driver; a backup every 6 hours, the newest 28 kept (a week).
ENTRYPOINT ["/aether-server", "-save-dir=/data", "-ws=:8443", "-udp=:8444", "-auth-addr=:8445", "-backup-dir=/data/backups", "-backup-interval=6h", "-backup-keep=28", "-log-json"]
