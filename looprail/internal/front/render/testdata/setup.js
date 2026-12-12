// setup.js drives the Setup view of setup.toml's page in a headless
// browser and marks the body data-test="passed" when every check holds:
// the header opens it in place of the Line, its links open a step's
// details, and Escape goes back to the Line.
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
 const shown = e => !!e && e.getClientRects().length > 0;
 const mode = () => document.body.dataset.mode;
 try {
  await until(() => mode() === 'line' && document.body.dataset.rail === 'on', 'the Line view');
  const setup = $('.setup'), lineTab = $('.pageswitch a[data-to="expert"]'), setupTab = $('.pageswitch a[data-to="setup"]');
  check(lineTab.textContent === 'Expert' && !$$('.top a').some(a => a.textContent === 'Line'), 'the selector names the Line Line');
  check(!shown(setup), 'the Setup shows on the Line');
  check(shown(setupTab) && lineTab.getAttribute('aria-current') === 'page', 'the header does not mark the Line');

  setupTab.click();
  await until(() => mode() === 'setup', 'the Setup view');
  check(shown(setup) && !shown($('.view .app')) && document.body.dataset.rail === 'off', 'the Setup does not show in place of the Line');
  check(setupTab.getAttribute('aria-current') === 'page' && !lineTab.hasAttribute('aria-current'), 'the header does not mark the Setup');
  check(document.title.startsWith('Setup - '), 'the title is ' + document.title);
  check($$('[data-agent]', setup).map(e => e.dataset.agent).join(' ') === 'coder prober sorter reviewer', 'the named agents are ' + $$('[data-agent]', setup).map(e => e.dataset.agent));
  check($('tr[data-limit="agent.grok"] .lmax', setup).textContent === 'no cap', 'agent.grok is not shown with no cap');
  check(!$('td.luse', setup), 'a static page counts slots');

  // A step's link opens its details, and Escape returns to the Line.
  $('a[href="#step-probe"]', setup).click();
  await until(() => mode() === 'detail', 'the details of probe');
  check($('.panel .name').textContent === 'probe', 'the details show ' + $('.panel .name').textContent);
  location.hash = '#overview~setup';
  await until(() => mode() === 'setup', 'the Setup by its address');
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await until(() => mode() === 'line' && document.body.dataset.rail === 'on', 'the Line after Escape');
  check(!shown(setup), 'the Setup still shows on the Line');
  document.body.dataset.test = 'passed';
 } catch (e) {
  document.body.dataset.failure = e.message;
 }
});
