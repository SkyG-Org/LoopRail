// live-end.js feeds the live page of ship.toml a run that ends, and checks
// how the end takes over the header. No end shows while the run is paused,
// waits for an answer or lost its connection. Then each end, failed,
// cancelled, interrupted and passed: the badge that names it, with an icon
// of its own shape and a colour of its own, the strip and the tint of the
// header, the text on the badge at 4.5:1 and the badge and the strip at
// 3:1 against the header in both themes, the words with the step that
// failed or was stopped, the step counts and the changes, the command to
// continue the run and its Copy button, the steps that did not run and
// the one stopped, the tab's text and icon, the Outputs button, one
// announcement with the focus left where it was, an entrance that runs
// once and nothing that loops after, and no overflow. With ?opened the
// page opens on a run that was already over and has no entrance; with
// ?still, under reduced motion, nothing of the end animates; with ?left
// looprail stopped following the run, and the page shows no end.
const query = new URLSearchParams(location.search);
const copied = [];
Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: text => { copied.push(text); return Promise.resolve(); } } });

document.addEventListener('DOMContentLoaded', async function () {
 const live = window.looprailLive;
 const visible = e => !!e && e.getClientRects().length > 0;
 const style = (e, pseudo) => getComputedStyle(e, pseudo);
 const pill = () => $('#runbar .runstate'), words = () => $('#runbar .runtext').textContent, top = () => $('header.top');
 const stat = name => ($('#runbar .stat[data-stat="' + name + '"]') || { textContent: '' }).textContent;
 const word = path => ($('.rl-item[data-path="' + path + '"] > .rl-row .rl-stw') || { textContent: '' }).textContent;
 const fits = what => {
  check(document.documentElement.scrollWidth <= innerWidth, what + ': the page is ' + document.documentElement.scrollWidth + 'px wide in ' + innerWidth + 'px');
  check(top().scrollWidth <= top().clientWidth + 1, what + ': the header overflows: ' + top().scrollWidth + ' > ' + top().clientWidth);
 };
 // rgb reads a computed colour, as rgb() or color(srgb), as 0..1 each.
 const rgb = c => {
  let m = /^rgba?\(([\d.]+),\s*([\d.]+),\s*([\d.]+)/.exec(c);
  if (m) return [m[1], m[2], m[3]].map(v => +v / 255);
  m = /^color\(srgb ([\d.e-]+) ([\d.e-]+) ([\d.e-]+)/.exec(c);
  if (m) return [m[1], m[2], m[3]].map(Number);
  throw Error('cannot read the colour ' + c);
 };
 const lum = c => {
  const v = rgb(c).map(x => x <= 0.04045 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
 };
 const ratio = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
 const contrast = (what, a, b, least) => check(ratio(a, b) >= least, what + ' is ' + ratio(a, b).toFixed(2) + ':1, under ' + least + ':1: ' + a + ' on ' + b);
 const unended = what => check(!document.body.dataset.end && !live.end() && !$('svg.endicon', pill()) && style(top()).borderBottomWidth === '1px', what + ' shows an end');
 await until(() => document.body.dataset.rail === 'on', 'the Line view');

 const dir = '/tmp/runs/ship-1', resume = 'looprail run --continue ship-1';
 const at = s => '2026-11-12T01:00:' + s + 'Z';
 const steps = [
  { name: 'code', path: 'code', kind: 'agent', status: 'passed', started: at('00'), finished: at('40') },
  { name: 'lint', path: 'lint', kind: 'shell', status: 'running', started: at('41') },
  { name: 'vet', path: 'vet', kind: 'shell', status: 'skipped' },
  { name: 'review', path: 'review', kind: 'agent', status: 'pending' },
  { name: 'docs', path: 'docs', kind: 'shell', status: 'pending' }
 ];
 const run = { state: 'running', loop: 'ship', dir, changes: { added: 12, removed: 3, files_edited: 2, files_read: 4 } };
 const done = (end, exit, verdict, more) => Object.assign({}, run, { state: 'done', exit, end, verdict, resume: end === 'passed' ? undefined : resume }, more || {});

 if (query.has('left')) {
  await send({ type: 'snapshot', run: Object.assign({}, run, { state: 'done', verdict: 'looprail stopped following the run; the run goes on' }), steps, requests: [] });
  unended('a run looprail stopped following');
  check(pill().textContent === 'not followed' && pill().classList.contains('st-pending'), 'the run not followed shows ' + pill().textContent);
  check(live.says('pending') === 'waiting' && word('lint') === 'running' && !document.title.startsWith('✗'), 'a run not followed says its steps ended');
  pass();
  return;
 }

 if (query.has('opened')) {
  await send({ type: 'snapshot', run: done('cancelled', 130, 'a signal or its client stopped it'), steps, requests: [] });
  check(document.body.dataset.end === 'cancelled' && pill().textContent === 'cancelled' && pill().classList.contains('is-end'), 'a page opened on a cancelled run shows ' + pill().textContent);
  check(!document.body.classList.contains('ending') && style(pill()).animationName === 'none' && style(top(), '::before').animationName === 'none', 'a page opened on a run already over has an entrance');
  check(words().startsWith('The run was cancelled, exit 130: a signal or its client stopped it while step lint ran.'), 'the opened page says ' + words());
  check(word('lint') === 'stopped' && word('review') === 'not run', 'the opened page says lint ' + word('lint') + ', review ' + word('review'));
  fits('a run opened once over');
  pass();
  return;
 }

 // No end shows before the run is done: paused, waiting for an answer,
 // or with its connection lost.
 await send({ type: 'snapshot', run, steps, requests: [] });
 unended('a running run');
 check(live.says('pending') === 'waiting' && word('lint') === 'running' && word('review') === 'waiting', 'the running steps say ' + word('lint') + ', ' + word('review'));
 await send({ type: 'run', run: Object.assign({}, run, { pause: 'paused' }) });
 unended('a paused run');
 await send({ type: 'request', request: { id: 'q1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?' } });
 unended('a run waiting for an answer');
 await send({ type: 'closed', id: 'q1' });
 await send({ type: 'run', run });
 window.feed.onerror();
 await until(() => pill().textContent === 'reconnecting', 'the bar to say it reconnects');
 unended('a run that lost its connection');
 await send({ type: 'snapshot', run, steps, requests: [] });
 const tall = top().getBoundingClientRect().height;

 // The run fails at lint. The page hears it once, politely, and the focus
 // stays where it was.
 const lint = steps[1];
 await send({ type: 'step', step: Object.assign({}, lint, { status: 'failed', finished: at('50'), error: 'exit 1' }) });
 const focus = /** @type {HTMLElement} */ ($('.rl-item[data-path="code"] .rl-name') || document.body);
 focus.tabIndex = -1;
 focus.focus();
 const had = document.activeElement;
 check($('#runbar').getAttribute('role') === 'status' && $('#runbar').getAttribute('aria-live') === 'polite', 'the run bar is not a polite live region');
 await send({ type: 'run', run: done('failed', 1, 'a step failed') });
 check(document.activeElement === had, 'the end moved the focus to ' + (document.activeElement && document.activeElement.className));
 check(live.end() === 'failed' && document.body.dataset.end === 'failed' && pill().textContent === 'failed', 'the failed run shows ' + pill().textContent);
 has(words(), 'The run failed, exit 1: step lint failed. To continue it, run ' + resume);
 check(stat('steps') === 'steps 1 passed · 1 failed · 1 skipped · 2 not run', 'the failed run counts ' + stat('steps'));
 check(stat('code') === 'code +12 −3 · 2 edited · 4 read' && $('#runbar .runclock').textContent === 'took 50s', 'the failed run shows no code or time: ' + stat('code') + ', ' + $('#runbar .runclock').textContent);
 check(word('review') === 'not run' && word('docs') === 'not run' && live.says('pending') === 'not run', 'the steps that never ran say ' + word('review'));
 // Below 900px the header scrolls away with the page; above it the Line
 // view fits the screen under it, so the end may take little of it.
 check(innerWidth < 900 || top().getBoundingClientRect().height - tall < 40, 'the end grew the header from ' + tall + 'px to ' + top().getBoundingClientRect().height + 'px');
 // The entrance runs once, and nothing loops after it.
 if (query.has('still')) {
  check(style(pill()).animationName === 'none' && style(top(), '::before').animationName === 'none', 'under reduced motion the end animates: ' + style(pill()).animationName);
 } else {
  check(document.body.classList.contains('ending') && style(pill()).animationName === 'end-pop' && style(top(), '::before').animationName === 'end-strip', 'the page that saw the run end has no entrance');
  const entrance = document.getAnimations().filter(a => /^end-/.test(named(a)));
  check(entrance.length === 2 && entrance.every(a => a.effect.getTiming().iterations === 1), 'the entrance is ' + entrance.map(a => named(a) + ' x' + a.effect.getTiming().iterations).join(', '));
  entrance.forEach(a => a.finish());
 }
 const loops = document.getAnimations().filter(a => a.playState === 'running' && a.effect.getTiming().iterations === Infinity);
 check(!loops.length, 'once the run ended these still loop: ' + loops.map(a => named(a) + ' on ' + target(a)).join(', '));
 // A paint that changes nothing of the end says nothing again.
 let said = 0;
 const ear = new MutationObserver(list => { said += list.length; });
 ear.observe(pill(), { childList: true, characterData: true, subtree: true });
 ear.observe($('#runbar .runtext'), { childList: true, characterData: true, subtree: true });
 await send({ type: 'limits', limits: { agents: { max: 2, in_use: 0 } } });
 await send({ type: 'run', run: done('failed', 1, 'a step failed', { title: 'Ship the fix' }) });
 ear.disconnect();
 check(said === 0, 'paints that changed nothing of the end wrote its words ' + said + ' times');
 // The Copy button copies the command that continues the run.
 click($('#runbar .runcopy'));
 await until(() => copied.length === 1, 'the command copied');
 check(copied[0] === resume, 'Copy copied ' + copied[0]);
 await until(() => $('#runbar .runcopy').textContent === 'Copied', 'Copy to say it copied');

 // Each end, in both themes: its word, its icon, its colour, and text on
 // the badge and the header that reads.
 await send({ type: 'step', step: lint });
 const ends = [
  ['failed', 1, 'a step failed', '✗', 'The run failed, exit 1: a step failed while step lint ran.'],
  ['cancelled', 130, 'a signal or its client stopped it', '■', 'The run was cancelled, exit 130: a signal or its client stopped it while step lint ran.'],
  ['interrupted', 1, 'its server went away', '!', 'The run was interrupted, exit 1: its server went away while step lint ran.'],
  ['passed', 0, 'every step passed or was skipped', '✓', 'The run passed, exit 0: every step passed or was skipped.']
 ];
 const fills = new Set(), shapes = new Set();
 for (const [end, exit, verdict, mark, said] of ends) {
  await send({ type: 'run', run: done(end, exit, verdict, end === 'cancelled' ? { outputs: { artifact: 'out/app' } } : {}) });
  check(live.end() === end && document.body.dataset.end === end && pill().textContent === end && pill().classList.contains('is-end'), 'the ' + end + ' run shows ' + pill().textContent);
  const icon = $('svg.endicon', pill());
  check(icon && icon.getAttribute('aria-hidden') === 'true', 'the ' + end + ' badge has no icon');
  shapes.add(icon.innerHTML);
  has(words(), said);
  check(end === 'passed' ? !$('#runbar .runcopy') : !!$('#runbar .runcopy'), 'the ' + end + ' run shows the wrong Copy');
  check(document.title.startsWith(mark + ' ' + end + ' · '), 'the tab of the ' + end + ' run reads ' + document.title);
  check($('link[rel="icon"]').getAttribute('href') === window.looprailIcons[end], 'the ' + end + ' run has not its own tab icon');
  if (end !== 'passed') check(stat('steps') === 'steps 1 passed · 1 skipped · 1 stopped · 2 not run' && word('lint') === 'stopped', 'the ' + end + ' run counts ' + stat('steps') + ', lint says ' + word('lint'));
  if (end === 'cancelled') {
   const dialog = () => $('[data-el="run-outputs"]');
   await until(() => dialog() && visible(dialog()), 'the Outputs modal to open by itself');
   click($('.rout-close'));
   await until(() => !visible(dialog()), 'the Outputs modal to close');
   check(visible($('#runbar .runouts-open')), 'the Outputs button left the run bar');
  }
  for (const theme of ['light', 'dark']) {
   document.documentElement.dataset.theme = theme;
   const badge = style(pill()), head = style(top()), strip = style(top(), '::before');
   contrast('the ' + end + ' badge in the ' + theme + ' theme', badge.color, badge.backgroundColor, 4.5);
   contrast('the ' + end + ' badge against the header in the ' + theme + ' theme', badge.backgroundColor, head.backgroundColor, 3);
   contrast('the ' + end + ' header\'s edge in the ' + theme + ' theme', head.borderBottomColor, head.backgroundColor, 3);
   contrast('the ' + end + ' run bar\'s words in the ' + theme + ' theme', style($('#runbar .runtext')).color, head.backgroundColor, 4.5);
   contrast('the ' + end + ' looprail\'s name in the ' + theme + ' theme', style($('.vtitle h1', top())).color, head.backgroundColor, 4.5);
   contrast('the ' + end + ' run id in the ' + theme + ' theme', style($('.vtitle .runid', top())).color, head.backgroundColor, 4.5);
   check(strip.content !== 'none' && parseFloat(strip.height) >= 8 && head.borderBottomWidth === '4px', 'the ' + end + ' header has no strip in the ' + theme + ' theme');
   if (theme === 'light') fills.add(badge.backgroundColor);
   fits('the ' + end + ' run in the ' + theme + ' theme');
  }
  delete document.documentElement.dataset.theme;
 }
 check(fills.size === 4 && shapes.size === 4, 'the ends share colours or icons: ' + [...fills].join(', '));
 pass();
});

function has(text, part) { check(text.includes(part), JSON.stringify(text) + ' does not say ' + part); }
// named is a CSS animation's name, and target the class of what it moves.
function named(a) { return /** @type {any} */ (a).animationName || ''; }
function target(a) { const t = /** @type {any} */ (a.effect).target; return t ? String(t.className && t.className.baseVal !== undefined ? t.className.baseVal : t.className) : ''; }
