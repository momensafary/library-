#!/bin/sh
# KUAL action: open the Library WAF, optionally straight on one screen:
#   kual_launch.sh [home|picker|search|recommended|popular|mybooks|downloads|settings] [zlib|anna|<source id>]
# It first writes data/open.json, which the page reads, then does what `kpm launch` does:
# register the WAF, make sure the daemon is up, hand the screen to appmgrd.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init

if ! kual_installed; then
    cd -- "$EXT_ROOT" || exit 1
    pkg_install || { kual_msg "install failed - see $DEST/var/start_log.txt"; exit 1; }
    cd /
fi

mkdir -p "$DEST/data"
printf '{"view":"%s","src":"%s","ts":%s}' "${1:-home}" "${2:-}" "$(date +%s)" >"$DEST/data/open.json" 2>/dev/null

_log=$DEST/var/launch_log.txt
kual_msg "launching"
setsid sh -c ". \"$EXT_ROOT/common/pkg-lib.sh\"; . \"$EXT_ROOT/pkg.env\"; pkg_launch" \
    </dev/null >>"$_log" 2>&1 &
wait $! 2>/dev/null || true

_i=0
while [ "$_i" -lt 15 ]; do
    [ "$(lipc-get-prop com.lab126.appmgrd activeApp 2>/dev/null)" = "$APP_ID" ] && break
    sleep 1
    _i=$((_i + 1))
done
