#!/system/bin/sh
# NoAd late_start service: run the backend daemon under a small respawn loop.

MODDIR="${0%/*}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
MARKER=/data/adb/noad.uninstall
SERVICE_KILL_GRACE=8
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
export NOAD_DATA_DIR="$DATA"
export NOAD_MODULE_DIR="$MODDIR"
umask 077

CHILD_PID=""
STOPPING=0
CRASH_COUNT=0
CRASH_WINDOW_START=$(date +%s)
MAX_CRASHES=5
CRASH_WINDOW_SECONDS=300

request_stop() {
  STOPPING=1
  if [ -n "$CHILD_PID" ]; then
    kill -TERM "$CHILD_PID" 2>/dev/null
  fi
}

# Wait for the child after SIGTERM and escalate after a bounded grace. A shell
# cannot wait with a timeout, so a small watchdog sends SIGKILL; wait is then
# allowed to reap the child before this function returns.
stop_and_reap_child() {
  pid="$CHILD_PID"
  [ -n "$pid" ] || return 0
  if kill -0 "$pid" 2>/dev/null; then
    kill -TERM "$pid" 2>/dev/null
    (
      sleep "$SERVICE_KILL_GRACE"
      kill -KILL "$pid" 2>/dev/null
    ) &
    killer=$!
    while kill -0 "$pid" 2>/dev/null; do
      wait "$pid" 2>/dev/null
    done
    kill "$killer" 2>/dev/null
    wait "$killer" 2>/dev/null
  fi
  CHILD_PID=""
}

# TERM/INT from the supervisor or an uninstall must stop the daemon and the
# respawn loop. The EXIT trap covers other shell termination paths and never
# leaves a daemon child running without its supervisor.
trap 'request_stop' TERM INT HUP
trap 'stop_and_reap_child' EXIT

[ -f "$MARKER" ] && exit 0

mkdir -p "$DATA/log" 2>/dev/null
sh "$MODDIR/scripts/init-data.sh" "$MODDIR" >> "$DATA/log/init.log" 2>&1 || exit 1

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

rotate_logs() {
  for name in daemon.log rule-matches.log clean.log mount.log init.log apk-install.log hosts.log; do
    file="$DATA/log/$name"
    [ -f "$file" ] || continue
    size="$(wc -c < "$file" 2>/dev/null | tr -d ' ')"
    case "$size" in ''|*[!0-9]*) continue ;; esac
    if [ "$size" -gt 5242880 ]; then
      tail -c 2097152 "$file" > "$file.tmp" 2>/dev/null && mv -f "$file.tmp" "$file"
    fi
  done
}

while true; do
  [ "$STOPPING" -eq 1 ] && break
  [ -f "$MARKER" ] && break
  
  rotate_logs

  # Rate limit crashes: track crashes in a 5-minute window
  now=$(date +%s)
  elapsed=$((now - CRASH_WINDOW_START))
  if [ "$elapsed" -gt "$CRASH_WINDOW_SECONDS" ]; then
    CRASH_COUNT=0
    CRASH_WINDOW_START=$now
  fi
  
  # Check if we've hit the crash limit
  if [ "$CRASH_COUNT" -ge "$MAX_CRASHES" ]; then
    echo "service: crash limit exceeded ($CRASH_COUNT crashes in ${CRASH_WINDOW_SECONDS}s), sleeping 5m" >> "$DATA/log/daemon.log"
    sleep 300
    CRASH_COUNT=0
    CRASH_WINDOW_START=$(date +%s)
    continue
  fi
  
  CRASH_COUNT=$((CRASH_COUNT + 1))
  
  # Rotate daemon.log if it exceeds 5MB (increased from 2MB for better debugging)
  if [ -f "$DATA/log/daemon.log" ]; then
    size=$(wc -c < "$DATA/log/daemon.log" 2>/dev/null | tr -d ' ')
    case "$size" in ''|*[!0-9]*) size=0 ;; esac
    if [ "$size" -gt 5242880 ]; then
      tail -c 2097152 "$DATA/log/daemon.log" > "$DATA/log/daemon.log.tmp"
      mv -f "$DATA/log/daemon.log.tmp" "$DATA/log/daemon.log"
    fi
  fi
  
  "$BIN" daemon --data-dir "$DATA" --module-dir "$MODDIR" >> "$DATA/log/daemon.log" 2>&1 &
  CHILD_PID=$!
  # Close the spawn/stop race: a TERM may have arrived before CHILD_PID was
  # assigned, so the first request_stop could not signal the new child yet.
  if [ "$STOPPING" -eq 1 ] || [ -f "$MARKER" ]; then
    request_stop
  fi
  wait "$CHILD_PID"
  rc=$?

  if [ "$STOPPING" -eq 1 ] || [ -f "$MARKER" ]; then
    # The stop signal may have arrived between the last marker check and the
    # spawn above. stop_and_reap_child sends TERM to that child and waits
    # (with bounded SIGKILL escalation) for it before ending the loop.
    stop_and_reap_child
    break
  fi
  CHILD_PID=""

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
  [ "$STOPPING" -eq 1 ] && break
  [ -f "$MARKER" ] && break
  sleep 3
done
exit 0
