#!/bin/sh
# KUAL action: install / update Library to /mnt/us/library (DEST). Mirrors `kpm install`.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
cd -- "$EXT_ROOT" || { kual_msg "cannot cd to extension root"; exit 1; }
if [ ! -f "./library/sbin/libraryd" ]; then
    kual_msg "daemon missing: use the built library-kual.zip (see README)"
    exit 1
fi
# Coming from the old "zlibrary" 0.1.x: stop its daemon and carry the settings (account, sources) over.
if [ -d /mnt/us/zlibrary ] && [ ! -d "$DEST" ]; then
    pkill zlibraryd 2>/dev/null
    mkdir -p "$DEST/var"
    cp /mnt/us/zlibrary/var/settings.json "$DEST/var/" 2>/dev/null
    cp /mnt/us/zlibrary/var/library_credentials.json "$DEST/var/" 2>/dev/null
    cp /mnt/us/zlibrary/var/zlibrary_credentials.json "$DEST/var/library_credentials.json" 2>/dev/null
fi
pkg_install
kual_msg "installed to $DEST"
