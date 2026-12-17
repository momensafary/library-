#!/bin/sh
# KUAL action: report daemon / WAF / install state to the e-ink status line.
. "$(dirname -- "$0")/kual_lib.sh"
kual_init
if ! kual_installed; then
    _state="not installed — tap Install Library"
else
    if pkg_daemon_up; then
        _app=$(lipc-get-prop com.lab126.appmgrd activeApp 2>/dev/null)
        if [ "$_app" = "$APP_ID" ]; then
            _state="running (WAF active)"
        else
            _state="daemon up"
        fi
    else
        _state="installed, daemon down — tap Restart daemon"
    fi
fi
echo "library: $_state"
kual_msg "$_state"
