"""End-to-end check of the running order: the section clock against the stage countdown.
Usage: go build -o /tmp/srv . && python3 test/section_test.py /tmp/srv [chrome path]
Needs: pip install playwright. Screenshots go to test/out/."""
import json, os, subprocess, sys, tempfile, time
from datetime import datetime, timedelta
from playwright.sync_api import sync_playwright, expect

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'out'); os.makedirs(OUT, exist_ok=True)
CHROME = sys.argv[2] if len(sys.argv) > 2 else None
PLAN = [('Song set 1', 960, 1040), ('Welcome', 180, 165), ('Tithes & Offering', 180, 191), ('News', 85, 91), ('Preaching', 1800, 760),
        ('Pray', 0, None), ('Altar Call with a very long name for a phone', 300, None), ('Close Service', 60, None)]

# A service that has been going a while, with 2 minutes added to Preaching.
home = tempfile.mkdtemp(); os.mkdir(os.path.join(home, 'log'))
now = datetime.now().astimezone(); at = begin = now - timedelta(seconds=sum(t or 0 for *_, t in PLAN))
iso = lambda t: t.isoformat(); sid = begin.strftime('%Y-%m-%d-%H%M%S')
taps = [{'t': iso(begin), 'do': 'open'}]; cues = []
for i, (label, sec, took) in enumerate(PLAN):
    cues.append({'id': str(i), 'label': label, 'kind': 'length', 'seconds': sec, 'plan': True, 'from': {'label': label, 'seconds': sec}})
    if took:
        taps.append({'t': iso(at), 'do': 'start', 'cue': str(i), 'label': label, 'set': sec, 'planned': sec}); last = at; at += timedelta(seconds=took)
taps.append({'t': iso(now), 'do': 'adjust', 'by': 120})
open(os.path.join(home, 'log', sid + '.jsonl'), 'w').write('\n'.join(map(json.dumps, taps)) + '\n')
json.dump({'Log': {'ID': sid, 'Last': iso(now)}, 'Timer': {'cue': '4', 'kind': 'length', 'label': 'Preaching', 'end': iso(last + timedelta(seconds=1920))},
           'Section': {'cue': '4', 'label': 'Preaching', 'start': iso(last), 'planned': 1800}, 'Cues': cues, 'Settings': {'height': 30}}, open(os.path.join(home, 'state.json'), 'w'))

server = subprocess.Popen([sys.argv[1], os.path.join(home, 'state.json')], stdout=subprocess.PIPE, text=True)
url = f'http://localhost:{server.stdout.readline().strip()}'
try:
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path=CHROME, args=['--no-sandbox', '--no-proxy-server'])
        pg = b.new_page(viewport={'width': 375, 'height': 720}, device_scale_factor=2, has_touch=True)
        errors = []; pg.on('pageerror', lambda e: errors.append(str(e)))
        shot = lambda n: (time.sleep(.6), pg.screenshot(path=f'{OUT}/s{n}.png'))
        secs = lambda sel: sum(int(x) * 60 ** i for i, x in enumerate(reversed(pg.inner_text(sel).split(' ')[0].rstrip(',').split(':'))))
        text = lambda sel, t: expect(pg.locator(sel)).to_have_text(t)
        row = lambda name: pg.locator('#list li', has=pg.locator('.play b', has_text=name)).locator('.play span')
        pg.goto(url); text('#label', 'Preaching'); assert 760 <= secs('#sec') <= 766 and pg.inner_text('#sec').endswith('of 30:00'), pg.inner_text('#sec')
        for name, says in [('Song set 1', '1:20 over'), ('Welcome', 'On time'), ('News', 'On time'), ('Pray', 'No length'), ('Close Service', '1 min')]:
            expect(row(name)).to_have_text(says)
        text('#next', 'Next: PrayNo length'); shot(1)

        # Whatever happens on stage, the section clock keeps going.
        was = secs('#sec'); t0 = time.time()
        pg.click('#pause'); text('#note', 'Stage countdown, paused'); c = pg.inner_text('#clock'); shot(2); time.sleep(1); assert pg.inner_text('#clock') == c
        pg.click('text="+1 min"'); pg.click('#clear'); text('#clock', 'Stage clear'); shot(3); pg.click('#show'); text('#note', 'Stage countdown, paused'); pg.click('#pause')
        assert abs(secs('#sec') - was - (time.time() - t0)) < 1.5, (was, secs('#sec'), time.time() - t0)

        # The section clock's own menu. The stage carries on through a pause.
        expect(pg.locator('#secMenu')).to_be_hidden(); pg.click('#secBtn'); expect(pg.locator('#secMenu button:visible')).to_have_count(3); shot(8)
        pg.click('#hold'); expect(pg.locator('#secHint')).to_contain_text('Paused'); text('#toastText', 'Section time paused'); expect(pg.locator('#secMenu button:visible')).to_have_count(1)
        w = secs('#sec'); c = pg.inner_text('#clock'); time.sleep(1.3); assert secs('#sec') == w and pg.inner_text('#clock') != c; shot(9)
        pg.click('#undo'); expect(pg.locator('#secHint')).to_contain_text('Section time'); assert abs(secs('#sec') - was - (time.time() - t0)) < 1.5, 'undo lost time'
        pg.click('#secBtn'); pg.click('#hold'); expect(pg.locator('#secHint')).to_contain_text('Paused'); w = secs('#sec'); time.sleep(1); pg.click('#hold'); expect(pg.locator('#secHint')).to_contain_text('Section time'); assert secs('#sec') - w < 2
        pg.click('#secBtn'); pg.click('#again'); expect(pg.locator('#toastText')).to_contain_text('back to 0:00'); assert secs('#sec') < 2; pg.click('#undo'); expect(pg.locator('#toast')).to_be_hidden(); assert secs('#sec') >= w
        n = pg.locator('.done').count(); pg.click('#secBtn'); pg.click('#drop'); expect(pg.locator('#live')).to_be_hidden(); text('#toastText', 'Section cleared'); expect(pg.locator('#next')).to_contain_text('Next: Preaching'); expect(pg.locator('#end')).to_be_visible(); assert pg.locator('.done').count() == n; shot(10)
        pg.click('#undo'); text('#label', 'Preaching'); assert secs('#sec') >= w

        # On to one with no length, and back with Undo as if it never happened.
        was = secs('#sec'); t0 = time.time()
        pg.click('#next'); text('#label', 'Pray'); text('#note', 'This section has no countdown'); expect(row('Preaching')).to_contain_text('under'); shot(4)
        text('#toastText', 'Moved to Pray'); pg.click('#undo'); text('#label', 'Preaching'); assert abs(secs('#sec') - was - (time.time() - t0)) < 1.5
        pg.click('#next'); text('#label', 'Pray'); pg.click('#setLen'); pg.fill('#mins', '2'); pg.click('#save'); text('#note', 'Stage countdown'); assert pg.inner_text('#clock') in ('02:00', '01:59')

        # A second phone shows the same, and deleting the timer going on now leaves it running.
        two = b.new_page(viewport={'width': 320, 'height': 568}); two.goto(url); expect(two.locator('#label')).to_have_text('Pray')
        pg.click('#next'); expect(two.locator('#label')).to_contain_text('Altar Call'); time.sleep(.6); two.screenshot(path=f'{OUT}/s5.png'); two.click('#secBtn'); assert two.eval_on_selector_all('#live button', 'x=>x.every(b=>b.scrollWidth<=b.clientWidth)')
        assert two.evaluate('document.documentElement.scrollWidth') <= 320
        pg.click('#penNow'); pg.click('#del'); expect(pg.locator('#editor')).to_be_hidden(); expect(pg.locator('#label')).to_contain_text('Altar Call'); expect(pg.locator('#penNow')).to_be_hidden()
        pg.click('#undo'); expect(pg.locator('#penNow')).to_be_visible()

        bg = lambda: pg.evaluate("getComputedStyle(document.getElementById('bar')).backgroundColor")
        expect(pg.locator('#bar')).to_have_class('soon'); assert bg() == 'rgb(0, 80, 180)'; shot(11); pg.click('text="+1 min"'); expect(pg.locator('#bar')).to_have_class(''); assert bg() == 'rgb(0, 110, 50)'; pg.click('text="−1 min"')
        pg.click('#next'); text('#label', 'Close Service'); text('#next', 'End service'); expect(pg.locator('#end')).to_be_hidden(); shot(6)
        pg.click('#next'); expect(pg.locator('#live')).to_be_hidden(); expect(pg.locator('#foot')).to_be_hidden(); expect(pg.locator('.done')).to_have_count(6); shot(7)  # Pray and Close were only up for a moment
        pg.click('#report'); expect(pg.locator('.seg')).to_have_count(6); expect(pg.locator('#recText')).to_have_text('Not recording')
        assert not errors, errors
        print('ok')
finally:
    server.kill()
