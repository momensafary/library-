#!/bin/sh
# KUAL action: stop library and remove /mnt/us/library. Mirrors `kpm uninstall`.
# Pass "upgrade" as params (menu.json: "params":"upgrade") to keep var/ and
# episodes/ across a reinstall, exactly like a KPM upgrade.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
cd -- "$EXT_ROOT" || exit 1
pkg_uninstall "${1:-}"
kual_msg "uninstalled ($DEST)"
