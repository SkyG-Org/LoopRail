// live-splits.js feeds the live page of forks.toml a faked run and checks
// its splits on the Line view: the first steps, which no step forks, and
// the last ones, which no step joins, are lanes, each lane in its own
// stop's state, and their track starts at the first stops and ends at the
// last ones.
document.addEventListener('DOMContentLoaded', async function () {
 const ids = ['fetch', 'unpack', 'setup', 'build', 'docs', 'notes', 'post'];
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const step = (path, status) => ({ type: 'step', step: Object.assign({ name: path, path, kind: 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }) });
 const stop = path => $(`.rl-item[data-path="${path}"]`);
 const items = () => $$('.rl-list > .rl-item, .rl-list > .rl-split').map(e => e.matches('.rl-split') ? '[' + $$('.rl-lane', e).map(l => $$(':scope > .rl-item .rl-name', l).map(n => n.textContent).join(',')).join('|') + ']' : $('.rl-name', e).textContent);
 const mid = it => {
  const r = $(':scope > .rl-row > .mini', it).getBoundingClientRect(), b = $('.railhost .rl-body').getBoundingClientRect();
  return r.top - b.top + r.height / 2;
 };
 const ys = d => { const n = d.match(/-?[\d.]+/g).map(Number); return [n[1], n[n.length - 1]]; };
 const lanes = st => $$('.rl-svg path.rl-lane.st-' + st).length;

 await until(() => document.body.dataset.rail === 'on' && stop('fetch'), 'the Line view');
 check(items().join(' ') === '[fetch,unpack|setup] build [docs|notes,post]', 'the line reads ' + items().join(' '));
 check(!$('.rl-also'), 'a stop says it also waits for ' + ($('.rl-also') && $('.rl-also').textContent));
 await send({ type: 'snapshot', run: { state: 'running', loop: 'forks' }, steps: ids.map(p => step(p, 'pending').step), requests: [] });

 // Each lane of the first split in its own stop's state.
 await send(step('fetch', 'passed'));
 await send(step('unpack', 'running'));
 await send(step('setup', 'passed'));
 check(stop('unpack').classList.contains('st-running') && stop('setup').classList.contains('st-passed'), 'the lane stops do not show their states');
 check(lanes('running') === 1 && lanes('passed') === 1, 'the first lanes are drawn ' + $$('.rl-svg path.rl-lane').map(p => p.getAttribute('class')).join(', '));
 await send(step('unpack', 'passed'));
 await send(step('build', 'passed'));
 check($('.rl-svg path.rl-gone'), 'the track is not drawn as travelled');

 // And of the last split, whose lanes end at their last stops.
 await send(step('docs', 'failed'));
 await send(step('notes', 'passed'));
 await send(step('post', 'running'));
 check(lanes('failed') === 1 && lanes('running') === 1, 'the last lanes are drawn ' + $$('.rl-svg path.rl-lane').map(p => p.getAttribute('class')).join(', '));
 const cys = $$('.rl-item[data-path]').map(mid), lo = Math.min(...cys), hi = Math.max(...cys);
 for (const p of $$('.rl-svg path.e:not(.fail)')) {
  const [a, z] = ys(p.getAttribute('d'));
  check(a >= lo - 0.5 && z <= hi + 0.5, 'a path runs from ' + a + ' to ' + z + ', outside the stops at ' + lo + ' to ' + hi + ': ' + p.getAttribute('d'));
 }
 const end = ys($('.rl-svg path.rl-lane.st-running').getAttribute('d'))[1];
 check(Math.abs(end - mid(stop('post'))) < 0.5, 'the lane of notes ends at ' + end + ', not at post');
 pass();
});
