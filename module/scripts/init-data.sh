#!/system/bin/sh
# NoAd runtime data initializer.
# Called from customize.sh, post-fs-data.sh and service.sh. It is idempotent and
# preserves user configuration while refreshing bundled defaults when needed.

MODDIR="${1:-${MODDIR:-/data/adb/modules/noad}}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export NOAD_DATA_DIR="$DATA"
export NOAD_MODULE_DIR="$MODDIR"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
umask 077

mkdir -p "$DATA/bin" "$DATA/state" "$DATA/run" "$DATA/log" "$DATA/certs" "$DATA/scripts" 2>/dev/null
chmod 0700 "$DATA" "$DATA/state" "$DATA/run" "$DATA/log" "$DATA/certs" "$DATA/scripts" 2>/dev/null

# --- architecture / backend binary -----------------------------------------
# KernelSU installs module files as 0644; never gate on -x before chmod.
. "$MODDIR/scripts/abi.sh"

SRC=""
if noad_select_abi "$MODDIR"; then
  ABI="$NOAD_ABI"
  SRC="$MODDIR/bin/$ABI/noad"
  chmod 0755 "$SRC" 2>/dev/null
else
  ABI="${NOAD_DETECTED_ABI:-unknown}"
fi

if [ -z "$SRC" ] || [ ! -s "$SRC" ]; then
  echo "init-data: unsupported ABI '$ABI' (missing $MODDIR/bin/$ABI/noad)" >&2
  # If an older backend is already present, keep it so the system keeps working.
  [ -x "$DATA/bin/noad" ] || exit 1
else
  if [ ! -x "$DATA/bin/noad" ] || ! cmp -s "$SRC" "$DATA/bin/noad" 2>/dev/null; then
    cp -f "$SRC" "$DATA/bin/noad.tmp" 2>/dev/null && chmod 0755 "$DATA/bin/noad.tmp" && mv -f "$DATA/bin/noad.tmp" "$DATA/bin/noad"
  fi
  chmod 0755 "$DATA/bin/noad" 2>/dev/null
fi

# Runtime helper scripts.
for f in mounts.sh init-data.sh noad-ctl.sh abi.sh; do
  if [ -f "$MODDIR/scripts/$f" ]; then
    cp -f "$MODDIR/scripts/$f" "$DATA/scripts/$f" 2>/dev/null
    chmod 0700 "$DATA/scripts/$f" 2>/dev/null
  fi
done

# --- default rule / config files -------------------------------------------
copy_if_missing() {
  src="$1"; dst="$2"
  if [ ! -f "$dst" ] && [ -f "$src" ]; then
    cp -f "$src" "$dst" 2>/dev/null
  fi
}

copy_if_missing "$MODDIR/config/default.conf" "$DATA/config.conf"
copy_if_missing "$MODDIR/config/sources.txt" "$DATA/sources.txt"
copy_if_missing "$MODDIR/config/custom-hosts.txt" "$DATA/custom-hosts.txt"
copy_if_missing "$MODDIR/config/allowlist.txt" "$DATA/allowlist.txt"
copy_if_missing "$MODDIR/config/url-rules.txt" "$DATA/url-rules.txt"
copy_if_missing "$MODDIR/config/https-bypass.txt" "$DATA/https-bypass.txt"
copy_if_missing "$MODDIR/config/cleanup-skip.txt" "$DATA/cleanup-skip.txt"
copy_if_missing "$MODDIR/config/hosts.clean" "$DATA/hosts.clean"

# One-time upgrade for existing installs: ensure the certificate-pinned Bilibili
# / PiliPlus clients can bypass MITM. The marker preserves any later user edits.
BYPASS_COMPAT_MARKER="$DATA/state/https-bypass-compat-v1"
if [ -f "$DATA/https-bypass.txt" ] && [ ! -f "$BYPASS_COMPAT_MARKER" ]; then
  if ! grep -qxF '# 哔哩哔哩客户端（含 PiliPlus）兼容项' "$DATA/https-bypass.txt" 2>/dev/null; then
    printf '\n# 哔哩哔哩客户端（含 PiliPlus）兼容项\n' >> "$DATA/https-bypass.txt"
  fi
  for h in bilibili.com bilibili.tv bilibili.cn biliapi.com biliapi.net bilivideo.com bilivideo.cn hdslb.com; do
    grep -qxF "$h" "$DATA/https-bypass.txt" 2>/dev/null || printf '%s\n' "$h" >> "$DATA/https-bypass.txt"
  done
  : > "$BYPASS_COMPAT_MARKER"
fi

MODVER="$(sed -n 's/^version=//p' "$MODDIR/module.prop" 2>/dev/null | head -n 1)"
OLDVER="$(cat "$DATA/state/version" 2>/dev/null)"
UPGRADED=0
[ "$MODVER" != "$OLDVER" ] && UPGRADED=1

if [ "$UPGRADED" = "1" ] || [ ! -f "$DATA/hosts.base" ]; then
  if [ -f "$MODDIR/config/hosts.base" ]; then
    cp -f "$MODDIR/config/hosts.base" "$DATA/hosts.base" 2>/dev/null
  fi
fi

# Fill in minimal current-generation rule files on upgrade, but never overwrite
# the user's existing edits.
if [ ! -f "$DATA/url-rules.txt" ]; then
  copy_if_missing "$MODDIR/config/url-rules.txt" "$DATA/url-rules.txt"
fi

# --- CA certificate (generated once per installation) -----------------------
if [ ! -f "$DATA/certs/ca.crt" ] || [ ! -f "$DATA/certs/ca.key" ] \
  || [ ! -f "$DATA/certs/ca.hash" ] \
  || [ ! -f "$DATA/certs/ca-intermediate.crt" ] \
  || [ ! -f "$DATA/certs/ca-intermediate.key" ] \
  || [ ! -f "$DATA/certs/ca-intermediate.hash" ]; then
  if [ -x "$DATA/bin/noad" ]; then
    "$DATA/bin/noad" ca init > "$DATA/log/ca-init.log" 2>&1 || true
  fi
fi

# --- hosts blocklist --------------------------------------------------------
BUILD_RC=0
if [ -x "$DATA/bin/noad" ]; then
  if [ "$UPGRADED" = "1" ] || [ ! -f "$DATA/hosts" ] || [ ! -f "$DATA/state/hosts.json" ]; then
    "$DATA/bin/noad" hosts build --offline > "$DATA/log/hosts-build.log" 2>&1 || BUILD_RC=1
  fi
else
  BUILD_RC=1
fi

# Last-resort fallback so the system still has a hosts file if the backend
# could not run. The version marker is deliberately not written, so the build
# is retried on the next boot.
if [ ! -f "$DATA/hosts" ] && [ -f "$MODDIR/config/hosts.base" ]; then
  cp -f "$MODDIR/config/hosts.base" "$DATA/hosts" 2>/dev/null
fi
if [ ! -f "$DATA/hosts.clean" ]; then
  printf '127.0.0.1 localhost\n::1 localhost\n' > "$DATA/hosts.clean"
fi

# Version marker is only advanced after a successful hosts build, so a failed
# first boot retries initialization instead of silently pinning stale rules.
if [ "$BUILD_RC" = "0" ] && [ -f "$DATA/hosts" ] && [ -n "$MODVER" ]; then
  printf '%s\n' "$MODVER" > "$DATA/state/version"
fi

# --- permissions ------------------------------------------------------------
chown 0:0 "$DATA/hosts" "$DATA/hosts.clean" "$DATA/hosts.base" 2>/dev/null
chmod 0644 "$DATA/hosts" "$DATA/hosts.clean" "$DATA/hosts.base" 2>/dev/null
for f in config.conf sources.txt sources-allow.txt subscriptions.json app-exclude.json custom-hosts.txt allowlist.txt allowlist.generated.txt url-rules.txt https-bypass.txt cleanup-skip.txt; do
  chmod 0600 "$DATA/$f" 2>/dev/null
done
[ -f "$DATA/certs/ca.key" ] && chmod 0600 "$DATA/certs/ca.key" 2>/dev/null
[ -f "$DATA/certs/ca.crt" ] && chmod 0644 "$DATA/certs/ca.crt" 2>/dev/null
[ -f "$DATA/certs/ca.hash" ] && chmod 0600 "$DATA/certs/ca.hash" 2>/dev/null
[ -f "$DATA/certs/ca-intermediate.key" ] && chmod 0600 "$DATA/certs/ca-intermediate.key" 2>/dev/null
[ -f "$DATA/certs/ca-intermediate.crt" ] && chmod 0644 "$DATA/certs/ca-intermediate.crt" 2>/dev/null
[ -f "$DATA/certs/ca-intermediate.hash" ] && chmod 0600 "$DATA/certs/ca-intermediate.hash" 2>/dev/null

# Context for the bind-mounted system hosts file.
if command -v chcon >/dev/null 2>&1; then
  chcon u:object_r:system_file:s0 "$DATA/hosts" "$DATA/hosts.clean" 2>/dev/null
elif [ -x /system/bin/toybox ]; then
  /system/bin/toybox chcon u:object_r:system_file:s0 "$DATA/hosts" "$DATA/hosts.clean" 2>/dev/null
fi

exit 0
