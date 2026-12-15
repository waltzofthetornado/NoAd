#!/system/bin/sh
# Magisk "Action" button: run an on-demand ad SDK cache cleanup.

MODDIR="${0%/*}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
export NOAD_DATA_DIR="$DATA"
export NOAD_MODULE_DIR="$MODDIR"

if [ ! -x "$DATA/bin/noad" ]; then
  echo "NoAd 后端尚未就绪，请重启设备后再试。"
  exit 1
fi
"$DATA/bin/noad" clean --human
