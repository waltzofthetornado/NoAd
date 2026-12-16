#!/system/bin/sh
# NoAd systemless mounts:
#   - /system/etc/hosts   (active blocklist or a clean hosts file)
#   - system CA stores    (merged store + NoAd Root CA, including Android 14+
#                          /apex/com.android.conscrypt/cacerts)
#   - user CA stores      (NoAd Intermediate CA for Chromium-compatible trust)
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

# Set a SELinux context recursively with the tools available on the device.
set_context_tree() {
  ctx="$1"; target="$2"
  if command -v chcon >/dev/null 2>&1; then
    chcon -R "$ctx" "$target" 2>/dev/null && return 0
  fi
  if [ -x /system/bin/toybox ]; then
    /system/bin/toybox chcon -R "$ctx" "$target" 2>/dev/null && return 0
  fi
  if [ -x /data/adb/magisk/busybox ]; then
    /data/adb/magisk/busybox chcon -R "$ctx" "$target" 2>/dev/null && return 0
  fi
  return 1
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

has_no_ad_ca() {
  dir="$1"
  [ -f "$dir/$CA_HASH.0" ] || return 1
  cmp -s "$CA_FILE" "$dir/$CA_HASH.0" 2>/dev/null
}

# user_ca_install adds the intermediate CA to each Android user's
# /data/misc/user/<id>/cacerts-added store. Chromium requires a user-store
# certificate instead of a system-store root for custom MITM CAs.
user_ca_install() {
  icert="$DATA/certs/ca-intermediate.crt"
  ihashfile="$DATA/certs/ca-intermediate.hash"
  [ -f "$icert" ] || return 0
  if [ ! -f "$ihashfile" ]; then
    log "intermediate CA hash missing"
    return 1
  fi
  ihash="$(tr -d '[:space:]' < "$ihashfile")"
  [ -n "$ihash" ] || { log "intermediate CA hash empty"; return 1; }
  [ -d "$USER_CA_ROOT" ] || return 0

  for ud in "$USER_CA_ROOT"/*; do
    [ -d "$ud" ] || continue
    case "${ud##*/}" in
      ''|*[!0-9]*) continue ;;
    esac
    store="$ud/cacerts-added"
    [ -L "$store" ] && continue
    dest="$store/$ihash.0"
    if [ -f "$dest" ]; then
      cmp -s "$icert" "$dest" 2>/dev/null && continue
      log "user CA collision at $dest; leaving it unchanged"
      continue
    fi
    if [ ! -d "$store" ]; then
      mkdir -p "$store" 2>/dev/null || { log "failed to create $store"; continue; }
      owner="$(stat -c '%u:%g' "$ud" 2>/dev/null)"
      [ -n "$owner" ] || owner="1000:1000"
      chown "$owner" "$store" 2>/dev/null
      chmod 0755 "$store" 2>/dev/null
      if ! set_context_tree u:object_r:misc_user_data_file:s0 "$store"; then
        log "failed to label $store"
        if selinux_enforcing; then
          continue
        fi
      fi
    fi
    owner="$(stat -c '%u:%g' "$ud" 2>/dev/null)"
    [ -n "$owner" ] || owner="1000:1000"
    tmp="$store/.noad-intermediate.$$"
    cp -f "$icert" "$tmp" 2>/dev/null || {
      log "failed to stage user CA in $store"
      rm -f "$tmp" 2>/dev/null
      continue
    }
    chmod 0644 "$tmp" 2>/dev/null
    chown "$owner" "$tmp" 2>/dev/null
    if ! set_context_tree u:object_r:misc_user_data_file:s0 "$tmp"; then
      log "failed to label user CA file in $store"
      if selinux_enforcing; then
        rm -f "$tmp" 2>/dev/null
        continue
      fi
    fi
    mv -f "$tmp" "$dest" 2>/dev/null || {
      log "failed to install user CA in $store"
      rm -f "$tmp" 2>/dev/null
      continue
    }
    log "user CA installed in $store"
  done
  return 0
}

user_ca_cleanup() {
  icert="$DATA/certs/ca-intermediate.crt"
  ihashfile="$DATA/certs/ca-intermediate.hash"
  [ -f "$ihashfile" ] || return 0
  ihash="$(tr -d '[:space:]' < "$ihashfile")"
  [ -n "$ihash" ] || return 0
  [ -d "$USER_CA_ROOT" ] || return 0

  for ud in "$USER_CA_ROOT"/*; do
    [ -d "$ud" ] || continue
    case "${ud##*/}" in
      ''|*[!0-9]*) continue ;;
    esac
    store="$ud/cacerts-added"
    [ -L "$store" ] && continue
    dest="$store/$ihash.0"
    [ -f "$dest" ] || continue
    if [ -f "$icert" ] && cmp -s "$icert" "$dest" 2>/dev/null; then
      rm -f "$dest" 2>/dev/null
      rmdir "$store" 2>/dev/null
    fi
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
  [ -f "$CLEAN_HOSTS" ] || printf '127.0.0.1 localhost\n::1 localhost\n' > "$CLEAN_HOSTS"

  if [ "$(cfg_get enabled)" = "1" ] && [ "$(cfg_get hosts_enabled)" = "1" ]; then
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
# processes observe the updated CA store or hosts file.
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

apply_ca() {
  CA_FILE="$DATA/certs/ca.crt"
  HASH_FILE="$DATA/certs/ca.hash"
  [ -f "$CA_FILE" ] || return 0
  if [ -f "$HASH_FILE" ]; then
    CA_HASH="$(tr -d '[:space:]' < "$HASH_FILE")"
  fi
  [ -n "$CA_HASH" ] || {
    log "CA hash missing"
    return 1
  }

  APEX_STORE=/apex/com.android.conscrypt/cacerts
  SYS_STORE=/system/etc/security/cacerts
  if [ -d "$APEX_STORE" ]; then
    ACTIVE_STORE="$APEX_STORE"
  else
    ACTIVE_STORE="$SYS_STORE"
  fi
  [ -d "$ACTIVE_STORE" ] || { log "active CA store not found"; return 1; }

  NEED_ACTIVE=0
  NEED_SYS=0
  has_no_ad_ca "$ACTIVE_STORE" || NEED_ACTIVE=1
  if [ "$SYS_STORE" != "$ACTIVE_STORE" ] && [ -d "$SYS_STORE" ]; then
    has_no_ad_ca "$SYS_STORE" || NEED_SYS=1
  fi
  if [ "$NEED_ACTIVE" = "0" ] && [ "$NEED_SYS" = "0" ]; then
    # The global namespaces already show our CA. Make sure the already-running
    # zygote can see it too (matters on Android 14+ private /apex mounts).
    if has_no_ad_ca "$DATA/ca-store"; then
      propagate_to_zygote "$ACTIVE_STORE" "$DATA/ca-store"
      if [ "$SYS_STORE" != "$ACTIVE_STORE" ] && [ -d "$SYS_STORE" ]; then
        propagate_to_zygote "$SYS_STORE" "$DATA/ca-store"
      fi
    fi
    user_ca_install || true
    return 0
  fi

  # Prefer the stable work directory. If it is still bind-mounted somewhere
  # (possible only when CA is refreshed at runtime), build a fresh generation
  # rather than mutating a live mount.
  WORK="$DATA/ca-store"
  if [ "$(devino "$WORK")" = "$(devino "$ACTIVE_STORE")" ] || [ "$(devino "$WORK")" = "$(devino "$SYS_STORE")" ]; then
    WORK="$DATA/ca-store.$(date +%s).$$"
  else
    rm -rf "$WORK" 2>/dev/null
  fi
  mkdir -p "$WORK" || return 1
  # Start from the current active store so existing vendor/user-added CAs are
  # preserved. Then overlay our own certificate (same filename wins).
  if ! cp -a "$ACTIVE_STORE"/. "$WORK"/ 2>/dev/null; then
    cp -R "$ACTIVE_STORE"/. "$WORK"/ 2>/dev/null || {
      log "failed to copy stock CA store"
      rm -rf "$WORK" 2>/dev/null
      return 1
    }
  fi
  # Refuse to install a store that lost the vendor roots.
  if [ -z "$(ls "$WORK" 2>/dev/null)" ]; then
    log "stock CA store copy is empty"
    rm -rf "$WORK" 2>/dev/null
    return 1
  fi
  cp -f "$CA_FILE" "$WORK/$CA_HASH.0" || { log "failed to stage CA"; return 1; }
  chown -R 0:0 "$WORK" 2>/dev/null
  chmod 0755 "$WORK" 2>/dev/null
  chmod 0644 "$WORK"/* 2>/dev/null
  if ! set_context_tree u:object_r:system_security_cacerts_file:s0 "$WORK"; then
    log "failed to label CA store"
    if selinux_enforcing; then
      rm -rf "$WORK" 2>/dev/null
      return 1
    fi
  fi

  if [ "$NEED_ACTIVE" = "1" ]; then
    if bind_mount_retry "$WORK" "$ACTIVE_STORE"; then
      log "CA store mounted on $ACTIVE_STORE"
      propagate_to_zygote "$ACTIVE_STORE" "$WORK"
    else
      log "failed to mount CA store on $ACTIVE_STORE"
      return 1
    fi
  fi
  if [ "$NEED_SYS" = "1" ]; then
    if bind_mount_retry "$WORK" "$SYS_STORE"; then
      log "CA store mounted on $SYS_STORE"
      propagate_to_zygote "$SYS_STORE" "$WORK"
    else
      log "failed to mount CA store on $SYS_STORE"
      return 1
    fi
  fi
  user_ca_install || true
  return 0
}

cleanup_mounts() {
  user_ca_cleanup
  CA_FILE="$DATA/certs/ca.crt"
  HASH_FILE="$DATA/certs/ca.hash"
  CA_HASH=""
  [ -f "$HASH_FILE" ] && CA_HASH="$(tr -d '[:space:]' < "$HASH_FILE")"
  if [ -n "$CA_HASH" ]; then
    for target in /apex/com.android.conscrypt/cacerts /system/etc/security/cacerts; do
      if [ -f "$target/$CA_HASH.0" ] && cmp -s "$CA_FILE" "$target/$CA_HASH.0" 2>/dev/null; then
        umount -l "$target" 2>/dev/null
      fi
    done
  fi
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
    apply_hosts; hrc=$?
    apply_ca; crc=$?
    [ "$hrc" = "0" ] && [ "$crc" = "0" ] || exit 1
    ;;
  apply-hosts)
    apply_hosts || exit 1
    ;;
  apply-ca)
    apply_ca || exit 1
    ;;
  cleanup)
    cleanup_mounts
    ;;
  *)
    echo "usage: mounts.sh boot|apply-hosts|apply-ca|cleanup" >&2
    exit 2
    ;;
esac
exit 0
