// v2-live-link.js feeds the live V2 page of rows.toml a faked run and
// checks live-link.js, which links the margin notes and the trail: a click
// on a note line opens its node on the Line and selects its record in the
// trail, fetching the episode that holds it when its rows are not on the
// page, and the line stays marked; on a phone the tap leaves the sheet as
// it was and sets the peek bar to that episode; the ⟩ of a note, an empty
// one too, scopes the trail; and the Line has no Trail buttons. On a wide
// page a mouse over an episode rings its node, or the nearest drawn node
// above it, and lights its note, one over a node, a note or a note line
// lights its episode and row, the lights hold through a repaint of either
// side and go when the mouse leaves, and a second view links the same way;
// a touch lights nothing.
document.addEventListener('DOMContentLoaded', async function () {
 const T = window.looprailTrail, N = window.looprailNodes, P = window.looprailPanel;
 const base = Date.UTC(2026, 10, 12, 1, 0, 0), at = s => new Date(base + s * 1000).toISOString();
 const phone = innerWidth < 900;
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 const frame = () => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
 let drawn = 0;
 document.addEventListener('looprail-trail', () => drawn++);
 const redrawn = async what => { const n = drawn; await until(() => drawn > n, what || 'the trail drawn'); };

 // The run's records, oldest first; the search answers from them.
 let seq = 0;
 const all = [];
 const rec = (t, step, source, kind, text, more) => {
  const r = Object.assign({ v: 1, id: 'r' + (++seq), seq, at: at(t), session: 1, source, kind, step, loop: 1, item: null, block: '', text, data: null }, more);
  all.push(r);
  return r;
 };
 const shell = (t, step, cmd, exit, more) => {
  const i = seq;
  rec(t, step, 'shell', 'call', cmd, Object.assign({ data: { index: i } }, more));
  return rec(t + 0.5, step, 'shell', 'result', 'exit ' + exit, Object.assign({ data: { index: i, exit } }, more));
 };
 shell(0.1, 'plan', 'sh rollout.sh plan', 0);
 for (let i = 0; i < 10; i++) shell(8.1 + i * 0.05, 'check', "sh rollout.sh check 'c" + i + "'", 0, { item: i, loop: 2 });
 const agent = (t, kind, text, more) => rec(t, 'check', 'agent', kind, text, Object.assign({ item: 10, loop: 2 }, more));
 agent(12, 'thought', 'The canary config pins two zones.', { block: 'b1' });
 const diff = agent(13.5, 'call', 'Bash git diff', { block: '8', data: { id: 't2', name: 'Bash' } });
 agent(13.6, 'result', 'done: Bash git diff', { block: '8', data: { id: 't2' } });
 shell(9.1, 'region[0]/zones', 'sh rollout.sh zones eu', 0);
 shell(10.2, 'region[0]/zone[1]/canary', 'sh rollout.sh canary eu-b', 0);
 // What the snapshot carries: the canary's run 2 and the zones of us.
 // The rows of c10 are only in the logs.
 const seeds = [
  rec(12.8, 'region[0]/zone[1]/canary', 'mcp', 'call', 'create_issue on tracker', { loop: 2 }),
  rec(12.9, 'region[0]/zone[1]/canary', 'mcp', 'result', 'ok', { loop: 2, data: { is_error: false } }),
  rec(13.1, 'region[1]/zones', 'shell', 'call', 'sh rollout.sh zones us', { data: { index: 0 } })
 ];
 window.searchRecords = all;

 const labels = Array.from({ length: 12 }, (_, i) => '"c' + i + '"');
 const begun = {};
 labels.forEach((_, i) => { if (i < 11) begun[i] = at(8.1 + i * 0.05); });
 const checkView = more => view('check', 'running', Object.assign({ loops: 2, started: at(8), labels, begun, attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(1), finished: at(5) }],
  items: labels.slice(0, 10).map((_, index) => ({ index, status: 'passed', ended: at(9) })), lines: { 10: [{ item: 10, kind: 'log', text: 'c10 runs' }] } }, more));
 const steps = [
  view('plan', 'passed', { loops: 2, started: at(6), finished: at(7), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(0), finished: at(1) }] }),
  checkView(),
  view('region', 'running', { started: at(9), labels: ['{"region":"eu"}', '{"region":"us"}'] }),
  view('region[0]/zones', 'passed', { started: at(9), finished: at(9.6) }),
  view('region[0]/zone', 'running', { kind: 'looprail', started: at(10), labels: ['{"region":"eu","zone":"a"}', '{"region":"eu","zone":"b"}'] }),
  view('region[0]/zone[1]/canary', 'running', { loops: 2, started: at(12), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(10.1), finished: at(10.8) }] }),
  view('region[1]/zones', 'running', { started: at(13) })
 ];
 const inputs = { '': {}, 'region[0]/': { region: 'eu' }, 'region[1]/': { region: 'us' }, 'region[0]/zone[1]/': { region: 'eu', zone: 'b' } };

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]'), 'the Line view');
 // c10 is folded in the trail, so its rows are not on the page.
 T.fold('check[10]', 2, false);
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: seeds });
 await until(() => $('.lp .tr-h'), 'the episodes');
 await frame();

 const line = $('.railhost .line'), body = $('.lp-body');
 const node = (k, sel) => $$(`.railhost .line ${sel || ''}[data-node="${k}"]`).filter(e => !e.closest('[hidden]'))[0];
 const noteOf = el => el && (el.matches('.rl-item') ? $(':scope > .rl-row > .rl-tx > .ln-note', el) : $(':scope > .ln-note', el));
 const ep = (key, loop) => $(`.lp .tr-h[data-ep="${key}~${loop}"]`);
 const row = id => $(`.lp .tr-host [data-id="${id}"]:not([data-ep])`);
 const box = el => el.getBoundingClientRect();
 const seen = el => { const r = box(el), b = box(body); return r.height > 0 && r.bottom > b.top && r.top < b.bottom; };
 const c10 = () => node('check[10]', '.rl-r');

 // ---- the Line has no Trail buttons; every note has a ⟩, an empty one too ----
 check(!$$('.railhost .line button').some(b => b.textContent.trim() === 'Trail'), 'the Line has a Trail button');
 await until(() => $('.ln-note.is-empty'), 'the note of a node with no rows');
 check($$('.ln-note').every(n => $(':scope > .ln-sc', n)), 'a note has no ⟩');

 // ---- a note line finds its record in the trail, fetching it ----
 await until(() => noteOf(c10()) && $('.ln-l[data-record="' + diff.id + '"]', noteOf(c10())), 'the note of c10 with its newest row');
 check(!row(diff.id) && !$('.tr-r', ep('check[10]', 2).parentElement), 'the rows of c10 are on the page already');
 const sheet = P.sheet();
 const n0 = searches.length;
 click($('.ln-l[data-record="' + diff.id + '"]', noteOf(c10())));
 await until(() => T.selected() && T.selected().id === diff.id && row(diff.id) && row(diff.id).classList.contains('is-sel'), 'the record of the note line selected in the trail');
 check(searches.slice(n0).some(q => q.get('around') === diff.id), 'the trail did not fetch the record around ' + diff.id);
 check(ep('check[10]', 2).parentElement.classList.contains('is-open'), 'the episode of c10 did not open');
 await until(() => $('.lio-ov:not([hidden]) .lio-live .lv-feed') && $('.lio-sub').textContent.startsWith('check[10]'), 'the stream of c10 opened in its modal');
 window.looprailIO.close(false);
 check(!phone ? seen(row(diff.id)) : true, 'the selected row is not in view');
 check($('.ln-l[data-record="' + diff.id + '"]', noteOf(c10())).classList.contains('lk-sel'), 'the clicked note line is not marked');
 check(P.sheet() === sheet, 'the note click moved the sheet from ' + sheet + ' to ' + P.sheet());
 // The mark holds when the notes draw again.
 click($('.ln-toggle'));
 await frame();
 click($('.ln-toggle'));
 await until(() => $('.ln-l[data-record="' + diff.id + '"]'), 'the notes drawn again');
 check($$('.ln-l.lk-sel').length && $$('.ln-l.lk-sel').every(l => l.dataset.record === diff.id), 'the mark went with a repaint');

 // ---- the ⟩ scopes the trail, an empty note's too ----
 const rail = node('region[0]', '.rl-r.is-rail');
 click($(':scope > .ln-sc', noteOf(rail)));
 await until(() => T.scope() === 'region[0]', 'the trail scoped to region[0]');
 check(!rail.classList.contains('is-open') && !$('.rl-ns', rail.parentElement), 'the ⟩ opened the row');
 const empty = $('.ln-note.is-empty > .ln-sc');
 click(empty);
 await until(() => T.scope() === empty.dataset.scope && empty.dataset.scope, 'the trail scoped by an empty note to ' + empty.dataset.scope);
 const d1 = drawn;
 T.scope('');
 await until(() => drawn > d1, 'the trail drawn for the whole run');

 if (phone) {
  // ---- a tap sets the peek bar to the episode and leaves the sheet ----
  P.sheet('peek');
  const plan = $('.ln-l.is-sum', noteOf(node('plan', '.rl-item')));
  click(plan);
  await until(() => T.selected() && T.selected().id === 'plan~2', 'the plan header selected');
  await until(() => $('.lp-peek-t').textContent.startsWith('plan · '), 'the peek bar on plan, not ' + $('.lp-peek-t').textContent);
  check($('.lp-peek-t .mini.k-shell') && P.sheet() === 'peek', 'the peek bar has no shape, or the sheet moved to ' + P.sheet());
  check($('.lio-ov:not([hidden])') && $('.lio-name').textContent === 'plan', 'the plan tap did not open its modal');
  window.looprailIO.close(false);
  check(plan.classList.contains('lk-sel'), 'the summary line is not marked');
  const d0 = drawn;
  await push({ type: 'record', record: rec(15, 'region[1]/zones', 'shell', 'call', 'sh rollout.sh zones us again', { data: { index: 1 } }) });
  await until(() => drawn > d0, 'the trail drawn after a record');
  check($('.lp-peek-t').textContent.startsWith('plan · '), 'the trail took the peek bar back: ' + $('.lp-peek-t').textContent);
  // A touch lights nothing.
  ep('check', 2).dispatchEvent(new PointerEvent('pointerover', { bubbles: true, pointerType: 'touch' }));
  check(!$('.lk-ring, .lk-on'), 'a touch lit ' + ($('.lk-ring, .lk-on') || {}).className);
  const d2 = drawn;
  P.sheet('half');
  await until(() => drawn > d2, 'the trail drawn in the half sheet');
  check(T.selected().id === 'plan~2', 'the sheet lost the selection');
  pass();
  return;
 }

 // ---- hovering an episode rings its node and lights its note ----
 const over = el => {
  check(el, 'nothing to hover');
  el.dispatchEvent(new PointerEvent('pointerover', { bubbles: true, pointerType: 'mouse' }));
 };
 const stop0 = () => $('.rl-item[data-path="check"]');
 let stop = stop0();
 over($('.tr-name', ep('check', 2)));
 check(stop.classList.contains('lk-ring') && noteOf(stop).classList.contains('lk-on'), 'the check header did not ring its stop or light its note');
 // A node folded away on the Line rings the nearest drawn one above it.
 over(ep('region[0]/zone[1]/canary', 2));
 const railNow = node('region[0]', '.rl-r.is-rail');
 check(!node('region[0]/zone[1]/canary') && railNow.classList.contains('lk-ring') && noteOf(railNow).classList.contains('lk-on') && !stop0().classList.contains('lk-ring'),
  'the canary rang ' + $$('.lk-ring').map(e => e.className + ' ' + (e.dataset.node || '')) + (node('region[0]/zone[1]/canary') ? ', with the canary drawn' : '') + ', its note lit: ' + noteOf(railNow).classList.contains('lk-on'));

 // The lights hold through a repaint of the trail, of the Line and of the notes.
 over(ep('check[10]', 2));
 check(c10().classList.contains('lk-ring'), 'the c10 header did not ring its row');
 const before = ep('check[10]', 2);
 await push({ type: 'record', record: rec(16, 'check', 'shell', 'call', 'echo c10', { item: 10, loop: 2, data: { index: 30 } }) });
 await until(() => ep('check[10]', 2) !== before, 'the trail drawn anew');
 await frame();
 check(c10().classList.contains('lk-ring') && noteOf(c10()).classList.contains('lk-on'), 'the ring went with a repaint of the trail or the notes');
 await send({ type: 'step', step: checkView({ lines: { 10: [{ item: 10, kind: 'log', text: 'c10 runs' }, { item: 10, kind: 'log', text: 'c10 again' }] } }) });
 await frame();
 check(c10().classList.contains('lk-ring'), 'the ring went with a repaint of the Line');
 over(document.body);
 check(!$('.lk-ring, .lk-on'), 'the lights stayed when the mouse left: ' + $$('.lk-ring, .lk-on').map(e => e.className));

 // ---- hovering a node, a note or a note line lights its episode and row ----
 over($('.rl-r-main', c10()));
 check(ep('check[10]', 2).classList.contains('lk-on') && noteOf(c10()).classList.contains('lk-on'), 'the c10 row did not light its episode or note');
 stop = stop0();
 over(noteOf(stop));
 check(ep('check', 2).classList.contains('lk-on') && !ep('check', 1).classList.contains('lk-on'), 'the check note did not light its episode');
 // The newest record of c10 has a note line now; it lights its row.
 const nid = $('.ln-l[data-record]:not([data-record=""])', noteOf(c10())).dataset.record;
 const nl = () => $('.ln-l[data-record="' + nid + '"]');
 await until(() => row(nid), 'the row of ' + nid + ' in the trail');
 over(nl());
 check(row(nid).classList.contains('lk-on') && ep('check[10]', 2).classList.contains('lk-on'), 'the note line did not light its row');
 // And back: a row lights its note line.
 over(document.body);
 over(row(nid));
 check(nl().classList.contains('lk-on') && c10().classList.contains('lk-ring'), 'the row did not light its note line');
 over(document.body);

 // ---- a second view links the same way ----
 T.view('second', { label: 'second', draw: (host, model) => { host.innerHTML = '<table class="second">' + model.list.map(e => e.rows.map(w => '<tr data-key="' + e.key + '" data-loop="' + e.loop + '" data-id="' + w.id + '"><td>' + T.text(w) + '</td></tr>').join('')).join('') + '</table>'; } });
 T.show('second');
 await until(() => $('.tr-host table.second tr'), 'the second view');
 const tr = () => $(`.tr-host tr[data-id="${nid}"]`);
 over(tr());
 check(c10().classList.contains('lk-ring') && nl().classList.contains('lk-on'), 'a row of the second view did not ring its node');
 over(nl());
 check(tr().classList.contains('lk-on'), 'a note line did not light the row of the second view');
 over(document.body);
 const other = all.find(r => r.step === 'region[0]/zone[1]/canary' && r.loop === 2 && r.kind === 'call');
 await until(() => $(`.ln-l[data-record="${other.id}"]`), 'a note line of the canary');
 click($(`.ln-l[data-record="${other.id}"]`));
 await until(() => T.selected() && T.selected().id === other.id && $(`.tr-host tr[data-id="${other.id}"]`) && $(`.tr-host tr[data-id="${other.id}"]`).classList.contains('is-sel'), 'the note line selected in the second view');
 T.show('episodes');
 await redrawn();
 check(document.body.dataset.failure === undefined, document.body.dataset.failure || '');
 pass();
});
