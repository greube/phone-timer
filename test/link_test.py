"""End-to-end check of one PC showing the bar for another.
Usage: go build -o /tmp/srv . && python3 test/link_test.py /tmp/srv [chrome path]
Needs: pip install playwright. Screenshots go to test/out/."""
import os, subprocess, sys, tempfile, time
from playwright.sync_api import sync_playwright, expect

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'out'); os.makedirs(OUT, exist_ok=True)
def run():
    s = subprocess.Popen([sys.argv[1], os.path.join(tempfile.mkdtemp(), 'state.json')], stdout=subprocess.PIPE, text=True)
    return s, 'http://localhost:' + s.stdout.readline().strip()
(hub, main), (stage, back) = run(), run()
try:
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path=sys.argv[2] if len(sys.argv) > 2 else None, args=['--no-sandbox', '--no-proxy-server'])
        errors = []
        def page(w, h, scale=2):
            g = b.new_page(viewport={'width': w, 'height': h}, device_scale_factor=scale, has_touch=True); g.on('pageerror', lambda e: errors.append(str(e))); return g
        pc, pg = page(900, 640, 1), page(375, 720)
        pg.goto(back); expect(pg.locator('#head')).to_have_text('Timers')  # a phone still on the old address
        pc.goto(back + '/link'); pc.fill('#address', 'localhost:1'); pc.click('#on'); expect(pc.locator('#now')).to_contain_text("Couldn't find EastTimers"); pc.screenshot(path=f'{OUT}/k1.png')
        pc.fill('#address', back); pc.click('#on'); expect(pc.locator('#now')).to_contain_text("That's this PC")
        pc.fill('#address', main); pc.click('#on'); expect(pc.locator('#now')).to_contain_text('Linked.'); expect(pc.locator('#off')).to_be_visible(); pc.screenshot(path=f'{OUT}/k2.png')
        pg.wait_for_url(main + '/', timeout=8000)  # it moves over by itself

        pg.click('#gear'); expect(pg.locator('#where')).to_contain_text('connected'); expect(pg.locator('#where')).not_to_contain_text('not'); pg.screenshot(path=f'{OUT}/k3.png'); pg.click('#done')
        pg.click('#add'); pg.fill('#name', 'Preaching'); pg.click('#save'); pg.click('.play'); expect(pg.locator('#label')).to_have_text('Preaching'); expect(pg.locator('#cut')).to_be_hidden()

        stage.terminate(); expect(pg.locator('#cut')).to_be_visible(timeout=12000); pg.screenshot(path=f'{OUT}/k4.png')
        pg.click('#gear'); expect(pg.locator('#where')).to_contain_text('not connected')
        assert not errors, errors
        print('ok')
finally:
    hub.terminate(); stage.terminate()
