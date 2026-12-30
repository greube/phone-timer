"""How quickly the bar and other phones react, measured on the screen itself under wine.
Usage: test/speed_test.sh BackstageTimer.exe   (needs what wine_test.sh needs, and pip install python-xlib)
With BASE set to another PC's phone link, the taps go there instead, to time the bar through a link."""
import json, os, random, time, urllib.request
from Xlib import X, display

root = display.Display().screen().root
def pixels(): return root.get_image(0, 60, 1150, 200, X.ZPixmap, 0xffffffff).data
def call(do, body=None):
    r = urllib.request.Request(os.environ.get('BASE', 'http://localhost') + '/api/' + do, None if body is None else json.dumps(body).encode(), {'Content-Type': 'application/json'})
    return json.load(urllib.request.urlopen(r))
def show(name, ms):
    ms.sort(); print(f'{name:34} typical {ms[len(ms)//2]:6.0f} ms   worst {ms[-1]:6.0f} ms   ({len(ms)} samples)')

for i, label in enumerate(['One', 'Two']):
    call('save', {'id': str(i), 'kind': 'length', 'minutes': 20 + i, 'label': label, 'index': -1})
call('start', {'id': '0'}); time.sleep(2)

tap = []
for n in range(20):
    time.sleep(.3 + random.random() / 3)
    was, t = pixels(), time.time()
    call('adjust', {'seconds': 300 if n % 2 else -300})
    while pixels() == was and time.time() - t < 3: pass
    tap.append((time.time() - t) * 1000)
show('Tap to bar', tap)

call('start', {'id': '0'}); time.sleep(.5)
edge, last, end = [], pixels(), time.time() + 12
while time.time() < end:
    now = pixels()
    if now != last:
        t = time.time(); last = now
        left = call('state')['timer']['left'] + (time.time() - t) * 1000
        edge.append(-left % 1000)
show('Second change, late by', edge)
