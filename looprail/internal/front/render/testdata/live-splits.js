// live-splits.js feeds the live page of forks.toml a faked run and checks
// its splits on the Line view: the first steps, which no step forks, and
// the last ones, which no step joins, are lanes stacked as cards, each
// with one straight spur off the rail, in the state of the stop its lane
// is at, as is the card's edge; the track inside a lane of two steps is
// travelled past the stop that is done; and the rail starts at the first
// spur and ends at the last.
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
 // ys is the heights a path of the track holds: both ends of the rail, and
 // the one height of a spur.
 const ys = d => d.match(/-?[\d.]+/g).map(Number).filter((n, i) => /V/.test(d) ? i !== 0 : i === 1);
 const spurs = () => $$('.rl-svg path.rl-lane');
 const lanes = st => spurs().filter(p => p.classList.contains('st-' + st)).length;
 const cards = () => $$('.rl-split > .rl-lane');
 // colour is what the CSS colour c computes to on the Line.
 const colour = c => { const e = document.createElement('span'); e.style.color = c; $('.railhost .line').append(e); const v = getComputedStyle(e).color; e.remove(); return v; };

 await until(() => document.body.dataset.rail === 'on' && stop('fetch'), 'the Line view');
 check(items().join(' ') === '[fetch,unpack|setup] build [docs|notes,post]', 'the line reads ' + items().join(' '));
 check(!$('.rl-also'), 'a stop says it also waits for ' + ($('.rl-also') && $('.rl-also').textContent));
 await send({ type: 'snapshot', run: { state: 'running', loop: 'forks' }, steps: ids.map(p => step(p, 'pending').step), requests: [] });

 // Each lane of the first split in the state of the stop it is at.
 await send(step('fetch', 'passed'));
 await send(step('unpack', 'running'));
 await send(step('setup', 'passed'));
 check(stop('unpack').classList.contains('st-running') && stop('setup').classList.contains('st-passed'), 'the lane stops do not show their states');
 check(lanes('running') === 1 && lanes('passed') === 1, 'the first lanes are drawn ' + spurs().map(p => p.getAttribute('class')).join(', '));
 check(cards()[0].classList.contains('st-running') && cards()[1].classList.contains('st-passed'), 'the cards are ' + cards().map(c => c.className).join(', '));
 check(getComputedStyle(cards()[0]).borderLeftColor === colour('var(--st-running)'), 'the running lane\'s edge is not in the running colour');
 // The track inside the lane of fetch and unpack, travelled past fetch.
 const track = getComputedStyle(stop('fetch'), '::after');
 check(track.content !== 'none' && track.backgroundColor === colour('var(--st-passed)'), 'the track past fetch is ' + track.content + ' ' + track.backgroundColor);
 check(getComputedStyle(stop('unpack'), '::after').content === 'none', 'the track runs on past the last stop of a lane');
 await send(step('unpack', 'passed'));
 await send(step('build', 'passed'));
 check($('.rl-svg path.rl-gone'), 'the track is not drawn as travelled');

 // And of the last split, which nothing joins.
 await send(step('docs', 'failed'));
 await send(step('notes', 'passed'));
 await send(step('post', 'running'));
 check(lanes('failed') === 1 && lanes('running') === 1, 'the last lanes are drawn ' + spurs().map(p => p.getAttribute('class')).join(', '));
 // Exactly one straight spur per lane, level with its lane's first shape.
 check(spurs().length === cards().length && cards().length === 4, spurs().length + ' spurs for ' + cards().length + ' lanes');
 spurs().forEach((p, i) => {
  const d = p.getAttribute('d'), first = $(':scope > .rl-item', cards()[i]);
  check(/^M[\d.]+ [\d.]+H[\d.]+$/.test(d) && Math.abs(ys(d)[0] - mid(first)) < 0.5, 'spur ' + i + ' is ' + d + ', not level with ' + first.dataset.path);
 });
 check(!$$('.rl-svg path.e').some(p => /[CQ]/.test(p.getAttribute('d'))), 'a path of a split has a curve');
 // The rail starts at the first spur and ends at the last: none above the
 // split that starts the line, none below the one that ends it.
 const lo = mid(stop('fetch')), hi = mid(stop('notes'));
 for (const p of $$('.rl-svg path.e:not(.fail)')) for (const y of ys(p.getAttribute('d'))) {
  check(y >= lo - 0.5 && y <= hi + 0.5, 'a path runs outside the first and last spurs at ' + lo + ' to ' + hi + ': ' + p.getAttribute('d'));
 }
 const rail = $$('.rl-svg path.e:not(.rl-lane):not(.rl-gone):not(.fail)');
 check(rail.length === 1 && Math.abs(ys(rail[0].getAttribute('d'))[1] - hi) < 0.5, 'the rail does not end at the last spur: ' + rail.map(p => p.getAttribute('d')).join(' '));
 pass();
});
