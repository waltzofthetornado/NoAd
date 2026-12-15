#!/system/bin/sh
# Shared ABI detection for NoAd setup and boot scripts.
#
# Backend directories use Android ABI names (arm64-v8a / armeabi-v7a /
# x86_64), while getprop, KernelSU/Magisk's ARCH and uname -m use different
# spellings for the same CPU.

noad_abi_from_value() {
  case "$1" in
    arm64-v8a|arm64|aarch64) printf '%s\n' arm64-v8a ;;
    armeabi-v7a|armeabi|arm|armv7|armv7l|armv8l) printf '%s\n' armeabi-v7a ;;
    x86_64|amd64|x64) printf '%s\n' x86_64 ;;
    *) return 1 ;;
  esac
}

# noad_select_abi <module_dir>
# Sets NOAD_ABI to an ABI whose backend exists at
# <module_dir>/bin/<abi>/noad. NOAD_DETECTED_ABI keeps the first recognized
# value reported by the device, so callers can show what was detected.
noad_select_abi() {
  noad_moddir="$1"
  NOAD_ABI=""
  NOAD_DETECTED_ABI=""

  for noad_raw in \
    "$(getprop ro.product.cpu.abi 2>/dev/null)" \
    "$(getprop ro.product.cpu.abilist 2>/dev/null | tr ',' ' ')" \
    "${ARCH:-}" \
    "$(uname -m 2>/dev/null)" \
    "$(getprop ro.product.cpu.abi2 2>/dev/null)"
  do
    for noad_part in $noad_raw; do
      [ -n "$noad_part" ] || continue
      noad_norm="$(noad_abi_from_value "$noad_part")" || continue
      [ -n "$NOAD_DETECTED_ABI" ] || NOAD_DETECTED_ABI="$noad_norm"
      if [ -s "$noad_moddir/bin/$noad_norm/noad" ]; then
        NOAD_ABI="$noad_norm"
        return 0
      fi
    done
  done

  return 1
}
