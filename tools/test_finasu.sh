#!/usr/bin/env bash
# Host tests only. No real mount, Android package install or live /data access.
set -eu
cd "$(dirname "$0")/.."
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
export NOAD_DATA_DIR="$t/data" MODPATH="$t/module" ARCH=arm64
mkdir -p "$t/data/state" "$t/mock" "$MODPATH/bin/arm64-v8a"
cp -r module/{config,scripts,app} module/*.sh module/module.prop "$MODPATH/"
sed -i "s|/data/adb/noad.uninstall|$t/marker|g" "$MODPATH/customize.sh" "$MODPATH/scripts/install-apk.sh"
printf '#!/bin/sh\necho build >> "$NOAD_DATA_DIR/runs"\n' > "$MODPATH/bin/arm64-v8a/noad"
touch "$t/data/state/legacy-ca-cleanup-done" "$t/data/state/allowlist-cn.version"
echo example.org > "$t/data/allowlist.txt"
echo bogus > "$t/data/hosts"; cp "$t/data/hosts" "$t/data/hosts.clean"
( set_perm_recursive(){ :; }; set_perm(){ :; }; . "$MODPATH/customize.sh" )
[ ! -f "$t/data/runs" ]
sh "$MODPATH/scripts/init-data.sh" "$MODPATH"
cmp "$t/data/hosts.clean" module/config/hosts.clean
grep -qx bogus "$t/data/hosts"; grep -qx example.org "$t/data/allowlist.txt"
echo 'PASS: staging, clean content recovery and user data'
rm "$MODPATH/service.sh"
if sh "$MODPATH/customize.sh" >/dev/null 2>&1; then exit 1; fi
mkdir -p "$t/alias/state"; touch "$t/alias/hosts"; ln "$t/alias/hosts" "$t/alias/hosts.clean"
if NOAD_DATA_DIR="$t/alias" sh "$MODPATH/scripts/init-data.sh" "$MODPATH"; then exit 1; fi
rm "$t/data/hosts.clean"; ln -s "$t/data/hosts" "$t/data/hosts.clean"
if sh "$MODPATH/scripts/init-data.sh" "$MODPATH"; then exit 1; fi
echo 'PASS: incomplete package and unsafe link rejected'
# Mock owner package state, including the installed bytes used for identity checks.
export MOCK="$t/packages"; mkdir -p "$MOCK/app"; echo legacy > "$MOCK/app/base.apk"; echo preview > "$MOCK/preview.apk"
sed -i "s|/data/app/|$MOCK/|g;s|^OLD=.*|OLD=$(sha256sum "$MOCK/app/base.apk" | cut -d' ' -f1)|;s|^RC=.*|RC=$(sha256sum "$MOCK/preview.apk" | cut -d' ' -f1)|" "$MODPATH/scripts/install-apk.sh"
cat > "$t/mock/pm" <<'PM'
#!/bin/sh
case "$1" in
 path) file="$MOCK/app/base.apk"; [ "$4" = com.noad.preview ] && file="$MOCK/preview.apk"; [ ! -s "$file" ] || echo "package:$file";;
 list) echo 'UserInfo{0:Owner:13}';;
 install) cat > "$MOCK/new"; if [ -f "$MOCK/app/base.apk" ]; then echo INSTALL_FAILED_UPDATE_INCOMPATIBLE; exit 1; fi
 if [ -e "$MOCK/fail" ] && ! grep -qx legacy "$MOCK/new"; then exit 1; fi
 cp "$MOCK/new" "$MOCK/app/base.apk";;
 uninstall) [ "$2 $3" = '--user 0' ] || exit 1; echo "$4" >> "$MOCK/removed"; case "$4" in com.noad.app) rm "$MOCK/app/base.apk";; com.noad.preview) rm "$MOCK/preview.apk";; *) exit 1;; esac;;
esac
PM
printf '#!/bin/sh\necho versionCode=$(cat "$MODPATH/app/versionCode")\n' > "$t/mock/dumpsys"
printf '#!/bin/sh\necho 1\n' > "$t/mock/getprop"
chmod +x "$t/mock/"*
migrate(){ PATH="$t/mock:$PATH" sh "$MODPATH/scripts/install-apk.sh" "$MODPATH"; }
echo unknown > "$MOCK/app/base.apk"; if migrate; then exit 1; fi
[ ! -e "$MOCK/removed" ]; echo legacy > "$MOCK/app/base.apk"; touch "$MOCK/fail"
if migrate; then exit 1; fi
grep -qx legacy "$MOCK/app/base.apk"; [ -f "$MOCK/preview.apk" ]
rm "$MOCK/fail" "$MOCK/removed" "$t/data/state/apk-migration-155"
migrate; migrate; cmp "$MOCK/app/base.apk" "$MODPATH/app/NoAd.apk"
[ "$(cat "$MOCK/removed")" = $'com.noad.app\ncom.noad.preview' ]; [ ! -e "$MOCK/preview.apk" ]
rm "$MOCK/app/base.apk"; migrate; cmp "$MOCK/app/base.apk" "$MODPATH/app/NoAd.apk"
echo 'PASS: unknown APK preserved, rollback, signing migration, preview cleanup, reboot and fresh installation'
sed -n '/^hosts_mount_kind() {/,/^apply_hosts() {/p'  module/scripts/mounts.sh | sed '/^apply_hosts() {/d;s|/proc/self/mountinfo|"$t/info"|' > "$t/switch"
. "$t/switch"
DATA=/data/adb/noad
log(){ :; }; devino(){ cat "$1"; }; mount(){ echo m >> "$t/ops"; cat "$2" > "$3"; }; umount(){ echo u >> "$t/ops"; }
echo src > "$t/src"; echo old > "$t/dst"
echo '1 2 3 /other/hosts /system/etc/hosts' | sed "s|/system/etc/hosts|$t/dst|" > "$t/info"
if switch_hosts "$t/src" "$t/dst"; then exit 1; fi
[ ! -e "$t/ops" ]; echo "1 2 3 /adb/noad/hosts $t/dst" > "$t/info"
switch_hosts "$t/src" "$t/dst"; switch_hosts "$t/src" "$t/dst"
[ "$(tr -d '\n' < "$t/ops")" = um ]; echo 'PASS: foreign bind protected; switch idempotent'
# Android mountinfo appends //deleted when a bind source is replaced by rename.
for root in /adb/noad/hosts /adb/noad/hosts.clean /data/adb/noad/hosts /data/adb/noad/hosts.clean; do
  : > "$t/ops"; echo stale > "$t/dst"
  echo "15942 28 254:40 $root//deleted $t/dst rw shared:57 - f2fs /dev/block/dm-40 rw" > "$t/info"
  switch_hosts "$t/src" "$t/dst" || { echo "FAIL: $root//deleted"; exit 1; }
  switch_hosts "$t/src" "$t/dst"
  [ "$(tr -d '\n' < "$t/ops")" = um ]
done
echo 'PASS: replaced NoAd bind refreshed exactly once'
: > "$t/ops"; echo stale > "$t/dst"
for root in /adb/other/hosts//deleted /adb/noad/hosts.bak//deleted /adb/noad/hosts//deleted/extra; do
  echo "1 2 3 $root $t/dst" > "$t/info"
  if switch_hosts "$t/src" "$t/dst"; then exit 1; fi
done
echo "2 3 4 /adb/noad/hosts//deleted $t/dst" >> "$t/info"
if switch_hosts "$t/src" "$t/dst"; then exit 1; fi
[ ! -s "$t/ops" ]; echo 'PASS: foreign, near-match and stacked mounts untouched'
if detach_hosts "$t/dst" cleanup; then exit 1; fi
echo "1 2 3 /other/hosts $t/dst" > "$t/info"
detach_hosts "$t/dst" cleanup
[ ! -s "$t/ops" ]
echo "1 2 3 /adb/noad/hosts//deleted $t/dst" > "$t/info"
detach_hosts "$t/dst" cleanup
[ "$(cat "$t/ops")" = u ]
: > "$t/ops"; : > "$t/info"
if switch_hosts "$t/src" "$t/dst"; then exit 1; fi
[ ! -s "$t/ops" ]
echo '1 2 3 / / rw' > "$t/info"
switch_hosts "$t/src" "$t/dst"
[ "$(cat "$t/ops")" = m ]
echo 'PASS: cleanup, unreadable state and initial bind'
sed -n '/^hosts_enabled() {/,/^}/p' module/scripts/mounts.sh > "$t/settings"
. "$t/settings"; CFG="$t/config"
printf 'enabled=1\nhosts_enabled=1\n' > "$CFG"; hosts_enabled
echo 'enabled=0' >> "$CFG"; if hosts_enabled; then exit 1; fi
rm "$CFG"; if hosts_enabled; then exit 1; fi
echo 'PASS: config, last setting wins and missing config defaults to clean'
