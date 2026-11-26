// live-loops.js feeds the live page of rows.toml a faked run whose for_each
// looprail step region runs three loops, and checks the groups the Line
// view draws for them: none while it ran once; once it runs again, one
// group per loop, the latest open and the ones before folded, each with how
// it ended, its items and when it ran; the new loop's steps waiting until
// they start, never showing the loop before's state; and a loop before
// opened to its own rows and their steps, as the server moved them.
document.addEventListener('DOMContentLoaded', async function () {
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail', zones: 'shell', zone: 'looprail' };
 const base = name => name.split('/').pop().replace(/\[\d+\]$/, '');
 const view = (name, status, more) => Object.assign({
  name, path: name.replace(/@\d+/g, '').replace(/\[\d+\]/g, ''), kind: kinds[base(name)] || 'shell', status, loops: status === 'pending' ? 0 : 1
 }, status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 const step = (name, status, more) => ({ type: 'step', step: view(name, status, more) });
 const stop = path => $(`.rl-item[data-path="${path}"]`);
 const groups = () => $$(':scope > .rl-fes .rl-loops > .rl-loop', stop('region'));
 const head = g => $('.rl-loop-head', g).textContent;
 const rowsOf = g => $$(':scope > .rl-loop-body > .rl-fe > .rl-fe-rows > .rl-r', g);
 const track = (row, name) => $$('.rl-ms', row).filter(b => $('.rl-ms-n', b).textContent === name)[0];
 const frame = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
 // tap clicks and waits until ok holds, which says what it waits for.
 const tap = async (e, ok, what) => { click(e); await frame(); await until(ok, what); };

 await until(() => document.body.dataset.rail === 'on' && stop('region'), 'the Line view');

 // Loop 1 runs: one loop shows no groups, as a step that ran once.
 await send({
  type: 'snapshot', run: { state: 'running', loop: 'rows', inputs: { '': {} } }, requests: [],
  steps: [view('plan', 'passed'), view('check', 'passed', { labels: ['"dns"'], items: [{ index: 0, status: 'passed' }] }),
   view('region', 'running', { labels: ['{"region":"eu"}'], rounds: [{ n: 1, name: 'loop 1', status: 'running', started: at(0) }] })]
 });
 await send(step('region[0]/zones', 'passed', { loop_path: 'region@1[0]/zones' }));
 await send(step('region[0]/zone', 'running', { loop_path: 'region@1[0]/zone', labels: ['{"zone":"a"}'] }));
 await send(step('region[0]/zone[0]/canary', 'passed', { loop_path: 'region@1[0]/zone@1[0]/canary' }));
 check(!$('.rl-loops', stop('region')) && $$(':scope > .rl-fes .rl-fe-rows > .rl-r', stop('region')).length === 1, 'a looprail step that ran once shows loops');

 // Loop 1 ends, and the gate sends the run back: region runs loop 2. The
 // server moves loop 1's steps under their loop paths.
 await send(step('region[0]/zone', 'passed', { loop_path: 'region@1[0]/zone', labels: ['{"zone":"a"}'], items: [{ index: 0, status: 'passed' }] }));
 for (const [from, to] of [['region[0]/zones', 'region@1[0]/zones'], ['region[0]/zone', 'region@1[0]/zone'], ['region[0]/zone[0]/canary', 'region@1[0]/zone@1[0]/canary']]) {
  await send({ type: 'moved', name: from, to });
 }
 await send(step('region@1[0]/zones', 'passed', { loop_path: 'region@1[0]/zones', earlier: true }));
 await send(step('region@1[0]/zone', 'passed', { loop_path: 'region@1[0]/zone', earlier: true, labels: ['{"zone":"a"}'], items: [{ index: 0, status: 'passed' }], rounds: [{ n: 1, name: 'loop 1', status: 'passed', items: 1 }] }));
 await send(step('region@1[0]/zone@1[0]/canary', 'passed', { loop_path: 'region@1[0]/zone@1[0]/canary', earlier: true }));
 await send(step('region', 'running', {
  loops: 2, started: at(10), labels: ['{"region":"eu"}', '{"region":"us"}'],
  attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(0), finished: at(5), labels: ['{"region":"eu"}'], items: [{ index: 0, status: 'passed' }] }],
  rounds: [{ n: 1, name: 'loop 1', status: 'passed', started: at(0), finished: at(5), items: 1 }, { n: 2, name: 'loop 2', status: 'running', started: at(10) }]
 }));
 let g = groups();
 check(g.length === 2 && head(g[0]).startsWith('loop 1') && head(g[1]).startsWith('loop 2'), 'the loops of region are ' + g.map(head).join('|'));
 check(g[0].classList.contains('st-passed') && head(g[0]).includes('1 item') && /\d\d:\d\d–\d\d:\d\d/.test(head(g[0])), 'loop 1 says ' + head(g[0]));
 check(!g[0].classList.contains('is-open') && g[1].classList.contains('is-open'), 'the latest loop is not the one open');
 check(!L().step('region[0]/zones') && L().step('region@1[0]/zones').status === 'passed', 'the server\'s move left the views as ' + L().all().map(v => v.name).join());
 check(!L().executions('region/zones').length, 'a step of loop 1 is drawn at its path: ' + L().executions('region/zones').map(v => v.name).join());

 // The new loop's steps wait until they start: none shows loop 1's state.
 let rows = rowsOf(g[1]);
 check(rows.length === 2, 'loop 2 has ' + rows.length + ' rows');
 const zones = track(rows[0], 'zones');
 check(zones && zones.classList.contains('st-pending'), 'loop 2\'s zones before it started is ' + (zones && zones.className));
 await send(step('region[0]/zones', 'running', { loops: 1, started: at(11), loop_path: 'region@2[0]/zones' }));
 check(track(rowsOf(groups()[1])[0], 'zones').classList.contains('st-running'), 'loop 2\'s zones does not run');

 // Loop 1 opens to its own rows, and an item's own line to its steps as
 // loop 1 left them.
 await tap($('.rl-loop-lab', groups()[0]), () => groups()[0].classList.contains('is-open'), 'loop 1 open');
 g = groups();
 check(g[0].classList.contains('is-open'), 'loop 1 did not open');
 rows = rowsOf(g[0]);
 check(rows.length === 1 && $('.rl-r-name', rows[0]).textContent === 'eu' && rows[0].classList.contains('st-passed'), 'loop 1\'s rows are ' + rows.map(r => r.textContent).join('|'));
 check(track(rows[0], 'zones').classList.contains('st-passed') && track(rows[0], 'zone').classList.contains('st-passed'), 'loop 1\'s track is ' + $$('.rl-ms', rows[0]).map(b => b.className).join('|'));
 await tap($('.rl-r-lab', rows[0]), () => $('.rl-nest', groups()[0]), 'loop 1\'s item line');
 const nest = $('.rl-nest', groups()[0]);
 check(nest && $$('.rl-ns', nest).map(e => e.className).every(c => c.includes('st-passed')), 'loop 1\'s item line is ' + (nest && nest.innerHTML));

 // A third loop, seen only from its steps' events, adds its group.
 await send({ type: 'moved', name: 'region[0]/zones', to: 'region@2[0]/zones' });
 await send(step('region@2[0]/zones', 'passed', { loop_path: 'region@2[0]/zones', earlier: true }));
 await send(step('region', 'passed', {
  loops: 3, started: at(20), finished: at(30), labels: ['{"region":"eu"}'],
  rounds: [{ n: 1, name: 'loop 1', status: 'passed', started: at(0), finished: at(5), items: 1 }, { n: 2, name: 'loop 2', status: 'failed', started: at(10), finished: at(15), items: 2 }, { n: 3, name: 'loop 3', status: 'passed', started: at(20), finished: at(30), items: 1 }]
 }));
 g = groups();
 check(g.length === 3 && g[1].classList.contains('st-failed') && head(g[1]).includes('2 items') && g[2].classList.contains('is-open'), 'the three loops are ' + g.map(e => e.className + ':' + head(e)).join('|'));
 check(!document.body.dataset.failure, document.body.dataset.failure || '');
 pass();
});

function L() { return window.looprailLive; }
