// live-state-history.js checks the history of a state entry on a run with
// more state records than the page reads, 50 pages of 1000, on state.toml.
// The oldest changes of merged and open_tickets fall before the newest
// 50000 records, which a nested run's changes fill: the history says how
// many older changes it does not show in place of the default, shows
// unknown up to each entry's first set it read and the exact values from
// there, and the step line of merged skips what it does not know. An entry
// the view does not count lost none, and its history is whole. A change
// that comes while the history is open reads only the records newer than
// those it holds, with after, never all of them again. In and out of plan
// carries what it knows of open_tickets from one change to the next. The
// count of missing changes holds when the records run ahead of the view or
// catch up with it, and for two changes that share a tick, and is unknown
// while they lag it, which the history says. As the run goes on, the page
// forgets the records older than the newest 50 pages, and counts the
// changes it forgot as missing.
// json is a value of the run's state as these checks read it, which
// live-state.js holds as unknown: JSON of any shape, so it stays any.
/** @type {(v: unknown) => any} */
const json = v => v;
document.addEventListener('DOMContentLoaded', async function () {
 const S = looprail.state;
 await until(() => looprail.live.design() && document.body.dataset.rail === 'on', 'the Line view');
 const at = n => new Date(Date.UTC(2026, 10, 25, 10, 0, 0) + n * 10).toISOString();
 const records = [];
 const record = (key, step, op, name, value) => {
  const i = records.length + 1;
  records.push(Object.assign({ v: 1, id: 's' + i, seq: i, at: at(i), session: 1, source: 'looprail', kind: 'state', step: key.replace(/@\d+/g, '') + step, loop: 1, item: null, block: '', text: '', data: { op, name, value } },
   key ? { loop_path: key + step } : {}));
 };
 const T = id => ({ id, title: 'Ticket ' + id });
 // Older than the page reads: three sets of merged and one of open_tickets.
 record('', 'merge', 'set', 'merged', 1);
 record('', 'merge', 'set', 'merged', 2);
 record('', 'merge', 'set', 'merged', 3);
 record('', 'plan', 'set', 'open_tickets', [T('412')]);
 // A busy nested run fills the pages the run's history reads, with the
 // changes it reads after them.
 const cap = 50 * 1000, inside = 5;
 for (let i = 0; i < cap - inside; i++) record('ticket@1[0]/', 'pass', 'set', 'passes', i);
 record('', 'plan', 'append', 'open_tickets', [T('415')]);
 record('', 'merge', 'set', 'merged', 4);
 record('', 'plan', 'set', 'open_tickets', [T('415'), T('419')]);
 record('', 'merge', 'set', 'merged', 5);
 record('', 'plan', 'append', 'open_tickets', [T('412')]);
 window.searchRecords = records;

 // view is the run's state view after merged changed m times and
 // open_tickets four times, each entry's last change its newest record, or
 // for merged the change last.
 const lastOf = name => { const r = records.filter(x => !x.loop_path && x.data.name === name).pop(); return { step: r.step, loop: 1, op: r.data.op, at: r.at }; };
 const view = (m, last = lastOf('merged')) => ({
  key: '', prefix: '', changes: m + 4,
  values: { phase: 'merge', merged: m, open_tickets: [T('415'), T('419'), T('412')], blocked: false, summary: '' },
  entries: { merged: { changes: m, writers: ['merge'], last }, open_tickets: { changes: 4, writers: ['plan'], last: lastOf('open_tickets') } },
  units: [{ step: 'plan', loop: 1, changes: { open_tickets: 4 } }, { step: 'merge', loop: 1, changes: { merged: m } }]
 });
 // plan, which made every change of open_tickets, saw it hold 412 at its
 // start.
 const plan = { name: 'plan', path: 'plan', kind: 'shell', status: 'passed', loops: 1, started: at(0), finished: at(records.length), start_state: 'steps/plan/1/state.json' };
 window.testStates['steps/plan/1/state.json'] = { phase: 'plan', merged: 3, open_tickets: [T('412')], blocked: false, summary: '' };
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship-tickets' }, requests: [], steps: [plan], states: [view(5)] });

 // The history knows how many changes it lacks, and no value before the
 // first set it read.
 const h = await S.history('', 'merged');
 check(h.status === 200 && h.truncated && h.missing === 3 && h.start === null, 'the history of merged says ' + JSON.stringify({ truncated: h.truncated, missing: h.missing, start: h.start }));
 check(h.changes.map(c => (c.knew ? c.before : '?') + '>' + (c.known ? c.after : '?')).join() === '?>4,4>5', 'merged went ' + h.changes.map(c => c.before + '>' + c.after).join());
 const first = searches.length;
 check(first === 50 && searches.every(p => !p.has('after')), 'the first read made ' + first + ' searches');
 const t = await S.history('', 'open_tickets');
 check(t.truncated && t.missing === 1, 'the history of open_tickets lacks ' + t.missing);
 check(t.changes.map(c => c.op + ':' + (c.knew ? json(c.before).length : '?') + '>' + (c.known ? json(c.after).length : '?')).join() === 'append:?>?,set:?>2,append:2>3', 'open_tickets went ' + t.changes.map(c => c.op + ':' + JSON.stringify(c.after)).join());
 check(searches.length === first + 1 && searches[first].get('after') === records[records.length - 1].id, 'the second history read ' + (searches.length - first) + ' pages, not one after the newest');
 // The view counts every change of the run, so an entry it counts none of
 // lost none to the cut: its history is whole, from its default.
 const b = await S.history('', 'blocked');
 check(!b.truncated && b.missing === 0 && b.start === S.initial(S.entry('', 'blocked')) && b.changes.length === 0, 'the history of blocked says ' + JSON.stringify({ truncated: b.truncated, missing: b.missing, start: b.start }));

 // The State view says so, in place of the default.
 location.hash = '#overview~state';
 const row = name => $('.stv-row[data-entry="' + name + '"]');
 await until(() => document.body.dataset.mode === 'state' && row('merged'), 'the State view on the run');
 const story = async name => {
  click($('[data-act="history"]', row(name)));
  await until(() => { const n = row(name).nextElementSibling; return n && $('.stv-story', n); }, 'the History of ' + name);
  return $$('.stv-story tbody tr', row(name).nextElementSibling);
 };
 let rows = await story('merged');
 check(rows.length === 3 && rows[0].matches('.stv-cut') && rows[0].textContent === '3 older changes not shown' && !$('.stv-start', row('merged').nextElementSibling), 'the History of merged starts with ' + rows[0].outerHTML);
 check(rows[1].cells[3].textContent === 'unknown → 4' && $('.stv-unknown', rows[1]) && rows[2].cells[3].textContent === '4 → 5', 'merged changed ' + rows.slice(1).map(r => r.cells[3].textContent).join(' | '));
 // The step line holds the two values it knows, not the default.
 await until(() => $('.stv-spark path', row('merged')), 'the step line of merged');
 const steps = () => ($('.stv-spark path', row('merged')).getAttribute('d').match(/H/g) || []).length;
 check(steps() === 1, 'the step line of merged has ' + (steps() + 1) + ' values');
 rows = await story('open_tickets');
 check(rows.length === 4 && rows[0].textContent === '1 older change not shown', 'the History of open_tickets starts with ' + rows[0].textContent);
 const t415 = '{"id":"415","title":"Ticket 415"}', t419 = '{"id":"419","title":"Ticket 419"}';
 check(rows[1].cells[3].textContent === 'unknown → unknown+ ' + t415 && rows[2].cells[3].textContent === 'unknown → 2 items: ' + t415 + ', ' + t419 &&
  rows[3].cells[3].textContent.startsWith('2 items: ' + t415 + ', ' + t419 + ' → 3 items: ') && rows[3].cells[3].textContent.includes('+ {"id":"412","title":"Ticket 412"}'),
  'open_tickets changed ' + rows.slice(1).map(r => r.cells[3].textContent).join(' | '));
 // A whole history says no older change may be missing.
 rows = await story('blocked');
 check(rows.length === 1 && rows[0].matches('.stv-start') && !$('.stv-cut', row('blocked').nextElementSibling) && $('.stv-never', row('blocked').nextElementSibling), 'the History of blocked starts with ' + rows[0].textContent);

 // Each change that comes while the histories are open reads only what is
 // newer, with after.
 const before = searches.length, N = 5;
 for (let k = 1; k <= N; k++) {
  record('', 'merge', 'set', 'merged', 5 + k);
  await send({ type: 'state', state: view(5 + k) });
  await until(() => { const n = row('merged').nextElementSibling; return n && $$('.stv-story tbody tr', n).length === 3 + k; }, 'change ' + k + ' in the History of merged');
 }
 const made = searches.slice(before);
 check(made.length >= N && made.length <= 2 * N && made.every(p => p.has('after')), 'the ' + N + ' changes made ' + made.length + ' searches: ' + made.map(p => p.toString()).join(' | '));
 rows = $$('.stv-story tbody tr', row('merged').nextElementSibling);
 check(rows[0].textContent === '3 older changes not shown' && rows[rows.length - 1].cells[3].textContent === '9 → 10', 'after the changes merged shows ' + rows[0].textContent + ' and ' + rows[rows.length - 1].cells[3].textContent);

 // In and out of plan starts open_tickets from what plan saw, and each
 // later change from the value after the one before it, which its
 // history does not know.
 location.hash = '#overview~line';
 await until(() => document.body.dataset.mode === 'line' && $('.railhost .line [data-io="io|plan"]'), 'the In and out button of plan');
 click($('.railhost .line [data-io="io|plan"]'));
 const did = () => $$('.lio-ov:not([hidden]) .lio-body .lio-st-chg > li');
 await until(() => did().length === 3, 'the changes of plan');
 // A list's line says its size, then its first items.
 const size = t => t.replace(/^(\d+ items?): [\s\S]*$/, '$1');
 const went = did().map(li => $('.lio-st-op', li).textContent + ' ' + size($('.lio-st-was', li).textContent) + '>' + size($('.lio-st-now', li).textContent)).join();
 check(went === 'append 1 item>2 items,set 2 items>2 items,append 2 items>3 items', 'plan changed open_tickets ' + went);
 looprail.io.close(false);

 // The view and the records are read apart. The records of changes newer
 // than the view's last change of an entry are not in its count.
 record('', 'merge', 'set', 'merged', 11);
 let m = await S.history('', 'merged');
 check(m.missing === 3 && m.changes.length === 8 && m.changes[7].after === 11, 'with a record the view lacks merged says ' + JSON.stringify({ missing: m.missing, changes: m.changes.length }));
 // A view ahead of the records reads the newer records again until they
 // hold its last change.
 await send({ type: 'state', state: view(12, { step: 'merge', loop: 1, op: 'set', at: at(records.length + 1) }) });
 const n0 = searches.length;
 const p = S.history('', 'merged');
 await until(() => searches.length > n0, 'a read of merged');
 record('', 'merge', 'set', 'merged', 12);
 m = await p;
 check(m.missing === 3 && m.changes.length === 9 && m.changes[8].after === 12, 'with the view ahead merged says ' + JSON.stringify({ missing: m.missing, changes: m.changes.length }));
 // Records that never catch up leave the count unknown, not wrong.
 await send({ type: 'state', state: view(13, { step: 'merge', loop: 1, op: 'set', at: at(records.length + 1) }) });
 m = await S.history('', 'merged');
 check(m.truncated && m.missing === null && m.start === null, 'with the records behind merged says ' + JSON.stringify({ truncated: m.truncated, missing: m.missing }));
 // The State view says so, as it cannot say how many.
 location.hash = '#overview~state';
 const cutRow = () => { const n = row('merged') && row('merged').nextElementSibling; return n && $('.stv-cut', n); };
 await until(() => cutRow() && cutRow().textContent === 'Older changes may not be shown', 'the History of merged with the records behind');

 // The changes a step makes at once share a tick: the count holds both.
 record('', 'merge', 'set', 'merged', 13);
 record('', 'merge', 'set', 'merged', 14);
 const tick = records[records.length - 2].at;
 records[records.length - 1].at = tick;
 await send({ type: 'state', state: view(14, { step: 'merge', loop: 1, op: 'set', at: tick }) });
 m = await S.history('', 'merged');
 check(m.missing === 3 && m.changes.length === 11 && m.changes[10].after === 14, 'with two changes in one tick merged says ' + JSON.stringify({ missing: m.missing, changes: m.changes.length }));

 // The page keeps the newest 50 pages of a run's records: as the run goes
 // on it forgets the older ones, and its history counts them as missing.
 for (let i = 0; i < cap; i++) record('ticket@1[0]/', 'pass', 'set', 'passes', cap + i);
 record('', 'merge', 'set', 'merged', 15);
 await send({ type: 'state', state: view(15) });
 m = await S.history('', 'merged');
 check(m.truncated && m.missing === 14 && m.changes.length === 1 && m.changes[0].after === 15 && !m.changes[0].knew, 'after the window moved merged says ' + JSON.stringify({ missing: m.missing, changes: m.changes.length }));
 pass();
});
