#!/system/bin/sh
# NoAd uninstaller. Stop the daemon, remove redirects, unmount systemless
# overlays and delete runtime data including the generated CA private key.

MODDIR="${0%/*}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
export NOAD_DATA_DIR="$DATA"
export NOAD_MODULE_DIR="$MODDIR"

# The service loop watches this marker outside the data directory. It is
# removed by customize.sh at the start of the next installation.
touch /data/adb/noad.uninstall 2>/dev/null

pid="$(cat "$DATA/run/daemon.pid" 2>/dev/null)"
if [ -n "$pid" ] && [ -r "/proc/$pid/cmdline" ]; then
  if tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null | grep -q 'noad'; then
    kill -TERM "$pid" 2>/dev/null
    i=0
    while [ "$i" -lt 20 ] && [ -d "/proc/$pid" ]; do
      sleep 1
      i=$((i + 1))
    done
  fi
fi

# Remove redirects using the backend that is still present.
if [ -x "$DATA/bin/noad" ]; then
  "$DATA/bin/noad" firewall cleanup >/dev/null 2>&1
fi

# Unmount hosts and CA stores if they point at NoAd's data.
MOUNTS="$DATA/scripts/mounts.sh"
[ -f "$MOUNTS" ] || MOUNTS="$MODDIR/scripts/mounts.sh"
[ -f "$MOUNTS" ] && sh "$MOUNTS" cleanup >/dev/null 2>&1

# Remove runtime data (rules, logs, CA private key, config).
rm -rf "$DATA" 2>/dev/null
exit 0
