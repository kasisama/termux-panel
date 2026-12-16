#!/system/bin/sh
set -eu
B=/data/adb/magisk/busybox
R=/data/local/a9server/rootfs
base=/sys/class/power_supply/battery
target="$R$base"
mkdir -p "$target"
for node in capacity temp status type; do
    [ -r "$base/$node" ] || exit 1
    if grep -Fq " $target/$node " /proc/self/mountinfo; then continue; fi
    touch "$target/$node"
    "$B" mount -o bind "$base/$node" "$target/$node"
    "$B" mount -o remount,bind,ro "$base/$node" "$target/$node"
done
