#!/system/bin/sh
# NoAd systemless mounts:
#   - /system/etc/hosts   (active blocklist or a clean hosts file)
# Certificate-based HTTPS decryption was removed in v1.0.19. This helper also
# contains one-time cleanup for certificate trust installed by older versions.
# The helper is idempotent and is used both during boot and at runtime.

DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
USER_CA_ROOT="${NOAD_USER_CA_ROOT:-/data/misc/user}"
CFG="$DATA/config.conf"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
umask 077

log() { echo "mounts: $*"; }

# Read both settings in one pass. Missing/invalid settings default to clean.
hosts_enabled() {
  [ -r "$CFG" ] || return 1
  awk '/^enabled=/ {e=($0=="enabled=1")} /^hosts_enabled=/ {h=($0=="hosts_enabled=1")} END {exit !(e && h)}' "$CFG"
}

devino() {
  stat -c '%d:%i' "$1" 2>/dev/null
}

selinux_enforcing() {
  case "$(getenforce 2>/dev/null)" in
    Enforcing) return 0 ;;
    Permissive|Disabled) return 1 ;;
  esac
  [ "$(cat /sys/fs/selinux/enforce 2>/dev/null)" = "1" ]
}

label_hosts_file() {
  target="$1"
  if command -v chcon >/dev/null 2>&1 && chcon u:object_r:system_file:s0 "$target" 2>/dev/null; then
    return 0
  fi
  if [ -x /system/bin/toybox ] && /system/bin/toybox chcon u:object_r:system_file:s0 "$target" 2>/dev/null; then
    return 0
  fi
  if [ -x /data/adb/magisk/busybox ] && /data/adb/magisk/busybox chcon u:object_r:system_file:s0 "$target" 2>/dev/null; then
    return 0
  fi
  return 1
}

user_ca_cleanup() {
  icert="$DATA/certs/ca-intermediate.crt"
  ihashfile="$DATA/certs/ca-intermediate.hash"
  # Known old NoAd Intermediate CA subject hash (used when the old cert files
  # are already absent). The hash is derived only from the fixed subject name.
  hashes="75001b14"
  if [ -f "$ihashfile" ]; then
    h="$(tr -d '[:space:]' < "$ihashfile")"
    [ -n "$h" ] && hashes="$h $hashes"
  fi
  [ -d "$USER_CA_ROOT" ] || return 0

  for ud in "$USER_CA_ROOT"/*; do
    [ -d "$ud" ] || continue
    case "${ud##*/}" in
      ''|*[!0-9]*) continue ;;
    esac
    for h in $hashes; do
      [ -n "$h" ] || continue
      for store in "$ud/cacerts-added" "$ud/cacerts-removed"; do
        [ -L "$store" ] && continue
        dest="$store/$h.0"
        [ -f "$dest" ] || continue
        # Match the installed NoAd intermediate by content when available;
        # otherwise the fixed subject hash is sufficient (NoAd's subject is
        # unique to this module).
        if [ ! -f "$icert" ] || cmp -s "$icert" "$dest" 2>/dev/null; then
          rm -f "$dest" 2>/dev/null
          rmdir "$store" 2>/dev/null
        fi
      done
    done
  done
  return 0
}

# Shared by normal binds, Zygote mirrors and uninstall. Never peel a stack.
hosts_mount_kind() {
  awk -v t="$1" -v d="$DATA" '
    $5==t {
      n++
      root=$4
      # rename leaves a mounted inode with this exact Android suffix.
      sub("//deleted$", "", root)
      if (root==d"/hosts" || root==d"/hosts.clean" ||
          root=="/adb/noad/hosts" || root=="/adb/noad/hosts.clean") own++
    }
    END {
      if (!NR) exit 1
      if (!n) print "none"
      else if (n>1) print "stack"
      else print own ? "own" : "foreign"
    }
  ' /proc/self/mountinfo
}

# detach_hosts TARGET switch|cleanup
# During uninstall, an unrelated single mount needs no intervention.
detach_hosts() {
  kind="$(hosts_mount_kind "$1")" || { log "无法读取 Hosts 挂载信息"; return 1; }
  case "$kind" in
    none) return 0 ;;
    own) umount "$1" 2>/dev/null || { log "无法卸载 NoAd 旧挂载"; return 1; } ;;
    foreign) [ "$2" = cleanup ] && return 0
      log "检测到其他 Hosts 挂载，已保留。请检查其他 Hosts 模块。"; return 1 ;;
    *) log "检测到多层或未知 Hosts 挂载，已保留。请重启后检查。"; return 1 ;;
  esac
}

switch_hosts() {
  src="$1"; dst="$2"
  srcid="$(devino "$src")"; dstid="$(devino "$dst")"
  [ -n "$srcid" ] && [ -n "$dstid" ] || return 1
  [ "$srcid" != "$dstid" ] || return 0
  detach_hosts "$dst" switch || return 1
  if ! mount --bind "$src" "$dst" 2>/dev/null && ! mount -o bind "$src" "$dst"; then
    log "绑定 Hosts 失败，请查看挂载日志"
    return 1
  fi
  [ "$(devino "$dst")" = "$srcid" ] || { log "Hosts 挂载校验失败，请重新应用规则"; return 1; }
}

apply_hosts() {
  DATA_HOSTS="$DATA/hosts"
  CLEAN_HOSTS="$DATA/hosts.clean"
  HOSTS_NEUTRAL_FLAG="$DATA/state/hosts-neutral"
  if ! printf '127.0.0.1 localhost\n::1 localhost\n' | cmp -s - "$CLEAN_HOSTS" ||
     [ "$CLEAN_HOSTS" -ef "$DATA_HOSTS" ]; then
    log "invalid clean hosts; restart to repair"
    return 1
  fi
  # The daemon writes this override while VPNCompat has paused NoAd for an
  # active VPN/accelerator, or while app exclusion is configured. In both
  # cases a global blocking hosts file would still affect bypassed traffic,
  # so use the clean file regardless of hosts_enabled. The daemon removes the
  # flag before asking for the normal blocking hosts again.
  if [ -f "$HOSTS_NEUTRAL_FLAG" ]; then
    SRC="$CLEAN_HOSTS"
    log "hosts neutral override active"
  elif hosts_enabled; then
    SRC="$DATA_HOSTS"
  else
    SRC="$CLEAN_HOSTS"
  fi
  if [ ! -s "$SRC" ]; then
    log "hosts source missing: $SRC"
    return 1
  fi
  chmod 0644 "$SRC" 2>/dev/null
  chown 0:0 "$SRC" 2>/dev/null
  if ! label_hosts_file "$SRC"; then
    log "failed to set hosts SELinux label"
    if selinux_enforcing; then
      return 1
    fi
  fi

  TARGET=/system/etc/hosts
  [ -e "$TARGET" ] || TARGET=/etc/hosts
  if [ ! -e "$TARGET" ]; then
    log "no hosts target found"
    return 1
  fi
  switch_hosts "$SRC" "$TARGET" || return 1
  propagate_to_zygote "$TARGET" "$SRC" || return 1
  log "hosts mounted ($(basename "$SRC"))"
  return 0
}

# propagate_to_zygote TARGET WORK
# Android 14+ can keep /apex (and sometimes /system) mounts privately in
# zygote's mount namespace. If zygote is already running (runtime
# re-application), mirror the new bind there as well so newly spawned app
# processes observe the updated hosts file.
propagate_to_zygote() {
  target="$1"; work="$2"
  command -v pidof >/dev/null 2>&1 || return 0
  command -v nsenter >/dev/null 2>&1 || return 0
  work_id="$(devino "$work")" || return 1
  for zp in $(pidof zygote zygote64 2>/dev/null); do
    [ -n "$zp" ] || continue
    zino="$(nsenter -t "$zp" -m -- stat -c '%d:%i' "$target" 2>/dev/null)"
    if [ -n "$zino" ] && [ "$zino" != "$work_id" ]; then
      nsenter -t "$zp" -m -- sh "$0" mirror "${work##*/}" || return 1
    fi
  done
}

cleanup_legacy_ca() {
  user_ca_cleanup
  # Old NoAd versions mounted this root CA into the system stores. Unmount the
  # store if it still contains our old root (fixed old subject hash) or the
  # hash recorded alongside a leftover CA file.
  hashes="26eb76d9"
  CA_FILE="$DATA/certs/ca.crt"
  HASH_FILE="$DATA/certs/ca.hash"
  if [ -f "$HASH_FILE" ]; then
    h="$(tr -d '[:space:]' < "$HASH_FILE")"
    [ -n "$h" ] && hashes="$h $hashes"
  fi
  for target in /apex/com.android.conscrypt/cacerts /system/etc/security/cacerts; do
    [ -d "$target" ] || continue
    for h in $hashes; do
      [ -n "$h" ] || continue
      if [ -f "$target/$h.0" ]; then
        umount -l "$target" 2>/dev/null
        break
      fi
    done
  done
}

cleanup_mounts() {
  cleanup_legacy_ca
  TARGET=/system/etc/hosts
  [ -e "$TARGET" ] || TARGET=/etc/hosts
  detach_hosts "$TARGET" cleanup
}

case "$1" in
  mirror)
    case "$2" in hosts|hosts.clean) ;; *) exit 2 ;; esac
    TARGET=/system/etc/hosts
    [ -e "$TARGET" ] || TARGET=/etc/hosts
    switch_hosts "$DATA/$2" "$TARGET" || exit 1
    ;;
  boot|apply-hosts)
    apply_hosts || exit 1
    ;;
  legacy-ca-cleanup)
    cleanup_legacy_ca || exit 1
    ;;
  cleanup)
    cleanup_mounts || exit 1
    ;;
  *)
    echo "usage: mounts.sh boot|apply-hosts|legacy-ca-cleanup|cleanup" >&2
    exit 2
    ;;
esac
exit 0
