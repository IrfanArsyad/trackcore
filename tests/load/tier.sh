#!/usr/bin/env bash
# Runs one load tier with the TrackCore simulator and stores JSON reports.
#   TARGET=host [RESULTS=dir] [SIMULATE=/path/to/simulate] tests/load/tier.sh <100|1k|5k|10k|burst|soak> [extra simulator flags]
set -euo pipefail
cd "$(dirname "$0")/../.."

tier="${1:-}"
if [[ -z "$tier" ]]; then
  echo "usage: $0 <100|1k|5k|10k|burst|soak> [extra flags]" >&2
  exit 2
fi
shift

TARGET="${TARGET:-127.0.0.1}"
RESULTS="${RESULTS:-tests/load/results}"
GT06_PORT="${GT06_PORT:-5023}"
TELTONIKA_PORT="${TELTONIKA_PORT:-5027}"
OSMAND_PORT="${OSMAND_PORT:-5055}"

case "$tier" in
  100)   devices=100;   ramp=20;  duration=15m; storm=10m ;;
  1k)    devices=1000;  ramp=50;  duration=30m; storm=20m ;;
  5k)    devices=5000;  ramp=100; duration=60m; storm=40m ;;
  10k)   devices=10000; ramp=200; duration=60m; storm=40m ;;
  burst) devices=1000;  ramp=0;   duration=10m; storm=5m ;;
  soak)  devices="${SOAK_DEVICES:-1000}"; ramp=50; duration="${SOAK_DURATION:-72h}"; storm=0 ;;
  *) echo "unknown tier: $tier" >&2; exit 2 ;;
esac

protocols="gt06:${GT06_PORT}=4,teltonika:${TELTONIKA_PORT}=3,teltonika:${TELTONIKA_PORT}/udp=1,osmand:${OSMAND_PORT}=2"

mkdir -p "$RESULTS"
ts="$(date -u +%Y%m%dT%H%M%SZ)"
out="$RESULTS/${tier}-${ts}.jsonl"

if [[ -n "${SIMULATE:-}" ]]; then
  cmd=("$SIMULATE")
else
  cmd=(go run ./internal/modules/simulator/cmd/simulate)
fi

ulimit -n 65535 2>/dev/null || echo "warning: could not raise open file limit (ulimit -n $(ulimit -n))" >&2

echo "tier=$tier devices=$devices target=$TARGET -> $out" >&2
"${cmd[@]}" \
  -target "$TARGET" -protocols "$protocols" \
  -devices "$devices" -interval 30s -ramp "$ramp" -duration "$duration" \
  -reconnect-storm "$storm" -malformed 0.001 -fragment \
  -offline-buffer 1000 -batch 10 -report 30s -json "$@" | tee "$out"
