// v2-live-outline.js feeds the live V2 page of ship.toml a faked run and
// checks the page draws no graph: an address of the Graph view opens the
// Line, which shows the run, and the list of the steps beside a step's
// details shows each step's state, in words that read in both themes, and
// finds a step by it.
document.addEventListener('DOMContentLoaded', async function () {
 const live = window.looprailLive;
 const entry = p => $('.tree li[data-path="' + p + '"]');
 const stop = p => $('.rl-item[data-path="' + p + '"]');
 const kinds = { code: 'agent', lint: 'shell', join: 'shell-gate', review: 'agent-gate', 'docs/stale': 'decision-model' };
 const step = (path, status) => send({ type: 'step', step: { name: path, path, kind: kinds[path], status, loops: 1 } });

 await until(() => window.feed, 'the event source');
 check(!$('svg.flow') && !$('.stage') && !$('button[data-mode]') && !window.looprailGraph, 'the live page still draws the graph');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [], requests: [] });
 check(!$('.tree .entry .st'), 'a step shows a state before the run reached it');

 // An address of the Graph view opens the Line, and the Line shows the run.
 location.hash = '#overview~graph';
 await until(() => document.body.dataset.mode === 'line' && document.body.dataset.rail === 'on', 'the Line from ~graph');
 await step('code', 'running');
 await until(() => stop('code') && stop('code').classList.contains('st-running'), 'code running on the Line');

 // Each state shows in the step list beside a step's details.
 location.hash = '#step-code';
 await until(() => document.body.dataset.mode === 'detail', 'the details of code');
 for (const path of ['code', 'join', 'review', 'lint', 'docs/stale']) {
  const li = entry(path);
  check(li, 'no entry for ' + path);
  for (const st of ['pending', 'running', 'passed', 'failed', 'skipped']) {
   await step(path, st);
   const tag = $('.entry .st', li), words = live.says(st);
   check(tag && tag.textContent === words && tag.classList.contains('st-' + st) && li.dataset.status === st && li.dataset.state === words, path + ' does not show ' + st + ' in the step list');
  }
 }

 // Every state's words keep a contrast of 4.5 to 1 on their plate, in
 // light and in dark.
 for (const st of ['pending', 'running', 'asking', 'passed', 'failed', 'skipped']) {
  if (st === 'asking') await send({ type: 'request', request: { id: 'q', kind: 'question', step: 'lint', path: 'lint', ask: 'Go on?' } });
  else await step('lint', st);
  for (const theme of ['light', 'dark']) {
   document.documentElement.dataset.theme = theme;
   const tag = $('.entry .st', entry('lint')), c = contrast(getComputedStyle(tag).color, getComputedStyle(tag).backgroundColor);
   check(c >= 4.5, st + ' in the step list in ' + theme + ' has a contrast of ' + c.toFixed(2));
  }
  if (st === 'asking') await send({ type: 'closed', id: 'q' });
 }
 delete document.documentElement.dataset.theme;

 // The filter finds a step by its state.
 await step('join', 'failed');
 const filter = $('.view:not([hidden]) .filter');
 filter.value = live.says('failed').toLowerCase();
 filter.dispatchEvent(new Event('input'));
 check(!entry('join').hidden && $$('.view:not([hidden]) .tree li').some(li => li.hidden), 'filtering by a state does not find the step in it');
 pass();

 function channels(s) {
  let m = /^rgba?\(([^)]+)\)/.exec(s);
  if (m) return m[1].split(/[\s,/]+/).slice(0, 3).map(x => +x / 255);
  m = /^color\(srgb ([^)]+)\)/.exec(s);
  if (m) return m[1].split(/[\s/]+/).slice(0, 3).map(Number);
  throw Error('cannot read the colour ' + s);
 }
 function luminance(s) {
  const [r, g, b] = channels(s).map(c => c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
 }
 function contrast(a, b) {
  const x = luminance(a), y = luminance(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
 }
});
