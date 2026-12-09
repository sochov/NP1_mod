#!/bin/sh
# Keep the owner's update settings, key and binary backups for recovery.
set -eu
BASE=/overlay/owner-apps/np1-control
UNITS=/etc/systemd/system
OWNER_WANTS=$UNITS/np1-owner-recovery.service.wants
python3 "$(dirname "$0")/postboot.py" remove-update
if test -f "$UNITS/np1-control-update.service"; then
    systemctl disable --now np1-control-update.service np1-control-update-recover.service
    rm -f "$UNITS/np1-control-update.service" "$UNITS/np1-control-update-recover.service" "$BASE/bin/ncc-updater"
fi
for unit in np1-control-update.service np1-control-update-recover.service; do
    link=$OWNER_WANTS/$unit
    if test -L "$link"; then
        test "$(readlink "$link")" = "$UNITS/$unit"
        rm "$link"
    fi
done
systemctl daemon-reload
