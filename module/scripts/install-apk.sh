#!/system/bin/sh
# Boot-time migration: only remove byte-identical known builds for user 0.
umask 077
MODDIR="${1:-${MODDIR:-/data/adb/modules/noad}}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
PACKAGE=com.noad.app
PREVIEW=com.noad.preview
OLD=09166c371e120d62856863f075923204c6c253cf9136e49aba0ee898cbafe7ed
RC=0cee8d491bdfb9d0fa77e4d8abaaa9ca562cdb7fa8ead97c342660ab649569f7
APK="$MODDIR/app/NoAd.apk"
LOG="$DATA/log/apk-install.log"
mkdir -p "$DATA/log" "$DATA/state" || exit 1
log() { echo "apk-install: $*" >> "$LOG"; }
fail() { log "$*"; exit 1; }
digest() { sha256sum "$1" 2>/dev/null | cut -d ' ' -f1; }
base() { pm path --user 0 "$1" 2>/dev/null | sed -n '1s/^package://p'; }
install_file() {
  pm install --user 0 -r -S "$(wc -c < "$1")" < "$1" >> "$LOG" 2>&1
}
[ -f /data/adb/noad.uninstall ] && exit 0
want=$(cat "$MODDIR/app/versionCode") || fail 'missing version'
case "$want" in ''|*[!0-9]*) fail 'invalid version';; esac
expected=$(cat "$MODDIR/app/sha256") || fail 'missing checksum'
[ "${#expected}" = 64 ] && [ -s "$APK" ] && [ "$(digest "$APK")" = "$expected" ] || fail 'invalid bundled APK'
command -v pm >/dev/null || fail 'pm unavailable'
if command -v getprop >/dev/null; then
  n=0
  while [ "$(getprop sys.boot_completed)" != 1 ]; do
    [ "$n" -lt 90 ] || fail 'boot timeout'
    sleep 2; n=$((n+1))
  done
fi
[ -f /data/adb/noad.uninstall ] && exit 0
marker="$DATA/state/apk-migration-155"
old_path=$(base "$PACKAGE")
have=$(dumpsys package "$PACKAGE" 2>/dev/null | sed -n 's/.*versionCode=\([0-9][0-9]*\).*/\1/p' | head -1)
case "$have" in ''|*[!0-9]*) have=0;; esac
if [ -n "$old_path" ] && [ "$have" -gt "$want" ]; then log 'newer APK retained'; exit 0; fi
if [ -n "$old_path" ] && [ "$have" -eq "$want" ] && [ -e "$marker" ]; then log 'already current'; exit 0; fi
if [ "$(digest "$old_path")" != "$expected" ]; then
  # Ask PackageManager first. Never uninstall on generic installation failure.
  if ! result=$(pm install --user 0 -r -S "$(wc -c < "$APK")" < "$APK" 2>&1); then
    log "$result"
    case "$result" in *INSTALL_FAILED_UPDATE_INCOMPATIBLE*) ;; *) fail 'old app retained';; esac
    [ ! -e "$marker" ] || fail 'manual migration required'
    case "$old_path" in /data/app/*/base.apk) ;; *) fail 'not a regular user app';; esac
    [ "$(digest "$old_path")" = "$OLD" ] || fail 'unknown signing predecessor retained'
    # A package still installed in another profile blocks a signing-key change.
    users=$(pm list users | sed -n 's/.*UserInfo{\([0-9]*\):.*/\1/p')
    [ "$users" = 0 ] || fail 'multiple or unknown profiles; manual migration required'
    backup="$DATA/state/noad-151-rollback.apk"
    cp "$old_path" "$backup" && [ "$(digest "$backup")" = "$OLD" ] || fail 'backup failed'
    [ "$(base "$PACKAGE")" = "$old_path" ] || fail 'package changed during migration'
    pm uninstall --user 0 "$PACKAGE" >> "$LOG" 2>&1 || fail 'uninstall failed'
    if ! install_file "$APK"; then
      echo failed > "$marker"
      install_file "$backup" || log 'rollback failed; reinstall manually'
      fail 'migration failed; APK rollback attempted (not private data)'
    fi
  fi
fi
[ "$(digest "$(base "$PACKAGE")")" = "$expected" ] || fail 'installed APK verification failed'
if [ ! -e "$marker" ]; then
  preview_path=$(base "$PREVIEW")
  if [ "$(digest "$preview_path")" = "$RC" ]; then
    pm uninstall --user 0 "$PREVIEW" >> "$LOG" 2>&1 || fail 'preview cleanup failed'
  fi
fi
rm -f "$DATA/state/noad-151-rollback.apk"
echo done > "$marker"
log 'verified; already current'
