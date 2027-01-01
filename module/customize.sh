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
ui_print "  Hosts / DNS 过滤 / 广告缓存定时清理"
ui_print " "

MODDIR="${MODPATH:-${MODDIR:-/data/adb/modules/noad}}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"

# Validate staging before touching any live state.
[ -n "${MODPATH:-}" ] || abort "! 缺少安装暂存路径"
grep -qx 'id=noad' "$MODDIR/module.prop" || abort "! 模块标识无效"
for part in service.sh post-fs-data.sh uninstall.sh scripts/abi.sh scripts/init-data.sh scripts/mounts.sh scripts/install-apk.sh scripts/noad-ctl.sh config/default.conf config/hosts.base config/hosts.clean app/NoAd.apk app/sha256 app/versionCode; do
  [ -s "$MODDIR/$part" ] || abort "! 安装包缺少 $part"
done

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
  set_perm_recursive "$MODDIR/app" 0 0 0755 0644
  set_perm "$MODDIR/app/NoAd.apk" 0 0 0644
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

# Never rebuild rules against a live bind mount or copy staged scripts into
# the running daemon. The boot hooks initialize the committed module instead.
rm -f /data/adb/noad.uninstall || abort "! 无法清除旧卸载标志"
ui_print "! 签名已变更：重启后将自动卸载已知旧版及预览版，清除其私有数据和 API Key。请先备份。"
ui_print "- 暂存文件验证通过。请完整重启，启动时再初始化规则并检查设置应用。"
ui_print "- 若重启后仍未显示 NoAd，请保留管理器安装日志。"
