// live-notes.js feeds the live page of rows.toml a faked run with log
// records and checks the margin notes of live-notes.js: a running node that
// has none asks for its newest; every stop, item row, looprail item row,
// nested stop and open mini-stop shows its newest rows, a call and its
// result on one line, a thought growing in place, a failure's output in the
// failure colour; a parent rolls up the newest line from inside it with
// its short path; a settled node shows the data layer's summary line; a
// node's shape pulses once per record with the notes on and off; the rows'
// own last line hides while the notes are on; a click on a note line opens
// its node's stream or failure; the notes sit in the margin beside a
// narrowed column on a wide Line pane and drop under their nodes when the
// trail panel is dragged wide, and on a phone; 300 items cost only the
// notes of what is drawn; and the toggle hides them, kept over a reload,
// which ?phase=reload checks.
document.addEventListener('DOMContentLoaded', async function () {
 const R = window.looprailRecords, N = window.looprailNodes, P = window.looprailPanel;
 const line = $('.railhost > .line'), wide = innerWidth >= 900;
 const reload = new URLSearchParams(location.search).get('phase') === 'reload';
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, 0) + s * 1000).toISOString();
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 let seq = 0, clock = 0;
 const rec = (step, source, kind, text, more) => {
  seq++;
  return Object.assign({ v: 1, id: 'r' + seq, seq, at: at(clock += 0.5), session: 1, source, kind, step, loop: 1, item: null, block: '', text, data: null }, more);
 };
 const frame = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
 // tap clicks and waits until ok holds, which says what it waits for.
 const tap = async (e, ok, what) => { click(e); await frame(); await until(ok, what); };
 const node = (k, sel) => $$(`.railhost .line ${sel || ''}[data-node="${k}"]`).filter(e => !e.closest('[hidden]'))[0];
 const stop = k => node(k, '.rl-item');
 const noteOf = el => el && (el.matches('.rl-item') ? $(':scope > .rl-row > .rl-tx > .ln-note', el) : $(':scope > .ln-note', el));
 const linesOf = el => { const n = noteOf(el); return n ? $$('.ln-l', n) : []; };
 const said = el => linesOf(el).map(l => l.textContent).join(' | ');
 const box = el => el.getBoundingClientRect();
 let notesDrawn = 0;
 document.addEventListener('looprail-notes', () => notesDrawn++);
 // redrawn holds once the notes were drawn again after it was called.
 const redrawn = () => { const n = notesDrawn; return () => notesDrawn > n; };

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]') && $('.ln-toggle'), 'the Line view and the notes toggle');
 const toggle = $('.ln-toggle');

 if (reload) {
  check(toggle.getAttribute('aria-pressed') === 'false' && !line.classList.contains('ln-on'), 'the notes are on again after a reload');
  await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs: { '': {} } }, requests: [], steps: [view('plan', 'passed')], records: [] });
  await frame();
  check(!$('.ln-note'), 'a note shows with the notes off after a reload');
  await tap(toggle, redrawn(), 'the notes drawn on again');
  await until(() => noteOf(stop('plan')), 'the plan note once the notes are on again');
  check(localStorage.getItem('looprail-notes') === '1', 'the toggle did not keep the notes on');
  pass();
  return;
 }
 check(toggle.getAttribute('aria-pressed') === 'true' && line.classList.contains('ln-on'), 'the notes do not start on');

 // The run: plan passed, three checks running, the regions rolling out.
 const labels = ['"dns"', '"tls"', '"disk"'];
 const zone = { kind: 'looprail', labels: ['{"region":"eu","zone":"a"}', '{"region":"eu","zone":"b"}'], items: [{ index: 0, status: 'passed' }] };
 const checkView = (more) => view('check', 'running', Object.assign({
  labels, items: [{ index: 0, status: 'passed', ended: at(3) }],
  lines: { 0: [{ item: 0, kind: 'log', text: 'dns is fine' }], 1: [{ item: 1, kind: 'log', text: 'tls checking' }], 2: [{ item: 2, kind: 'log', text: 'disk checking' }] }
 }, more));
 const steps = [
  view('plan', 'passed'), checkView(),
  view('region', 'running', { labels: ['{"region":"eu"}', '{"region":"us"}'] }),
  view('region[0]/zones', 'passed'), view('region[0]/zone', 'running', zone),
  view('region[0]/zone[0]/canary', 'passed'), view('region[0]/zone[0]/probe', 'passed', { kind: 'shell-gate' }),
  view('region[0]/zone[1]/canary', 'passed'), view('region[0]/zone[1]/probe', 'running', { kind: 'shell-gate' })
 ];
 const inputs = { '': {}, 'region[0]/': { region: 'eu' }, 'region[0]/zone[1]/': { region: 'eu', zone: 'b' } };
 // What the server holds of the region before the page joined.
 window.searchRecords = [rec('region[0]/zones', 'shell', 'call', 'sh zones.sh', { data: { index: 0 } }), rec('region[0]/zones', 'shell', 'result', 'exit 0', { data: { index: 0, exit: 0 } })];
 const seeds = [rec('plan', 'shell', 'call', 'sh plan.sh', { data: { index: 0 } }), rec('plan', 'shell', 'result', 'exit 0', { data: { index: 0, exit: 0 } })];
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: seeds });

 // The running region stop had no rows: it asked for its newest.
 await until(() => /zones\.sh/.test(said(stop('region'))), 'the region stop\'s fetched line');
 check(searches.some(q => q.get('step') === 'region' && q.get('kind') === '!step'), 'the region stop did not ask for its newest');
 check(!searches.some(q => q.get('step') === 'plan' && q.get('kind') === '!step'), 'the settled plan stop asked for rows it does not show');

 // A settled stop is one summary line, the data layer's.
 let ls = linesOf(stop('plan'));
 check(ls.length === 1 && ls[0].classList.contains('is-sum') && $('.ln-tx', ls[0]).textContent === R.summary('plan', 1) && R.summary('plan', 1).includes('✓'),
  'the plan stop\'s note is ' + said(stop('plan')) + ', not ' + R.summary('plan', 1));
 const planNote = noteOf(stop('plan'));
 check(planNote.dataset.noteKey === 'plan' && planNote.dataset.noteLoop === '1', 'the note is not marked with its key and loop');
 ls = linesOf(node('check[0]', '.rl-r'));
 check(ls.length === 1 && $('.ln-tx', ls[0]).textContent === R.summary('check[0]', 1), 'the passed row\'s note is ' + said(node('check[0]', '.rl-r')));

 // Records: a call and its result, a thought in pieces, a failure.
 const feed = async r => { await push({ type: 'record', record: r }); await frame(); };
 await feed(rec('check', 'shell', 'call', 'echo disk', { item: 2, data: { index: 0 } }));
 ls = linesOf(node('check[2]', '.rl-r'));
 check(ls.length === 1 && $('.ln-tg', ls[0]).textContent === '$' && $('.ln-end', ls[0]).textContent === '⋯', 'the open call reads ' + said(node('check[2]', '.rl-r')));
 const callId = ls[0].dataset.record;
 await feed(rec('check', 'shell', 'result', 'exit 1', { item: 2, data: { index: 0, exit: 1 } }));
 ls = linesOf(node('check[2]', '.rl-r'));
 check(ls.length === 1 && ls[0].dataset.record === callId && $('.ln-tx', ls[0]).textContent === 'echo disk' && $('.ln-end', ls[0]).textContent === '✗ exit 1',
  'the call and its result are not one line: ' + said(node('check[2]', '.rl-r')));
 check(ls[0].dataset.rowKey === 'check[2]' && ls[0].dataset.rowLoop === '1', 'the note line is not marked with its node');

 const piece1 = rec('check', 'agent', 'thought', 'The canary ', { item: 1, block: 'b1' });
 await feed(piece1);
 ls = linesOf(node('check[1]', '.rl-r'));
 check(ls.length === 1 && ls[0].classList.contains('is-think') && ls[0].dataset.record === piece1.id && /The canary$/.test($('.ln-tx', ls[0]).textContent), 'the thought reads ' + said(node('check[1]', '.rl-r')));
 await feed(rec('check', 'agent', 'thought', 'pins two zones.', { item: 1, block: 'b1' }));
 ls = linesOf(node('check[1]', '.rl-r'));
 check(ls.length === 1 && ls[0].dataset.record === piece1.id && /The canary pins two zones\.$/.test($('.ln-tx', ls[0]).textContent), 'the thought did not grow in place: ' + said(node('check[1]', '.rl-r')));

 // The check stop rolls up the newest from inside it, with its path.
 ls = linesOf(stop('check'));
 const top = R.latest('check');
 check(ls.length && $('.ln-path', ls[ls.length - 1]).textContent === 'tls' && top.path === 'tls' && ls[ls.length - 1].dataset.record === top.row.id, 'the check stop rolls up ' + said(stop('check')));

 // The rows' own last line hides while the notes are on.
 check($$('.rl-r-last').length && $$('.rl-r-last').every(e => getComputedStyle(e).display === 'none'), 'a row shows its own last line with the notes on');

 // A record deep in the region rolls up to the region, the item row and
 // the opened nested stops, with short paths.
 await feed(rec('region[0]/zone[1]/probe', 'shell', 'call', 'sh probe.sh', { data: { index: 0 } }));
 await feed(rec('region[0]/zone[1]/probe', 'shell', 'output', 'GET /health\n503 Service Unavailable\n', { block: 'o1', data: { index: 0 } }));
 const deep = stop('region');
 ls = linesOf(deep);
 check($('.ln-path', ls[ls.length - 1]).textContent === '…/zone eu/b/probe' && ls[ls.length - 1].classList.contains('is-bad') && /GET \/health$/.test(ls[ls.length - 1].textContent),
  'the region stop rolls up ' + said(deep));
 const probe = document.createElement('span');
 probe.style.color = 'var(--fail)';
 line.append(probe);
 check(getComputedStyle($('.ln-tx', ls[ls.length - 1])).color === getComputedStyle(probe).color, 'the failure is not in the failure colour');
 probe.remove();
 const rail = node('region[0]', '.rl-r.is-rail');
 ls = linesOf(rail);
 check(ls.length >= 1 && ls.length <= 2 && $('.ln-path', ls[ls.length - 1]).textContent === 'zone eu/b/probe', 'the looprail item row rolls up ' + said(rail));
 await tap($('.rl-r-lab', rail), () => node('region[0]/zone', '.rl-ns'), 'the item\'s line open');
 await until(() => node('region[0]/zone', '.rl-ns') && noteOf(node('region[0]/zone', '.rl-ns')), 'the nested stop\'s note');
 check(/probe/.test(said(node('region[0]/zone', '.rl-ns'))) && $('.ln-path', node('region[0]/zone', '.rl-ns')).textContent === 'eu/b/probe', 'the nested zone stop rolls up ' + said(node('region[0]/zone', '.rl-ns')));
 const zones = node('region[0]/zones', '.rl-ns');
 check(linesOf(zones).length === 1 && $('.ln-tx', linesOf(zones)[0]).textContent === R.summary('region[0]/zones', 1), 'the settled nested stop says ' + said(zones));
 check(noteOf(node('region[0]/zone[1]', '.rl-r.is-rail')), 'a nested looprail item row has no note');
 // A mini-stop opens its step's modal, and nothing under the row.
 await tap(node('region[0]/zone', '.rl-ms'), () => $('.lio-ov:not([hidden])'), 'the mini-stop\'s modal');
 check($('.lio-ov:not([hidden])') && $('.lio-name').textContent === 'zone' && !$$('.rl-r-more').some(p => $(':scope > .rl-r-of', p)), 'the mini-stop did not open its modal');
 window.looprailIO.close(false);
 // Opening the line drew the row anew: the click goes to the row drawn now.
 await tap($('.rl-r-lab', node('region[0]', '.rl-r.is-rail')), () => !node('region[0]/zone', '.rl-ns'), 'the item\'s line closed');

 // Every node drawn that has rows has a note, and every note a node.
 const drawnNodes = $$('.railhost .line [data-node], .railhost .line [data-nodes], .railhost .line .rl-fold').filter(e => !e.closest('[hidden]') && !e.matches('.rl-ms'));
 check(drawnNodes.filter(e => !noteOf(e)).map(e => e.dataset.node).filter(k => k && (R.rows(k).length || R.latest(k))).length === 0, 'a node with rows has no note');

 // The pulse: once per record, with the notes on and off.
 const pinged = () => [node('check[1]', '.rl-r'), stop('check')].map(e => +e.dataset.ping || 0);
 let before = pinged();
 await feed(rec('check', 'agent', 'call', 'Read deploy.yaml', { item: 1, block: '9', data: { id: 't1', name: 'Read' } }));
 let after = pinged();
 check(after[0] === before[0] + 1 && after[1] === before[1] + 1, 'a record pulsed ' + before + ' → ' + after);
 check(node('check[1]', '.rl-r').classList.contains('ln-ping') || matchMedia('(prefers-reduced-motion: reduce)').matches, 'the row does not pulse');

 // A click on a call's note line opens the stream, on a failure's the
 // output.
 const opened = [];
 const open = N.open;
 N.open = function (k, loop, what) { opened.push([k, loop, what].join()); return open.apply(N, arguments); };
 await feed(rec('check', 'agent', 'result', 'done: Read deploy.yaml', { item: 1, block: '9', data: { id: 't1' } }));
 ls = linesOf(node('check[1]', '.rl-r'));
 check(/Read deploy\.yaml/.test(ls[0].textContent) && $('.ln-end', ls[0]).textContent.startsWith('✓'), 'the tool call reads ' + said(node('check[1]', '.rl-r')));
 await tap(ls[0], () => $('.lio-ov:not([hidden]) .lio-live .lv-feed'), 'the call\'s stream');
 check(opened.pop() === 'check[1],1,stream' && $('.lio-sub').textContent.startsWith('check[1]') && $('.lio-ov:not([hidden]) .lio-live .lv-feed'), 'the call\'s note line did not open the stream');
 await feed(rec('check', 'shell', 'output', 'disk full\nno space left\n', { item: 2, block: 'o2', data: { index: 0 } }));
 await send({ type: 'step', step: checkView({ items: [{ index: 0, status: 'passed', ended: at(3) }, { index: 2, status: 'failed', error: 'exit 1\ndisk full' }] }) });
 ls = linesOf(node('check[2]', '.rl-r'));
 check(ls.length === 1 && ls[0].classList.contains('is-bad') && $('.ln-tg', ls[0]).textContent === 'out' && $('.ln-tx', ls[0]).textContent === 'disk full', 'the failure reads ' + said(node('check[2]', '.rl-r')));
 await tap(ls[0], () => $('.lio-ov:not([hidden]) .lio-live .lv-err'), 'the failure\'s output');
 check(opened.pop() === 'check[2],1,failure' && $('.lio-sub').textContent.startsWith('check[2]') && $('.lio-ov:not([hidden]) .lio-live .lv-err'), 'the failure\'s note line did not open the output');
 N.open = open;
 window.looprailIO.close(false);
 await frame();

 // Where the notes sit.
 const where = n => n.dataset.noteKey + ' at ' + Math.round(box(n).left) + '-' + Math.round(box(n).right) + ' ' + getComputedStyle(n).position;
 const outOfMargin = () => {
  const right = box($('.rl-body')).right;
  return $$('.ln-note').filter(n => box(n).left < right + 10).map(where).join(', ');
 };
 const inMargin = () => !outOfMargin();
 const notUnder = () => $$('.ln-note').filter(n => {
  const host = n.closest('.rl-item, .rl-r, .rl-ns, .rl-fold, .rl-r-more');
  return !host || box(n).left < box(host).left - 1 || box(n).right > box($('.rl-body')).right + 1 || getComputedStyle(n).position !== 'static';
 }).map(where).join(', ');
 const underNodes = () => !notUnder();
 if (wide) {
  const m = P.mount();
  m.head.textContent = 'Trail';
  await until(() => Math.abs(box($('.lp')).width - 460) <= 1, 'the panel at its default width');
  await until(() => line.classList.contains('ln-margin') && Math.abs(box($('.rl-col')).width - 626) <= 2, 'the notes in the margin beside the panel');
  const col = box($('.rl-col')).width;
  check(col >= 600 && col <= 720 && inMargin(), 'the column is ' + col + ' px, or a note is not in the margin: ' + outOfMargin() + ' (the body ends at ' + box($('.rl-body')).right + ')');
  const n = noteOf(stop('check')), row = box($(':scope > .rl-row', stop('check')));
  check(box(n).top >= row.top && box(n).top < row.top + 30 && box(n).width >= 240 && box(n).right <= box(line).right, 'the check stop\'s note is not level with it, or out of the pane');
  const grip = $('.lp-grip');
  grip.focus();
  grip.dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true, cancelable: true }));
  await until(() => line.classList.contains('ln-under') && box(line).width < 900, 'the notes under their nodes with the panel wide');
  await until(underNodes, 'the notes in the flow under their nodes');
  grip.dispatchEvent(new KeyboardEvent('keydown', { key: 'Home', bubbles: true, cancelable: true }));
  await until(() => line.classList.contains('ln-margin'), 'the notes back in the margin');
  await until(() => $$('.ln-note').length && inMargin(), 'every note back in the margin');
  grip.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
  await until(() => Math.abs(box($('.lp')).width - 460) <= 1, 'the panel back at its default width');
 } else {
  check(line.classList.contains('ln-under') && !line.classList.contains('ln-margin'), 'the notes are not under their nodes on a phone');
  check(underNodes(), 'a note is not under its node on a phone: ' + notUnder());
 }

 // 300 items: the Line stays folded, and only drawn nodes have notes.
 const many = Array.from({ length: 300 }, (_, i) => '"c' + i + '"');
 await send({ type: 'step', step: view('check', 'running', { labels: many, items: many.map((_, i) => ({ index: i, status: i < 296 ? 'passed' : 'failed', error: 'exit 1' })).slice(0, 298),
  lines: { 298: [{ item: 298, kind: 'log', text: 'c298 runs' }], 299: [{ item: 299, kind: 'log', text: 'c299 runs' }] } }) });
 for (let i = 0; i < 300; i++) window.feed.onmessage({ data: JSON.stringify({ type: 'record', record: rec('check', 'shell', 'call', 'echo c' + i, { item: i, data: { index: i } }) }) });
 await frame();
 const rows = $$(':scope > .rl-fes .rl-r', stop('check')), folds = $$(':scope > .rl-fes .rl-fold', stop('check'));
 check(rows.length < 10 && folds.length >= 1, 'the 300 rows did not fold: ' + rows.length + ' rows');
 const notes = $$('.ln-note', stop('check'));
 check(notes.length <= rows.length + folds.length + 1 && notes.every(n => n.closest('.rl-r, .rl-fold, .rl-item') && !n.closest('[hidden]')), 'the check stop holds ' + notes.length + ' notes for ' + rows.length + ' rows');
 const fold = folds.filter(f => /passed/.test(f.textContent))[0];
 ls = linesOf(fold);
 check(ls.length === 1 && /^c29[0-5]$/.test($('.ln-path', ls[0]).textContent), 'the fold of what passed rolls up ' + said(fold));

 // Off: no notes, the rows' last lines back, the pulse still there.
 const drawnBefore = stop('check');
 await tap(toggle, redrawn(), 'the notes drawn off');
 check(toggle.getAttribute('aria-pressed') === 'false' && !$('.ln-note') && !line.classList.contains('ln-on'), 'the toggle did not hide the notes');
 check(localStorage.getItem('looprail-notes') === '0', 'the toggle did not keep its state');
 check($$('.rl-r-last').every(e => getComputedStyle(e).display !== 'none'), 'a row hides its own last line with the notes off');
 // The column widens again, which draws the stops anew.
 if (wide) await until(() => stop('check') !== drawnBefore, 'the stops drawn anew in the wider column');
 await frame();
 before = [+stop('check').dataset.ping || 0];
 await feed(rec('check', 'shell', 'call', 'echo again', { item: 298, data: { index: 9 } }));
 check(+stop('check').dataset.ping === before[0] + 1 && !$('.ln-note'), 'with the notes off a record pulsed ' + before + ' → ' + stop('check').dataset.ping + ', or drew a note');
 check(notesDrawn > 0, 'looprail-notes never fired');
 pass();
});
