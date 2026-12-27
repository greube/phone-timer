#!/bin/bash
# Optional: run the Windows exe on Linux over a picture of the display.
# Usage: test/wine_test.sh BackstageTimer.exe display.png   (needs wine64, xvfb, imagemagick, curl)
# A clean environment matters: MALLOC_* variables made wine crash with "free(): invalid pointer".
if [ -z "$INNER" ]; then
  exec env -i INNER=1 HOME="$HOME" PATH="$PATH" xvfb-run -a -s "-screen 0 1920x1080x24" bash "$0" "$(realpath "$1")" "$(realpath "$2")"
fi
export WINEDEBUG=-all WINEPREFIX=/tmp/backstage-wine
W=/usr/lib/wine/wine64; WS=/usr/lib/wine/wineserver64
p(){ curl -s -o /dev/null -w "$1 %{http_code}\n" -H 'Content-Type: application/json' -d "$2" localhost/api/$1; }
display -window root "$2"
"$W" "$1" -quiet &
for i in $(seq 60); do curl -s -o /dev/null localhost/api/state && break; sleep .5; done
p save '{"id":"w","kind":"length","minutes":20,"label":"Worship","index":-1}'
p start '{"id":"w"}'; sleep 3
import -window root /tmp/backstage-wine.png; echo "screenshot: /tmp/backstage-wine.png"
curl -s localhost/api/state; "$WS" -k
