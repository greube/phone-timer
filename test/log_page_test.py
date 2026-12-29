"""End-to-end check of the service log page and the login messages.
Usage: go build -o /tmp/srv . && python3 test/log_page_test.py /tmp/srv [chrome path]
Needs: pip install playwright. Screenshots go to test/out/."""
import json, os, subprocess, sys, tempfile, time
from playwright.sync_api import sync_playwright, expect

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, 'out'); os.makedirs(OUT, exist_ok=True)
CHROME = sys.argv[2] if len(sys.argv) > 2 else None
home = tempfile.mkdtemp(); os.mkdir(os.path.join(home, 'log'))

def tap(at, do, **k): return json.dumps({'t': f'2026-12-20T{at}+11:00', 'do': do, **k})
def start(at, label, planned, now=None): return tap(at, 'start', cue=label, label=label, planned=planned, set=now or planned)
sheet = {'name': 'Sunday AM (Clayton)', 'date': '2026-12-20', 'at': '10:00:00', 'items': [
    {'label': l, 'seconds': s, 'at': a} for l, s, a in [('Background Music', 600, '09:50:00'), ('Song set 1', 960, '10:00:00'),
    ('Welcome', 180, '10:16:00'), ('Tithes & Offering', 180, '10:19:00'), ('Preaching', 1800, '10:22:00'), ('Altar Call', 300, '10:52:00'), ('Close Service', 60, '10:57:00')]]}
open(os.path.join(home, 'log', '2026-12-20-095000.jsonl'), 'w').write('\n'.join([
    tap('09:50:00', 'open', sheet=sheet), start('09:50:00', 'Background Music', 600), start('10:00:04', 'Song set 1', 960),
    start('10:17:24', 'Welcome', 180), start('10:20:09', 'Preaching', 1800), start('10:20:15', 'Tithes & Offering', 180), start('10:23:20', 'Preaching', 1800),
    tap('10:50:10', 'adjust', by=60), tap('10:50:12', 'adjust', by=60), tap('10:52:00', 'clear'), start('10:52:25', 'Preaching', 1800),
    start('10:58:40', 'Altar Call', 300), tap('11:01:10', 'clear')]) + '\n')

server = subprocess.Popen([sys.argv[1], os.path.join(home, 'state.json')], stdout=subprocess.PIPE, text=True, env={**os.environ, 'TZ': 'Australia/Melbourne'})
url = f'http://localhost:{server.stdout.readline().strip()}'
try:
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path=CHROME, args=['--no-sandbox', '--no-proxy-server'])
        pg = b.new_page(viewport={'width': 375, 'height': 812}, device_scale_factor=2, has_touch=True)
        errors = []; pg.on('pageerror', lambda e: errors.append(str(e)))
        pg.goto(url); pg.wait_for_selector('#empty:visible'); pg.screenshot(path=f'{OUT}/g1.png')
        pg.click('#report'); expect(pg.locator('h1')).to_have_text('Sunday AM (Clayton)')
        expect(pg.locator('#recText')).to_have_text('Not recording'); pg.screenshot(path=f'{OUT}/g2.png', full_page=True)
        def seg(name): return pg.locator('.seg', has=pg.locator('b', has_text=name)).first
        for name, kind, tag, facts in [('Song set 1', 'over', '1:20 over', 'planned 16:00 · took 17:20'), ('Welcome', 'ok', 'On time', 'took 2:45'),
                ('Tithes & Offering', 'ok', 'On time', 'took 3:11'), ('Preaching', 'over', '5:20 over', 'took 35:20'), ('Altar Call', 'under', '2:30 under', 'took 2:30')]:
            assert kind in seg(name).get_attribute('class').split(), name
            assert tag in seg(name).inner_text() and facts in seg(name).inner_text(), seg(name).inner_text()
        assert pg.inner_text('.verdict') == 'Finished 3:10 late' and pg.locator('h2').all_inner_texts() == ['During the service', 'No timer started', 'Before the service', 'What happened']
        with pg.expect_download() as d: pg.click('#pdf')
        d.value.save_as(f'{OUT}/report.pdf')
        assert d.value.suggested_filename == 'Service report 2026-12-20 1000.pdf' and open(f'{OUT}/report.pdf', 'rb').read(5) == b'%PDF-', d.value.suggested_filename

        # Start, use a timer, stop. The page moves to the new report and names are shown as typed.
        pg.click('#go'); expect(pg.locator('#recText')).to_have_text('Recording'); expect(pg.locator('.verdict')).to_have_text('Recording now')
        pg.click('text=Back to timers'); expect(pg.locator('#report')).to_have_text('Service report, recording')
        pg.click('#add'); pg.fill('#name', '<b>Now</b>'); pg.click('#save'); pg.click('.play'); expect(pg.locator('#live')).to_be_visible()
        pg.click('#clear'); expect(pg.locator('#clock')).to_have_text('Stage clear'); a = pg.inner_text('#sec'); time.sleep(1.2); assert pg.inner_text('#sec') != a
        pg.click('#show'); expect(pg.locator('#note')).to_have_text('Stage countdown')
        pg.click('#next'); expect(pg.locator('#toast')).to_contain_text('Service ended'); pg.click('#undo'); expect(pg.locator('#live')).to_be_visible()
        pg.click('#next'); t0 = time.time(); expect(pg.locator('#toast')).to_be_visible(); expect(pg.locator('#toast')).to_be_hidden(timeout=9000)
        assert 4.5 < time.time() - t0 < 5.8, time.time() - t0
        pg.click('.play'); expect(pg.locator('#live')).to_be_visible()
        pg.screenshot(path=f'{OUT}/g5.png'); pg.click('#report'); expect(pg.locator('.seg b')).to_have_text('<b>Now</b>'); expect(pg.locator('.tag')).to_have_text('Now')
        assert pg.locator('option').count() == 3  # a tap after End service is a new one
        pg.screenshot(path=f'{OUT}/g3.png')
        pg.once('dialog', lambda d: d.dismiss()); pg.click('#go'); expect(pg.locator('#recText')).to_have_text('Recording')
        pg.once('dialog', lambda d: d.accept()); pg.click('#go'); expect(pg.locator('#recText')).to_have_text('Not recording')
        expect(pg.locator('#what')).to_contain_text('Report stopped')

        # What a phone uses for its home screen.
        for page in ('/', '/log'):
            pg.goto(url + page)
            assert pg.get_attribute('meta[name=apple-mobile-web-app-title]', 'content') == 'EastTimers'
            icon = pg.request.get(url + pg.get_attribute('link[rel=apple-touch-icon]', 'href')); assert icon.ok and icon.headers['content-type'] == 'image/png'
        m = pg.request.get(url + pg.get_attribute('link[rel=manifest]', 'href')).json()
        assert m['name'] == 'EastTimers' and all(pg.request.get(url + i['src']).ok for i in m['icons'])
        found = b.contexts[0].new_cdp_session(pg).send('Page.getAppManifest'); assert found['data'] and not found['errors'], found

        # A login that has run out says so, and doesn't blame the WiFi.
        pg.goto(url); expect(pg.locator('#live')).to_be_visible()
        sent = []
        pg.route('**/api/state*', lambda r: (sent.append(r.request.headers.get('x-requested-with')), r.fulfill(status=401, body='')))
        expect(pg.locator('#msg')).to_contain_text('Your login has run out', timeout=8000); assert sent[0] == 'XMLHttpRequest'
        pg.screenshot(path=f'{OUT}/g4.png'); pg.unroute('**/api/state*'); pg.click('text=Sign in again'); expect(pg.locator('#msg')).to_be_hidden()
        assert not errors, errors
        print('ok')
finally:
    server.kill()
