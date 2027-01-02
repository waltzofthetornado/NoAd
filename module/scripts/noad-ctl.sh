#!/system/bin/sh
# NoAd control interface used by the NoAd Android app and by shell users.
# Every subcommand writes JSON (except successful daemon notification, which is
# silent). Rule text is passed as file paths, never interpolated into a shell.

MODDIR="${NOAD_MODULE_DIR:-/data/adb/modules/noad}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export NOAD_MODULE_DIR="$MODDIR"
export NOAD_DATA_DIR="$DATA"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
BIN="$DATA/bin/noad"

fail() {
  # The fixed messages below contain no double quotes.
  printf '{"ok":false,"error":"%s"}\n' "$1"
  exit 1
}

[ -x "$BIN" ] || fail "NoAd backend is not ready. Reboot the device once."

notify_daemon() {
  pid="$(cat "$DATA/run/daemon.pid" 2>/dev/null)"
  [ -n "$pid" ] || return 0
  [ -r "/proc/$pid/cmdline" ] || return 0
  if tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null | grep -q 'noad'; then
    kill -HUP "$pid" 2>/dev/null || true
  fi
}

case "$1" in
  trace)
    [ "$#" -eq 2 ] || fail "usage: trace DOMAIN"
    exec "$BIN" trace "$2"
    ;;
  status)
    exec "$BIN" status
    ;;
  set)
    [ "$#" -eq 3 ] || fail "usage: set KEY VALUE"
    "$BIN" config set "$2" "$3"
    rc=$?
    [ "$rc" -eq 0 ] && notify_daemon
    exit "$rc"
    ;;
  apply)
    notify_daemon
    printf '{"ok":true}\n'
    ;;
  dns-test)
    shift
    [ "$#" -ge 1 ] || fail "usage: dns-test SERVER..."
    exec "$BIN" dns test "$@"
    ;;
  update-hosts|hosts-update)
    "$BIN" hosts build --fetch
    rc=$?
    [ "$rc" -eq 0 ] && notify_daemon
    exit "$rc"
    ;;
  rebuild-hosts|hosts-rebuild)
    "$BIN" hosts build --offline
    rc=$?
    [ "$rc" -eq 0 ] && notify_daemon
    exit "$rc"
    ;;
  clean-now)
    exec "$BIN" clean
    ;;
  rules-get)
    exec "$BIN" rules get
    ;;
  rules-install)
    # Keep accepting the legacy four-file call from older app builds; HTTPS
    # filtering and its rule files were removed.
    if [ "$#" -ne 3 ] && [ "$#" -ne 5 ]; then
      fail "usage: rules-install HOSTS ALLOW"
    fi
    "$BIN" rules install --custom-hosts "$2" --allowlist "$3"
    rc=$?
    [ "$rc" -eq 0 ] && notify_daemon
    exit "$rc"
    ;;
  subscriptions-get|subs-get)
    exec "$BIN" subscriptions get
    ;;
  subscriptions-set|subs-set)
    [ "$#" -eq 2 ] || fail "usage: subscriptions-set FILE"
    "$BIN" subscriptions set "$2"
    rc=$?
    [ "$rc" -eq 0 ] && notify_daemon
    exit "$rc"
    ;;
  app-exclude-get)
    exec "$BIN" app-exclude get
    ;;
  app-exclude-set)
    [ "$#" -eq 2 ] || fail "usage: app-exclude-set FILE"
    "$BIN" app-exclude set "$2"
    rc=$?
    [ "$rc" -eq 0 ] && notify_daemon
    exit "$rc"
    ;;
  backup-export)
    [ "$#" -eq 2 ] || fail "usage: backup-export FILE"
    exec "$BIN" backup export "$2"
    ;;
  backup-preview)
    [ "$#" -eq 2 ] || fail "usage: backup-preview FILE"
    exec "$BIN" backup preview "$2"
    ;;
  backup-import)
    [ "$#" -eq 2 ] || fail "usage: backup-import FILE"
    "$BIN" backup import "$2"
    rc=$?
    [ "$rc" -eq 0 ] && notify_daemon
    exit "$rc"
    ;;
  logs-list)
    exec "$BIN" logs list
    ;;
  logs-get)
    [ "$#" -eq 2 ] || fail "usage: logs-get FILE"
    exec "$BIN" logs tail --file "$2" --lines 2000
    ;;
  logs-bundle)
    exec "$BIN" logs bundle --lines 400
    ;;
  version)
    exec "$BIN" version
    ;;
  firewall-cleanup)
    exec "$BIN" firewall cleanup
    ;;
  *)
    fail "unknown command"
    ;;
esac
