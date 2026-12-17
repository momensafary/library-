#!/bin/sh
# KUAL action: remove the library Home-screen launcher document. Leaves library
# itself installed at /mnt/us/library; launch via KUAL -> Open Library instead.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
_doc="/mnt/us/documents/${PKG_ID}.sh"
if [ -f "$_doc" ]; then
    rm -f "$_doc"
    kual_msg "home launcher removed — use Open Library"
else
    kual_msg "no home launcher to remove"
fi
