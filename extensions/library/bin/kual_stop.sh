#!/bin/sh
# KUAL action: stop libraryd and tear down the WAF registration, without touching
# DEST files. Mirrors the stop step of `kpm uninstall`.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
[ -x "$DEST/scripts/stop.sh" ] && "$DEST/scripts/stop.sh" || true
[ -x "$DEST/scripts/unregister-waf.sh" ] && "$DEST/scripts/unregister-waf.sh" || true
kual_msg "stopped"
