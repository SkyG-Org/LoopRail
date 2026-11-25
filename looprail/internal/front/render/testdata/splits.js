// splits.js drives the Line view of forks.toml, as looprail render draws
// it, and marks the body data-test="passed" when every check holds. The
// looprail takes no inputs, so no inputs stop forks its first steps: they
// are lanes all the same, joined by build, and the last steps are lanes
// that nothing joins, so they end at their last stops.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
window.addEventListener('error', e => { document.body.dataset.failure = e.message + ' at ' + e.lineno; });
document.addEventListener('DOMContentLoaded', async function () {
 const check = (ok, message) => { if (!ok) throw Error(message); };
 const until = async (ok, what) => {
  for (const end = Date.now() + 3000; !ok();) {
   if (Date.now() > end) throw Error('timed out waiting for ' + what);
   await new Promise(resolve => setTimeout(resolve, 10));
  }
 };
 const $ = (sel, el) => (el || document).querySelector(sel);
 const $$ = (sel, el) => [...(el || document).querySelectorAll(sel)];
 const items = () => $$('.rl-list > .rl-item, .rl-list > .rl-split').map(e => e.matches('.rl-split') ? '[' + $$('.rl-lane', e).map(l => $$('.rl-name', l).map(n => n.textContent).join(',')).join('|') + ']' : $('.rl-name', e).textContent);
 // mid is the height of a stop's shape in the line's drawing.
 const mid = it => {
  const r = $(':scope > .rl-row > .mini', it).getBoundingClientRect(), b = $('.rl-body').getBoundingClientRect();
  return r.top - b.top + r.height / 2;
 };
 const ys = d => { const n = d.match(/-?[\d.]+/g).map(Number); return [n[1], n[n.length - 1]]; };

 try {
  await new Promise(resolve => setTimeout(resolve, 0));
  await until(() => document.body.dataset.rail === 'on' && $$('.rl-svg path.e').length > 0, 'the line and its track');
  check(items().join(' ') === '[fetch,unpack|setup] build [docs|notes,post]', 'the line reads ' + items().join(' '));
  check($('.rl-split.is-first') && $('.rl-split.is-last'), 'the splits are not marked first and last');
  check(!$('.rl-also'), 'a stop says it also waits for ' + ($('.rl-also') && $('.rl-also').textContent));
  // The track and the lanes start at the first stops and end at the last
  // ones: no lane forks above the first split or joins below the last.
  const cys = $$('.rl-item').map(mid), lo = Math.min(...cys), hi = Math.max(...cys);
  for (const p of $$('.rl-svg path.e')) {
   const [a, z] = ys(p.getAttribute('d'));
   check(a >= lo - 0.5 && z <= hi + 0.5, 'a path runs from ' + a + ' to ' + z + ', outside the stops at ' + lo + ' to ' + hi + ': ' + p.getAttribute('d'));
  }
  const ends = $$('.rl-svg path.e').map(p => ys(p.getAttribute('d'))[1]);
  const post = mid($$('.rl-item').find(e => $('.rl-name', e).textContent === 'post'));
  check(ends.some(z => Math.abs(z - post) < 0.5), 'no lane ends at post');
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }
});
