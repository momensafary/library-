#!/bin/sh
# Builds the Kindle (ARM hard-float) daemon. Named librarybuild.sh so it never collides with another
# app's build.sh when several zips are unpacked into the same /mnt/us/source/ folder.
# Also makes library-kual.zip (the folder to unzip into /mnt/us/extensions/) when `zip` is installed.
# Needs Go >= 1.21 and nothing else. Run from anywhere:   sh source/librarybuild.sh
set -e
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
mkdir -p "$root/extensions/library/library/sbin"
cd "$here/libraryd"
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o "$root/extensions/library/library/sbin/libraryd" .
echo "built $root/extensions/library/library/sbin/libraryd"
if command -v zip >/dev/null 2>&1; then
    rm -f "$root/library-kual.zip"
    (cd "$root/extensions" && zip -qr "$root/library-kual.zip" library)
    echo "built $root/library-kual.zip  (unzip into /mnt/us/extensions/ on the Kindle)"
fi
