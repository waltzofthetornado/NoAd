#!/usr/bin/env bash
# One-command build. On this project's ARM64 dev container the apk build needs
# wrappers for Android's x86_64 aapt2/zipalign (see README development notes),
# supplied through the environment variables documented in build_apk.sh.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

if [ "${SKIP_ASSETS:-0}" != "1" ]; then
  python3 tools/make_assets.py
fi
tools/build_backend.sh
tools/build_apk.sh
tools/package_module.sh
