// live-state-run.js is a run of state.toml, the ship-tickets looprail of
// testdata/looprails, for any scenario to feed the live page with: it
// plans three tickets, runs single-ticket (state-ticket.toml) on each, and
// each runs checks (state-checks.toml). Ticket 415 goes round pass, fix
// and clean twice, so its checks ran twice; ticket 419 is still in its
// checks, and the run merges what passed. It sets window.testStateRun and
// window.testStates from one list of changes, so the state views, the
// step views and the state records always agree:
//
//   changes        Each change, oldest first: { t, key, step, loop, item,
//                  op, name, value }, t in seconds from the run's start and
//                  step the step's name inside its own run.
//   records        The state records of every change, oldest first, as
//                  the records search answers them, for searchRecords.
//   view(key, t)   The state view of the run key, from the changes up to
//                  t (all of them without t), as the server sends it.
//   states         The state view of every run, the run itself first.
//   steps          The run's step views, as the snapshot carries them,
//                  each run of a step that changed the state with its
//                  start_state.
//   at(t)          The time t seconds after the run started.
//
// window.testStates holds, by start_state, the state that run saw at its
// start, which the prelude's content?of=state answers.
(function () {
 const design = window.testDesign;
 const at = t => new Date(Date.UTC(2026, 10, 25, 10, 0, 0) + Math.round(t * 1000)).toISOString();
 const T412 = { id: '412', title: 'Retry the billing webhook on a timeout' };
 const T415 = { id: '415', title: 'Round invoice totals half to even' };
 const T419 = { id: '419', title: 'Show the tax rate on each line' };
 const lint = { file: 'webhook.go', message: 'unused variable retries' };
 const vet = { file: 'invoice.go', message: 'line is 142 characters' };
 const pr = n => 'https://github.com/acme/billing/pull/' + n;

 const changes = [];
 const c = (t, key, step, loop, item, op, name, value) => changes.push({ t, key, step, loop, item, op, name, value });
 c(1, '', 'plan', 1, null, 'set', 'open_tickets', [T412, T415, T419]);
 c(1.1, '', 'plan', 1, null, 'set', 'phase', 'build');
 // 412 passes its checks at once.
 c(2, 'ticket@1[0]/', 'pass', 1, null, 'set', 'passes', 1);
 c(2.1, 'ticket@1[0]/', 'pass', 1, null, 'set', 'errors', []);
 c(3, 'ticket@1[0]/checks@1/', 'test', 1, null, 'set', 'checked', 1);
 c(5, 'ticket@1[0]/', 'pr', 1, null, 'set', 'pr_url', pr(412));
 c(5.1, 'ticket@1[0]/', 'pr', 1, null, 'set', 'ci_green', true);
 // 415's first checks find two failures, of which fix mends one.
 c(2.2, 'ticket@1[1]/', 'pass', 1, null, 'set', 'passes', 1);
 c(2.3, 'ticket@1[1]/', 'pass', 1, null, 'set', 'errors', []);
 c(3.1, 'ticket@1[1]/checks@1/', 'lint', 1, null, 'append', 'failures', [lint]);
 c(3.2, 'ticket@1[1]/checks@1/', 'lint', 1, null, 'append', 'failures', [vet]);
 c(3.3, 'ticket@1[1]/checks@1/', 'test', 1, null, 'set', 'checked', 1);
 c(4, 'ticket@1[1]/', 'collect', 1, 0, 'append', 'errors', [lint]);
 c(4.1, 'ticket@1[1]/', 'collect', 1, 1, 'append', 'errors', [vet]);
 c(4.5, 'ticket@1[1]/', 'fix', 1, null, 'set', 'mode', 'deep');
 c(4.6, 'ticket@1[1]/', 'fix', 1, null, 'set', 'errors', [vet]);
 // clean sends it back to pass: the second checks find the one left.
 c(6, 'ticket@1[1]/', 'pass', 2, null, 'set', 'passes', 2);
 c(6.1, 'ticket@1[1]/', 'pass', 2, null, 'set', 'errors', []);
 c(7, 'ticket@1[1]/checks@2/', 'lint', 1, null, 'append', 'failures', [vet]);
 c(7.1, 'ticket@1[1]/checks@2/', 'test', 1, null, 'set', 'checked', 1);
 c(8, 'ticket@1[1]/', 'collect', 2, 0, 'append', 'errors', [vet]);
 c(8.5, 'ticket@1[1]/', 'fix', 2, null, 'set', 'errors', []);
 c(9, 'ticket@1[1]/', 'pr', 1, null, 'set', 'pr_url', pr(415));
 // 419 is in its checks.
 c(2.4, 'ticket@1[2]/', 'pass', 1, null, 'set', 'passes', 1);
 c(2.5, 'ticket@1[2]/', 'pass', 1, null, 'set', 'errors', []);
 c(9.5, 'ticket@1[2]/checks@1/', 'test', 1, null, 'set', 'checked', 1);
 // The run merges 412.
 c(10, '', 'merge', 1, null, 'set', 'phase', 'merge');
 c(10.1, '', 'merge', 1, null, 'set', 'merged', 1);
 c(10.2, '', 'merge', 1, null, 'set', 'open_tickets', [T415, T419]);
 changes.sort((a, b) => a.t - b.t);

 const prefixOf = key => key.replace(/@\d+/g, '');
 const pathOf = key => prefixOf(key).replace(/\[\d+\]/g, '').replace(/\/$/, '');
 const declared = key => {
  const path = pathOf(key);
  if (!path) return design.state;
  return design.steps.filter(s => s.step === path)[0].runs.state;
 };
 const initial = d => d.default !== undefined ? d.default : ({ boolean: false, integer: 0, number: 0, array: [], object: {} }[[].concat(d.schema.type)[0]] ?? '');
 const copy = v => JSON.parse(JSON.stringify(v));

 const view = (key, t) => {
  const values = {}, entries = {}, units = [];
  declared(key).forEach(d => { values[d.name] = copy(initial(d)); });
  let n = 0;
  changes.filter(x => x.key === key && (t === undefined || x.t <= t)).forEach(x => {
   n++;
   values[x.name] = x.op === 'append' ? values[x.name].concat(copy(x.value)) : copy(x.value);
   const step = prefixOf(key) + x.step, e = entries[x.name] || (entries[x.name] = { changes: 0, writers: [], last: null });
   e.changes++;
   if (!e.writers.includes(step)) e.writers.push(step);
   e.last = Object.assign({ step, loop: x.loop }, x.item === null ? {} : { item: x.item }, { op: x.op, at: at(x.t) });
   let u = units.filter(r => r.step === step && r.loop === x.loop && (r.item ?? null) === x.item)[0];
   if (!u) units.push(u = Object.assign({ step, loop: x.loop }, x.item === null ? {} : { item: x.item }, { changes: {} }));
   u.changes[x.name] = (u.changes[x.name] || 0) + 1;
  });
  return { key, prefix: prefixOf(key), values, changes: n, entries, units };
 };
 const keys = changes.map(x => x.key).filter((k, i, all) => all.indexOf(k) === i).sort();
 const states = keys.map(k => view(k));

 const records = changes.map((x, i) => Object.assign({
  v: 1, id: 's' + (i + 1), seq: i + 1, at: at(x.t), session: 1, source: 'looprail', kind: 'state',
  step: prefixOf(x.key) + x.step, loop: x.loop, item: x.item, block: '',
  text: x.op + ' ' + x.name + ' ' + JSON.stringify(x.value), data: { op: x.op, name: x.name, value: x.value }
 }, x.key ? { loop_path: x.key + x.step } : {}));

 // start is the pointer of a run of a step that started at t, and the
 // state it saw then.
 const starts = {};
 const start = (key, step, loop, item, t) => {
  const p = 'steps/' + (key + step).replace(/\//g, '.') + '/' + loop + (item === null ? '' : '/items/' + item) + '/state.json';
  starts[p] = view(key, t - 0.01).values;
  return p;
 };
 const ran = (from, to) => ({ started: at(from), finished: at(to) });
 const step = (name, kind, more) => Object.assign({ name, path: pathOf(name), kind, status: 'passed', loops: 1 }, more);
 const labels = [T412, T415, T419].map(x => JSON.stringify(x));
 const steps = [
  step('plan', 'shell', Object.assign(ran(0.5, 1.5), { start_state: start('', 'plan', 1, null, 0.5) })),
  step('ticket', 'looprail', {
   status: 'running', started: at(1.6), labels,
   items: [{ index: 0, label: labels[0], status: 'passed' }, { index: 1, label: labels[1], status: 'passed' }, { index: 2, label: labels[2], status: 'running' }]
  }),
  step('ticket[0]/pass', 'shell', Object.assign(ran(1.9, 2.2), { loop_path: 'ticket@1[0]/pass', start_state: start('ticket@1[0]/', 'pass', 1, null, 1.9) })),
  step('ticket[0]/checks', 'looprail', Object.assign(ran(2.5, 3.5), { loop_path: 'ticket@1[0]/checks' })),
  step('ticket[0]/checks/test', 'shell', Object.assign(ran(2.8, 3.2), { loop_path: 'ticket@1[0]/checks@1/test', start_state: start('ticket@1[0]/checks@1/', 'test', 1, null, 2.8) })),
  step('ticket[1]/pass', 'shell', Object.assign(ran(5.9, 6.2), {
   loops: 2, loop_path: 'ticket@1[1]/pass', start_state: start('ticket@1[1]/', 'pass', 2, null, 5.9),
   attempts: [Object.assign({ kind: 'iteration', loop: 1, status: 'passed', start_state: start('ticket@1[1]/', 'pass', 1, null, 2.1) }, ran(2.1, 2.4))]
  })),
  step('ticket[1]/checks', 'looprail', Object.assign(ran(6.5, 7.5), {
   loops: 2, loop_path: 'ticket@1[1]/checks',
   rounds: [Object.assign({ n: 1, status: 'passed' }, ran(2.6, 3.5)), Object.assign({ n: 2, status: 'passed' }, ran(6.5, 7.5))]
  })),
  step('ticket@1[1]/checks@1/lint', 'shell', Object.assign(ran(3, 3.25), { earlier: true, loop_path: 'ticket@1[1]/checks@1/lint', start_state: start('ticket@1[1]/checks@1/', 'lint', 1, null, 3) })),
  step('ticket[1]/checks/lint', 'shell', Object.assign(ran(6.9, 7.05), { loop_path: 'ticket@1[1]/checks@2/lint', start_state: start('ticket@1[1]/checks@2/', 'lint', 1, null, 6.9) })),
  step('ticket[1]/collect', 'shell', Object.assign(ran(7.9, 8.2), {
   loops: 2, loop_path: 'ticket@1[1]/collect', labels: [JSON.stringify(vet)],
   items: [Object.assign({ index: 0, label: JSON.stringify(vet), status: 'passed', start_state: start('ticket@1[1]/', 'collect', 2, 0, 7.9) }, ran(7.9, 8.1))],
   attempts: [Object.assign({ kind: 'iteration', loop: 1, status: 'passed', labels: [JSON.stringify(lint), JSON.stringify(vet)] }, ran(3.9, 4.2))]
  })),
  step('ticket[1]/fix', 'shell', Object.assign(ran(8.4, 8.6), {
   loops: 2, loop_path: 'ticket@1[1]/fix', start_state: start('ticket@1[1]/', 'fix', 2, null, 8.4),
   attempts: [Object.assign({ kind: 'iteration', loop: 1, status: 'passed', start_state: start('ticket@1[1]/', 'fix', 1, null, 4.4) }, ran(4.4, 4.7))]
  })),
  step('ticket[2]/checks', 'looprail', { status: 'running', started: at(9), loop_path: 'ticket@1[2]/checks' }),
  step('ticket[2]/checks/test', 'shell', Object.assign(ran(9.4, 9.6), { loop_path: 'ticket@1[2]/checks@1/test' })),
  step('merge', 'shell', { status: 'running', started: at(9.9), start_state: start('', 'merge', 1, null, 9.9) })
 ];

 window.testStates = Object.assign(window.testStates || {}, starts);
 window.testStateRun = { changes, records, view, states, steps, at };
})();
