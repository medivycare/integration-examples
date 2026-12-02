#!/usr/bin/env bash
# Re-copy the published v1 contract from a medivy-platform checkout.
#   MEDIVY_PLATFORM_DIR=~/Workspace/medivy-platform scripts/refresh-openapi.sh
set -euo pipefail
src="${MEDIVY_PLATFORM_DIR:?set MEDIVY_PLATFORM_DIR to a medivy-platform checkout}/docs/api/public-v1.openapi.json"
dst="$(cd "$(dirname "$0")/.." && pwd)/openapi/public-v1.openapi.json"
[ -f "$src" ] || { echo "not found: $src" >&2; exit 1; }
cp "$src" "$dst"
echo "copied $(basename "$src") → openapi/ ($(python3 -c "import json,sys;print(len(json.load(open(sys.argv[1]))['paths']))" "$dst") paths)"
