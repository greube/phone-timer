#!/bin/bash
# Usage: test/speed_test.sh BackstageTimer.exe [python]
if [ -z "$INNER" ]; then
  exec env -i INNER=1 HOME="$HOME" PATH="$PATH" xvfb-run -a -s "-screen 0 1920x1080x24" bash "$0" "$(realpath "$1")" "${2:-python3}"
fi
export WINEDEBUG=-all WINEPREFIX=/tmp/backstage-wine
/usr/lib/wine/wine64 "$1" -quiet &
for i in $(seq 60); do curl -s -o /dev/null localhost/api/state && break; sleep .5; done
"$2" "$(dirname "$0")/speed_test.py"
curl -s localhost/timing
/usr/lib/wine/wineserver64 -k
