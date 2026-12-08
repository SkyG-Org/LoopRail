// live-flat.js feeds the live page of rows.toml the faked run of
// live-trail.js and checks the flat view of live-trail-flat.js: the
// trail's toggle switches to it and back, and the choice lasts; a panel of
// 640 px or more shows the seven columns, in time order, a call and its
// result one row; a narrower one shows four and opens the selected row to
// the rest, and dragging the panel switches between them; the step events
// hide by default and show when asked; the scope set in the Episodes view,
// follow-live and its pill hold; a click opens the node on the Line; a phone
// shows two-line rows; and 300 items stay within about 300 rows. With
// ?phase=reload it checks the view chosen by the first phase.
document.addEventListener('DOMContentLoaded', async function () {
 const T = looprail.trail, M = looprail.items, P = looprail.panel;
 const reload = new URLSearchParams(location.search).get('phase') === 'reload';
 const base = Date.UTC(2026, 10, 12, 1, 0, 0), at = s => new Date(base + s * 1000).toISOString();
 const phone = innerWidth < 900;
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 const frame = () => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
 let drawn = 0;
 document.addEventListener('looprail-trail', () => drawn++);
 const redrawn = async what => { const n = drawn; await until(() => drawn > n, what || 'the trail drawn'); };
 const tap = async e => { const n = drawn; click(e); await until(() => drawn > n, 'the trail drawn after a click'); };

 let seq = 0;
 const all = [];
 const rec = (t, step, source, kind, text, more) => {
  const r = Object.assign({ v: 1, id: 'r' + (++seq), seq, at: at(t), session: 1, source, kind, step, loop: 1, item: null, block: '', text, data: null }, more);
  all.push(r);
  return r;
 };
 const status = (t, step, s, more) => rec(t, step, 'looprail', 'step', s, Object.assign({ data: { status: s, loops: (more && more.loop) || 1 } }, more));
 const shell = (t, step, cmd, exit, more) => {
  const i = seq;
  rec(t, step, 'shell', 'call', cmd, Object.assign({ data: { index: i } }, more));
  return rec(t + 0.5, step, 'shell', 'result', 'exit ' + exit, Object.assign({ data: { index: i, exit } }, more));
 };
 status(0, 'plan', 'running'); shell(0.1, 'plan', 'sh rollout.sh plan', 0); status(1, 'plan', 'passed');
 status(1, 'check', 'running');
 ['dns', 'tls', 'disk'].forEach((c, i) => shell(1.2 + i * 0.1, 'check', "sh rollout.sh check '" + c + "'", i === 1 ? 1 : 0, { item: i }));
 const out = Array.from({ length: 15 }, (_, i) => 'tls: line ' + (i + 1)).join('\n');
 rec(4, 'check', 'shell', 'output', out.slice(0, 40), { item: 1, block: 'o1', data: { index: 3 } });
 rec(4.1, 'check', 'shell', 'output', out.slice(40) + '\n', { item: 1, block: 'o1', data: { index: 3 } });
 status(5, 'check', 'failed');
 status(6, 'plan', 'running', { loop: 2 }); shell(6.1, 'plan', 'sh rollout.sh plan', 0, { loop: 2 }); status(7, 'plan', 'passed', { loop: 2 });
 status(8, 'check', 'running', { loop: 2 });
 for (let i = 0; i < 10; i++) shell(8.1 + i * 0.05, 'check', "sh rollout.sh check 'c" + i + "'", 0, { item: i, loop: 2 });
 const agent = (t, kind, text, more) => rec(t, 'check', 'agent', kind, text, Object.assign({ item: 10, loop: 2 }, more));
 agent(12, 'thought', 'The canary config ', { block: 'b1' });
 agent(12.2, 'thought', 'pins two zones.', { block: 'b1' });
 agent(12.4, 'call', 'Read deploy.yaml', { block: '7', data: { id: 't1', name: 'Read' } });
 agent(12.6, 'result', 'done: Read deploy.yaml', { block: '7', data: { id: 't1' } });
 status(9, 'region', 'running');
 shell(9.1, 'region[0]/zones', 'sh rollout.sh zones eu', 0);
 shell(10.1, 'region[0]/zone[0]/canary', 'sh rollout.sh canary eu-a', 0);
 shell(10.2, 'region[0]/zone[1]/canary', 'sh rollout.sh canary eu-b', 0);
 shell(11.1, 'region[0]/zone[1]/probe', 'sh rollout.sh probe eu-b', 1);
 const seeds = [
  rec(12.8, 'region[0]/zone[1]/canary', 'mcp', 'call', 'create_issue on tracker', { loop: 2 }),
  rec(12.9, 'region[0]/zone[1]/canary', 'mcp', 'result', 'ok', { loop: 2, data: { is_error: false } }),
  status(13, 'region[1]/zones', 'running'),
  rec(13.1, 'region[1]/zones', 'shell', 'call', 'sh rollout.sh zones us', { data: { index: 0 } }),
  agent(13.2, 'message', 'The plan ', { block: 'm1' }),
  agent(13.3, 'message', 'looks right.', { block: 'm1' }),
  rec(13.4, 'region[1]/zones', 'harness', 'stderr', 'warming up'),
  agent(13.5, 'call', 'Bash git diff', { block: '8', data: { id: 't2', name: 'Bash' } }),
  agent(13.6, 'result', 'done: Bash git diff', { block: '8', data: { id: 't2' } }),
  status(13.7, 'check', 'running', { item: 10, loop: 2 })
 ];
 // A snapshot of ten records, as many as the server keeps, says the page
 // did not see the run from its start.
 window.searchRecords = all;
 const byId = new Map(all.map(r => [r.id, r]));

 const labels = Array.from({ length: 12 }, (_, i) => '"c' + i + '"');
 const run1 = {
  kind: 'retry', loop: 1, status: 'failed', started: at(1), finished: at(5), labels: ['"dns"', '"tls"', '"disk"'], error: 'item 1: exit 1',
  items: [{ index: 0, status: 'passed', ended: at(2) }, { index: 1, status: 'failed', error: 'run[0] (sh rollout.sh check tls) exited 1', ended: at(4) }, { index: 2, status: 'passed', ended: at(2) }],
  begun: { 0: at(1.2), 1: at(1.3), 2: at(1.4) }
 };
 const begun = {};
 labels.forEach((_, i) => { if (i < 11) begun[i] = at(8.1 + i * 0.05); });
 const steps = [
  view('plan', 'passed', { loops: 2, started: at(6), finished: at(7), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(0), finished: at(1) }] }),
  view('check', 'running', { loops: 2, started: at(8), labels, begun, attempts: [run1], items: labels.slice(0, 10).map((_, index) => ({ index, status: 'passed', ended: at(9) })), lines: { 10: [{ item: 10, kind: 'log', text: 'c10 runs' }] } }),
  view('region', 'running', { started: at(9), labels: ['{"region":"eu"}', '{"region":"us"}'] }),
  view('region[0]/zones', 'passed', { started: at(9), finished: at(9.6) }),
  view('region[0]/zone', 'running', { kind: 'looprail', started: at(10), labels: ['{"region":"eu","zone":"a"}', '{"region":"eu","zone":"b"}'], items: [{ index: 0, status: 'passed', ended: at(11.5) }] }),
  view('region[0]/zone[0]/canary', 'passed', { started: at(10), finished: at(10.6) }),
  view('region[0]/zone[1]/canary', 'running', { loops: 2, started: at(12), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(10.1), finished: at(10.8) }] }),
  view('region[0]/zone[1]/probe', 'pending', { kind: 'shell-gate', loops: 1, attempts: [{ kind: 'retry', loop: 1, status: 'failed', started: at(11), finished: at(11.8), error: 'the probe failed' }] }),
  view('region[1]/zones', 'running', { started: at(13) })
 ];
 const inputs = { '': {}, 'region[0]/': { region: 'eu' }, 'region[1]/': { region: 'us', note: 'a rollout note long enough that a line of eighty characters cannot hold it whole' }, 'region[0]/zone[0]/': { region: 'eu', zone: 'a' }, 'region[0]/zone[1]/': { region: 'eu', zone: 'b' } };

 const toggle = () => $('.lp .tr-views');
 const flat = () => $('.lp .tr-host.fl');
 const shown = el => !!el && getComputedStyle(el).display !== 'none' && el.getClientRects().length > 0;
 const heads = () => $$('.fl-hd > span', flat()).filter(shown).map(e => e.textContent).join();
 const rows = () => $$('.fl-rows > .fl-r', flat());
 const recRows = () => rows().filter(r => r.dataset.id && !r.dataset.ep && !r.classList.contains('is-step'));
 const cell = (r, c) => $('.fl-' + c, r).textContent;
 const rowOf = id => rows().find(r => r.dataset.id === id);

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]'), 'the Line view');
 check(T.views().join() === 'episodes,flat', 'the trail offers the views ' + T.views());

 if (reload) {
  check(T.current() === 'flat', 'the flat view is not in place after a reload: ' + T.current());
  await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: seeds });
  await until(() => flat() && rows().length, 'the flat table after a reload');
  check($('[data-view="flat"]', toggle()).classList.contains('is-on'), 'the toggle does not say flat after a reload');
  await tap($('[data-view="episodes"]', toggle()));
  check(T.current() === 'episodes' && localStorage.getItem('looprail-trail-view') === 'episodes', 'the episodes were not kept');
  pass();
  return;
 }

 check(T.current() === 'episodes' && localStorage.getItem('looprail-trail-view') === null, 'the trail does not start on the episodes');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: seeds });
 await until(() => $('.lp .tr-h'), 'the episodes');
 // The sheet grows on compositor frames, which a busy machine lets fall
 // behind the virtual clock, and follow-live below reads the body's height.
 // This tests the flat view, not that animation, so the sheet opens at once.
 if (phone) { $('.lp').style.transition = 'none'; P.sheet('full'); }
 await frame();

 // ---- the toggle, and a scope set in the Episodes view ----
 check(!toggle().hidden && $$('button', toggle()).map(b => b.textContent).join() === 'episodes,flat', 'the toggle shows ' + toggle().outerHTML);
 await tap($$('.tr-crumbs .tr-cr', $('.tr-h[data-ep="region[0]/zone[1]/canary~2"]')).find(b => b.textContent === 'eu/b'));
 check(T.scope() === 'region[0]/zone[1]', 'the crumb scoped the trail to ' + T.scope());
 await tap($('[data-view="flat"]', toggle()));
 check(T.current() === 'flat' && flat() && !$('.lp .tr-h') && localStorage.getItem('looprail-trail-view') === 'flat', 'the flat view did not draw, or was not kept');
 await until(() => recRows().length, 'the rows of eu/b');
 check(T.scope() === 'region[0]/zone[1]' && rows().every(r => !r.dataset.key || r.dataset.key.startsWith('region[0]/zone[1]')), 'the scope did not hold: ' + rows().map(r => r.dataset.key));
 check($$('.tr-scope .tr-cr').map(b => b.textContent).join() === 'run,region,eu,zone,eu/b,✕', 'the scope bar says ' + $$('.tr-scope .tr-cr').map(b => b.textContent));
 await tap($('.tr-scope .tr-x'));
 check(T.scope() === '', 'the bar did not widen to the run');

 // ---- the rows, oldest first, a call and its result one row ----
 const tls = all.find(r => r.step === 'check' && r.item === 1 && r.kind === 'call');
 const tlsResult = all.find(r => r.step === 'check' && r.item === 1 && r.kind === 'result');
 await until(() => rowOf(tls.id), 'the call of tls, fetched');
 const times = recRows().map(r => Date.parse(byId.get(r.dataset.id).at));
 check(times.every((t, i) => !i || t >= times[i - 1]), 'the rows are not in time order: ' + recRows().map(r => r.dataset.id));
 check(!rowOf(tlsResult.id) && T.rows().every(r => r.id !== tlsResult.id), 'the result of tls is a row of its own');
 check(cell(rowOf(tls.id), 'ty') === 'shell call' && cell(rowOf(tls.id), 'xt') === "sh rollout.sh check 'tls'" && $('.tr-tail', rowOf(tls.id)).textContent.startsWith('✗ exit 1'), 'the call of tls says ' + rowOf(tls.id).textContent);
 const mcp = seeds[0];
 check(cell(rowOf(mcp.id), 'ty') === 'mcp call' && $('.tr-tail', rowOf(mcp.id)).textContent.startsWith('✓ ok') && !rowOf(seeds[1].id), 'the mcp call says ' + rowOf(mcp.id).textContent);
 const stepIds = new Set(all.filter(r => r.kind === 'step').map(r => r.id));
 check(T.rows().length && T.rows().every(r => r.key && Number.isInteger(r.loop) && !stepIds.has(r.id)), 'the rows are not marked, or a step record is a row');

 // ---- the width of the panel, not the window, decides the columns ----
 check(!flat().classList.contains('is-wide'), 'the table is wide at ' + $('.lp').getBoundingClientRect().width + ' px');
 const narrow = phone ? '' : 'time,type,step,text';
 check(heads() === narrow, 'the narrow table heads ' + heads());
 check(shown($('.fl-s', rowOf(mcp.id))) && !shown($('.fl-id', rowOf(mcp.id))) && !shown($('.fl-in', rowOf(mcp.id))), 'the narrow row shows the full id or the inputs');
 check(cell(rowOf(mcp.id), 's') === '…/canary r2', 'the short step is ' + cell(rowOf(mcp.id), 's'));
 if (!phone) {
  const grip = $('.lp-grip'), y = grip.getBoundingClientRect().top + 200, x0 = grip.getBoundingClientRect().left + 2;
  const pointer = (type, x) => grip.dispatchEvent(new PointerEvent(type, { bubbles: true, cancelable: true, pointerId: 7, pointerType: 'mouse', isPrimary: true, button: 0, buttons: type === 'pointerup' ? 0 : 1, clientX: x, clientY: y }));
  pointer('pointerdown', x0);
  pointer('pointermove', x0 - 200);
  pointer('pointerup', x0 - 200);
  await until(() => flat().classList.contains('is-wide'), 'the table wide at 660 px');
  check(heads() === 'time,type,kind,name,step.id,inputs,text', 'the wide table heads ' + heads());
  const r = rowOf(mcp.id);
  check($('.fl-k .mini.k-shell', r) && cell(r, 'n') === 'canary' && cell(r, 'id') === 'region[eu]/zone[eu/b]/canary r2' && cell(r, 'in') === '{"region":"eu","zone":"b"}' && cell(r, 'xt') === 'create_issue on tracker',
   'the wide row of the mcp call says ' + [cell(r, 'n'), cell(r, 'id'), cell(r, 'in'), cell(r, 'xt')].join(' | '));
  check(cell(rowOf(tls.id), 'id') === 'check[tls]' && cell(rowOf(tls.id), 'in') === '{"each":"tls"}', 'the wide row of tls says ' + cell(rowOf(tls.id), 'id') + ' | ' + cell(rowOf(tls.id), 'in'));
  check(!shown($('.fl-more', r)), 'a wide row opens under itself');
  const x1 = grip.getBoundingClientRect().left + 2;
  pointer('pointerdown', x1);
  pointer('pointermove', x1 + 200);
  pointer('pointerup', x1 + 200);
  await until(() => !flat().classList.contains('is-wide'), 'the table narrow again at 460 px');
  check(heads() === narrow, 'the table dragged narrow heads ' + heads());
 }

 // ---- selecting a row opens it to the rest, and its node on the Line ----
 click(rowOf(tls.id));
 await until(() => M.sel.get('check') === 0, 'the run switch flipped to run 1');
 await until(() => rowOf(tls.id).classList.contains('is-sel') && $('.fl-more', rowOf(tls.id)), 'the selected row');
 const more = $('.fl-more', rowOf(tls.id));
 check(T.selected().id === tls.id && shown(more) && $('.mini.k-shell-gate', more) && more.textContent.includes('shell-gate') && $('b', more).textContent === 'check' &&
  $('.fl-mid', more).textContent === 'check[tls]' && $('.fl-min', more).textContent === '{"each":"tls"}', 'the selected row opens to ' + more.textContent);
 const tlsLine = () => $('.railhost .line .rl-r[data-node="check[1]"]');
 await until(() => tlsLine() && tlsLine().getClientRects().length > 0, 'tls shown on the Line');
 check(!$('.lio-ov:not([hidden])'), 'selecting a row opened the modal');
 // A value chip in a row opens the viewer, and leaves the selection,
 // follow-live and the Line as they were.
 T.follow(true);
 const zonesIn = rows().map(r => $('.fl-in .jv-chip', r)).find(b => b && b.closest('.fl-r').dataset.key === 'region[1]/zones'), n1 = drawn;
 click(zonesIn);
 const zonesView = $('dialog.jv-dlg[open]');
 check(zonesView && T.selected().id === tls.id && T.follow() && drawn === n1 && M.sel.get('check') === 0 && zonesIn.isConnected, 'the input chip of us also pressed its row: ' + [!!zonesView, T.selected().id, T.follow(), drawn - n1]);
 click($('.jv-close', zonesView));
 T.follow(false);
 if (phone) {
  const r = rowOf(mcp.id), t = $('.fl-t', r).getBoundingClientRect(), x = $('.fl-x', r).getBoundingClientRect();
  check(x.top >= t.bottom - 1 && x.left - r.getBoundingClientRect().left < 20, 'a phone row is not two lines: ' + JSON.stringify([t, x]));
 }

 // ---- the step events: hidden by default, shown when asked ----
 const box = () => $('[data-fl="steps"]', flat());
 check(box().checked && !$('.fl-r.is-step', flat()), 'the step events show by default');
 let n = drawn;
 box().click();
 await until(() => drawn > n && $('.fl-r.is-step', flat()), 'the step events');
 const ev = $$('.fl-r.is-step', flat());
 check(ev.every(r => cell(r, 'ty') === 'looprail step') && ev.some(r => cell(r, 'xt') === 'passed') && ev.some(r => cell(r, 'xt') === 'running'), 'the step events say ' + ev.map(r => cell(r, 'xt')));
 check(localStorage.getItem('looprail-trail-steps') === 'shown', 'the step events were not kept');
 n = drawn;
 box().click();
 await until(() => drawn > n && !$('.fl-r.is-step', flat()), 'the step events hidden again');

 // ---- follow-live and its pill hold in the flat view ----
 const body = $('.lp-body');
 const burst = (n0, from) => Array.from({ length: n0 }, (_, i) => rec(14 + (from + i) * 0.01, 'check', 'shell', 'call', 'sh rollout.sh check c10 #' + (from + i), { item: 10, loop: 2, data: { index: 100 + from + i } }));
 T.follow(true);
 for (const r of burst(60, 0)) window.feed.onmessage({ data: JSON.stringify({ type: 'record', record: r }) });
 await redrawn('the table after sixty records');
 await frame();
 check(body.scrollHeight > body.clientHeight + 100 && body.scrollHeight - body.scrollTop - body.clientHeight < 4, 'the following table is not at its bottom');
 check(recRows().pop().dataset.id === all[all.length - 1].id, 'the newest row is not the last');
 const scroll = y => { body.scrollTop = y; body.dispatchEvent(new Event('scroll')); };
 scroll(0);
 check(!T.follow(), 'scrolling up did not pause');
 for (const r of burst(3, 60)) await push({ type: 'record', record: r });
 await frame();
 check(!$('.tr-pill').hidden && $('.tr-pill').textContent === '↓ 3 new', 'the pill says ' + $('.tr-pill').textContent);
 await tap($('.tr-pill'));
 check(T.follow() && $('.tr-pill').hidden && body.scrollHeight - body.scrollTop - body.clientHeight < 4, 'the pill did not resume following');

 // ---- 300 items stay within about 300 rows ----
 const many = Array.from({ length: 300 }, (_, i) => '"x' + i + '"');
 const items = many.map((_, index) => ({ index, status: index < 290 ? 'passed' : index < 294 ? 'failed' : 'running', ended: at(21) })).filter(it => it.status !== 'running');
 const begun2 = {};
 many.forEach((_, i) => { begun2[i] = at(20); });
 const big = [];
 many.forEach((_, i) => { big.push(rec(20 + i * 0.001, 'check', 'shell', 'call', 'x' + i, { item: i, loop: 2, data: { index: 1000 + i } })); });
 for (let i = 294; i < 300; i++) for (let j = 0; j < 80; j++) big.push(rec(21 + j * 0.01, 'check', 'shell', 'call', 'x' + i + ' #' + j, { item: i, loop: 2, data: { index: 5000 + i * 100 + j } }));
 const running = {};
 for (let i = 294; i < 300; i++) running[i] = [{ item: i, kind: 'log', text: 'x' + i + ' runs' }];
 await send({ type: 'step', step: view('check', 'running', { loops: 2, started: at(20), labels: many, begun: begun2, attempts: [run1], items, lines: running }) });
 for (const r of big) window.feed.onmessage({ data: JSON.stringify({ type: 'record', record: r }) });
 await redrawn('the table after the burst');
 await frame();
 const lines = $$('.fl-rows > *', flat()).length;
 check(recRows().length <= 300 && recRows().length >= 150 && lines <= 340, 'the table draws ' + recRows().length + ' rows in ' + lines + ' lines');
 check($$('.fl-gap.is-fold', flat()).some(g => /290 passed/.test(g.textContent)), 'the quiet items do not fold into a line');
 check(document.body.dataset.failure === undefined, document.body.dataset.failure || '');
 pass();
});
