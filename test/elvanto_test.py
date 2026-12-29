"""End-to-end check of reading services from Elvanto, against a stand-in with the same page structure.
Usage: go build -o /tmp/srv . && python3 test/elvanto_test.py /tmp/srv /path/to/chrome
Needs: pip install playwright. Screenshots go to test/out/."""
import http.server, json, os, subprocess, sys, tempfile, threading, time
from datetime import date, timedelta
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright, expect

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'out'); os.makedirs(OUT, exist_ok=True)
CHROME = sys.argv[2]
today = date.today(); sundays = [today + timedelta(days=(6 - today.weekday()) % 7 + 7 * i) for i in range(12)]
if sundays[0] == today: sundays = [d + timedelta(days=7) for d in sundays]  # nothing today, so nothing is "on"
long = lambda d: f'{d:%A}, {d.day} {d:%B}, {d.year}'
services = []  # three campuses mixed together, five to a page
for d in sundays:
    for place in ('Clayton', 'Southside', 'Westgate'):
        for at in (['10:00 AM'] if d == sundays[0] else ['9:15 AM', '11:15 AM']):
            services.append((f'id{len(services)}', f'Sunday AM ({place}) {at}', long(d), at, place))
PLAN = [('pre-post', '9:50 AM', '09:00', 'Pre Service'), ('song', '10:00 AM', '05:16', 'New Thing'), ('song', '10:05:16 AM', '04:00', 'Wake Up'), ('song', '10:09:16 AM', '06:00', 'Holy, Holy, Holy'), ('song', '10:15:16 AM', '09:00', 'A Song With Quite A Long Name'), ('', '10:16 AM', '03:00', 'Welcome'),
        ('', '10:19 AM', '01:25', 'Enjoy News'), ('', '10:20:25 AM', '30:00', 'Preaching <b>'), ('song', '10:50:25 AM', '05:16', 'Gratitude'), ('', '10:55:41 AM', '01:00', 'Close Service')]
extra, broken, signed, seen = [], False, False, []

def row(s):
    return f'''<tr class="service-type-1" data-id="{s[0]}"><td class="list-check"></td><td></td><td><div class="row-title"><a href="/admin/services/service/?id={s[0]}">{s[1]}</a></div>
      <small class="links"><a href="/admin/services/service_plan/?id={s[0]}">Plan</a><a href="/admin/services/" data-service-action="live">Live</a></small></td>
      <td>{s[2]}<br>{s[3]}</td><td>{s[4]}</td><td>Sunday AM</td></tr>'''
def item(i):
    k, at, length, name = i; name = name.replace('<', '&lt;')
    cls = f' class="service-item-{k}"' if k else ''
    return f'''<li{cls} data-id="{name}"><button class="delete" onclick="fetch('/DELETED',{{method:'POST'}})">x</button><div class="service-item-time hidden-xs"><a href="/admin/services/service_plan/?t">{at}</a></div>
      <div class="service-item-duration hidden-xs">{length}</div><div class="service-item-content"><a href="/admin/services/service_plan/?e">{name}</a>{'<br><small>C Major - Original Key</small>' if k == 'song' else ''}
      <div class="links"><a href="#">Notes<span class="badge">4</span></a></div></div><div class="service-item-times"><span class="service-item-time"><a>{at}</a></span><div class="service-item-duration">{length}</div></div></li>'''
LIST = '''<div class="elvanto-table has-per-page table-view"><div class="page-controls"><p class="page-count"></p><div class="pagination">
  <a href="/admin/services/" data-page="p"><i class="fa fa-angle-left"></i></a><a href="/admin/services/" data-page="n"><i class="fa fa-angle-right"></i></a></div></div>
  <div class="loading">Loading...</div><table class="table"><thead><tr><th class="select-checkboxes"></th><th></th><th><div class="title">Name</div></th><th><div class="title">Date &amp; Time</div></th><th><div class="title">Location</div></th><th><div class="title">Service Type</div></th></tr></thead><tbody></tbody></table></div>
  <script>const all=%s;let n=0;const [prev,next]=document.querySelectorAll('.pagination a');
  function load(){setTimeout(()=>{document.querySelector('tbody').innerHTML=all.slice(n*5,n*5+5).join('');prev.classList.toggle('disabled',!n);next.classList.toggle('disabled',(n+1)*5>=all.length);},400)}
  next.onclick=e=>{e.preventDefault();n++;load()};load()</script>'''

MENU = '<div class="admin-menu"><a href="/admin/services/">Services</a></div>'
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(s):
        global signed
        p = urlparse(s.path); seen.append(s.path); cookie = ''
        if p.path == '/done': signed = True; return s.go('/admin/')
        if p.path.startswith('/admin') and not signed: return s.go('/login/')
        if p.path == '/login/': body, cls = '<input type=password><script>setTimeout(()=>location="/2fa/",1500)</script>', ''
        elif p.path == '/2fa/': body, cls = '<a class=logo href="/admin/">Logo</a><input name=code><script>setTimeout(()=>location="/done",7000)</script>', 'admin-area'  # no password box, and it looks like the rest
        elif broken: body, cls = '<div class="something-new"></div>', 'admin-area'
        elif p.path == '/admin/services/': body, cls = LIST % json.dumps([row(x) for x in services]).replace('</', '<\\/'), 'admin-area'
        elif p.path == '/admin/services/service_plan/':
            first = p.query == 'id=id0'
            body, cls = f'<div class="service-plan-list service-plan-list-single"><div class="service-list-header"><div class="service-item-time">10:00 AM</div></div><ul class="ui-sortable">{"".join(map(item, PLAN + (extra if first else [])))}</ul></div>', 'admin-area'
        else: body, cls = 'home', 'admin-area'
        s.send_response(200); s.send_header('Content-Type', 'text/html; charset=utf-8'); s.end_headers(); s.wfile.write(f'<html><body class="{cls}">{MENU if signed else ""}{body}</body></html>'.encode())
    def go(s, to): s.send_response(302); s.send_header('Location', to); s.end_headers()
    def do_POST(s): seen.append('POST ' + s.path); s.send_error(400)
    def log_message(s, *a): pass
site = http.server.ThreadingHTTPServer(('127.0.0.1', 0), H); threading.Thread(target=site.serve_forever, daemon=True).start()

home = tempfile.mkdtemp()
server = subprocess.Popen([sys.argv[1], os.path.join(home, 'state.json')], stdout=subprocess.PIPE, text=True, env={**os.environ, 'TEST_BROWSER': CHROME, 'XDG_CACHE_HOME': home})
url = f'http://localhost:{server.stdout.readline().strip()}'
try:
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path=CHROME, args=['--no-sandbox', '--no-proxy-server'])
        errors = []
        def page(w, h, scale=2):
            g = b.new_page(viewport={'width': w, 'height': h}, device_scale_factor=scale, has_touch=True); g.on('pageerror', lambda e: errors.append(str(e))); return g
        pc, pg = page(900, 900, 1), page(375, 720)
        shot = lambda g, n: (time.sleep(.4), g.screenshot(path=f'{OUT}/{n}.png'))
        pg.goto(url); expect(pg.locator('#head')).to_have_text('Timers')
        pc.goto(url + '/elvanto'); pc.fill('#address', 'example.com'); pc.click('#on'); expect(pc.locator('#now')).to_contain_text('should look like')
        expect(pc.locator('#place')).to_have_value('Clayton')
        pc.fill('#address', f'127.0.0.1:{site.server_port}'); pc.click('#on')
        expect(pc.locator('#now')).to_contain_text('Sign in to Elvanto', timeout=15000); shot(pc, 'e1')
        before = len([x for x in seen if x.startswith('/login') or x.startswith('/2fa')])
        expect(pg.locator('#stuck')).to_contain_text('needs somebody to sign in')
        expect(pc.locator('#now')).to_contain_text('Connected', timeout=50000); shot(pc, 'e2')
        assert len([x for x in seen if x.startswith('/2fa')]) == 1, 'the sign-in was disturbed'
        i = seen.index('/2fa/'); assert [x for x in seen[i + 1:] if x != '/favicon.ico'][0] == '/done', seen[i:i + 4]
        want = [f'{d:%a}' for d in sundays[:4]]
        state = lambda: pg.evaluate("fetch('/api/state').then(r=>r.json())")
        got = state()['services']; assert len(got) == 7 and all('Clayton' in v['name'] for v in got), got

        # The phone opens on the next service, with its plan.
        expect(pg.locator('#stuck')).to_be_hidden(); expect(pg.locator('#head')).to_contain_text('10:00 am')
        names = lambda: pg.locator('.play b').all_inner_texts()
        assert names() == ['Pre Service', 'Song set 1', 'Welcome', 'Enjoy News', 'Preaching <b>', 'Gratitude', 'Close Service'], names()
        expect(pg.locator('.play').nth(1)).to_contain_text('New Thing · Wake Up · Holy, Holy, Holy · A Song With Quite A Long Name'); expect(pg.locator('.play').nth(1)).to_contain_text('24:16 min')
        expect(pg.locator('.play').nth(0)).to_contain_text('Until 9:59 am')
        shot(pg, 'e3'); pg.click('#head button'); expect(pg.locator('#days button')).to_have_count(8); shot(pg, 'e4')

        # Another service is one tap away, and has its own timers.
        pg.locator('#days button').nth(2).click(); expect(pg.locator('#head')).to_contain_text('11:15 am')
        pg.click('#add'); pg.fill('#name', 'Baptism'); pg.click('#save'); expect(pg.locator('.play')).to_have_count(8)
        pg.click('#head button'); pg.locator('#days button').nth(0).click(); expect(pg.locator('.play')).to_have_count(7)

        # The songs stay in view while the set is on, and are in the report.
        pg.click('text=Song set 1'); expect(pg.locator('#songs')).to_contain_text('New Thing · Wake Up'); shot(pg, 'e8')
        time.sleep(1); pg.click('text=Pre Service'); expect(pg.locator('#songs')).to_be_hidden(); pg.click('text=Song set 1'); time.sleep(21)
        rp = page(375, 720); rp.goto(url + '/log'); expect(rp.locator('.seg', has_text='Song set 1')).to_contain_text('Holy, Holy, Holy'); rp.locator('.seg', has_text='Song set 1').scroll_into_view_if_needed(); shot(rp, 'e9')
        open(f'{OUT}/e.pdf', 'wb').write(pg.request.get(url + '/api/report.pdf?id=' + pg.evaluate("fetch('/api/log').then(r=>r.json())")['ids'][0]).body())

        expect(pg.locator('.play').nth(0)).to_contain_text('Until 9:59 am')

        # While one is going, looking at another doesn't offer to start it by mistake.
        pg.click('.play >> text=Pre Service'); expect(pg.locator('#label')).to_have_text('Pre Service')
        pg.click('#head button'); expect(pg.locator('#days button').nth(0)).to_contain_text('On now'); pg.locator('#days button').nth(1).click()
        expect(pg.locator('#elsewhere')).to_contain_text('is on now'); expect(pg.locator('#foot')).to_be_hidden(); expect(pg.locator('#live')).to_be_hidden(); shot(pg, 'e5')
        pg.click('#elsewhere button'); expect(pg.locator('#label')).to_have_text('Pre Service')

        # A plan changed mid-service waits to be accepted.
        extra.append(('', '10:56:41 AM', '05:00', 'Altar Call')); pc.click('#on')
        expect(pg.locator('#newer')).to_be_visible(timeout=40000); assert 'Altar Call' not in names(); shot(pg, 'e6')
        pg.click('#newer button'); expect(pg.locator('#newer')).to_be_hidden(); assert 'Altar Call' in names(); expect(pg.locator('#label')).to_have_text('Pre Service')

        # When Elvanto can't be read, the last plan stays and the phone says so.
        broken = True; pc.fill('#place', 'Clay'); pc.click('#on'); expect(pc.locator('#now')).to_contain_text("Couldn't read Elvanto", timeout=40000)
        expect(pg.locator('#stuck')).to_be_hidden()  # it was read a moment ago
        def older(r):
            a = r.fetch(); j = a.json(); j['now'] += 2 * 3600 * 1000; r.fulfill(response=a, json=j)
        pg.route('**/api/state*', older); expect(pg.locator('#stuck')).to_contain_text('These plans are from', timeout=8000)
        assert 'Altar Call' in names(); shot(pg, 'e7')
        pc.click('#off'); expect(pg.locator('#stuck')).to_be_hidden(); expect(pc.locator('#off')).to_be_hidden()
        assert not [x for x in seen if x.startswith('POST')], 'something was sent to Elvanto'
        assert all(urlparse(x).path in ('/admin/services/', '/admin/services/service_plan/', '/admin/', '/login/', '/2fa/', '/done', '/favicon.ico') for x in seen), set(seen)
        assert not errors, errors
        print('ok')
finally:
    server.terminate()
