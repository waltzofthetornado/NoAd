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
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"

# Remove a marker left by a previous uninstall so the service loop may start.
rm -f /data/adb/noad.uninstall 2>/dev/null

# KernelSU extracts module files as 0644 and only then sources this script, so
# a binary's execute bit is not set yet. Check that the file exists, then chmod
# it before testing -x (Magisk also preserves executable bits from the zip).
. "$MODDIR/scripts/abi.sh"
if ! noad_select_abi "$MODDIR"; then
  abort "! 当前架构 (${NOAD_DETECTED_ABI:-unknown}) 没有可用的 NoAd 后端，安装中止"
fi
ABI="$NOAD_ABI"
BACKEND="$MODDIR/bin/$ABI/noad"
chmod 0755 "$BACKEND" 2>/dev/null
if [ ! -x "$BACKEND" ]; then
  abort "! NoAd 后端无法执行 ($BACKEND)，安装中止"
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

if [ -f "$MODDIR/scripts/install-apk.sh" ]; then
  if sh "$MODDIR/scripts/install-apk.sh" "$MODDIR"; then
    ui_print "- 设置应用已安装/更新"
  else
    ui_print "! 设置应用本次未能自动安装，开机后会重试"
  fi
fi

ui_print "- 设置应用 NoAd 已内置为系统应用，重启后自动出现在桌面"
ui_print "- 默认模式: Hosts + DNS + HTTPS 域名拦截 + 每 24 小时清理广告缓存"
ui_print "- HTTPS 解密过滤默认关闭，可在 NoAd App 中按需开启（可能影响证书固定应用）"
ui_print "- 安装完成后请重启设备"
ui_print " "
