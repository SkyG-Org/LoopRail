// v2.js drives the V2 page in a headless browser and marks the body
// data-test="passed" when every check holds. The page is the fixtures'
// folder, or with ?page=file ship.toml alone. The folder's run ends with the
// dark theme chosen; the test then opens the folder again with ?phase=reload
// in the same profile, to check that the choice survived.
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

 // kitMatchesTheGraph checks that LooprailKit draws every box as Go drew it.
 const shapeOf = el => [...el.children].filter(c => !c.matches('title, .toggle, .sub, .node')).map(c => {
  const inner = c.tagName === 'a' || c.tagName === 'g' ? [...c.children].map(k => k.outerHTML.replace(/<title>.*?<\/title>/, '')).join('') : '';
  const attrs = [...c.attributes].filter(a => !['href', 'tabindex'].includes(a.name) || c.tagName !== 'a').map(a => a.name + '=' + a.value).sort().join(' ');
  return c.tagName + '[' + attrs + ']' + inner;
 });
 const kitMatchesTheGraph = () => {
  const nodes = $$('svg.flow .node');
  check(nodes.length > 0, 'no boxes in the graph');
  for (const n of nodes) {
   const step = { id: n.dataset.id, name: $(':scope > a .nname', n).textContent, kind: n.dataset.kind, note: ($(':scope > .nnote', n) || {}).textContent || '',
    forEach: n.hasAttribute('data-foreach') ? $(':scope > .fic title', n).textContent.replace(/^for_each /, '') : '', nest: n.classList.contains('nest') };
   const size = LooprailKit.size(step);
   check(size.w === +n.dataset.w && size.h === +n.dataset.h, 'kit sizes ' + step.name + ' ' + size.w + 'x' + size.h + ', the graph ' + n.dataset.w + 'x' + n.dataset.h);
   if (step.nest) continue;
   const g = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
   g.innerHTML = LooprailKit.node(step).svg;
   const want = shapeOf(n).join('\n'), got = shapeOf(g.firstChild).join('\n');
   check(want === got, 'kit draws ' + step.name + ' (' + step.kind + ') otherwise:\n' + got + '\nthe graph:\n' + want);
  }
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
   check(startTheme === 'dark', 'the theme chosen did not survive the reload: ' + startTheme);
   check(getComputedStyle(document.body).backgroundColor === 'rgb(31, 22, 17)', 'the dark theme is not applied: ' + getComputedStyle(document.body).backgroundColor);
   document.body.dataset.test = 'passed';
   return;
  }
  // This listener runs before the page's own, which route the page.
  await new Promise(resolve => setTimeout(resolve, 0));
  check(startTheme === '' && !document.documentElement.dataset.theme, 'a theme is set with no choice saved');
  check(getComputedStyle(document.body).backgroundColor === 'rgb(255, 250, 240)', 'with no choice the page does not follow the light device');
  kitMatchesTheGraph();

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

  // The door opens to list the inputs, and the graph makes room for it.
  click($('[data-mode="graph"]'));
  await until(() => document.body.dataset.mode === 'graph', 'the Graph view');
  const view = $('.view[data-view="ship"]'), door = $('.node.k-inputs', view), code = $('.node[data-kind="agent"]', view);
  const x = n => +n.getAttribute('transform').match(/translate\((-?\d+)/)[1];
  const before = x(code);
  click(door);
  check(door.classList.contains('door-open') && door.getAttribute('aria-expanded') === 'true', 'the door did not open');
  check($$('.door-name', door).map(t => t.textContent).join() === 'task,branch', 'the door lists ' + $$('.door-name', door).map(t => t.textContent));
  check(+door.dataset.w > 72 && x(code) > before, 'the graph did not make room for the open door');
  click(door);
  check(!door.classList.contains('door-open') && door.dataset.w === '72' && x(code) === before, 'the door did not close');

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
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }
});
