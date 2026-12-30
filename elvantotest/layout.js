// The page's structure with its words scrambled, so it can be shared. Letters become x and digits 9,
// apart from times, lengths, dates and a few words that say what a thing is.
(() => {
  const keep = new Set(('am pm mon tue wed thu fri sat sun monday tuesday wednesday thursday friday saturday sunday ' +
    'january february march april may june july august september october november december jan feb mar apr jun jul aug sep sept oct nov dec ' +
    'service services plan print live time length duration start item items song songs header heading date name type location status published draft ' +
    'before during after min mins minutes total key notes volunteers rehearsal next previous search edit pdf').split(' '));
  const when = /^\W*(\d{1,2}:\d{2}(:\d{2})?( ?[ap]m)?|\d{1,3}( ?min(ute)?s?)?|\d{1,2}[\/.-]\d{1,2}[\/.-]\d{2,4})\W*$/i;
  const hide = s => s.replace(/\p{L}/gu, 'x').replace(/\p{N}/gu, '9');
  // "May", "Mark" and "April" are names too, so a word is kept only when everything around it is also plain.
  const words = s => {
    s = s.replace(/\s+/g, ' ').trim();
    if (when.test(s)) return s;
    const parts = s.split(/([\s,:|()\/-]+)/);
    const plain = parts.every((p, i) => i % 2 || !p || keep.has(p.toLowerCase()) || /^\d{1,4}(st|nd|rd|th|am|pm)?$/i.test(p));
    return plain ? s : hide(s).slice(0, 80);
  };
  const skip = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'SVG', 'IFRAME', 'TEMPLATE', 'HEAD', 'LINK', 'META', 'TEXTAREA', 'OPTION']);
  const code = s => s.replace(/\d{3,}/g, '9');
  const out = [];
  const walk = (n, depth) => {
    if (out.length > 6000) return;
    const pad = ' '.repeat(Math.min(depth, 40));
    if (n.nodeType === 3) { if (n.data.trim()) out.push(pad + '"' + words(n.data) + '"'); return; }
    if (n.nodeType !== 1 || skip.has(n.tagName.toUpperCase())) return;
    let s = n.tagName.toLowerCase();
    if (n.getAttribute('class')) s += '.' + code(n.getAttribute('class').trim()).split(/\s+/).join('.');
    if (n.getAttribute('role')) s += ' role=' + code(n.getAttribute('role'));
    if (s.startsWith('input')) s += ' type=' + n.type; // never its value
    const href = n.getAttribute('href');
    if (href) {
      try { const u = new URL(href, location.href); s += ' href=' + (u.host === location.host ? code(u.pathname) + (u.search ? '?…' : '') : 'elsewhere'); } catch { s += ' href=?'; }
    }
    const data = [...n.attributes].map(a => a.name).filter(a => a.startsWith('data-')).map(code);
    if (data.length) s += ' [' + data.join(' ') + ']';
    out.push(pad + s);
    if (n.shadowRoot) n.shadowRoot.childNodes.forEach(c => walk(c, depth + 1));
    n.childNodes.forEach(c => walk(c, depth + 1));
  };
  walk(document.body, 0);
  return out.join('\n');
})()
