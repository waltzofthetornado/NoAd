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

cfg_get() {
  [ -f "$CFG" ] || return 0
  sed -n "s/^$1=//p" "$CFG" 2>/dev/null | tail -n 1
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

# bind_mount_retry SRC TARGET
# Try to bind SRC onto TARGET. Some kernels reject a bind over an existing
# bind mount (for example after /data/adb/noad/hosts was replaced atomically),
# so detach a previous mount at TARGET and retry before giving up.
bind_mount_retry() {
  src="$1"; dst="$2"
  out="$(mount --bind "$src" "$dst" 2>&1)"; rc=$?
  [ "$rc" -eq 0 ] && return 0
  out2="$(mount -o bind "$src" "$dst" 2>&1)"; rc=$?
  [ "$rc" -eq 0 ] && return 0
  umount "$dst" 2>/dev/null || umount -l "$dst" 2>/dev/null
  out3="$(mount --bind "$src" "$dst" 2>&1)"; rc=$?
  [ "$rc" -eq 0 ] && return 0
  out4="$(mount -o bind "$src" "$dst" 2>&1)"; rc=$?
  [ "$rc" -eq 0 ] && return 0
  err="${out4:-$out3}"
  [ -n "$err" ] || err="${out2:-$out}"
  log "failed to bind $src onto $dst: $err"
  return 1
}

apply_hosts() {
  DATA_HOSTS="$DATA/hosts"
  CLEAN_HOSTS="$DATA/hosts.clean"
  HOSTS_NEUTRAL_FLAG="$DATA/state/hosts-neutral"
  [ -f "$CLEAN_HOSTS" ] || printf '127.0.0.1 localhost\n::1 localhost\n' > "$CLEAN_HOSTS"

  # The daemon writes this override while VPNCompat has paused NoAd for an
  # active VPN/accelerator, or while app exclusion is configured. In both
  # cases a global blocking hosts file would still affect bypassed traffic,
  # so use the clean file regardless of hosts_enabled. The daemon removes the
  # flag before asking for the normal blocking hosts again.
  if [ -f "$HOSTS_NEUTRAL_FLAG" ]; then
    SRC="$CLEAN_HOSTS"
    log "hosts neutral override active"
  elif [ "$(cfg_get enabled)" = "1" ] && [ "$(cfg_get hosts_enabled)" = "1" ]; then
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
  if [ "$(devino "$SRC")" = "$(devino "$TARGET")" ]; then
    propagate_to_zygote "$TARGET" "$SRC"
    return 0
  fi
  if cmp -s "$SRC" "$TARGET" 2>/dev/null; then
    propagate_to_zygote "$TARGET" "$SRC"
    return 0
  fi
  bind_mount_retry "$SRC" "$TARGET" || return 1
  propagate_to_zygote "$TARGET" "$SRC"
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
  for zp in $(pidof zygote zygote64 2>/dev/null); do
    [ -n "$zp" ] || continue
    zino="$(nsenter -t "$zp" -m -- stat -c '%d:%i' "$target" 2>/dev/null)"
    if [ -n "$zino" ] && [ "$zino" != "$(devino "$work")" ]; then
      nsenter -t "$zp" -m -- mount --bind "$work" "$target" 2>/dev/null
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
  for src in "$DATA/hosts" "$DATA/hosts.clean"; do
    if [ -f "$src" ] && [ "$(devino "$src")" = "$(devino "$TARGET")" ]; then
      umount -l "$TARGET" 2>/dev/null
      break
    fi
  done
}

case "$1" in
  boot)
    apply_hosts || exit 1
    ;;
  apply-hosts)
    apply_hosts || exit 1
    ;;
  legacy-ca-cleanup)
    cleanup_legacy_ca || exit 1
    ;;
  cleanup)
    cleanup_mounts
    ;;
  *)
    echo "usage: mounts.sh boot|apply-hosts|legacy-ca-cleanup|cleanup" >&2
    exit 2
    ;;
esac
exit 0
