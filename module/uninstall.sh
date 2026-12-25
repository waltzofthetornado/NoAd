#!/system/bin/sh
# NoAd uninstaller. Suppress respawn, terminate every verified NoAd service or
# daemon, then remove and verify redirects while the backend still exists.
# Only after that is it safe to unmount hosts and delete runtime data.

case "$0" in
  */*) MODDIR="${0%/*}" ;;
  *) MODDIR="$(pwd)" ;;
esac
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
MARKER=/data/adb/noad.uninstall
BIN="$DATA/bin/noad"
TERM_GRACE=8
KILL_GRACE=5
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
export NOAD_DATA_DIR="$DATA"
export NOAD_MODULE_DIR="$MODDIR"
umask 077

# Match only the module's daemon executable with the daemon subcommand, or a
# shell whose argv contains the exact service.sh path. This deliberately does
# not signal every process whose command line happens to contain "noad".
pid_is_noad() {
  pid="$1"
  [ "$pid" != "$$" ] || return 1
  [ -r "/proc/$pid/cmdline" ] || return 1
  cmd_space="$(tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null)"
  daemon_prefix="$BIN daemon "
  case "$cmd_space" in
    "$BIN daemon") return 0 ;;
    "$daemon_prefix"*) return 0 ;;
  esac
  cmd_lines="$(tr '\0' '\n' < "/proc/$pid/cmdline" 2>/dev/null)"
  for candidate in "$MODDIR/service.sh" "$DATA/scripts/service.sh"; do
    [ -n "$candidate" ] || continue
    if printf '%s\n' "$cmd_lines" | grep -Fxq -e "$candidate"; then
      return 0
    fi
  done
  return 1
}

scan_noad_pids() {
  for proc in /proc/[0-9]*; do
    [ -d "$proc" ] || continue
    pid="${proc##*/}"
    [ "$pid" = "$$" ] && continue
    if pid_is_noad "$pid"; then
      printf '%s\n' "$pid"
    fi
  done
}

signal_noad_processes() {
  sig="$1"
  pids="$(scan_noad_pids)"
  [ -n "$pids" ] || return 0
  for pid in $pids; do
    # Recheck immediately before signalling to avoid acting on a reused PID.
    if pid_is_noad "$pid"; then
      kill -"$sig" "$pid" 2>/dev/null
    fi
  done
  return 0
}

find_table_bin() {
  name="$1"
  if command -v "$name" >/dev/null 2>&1; then
    command -v "$name"
    return 0
  fi
  for candidate in "/system/bin/$name" "/vendor/bin/$name" "/data/adb/magisk/$name"; do
    if [ -x "$candidate" ]; then
      printf '%s\n' "$candidate"
      return 0
    fi
  done
  return 1
}

# Query the full nat and filter tables, not just one chain. Any surviving
# NOAD_ chain (including empty NOAD_OWNER_TEST) or jump is therefore detected.
verify_rules_family() {
  vbin="$1"
  vlabel="$2"
  for table in nat filter; do
    vout="$("$vbin" -w 3 -t "$table" -S 2>&1)"
    vrc=$?
    if [ "$vrc" -ne 0 ]; then
      # An unavailable table (notably nat on older IPv6 stacks) cannot hold a
      # NoAd chain. Only accept the known kernel/xtables responses for that
      # case; permission and transient xtables-lock failures stay fatal.
      if printf '%s\n' "$vout" | grep -Eqi 'table does not exist|did you mean table'; then
        continue
      fi
      echo "NoAd uninstall: cannot verify $vlabel $table rules: $vout"
      return 1
    fi
    if printf '%s\n' "$vout" | grep -Fq 'NOAD_'; then
      echo "NoAd uninstall: residual $vlabel $table rules remain:"
      printf '%s\n' "$vout" | grep -F 'NOAD_'
      return 1
    fi
  done
  return 0
}

check_proc_listener() {
  listener_file="$1"
  listener_state="$2"
  [ -r "$listener_file" ] || return 0
  if awk -v port="$port_hex" -v state="$listener_state" '
    NR > 1 {
      if (split(toupper($2), parts, ":") == 2 &&
          parts[2] == port && toupper($4) == state) found = 1
    }
    END { exit found ? 1 : 0 }
  ' "$listener_file"; then
    return 0
  fi
  echo "NoAd uninstall: loopback resolver port 5353 still has a listening socket in $listener_file"
  return 1
}

# Check listeners rather than every socket: TCP TIME_WAIT entries on the old
# local port are harmless kernel state and are not an occupied resolver port.
verify_no_noad_sockets() {
  if ! command -v awk >/dev/null 2>&1; then
    echo "NoAd uninstall: awk unavailable; skipped /proc/net listener check"
    return 0
  fi
  port_hex="$(printf '%04X' 5353 2>/dev/null)"
  [ -n "$port_hex" ] || port_hex=14E9
  check_proc_listener /proc/net/tcp 0A || return 1
  check_proc_listener /proc/net/tcp6 0A || return 1
  check_proc_listener /proc/net/udp 07 || return 1
  check_proc_listener /proc/net/udp6 07 || return 1
  return 0
}

hosts_unmounted() {
  target=/system/etc/hosts
  [ -e "$target" ] || target=/etc/hosts
  [ -e "$target" ] || return 0
  target_id="$(stat -c '%d:%i' "$target" 2>/dev/null)"
  if [ -z "$target_id" ]; then
    echo "NoAd uninstall: cannot inspect hosts target $target after unmount"
    return 1
  fi
  for source in "$DATA/hosts" "$DATA/hosts.clean"; do
    [ -f "$source" ] || continue
    source_id="$(stat -c '%d:%i' "$source" 2>/dev/null)"
    if [ -n "$source_id" ] && [ "$source_id" = "$target_id" ]; then
      echo "NoAd uninstall: $target is still bind-mounted from $source"
      return 1
    fi
  done
  return 0
}

failed=0

# The marker and the service traps are the respawn suppression pair. Create
# the marker first, before looking at or signalling any process.
if ! touch "$MARKER" 2>/dev/null; then
  echo "NoAd uninstall: failed to create respawn-suppression marker $MARKER"
  failed=1
fi

# Phase 1: verified SIGTERM to the supervisor shell(s) and daemon(s).
signal_noad_processes TERM
wait_i=0
while [ -n "$(scan_noad_pids)" ] && [ "$wait_i" -lt "$TERM_GRACE" ]; do
  sleep 1
  wait_i=$((wait_i + 1))
done
remaining="$(scan_noad_pids)"

# Phase 2: bounded escalation. SIGKILL every still-verified NoAd process and
# wait for it to disappear before touching its sockets or executable.
if [ -n "$remaining" ]; then
  echo "NoAd uninstall: processes still present after SIGTERM grace; sending SIGKILL: $remaining"
  signal_noad_processes KILL
  wait_i=0
  while [ -n "$(scan_noad_pids)" ] && [ "$wait_i" -lt "$KILL_GRACE" ]; do
    sleep 1
    wait_i=$((wait_i + 1))
    if [ -n "$(scan_noad_pids)" ]; then
      signal_noad_processes KILL
    fi
  done
  remaining="$(scan_noad_pids)"
fi
if [ -n "$remaining" ]; then
  echo "NoAd uninstall: NoAd processes survived SIGKILL: $remaining"
  failed=1
fi

# Phase 3: backend cleanup still has its executable and persisted data.
if [ -x "$BIN" ]; then
  fw_out="$("$BIN" firewall cleanup 2>&1)"
  fw_rc=$?
  [ -n "$fw_out" ] && printf '%s\n' "$fw_out"
  if [ "$fw_rc" -ne 0 ]; then
    echo "NoAd uninstall: firewall cleanup failed (rc=$fw_rc)"
    failed=1
  fi
else
  echo "NoAd uninstall: backend binary missing at $BIN; cannot run firewall cleanup"
  failed=1
fi

iptables_bin="$(find_table_bin iptables)"
ip6tables_bin="$(find_table_bin ip6tables)"
verified_any=0
if [ -n "$iptables_bin" ]; then
  verified_any=1
  if ! verify_rules_family "$iptables_bin" ipv4; then
    failed=1
  fi
fi
if [ -n "$ip6tables_bin" ]; then
  verified_any=1
  if ! verify_rules_family "$ip6tables_bin" ipv6; then
    failed=1
  fi
fi
if [ "$verified_any" -eq 0 ]; then
  echo "NoAd uninstall: no iptables/ip6tables binary found; rule absence could not be verified"
fi
if ! verify_no_noad_sockets; then
  failed=1
fi

# Phase 4: only verified termination and cleanup permit destructive removal.
if [ "$failed" -eq 0 ]; then
  MOUNTS="$DATA/scripts/mounts.sh"
  [ -f "$MOUNTS" ] || MOUNTS="$MODDIR/scripts/mounts.sh"
  if [ -f "$MOUNTS" ]; then
    mounts_out="$(sh "$MOUNTS" cleanup 2>&1)"
    mounts_rc=$?
    [ -n "$mounts_out" ] && printf '%s\n' "$mounts_out"
    if [ "$mounts_rc" -ne 0 ]; then
      echo "NoAd uninstall: mounts cleanup failed (rc=$mounts_rc)"
      failed=1
    fi
  fi
  if ! hosts_unmounted; then
    failed=1
  fi
fi

if [ "$failed" -eq 0 ]; then
  rm -rf "$DATA" 2>/dev/null
  if [ -e "$DATA" ]; then
    echo "NoAd uninstall: failed to remove runtime data at $DATA"
    failed=1
  fi
fi

if [ "$failed" -ne 0 ]; then
  echo "NoAd uninstall: incomplete; respawn marker was kept and runtime data/binary were retained when possible for retry"
  exit 1
fi

# Keep the respawn marker too; customize.sh removes it at the start of the
# next installation. With the module removed, a reboot clears it anyway.
echo "NoAd uninstall: daemon stopped, firewall and resolver sockets verified clear, hosts unmounted, data removed"
exit 0
