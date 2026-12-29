// Turns the text of an Elvanto service run PDF into timers.
// This is the only file that knows how the PDF is laid out: if Elvanto changes it, fix it here.

//
//   10:25 AM    1:25   Enjoy News - 1:25
//   start time  length name - person [key]

// The page as lines of text, top to bottom.
function sheetLines(pieces) {
  const lines = [];
  for (const p of pieces.filter(p => p.str.trim()).sort((a, b) => b.y - a.y)) {
    const line = lines.at(-1);
    if (line && line.y - p.y <= 3) line.parts.push(p);
    else lines.push({y: p.y, parts: [p]});
  }
  return lines.map(({parts}) => {
    let text = '', end = 0;
    for (const p of parts.sort((a, b) => a.x - b.x)) {
      if (text && p.x - end > 1) text += ' ';
      text += p.str; end = p.x + p.width;
    }
    return text.normalize('NFKC').replace(/\s+/g, ' ').trim();
  });
}

// Only lines with a start time and a length are items. The rest are headings, notes, rehearsal times and songs.
// A length is minutes (16), minutes and seconds (1:25), or hours too (1:05:00). 0 means it has none.
// Songs that follow each other are one set, timed together: "Song set 1". Its length is all of theirs.
function sheetItems(lines) {
  const items = [], key = / \[[^\]]*\]$/;
  const list = lines.lastIndexOf('Songs'); // the PDF ends with the names of the songs
  const songs = new Set(list < 0 ? [] : lines.slice(list + 1).map(l => l.replace(key, '')));
  let set = null, sets = 0; // set is the last item, if it was a song
  for (const line of lines) {
    const m = line.match(/^(\d{1,2}:\d{2}(?::\d{2})?(?: ?[ap]m)?) (\d+(?::\d{2}){0,2}) (.+)$/i);
    if (!m) continue;
    const n = m[2].split(':').map(Number);
    const seconds = n.length === 1 ? n[0] * 60 : n.reduce((a, b) => a * 60 + b);
    const name = m[3].replace(key, ''), dash = name.lastIndexOf(' - ');
    const label = dash > 0 ? name.slice(0, dash) : name;
    const song = key.test(m[3]) || songs.has(label) || songs.has(name);
    if (song && set) {
      set.names.push(label);
      if (set.names.length === 2) set.label = 'Song set ' + ++sets;
      set.seconds += seconds;
      continue;
    }
    const item = {label, seconds, at: sheetTime(m[1]), names: [label]};
    set = song ? item : null;
    items.push(item);
  }
  return items.map(({names, ...item}) => names.length > 1 ? {...item, songs: names.join(' · ')} : item);
}

// Before the service starts, an item counts down to when it has to be done. After that, for its length.
// services.go decides this when it loads. This one is only for showing it first.
function doneBy(item, sheet) {
  if (!sheet || !item.seconds || item.at >= sheet.at) return {kind: 'length', ...item};
  const [h, m, s] = item.at.split(':').map(Number), end = h * 3600 + m * 60 + s + item.seconds, p = n => String(n).padStart(2, '0');
  return {kind: 'time', at: `${p(Math.floor(end / 3600) % 24)}:${p(Math.floor(end / 60) % 60)}:${p(end % 60)}`};
}

// "9:40 AM" or "10:26:25 AM" as 09:40:00 or 10:26:25.
function sheetTime(text) {
  const [, h, m, s = '00', half] = text.match(/(\d{1,2}):(\d{2})(?::(\d{2}))?(?: ?([ap])m)?/i);
  const hour = half ? h % 12 + (/p/i.test(half) ? 12 : 0) : +h;
  return `${String(hour).padStart(2, '0')}:${m}:${s}`;
}

// Which service it is, from the top of the page: the date, "Clayton : 10:00 AM", then the service's name.
function sheetService(lines) {
  const months = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec'];
  for (let i = 0; i < lines.length; i++) {
    const d = lines[i].match(/^\w+, (\d{1,2}) (\w{3})\w*,? (\d{4})$/), t = lines[i + 1]?.match(/ : (\d{1,2}:\d{2} ?[ap]m)/i);
    const month = d ? months.indexOf(d[2].toLowerCase()) + 1 : 0;
    if (month && t) return {date: `${d[3]}-${String(month).padStart(2, '0')}-${d[1].padStart(2, '0')}`, at: sheetTime(t[1]), name: lines[i + 2] || ''};
  }
  return null; // the log then goes by the date alone
}

async function readSheet(file) {
  const pdf = await import('/pdf/pdf.min.mjs');
  pdf.GlobalWorkerOptions.workerSrc = '/pdf/pdf.worker.min.mjs';
  const task = pdf.getDocument({data: await file.arrayBuffer(), isEvalSupported: false});
  try {
    const doc = await task.promise, lines = [];
    for (let n = 1; n <= doc.numPages; n++) {
      const {items} = await (await doc.getPage(n)).getTextContent();
      lines.push(...sheetLines(items.filter(i => i.str).map(i => ({str: i.str, width: i.width, x: i.transform[4], y: i.transform[5]}))));
    }
    return {items: sheetItems(lines), sheet: sheetService(lines)};
  } finally { task.destroy(); }
}
