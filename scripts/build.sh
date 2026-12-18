#!/usr/bin/env bash
# Build TrackCore untuk server studiolab.
#   1. trackcore:local      <- Dockerfile (web Vue + server Go)
#   2. trackcore:studiolab  <- Dockerfile.studiolab (tambah klien PostgreSQL 18)
# Container yang sedang jalan TIDAK disentuh; aktifkan dengan scripts/run.sh.
#
# Pakai:  scripts/build.sh          (build kode yang ada sekarang)
#         scripts/build.sh --pull   (git pull dulu, lalu build)
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ "${1:-}" == "--pull" ]]; then
  echo ">> git pull"
  git pull --ff-only
fi

VERSION=$(git describe --tags --always --dirty)
COMMIT=$(git rev-parse --short HEAD)
BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)

echo ">> [1/2] build trackcore:local  (versi $VERSION)"
docker build -t trackcore:local \
  --build-arg VERSION="$VERSION" \
  --build-arg COMMIT="$COMMIT" \
  --build-arg BUILD_DATE="$BUILD_DATE" .

echo ">> [2/2] build trackcore:studiolab"
docker compose build trackcore

echo
echo "Build selesai: $VERSION"
echo "Aktifkan dengan: scripts/run.sh"
