// live-notes.js feeds the live page of rows.toml a faked run with log
// records and checks the wiring and the geometry of the margin notes of
// live-notes.js that need a real browser: what a note says, where the
// notes go for a width and the stored toggle are the Node tests of
// nodetest/live-notes-model.test.js. Here the notes sit in the margin
// beside the column on a wide Line pane, and under their nodes when the
// trail panel is dragged wide and on a phone; a stop settled shows its
// summary and a parent rolls up the newest line from inside it; a click on
// a note line opens its node; a node's shape pulses once per record with
// the notes on and off; and the toggle hides the notes, kept over a reload,
// which ?phase=reload checks. ?phase=still runs under
// prefers-reduced-motion: a record pings its node with no animation class,
// and Follow live brings a stop into view in the frame that painted it,
// which it reads on looprail-update, rather than gliding there.
//
// It waits only on looprail-notes, which says the notes were drawn, and
// takes what it checks of the page when that event fires, never later, for
// a Line drawn anew by a resize replaces the elements it holds.
document.addEventListener('DOMContentLoaded', async function () {
 const R = looprail.records, N = looprail.nodes, P = looprail.panel;
 const line = $('.railhost > .line'), wide = innerWidth >= 900;
 const phase = new URLSearchParams(location.search).get('phase'), reload = phase === 'reload', still = phase === 'still';
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, 0) + s * 1000).toISOString();
 const view = (name, status, more) => Object.assign({ name, path: name, kind: name === 'check' ? 'shell-gate' : 'shell', status, loops: 1, started: at(0) },
  status === 'running' ? {} : { finished: at(5) }, more);
 let seq = 0, clock = 0;
 const rec = (step, source, kind, text, more) => {
  seq++;
  return Object.assign({ v: 1, id: 'r' + seq, seq, at: at(clock += 0.5), session: 1, source, kind, step, loop: 1, item: null, block: '', text, data: null }, more);
 };
 const node = (k, sel) => $$(`.railhost .line ${sel || ''}[data-node="${k}"]`).filter(e => !e.closest('[hidden]'))[0];
 const noteOf = el => el && (el.matches('.rl-item') ? $(':scope > .rl-row > .rl-tx > .ln-note', el) : $(':scope > .ln-note', el));
 const linesOf = el => { const n = noteOf(el); return n ? $$('.ln-l', n) : []; };
 const said = el => linesOf(el).map(l => l.textContent).join(' | ');
 const box = el => el.getBoundingClientRect();
 const stop = k => node(k, '.rl-item');
 const item = k => node(k, '.rl-r');

 // Where the notes are, which the snapshot of each drawing holds.
 const outOfMargin = () => {
  const right = box($('.rl-body')).right;
  return $$('.ln-note').filter(n => box(n).left < right + 10).map(n => n.dataset.noteKey).join(', ');
 };
 const notUnder = () => $$('.ln-note').filter(n => {
  const host = n.closest('.rl-item, .rl-r, .rl-ns, .rl-fold, .rl-r-more');
  return !host || box(n).left < box(host).left - 1 || box(n).right > box($('.rl-body')).right + 1 || getComputedStyle(n).position !== 'static';
 }).map(n => n.dataset.noteKey).join(', ');
 const toggle = () => $('.ln-toggle');
 const snapshot = mode => {
  const check = stop('check'), note = noteOf(check), row = check && $(':scope > .rl-row', check);
  return {
   mode, notes: $$('.ln-note').length, pane: box(line).width, col: box($('.rl-col')).width, margin: outOfMargin(), under: notUnder(),
   level: !!(note && box(note).top >= box(row).top && box(note).top < box(row).top + 30 && box(note).width >= 240 && box(note).right <= box(line).right),
   pressed: toggle().getAttribute('aria-pressed'), lnOn: line.classList.contains('ln-on'), stored: localStorage.getItem('looprail-notes'),
   said: { plan: said(stop('plan')), check: said(check), 'check[1]': said(item('check[1]')) },
   path: ($$('.ln-path', note).pop() || {}).textContent
  };
 };
 const drawings = [];
 document.addEventListener('looprail-notes', e => drawings.push(snapshot(e.detail.mode)));
 // drawn waits until the notes were drawn, after the n-th drawing, as a
 // snapshot that ok holds for says, and answers that snapshot.
 const drawn = async (ok, what, from) => {
  await until(() => drawings.slice(from || 0).some(ok), what);
  return drawings.slice(from || 0).filter(ok)[0];
 };
 const pinged = [];
 new MutationObserver(ms => ms.forEach(m => pinged.push(/** @type {HTMLElement} */ (m.target).dataset.node))).observe(line, { attributes: true, attributeFilter: ['data-ping'], subtree: true });
 // animated are the nodes that took the pulse's animation class.
 const animated = [];
 new MutationObserver(ms => ms.forEach(m => {
  const e = /** @type {HTMLElement} */ (m.target);
  if (e.classList.contains('ln-ping') && !/(^|\s)ln-ping(\s|$)/.test(m.oldValue || '')) animated.push(e.dataset.node);
 })).observe(line, { attributes: true, attributeFilter: ['class'], attributeOldValue: true, subtree: true });
 const feed =record => push({ type: 'record', record });

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]') && toggle(), 'the Line view and the notes toggle');

 const labels = ['"dns"', '"tls"', '"disk"'];
 const steps = [view('plan', 'passed'), view('check', 'running', { labels, items: [{ index: 0, status: 'passed', ended: at(3) }],
  lines: { 0: [{ item: 0, kind: 'log', text: 'dns is fine' }], 1: [{ item: 1, kind: 'log', text: 'tls checking' }], 2: [{ item: 2, kind: 'log', text: 'disk checking' }] } })];
 const seeds = [rec('plan', 'shell', 'call', 'sh plan.sh', { data: { index: 0 } }), rec('plan', 'shell', 'result', 'exit 0', { data: { index: 0, exit: 0 } })];

 if (reload) {
  check(toggle().getAttribute('aria-pressed') === 'false' && !line.classList.contains('ln-on'), 'the notes are on again after a reload');
  await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs: { '': {} } }, requests: [], steps, records: seeds });
  check(!$('.ln-note'), 'a note shows with the notes off after a reload');
  click(toggle());
  const s = await drawn(d => d.notes > 0 && d.said.plan, 'the notes drawn on again');
  check(s.pressed === 'true' && s.lnOn && s.stored === '1', 'the toggle did not keep the notes on');
  pass();
  return;
 }
 check(toggle().getAttribute('aria-pressed') === 'true' && line.classList.contains('ln-on'), 'the notes do not start on');

 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs: { '': {} } }, requests: [], steps, records: seeds });

 if (still) {
  // A record bumps its node's ping, with no animation class.
  await drawn(d => d.notes > 0, 'the notes drawn');
  pinged.length = 0;
  animated.length = 0;
  await feed(rec('check', 'shell', 'call', 'echo disk', { item: 2, data: { index: 0 } }));
  await until(() => pinged.includes('check[2]') && pinged.includes('check'), 'the ping of the row and its stop');
  check(!animated.length && !$('.ln-ping'), 'a record animated ' + animated.join(', ') + ' under prefers-reduced-motion');

  // Follow live brings the stop the run is at into view in the frame that
  // painted it, not over the frames after.
  const scroller = $('.railhost .rl-scroll');
  const inView = el => { const r = box(el), sr = box(scroller); return r.top >= sr.top && r.bottom <= sr.bottom + 1; };
  line.style.height = '240px';
  await until(() => !inView(stop('region')), 'the region stop below the fold');
  scroller.scrollTop = 0;
  /** @type {{ top: number, shown: boolean } | null} */
  let painted = null;
  const hear = () => {
   const it = stop('region');
   if (!painted && it && it.classList.contains('is-active')) painted = { top: scroller.scrollTop, shown: inView(it) };
  };
  document.addEventListener('looprail-update', hear);
  await send({ type: 'step', step: view('region', 'running', { kind: 'looprail' }) });
  document.removeEventListener('looprail-update', hear);
  check(painted && painted.top > 0 && painted.shown, 'the Line did not follow the region stop in the frame that painted it: ' + JSON.stringify(painted));
  line.style.height = '';
  pass();
  return;
 }

 // Where the notes sit: in the margin beside the column on a wide pane,
 // under their nodes on a phone, and with the settled stop's summary.
 // It says its summary once the stop is marked settled.
 let s = await drawn(d => R.summary('plan', 1) && d.said.plan.includes(R.summary('plan', 1)), 'the plan stop\'s summary');
 check(s.said.plan.includes('✓'), 'the plan stop\'s summary is ' + s.said.plan);
 if (wide) {
  check(s.mode === 'margin' && s.margin === '' && s.col >= 600 && s.col <= 720, 'the notes are not in the margin beside the column: ' + JSON.stringify(s));
 } else check(s.mode === 'under' && s.under === '' && s.notes > 0, 'the notes are not under their nodes on a phone: ' + JSON.stringify(s));

 // Records: a tool call and its result are one line, and the check stop
 // rolls up the newest line from inside it, with its path.
 await feed(rec('check', 'agent', 'call', 'Read deploy.yaml', { item: 1, block: '9', data: { id: 't1', name: 'Read' } }));
 await feed(rec('check', 'agent', 'result', 'done: Read deploy.yaml', { item: 1, block: '9', data: { id: 't1' } }));
 s = await drawn(d => /Read deploy\.yaml.*✓/.test(d.said['check[1]']), 'the tool call\'s note line');
 check(R.latest('check').path === 'tls' && s.path === 'tls' && s.level === wide, 'the check stop does not roll up the newest line: ' + JSON.stringify(s));

 // A click on a note line opens its node.
 const opened = [], open = N.open, noted = [];
 N.open = function (k, loop, what) { opened.push([k, loop, what].join()); return open.apply(N, arguments); };
 document.addEventListener('looprail-note', e => noted.push(e.detail.key));
 await until(() => linesOf(item('check[1]')).length, 'the note line to click');
 click(linesOf(item('check[1]'))[0]);
 check(opened.pop() === 'check[1],1,stream' && noted.pop() === 'check[1]', 'the note line did not open its node');
 await until(() => $('.lio-ov:not([hidden])'), 'the node\'s modal');
 N.open = open;
 looprail.io.close(false);

 // A node pulses once per record, with the notes on.
 pinged.length = 0;
 await feed(rec('check', 'shell', 'call', 'echo disk', { item: 2, data: { index: 0 } }));
 await until(() => pinged.includes('check[2]') && pinged.includes('check'), 'the pulse of the row and its stop');
 check(animated.includes('check[2]') && animated.includes('check'), 'the pulse animated only ' + animated.join(', '));

 // The trail panel dragged wide leaves the Line pane narrow: the notes go
 // under their nodes, and back to the margin when it narrows again.
 if (wide) {
  P.mount().head.textContent = 'Trail';
  const grip = $('.lp-grip'), from = drawings.length;
  grip.focus();
  grip.dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true, cancelable: true }));
  s = await drawn(d => d.mode === 'under' && d.pane < 900 && d.notes > 0, 'the notes under their nodes with the panel wide', from);
  check(s.under === '', 'a note is not under its node: ' + s.under);
  const back = drawings.length;
  grip.dispatchEvent(new KeyboardEvent('keydown', { key: 'Home', bubbles: true, cancelable: true }));
  s = await drawn(d => d.mode === 'margin' && d.notes > 0, 'the notes back in the margin', back);
  check(s.margin === '', 'a note is not in the margin: ' + s.margin);
 }

 // Off: no notes, and a record still pulses its node.
 const from = drawings.length;
 click(toggle());
 s = await drawn(d => d.mode === 'off', 'the notes drawn off', from);
 check(s.pressed === 'false' && s.notes === 0 && !s.lnOn && s.stored === '0', 'the toggle did not hide the notes or keep its state: ' + JSON.stringify(s));
 pinged.length = 0;
 await feed(rec('check', 'shell', 'call', 'echo again', { item: 0, data: { index: 9 } }));
 await until(() => pinged.includes('check[0]') && pinged.includes('check'), 'the pulse with the notes off');
 check(!$('.ln-note'), 'a record drew a note with the notes off');
 pass();
});
