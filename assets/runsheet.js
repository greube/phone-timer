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
// A song with a length and the songs after it that have none are one set, timed together: "Song set 1".
function sheetItems(lines) {
  const items = [], key = / \[[^\]]*\]$/;
  const list = lines.lastIndexOf('Songs'); // the PDF ends with the names of the songs
  const songs = new Set(list < 0 ? [] : lines.slice(list + 1).map(l => l.replace(key, '')));
  let first = null, sets = 0; // first is the song a set would start from
  for (const line of lines) {
    const m = line.match(/^\d{1,2}:\d{2}(?::\d{2})?(?: ?[ap]m)? (\d+(?::\d{2}){0,2}) (.+)$/i);
    if (!m) continue;
    const n = m[1].split(':').map(Number);
    const seconds = n.length === 1 ? n[0] * 60 : n.reduce((a, b) => a * 60 + b);
    const name = m[2].replace(key, ''), dash = name.lastIndexOf(' - ');
    const label = dash > 0 ? name.slice(0, dash) : name;
    const song = key.test(m[2]) || songs.has(label) || songs.has(name);
    if (song && !seconds && first) {
      if (!first.set) first.label = 'Song set ' + (first.set = ++sets);
      continue;
    }
    const item = {label, seconds};
    first = song && seconds ? item : null;
    items.push(item);
  }
  return items.map(({label, seconds}) => ({label, seconds}));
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
    return sheetItems(lines);
  } finally { task.destroy(); }
}
