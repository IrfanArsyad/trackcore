#!/usr/bin/env bash
# Jalankan (deploy) image trackcore:studiolab hasil scripts/build.sh.
# Image yang sedang jalan disimpan dulu sebagai trackcore:studiolab-prev.
# Tracker GPS terputus beberapa detik lalu menyambung ulang sendiri.
#
# Pakai:  scripts/run.sh            (deploy image terbaru)
#         scripts/run.sh rollback   (kembali ke image sebelumnya)
set -euo pipefail
cd "$(dirname "$0")/.."

SERVICE=trackcore
IMAGE=trackcore:studiolab
PREV=trackcore:studiolab-prev

if [[ "${1:-}" == "rollback" ]]; then
  echo ">> rollback ke $PREV"
  docker tag "$PREV" "$IMAGE"
else
  running=$(docker compose ps -q "$SERVICE" 2>/dev/null || true)
  if [[ -n "$running" ]]; then
    old=$(docker inspect -f '{{.Image}}' "$running")
    new=$(docker image inspect -f '{{.Id}}' "$IMAGE")
    if [[ "$old" == "$new" ]]; then
      echo "Image yang jalan sudah yang terbaru. Ada update? Jalankan scripts/build.sh dulu."
      exit 0
    fi
    echo ">> simpan image yang jalan sebagai $PREV"
    docker tag "$old" "$PREV"
  fi
fi

echo ">> restart $SERVICE"
docker compose up -d "$SERVICE"

echo ">> tunggu server siap"
for _ in $(seq 1 30); do
  if curl -fsS -o /dev/null http://127.0.0.1:8082/healthz; then
    echo
    docker compose ps "$SERVICE"
    ver=$(docker inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' "$(docker compose ps -q "$SERVICE")")
    echo
    echo "OK: TrackCore $ver berjalan. Buka situsnya lalu tekan Ctrl+Shift+R."
    echo "Kalau bermasalah: scripts/run.sh rollback"
    exit 0
  fi
  sleep 2
done

echo "Server belum siap setelah 60 detik. Log terakhir:" >&2
docker compose logs --tail=40 "$SERVICE" >&2
echo "Kembalikan versi lama dengan: scripts/run.sh rollback" >&2
exit 1
