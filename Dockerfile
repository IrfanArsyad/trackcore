# syntax=docker/dockerfile:1.7
#
# TrackCore container image (TC-30-002): one static Go binary with the Vue
# UI embedded (internal/webassets/dist), plus postgresql-client for the
# admin backup/restore controls (pg_dump, pg_restore, psql).
#
#   docker build -t trackcore:dev --build-arg VERSION=$(git describe --tags --always) .
#
# Base images are pinned to a release line (Node 26, Go 1.27.4 = go.mod,
# Debian 13 "trixie" which ships PostgreSQL 17 client tools). For fully
# reproducible production builds override them with digests, e.g.
#   --build-arg RUNTIME_IMAGE=debian:trixie-slim@sha256:<digest>

ARG NODE_IMAGE=node:26-slim
ARG GO_IMAGE=golang:1.27.4
ARG RUNTIME_IMAGE=debian:trixie-slim

# ---------------------------------------------------------------- web UI
FROM ${NODE_IMAGE} AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY web/ ./
# vite.config.ts writes the build to ../internal/webassets/dist
RUN mkdir -p /src/internal/webassets && npm run build \
 && test -f /src/internal/webassets/dist/index.html

# ---------------------------------------------------------------- Go binary
FROM ${GO_IMAGE} AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-buildvcs=false
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
# replace the placeholder with the real UI build before compiling
RUN rm -rf internal/webassets/dist
COPY --from=web /src/internal/webassets/dist internal/webassets/dist
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${BUILD_DATE}" \
      -o /out/trackcore ./cmd/trackcore \
 && mkdir -p /out/data

# ---------------------------------------------------------------- runtime
FROM ${RUNTIME_IMAGE}
ARG VERSION=dev
LABEL org.opencontainers.image.title="TrackCore" \
      org.opencontainers.image.description="Self-hosted GPS tracking server (Traccar 6.17.0 replacement)" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.licenses="Apache-2.0"
# postgresql-client 17 matches the postgis/postgis:17 server (pg_dump must
# not be older than the server); curl is used by the HEALTHCHECK only.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata curl postgresql-client-17 \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd --system --gid 10001 trackcore \
 && useradd --system --uid 10001 --gid trackcore --home-dir /var/lib/trackcore --shell /usr/sbin/nologin trackcore \
 && mkdir -p /var/lib/trackcore/media /var/lib/trackcore/backups /etc/trackcore \
 && chown -R trackcore:trackcore /var/lib/trackcore
COPY --from=build /out/trackcore /usr/local/bin/trackcore
COPY config/config.example.yaml /etc/trackcore/config.example.yaml
ENV TRACKCORE_DATA_DIR=/var/lib/trackcore
USER 10001:10001
WORKDIR /var/lib/trackcore
VOLUME ["/var/lib/trackcore"]
# web/API; device ports are published per enabled protocol in compose.yaml
EXPOSE 8082
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8082/healthz || exit 1
STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/trackcore"]
CMD ["serve", "-config", "/etc/trackcore/config.yaml"]
