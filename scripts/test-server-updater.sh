#!/usr/bin/env bash
# Exercises real Compose recovery and self-replacement without publishing releases.
set -euo pipefail
tmp=$(mktemp -d)
prefix="ghcr.io/kirari04/p2pstream:handoff-$(basename "$tmp" | tr A-Z a-z)"
trap 'docker image rm "$prefix-tools" "$prefix-1" "$prefix-2" "$prefix-3" "$prefix-incompatible" >/dev/null 2>&1 || true; rm -rf "$tmp"' EXIT
cat >"$tmp/Dockerfile" <<'DOCKER'
ARG TOOLS_IMAGE
FROM ${TOOLS_IMAGE} AS docker-cli
FROM alpine:latest@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
LABEL io.p2pstream.updater.schema="2"
RUN mkdir /data && chown 1001:1001 /data
COPY --from=docker-cli --chmod=0700 /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker-cli --chmod=0700 /usr/local/libexec/docker/cli-plugins/docker-compose /usr/local/libexec/docker/cli-plugins/docker-compose
COPY p2pstream /app/p2pstream
ARG VER
LABEL org.opencontainers.image.version=${VER}
COPY --chmod=0700 updater /app/p2pstream-server-updater
USER 1001:1001
ENV CONFIG_DIR=/data ENV=production MANAGEMENT_PORT=8081 MANAGEMENT_BIND_ADDRESS=0.0.0.0 MANAGEMENT_PUBLIC_URL=https://localhost:8081 AGENT_UPDATES_ENABLED=true MANAGEMENT_UI_DISABLED=true
VOLUME /data
CMD ["/app/p2pstream","server"]
DOCKER
# Exercise the same Docker CLI and Compose binaries as the runtime image.
docker build --target docker-cli -t "$prefix-tools" .
CGO_ENABLED=0 go build -o "$tmp/updater" ./cmd/server-updater
for n in 1 2 3; do
  if [[ $n == 3 ]]; then printf '#!/bin/sh\nexit 1\n' >"$tmp/updater"; fi
  go build -ldflags "-linkmode external -extldflags '-static' -X p2pstream/internal/buildinfo.Version=v1.0.$n" -o "$tmp/p2pstream" .
  docker build --pull=false --build-arg TOOLS_IMAGE="$prefix-tools" --build-arg VER=v1.0.$n -t "$prefix-$n" "$tmp"
done
printf 'FROM %s\nLABEL io.p2pstream.updater.schema="3"\n' "$prefix-1" | docker build --pull=false -t "$prefix-incompatible" -f - "$tmp"
export P2PSTREAM_UPDATER_INCOMPATIBLE_IMAGE="$prefix-incompatible"
export P2PSTREAM_UPDATER_TEST_IMAGE="$prefix-1" P2PSTREAM_UPDATER_NEXT_IMAGE="$prefix-2" P2PSTREAM_UPDATER_BROKEN_IMAGE="$prefix-3"
python3 -I scripts/test-server-backup.py
go test -race -count=1 -v ./cmd/server-updater
