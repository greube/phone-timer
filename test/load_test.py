"""End-to-end check of loading a service run PDF on the phone page.
Usage: go build -o /tmp/srv . && python3 test/load_test.py /tmp/srv [chrome path] [another.pdf]
Needs: pip install playwright. Screenshots go to test/out/. With another.pdf, only prints what it reads from it."""
import os, socket, subprocess, sys
from playwright.sync_api import sync_playwright, expect

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, 'out')
os.makedirs(OUT, exist_ok=True)
CHROME = sys.argv[2] if len(sys.argv) > 2 else None
OTHER = sys.argv[3] if len(sys.argv) > 3 else None

def lan_ip():  # phones never use localhost, and browsers treat it differently
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        s.connect(('8.8.8.8', 80)); return s.getsockname()[0]
    except OSError:
        return 'localhost'

server = subprocess.Popen([sys.argv[1]], stdout=subprocess.PIPE, text=True)
url = f'http://{lan_ip()}:{server.stdout.readline().strip()}'
try:
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path=CHROME, args=['--no-sandbox', '--no-proxy-server'])
        sheet = os.path.join(OUT, 'runsheet.pdf')
        maker = b.new_page(); maker.goto('file://' + os.path.join(HERE, 'runsheet.html')); maker.pdf(path=sheet, landscape=True)
        pg = b.new_page(viewport={'width': 375, 'height': 720}, device_scale_factor=2, has_touch=True)
        errors = []
        pg.on('pageerror', lambda e: errors.append(str(e)))
        pg.goto(url)
        rows = lambda sel: [t.split('\n') for t in pg.locator(sel).all_inner_texts()]
        def pick(f):
            pg.click('#add'); pg.set_input_files('#file', f); expect(pg.locator('#loader')).to_be_visible()

        if OTHER:
            pick(OTHER); pg.screenshot(path=f'{OUT}/other.png')
            print(pg.inner_text('#loadTitle'))
            for r, i in zip(rows('#found li'), pg.evaluate('run')): print('  ', i['at'], r)
            print(pg.evaluate('sheet'))
            sys.exit()

        want = [['Background Music', 'Until 10:00 am'], ['Song set 1', 'First Song · Second Song · Third Song', '16 min'], ['Tithes & Offering', '3 min'],
                ['News', '1:25 min'], ['Pray', 'No length'], ['Preaching', '30 min'], ['Pre-Lunch', '65 min'],
                ['Solo', '7 min'], ['Offering', '1 min'], ['Song set 2', 'Fourth Song · Fifth Song', '16:30 min']]
        pg.click('#add'); pg.screenshot(path=f'{OUT}/l1.png'); pg.fill('#name', 'Mine'); pg.click('#save')
        expect(pg.locator('.play')).to_have_count(1)
        pick(sheet); pg.screenshot(path=f'{OUT}/l2.png')
        assert rows('#found li') == want, rows('#found li')
        assert pg.evaluate('sheet') == {'date': '2026-12-27', 'at': '10:00:00', 'name': 'Sunday AM (Clayton)'}, pg.evaluate('sheet')
        assert [i['at'] for i in pg.evaluate('run')][-1] == '12:03:25'
        pg.click('#loadNo'); expect(pg.locator('.play')).to_have_count(1)
        pick(sheet); pg.click('#loadGo'); expect(pg.locator('#loader')).to_be_hidden()
        expect(pg.locator('.play')).to_have_count(11); pg.screenshot(path=f'{OUT}/l3.png')
        assert rows('.play') == [['Mine', '10 min']] + want, rows('.play')

        # Lengths with seconds survive a save, and step by a minute.
        pg.click('[aria-label="Edit News"]'); expect(pg.locator('#mins')).to_have_value('1:25'); expect(pg.locator('#pick')).to_be_hidden()
        pg.click('#more'); expect(pg.locator('#mins')).to_have_value('2:25'); pg.click('#less'); pg.click('#less'); expect(pg.locator('#mins')).to_have_value('1')
        pg.fill('#mins', '1:25'); pg.click('#save'); expect(pg.locator('#editor')).to_be_hidden()
        pg.click('text=News'); expect(pg.locator('#clock')).to_have_text('01:25')
        pg.click('text="+1 min"'); expect(pg.locator('#clock')).to_have_text('02:24')

        # An item with no length can be given one, or stay without.
        pg.click('[aria-label="Edit Pray"]'); expect(pg.locator('#mins')).to_have_value('')
        pg.screenshot(path=f'{OUT}/l4.png'); pg.click('#save'); expect(pg.locator('#editor')).to_be_hidden()
        assert ['Pray', 'No length'] in rows('.play') and pg.inner_text('#label') == 'News'
        pg.click('[aria-label="Edit Pray"]'); pg.click('#more'); expect(pg.locator('#mins')).to_have_value('1'); pg.click('#save')
        expect(pg.locator('#editor')).to_be_hidden()

        # Loading again adds the plan's version beside the edited one, and leaves the countdown alone.
        pick(sheet); pg.click('#loadGo'); expect(pg.locator('#list li')).to_have_count(12)
        assert pg.inner_text('#label') == 'News'
        assert sorted(r[1] for r in rows('.play') if r[0] == 'Pray') == ['1 min', 'No length']

        pick(os.path.join(HERE, 'phone_test.py')); assert pg.inner_text('#loadTitle') == "Couldn't read that file"
        pg.screenshot(path=f'{OUT}/l5.png'); pg.click('#loadNo'); expect(pg.locator('#list li')).to_have_count(12)
        assert not errors, errors
        print('ok')
finally:
    server.kill()
