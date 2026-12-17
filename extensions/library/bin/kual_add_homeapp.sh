#!/bin/sh
# KUAL action: install the library Home-screen launcher document. Copies the
# extension's scriptlets/library.sh to /mnt/us/documents/library.sh (what pkg_install
# also does via pkg_copy_scriptlet). Use this to re-add the Home-screen icon
# after Remove, or if the document was deleted. Requires sh_integration
# (KindleModding) on the device so .sh documents run from the library.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
cd -- "$EXT_ROOT" || { kual_msg "cannot cd to extension root"; exit 1; }
_doc="/mnt/us/documents/${PKG_ID}.sh"
if [ -f "./scriptlets/${PKG_ID}.sh" ]; then
    [ -f "$_doc" ] && { rm -f "$_doc"; sleep 1; }
    cp -a "./scriptlets/${PKG_ID}.sh" "$_doc"
    chmod 755 "$_doc"
    kual_msg "home launcher added — tap library on the Home screen"
else
    kual_msg "scriptlet missing — reinstall the extension"
fi
