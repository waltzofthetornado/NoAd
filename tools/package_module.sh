#!/usr/bin/env bash
# Stages and zips the Magisk module. Run build_backend.sh and build_apk.sh first.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

VERSION_NAME="$(sed -n 's/^version=//p' module/module.prop | head -1)"
STAGE="$ROOT/build/module/NoAd"
rm -rf "$STAGE"
mkdir -p "$STAGE"
cp -a module/. "$STAGE/"

# Never ship unused ABI directories or development leftovers.
rm -rf "$STAGE/bin/x86" 2>/dev/null || true
find "$STAGE" -name '.DS_Store' -delete 2>/dev/null || true

# Documentation and licenses live at the module zip root for reference.
cp README.md LICENSE THIRD_PARTY_NOTICES.md "$STAGE/" 2>/dev/null || true
cp -a docs "$STAGE/" 2>/dev/null || true
# Merge the repository-level third-party license texts (Go, Material Icons,
# 1Hosts, AdAway) with the module's own licenses directory.
mkdir -p "$STAGE/licenses"
cp -a "$ROOT/licenses/." "$STAGE/licenses/" 2>/dev/null || true

# Permissions must be right inside the zip (Magisk preserves them).
find "$STAGE" -type d -exec chmod 0755 {} +
find "$STAGE" -type f -exec chmod 0644 {} +
chmod 0755 "$STAGE"/*.sh "$STAGE"/scripts/*.sh "$STAGE"/bin/*/noad
chmod 0644 "$STAGE"/system/priv-app/NoAd/NoAd.apk

# Sanity checks
[ -x "$STAGE/bin/arm64-v8a/noad" ]
[ -x "$STAGE/bin/armeabi-v7a/noad" ]
[ -x "$STAGE/bin/x86_64/noad" ]
[ -s "$STAGE/system/priv-app/NoAd/NoAd.apk" ]
[ -s "$STAGE/config/hosts.base" ]
[ -s "$STAGE/config/default.conf" ]

mkdir -p "$ROOT/dist"
ZIP="$ROOT/dist/NoAd-v${VERSION_NAME}.zip"
rm -f "$ZIP"
( cd "$STAGE" && zip -q -r -9 "$ZIP" . )
echo "  module: $ZIP ($(wc -c < "$ZIP") bytes)"
unzip -tq "$ZIP" >/dev/null
sha256sum "$ZIP" | awk '{print $1"  "$2}'
