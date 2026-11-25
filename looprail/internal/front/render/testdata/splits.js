// splits.js drives the Line view of forks.toml, as looprail render draws
// it, and marks the body data-test="passed" when every check holds. The
// looprail takes no inputs, so no inputs stop forks its first steps: they
// are lanes all the same, joined by build, and the last steps are lanes
// that nothing joins. Each split stacks its lanes as cards of one width,
// one under the other, each on one straight spur off the rail, which has
// no track above the first split's first spur or below the last split's
// last; a lane of two steps holds both in its card; and a lane stop's
// details open inside its card.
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
 const box = e => e.getBoundingClientRect();
 // mid is the height of a stop's shape in the line's drawing.
 const mid = it => {
  const r = box($(':scope > .rl-row > .mini', it)), b = box($('.rl-body'));
  return r.top - b.top + r.height / 2;
 };
 const stop = name => $$('.rl-item').find(e => $('.rl-name', e).textContent === name);
 // ys is the heights a path of the track holds: both ends of the rail, and
 // the one height of a spur.
 const ys = d => d.match(/-?[\d.]+/g).map(Number).filter((n, i, a) => /V/.test(d) ? i !== 0 : i === 1);

 try {
  await new Promise(resolve => setTimeout(resolve, 0));
  await until(() => document.body.dataset.rail === 'on' && $$('.rl-svg path.e').length > 0, 'the line and its track');
  check(items().join(' ') === '[fetch,unpack|setup] build [docs|notes,post]', 'the line reads ' + items().join(' '));
  check($('.rl-split.is-first') && $('.rl-split.is-last'), 'the splits are not marked first and last');
  check(!$('.rl-also'), 'a stop says it also waits for ' + ($('.rl-also') && $('.rl-also').textContent));
  const caps = $$('.rl-split').map(sp => $$('.rl-cap', sp).map(c => c.textContent).join('/'));
  check(caps.join('|') === '2 at once/all 2 join|2 at once', 'the splits are captioned ' + caps.join('|'));

  // The lanes: cards of one left edge and width, stacked, 46 px right of
  // the list's edge, where a stop's text starts.
  const list = box($('.rl-list'));
  for (const sp of $$('.rl-split')) {
   const ls = $$(':scope > .rl-lane', sp);
   ls.forEach((l, i) => {
    const r = box(l);
    check(Math.abs(r.left - list.left - 46) < 1 && Math.abs(r.right - list.right) < 1, 'a lane runs from ' + (r.left - list.left) + ' to ' + (r.right - list.left) + ' of the list');
    if (i) check(r.top >= box(ls[i - 1]).bottom - 0.5, 'a lane starts above the bottom of the lane before it');
   });
  }
  const two = $$('.rl-lane').find(l => $$(':scope > .rl-item', l).length === 2 && $('.rl-name', l).textContent === 'fetch');
  check(two && $$(':scope > .rl-item .rl-name', two).map(n => n.textContent).join() === 'fetch,unpack', 'fetch and unpack are not one lane, in order');

  // One straight spur per lane, level with its first shape, and no curve.
  const paths = $$('.rl-svg path.e'), spurs = paths.filter(p => /^M[\d.]+ [\d.]+H[\d.]+$/.test(p.getAttribute('d')));
  check(!paths.some(p => /[CQ]/.test(p.getAttribute('d'))), 'a path has a curve');
  check(spurs.length === 4, 'the splits have ' + spurs.length + ' spurs, not 4');
  const firsts = $$('.rl-lane').map(l => mid($(':scope > .rl-item', l)));
  spurs.forEach((p, i) => check(Math.abs(ys(p.getAttribute('d'))[0] - firsts[i]) < 0.5, 'spur ' + i + ' is not level with its lane\'s first shape'));
  // The rail runs from the first spur to the last: no track above the
  // split that starts the line, none below the one that ends it.
  const rail = paths.filter(p => /^M[\d.]+ [\d.]+V[\d.]+$/.test(p.getAttribute('d')));
  check(rail.length === 1, 'the line has ' + rail.length + ' rails');
  const [a, z] = ys(rail[0].getAttribute('d'));
  check(Math.abs(a - mid(stop('fetch'))) < 0.5 && Math.abs(z - mid(stop('notes'))) < 0.5, 'the rail runs from ' + a + ' to ' + z + ', not from fetch to notes');
  for (const p of paths) for (const y of ys(p.getAttribute('d'))) check(y >= a - 0.5 && y <= z + 0.5, 'a path runs outside the first and last spurs: ' + p.getAttribute('d'));

  // A lane stop's details open under its line, inside its card.
  stop('unpack').querySelector('.rl-row').click();
  await until(() => $('.rl-det'), 'the details of unpack');
  const det = box($('.rl-det')), card = box(two);
  check($('.rl-det').closest('.rl-lane') === two && det.left >= card.left && det.right <= card.right && det.bottom <= card.bottom, 'the details of unpack are not inside its card');
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }
});
