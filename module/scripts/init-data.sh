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

mkdir -p "$DATA/bin" "$DATA/state" "$DATA/run" "$DATA/log" "$DATA/scripts" 2>/dev/null
chmod 0700 "$DATA" "$DATA/state" "$DATA/run" "$DATA/log" "$DATA/scripts" 2>/dev/null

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
copy_if_missing "$MODDIR/config/cleanup-skip.txt" "$DATA/cleanup-skip.txt"
# Never overwrite an aliased bind source. A reboot clears legacy mounts.
for source in "$DATA/hosts" "$DATA/hosts.clean"; do
  if [ -L "$source" ] || { [ -e "$source" ] && [ ! -f "$source" ]; }; then
    echo "init-data: unsafe hosts source: $source" >&2
    exit 1
  fi
done
# Read mountinfo once. A failed read must not be mistaken for a safe source.
if ! awk -v d="$DATA" '$5==d"/hosts" || $5==d"/hosts.clean" {bad=1} END {exit (!NR || bad)}' /proc/self/mountinfo; then
  echo "init-data: unsafe or unreadable hosts mount state; reboot required" >&2
  exit 1
fi
# hosts.clean is generated, not user configuration. Replace, never truncate.
if [ "$DATA/hosts" -ef "$DATA/hosts.clean" ]; then
  echo "init-data: refusing to modify aliased hosts files" >&2
  exit 1
fi
if ! cmp -s "$MODDIR/config/hosts.clean" "$DATA/hosts.clean"; then
  tmp="$(mktemp "$DATA/.clean.XXXXXX")" || exit 1
  if ! (printf '127.0.0.1 localhost\n::1 localhost\n' > "$tmp" &&
        chmod 0644 "$tmp" && mv -f "$tmp" "$DATA/hosts.clean"); then
    rm -f "$tmp"
    exit 1
  fi
  # Rebuild hosts after repairing hosts.clean, including same-version repairs.
  rm -f "$DATA/state/version"
fi

# v1.4.0: merge the bundled domestic non-ad function allowlist into the user's
# editable allowlist once. Existing user entries are preserved; the marker is
# only written after every entry was appended successfully.
CN_ALLOWLIST="$MODDIR/config/allowlist-cn.txt"
CN_ALLOWLIST_MARKER="$DATA/state/allowlist-cn.version"
CN_ALLOWLIST_HEADER="# --- 国内常用非广告域名（NoAd 内置，可编辑） ---"
if [ -f "$CN_ALLOWLIST" ] && [ ! -f "$CN_ALLOWLIST_MARKER" ] && [ -f "$DATA/allowlist.txt" ]; then
  CN_ALLOWLIST_FAILED=0
  if ! grep -qxF -- "$CN_ALLOWLIST_HEADER" "$DATA/allowlist.txt" 2>/dev/null; then
    printf '%s\n' "$CN_ALLOWLIST_HEADER" >> "$DATA/allowlist.txt" 2>/dev/null || CN_ALLOWLIST_FAILED=1
  fi
  while IFS= read -r cn_line || [ -n "$cn_line" ]; do
    case "$cn_line" in
      ''|'#'*) continue ;;
    esac
    if ! grep -qxF -- "$cn_line" "$DATA/allowlist.txt" 2>/dev/null; then
      printf '%s\n' "$cn_line" >> "$DATA/allowlist.txt" 2>/dev/null || CN_ALLOWLIST_FAILED=1
    fi
  done < "$CN_ALLOWLIST"
  if [ "$CN_ALLOWLIST_FAILED" = "0" ]; then
    printf '1\n' > "$CN_ALLOWLIST_MARKER" 2>/dev/null || true
  fi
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

# v1.0.19: certificate-based HTTPS decryption was removed. Remove old CA
# private keys, system/user trust entries, MITM state and the now-unused URL
# rule / bypass files once. Users who never had those files get a no-op.
LEGACY_CA_MARKER="$DATA/state/legacy-ca-cleanup-done"
if [ ! -f "$LEGACY_CA_MARKER" ]; then
  sh "$MODDIR/scripts/mounts.sh" legacy-ca-cleanup >/dev/null 2>&1 || true
  rm -rf "$DATA/certs" "$DATA/ca-store" "$DATA"/ca-store.* 2>/dev/null || true
  rm -f "$DATA/state/mitm-auto-bypass.json" "$DATA/state/https-bypass-compat-v1" 2>/dev/null || true
  rm -f "$DATA/url-rules.txt" "$DATA/https-bypass.txt" 2>/dev/null || true
  : > "$LEGACY_CA_MARKER"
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
# Version marker is only advanced after a successful hosts build, so a failed
# first boot retries initialization instead of silently pinning stale rules.
if [ "$BUILD_RC" = "0" ] && [ -f "$DATA/hosts" ] && [ -n "$MODVER" ]; then
  printf '%s\n' "$MODVER" > "$DATA/state/version"
fi

# --- permissions ------------------------------------------------------------
chown 0:0 "$DATA/hosts" "$DATA/hosts.clean" "$DATA/hosts.base" 2>/dev/null
chmod 0644 "$DATA/hosts" "$DATA/hosts.clean" "$DATA/hosts.base" 2>/dev/null
for f in config.conf sources.txt sources-allow.txt subscriptions.json app-exclude.json custom-hosts.txt allowlist.txt allowlist.generated.txt cleanup-skip.txt; do
  chmod 0600 "$DATA/$f" 2>/dev/null
done

# Context for the bind-mounted system hosts file.
if command -v chcon >/dev/null 2>&1; then
  chcon u:object_r:system_file:s0 "$DATA/hosts" "$DATA/hosts.clean" 2>/dev/null
elif [ -x /system/bin/toybox ]; then
  /system/bin/toybox chcon u:object_r:system_file:s0 "$DATA/hosts" "$DATA/hosts.clean" 2>/dev/null
fi

exit 0
