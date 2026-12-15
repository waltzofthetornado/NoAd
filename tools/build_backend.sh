#!/usr/bin/env bash
# Cross-compile the NoAd backend (pure Go, no cgo) for every shipped ABI.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT/backend"

if ! command -v go >/dev/null 2>&1; then
  echo "error: Go toolchain not found" >&2
  exit 1
fi

rm -rf "$ROOT/module/bin"
for pair in arm64-v8a:arm64 armeabi-v7a:arm x86_64:amd64; do
  abi="${pair%%:*}"
  arch="${pair##*:}"
  echo "  go build linux/$arch -> module/bin/$abi/noad"
  mkdir -p "$ROOT/module/bin/$abi"
  GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build \
    -buildvcs=false -trimpath -ldflags '-s -w -buildid=' \
    -o "$ROOT/module/bin/$abi/noad" .
  chmod 0755 "$ROOT/module/bin/$abi/noad"
done
