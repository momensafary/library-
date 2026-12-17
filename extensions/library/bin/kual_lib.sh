#!/bin/sh
# Shared helpers for the library KUAL action scripts. POSIX sh (Kindle ash).
# Sourced by kual_*.sh — not executed directly.

# Resolve the extension root (the folder holding menu.json). KUAL runs actions
# with cwd = the menu.json dir, but we do not depend on that.
kual_ext_root() {
    _bin=$(dirname -- "$0")
    case "$_bin" in
        /*) ;;
        *)  _bin=$(pwd)/$_bin ;;
    esac
    _root=$(cd -- "$_bin/.." 2>/dev/null && pwd) || _root=/mnt/us/extensions/library
    echo "$_root"
}

# Source pkg-lib.sh + pkg.env and export the variables pkg_install expects.
# Sets EXT_ROOT, SCRIPT_DIR, DEST, DAEMON, LIPC_ID, APP_ID, PKG_ID.
kual_init() {
    EXT_ROOT=$(kual_ext_root)
    export SCRIPT_DIR="$EXT_ROOT"
    . "$EXT_ROOT/common/pkg-lib.sh"
    . "$EXT_ROOT/pkg.env"
    export DEST DAEMON PORT LIPC_ID APP_ID PKG_ID UPSTART_NAME KEEP_ON_UPGRADE
}

# One-line e-ink + log feedback. eips is the Kindle screen-print tool KUAL
# extensions use for transient messages; guarded so it never fails the action.
kual_msg() {
    _msg=$1
    if command -v eips >/dev/null 2>&1; then
        eips 0 0 "library: $_msg                              " 2>/dev/null || true
    fi
    _logdir=${DEST:-/mnt/us/library}/var
    mkdir -p "$_logdir" 2>/dev/null || true
    echo "[$(date)] $$ $_msg" >>"$_logdir/kual.log" 2>/dev/null || true
}

# True if library is installed at DEST (daemon + WAF present).
kual_installed() {
    [ -x "$DEST/sbin/$DAEMON" ] && [ -d "$DEST/waf" ]
}
