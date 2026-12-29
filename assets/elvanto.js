// What EastTimers reads from Elvanto's pages. This is the only file that knows how they are laid out:
// if Elvanto changes them, fix it here. It only looks, apart from "next", which turns the list's page.
what => {
  const text = e => (e?.textContent || '').replace(/\s+/g, ' ').trim();
  const table = () => document.querySelector('.elvanto-table');
  const more = () => [...table()?.querySelectorAll('.page-controls .pagination a[data-page]') || []].filter(a => a.querySelector('.fa-angle-right') && !a.classList.contains('disabled'))[0];
  switch (what) {
    case 'where':
      return {Host: location.host, Path: location.pathname,
        In: !document.querySelector('input[type=password]') && !!document.querySelector('.admin-menu a[href^="/admin/services/"]'), // the 2FA page has no password box either, but no menu
        SignIn: !!document.querySelector('input[type=password]') || !(document.body?.classList.contains('admin-area') || document.querySelector('a[href="/admin/"], a[href="/admin/services/"]'))};
    case 'list': {
      const heads = [...table()?.querySelectorAll('thead th') || []].map(text), place = heads.indexOf('Location');
      const rows = [...table()?.querySelectorAll('tbody tr[data-id]') || []];
      return {Ready: place >= 0 && rows.length > 0, More: !!more(), Rows: rows.map(r => {
        const cells = [...r.children], when = cells.map(c => c.innerText.replace(/\s+/g, ' ').trim()).find(t => /\d{4}.*\d:\d\d/.test(t) && /day,/.test(t)) || '';
        const m = when.match(/^(.*\d{4}) (\d{1,2}:\d\d.*)$/) || [];
        return {ID: r.dataset.id, Name: text(r.querySelector('.row-title a')), Plan: r.querySelector('a[href*="/service_plan/"]')?.getAttribute('href') || '',
          Date: m[1] || '', Time: m[2] || '', Place: text(cells[place])};
      })};
    }
    case 'next': more()?.click(); return true;
    case 'plan': {
      const list = document.querySelector('.service-plan-list');
      return {Ready: document.readyState === 'complete' && !!list, Rows: [...list?.querySelectorAll('ul > li[data-id]') || []].map(r => ({
        Time: text(r.querySelector('.service-item-time')), Length: text(r.querySelector('.service-item-duration')),
        Label: text(r.querySelector('.service-item-content > a')), Song: r.classList.contains('service-item-song')}))};
    }
  }
}
