// site.js drives the landing page, site/index.html, in a headless browser
// and marks the body data-test="passed" when every check holds. The query
// says what the browser was started with: dark (--force-dark-mode),
// reduced (--force-prefers-reduced-motion) and phone (the page sits in a
// 375 px frame, as a headless window is never narrower than 500 px).
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
window.addEventListener('error', e => { document.body.dataset.failure = e.message + ' at ' + e.lineno; });
const query = new URLSearchParams(location.search);
window.addEventListener('load', async function () {
 const dark = query.has('dark'), reduced = query.has('reduced'), phone = query.has('phone');
 const check = (ok, message) => { if (!ok) throw Error(message); };
 const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
 const until = async (ok, what, ms) => {
  for (const end = Date.now() + (ms || 3000); !ok();) {
   if (Date.now() > end) throw Error('timed out waiting for ' + what);
   await sleep(20);
  }
 };
 const $ = (sel, el) => (el || document).querySelector(sel);
 const $$ = (sel, el) => [...(el || document).querySelectorAll(sel)];
 const click = e => { check(e, 'nothing to click'); e.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window })); };
 const style = (e, pseudo) => getComputedStyle(e, pseudo);
 const at = e => { const m = /translate\(([-\d.]+) ([-\d.]+)\)/.exec(e.getAttribute('transform') || ''); return m ? { x: +m[1], y: +m[2] } : null; };
 const bg = dark ? 'rgb(31, 22, 17)' : 'rgb(255, 250, 240)';

 // What the ride and the mock did, as it happened.
 const seen = new Set();
 const note = () => {
  $$('#rail .stop.hero').forEach((s, i) => { for (const st of ['running', 'passed', 'failed']) if (s.classList.contains('st-' + st)) seen.add('hero' + i + ':' + st); });
  if ($('#hot') && $('#hot').classList.contains('fail')) seen.add('back');
  $$('.rl-item').forEach(it => { for (const st of ['running', 'asking', 'passed', 'failed']) if (it.classList.contains('st-' + st)) seen.add(it.id + ':' + st); });
  if ($('.tr-div')) seen.add('divider');
 };
 new MutationObserver(note).observe(document.body, { subtree: true, attributes: true, attributeFilter: ['class'], childList: true });

 try {
  check(matchMedia('(prefers-reduced-motion: reduce)').matches === reduced, 'the browser did not apply prefers-reduced-motion as asked');
  check(matchMedia('(prefers-color-scheme: dark)').matches === dark, 'the browser did not apply the dark scheme as asked');
  check(style(document.body).backgroundColor === bg, 'the page is not on the ' + (dark ? 'dark' : 'light') + ' --bg: ' + style(document.body).backgroundColor);
  check(innerWidth === (phone ? 375 : 1200), 'the page is ' + innerWidth + ' px wide');
  check(document.documentElement.scrollWidth <= innerWidth, 'the page scrolls sideways: ' + document.documentElement.scrollWidth + ' px in ' + innerWidth);

  // The rail: the track, five stops in the hero, a chip per section after it, and the robot.
  check($('#rail #track') && $('#rail #bot'), 'the rail has no track or no robot');
  check($$('#rail .stop.hero').length === 5, 'the hero rail does not have five stops');
  check($$('#rail .stop.chip').length === $$('[data-chip]').length - 1, 'a section has no chip on the rail');
  check($$('#rail .stop .mini').length === 10 && $$('#fig [data-mini] .mini').length === 7, 'the kit did not draw every shape');
  check(!!$('#rail .stop.hero .mini.k-agent'), 'the code stop is not the robot');

  // Narrow screens drop the sticky header and figure; the figure scrolls in its own box.
  const fig = $('#fig');
  check(style($('.top')).position === (phone ? 'static' : 'sticky'), 'the header is ' + style($('.top')).position);
  check(style(fig).position === (phone ? 'static' : 'sticky'), 'the figure is ' + style(fig).position);
  if (phone) {
   check(style($('.hint', fig)).display === 'block', 'the swipe hint is hidden on a phone');
   check(fig.scrollWidth > fig.clientWidth && style(fig).overflowX === 'auto', 'the figure does not scroll in its own box');
  } else check(style($('.hint', fig)).display === 'none', 'the swipe hint shows on a wide screen');

  // The Read figure keeps its sublabels at every width.
  check($$('#fig .sub').length === 7 && $$('#fig .sub').every(s => style(s).display !== 'none'), 'the Read figure hides its sublabels');

  // The chips sit beside their headings and the track reaches the page's
  // foot, also after the page grows, as when the operator disclosure opens.
  const aligned = () => {
   const page = $('#page').getBoundingClientRect(), chips = $$('#rail .stop.chip');
   if (+$('#rail').getAttribute('height') !== $('#page').offsetHeight) return false;
   return $$('[data-chip]').slice(1).every((sec, i) => {
    const h = $('h2', sec).getBoundingClientRect(), ring = $('rect.ring', chips[i]);
    return Math.abs(+ring.getAttribute('y') + +ring.getAttribute('height') / 2 - (h.top - page.top + Math.min(h.height, 44) / 2)) < 2;
   });
  };
  check(aligned(), 'the chips are not beside their headings');
  const op = $('details.op'), before = $('#read h2').getBoundingClientRect().top;
  op.open = true;
  check($('#read h2').getBoundingClientRect().top > before + 20, 'opening the operator disclosure did not grow the page');
  await until(aligned, 'the chips to follow their headings after the disclosure opened');
  op.open = false;
  await until(aligned, 'the chips to follow their headings after the disclosure closed');

  // Read: focusing each callout, in order, highlights its part of the figure and its TOML.
  const notes = $$('.note');
  check(notes.map(n => n.dataset.n).join('') === '1234567' && notes.every(n => n.tabIndex === 0), 'the callouts are not seven, in order, each focusable');
  for (const n of notes) {
   n.focus({ preventScroll: true });
   check(document.activeElement === n, 'callout ' + n.dataset.n + ' does not take focus');
   check(fig.classList.contains('has-hi'), 'focusing callout ' + n.dataset.n + ' does not dim the figure');
   check($$('#fig [data-n].hi').length > 0 && $$('#fig [data-n].hi').every(g => g.dataset.n === n.dataset.n), 'focusing callout ' + n.dataset.n + ' highlights the wrong part of the figure');
   check($$('pre [data-n="' + n.dataset.n + '"]').every(s => s.classList.contains('hi')) && !$('pre [data-n]:not([data-n="' + n.dataset.n + '"]).hi'), 'focusing callout ' + n.dataset.n + ' highlights the wrong TOML');
  }
  notes[6].blur();
  check(!fig.classList.contains('has-hi') && !$('.hi'), 'leaving the callouts keeps a highlight');
  $('#fig g[data-n="6"]').dispatchEvent(new MouseEvent('mouseenter'));
  check($('.note[data-n="6"]').classList.contains('hi') && $('pre [data-n="6"]').classList.contains('hi'), 'hovering the on_fail path does not light its callout and TOML');
  $('#fig g[data-n="6"]').dispatchEvent(new MouseEvent('mouseleave'));
  check(!$('.hi'), 'leaving the figure keeps a highlight');
  window.scrollTo({ top: 0, behavior: 'instant' });

  // The theme button flips the page and remembers the choice as render's page does.
  const toggle = $('#theme-toggle');
  click(toggle);
  check(document.documentElement.dataset.theme === (dark ? 'light' : 'dark'), 'the theme button did not flip the theme');
  check(style(document.body).backgroundColor === (dark ? 'rgb(255, 250, 240)' : 'rgb(31, 22, 17)'), 'the flipped theme did not repaint the page');
  check(localStorage.getItem('looprail-theme') === document.documentElement.dataset.theme, 'the theme choice is not saved as looprail-theme');
  click(toggle);
  check(style(document.body).backgroundColor === bg, 'flipping back did not restore the theme');

  // The robot's eye follows the pointer.
  const pupil = $('#pupil'), eye = () => ({ x: +pupil.getAttribute('cx'), y: +pupil.getAttribute('cy') });
  window.dispatchEvent(new PointerEvent('pointermove', { clientX: 0, clientY: 0 }));
  check(eye().x < 4 && eye().y < 3, 'the eye does not look up and left at the pointer: ' + JSON.stringify(eye()));
  window.dispatchEvent(new PointerEvent('pointermove', { clientX: innerWidth - 1, clientY: innerHeight - 1 }));
  check(eye().x > 4 && eye().y > 4, 'the eye does not look down and right at the pointer: ' + JSON.stringify(eye()));

  if (reduced) await stillChecks(); else await rideChecks();

  // The scroll drives the robot from chip to chip.
  // A rebuild replaces the rail's elements, so each check reads them anew.
  const why = $('#why'), chips = () => $$('#rail .stop.chip'), parked = at($('#bot'));
  window.scrollTo({ top: why.getBoundingClientRect().top + scrollY - 100, behavior: 'instant' });
  window.dispatchEvent(new Event('scroll'));
  await until(() => chips()[3].classList.contains('st-running'), 'the why chip to run', 4000);
  check(chips().slice(0, 3).every(c => c.classList.contains('st-passed')) && chips()[4].classList.contains('st-pending'), 'the chips before why are not passed and the one after pending');
  const bot = at($('#bot')), chip = $('rect.ring', chips()[3]);
  const chipY = +chip.getAttribute('y') + +chip.getAttribute('height') / 2;
  if (reduced) check(bot.x === parked.x && bot.y === parked.y, 'with reduced motion the robot left code');
  else check(Math.abs(bot.y - chipY) < 4, 'the robot did not ride to the why chip: ' + bot.y + ' for ' + chipY);
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }

 // rideChecks: the hero ride is rejected at review, goes back along the
 // dashed path to code and ships, while the mock fails a check, sends the
 // run back, and obeys Pause, Resume and Kill.
 async function rideChecks() {
  check(style($('#hot')).animationName === 'drift', 'the hot track does not drift');
  await until(() => seen.has('divider'), 'the mock to send the run back', 9000);
  check(seen.has('it-checks:failed') && $$('#msvg path.e.fail').length + $$('.tr-div').length > 0, 'the mock never failed checks');
  const tags = new Set($$('#trail .tg').map(t => t.textContent));
  for (const t of ['$', 'tool', 'out', 'msg']) check(tags.has(t), 'the trail has no ' + t + ' record: ' + [...tags].join(' '));
  check($('#newpill').textContent !== '0 new', 'the trail pill counts nothing new');
  check(+$('#mpupil').getAttribute('cy') > 20, 'the Line head robot does not look down at the active stop');
  check(style($('.rl-item.is-active > .rl-row > .mini')).animationName === 'rl-pulse', 'the active stop does not pulse');
  check(style($('#runstate'), '::before').animationName === 'live-pulse', 'the running pill does not pulse');

  const pause = $('#pause'), kill = $('#kill'), pill = () => $('#runstate').textContent, count = () => $$('#trail .tr-r').length;
  click(pause);
  check(pill() === 'pausing' && pause.textContent === 'Resume', 'Pause did not start pausing');
  await until(() => pill() === 'paused', 'the run to pause', 3000);
  const held = count();
  await sleep(1500);
  check(count() === held, 'a paused run went on');
  click(pause);
  check(pill() === 'running' && pause.textContent === 'Pause', 'Resume did not resume');
  await until(() => count() > held, 'the resumed run to go on', 2000);
  click(kill);
  check(kill.textContent === 'Kill the run?' && pill() === 'running', 'Kill did not ask first');
  click(kill);
  check(pill() === 'killed' && pause.hidden && kill.textContent === 'Replay', 'Kill did not end the run');
  check(style($('#mon .cont')).display === 'block' && $('#mon .cont').textContent.includes('looprail run --continue'), 'a killed run does not show how to continue it');
  check($$('.tr-div').some(d => d.textContent === 'looprail: a person killed the run'), 'the trail does not record the kill');
  click(kill);
  check(pill() === 'running' && !pause.hidden && count() === 0, 'Replay did not start the mock again');

  await until(() => seen.has('hero3:failed') && seen.has('back') && seen.has('hero4:running'), 'the ride to be rejected at review, go back and ship', 9000);
 }

 // stillChecks: with reduced motion nothing drifts, pulses or rides: the
 // robot stays at code, and the mock holds its first steps.
 async function stillChecks() {
  const stops = $$('#rail .stop.hero'), parked = at($('#bot'));
  check(stops[0].classList.contains('st-passed') && stops[1].classList.contains('st-running'), 'with reduced motion the robot is not parked at code');
  const ring = $('rect.ring', stops[1]), x = +ring.getAttribute('x') + +ring.getAttribute('width') / 2;
  check(Math.abs(parked.x - x) < 2, 'the robot is not at the code stop: ' + parked.x + ' for ' + x);
  for (const sel of ['#hot', '.stop.st-running .ring', '.rl-item.is-active > .rl-row > .mini']) check(style($(sel)).animationName === 'none', sel + ' still moves');
  check(style($('#runstate'), '::before').animationName === 'none', 'the running pill still pulses');
  const held = $$('#trail .tr-r').length;
  await sleep(2500);
  const now = at($('#bot'));
  check(now.x === parked.x && now.y === parked.y, 'the robot moved');
  check($$('#trail .tr-r').length === held && held > 0, 'the mock is not holding still');
  click($('#pause'));
  check($('#runstate').textContent === 'paused', 'Pause does not pause a held mock');
  click($('#pause'));
  check($('#runstate').textContent === 'running', 'Resume does not resume a held mock');
 }
});
