#!/usr/bin/env bash
# Rebuild module/config/hosts.base offline from the snapshots in assets/.
# The snapshots are merged, validated and deduplicated by the same Go parser
# that runs on the device. This does not touch the network.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

if [ ! -f assets/1hosts-lite.txt ] || [ ! -f assets/adaway-hosts.txt ]; then
  echo "error: missing assets/1hosts-lite.txt or assets/adaway-hosts.txt" >&2
  exit 1
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/build"
( cd backend && CGO_ENABLED=0 go build -buildvcs=false -o "$TMP/build/noad-host" . )
{
  echo "# Combined raw sources for NoAd base list"
  echo "# 1Hosts (Lite) — MPL-2.0 — https://github.com/badmojr/1Hosts"
  echo "# AdAway default blocklist — CC BY 3.0 — https://adaway.org/hosts.txt"
  cat assets/1hosts-lite.txt
  echo
  cat assets/adaway-hosts.txt
} > "$TMP/hosts.base"
: > "$TMP/allowlist.txt"
: > "$TMP/custom-hosts.txt"
: > "$TMP/config.conf"
NOAD_DATA_DIR="$TMP" "$TMP/build/noad-host" hosts build --offline > "$TMP/build.json"
{
  echo "# NoAd base hosts list — deduplicated snapshot built from:"
  echo "#   1Hosts (Lite) — Mozilla Public License 2.0 — https://github.com/badmojr/1Hosts"
  echo "#   AdAway default blocklist — CC Attribution 3.0 — https://adaway.org/hosts.txt"
  echo "# See licenses/ for the full license texts. Runtime updates re-fetch the sources in sources.txt."
  tail -n +2 "$TMP/hosts"
} > module/config/hosts.base
echo "  rebuilt module/config/hosts.base"
python3 - "$TMP/build.json" <<'PY'
import json,sys
r=json.load(open(sys.argv[1]))
print(f"  domains: {r['domains']} (base {r['base_domains']})")
PY
