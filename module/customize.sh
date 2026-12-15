#!/system/bin/sh
# NoAd Magisk installer customization.

SKIPUNZIP=0

if ! command -v ui_print >/dev/null 2>&1; then
  ui_print() { echo "$@"; }
fi
if ! command -v abort >/dev/null 2>&1; then
  abort() { echo "$@" >&2; exit 1; }
fi

ui_print " "
ui_print "  NoAd · 系统级去广告"
ui_print "  Hosts / DNS / HTTPS 解密过滤 / 广告缓存定时清理"
ui_print " "

MODDIR="${MODPATH:-${MODDIR:-/data/adb/modules/noad}}"
DATA=/data/adb/noad

# Remove a marker left by a previous uninstall so the service loop may start.
rm -f /data/adb/noad.uninstall 2>/dev/null

# Detect the device ABI and make sure we ship a backend binary for it.
ABI="$(getprop ro.product.cpu.abi 2>/dev/null)"
[ -n "$ABI" ] || {
  case "${ARCH:-}" in
    arm64|aarch64) ABI=arm64-v8a ;;
    arm|armv7) ABI=armeabi-v7a ;;
    x86_64) ABI=x86_64 ;;
  esac
}
[ -n "$ABI" ] || ABI="$(uname -m 2>/dev/null)"
case "$ABI" in
  aarch64) ABI=arm64-v8a ;;
  armv7l|armv8l) ABI=armeabi-v7a ;;
esac
if [ ! -x "$MODDIR/bin/$ABI/noad" ]; then
  abort "! 当前架构 ($ABI) 没有可用的 NoAd 后端，安装中止"
fi
ui_print "- 设备架构: $ABI"

# Permissions: Magisk helpers when available, plain chmod/chown otherwise.
if command -v set_perm_recursive >/dev/null 2>&1; then
  set_perm_recursive "$MODDIR" 0 0 0755 0644
  set_perm_recursive "$MODDIR/bin" 0 0 0755 0755
  set_perm_recursive "$MODDIR/scripts" 0 0 0755 0755
  set_perm_recursive "$MODDIR/system" 0 0 0755 0644
  set_perm "$MODDIR/system/priv-app/NoAd/NoAd.apk" 0 0 0644
  for f in customize.sh post-fs-data.sh service.sh action.sh uninstall.sh; do
    set_perm "$MODDIR/$f" 0 0 0755
  done
else
  chown -R 0:0 "$MODDIR" 2>/dev/null
  find "$MODDIR" -type d -exec chmod 0755 {} + 2>/dev/null
  find "$MODDIR" -type f -exec chmod 0644 {} + 2>/dev/null
  chmod 0755 "$MODDIR"/*.sh "$MODDIR/scripts/"*.sh "$MODDIR/bin/"*/noad 2>/dev/null
fi
chmod 0755 "$MODDIR/bin/$ABI/noad" "$MODDIR/scripts/"*.sh "$MODDIR"/*.sh 2>/dev/null

# Initialise runtime data and generate this installation's CA. A failure here
# is not fatal: post-fs-data.sh retries the same init-data.sh on first boot.
mkdir -p "$DATA/log" 2>/dev/null
if [ -d "$DATA/log" ]; then
  sh "$MODDIR/scripts/init-data.sh" "$MODDIR" >> "$DATA/log/install.log" 2>&1
else
  sh "$MODDIR/scripts/init-data.sh" "$MODDIR" >/dev/null 2>&1
fi

if [ -f "$DATA/hosts" ]; then
  ui_print "- 已初始化规则库（约 $(grep -c '^0\.0\.0\.0 ' "$DATA/hosts" 2>/dev/null) 个广告/追踪域名）"
else
  ui_print "! 规则库将在首次开机时初始化"
fi
if [ -f "$DATA/certs/ca.crt" ]; then
  ui_print "- 已生成独立 Root CA（仅保存在本机）"
else
  ui_print "! CA 将在首次开机时生成"
fi

ui_print "- 设置应用 NoAd 已内置为系统应用，重启后自动出现在桌面"
ui_print "- 默认模式: Hosts + DNS + HTTPS 域名拦截 + 每 24 小时清理广告缓存"
ui_print "- HTTPS 解密过滤默认关闭，可在 NoAd App 中按需开启（可能影响证书固定应用）"
ui_print "- 安装完成后请重启设备"
ui_print " "
