// live-lanes.js feeds the live page of atlas.toml, a scan, then five
// for_each steps that need only it and a step that needs all five, a faked
// run of nine items each, and checks the stacked lanes of the split: one
// card per lane, each the same width and below the one before, with one
// straight spur in its lane's state; the captions; a strip of a cell per
// item and a count on each lane's line; rows folded until an item fails,
// and kept as the reader left them; nothing outside its card, overlapping
// or cut, at the size of the browser; the notes of five running lanes
// apart in the margin; and no strip for a list not reported or of more
// than 40 items. ?phase=still runs under prefers-reduced-motion, and
// checks that nothing pulses or drifts. ?col=<px> is the width of the Line
// column the size of the browser gives, with the trail panel folded, which
// the checks hold to; a column narrower than 400 px, less than headless
// Chromium's narrowest window, is the width of the Line's pane.
const wanted = +new URLSearchParams(location.search).get('col');
try { localStorage.setItem('looprail-trail-collapsed', '1'); } catch (e) { /* the panel stays open */ }
document.addEventListener('DOMContentLoaded', async function () {
 const q = new URLSearchParams(location.search), still = q.get('phase') === 'still', col = +q.get('col');
 const lanes5 = ['structure', 'features', 'components', 'tests', 'config'];
 const labels = ['go', 'javascript', 'nix', 'nushell', 'css', 'markdown', 'shell', 'html', 'typescript-and-react'].map(l => JSON.stringify(l));
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const view = (name, status, more) => Object.assign({ name, path: name, kind: 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 // items gives a lane's items in the states s spells, one letter each:
 // p passed, r running, f failed, o waiting.
 const items = s => {
  const out = { items: [], begun: {}, lines: {} };
  [...s].forEach((c, i) => {
   if (c === 'o') return;
   out.begun[i] = at(1);
   if (c === 'r') { out.lines[i] = [{ item: i, kind: 'log', text: 'reads the files' }]; return; }
   out.items.push(Object.assign({ index: i, status: c === 'p' ? 'passed' : 'failed', ended: at(3) }, c === 'f' ? { error: 'exit 1: no config files matched' } : {}));
  });
  return out;
 };
 const lane = (name, s, more) => view(name, 'running', Object.assign({ labels }, items(s), more));
 const stop = path => $(`.rl-item[data-path="${path}"]`);
 const box = e => e.getBoundingClientRect();
 const meets = (a, b) => a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5;
 const shown = e => e.getClientRects().length > 0 && box(e).width > 0;
 const toggle = path => $(':scope > .rl-row .rl-fe-line [data-tog]', stop(path));
 const rowsOpen = path => !!$(':scope > .rl-fes .rl-fe-rows', stop(path));
 const mid = it => { const r = box($(':scope > .rl-row > .mini', it)), b = box($('.railhost .rl-body')); return r.top - b.top + r.height / 2; };
 const frame = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
 // flip presses a lane's Rows and waits until its rows open or fold.
 const flip = async path => { const was = rowsOpen(path); click(toggle(path)); await frame(); await until(() => rowsOpen(path) !== was, 'the rows of ' + path + (was ? ' folded' : ' open')); };
 let seq = 0;
 const rec = (step, text) => { seq++; return { v: 1, id: 'r' + seq, seq, at: at(seq), session: 1, source: 'shell', kind: 'call', step, loop: 1, item: null, block: '', text, data: { index: seq } }; };

 await until(() => document.body.dataset.rail === 'on' && stop('config') && $('.ln-toggle'), 'the Line view');
 if (col && col < 400) {
  const sc = $('.railhost .rl-scroll');
  $('.railhost').style.width = col + sc.offsetWidth - sc.clientWidth + 'px';
  await until(() => Math.abs(box($('.railhost .rl-col')).width - col) < 1.5, 'a Line column ' + col + ' px wide');
 }
 const items0 = () => $$('.rl-list > .rl-item, .rl-list > .rl-split').map(e => e.matches('.rl-split') ? '[' + $$('.rl-lane', e).map(l => $$(':scope > .rl-item .rl-name', l).map(n => n.textContent).join(',')).join('|') + ']' : $('.rl-name', e).textContent);
 check(items0().join(' ') === 'scan [structure|features|components|tests|config] aggregate', 'the line reads ' + items0().join(' '));
 const caps = $$('.rl-split .rl-cap').map(c => c.textContent);
 check(caps.join('|') === '5 at once · each repeats per item|all 5 join', 'the split is captioned ' + caps.join('|'));
 check(!$('.rl-lane .rl-tag'), 'a lane stop says it repeats per item, as its caption does');

 // Five lanes running, scan passed, each with a note of its newest calls.
 const steps = [view('scan', 'passed'), lane('structure', 'pppppppro'), lane('features', 'ppppppppp'), lane('components', 'pppprpppp'), lane('tests', 'pprpppppp'), lane('config', 'pppprpppp'), view('aggregate', 'pending')];
 const records = lanes5.flatMap(n => [rec(n, 'sh map.sh ' + n), rec(n, 'sh read.sh ' + n), rec(n, 'sh write.sh ' + n)]);
 await send({ type: 'snapshot', run: { state: 'running', loop: 'atlas', inputs: { '': {} } }, requests: [], steps, records });
 await frame();

 // The width of the Line column the browser's size gives.
 const cw = box($('.railhost .rl-col')).width;
 check(!col || Math.abs(cw - col) < 1.5, 'the Line column is ' + cw + ' px wide, not ' + col);
 const wide = $('.railhost > .line').classList.contains('ln-margin');

 // The lanes: cards of one left edge and width, stacked.
 const cards = $$('.rl-split > .rl-lane');
 check(cards.length === 5, 'the split has ' + cards.length + ' lanes');
 const listLeft = box($('.railhost .rl-list')).left;
 cards.forEach((c, i) => {
  const r = box(c), p = i && box(cards[i - 1]);
  check(Math.abs(r.left - listLeft - 46) < 1, 'lane ' + i + ' starts ' + (r.left - listLeft) + ' px right of the list, not 46');
  check(Math.abs(r.right - box($('.railhost .rl-list')).right) < 1, 'lane ' + i + ' does not end at the list\'s right edge');
  if (i) check(r.top >= p.bottom - 0.5 && Math.abs(r.top - p.bottom - 6) < 1.5, 'lane ' + i + ' starts at ' + r.top + ', not 6 px under the lane before at ' + p.bottom);
 });
 // One straight spur per lane, level with its shape, in its state.
 const spurs = $$('.rl-svg path.rl-lane');
 check(spurs.length === 5, 'the split has ' + spurs.length + ' spurs');
 spurs.forEach((p, i) => {
  const d = p.getAttribute('d'), m = /^M([\d.]+) ([\d.]+)H([\d.]+)$/.exec(d), it = $(':scope > .rl-item', cards[i]);
  check(m, 'spur ' + i + ' is not one horizontal path: ' + d);
  check(Math.abs(+m[2] - mid(it)) < 0.5, 'spur ' + i + ' is at ' + m[2] + ', not at its shape at ' + mid(it));
  check(Math.abs(+m[3] - (box(cards[i]).left - box($('.railhost .rl-body')).left)) < 0.5, 'spur ' + i + ' does not end at its card');
  check(p.classList.contains('st-running') && cards[i].classList.contains('st-running'), 'lane ' + i + ' is drawn ' + p.getAttribute('class') + ', its card ' + cards[i].className);
 });
 check(!$$('.rl-svg path').some(p => /[CQ]/.test(p.getAttribute('d'))), 'a path of the split has a curve');
 // The rail runs straight down past the split.
 const rail = $$('.rl-svg path.e:not(.rl-lane):not(.rl-gone)').map(p => /^M([\d.]+) ([\d.]+)V([\d.]+)$/.exec(p.getAttribute('d')));
 check(rail.length === 1 && rail[0] && Math.abs(+rail[0][2] - mid(stop('scan'))) < 0.5 && Math.abs(+rail[0][3] - mid(stop('aggregate'))) < 0.5, 'the rail is ' + $$('.rl-svg path').map(p => p.getAttribute('d')).join(' '));

 // The strips: a cell per item in its state, and the count.
 const cells = path => $$(':scope > .rl-row .rl-strip .rl-cell', stop(path));
 const spelled = path => cells(path).map(c => ({ passed: 'p', running: 'r', failed: 'f', pending: 'o' })[/st-([a-z]+)/.exec(c.className)[1]]).join('');
 check(spelled('structure') === 'pppppppro' && spelled('tests') === 'pprpppppp', 'the strips read ' + lanes5.map(spelled).join(' '));
 check(cells('structure')[8].title === 'typescript-and-react · waiting' && cells('structure')[7].title === 'html · running', 'a cell is titled ' + cells('structure')[8].title);
 const count = path => $(':scope > .rl-row .rl-fe-n', stop(path));
 check(count('structure').textContent === '7/9' && count('structure').title === '7 of 9 passed · 1 running · 1 waiting', 'the count reads ' + count('structure').textContent + ', ' + count('structure').title);
 check($(':scope > .rl-row .rl-strip', stop('structure')).getAttribute('aria-label') === '7 of 9 passed · 1 running · 1 waiting', 'the strip is not labelled');
 check(!$('.rl-fe-head', $('.rl-split')), 'a lane stop has the summary box under it');
 const acts = [...$(':scope > .rl-row .rl-acts', stop('structure')).children].map(e => e.className);
 check(acts.length === 2 && acts[0] === 'rl-fe-line' && /rl-iob/.test(acts[1]), 'the actions of a lane stop are ' + acts.join(', '));
 check(!shown($(':scope > .rl-row .pill', stop('structure'))) && shown($(':scope > .rl-row .pill', stop('scan'))), 'a lane stop shows its kind beside its state');
 const anim = e => getComputedStyle(e).animationName;
 if (still) {
  check(anim(cells('structure')[7]) === 'none', 'a running cell pulses under prefers-reduced-motion');
  check(anim(spurs[0]) === 'none', 'a running spur drifts under prefers-reduced-motion');
  pass();
  return;
 }
 check(anim(cells('structure')[7]) !== 'none' && anim(cells('structure')[0]) === 'none', 'the cells pulse as ' + anim(cells('structure')[7]) + ', ' + anim(cells('structure')[0]));

 // The rows of lanes with nothing amiss start folded.
 check(lanes5.every(n => !rowsOpen(n) && toggle(n).textContent === 'Rows'), 'a lane\'s rows are open with nothing amiss');

 // The notes of five running lanes, in the margin, never meet.
 const notes = () => cards.map(c => $(':scope > .rl-item > .rl-row > .rl-tx > .ln-note', c));
 await until(() => notes().every(n => n && $$('.ln-l', n).length === 2), 'a note of two lines on each lane');
 if (wide) {
  const ns = notes().map(box);
  ns.forEach((a, i) => ns.forEach((b, j) => { if (i < j) check(!meets(a, b), 'the notes of lanes ' + i + ' and ' + j + ' overlap'); }));
  ns.forEach((a, i) => check(a.left >= box(cards[i]).right, 'the note of lane ' + i + ' is not in the margin'));
 }

 // An item fails: its lane's rows open. The reader's choice then holds.
 await send({ type: 'step', step: lane('config', 'ppfprpppp') });
 check(rowsOpen('config') && toggle('config').textContent === 'Hide rows', 'the rows of a lane with a failed item are folded');
 check(spelled('config') === 'ppfprpppp' && $('.rl-fe-n', stop('config')).textContent === '7/9', 'the failed lane\'s strip reads ' + spelled('config'));
 await flip('config');
 await flip('structure');
 await send({ type: 'step', step: lane('structure', 'ppppppprr') });
 check(!rowsOpen('config') && rowsOpen('structure'), 'a repaint did not keep the rows as the reader left them');

 // Every lane's rows open: nothing outside its card, overlapping or cut.
 for (const n of lanes5) if (!rowsOpen(n)) await flip(n);
 check(lanes5.every(rowsOpen), 'not every lane\'s rows are open');
 await frame();
 const scroll = $('.railhost .rl-scroll');
 check(scroll.scrollWidth <= scroll.clientWidth, 'the Line scrolls sideways: ' + scroll.scrollWidth + ' > ' + scroll.clientWidth);
 cards.forEach((c, i) => {
  const r = box(c);
  $$('*', c).filter(e => shown(e) && !e.closest('.ln-note')).forEach(e => {
   const b = box(e);
   check(b.left >= r.left - 0.5 && b.right <= r.right + 0.5 && b.top >= r.top - 0.5 && b.bottom <= r.bottom + 0.5,
    'in lane ' + i + ' a ' + e.tagName + '.' + (e.getAttribute('class') || '') + ' reaches outside its card: ' + JSON.stringify(b) + ' in ' + JSON.stringify(r));
  });
  // The parts of a lane's line never meet.
  const tx = $(':scope > .rl-item > .rl-row > .rl-tx', c);
  const parts = $$(':scope > .rl-l1 > *, :scope > .rl-tags > *, :scope > .rl-live, .rl-fe-line > *, .rl-cell, :scope > .rl-acts > .btn', tx).filter(e => shown(e) && !e.matches('.rl-strip'));
  parts.forEach((a, x) => parts.forEach((b, y) => { if (x < y) check(!meets(box(a), box(b)), 'in lane ' + i + ' ' + a.className + ' overlaps ' + b.className); }));
  $$('.rl-st', c).filter(shown).forEach(s => check(s.scrollWidth <= s.clientWidth + 1, 'a chip in lane ' + i + ' is cut: ' + s.textContent));
 });
 $$('.rl-lane .rl-r').forEach(r => {
  const name = $('.rl-r-name', r), io = $('.rl-iob', r), chip = $('.rl-st', r);
  check(!meets(box(name), box(io)) && !meets(box(chip), box(io)) && !meets(box(name), box(chip)), 'in a row ' + name.textContent + ', its label, chip and In and out overlap');
  if (cw >= 600) check(name.scrollWidth <= name.clientWidth, 'the label ' + name.textContent + ' is cut');
 });
 // In a narrow column the lines wrap, the actions under the name.
 if (cw < 400) {
  const it = stop('structure'), acts = $(':scope > .rl-row .rl-acts', it), nm = $(':scope > .rl-row .rl-name', it);
  check(box(acts).top >= box(nm).bottom - 0.5, 'a lane\'s line does not wrap in a column ' + cw + ' px wide');
 }

 // No strip for a list not reported yet, or of more than 40 items.
 await send({ type: 'step', step: view('tests', 'running', Object.assign({}, items('pppp'))) });
 check(!cells('tests').length && $('.rl-fe-n', stop('tests')).textContent === '4 passed', 'a list not reported shows ' + cells('tests').length + ' cells, ' + ($('.rl-fe-n', stop('tests')) || {}).textContent);
 const many = Array.from({ length: 41 }, (_, i) => '"l' + i + '"');
 await send({ type: 'step', step: view('features', 'running', { labels: many, items: [] }) });
 check(!cells('features').length && $('.rl-fe-n', stop('features')).textContent === '0/41', 'a list of 41 items shows ' + cells('features').length + ' cells');
 pass();
});
