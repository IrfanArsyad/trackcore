#!/usr/bin/env bash
# Samples server metrics into CSV while a load tier runs.
#   METRICS_URL=http://host:8082/metrics [PID=<trackcore pid>] [INTERVAL=10] tests/load/collect.sh out.csv
# Columns: utc,cpu_pct,rss_kb,goroutines,open_fds,gateway_connections,gateway_errors_total,
#          ingest_count,ingest_sum_seconds,positions_total
set -euo pipefail

out="${1:?usage: $0 <out.csv>}"
METRICS_URL="${METRICS_URL:?set METRICS_URL}"
INTERVAL="${INTERVAL:-10}"
PID="${PID:-}"

metric_sum() {
  # sums all samples of a metric family (ignores comments)
  awk -v name="$1" '$1 !~ /^#/ { split($1, a, "{"); if (a[1] == name) s += $NF } END { printf "%.0f", s + 0 }' "$2"
}

metric_float() {
  awk -v name="$1" '$1 !~ /^#/ { split($1, a, "{"); if (a[1] == name) s += $NF } END { printf "%.6f", s + 0 }' "$2"
}

echo "utc,cpu_pct,rss_kb,goroutines,open_fds,gateway_connections,gateway_errors_total,ingest_count,ingest_sum_seconds,positions_total" > "$out"
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT

while true; do
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  cpu="" rss="" fds=""
  if [[ -n "$PID" ]] && kill -0 "$PID" 2>/dev/null; then
    if command -v pidstat >/dev/null 2>&1; then
      cpu="$(pidstat -u -p "$PID" 1 1 | awk '/Average/ { print $(NF-2) }')"
    else
      cpu="$(ps -o %cpu= -p "$PID" | tr -d ' ')"
    fi
    rss="$(ps -o rss= -p "$PID" | tr -d ' ')"
    fds="$(ls "/proc/$PID/fd" 2>/dev/null | wc -l | tr -d ' ')"
  fi
  if curl -fsS --max-time 5 "$METRICS_URL" -o "$tmp"; then
    gor="$(metric_sum go_goroutines "$tmp")"
    conns="$(metric_sum trackcore_gateway_connections "$tmp")"
    errs="$(metric_sum trackcore_gateway_errors_total "$tmp")"
    icount="$(metric_sum trackcore_ingest_duration_seconds_count "$tmp")"
    isum="$(metric_float trackcore_ingest_duration_seconds_sum "$tmp")"
    pos="$(metric_sum trackcore_positions_total "$tmp")"
    echo "$now,$cpu,$rss,$gor,$fds,$conns,$errs,$icount,$isum,$pos" >> "$out"
  else
    echo "$now,$cpu,$rss,,$fds,,,,," >> "$out"
  fi
  sleep "$INTERVAL"
done
