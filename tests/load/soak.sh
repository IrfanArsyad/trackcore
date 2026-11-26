#!/usr/bin/env bash
# 72 h soak (docs/06): 1k mixed devices at 30 s plus server-side sampling.
#   TARGET=host METRICS_URL=http://host:8082/metrics [PID=<server pid>] tests/load/soak.sh
set -euo pipefail
cd "$(dirname "$0")/../.."

RESULTS="${RESULTS:-tests/load/results}"
mkdir -p "$RESULTS"
ts="$(date -u +%Y%m%dT%H%M%SZ)"

collector=""
if [[ -n "${METRICS_URL:-}" ]]; then
  INTERVAL="${COLLECT_INTERVAL:-60}" tests/load/collect.sh "$RESULTS/soak-${ts}-server.csv" &
  collector=$!
  trap '[[ -n "$collector" ]] && kill "$collector" 2>/dev/null || true' EXIT
fi

SOAK_DURATION="${SOAK_DURATION:-72h}" SOAK_DEVICES="${SOAK_DEVICES:-1000}" RESULTS="$RESULTS" \
  tests/load/tier.sh soak "$@"
