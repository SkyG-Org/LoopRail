// page.js drives the page in a headless browser and marks the body
// data-test="passed" when every check holds. The page is the fixtures'
// folder, or with ?page=file ship.toml alone. The folder's run ends with the
// dark theme chosen; the test opens a fresh copy in the same browser to check
// that the saved choice applies when the page loads again.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
window.addEventListener('error', e => { document.body.dataset.failure = e.message + ' at ' + e.lineno; });
const query = new URLSearchParams(location.search);
document.addEventListener('DOMContentLoaded', async function () {
 // The theme the head script applied, before the page's own scripts ran.
 const startTheme = document.documentElement.dataset.theme || '';
 const check = (ok, message) => { if (!ok) throw Error(message); };
 const until = async (ok, what) => {
  for (const end = Date.now() + 3000; !ok();) {
   if (Date.now() > end) throw Error('timed out waiting for ' + what);
   await new Promise(resolve => setTimeout(resolve, 10));
  }
 };
 const $ = (sel, el) => (el || document).querySelector(sel);
 const $$ = (sel, el) => [...(el || document).querySelectorAll(sel)];
 const shown = e => !!e && e.getClientRects().length > 0;
 const go = async hash => { location.hash = hash; await new Promise(resolve => setTimeout(resolve, 50)); };
 const click = e => { check(e, 'nothing to click'); e.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window })); };

 // noGraph checks the page draws no graph and offers no view but the Line.
 const noGraph = () => {
  check(!$('svg.flow') && !$('.flow .node') && !$('.stage') && !$('.side'), 'the page still draws the graph');
  check(!$('button[data-mode]') && !$('.workspace-nav'), 'the page still offers a switch between views');
  check(!('graph' in looprail) && !('node' in looprail.kit) && !('size' in looprail.kit), 'a script still draws the graph');
  check($$('.stepdata li[data-id]').length > 0, 'the page has no steps for the line to read');
 };

 // returnPaths reads each on_fail path of the line: its gutter lane and
 // the heights it leaves and arrives at.
 const returnPaths = () => $$('.rl-svg path.e.fail').map(p => {
  const n = p.getAttribute('d').match(/-?[\d.]+/g).map(Number);
  return { from: n[1], lane: n[3], to: n[9] };
 });
 const noneCross = paths => {
  for (const p of paths) for (const q of paths) {
   if (p === q || p.lane <= q.lane) continue;
   const lo = Math.min(p.from, p.to), hi = Math.max(p.from, p.to);
   check(!(q.from > lo && q.from < hi) && !(q.to > lo && q.to < hi), 'the return paths cross: ' + JSON.stringify(paths));
  }
 };

 try {
  if (query.get('phase') === 'reload') {
   // The parent saved the choice, which a document in another process of
   // the browser does not always see: then the frame saves it itself and
   // loads again, so the theme is judged on a load that found it saved.
   const tries = Number(query.get('tries') || 0), stored = localStorage.getItem('looprail-theme');
   if (stored !== 'dark' && tries < 3) {
    localStorage.setItem('looprail-theme', 'dark');
    location.replace('?phase=reload&tries=' + (tries + 1));
    return;
   }
   parent.postMessage({ theme: startTheme, background: getComputedStyle(document.body).backgroundColor, stored, tries }, '*');
   return;
  }
  // This listener runs before the page's own, which route the page.
  await new Promise(resolve => setTimeout(resolve, 0));
  check(startTheme === '' && !document.documentElement.dataset.theme, 'a theme is set with no choice saved');
  check(getComputedStyle(document.body).backgroundColor === 'rgb(255, 250, 240)', 'with no choice the page does not follow the light device');
  noGraph();
  // The elements a rendered page shares with the live page are found by
  // their data-el, and a folder's chooser too.
  ['header', 'version', 'line', 'outline', 'detail', 'setup'].concat(query.get('page') === 'file' ? [] : ['chooser']).forEach(name => {
   check($('[data-el="' + name + '"]'), 'no element is found by data-el="' + name + '"');
  });

  if (query.get('page') === 'file') {
   check(!$('#lrpick') && !$('.lrpick-open'), 'a single looprail has a chooser');
   await until(() => document.body.dataset.rail === 'on', 'the line of the looprail');
   check($$('.rl-list > .rl-item, .rl-list > .rl-split').length > 0, 'the line of a single looprail is empty');
   check($('.rl-split'), 'the clean split is not drawn as lanes');
   document.body.dataset.test = 'passed';
   return;
  }

  // The chooser lists every looprail, and while searching ranks names,
  // then descriptions, then what the steps and their briefs say.
  check(document.body.dataset.mode === 'index' && shown($('#index')), 'the folder page does not open on its index');
  await go('ship~line');
  await until(() => document.body.dataset.rail === 'on', 'the Line view');
  const opener = $$('.lrpick-open').find(shown);
  click(opener);
  check(!$('#lrpick').hidden, 'the chooser did not open');
  const names = () => $$('#lrpick .lrpick-row:not(.lrpick-home) .lrpick-name').map(e => e.textContent);
  check(JSON.stringify(names()) === '["fanout","ship","docs"]', 'the chooser lists ' + names());
  check($('#lrpick .is-here .lrpick-name').textContent === 'ship', 'the chooser does not mark the looprail showing');
  const search = async text => { const q = $('.lrpick-q'); q.value = text; q.dispatchEvent(new Event('input')); return names(); };
  check(JSON.stringify(await search('doc')) === '["docs","ship"]', 'searching doc finds ' + names());
  check(JSON.stringify(await search('reports')) === '["fanout"]', 'searching a description finds ' + names());
  check(JSON.stringify(await search('keep it small')) === '["ship"]', 'searching a brief finds ' + names());
  click($('.lrpick-x'));
  check($('#lrpick').hidden, 'the chooser did not close');

  // The line: inputs, a clean split into lanes, two return paths that do
  // not cross, and a looprail step that opens in place or is gone into.
  const items = () => $$('.rl-list > .rl-item, .rl-list > .rl-split').map(e => e.matches('.rl-split') ? '[' + $$('.rl-lane', e).map(l => $$('.rl-name', l).map(n => n.textContent).join(',')).join('|') + ']' : $('.rl-name', e).textContent);
  check(items().join(' ') === 'inputs code [lint|vet] join review approve notify docs', 'the line reads ' + items().join(' '));
  const paths = returnPaths();
  check(paths.length === 2, 'the line draws ' + paths.length + ' return paths');
  noneCross(paths);
  check(paths[0].lane > paths[1].lane, 'the shorter return path is not innermost');
  check($$('.rl-fail').map(e => e.textContent).join('; ') === 'If it fails: back to code, up to 3 times; If it fails: back to code, up to 2 times', 'the return paths read ' + $$('.rl-fail').map(e => e.textContent));
  const stop = name => $$('.rl-item').find(e => $('.rl-name', e).textContent === name);
  click($(':scope > .rl-row', stop('code')));
  check($('.rl-det', stop('code')), 'a stop does not open its details');
  click($('[data-act="brief"]', stop('code')));
  check(!$('.rl-ov').hidden, 'the brief did not open');
  check($('.rl-bb code') && $('.rl-bb .ph') && $('.rl-bb li'), 'the brief is not drawn as markdown with its references marked');
  check(!$('.rl-bnote').hidden, 'the brief does not say its references are filled in');
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  check($('.rl-ov').hidden, 'Escape did not close the brief');
  const here = $('[data-act="here"]', stop('docs'));
  check(here && here.textContent === 'Show 2 steps here', 'the looprail step offers ' + (here && here.textContent));
  click(here);
  check(!$('.rl-sub', stop('docs')).hidden && $$('.rl-sub .rl-name', stop('docs')).map(e => e.textContent).join() === 'inputs,stale,post', 'the looprail step did not open in place');
  check($('.rl-svg .rl-prect'), 'the opened looprail has no panel');
  click($('[data-act="in"]', stop('docs')));
  check(!$('.rl-trail').hidden && $$('.rl-crumbs > *').map(e => e.textContent).join(' ') === 'ship › docs', 'going inside shows ' + $$('.rl-crumbs > *').map(e => e.textContent).join(' '));
  check(items().join(' ') === 'inputs stale post', 'inside docs the line reads ' + items().join(' '));
  click($('.rl-back'));
  check($('.rl-trail').hidden && items()[0] === 'inputs', 'Back did not return to the looprail');

  // A stop links to its card, and Escape goes back to the line.
  click($(':scope > .rl-row', stop('join')));
  click($('.rl-card', stop('join')));
  await until(() => document.body.dataset.mode === 'detail', 'the card of join');
  check(document.body.dataset.rail === 'off' && $('.panel .name').textContent === 'join', 'the card of join is not showing');
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await until(() => document.body.dataset.mode === 'line', 'the line again');

  // An address of the Graph view, or of the Steps view before it, opens
  // the line.
  for (const mode of ['graph', 'steps']) {
   await go('ship~' + mode);
   await until(() => document.body.dataset.mode === 'line' && document.body.dataset.rail === 'on', 'the line from ~' + mode);
   check($$('.rl-list > .rl-item').length > 0, '~' + mode + ' shows an empty line');
  }

  // A step's details sit beside the list of the steps, with the step
  // marked in it; j steps on, and Back returns to the line.
  await go('ship~join');
  await until(() => document.body.dataset.mode === 'detail', 'the card of join from its address');
  const view = $('.view[data-view="ship"]'), outline = $('.outline', view), wide = innerWidth >= 900;
  check($('.entry[aria-current="step"] .nm', view).textContent === 'join', 'the step list does not mark join');
  check(shown(outline) === wide, 'the step list ' + (wide ? 'does not show beside' : 'covers') + ' the details');
  const showSteps = $('.detail-tools [data-panel]', view);
  check(shown(showSteps) === !wide, 'the Show steps button ' + (wide ? 'shows on a desktop' : 'is missing on a phone'));
  if (!wide) {
   click(showSteps);
   check(shown(outline) && !$('.scrim').hidden, 'Show steps did not open the step list');
   click($('.scrim'));
   check(!shown(outline), 'the scrim did not close the step list');
  } else {
   click($('.panebtn[data-pane="left"]', view));
   check($('.filter', view).getClientRects().length === 0 && shown($('.panebtn[data-pane="left"]', view)), 'the step list did not hide to a strip');
   click($('.panebtn[data-pane="left"]', view));
   check(shown($('.filter', view)), 'the step list did not come back');
  }

  // The filter finds a step by a word only its brief has.
  const filter = $('.filter', view), entry = id => $('.tree li[data-id="' + id + '"]', view);
  filter.value = 'keep it small';
  filter.dispatchEvent(new Event('input'));
  check(!entry('ship~code').hidden && entry('ship~lint').hidden, 'filtering on a word of its brief does not find code alone');
  filter.value = '';
  filter.dispatchEvent(new Event('input'));
  check(!entry('ship~lint').hidden, 'clearing the filter does not show every step again');
  const cards = $$('.cards > .card', view).map(c => $('.name', c).textContent), next = cards[cards.indexOf('join') + 1];
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'j', bubbles: true }));
  await until(() => $('.panel .name', view).textContent === next, 'j stepping on from join to ' + next);
  click($('.detail-back', view));
  await until(() => document.body.dataset.mode === 'line', 'Back to the line');

  // The theme starts from the device's and the button flips and saves it.
  const toggle = $('#theme-toggle');
  check(toggle.getAttribute('aria-label') === 'Switch to the dark theme', 'the theme button says ' + toggle.getAttribute('aria-label'));
  click(toggle);
  check(document.documentElement.dataset.theme === 'dark' && localStorage.getItem('looprail-theme') === 'dark', 'the theme button did not switch to dark and save it');
  check(getComputedStyle(document.body).backgroundColor === 'rgb(31, 22, 17)', 'the dark theme is not applied');
  click(toggle);
  check(document.documentElement.dataset.theme === 'light' && localStorage.getItem('looprail-theme') === 'light', 'the theme button did not switch back');
  click(toggle);
  check(localStorage.getItem('looprail-theme') === 'dark', 'the theme button did not save dark again');
  // Load the rendered file again in this session, so the new document reads
  // the choice without racing a browser shutdown and profile flush.
  const frame = document.createElement('iframe');
  const loaded = new Promise(resolve => {
   window.addEventListener('message', function onTheme(event) {
    if (event.source !== frame.contentWindow) return;
    window.removeEventListener('message', onTheme);
    resolve(event.data);
   });
  });
  frame.src = '?phase=reload';
  document.body.appendChild(frame);
  const saved = await loaded;
  check(saved.theme === 'dark', 'the theme chosen did not survive the reload: ' + JSON.stringify(saved));
  check(saved.background === 'rgb(31, 22, 17)', 'the reloaded page did not apply dark: ' + saved.background);
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }
});
