#!/usr/bin/env bash
# Snapshot the pinned upstream inventory into parity/upstream (TC-00-001/002).
# Usage: scripts/parity/snapshot-upstream.sh [/path/to/traccar-checkout]
# Requires: git, python3 + PyYAML, the planning package tools/inventory.py.
set -euo pipefail
APP="$(cd "$(dirname "$0")/../.." && pwd)"
SRC="${1:-$HOME/.cache/trackcore-upstream/traccar}"
TOOL="${INVENTORY_TOOL:-$APP/../../trackcore/tools/inventory.py}"
OUT="$APP/parity/upstream"
mkdir -p "$OUT"
expected_tag="v6.17.0"
tag="$(git -C "$SRC" describe --tags --exact-match 2>/dev/null || true)"
if [ "$tag" != "$expected_tag" ]; then
  echo "upstream checkout at $SRC is '$tag', expected $expected_tag" >&2
  exit 1
fi
python3 "$TOOL" "$SRC" "$OUT"
{
  echo "class,port"
  grep -oE 'put\(([A-Za-z0-9]+)Protocol.class, *([0-9]+)\)' "$SRC/src/main/java/org/traccar/config/ProtocolConfig.java" \
    | sed -E 's/put\(([A-Za-z0-9]+)Protocol.class, *([0-9]+)\)/\1,\2/'
} > "$OUT/ports.csv"
web="$(git -C "$SRC" ls-tree HEAD traccar-web | awk '{print $3}')"
{
  echo "upstream: https://github.com/traccar/traccar"
  echo "tag: $tag"
  echo "commit: $(git -C "$SRC" rev-parse HEAD)"
  echo "web_submodule: $web"
  echo "openapi_sha256: $(sha256sum "$SRC/openapi.yaml" | awk '{print $1}')"
  echo "inventory_tool: trackcore/tools/inventory.py"
  echo "generated_utc: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
} > "$OUT/PIN.txt"
wc -l "$OUT"/*.csv
cat "$OUT/PIN.txt"
