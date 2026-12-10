// simple-signal.js runs on the Simple page of a run whose wait step go
// waits on until.signal, pinned, after render's live-prelude.js, which
// stands in for the server: Release… on the Steps panel the server drew
// asks in the modal of the Expert page's live-signal.js, which the page
// carries, and its confirm posts the signal and says what became of it.
document.addEventListener('DOMContentLoaded', async function () {
 const signals = [];
 const base = window.fetch;
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  const r = route(url, init);
  if (r.is !== 'signal') return base(url, /** @type {any} */ (init));
  signals.push(r.body);
  return respond(200, { outcome: 'taken', said: 'step go took the release' });
 });
 try {
  await send({ type: 'snapshot', run: { state: 'running', loop: 'demo' }, steps: [], requests: [], limits: {} });
  const release = $('#steps button.lv-release[data-signal="go"]');
  check(release && $('#steps button.lv-fail[data-signal="go"]'), 'the Steps panel offers no Release… and Fail…');
  click(release);
  const ov = () => $('.lm-ov[data-el="signal"]');
  await until(() => !!ov() && ov().getClientRects().length > 0, 'the modal of Release…');
  click($$('.lm-foot .btn', ov()).find(b => b.textContent === 'Release the step'));
  await until(() => signals.length === 1 && $('.signalsaid', ov()).textContent === 'step go took the release', 'the release posted and taken');
  check(JSON.stringify(signals[0]) === '{"signal":"go","fail":false,"message":""}', 'Release posted ' + JSON.stringify(signals[0]));
  pass();
 } catch (e) { failed(String(e && e.message || e)); }
});
