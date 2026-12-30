"""Runs the Elvanto test against a stand-in for Elvanto, with a sign-in that later expires.
Usage: go build -o /tmp/elv ./elvantotest && python3 elvantotest/try.py /tmp/elv /path/to/chrome"""
import http.server, os, subprocess, sys, tempfile, threading, time
signed, seen = 0, []
PLAN = '''<div class="plan-row"><span class="time">9:15 AM</span><span class="len">16</span><b>Amazing Grace - Zebedee Quill [G]</b></div>
<div class="plan-row"><span class="time">9:31 AM</span><span class="len">1:25</span><b>Enjoy News</b><textarea>secret note</textarea></div>
<a href="/admin/services/print/?id=SECRETID" class="btn" title="Zebedee">Print</a><p>April Quill, 0412 345 678, zeb@example.com</p><input value="Zebedee">'''
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(s):
        global signed
        ok = time.time() - signed < 17 and 'sid=1' in (s.headers.get('Cookie') or '')
        seen.append(s.path)
        if s.path == '/done': signed = time.time(); s.send_response(302); s.send_header('Set-Cookie', 'sid=1; Path=/'); s.send_header('Location', '/admin/services/service_plan/?idFIRST'); return s.end_headers()
        if s.path.startswith('/admin') and not ok: s.send_response(302); s.send_header('Location', '/login'); return s.end_headers()
        body = {'/login': '<input type=password><script>setTimeout(()=>location="/2fa",2500)</script>',
                '/2fa': '<input name=code><script>setTimeout(()=>location="/done",500)</script>',
                '/admin/services/': '<table><tr class="svc-1234567"><td>Sunday, 27 December, 2026 9:15 AM</td><td>Clayton</td><td><a href="/admin/services/service_plan/?idABC">Sunday AM</a></td></tr></table>'
                    + ('' if any('idABC' in p for p in seen) else '<script>setTimeout(()=>location="/admin/services/service_plan/?idABC",4500)</script>'),
                '/admin/services/service_plan/?idFIRST': PLAN + '<script>setTimeout(()=>location="/admin/services/",3000)</script>'}.get(s.path, PLAN)
        s.send_response(200); s.send_header('Content-Type', 'text/html'); s.end_headers(); s.wfile.write(f'<html><body>{body}</body></html>'.encode())
    def do_POST(s): seen.append('POST'); s.send_error(400)
    def log_message(s, *a): pass
srv = http.server.ThreadingHTTPServer(('127.0.0.1', 0), H); threading.Thread(target=srv.serve_forever, daemon=True).start()
d = tempfile.mkdtemp()
p = subprocess.Popen([os.path.abspath(sys.argv[1]), '-every', '3s'], cwd=d, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env={**os.environ, 'TEST_BROWSER': sys.argv[2], 'XDG_CACHE_HOME': d})
def say(t, wait): p.stdin.write(t + '\n'); p.stdin.flush(); time.sleep(wait)
say('evil.example.com', .2); say(f'http://localhost:{srv.server_port}', 2)
say('', 3)      # too early: still on the sign-in page
say('', 2)      # wrong way round: a plan before the list
say('', .5)     # the list
say('', 4)      # too early: still on the list
say('', 0); time.sleep(12)
try: out = p.communicate('\n', timeout=30)[0]
except subprocess.TimeoutExpired: p.kill(); out = p.communicate()[0]
res = open(os.path.join(d, 'Elvanto test result.txt')).read()
print(out[-2500:] if '-v' in sys.argv else res)
assert "should look like" in out and "still the sign-in page" in out and "only the services list" in out and "I need the services list first" in out
for w in ('Zebedee', 'Quill', 'Amazing', 'secret', 'SECRETID', '0412', '345', 'example.com', 'ABC', '1234567', 'April'): assert w not in res, w
for w in ('"9:15 AM"', '"16"', '"1:25"', '"Sunday, 27 December, 2026 9:15 AM"', 'span.len', 'href=/admin/services/print/?…', 'Plan opened by itself', 'SIGNED OUT'): assert w in res, w
assert 'POST' not in seen
print('ok')
