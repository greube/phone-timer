"""End-to-end check of the phone page.
Usage: go build -o /tmp/srv . && python3 test/phone_test.py /tmp/srv [chrome path]
Needs: pip install playwright. Screenshots go to test/out/."""
import os, sys
OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'out'); os.makedirs(OUT, exist_ok=True)
CHROME = sys.argv[2] if len(sys.argv) > 2 else None
import subprocess,time
from playwright.sync_api import sync_playwright
P=subprocess.Popen([sys.argv[1]],stdout=subprocess.PIPE,text=True);port=P.stdout.readline().strip()
try:
  with sync_playwright() as p:
    b=p.chromium.launch(executable_path=CHROME,args=['--no-sandbox'])
    pg=b.new_page(viewport={'width':375,'height':720},device_scale_factor=2,has_touch=True)
    er=[];pg.on('pageerror',lambda e:er.append(str(e)))
    pg.goto(f'http://localhost:{port}');pg.wait_for_selector('#empty:visible')
    s=lambda n:(time.sleep(.3),pg.screenshot(path=f'{OUT}/p{n}.png'))
    names=lambda:pg.eval_on_selector_all('.play b','x=>x.map(e=>e.textContent)')
    s(1)
    def add(n,m=None,at=None):
        pg.click('#add');pg.fill('#name',n)
        if at: pg.click('#kTime');pg.fill('#at',at)
        else: pg.fill('#mins',str(m))
        if n=='Message':s(2)
        pg.click('#save');pg.wait_for_selector('#editor',state='hidden')
    add('End Rehearsal',at='09:30');add('Worship',20);add('Message',35);add('',5);add('Pack down <b>',15)
    s(3);print(names())
    pg.click('text=Worship');time.sleep(.3);s(4)
    pg.click('text=Message');time.sleep(.3);print(pg.inner_text('#label'),pg.inner_text('#toast'));s(5)
    pg.click('#undo');time.sleep(.3);print('undo->',pg.inner_text('#label'))
    pg.click('#penNow');s(6);pg.click('#more');pg.click('#save');time.sleep(.4);print(pg.inner_text('#clock'),pg.inner_text('#sec'),names())
    pg.click('[aria-label="Edit Message"]');pg.click('#up');time.sleep(.3);pg.click('#up');time.sleep(.3);print(names(),pg.is_disabled('#up'));pg.click('#del');time.sleep(.4);print(names(),pg.inner_text('#toast'));pg.click('#undo');time.sleep(.4);print(names())
    pg.click('#clear');time.sleep(.3);print(pg.inner_text('#bar'),pg.is_visible('#toast'));pg.click('#end');time.sleep(.3);print(pg.is_visible('#live'),pg.inner_text('#toast'));pg.click('#gear');s(7)
    pg2=b.new_page();pg2.goto(f'http://localhost:{port}');time.sleep(1);print('2nd phone',pg2.eval_on_selector_all('.play','x=>x.length'));pg.click('#done');pg.click('#add');P.kill();time.sleep(.5);pg.click('#save');time.sleep(1);s(8);print(pg.inner_text('#edErr'),er)
finally:P.kill()
