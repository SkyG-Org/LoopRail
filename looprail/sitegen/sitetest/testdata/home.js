// home.js drives the built Home, index.html, in a headless browser, after
// guard.js, and marks the body data-test="passed" when every check holds and
// guard.js noted nothing. The query says what the tab emulates: dark
// (browsertest.Dark), reduced (browsertest.ReducedMotion) and phone (the
// page sits in a 375 px frame, as a headless window is never narrower than
// 500 px). A window over 1500 px tall shows several sections at the top of
// the page. With ?phase=reload, Home is the frame the checks open after
// they chose dark, moss and deuteranopia in the Theme dialog: it notes the
// look the page has when its body starts, after the head's scripts and
// before any of the body's, and posts it to the parent.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
window.addEventListener('error', e => { document.body.dataset.failure = e.message + ' at ' + e.lineno; });
const query = new URLSearchParams(location.search);
if (query.get('phase') === 'reload') {
 // The parent saved the choice, which a document in another process of the
 // browser does not always see: then the frame saves it itself and loads
 // again, so the look is judged on a load that found it saved.
 const tries = Number(query.get('tries') || 0), stored = localStorage.getItem('looprail-theme-style');
 if (stored !== 'moss' && tries < 3) {
  localStorage.setItem('looprail-theme', 'dark');
  localStorage.setItem('looprail-theme-style', 'moss');
  localStorage.setItem('looprail-color-vision', 'deuteranopia');
  location.replace('?phase=reload&tries=' + (tries + 1));
 } else {
  // The observer runs once the body is parsed in, before the parser runs
  // the body's first script.
  const root = document.documentElement, seen = new MutationObserver(() => {
   if (!document.body) return;
   seen.disconnect();
   const look = { theme: root.dataset.theme || '', palette: root.dataset.palette || '', vision: root.dataset.vision || '' };
   parent.postMessage({ look, background: getComputedStyle(document.body).backgroundColor, stored, tries }, '*');
  });
  seen.observe(root, { childList: true });
 }
}
window.addEventListener('load', async function () {
 if (query.get('phase') === 'reload') return;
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

 // Every 16 ms: where the robot is and on which track, whether its body is
 // inside the page's width, and the page's height while the disclosure is shut.
 const samples = [], heights = new Set();
 // aligned says the chips sit beside their headings and the track reaches the page's foot.
 let aligned = () => false;
 let outside = '', offStop = '';
 const chips = () => $$('#rail .stop.chip');
 const ringAt = s => { const r = $('rect.ring', s); return { x: +r.getAttribute('x') + +r.getAttribute('width') / 2, y: +r.getAttribute('y') + +r.getAttribute('height') / 2 }; };
 // parkedAt: the robot waits on the rail just above a chip, and on a hero stop.
 const parkedAt = (p, s) => { const c = ringAt(s); return Math.abs(p.x - c.x) < 1.5 && (s.classList.contains('hero') ? Math.abs(p.y - c.y) < 1.5 : p.y < c.y - 21 && p.y > c.y - 70); };
 setInterval(() => {
  const bot = $('#bot'), body = $('#body');
  if (!bot || !at(bot)) return;
  const p = at(bot), r = body.getBoundingClientRect();
  samples.push({ track: $('#track'), p });
  if (r.left < -0.5 || r.right > document.documentElement.clientWidth + 0.5) outside = outside || r.left.toFixed(1) + ' to ' + r.right.toFixed(1) + ' at ' + JSON.stringify(p);
  if (reduced && !$$('#rail .stop').some(s => parkedAt(p, s))) offStop = offStop || JSON.stringify(p);
  if ($('details.op').open) heights.add($('#page').offsetHeight);
 }, 16);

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
  check($$('#rail .stop .mini').length === 10 && $$('#fig [data-mini] .mini').length === 8, 'the kit did not draw every shape');
  check(!!$('#rail .stop.hero .mini.k-agent'), 'the code stop is not the robot');
  // At the top of the page the hero's tour plays, however tall the window: no chip runs.
  check(chips().every(c => c.classList.contains('st-pending')), 'at the top of the page a chip runs: ' + chips().map(c => c.getAttribute('class')).join(', '));

  // Narrow screens drop the sticky header and figure; the figure scrolls in its own box.
  const fig = $('#fig');
  check(style($('.top')).position === (phone ? 'static' : 'sticky'), 'the header is ' + style($('.top')).position);
  check(style(fig).position === (phone ? 'static' : 'sticky'), 'the figure is ' + style(fig).position);
  if (phone) {
   check(style($('.hint', fig)).display === 'block', 'the swipe hint is hidden on a phone');
   check(fig.scrollWidth > fig.clientWidth && style(fig).overflowX === 'auto', 'the figure does not scroll in its own box');
  } else check(style($('.hint', fig)).display === 'none', 'the swipe hint shows on a wide screen');

  // The Read figure keeps its sublabels at every width.
  check($$('#fig .sub').length === 9 && $$('#fig .sub').every(s => style(s).display !== 'none'), 'the Read figure hides its sublabels');

  // The chips sit beside their headings and the track reaches the page's
  // foot, also after the page grows, as when the operator disclosure opens.
  aligned = () => {
   const page = $('#page').getBoundingClientRect(), chips = $$('#rail .stop.chip');
   if (+$('#rail').getAttribute('height') !== $('#page').offsetHeight) return false;
   return $$('[data-chip]').slice(1).every((sec, i) => {
    const h = $('h2', sec).getBoundingClientRect(), ring = $('rect.ring', chips[i]);
    return Math.abs(+ring.getAttribute('y') + +ring.getAttribute('height') / 2 - (h.top - page.top + Math.min(h.height, 44) / 2)) < 2;
   });
  };
  check(aligned(), 'the chips are not beside their headings');
  const op = $('details.op'), before = $('#read h2').getBoundingClientRect().top;
  check(op.open, 'the operator disclosure is not open when the page loads');
  op.open = false;
  check($('#read h2').getBoundingClientRect().top < before - 20, 'closing the operator disclosure did not shrink the page');
  await until(aligned, 'the chips to follow their headings after the disclosure closed');
  op.open = true;
  await until(aligned, 'the chips to follow their headings after the disclosure opened');

  // Read: focusing each callout, in order, highlights its part of the figure and its TOML.
  const notes = $$('.note');
  check(notes.map(n => n.dataset.n).join(' ') === '1 2 3 4 5 6 7 8 9 10 11' && notes.every(n => n.tabIndex === 0), 'the callouts are not eleven, in order, each focusable');
  for (const n of notes) {
   n.focus({ preventScroll: true });
   check(document.activeElement === n, 'callout ' + n.dataset.n + ' does not take focus');
   check(fig.classList.contains('has-hi'), 'focusing callout ' + n.dataset.n + ' does not dim the figure');
   check($$('#fig [data-n].hi').length > 0 && $$('#fig [data-n].hi').every(g => g.dataset.n === n.dataset.n), 'focusing callout ' + n.dataset.n + ' highlights the wrong part of the figure');
   check($$('pre [data-n="' + n.dataset.n + '"]').every(s => s.classList.contains('hi')) && !$('pre [data-n]:not([data-n="' + n.dataset.n + '"]).hi'), 'focusing callout ' + n.dataset.n + ' highlights the wrong TOML');
  }
  notes[notes.length - 1].blur();
  check(!fig.classList.contains('has-hi') && !$('.hi'), 'leaving the callouts keeps a highlight');
  $('#fig g[data-n="6"]').dispatchEvent(new MouseEvent('mouseenter'));
  check($('.note[data-n="6"]').classList.contains('hi') && $('pre [data-n="6"]').classList.contains('hi'), 'hovering the on_fail path does not light its callout and TOML');
  $('#fig g[data-n="6"]').dispatchEvent(new MouseEvent('mouseleave'));
  check(!$('.hi'), 'leaving the figure keeps a highlight');
  window.scrollTo({ top: 0, behavior: 'instant' });

  // The Theme button opens its dialog with focus on Mode: under the button
  // and right-aligned to it, or on a phone a sheet across the bottom whose
  // controls are 44 px high. Each choice shows at once and is saved in the
  // browser under the run pages' keys; Escape closes the dialog and gives the
  // focus back to the button.
  const root = document.documentElement, opener = $('#theme-open'), dialog = $('#theme-dialog');
  const keys = ['looprail-theme', 'looprail-theme-style', 'looprail-color-vision'];
  check(opener && opener.getAttribute('aria-label') === 'Theme' && opener.getAttribute('aria-haspopup') === 'dialog' && opener.getAttribute('aria-expanded') === 'false', 'the Theme button is not named Theme');
  check(!root.dataset.theme && !root.dataset.palette && !root.dataset.vision && keys.every(k => localStorage.getItem(k) === null), 'a look is set with no choice saved');
  const ob = opener.getBoundingClientRect();
  check(ob.width >= 44 && ob.height >= 40, 'the Theme button is ' + ob.width + ' by ' + ob.height + ' px');
  check(dialog && !dialog.open, 'the page has no closed Theme dialog');
  opener.focus();
  click(opener);
  check(dialog.open && document.activeElement === $('#thm-mode') && opener.getAttribute('aria-expanded') === 'true', 'the dialog did not open with focus on Mode');
  check($$('#thm-mode option').length === 3 && $$('#thm-style option').length === 11 && $$('#thm-vision option').length === 4, 'the dialog does not offer the three choices');
  check($('[data-thm-status]', dialog).textContent === 'Saved in this browser', 'the status says ' + $('[data-thm-status]', dialog).textContent);
  check($('#thm-mode-hint').textContent === 'This device is in ' + (dark ? 'dark' : 'light') + ' mode now.', 'the Mode hint says ' + $('#thm-mode-hint').textContent);
  // The dialog is measured where it stays, once it has slid in.
  dialog.getAnimations().forEach(a => a.finish());
  const box = dialog.getBoundingClientRect();
  if (phone) {
   check(Math.abs(box.bottom - root.clientHeight) < 1 && Math.abs(box.left) < 1 && Math.abs(box.width - root.clientWidth) < 1, 'on a phone the dialog is not a sheet across the bottom: ' + JSON.stringify(box));
   for (const c of $$('select, button', dialog)) check(c.getBoundingClientRect().height >= 44, 'on a phone ' + (c.id || c.textContent) + ' is ' + c.getBoundingClientRect().height + ' px high');
   check(root.scrollWidth <= innerWidth && dialog.scrollWidth <= dialog.clientWidth, 'the open dialog scrolls sideways');
  } else {
   check(Math.abs(box.top - ob.bottom - 8) < 1.5 && Math.abs(box.right - ob.right) < 1.5, 'the dialog is not under the button, right-aligned to it: ' + JSON.stringify(box) + ' for ' + JSON.stringify(ob));
   check(Math.abs(box.width - 21.5 * parseFloat(style(root).fontSize)) < 1, 'the dialog is ' + box.width + ' px wide');
  }
  const pick = (choice, value) => { const s = $('#thm-' + choice); s.value = value; s.dispatchEvent(new Event('change', { bubbles: true })); };
  pick('mode', 'dark');
  check(root.dataset.theme === 'dark' && localStorage.getItem('looprail-theme') === 'dark' && style(document.body).backgroundColor === 'rgb(31, 22, 17)', 'Dark did not show and save: ' + style(document.body).backgroundColor);
  check($('#thm-mode-hint').textContent === 'Stays dark, whatever the device does.', 'the Mode hint under dark says ' + $('#thm-mode-hint').textContent);
  pick('style', 'moss');
  check(root.dataset.palette === 'moss' && localStorage.getItem('looprail-theme-style') === 'moss' && style(document.body).backgroundColor === 'rgb(22, 24, 15)', 'Moss did not show and save: ' + style(document.body).backgroundColor);
  const fill = style(root).getPropertyValue('--f-agent').trim();
  pick('vision', 'deuteranopia');
  check(root.dataset.vision === 'deuteranopia' && localStorage.getItem('looprail-color-vision') === 'deuteranopia', 'Deuteranopia did not show and save');
  check(style(root).getPropertyValue('--f-agent').trim() !== fill && style(document.body).backgroundColor === 'rgb(22, 24, 15)', 'the correction did not move the kinds alone');
  check($('[data-thm-status]', dialog).textContent === 'Saved in this browser', 'after the choices the status says ' + $('[data-thm-status]', dialog).textContent);
  // A page's script cannot press Escape; requestClose takes the path Escape does.
  /** @type {any} */ (dialog).requestClose();
  check(!dialog.open, 'Escape did not close the dialog');
  await until(() => document.activeElement === opener && opener.getAttribute('aria-expanded') === 'false', 'the closed dialog to give the focus back to the button', 10000);

  // Home loaded again, in a frame, has the look on <html> before its body's
  // first script runs, and Docs has it once loaded.
  const framed = (src, onload) => new Promise(resolve => {
   const frame = document.createElement('iframe');
   frame.style.cssText = 'position: fixed; left: 0; top: 0; width: 300px; height: 150px; border: 0; opacity: 0';
   const done = data => { frame.remove(); resolve(data); };
   if (onload) frame.addEventListener('load', () => done(onload(frame.contentDocument)));
   else window.addEventListener('message', function seen(e) {
    if (e.source !== frame.contentWindow) return;
    window.removeEventListener('message', seen);
    done(e.data);
   });
   frame.src = src;
   document.body.appendChild(frame);
  });
  const again = await framed('?phase=reload');
  check(again.look.theme === 'dark' && again.look.palette === 'moss' && again.look.vision === 'deuteranopia' && again.background === 'rgb(22, 24, 15)', 'Home loaded again did not start dark moss deuteranopia: ' + JSON.stringify(again));
  const docs = await framed('docs/index.html', d => ({ look: { ...d.documentElement.dataset }, background: getComputedStyle(d.body).backgroundColor }));
  check(docs.look.theme === 'dark' && docs.look.palette === 'moss' && docs.look.vision === 'deuteranopia' && docs.background === 'rgb(22, 24, 15)', 'Docs did not load dark moss deuteranopia: ' + JSON.stringify(docs));

  // Reset forgets the three choices, and a click on the backdrop closes the dialog.
  click(opener);
  check(dialog.open && $('#thm-style').value === 'moss', 'the dialog did not open again on the look chosen');
  click($('[data-thm-reset]', dialog));
  check(!root.dataset.theme && !root.dataset.palette && !root.dataset.vision && $('#thm-style').value === 'autumn' && keys.every(k => localStorage.getItem(k) === null), 'Reset did not return and keep the defaults');
  const sheet = dialog.getBoundingClientRect();
  dialog.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window, clientX: sheet.left + 2, clientY: sheet.top - 4 }));
  check(!dialog.open && document.activeElement === opener && opener.getAttribute('aria-expanded') === 'false', 'a click on the backdrop did not close the dialog and give the focus back');
  opener.blur();
  check(style(document.body).backgroundColor === bg, 'Reset did not restore the default look');

  // The robot's eye follows the pointer.
  const pupil = $('#pupil'), eye = () => ({ x: +pupil.getAttribute('cx'), y: +pupil.getAttribute('cy') });
  window.dispatchEvent(new PointerEvent('pointermove', { clientX: 0, clientY: 0 }));
  check(eye().x < 4 && eye().y < 3, 'the eye does not look up and left at the pointer: ' + JSON.stringify(eye()));
  window.dispatchEvent(new PointerEvent('pointermove', { clientX: innerWidth - 1, clientY: innerHeight - 1 }));
  check(eye().x > 4 && eye().y > 4, 'the eye does not look down and right at the pointer: ' + JSON.stringify(eye()));

  // The TOML is highlighted: headers, keys, strings, numbers, booleans and
  // templates each in a colour of their own, all readable on the pre.
  const toml = $('pre > span[data-n="1"]').parentElement, ink = {};
  const tokens = { h: '[[step.code]]', k: 'spec_version', s: '"briefs/code.md"', n: '5', t: '{{ inputs.branch }}' };
  for (const [c, text] of Object.entries(tokens)) check($$('.tk-' + c, toml).some(e => e.textContent === text), 'the TOML does not mark ' + text + ' as .tk-' + c);
  check(!$('pre [data-n] [data-n], .tk-h [class], .tk-k [class]'), 'a highlight span holds a callout or another token');
  const rgb = c => (c.match(/[\d.]+/g) || []).slice(0, 3).map(Number);
  const lum = c => { const v = rgb(c).map(x => x / 255).map(x => x <= .03928 ? x / 12.92 : ((x + .055) / 1.055) ** 2.4); return .2126 * v[0] + .7152 * v[1] + .0722 * v[2]; };
  const contrast = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + .05) / (Math.min(x, y) + .05); };
  for (const c of ['h', 'k', 's', 'n', 'b', 't']) {
   const probe = document.createElement('span');
   probe.className = 'tk-' + c; toml.appendChild(probe); ink[c] = style(probe).color; probe.remove();
   const ratio = contrast(ink[c], style(toml).backgroundColor);
   check(ratio >= 4.5, '.tk-' + c + ' reads at ' + ratio.toFixed(2) + ':1 on the pre');
  }
  check(new Set([...Object.values(ink), style(toml).color]).size === 7, 'two kinds of TOML token share a colour: ' + JSON.stringify(ink));

  if (reduced) await steppedChecks(); else await rideChecks();
  check(!outside, 'the robot left the page: its body spans ' + outside + ' in ' + document.documentElement.clientWidth);
  check(heights.size === 1, 'the page changed height while the mock played: ' + [...heights].join(' '));
  const problems = window.testProblems();
  check(!problems.length, problems.join('; '));
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }

 // chipTour: the scroll takes the robot to each section's chip in turn. It
 // waits just above the chip, its body clear of the heading's label and
 // title. A section the window cannot bring to the top, as in a tall window,
 // is passed over; the last one runs at the foot of the page.
 async function chipTour() {
  const secs = $$('[data-chip]').slice(1), most = document.documentElement.scrollHeight - innerHeight;
  for (const [i, sec] of secs.entries()) {
   const top = sec.getBoundingClientRect().top + scrollY - 100;
   if (top > most - 4 && i < secs.length - 1) continue;
   window.scrollTo({ top, behavior: 'instant' });
   window.dispatchEvent(new Event('scroll'));
   await until(() => chips()[i].classList.contains('st-running'), 'the ' + sec.id + ' chip to run', 4000);
   check(chips().slice(0, i).every(c => c.classList.contains('st-passed')) && chips().slice(i + 1).every(c => c.classList.contains('st-pending')), 'at ' + sec.id + ' the chips before are not passed and those after pending');
   const p = at($('#bot'));
   check(parkedAt(p, chips()[i]), 'the robot did not stop at the ' + sec.id + ' chip: ' + JSON.stringify(p) + ' for ' + JSON.stringify(ringAt(chips()[i])));
   const b = $('#body').getBoundingClientRect(), range = document.createRange();
   range.selectNodeContents($('h2', sec));
   for (const t of range.getClientRects()) check(b.right <= t.left || b.left >= t.right || b.bottom <= t.top || b.top >= t.bottom, 'at ' + sec.id + ' the robot covers its heading: body ' + [b.left, b.top, b.right, b.bottom].map(Math.round) + ', text ' + [t.left, t.top, t.right, t.bottom].map(Math.round));
  }
 }

 // rebuildChecks: the page grows while the robot rides from the last chip
 // up to Read's, which rebuilds the rail and moves Read down. The ride goes
 // on from where the robot is, without a jump, and ends at Read's chip
 // where it is now.
 async function rebuildChecks() {
  const op = $('details.op');
  op.open = false;
  await until(aligned, 'the chips to follow their headings after the disclosure closed');
  window.scrollTo({ top: $('#read').getBoundingClientRect().top + scrollY - 40, behavior: 'instant' });
  window.dispatchEvent(new Event('scroll'));
  await sleep(300);
  check(!chips()[2].classList.contains('st-running'), 'the ride to read ended within 300 ms');
  const old = $('#track'), mark = samples.length;
  op.open = true;
  await until(() => $('#track') !== old, 'the rail to be rebuilt as the page grew', 2000);
  await sleep(40);
  check(!chips()[2].classList.contains('st-running'), 'the rebuild ended the ride at once');
  await until(() => chips()[2].classList.contains('st-running'), 'the read chip to run after the rebuild', 4000);
  check(parkedAt(at($('#bot')), chips()[2]), 'after the rebuild the robot did not stop at the read chip where it now is');
  const ride = samples.slice(mark), jump = Math.max(...ride.slice(1).map((s, i) => Math.hypot(s.p.x - ride[i].p.x, s.p.y - ride[i].p.y)));
  check(jump < 100, 'the robot jumped ' + Math.round(jump) + ' px when the rail was rebuilt');
  await until(aligned, 'the chips to follow their headings after the disclosure opened');
 }
 // rideChecks: the hero ride is rejected at review, goes back along the
 // dashed path to code and ships, while the mock fails a check, sends the
 // run back, finishes, starts again, and obeys Pause, Resume and Kill. Once
 // the tour has played, the scroll drives the robot from chip to chip.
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
  await Promise.all([mockChecks(), (async () => {
   await until(() => seen.has('hero3:failed') && seen.has('back') && seen.has('hero4:running'), 'the ride to be rejected at review, go back and ship', 9000);
   await chipTour();
   await rebuildChecks();
  })()]);
 }

 // mockChecks: the mock plays to the end and starts again, then Pause, Resume and Kill work.
 async function mockChecks() {
  const pause = $('#pause'), kill = $('#kill'), pill = () => $('#runstate').textContent, count = () => $$('#trail .tr-r').length;
  await until(() => seen.has('it-ship:passed'), 'the mock to ship', 9000);
  check(pill() === 'passed' && pause.hidden && kill.hidden, 'the mock did not end as passed');
  await until(() => pill() === 'running' && $('#it-ship').classList.contains('st-pending'), 'the mock to start again', 5000);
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
  await sleep(300);
  click(kill);
  check(pill() === 'running' && !pause.hidden && count() === 0, 'Replay did not start the mock again');
 }

 // steppedChecks: with reduced motion nothing drifts or pulses and the mock
 // holds its first steps, but the robot still makes the hero's tour and goes
 // to each chip, in hops: it is only ever seen at a stop, never between two.
 async function steppedChecks() {
  for (const sel of ['#hot', '.rl-item.is-active > .rl-row > .mini']) check(style($(sel)).animationName === 'none', sel + ' still moves');
  check(style($('#runstate'), '::before').animationName === 'none', 'the running pill still pulses');
  await until(() => $('#rail .stop.st-running'), 'a hero stop to run');
  check(style($('#rail .stop.st-running .ring')).animationName === 'none', 'the running stop still pulses');
  const held = $$('#trail .tr-r').length;
  await sleep(2500);
  check($$('#trail .tr-r').length === held && held > 0, 'the mock is not holding still');
  click($('#pause'));
  check($('#runstate').textContent === 'paused', 'Pause does not pause a held mock');
  click($('#pause'));
  check($('#runstate').textContent === 'running', 'Resume does not resume a held mock');
  await until(() => seen.has('hero3:failed') && seen.has('back') && seen.has('hero4:running'), 'the stepped tour to be rejected at review, go back and ship', 14000);
  check(parkedAt(at($('#bot')), $$('#rail .stop.hero')[4]), 'the robot is not at ship when ship runs');
  check(style($('#hot')).animationName === 'none', 'the hot track drifts');
  await chipTour();
  check(!offStop, 'with reduced motion the robot was seen between stops: ' + offStop);
 }
});
