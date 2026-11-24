// returns.js drives the Line view of a looprail whose on_fail paths
// are not the plain ones testdata/page.js checks, and marks the body
// data-test="passed" when every check holds. With ?page=ahead the page is
// ahead.toml, whose gate sends its rejection on to a later step; with
// ?page=lanes it is lanes.toml, with a gate after one split and a gate
// that would sit in a lane of the other.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
window.addEventListener('error', e => { document.body.dataset.failure = e.message + ' at ' + e.lineno; });
document.addEventListener('DOMContentLoaded', async function () {
 const page = new URLSearchParams(location.search).get('page');
 const check = (ok, message) => { if (!ok) throw Error(message); };
 const until = async (ok, what) => {
  for (const end = Date.now() + 3000; !ok();) {
   if (Date.now() > end) throw Error('timed out waiting for ' + what);
   await new Promise(resolve => setTimeout(resolve, 10));
  }
 };
 const $ = (sel, el) => (el || document).querySelector(sel);
 const $$ = (sel, el) => [...(el || document).querySelectorAll(sel)];
 const paths = () => $$('.rl-svg path.e.fail');
 const fails = () => $$('.rl-fail').map(e => e.textContent);
 const items = () => $$('.rl-list > .rl-item, .rl-list > .rl-split').map(e => e.matches('.rl-split') ? '[' + $$('.rl-lane', e).map(l => $$('.rl-name', l).map(n => n.textContent).join(',')).join('|') + ']' : $('.rl-name', e).textContent);

 try {
  await new Promise(resolve => setTimeout(resolve, 0));
  await until(() => document.body.dataset.rail === 'on' && paths().length > 0, 'the line and its return paths');
  if (page === 'ahead') {
   check(items().join(' ') === 'inputs code review push-fix ship', 'the line reads ' + items().join(' '));
   check(fails().join('; ') === 'If it is rejected: on to push-fix, then back here, up to 2 times', 'the ahead path reads ' + fails().join('; '));
   const review = $$('.rl-item').find(e => $('.rl-name', e).textContent === 'review');
   check(review && review.dataset.fail && review.dataset.fail.endsWith('push-fix'), 'the review stop does not name push-fix as where it fails to');
   check(paths().length === 1, 'the line draws ' + paths().length + ' return paths');
  } else {
   // A stop with an on_fail path stays on the main line, so its path can
   // run in the gutter: the second split is not drawn as lanes.
   check(items().join(' ') === 'code [lint|vet] join docs notes ship', 'the line reads ' + items().join(' '));
   check($$('.rl-split [data-fail]').length === 0, 'a lane holds a stop with an on_fail path');
   check(fails().join('; ') === 'If it fails: back to code, up to 2 times; If it fails: back to code, up to 2 times', 'the return paths read ' + fails().join('; '));
   check(paths().length === fails().length, 'the line says ' + fails().length + ' return paths but draws ' + paths().length);
   check(paths().every(p => p.getAttribute('marker-end') === 'url(#rail-arrow-fail)'), 'a return path has no arrow');
  }
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }
});
