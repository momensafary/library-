#!/bin/sh
# KUAL action: restart the libraryd daemon (re-reads config.json, clears stuck
# state). Leaves the WAF registered; reopen library from the menu to reattach.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
[ -x "$DEST/scripts/stop.sh" ] && "$DEST/scripts/stop.sh" || true
sleep 1
[ -x "$DEST/scripts/start.sh" ] && "$DEST/scripts/start.sh" || true
kual_msg "daemon restarted"
