ARG VERSION=dev
ARG COMMIT=""
ARG SOURCE_REPOSITORY=Kirari04/p2pstream
ARG RELEASE_CHANNEL=development
ARG VITE_RELEASE_REPOSITORY=""
ARG VITE_RELEASE_REF=""

FROM oven/bun:1.4.5@sha256:3aa040e5445efa09d75bb428a64ba50db13e2b3ac9b6b0c7f145615f62b2ee18 AS bun

FROM bun AS frontend
WORKDIR /app/web/management
ARG VITE_RELEASE_REF
ARG VITE_RELEASE_REPOSITORY=""
ARG RELEASE_CHANNEL
ENV VITE_RELEASE_REPOSITORY=$VITE_RELEASE_REPOSITORY
ENV VITE_RELEASE_REF=$VITE_RELEASE_REF
ENV VITE_RELEASE_CHANNEL=$RELEASE_CHANNEL
COPY web/management/package.json web/management/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/management/ ./
RUN bun run build

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS backend
WORKDIR /src
ARG VERSION
ARG COMMIT
ARG SOURCE_REPOSITORY
ARG RELEASE_CHANNEL
COPY go.mod go.sum ./
COPY third_party/yamux ./third_party/yamux
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags "-s -w -X p2pstream/internal/buildinfo.Version=${VERSION} -X p2pstream/internal/buildinfo.Commit=${COMMIT} -X p2pstream/internal/buildinfo.Repository=${SOURCE_REPOSITORY} -X p2pstream/internal/buildinfo.Channel=${RELEASE_CHANNEL}" -o /out/p2pstream main.go

RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/p2pstream-server-updater ./cmd/server-updater

FROM scratch AS binary
COPY --from=backend /out/p2pstream /p2pstream

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS test-base
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        bash \
        ca-certificates \
        curl \
        git \
        make \
        sqlite3 \
        unzip \
    && rm -rf /var/lib/apt/lists/*
# Reuse the verified Bun image rather than executing a network installer.
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
RUN ln -s bun /usr/local/bin/bunx
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/yamux ./third_party/yamux
RUN go mod download
COPY web/management/package.json web/management/bun.lock ./web/management/
RUN cd web/management && bun install --frozen-lockfile
COPY . .

FROM test-base AS test
RUN make generate
RUN go test ./...
RUN cd third_party/yamux && go test ./...
RUN cd web/management && bun run typecheck
RUN make build

FROM test-base AS race-test
RUN make generate
RUN go test -race ./...
RUN cd third_party/yamux && go test ./... && go test -race -short ./...

FROM test-base AS smoke

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS smoke-upstream-build
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/yamux ./third_party/yamux
RUN go mod download
COPY internal/smoketest/upstream ./internal/smoketest/upstream
RUN CGO_ENABLED=0 go build -trimpath -o /out/smoke-upstream ./internal/smoketest/upstream

FROM scratch AS smoke-upstream
COPY --from=smoke-upstream-build /out/smoke-upstream /smoke-upstream
EXPOSE 9000
CMD ["/smoke-upstream"]

FROM test-base AS legal
RUN make legal-notices

FROM docker:29-cli@sha256:7033d6e9290fd5ef08d3844decb87257ec87670a62865d5be57f8fa10bbb3a08 AS docker-cli

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS runtime
WORKDIR /app
ARG VERSION
ARG COMMIT
ARG SOURCE_REPOSITORY
LABEL io.p2pstream.updater.schema="2"
LABEL org.opencontainers.image.licenses="AGPL-3.0-or-later" \
      org.opencontainers.image.source="https://github.com/${SOURCE_REPOSITORY}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.version="${VERSION}"
RUN apt-get update \
    && apt-get upgrade -y \
    && apt-get install -y --no-install-recommends ca-certificates libcap2-bin \
    && rm -rf /var/lib/apt/lists/*
COPY --from=backend /out/p2pstream /app/p2pstream
COPY --from=frontend /app/web/management/dist /app/web/management/dist
COPY --from=legal /src/dist/legal /app/legal

RUN groupadd --system p2pstream \
    && useradd --system --gid p2pstream --home-dir /nonexistent --no-create-home --shell /usr/sbin/nologin p2pstream \
    && mkdir -p /data \
    && chown -R p2pstream:p2pstream /data \
    && setcap 'cap_net_bind_service=+ep' /app/p2pstream

# Only the updater service runs as root. The web server cannot execute these tools.
COPY --from=backend --chmod=0700 /out/p2pstream-server-updater /app/p2pstream-server-updater
COPY --from=docker-cli --chmod=0700 /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker-cli --chmod=0700 /usr/local/libexec/docker/cli-plugins/docker-compose /usr/local/libexec/docker/cli-plugins/docker-compose

USER p2pstream:p2pstream

ENV ENV=production
ENV MANAGEMENT_UI_DIST_DIR=/app/web/management/dist
ENV MANAGEMENT_PORT=8081
ENV CONFIG_DIR=/data

VOLUME /data
EXPOSE 80 443 8081
CMD ["/app/p2pstream", "server"]
