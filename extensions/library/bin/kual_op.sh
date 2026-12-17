#!/bin/sh
# KUAL action: send one command to the running daemon (e.g. discover) and show the answer.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
if ! kual_installed; then kual_msg "not installed - tap Install Library"; exit 0; fi
pkg_daemon_up || "$DEST/scripts/start.sh" || true
_r=$("$DEST/sbin/$DAEMON" -port "${PORT:-8744}" -send "op=${1:-touch}" 2>&1)
kual_msg "${1:-touch}: $_r (open Library to see the result)"
