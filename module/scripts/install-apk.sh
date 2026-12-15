#!/system/bin/sh
# Install or update the NoAd settings app immediately after a module flash.
# PackageManager still enforces the signing-key match; this helper skips the
# install when the installed versionCode is already at least the module's.

MODDIR="${1:-${MODDIR:-/data/adb/modules/noad}}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
PACKAGE="com.noad.app"
APK="$MODDIR/system/priv-app/NoAd/NoAd.apk"
PROP="$MODDIR/module.prop"
LOG="$DATA/log/apk-install.log"

mkdir -p "$DATA/log" 2>/dev/null
umask 077

log() {
  echo "apk-install: $*" >> "$LOG" 2>&1
}

[ -f /data/adb/noad.uninstall ] && exit 0

if [ ! -s "$APK" ]; then
  log "bundled APK is missing: $APK"
  exit 1
fi
if [ ! -s "$PROP" ]; then
  log "module.prop is missing: $PROP"
  exit 1
fi

want="$(sed -n 's/^versionCode=//p' "$PROP" 2>/dev/null | head -n 1 | tr -dc '0-9')"
case "$want" in
  ''|*[!0-9]*)
    log "module versionCode is missing or invalid in $PROP"
    exit 1
    ;;
esac

PM="$(command -v pm 2>/dev/null)"
if [ -z "$PM" ]; then
  log "pm is not available yet (module versionCode=$want)"
  exit 1
fi

dump="$(dumpsys package "$PACKAGE" 2>/dev/null)"
if [ -z "$dump" ]; then
  dump="$("$PM" dump "$PACKAGE" 2>/dev/null)"
fi
have="$(printf '%s\n' "$dump" | sed -n 's/.*versionCode=\([0-9][0-9]*\).*/\1/p' | head -n 1)"
case "$have" in
  ''|*[!0-9]*) have=0 ;;
esac
if [ "$have" -ge "$want" ]; then
  log "already current: installed=$have module=$want"
  exit 0
fi

log "installing/updating $PACKAGE: installed=$have module=$want"
out="$("$PM" install -r "$APK" < /dev/null 2>&1)"
rc=$?
if [ -n "$out" ]; then
  printf '%s\n' "$out" >> "$LOG" 2>&1
fi
if [ "$rc" -ne 0 ]; then
  log "install command failed with exit code $rc"
  exit 1
fi

log "install command finished with exit code 0"
exit 0
