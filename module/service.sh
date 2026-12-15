#!/system/bin/sh
# NoAd late_start service: run the backend daemon under a small respawn loop.

MODDIR="${0%/*}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
export NOAD_DATA_DIR="$DATA"
export NOAD_MODULE_DIR="$MODDIR"
umask 077

[ -f /data/adb/noad.uninstall ] && exit 0

mkdir -p "$DATA/log" 2>/dev/null
sh "$MODDIR/scripts/init-data.sh" "$MODDIR" >> "$DATA/log/init.log" 2>&1

if [ -f "$MODDIR/scripts/install-apk.sh" ]; then
  # Fallback for installs made while Android was unavailable (for example from
  # recovery). It logs to $DATA/log/apk-install.log and is a no-op once current.
  sh "$MODDIR/scripts/install-apk.sh" "$MODDIR" &
fi

BIN="$DATA/bin/noad"
if [ ! -x "$BIN" ]; then
  echo "service: backend binary is missing" >> "$DATA/log/daemon.log"
  exit 1
fi

# Keep boot-to-boot logs readable and bounded.
if [ -f "$DATA/log/daemon.log" ]; then
  size="$(wc -c < "$DATA/log/daemon.log" 2>/dev/null | tr -d ' ')"
  case "$size" in ''|*[!0-9]*) size=0 ;; esac
  if [ "$size" -gt 2097152 ]; then
    mv -f "$DATA/log/daemon.log" "$DATA/log/daemon.log.old" 2>/dev/null
  fi
fi

while true; do
  [ -f /data/adb/noad.uninstall ] && break
  "$BIN" daemon --data-dir "$DATA" --module-dir "$MODDIR" >> "$DATA/log/daemon.log" 2>&1
  rc=$?
  if [ "$rc" -eq 76 ]; then
    # Another NoAd daemon is already serving. Do not run `firewall cleanup`
    # here: that would tear down the active daemon's redirects. This service
    # instance should simply end; the winning instance owns the respawn loop.
    echo "service: another NoAd daemon is already running; exiting this service loop" >> "$DATA/log/daemon.log"
    exit 0
  fi
  # If the daemon exits unexpectedly, never leave redirects aimed at dead
  # local ports. The next loop iteration starts a fresh daemon.
  "$BIN" firewall cleanup >> "$DATA/log/daemon.log" 2>&1
  [ -f /data/adb/noad.uninstall ] && break
  sleep 3
done
exit 0
