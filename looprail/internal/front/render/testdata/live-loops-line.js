// live-loops-line.js feeds the live page of ship.toml a faked run whose
// looprail step docs, which runs once and not per item, runs a second loop,
// and checks the Line view: its stop has a group per loop above its steps,
// the latest saying they are on the line below, where loop 1's state no
// longer shows, and loop 1 opens to its steps as they ended.
document.addEventListener('DOMContentLoaded', async function () {
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const stop = path => $(`.rl-item[data-path="${path}"]`);
 const groups = () => $$(':scope > .rl-lps .rl-loops > .rl-loop', stop('docs'));
 const frame = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
 // tap clicks and waits until ok holds, which says what it waits for.
 const tap = async (e, ok, what) => { click(e); await frame(); await until(ok, what); };
 const live = window.looprailLive;

 await until(() => document.body.dataset.rail === 'on' && stop('docs'), 'the Line view');
 await send({
  type: 'snapshot', run: { state: 'running', loop: 'ship', inputs: { '': {} } }, requests: [],
  steps: [
   { name: 'docs', path: 'docs', kind: 'looprail', status: 'running', loops: 1, started: at(0), rounds: [{ n: 1, name: 'loop 1', status: 'running', started: at(0) }] },
   { name: 'docs/stale', path: 'docs/stale', kind: 'decision-model', status: 'passed', loops: 1, started: at(1), finished: at(2), loop_path: 'docs@1/stale' }
  ]
 });
 check(!$('.rl-lps', stop('docs')) && live.status('docs/stale') === 'passed', 'a looprail step that ran once shows loops');

 await send({ type: 'moved', name: 'docs/stale', to: 'docs@1/stale' });
 await send({ type: 'step', step: { name: 'docs@1/stale', path: 'docs/stale', kind: 'decision-model', status: 'passed', loops: 1, started: at(1), finished: at(2), loop_path: 'docs@1/stale', earlier: true } });
 await send({ type: 'step', step: { name: 'docs', path: 'docs', kind: 'looprail', status: 'running', loops: 2, started: at(10), rounds: [{ n: 1, name: 'loop 1', status: 'passed', started: at(0), finished: at(3) }, { n: 2, name: 'loop 2', status: 'running', started: at(10) }] } });
 let g = groups();
 check(g.length === 2 && !g[0].classList.contains('is-open') && g[1].classList.contains('is-open'), 'the loops of docs are ' + g.map(e => e.className).join('|'));
 check($('.rl-loop-body', g[1]).textContent.includes('on the line below'), 'the latest loop says ' + $('.rl-loop-body', g[1]).textContent);
 check(live.status('docs/stale') === null, 'loop 2\'s stale before it started shows ' + live.status('docs/stale'));

 await tap($('.rl-loop-lab', groups()[0]), () => groups()[0].classList.contains('is-open'), 'loop 1 open');
 const ns = $$('.rl-ns', groups()[0]);
 check(ns.length === 2 && ns[0].classList.contains('st-passed') && ns[1].classList.contains('st-pending'), 'loop 1\'s steps are ' + ns.map(e => e.className).join('|'));
 check(!document.body.dataset.failure, document.body.dataset.failure || '');
 pass();
});
