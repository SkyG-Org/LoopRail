// live-records.js feeds the live page of rows.toml a faked run's log
// records and checks what live.js and live-records.js make of them, with
// nothing drawn: live.js hands each record on once, a reconnect's snapshot
// included, and repaints nothing for one; pairs and blocks fold into one
// row each, and step records into none; the joins of a top step, a plain
// item and a step three levels down; each node's newest rows and a
// parent's rolled-up row after a burst from parallel items; the summary of
// a node that failed on try 1, from records seen and from a count; the
// search client's filters, pages and count against the fake server; and
// what the script holds after a thousand records.
document.addEventListener('DOMContentLoaded', async function () {
 const L = looprail.live, R = looprail.records;
 check(L && typeof L.records === 'function' && typeof L.onRecord === 'function' && R, 'live.js offers no records or onRecord, or live-records.js is missing');
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, 0) + s * 1000).toISOString();
 let seq = 0, clock = 0;
 const fed = [];
 const rec = (step, source, kind, text, more) => {
  seq++;
  const r = Object.assign({ v: 1, id: 'r' + seq, seq, at: at(clock += 0.01), session: 1, source, kind, step, loop: 1, item: null, block: '', text, data: null }, more);
  fed.push(r);
  return r;
 };
 const heard = [];
 L.onRecord(r => heard.push(r));
 const changes = [];
 R.onChange(keys => changes.push(keys));
 const frame = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]'), 'the Line view');
 // The trail stays collapsed, so it neither searches nor sums up a node:
 // every search and count here is this script's.
 looprail.panel.collapse();
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: 1, started: at(0) },
  status === 'running' ? {} : { finished: at(5) }, more);
 const labels = ['"dns"', '"tls"', '"disk"'];
 const inputs = { '': {}, 'region[0]/': { region: 'eu' }, 'region[0]/zone[1]/': { region: 'eu', zone: 'b' } };
 const steps = [
  view('plan', 'passed'),
  view('check', 'passed', { loops: 2, started: at(6), finished: at(9), labels, items: labels.map((_, index) => ({ index, status: 'passed' })),
   attempts: [{ kind: 'retry', loop: 1, status: 'failed', started: at(0), finished: at(5), labels, items: [{ index: 0, status: 'passed' }, { index: 1, status: 'failed', error: 'exit 1' }, { index: 2, status: 'passed' }] }] }),
  view('region', 'running', { labels: ['{"region":"eu"}', '{"region":"us"}'] }),
  view('region[0]/zone', 'running', { kind: 'looprail', labels: ['{"region":"eu","zone":"a"}', '{"region":"eu","zone":"b"}'] }),
  view('region[0]/zone[1]/canary', 'passed')
 ];

 // The snapshot seeds the records, a step record among them.
 const seeds = [
  rec('plan', 'looprail', 'step', 'passed', { data: { status: 'passed', loops: 1, input: 'true' } }),
  rec('plan', 'shell', 'call', 'sh plan.sh', { data: { index: 0 } }),
  rec('plan', 'shell', 'result', 'exit 0', { data: { index: 0, exit: 0 } })
 ];
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: seeds });
 check(heard.map(r => r.id).join() === 'r1,r2,r3', 'the snapshot handed on ' + heard.map(r => r.id).join());
 await frame();
 const paints = updates;

 // Then one record event for each kind of row.
 const live = [
  rec('check', 'agent', 'thought', 'The canary ', { item: 0, block: 'b1' }),
  rec('check', 'agent', 'thought', 'pins two zones.', { item: 0, block: 'b1' }),
  rec('check', 'agent', 'message', 'All good.', { item: 0, block: 'b2' }),
  rec('check', 'agent', 'call', 'Read deploy.yaml', { item: 1, block: '9', data: { id: 't1', name: 'Read' } }),
  rec('check', 'agent', 'result', 'done: Read deploy.yaml', { item: 1, block: '9', data: { id: 't1', added: 0, removed: 0 } }),
  rec('check', 'agent', 'file', 'deploy.yaml', { item: 1, data: { read: true, edited: false } }),
  rec('check', 'looprail', 'step', 'running', { item: 2, data: { status: 'running', loops: 1 } }),
  rec('check', 'api', 'call', 'POST https://hooks.example/release', { item: 2 }),
  rec('check', 'api', 'result', '200', { item: 2, data: { status: 200 } }),
  rec('region[0]/zone[1]/canary', 'mcp', 'call', 'create_issue on tracker'),
  rec('region[0]/zone[1]/canary', 'mcp', 'result', 'ok', { data: { is_error: false } }),
  rec('region[0]/zone[1]/probe', 'shell', 'call', 'sh probe.sh', { data: { index: 0 } }),
  rec('region[0]/zone[1]/probe', 'shell', 'result', 'exit 1', { data: { index: 0, exit: 1 } }),
  rec('region[0]/zone[1]/probe', 'shell', 'output', 'GET /health\n503 Service', { block: 'o1', data: { index: 0 } }),
  rec('region[0]/zone[1]/probe', 'shell', 'output', ' Unavailable\nprobe: eu/b answers 503\n', { block: 'o1', data: { index: 0 } })
 ];
 for (const r of live) await push({ type: 'record', record: r });
 await frame();
 check(updates === paints, 'a record repainted the page: ' + (updates - paints) + ' paints');
 check(heard.length === 18 && heard.every((r, i) => r.id === 'r' + (i + 1)), 'the records were handed on as ' + heard.map(r => r.id).join());
 check(L.records().map(r => r.id).join() === heard.map(r => r.id).join(), 'records() holds ' + L.records().map(r => r.id).join());

 const rows = R.fold(heard);
 const said = w => w.type + ':' + w.text + (w.end ? ' → ' + w.end.text + (w.end.failed ? ' ✗' : '') : '') + (w.lines ? ' [' + w.lines.length + ' lines]' : '');
 const want = [
  'shell call:sh plan.sh → exit 0', 'agent thought:The canary pins two zones.', 'agent message:All good.',
  'agent call:Read deploy.yaml → done: Read deploy.yaml', 'agent file:deploy.yaml', 'api call:POST https://hooks.example/release → 200',
  'mcp call:create_issue on tracker → ok', 'shell call:sh probe.sh → exit 1 ✗', 'shell output:GET /health\n503 Service Unavailable\nprobe: eu/b answers 503\n [3 lines]'
 ];
 check(rows.map(said).join('|') === want.join('|'), 'the rows are ' + JSON.stringify(rows.map(said)));
 const thought = rows[1], out = rows[8];
 check(thought.ids.join() === 'r4,r5' && thought.key === 'check[0]' && thought.loop === 1 && thought.began === fed[3].at && thought.ended === fed[4].at, 'the thought row is ' + JSON.stringify(thought));
 check(out.failed && out.lines[2] === 'probe: eu/b answers 503', 'the output block is ' + JSON.stringify(out));
 check(rows[3].ids.join() === 'r7,r8' && !rows[3].open && !rows[3].failed, 'the tool call row is ' + JSON.stringify(rows[3]));
 // Live, the same rows: a pair and a block grown in place.
 check(R.rows('check[0]').map(said).join('|') === want.slice(1, 3).join('|'), 'check[0] holds ' + R.rows('check[0]').map(said));
 check(R.rows('region[0]/zone[1]/probe').map(said).join('|') === want.slice(7).join('|'), 'the probe holds ' + R.rows('region[0]/zone[1]/probe').map(said));
 check(R.rows('plan').length === 1 && R.status('plan', 1).input === 'true' && R.status('check[2]', 1).status === 'running', 'the step records are rows, or not kept as statuses');

 // The keys.
 check(R.key(fed[3]) === 'check[0]' && R.key(fed[14]) === 'region[0]/zone[1]/probe' && R.runOf(fed[3]) === 'check[0]~1', 'the keys are wrong');
 check(R.parent('region[0]/zone[1]/probe') === 'region[0]/zone[1]' && R.parent('region[0]/zone[1]') === 'region[0]/zone' && R.parent('region[0]') === 'region' && R.parent('plan') === '', 'the parents are wrong');
 check(R.inside('region[0]/zone', 'region') && R.inside('check[1]', 'check') && !R.inside('checks', 'check') && !R.inside('check', 'check'), 'the subtrees are wrong');
 check(R.id(/** @type {LooprailRecord} */ ({ step: 'region[0]/zones', seq: 4 })) === 'region[0]/zones#4', 'a record with no id has no identity');

 // A reconnect's snapshot hands on only what it did not hand on before.
 const extra = rec('plan', 'harness', 'stderr', 'warming up');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: fed.slice(-9) });
 check(heard.length === 19 && heard[18].id === extra.id, 'the reconnect handed on ' + heard.slice(18).map(r => r.id).join());

 // The joins.
 const plan = R.join('plan', 1);
 check(plan.kind === 'shell' && plan.title === 'plan' && plan.crumbs === 'plan' && plan.input === 'true' && !Object.keys(plan.inputs).length, 'plan joins as ' + JSON.stringify(plan));
 const item = R.join('check[1]', 1);
 check(item.kind === 'shell-gate' && item.title === 'check' && item.label === 'tls' && item.crumbs === 'check tls' && item.inputs.each === 'tls' && item.input === 'each="tls"', 'check[1] joins as ' + JSON.stringify(item));
 const deep = R.join('region[0]/zone[1]/canary', 1);
 check(deep.kind === 'shell' && deep.title === 'canary' && deep.view && deep.view.name === 'region[0]/zone[1]/canary', 'the canary joins as ' + JSON.stringify(deep));
 check(deep.crumbs === '…/zone eu/b/canary' && deep.path === 'region eu/zone eu/b/canary', 'the canary\'s crumbs are ' + deep.crumbs + ' and ' + deep.path);
 check(deep.inputs.zone === 'b' && deep.inputs.region === 'eu' && deep.input === 'region="eu", zone="b"', 'the canary\'s inputs are ' + JSON.stringify(deep.inputs) + ' ' + deep.input);
 const zone = R.join('region[0]/zone[1]', 1);
 check(zone.kind === 'looprail' && zone.label === 'eu/b' && zone.inputs.zone === 'b' && zone.inputs.region === 'eu' && /** @type {Record<string, unknown>} */ (zone.inputs.each).zone === 'b', 'the zone item joins as ' + JSON.stringify(zone));

 // A burst from parallel items: each keeps its newest three, and the
 // parent the newest of all, with its short path.
 changes.length = 0;
 const burst = r => window.feed.onmessage({ data: JSON.stringify({ type: 'record', record: r }) });
 for (let n = 0; n < 5; n++) for (let i = 0; i < 3; i++) burst(rec('check', 'shell', 'call', 'check ' + i + ' #' + n, { item: i, data: { index: n } }));
 burst(rec('region[0]/zone[1]/canary', 'harness', 'stderr', 'canary up'));
 await frame();
 for (let i = 0; i < 3; i++) {
  const got = R.rows('check[' + i + ']').map(w => w.text).join();
  check(got === [2, 3, 4].map(n => 'check ' + i + ' #' + n).join(), 'check[' + i + '] holds ' + got);
 }
 let top = R.latest('check');
 check(top && top.row.text === 'check 2 #4' && top.path === 'disk', 'check rolls up ' + JSON.stringify(top));
 top = R.latest('region');
 check(top && top.row.text === 'canary up' && top.path === '…/zone eu/b/canary', 'region rolls up ' + JSON.stringify(top && top.path));
 check(R.latest('region[0]/zone[1]').path === 'canary' && R.latest('').row.text === 'canary up', 'the zone item or the run rolls up wrong');
 const keys = new Set(changes.flatMap(s => [...s]));
 check(['check', 'check[0]', 'check[2]', 'region', 'region[0]/zone[1]/canary', ''].every(k => keys.has(k)) && changes.length === 1, 'the listeners heard ' + changes.length + ' times of ' + [...keys].join());

 // The summary of a node that failed on try 1 and passed on try 2.
 const calls = fed.filter(r => r.step === 'check' && r.kind === 'call').length;
 const sum = R.summary('check', 2);
 check(sum === '3 items · ' + calls + ' calls · ✗1 on try 1, then ✓ · 9s', 'the summary is ' + sum);
 check(R.summary('check', 2) === sum && R.summary('check', 2) === sum, 'the summary changed when asked again');
 check(R.summary('check', 1) === '3 items · ' + calls + ' calls · ✗1 · 5s', 'the summary of try 1 is ' + R.summary('check', 1));
 const itemCalls = fed.filter(r => r.step === 'check' && r.item === 1 && r.kind === 'call').length;
 check(R.summary('check[1]', 2) === itemCalls + ' calls · ✗1 on try 1, then ✓', 'the item\'s summary is ' + R.summary('check[1]', 2));

 // The search client: the filter of a node and a loop, pages both ways, a
 // count.
 const f = R.search.filter('check[1]', 2);
 check(JSON.stringify(f) === '{"step":"check","item":1,"loop":2}', 'the filter of check[1] is ' + JSON.stringify(f));
 check(JSON.stringify(R.search.filter('region[0]', 1)) === '{"step":"region[0]"}' && JSON.stringify(R.search.filter('region[0]/zone[1]/probe', 2)) === '{"step":"region[0]/zone[1]/probe","loop":2}', 'a looprail item or a nested step filters wrong');
 window.searchRecords = Array.from({ length: 30 }, (_, i) => ({ v: 1, id: 's' + i, seq: i + 1, at: at(100 + i), session: 1, source: i % 3 ? 'shell' : 'looprail', kind: i % 3 ? 'call' : 'step', step: 'check', loop: 2, item: i % 2, block: '', text: 'line ' + i, data: { index: i } }));
 const mine = window.searchRecords.filter(r => r.item === 1).map(r => r.id).reverse();
 const p1 = await R.search.page(f, { limit: 5 });
 const last = searches[searches.length - 1];
 check(last.get('step') === 'check' && last.get('item') === '1' && last.get('loop') === '2' && last.get('limit') === '5', 'the page asked ' + last);
 check(p1.records.map(r => r.id).join() === mine.slice(0, 5).join() && p1.after === '' && p1.before === mine[4], 'the first page is ' + p1.records.map(r => r.id) + ' ' + p1.before + '/' + p1.after);
 check(p1.rows.map(w => w.text).join() === 'line 23,line 25,line 29', 'the page folds into ' + p1.rows.map(w => w.text));
 const p2 = await R.search.page(f, { before: p1.before, limit: 5 });
 check(p2.records.map(r => r.id).join() === mine.slice(5, 10).join() && p2.after === mine[5], 'the older page is ' + p2.records.map(r => r.id));
 const p3 = await R.search.page(f, { after: p2.after, limit: 5 });
 check(p3.records.map(r => r.id).join() === p1.records.map(r => r.id).join(), 'the newer page is ' + p3.records.map(r => r.id));
 const p4 = await R.search.page(f, { around: 's15', limit: 4 });
 check(p4.records.map(r => r.id).join() === 's19,s17,s15,s13','the page around s15 is ' + p4.records.map(r => r.id));
 const c = await R.search.count(Object.assign({}, f, { kind: '!step' }));
 check(c.count === 10 && !c.capped && searches[searches.length - 1].get('count') === '1' && searches[searches.length - 1].get('kind') === '!step', 'the count is ' + JSON.stringify(c));
 const bad = await R.search.page(f, { before: 'nope' });
 check(bad.error && !bad.records.length, 'a bad cursor did not fail: ' + JSON.stringify(bad));

 // A node with no rows asks for its newest.
 const n = searches.length;
 await R.ask('check[1]');
 check(searches.length === n, 'a node with rows asked for more');
 window.searchRecords = [rec('region[0]/zones', 'shell', 'call', 'sh zones.sh', { at: at(-10), data: { index: 0 } }), rec('region[0]/zones', 'shell', 'result', 'exit 0', { at: at(-9), data: { index: 0, exit: 0 } })];
 const asked = await R.ask('region[0]/zones');
 const q = searches[searches.length - 1];
 check(q.get('step') === 'region[0]/zones' && q.get('kind') === '!step' && asked.length === 1 && asked[0].end.text === 'exit 0', 'asking for the zones gave ' + q + ' and ' + JSON.stringify(asked));
 check(R.latest('region[0]').row.text === 'canary up', 'an older fetched row took the place of a newer one');

 // A node the page did not watch from its start asks for its count, once.
 window.searchRecords = [rec('plan', 'shell', 'call', 'sh one.sh'), rec('plan', 'shell', 'call', 'sh two.sh')];
 const later = Array.from({ length: 10 }, (_, i) => rec('region[1]/zones', 'harness', 'stderr', 'later ' + i, { at: at(200 + i) }));
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: later });
 check(L.since() === Date.parse(at(200)), 'a reconnect after a gap holds every record since ' + L.since());
 const m = searches.length;
 check(R.summary('plan', 1) === '✓ · 5s', 'the summary before the count is ' + R.summary('plan', 1));
 await until(() => R.summary('plan', 1) === '2 calls · ✓ · 5s', 'the count of plan\'s calls');
 R.summary('plan', 1);
 check(searches.length === m + 1 && searches[m].get('kind') === 'call' && searches[m].get('count') === '1' && searches[m].get('step') === 'plan', 'the count asked ' + searches.slice(m).join(' | '));

 // A thousand records: what the script holds stays bounded.
 for (let i = 0; i < 1000; i++) {
  const r = rec('check', i % 4 ? 'agent' : 'shell', i % 4 ? 'thought' : 'call', 'piece ' + i, { item: i % 7, block: 'k' + i, data: i % 4 ? null : { index: i } });
  window.feed.onmessage({ data: JSON.stringify({ type: 'record', record: r }) });
 }
 await frame();
 const h = R.held();
 check(h.records <= 50 && h.rows <= 3 * h.nodes && h.nodes < 20 && h.latest < 20 && h.open <= 200 && h.steps < 20 && h.calls < 20, 'the script holds ' + JSON.stringify(h));
 check(L.records().length === 50 && L.records()[49].text === 'piece 999', 'records() holds ' + L.records().length);

 pass();
});
