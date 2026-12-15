#!/system/bin/sh
# NoAd post-fs-data stage: prepare data, then bind-mount hosts and the merged
# system CA store before zygote and apps start.

MODDIR="${0%/*}"
DATA="${NOAD_DATA_DIR:-/data/adb/noad}"
export PATH="/data/adb/magisk:/system/bin:/system/xbin:$PATH"
export NOAD_DATA_DIR="$DATA"
export NOAD_MODULE_DIR="$MODDIR"

# An uninstall marker is created by uninstall.sh; do not mount anything then.
[ -f /data/adb/noad.uninstall ] && exit 0

mkdir -p "$DATA/log" 2>/dev/null
sh "$MODDIR/scripts/init-data.sh" "$MODDIR" >> "$DATA/log/init.log" 2>&1

MOUNTS="$DATA/scripts/mounts.sh"
if [ ! -f "$MOUNTS" ]; then
  MOUNTS="$MODDIR/scripts/mounts.sh"
fi
if [ -f "$MOUNTS" ]; then
  sh "$MOUNTS" boot >> "$DATA/log/mount.log" 2>&1
else
  echo "post-fs-data: mounts.sh not found" >> "$DATA/log/mount.log"
fi
exit 0
