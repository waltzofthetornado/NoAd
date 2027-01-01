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
cp README.md CHANGELOG.md LICENSE THIRD_PARTY_NOTICES.md "$STAGE/" 2>/dev/null || true
cp -a docs "$STAGE/" 2>/dev/null || true
# Merge the repository-level third-party license texts (Go, Material Icons,
# 1Hosts, AdAway) with the module's own licenses directory.
mkdir -p "$STAGE/licenses"
cp -a "$ROOT/licenses/." "$STAGE/licenses/" 2>/dev/null || true

# Windows checkouts can contain CRLF even when the repository stores LF.
# Normalize text files before zipping so customize.sh and helpers always run
# with a POSIX shell; never ship CRLF in module scripts.
python3 - "$STAGE" <<'PY'
import pathlib
import sys

root = pathlib.Path(sys.argv[1])
suffixes = {".sh", ".prop", ".conf", ".txt", ".md", ".json", ".xml"}
names = {"hosts.base", "hosts.clean"}
for path in root.rglob("*"):
    if not path.is_file():
        continue
    if path.suffix.lower() not in suffixes and path.name not in names:
        continue
    data = path.read_bytes()
    normalized = data.replace(b"\r\n", b"\n").replace(b"\r", b"\n")
    if normalized != data:
        path.write_bytes(normalized)
PY

# Catch packaging regressions early: shell scripts and module.prop must be LF.
if grep -rIl --include='*.sh' --include='*.prop' $'\r' "$STAGE" 2>/dev/null; then
  echo "error: CRLF found in packaged module scripts" >&2
  exit 1
fi

# Permissions must be right inside the zip (Magisk preserves them).
find "$STAGE" -type d -exec chmod 0755 {} +
find "$STAGE" -type f -exec chmod 0644 {} +
chmod 0755 "$STAGE"/*.sh "$STAGE"/scripts/*.sh "$STAGE"/bin/*/noad
chmod 0644 "$STAGE"/app/NoAd.apk

# Sanity checks
[ -x "$STAGE/bin/arm64-v8a/noad" ]
[ -x "$STAGE/bin/armeabi-v7a/noad" ]
[ -x "$STAGE/bin/x86_64/noad" ]
[ -s "$STAGE/app/NoAd.apk" ]
grep -Eq '^[1-9][0-9]*$' "$STAGE/app/versionCode"
[ "$(sha256sum "$STAGE/app/NoAd.apk" | cut -d " " -f1)" = "$(cat "$STAGE/app/sha256")" ]
for script in "$STAGE"/*.sh "$STAGE"/scripts/*.sh; do sh -n "$script"; done
[ -s "$STAGE/config/hosts.base" ]
[ -s "$STAGE/config/default.conf" ]

mkdir -p "$ROOT/dist"
ZIP="$ROOT/dist/NoAd-v${VERSION_NAME}.zip"
rm -f "$ZIP"
( cd "$STAGE" && zip -q -r -9 "$ZIP" . )
echo "  module: $ZIP ($(wc -c < "$ZIP") bytes)"
unzip -tq "$ZIP" >/dev/null
sha256sum "$ZIP" | awk '{print $1"  "$2}'
