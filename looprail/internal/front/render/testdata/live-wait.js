// live-wait.js feeds the live page of waits.toml three wait steps that
// wait, on an api, a signal and a file, and checks what the page shows of
// them: the run bar says waiting, each stop says the condition it waits
// on, an api wait shows its last status and its unanswered requests, the
// details show the facts and the settings as the design writes them, and
// only the wait on until.signal offers Release… and Fail…, which ask in a
// modal first, post the signal, and say what became of it: refused with
// the run's reason, then taken. Once the step settled the buttons go and
// the details say how it ended.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const text = e => (e ? e.textContent : '');
 const stw = path => text($('.rl-item[data-path="' + path + '"] > .rl-row .rl-stw'));
 const note = path => text($('.rl-item[data-path="' + path + '"] > .rl-row .rl-live'));
 const lv = path => $('.view:not([hidden]) .panel > .card[data-path="' + path + '"] > .lv');

 // The fake server answers the signals the page posts: the first it
 // refuses, the second the run takes.
 const signals = [];
 const base = window.fetch;
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  const r = route(url, init);
  if (r.is !== 'signal') return base(url, /** @type {any} */ (init));
  signals.push(r.body);
  if (signals.length === 1) return respond(409, { outcome: 'refused', said: 'the run refused the failure to step go: it does not take it now', error: 'it does not take it now' });
  return respond(200, { outcome: 'taken', said: 'step go took the release' });
 });

 const since = '2026-12-10T10:00:00Z';
 const ci = { name: 'ci', path: 'ci', kind: 'wait', status: 'running', started: since, loops: 1,
  wait: { description: 'The CI build', until: 'api', since, waited: '3m', left: '1h27m',
   facts: ['1h27m left of its timeout of 90m', '4 requests sent', 'last status 503', '2 of 5 unanswered in a row', 'next request in 20s'] } };
 const go = { name: 'go', path: 'go', kind: 'wait', status: 'running', started: since, loops: 1,
  wait: { description: 'A go-ahead', until: 'signal', since, waited: '3m', signal: 'go', facts: ['23h57m left of its timeout of 24h', 'takes a signal: release or fail'] } };
 const ready = { name: 'ready', path: 'ready', kind: 'wait', status: 'running', started: since, loops: 1,
  wait: { description: 'The build is out', until: 'file', since, waited: '3m' } };
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'waits', idle: true }, steps: [ci, go, ready], requests: [], limits: {} });

 check(text($('#runbar .runstate')) === 'waiting', 'the run bar says ' + text($('#runbar .runstate')));
 const words = [stw('ci'), stw('go'), stw('ready')].join();
 check(words === 'waits on api,waits on signal,waits on file', 'the stops say ' + words);
 check(note('ci').includes('last status 503 · 2 of 5 unanswered in a row'), 'the api wait says ' + note('ci'));

 // The details: the facts and the settings, a template as its text; no
 // Release or Fail on a wait on an api.
 location.hash = '#step-ci';
 await until(() => visible(lv('ci')), 'the details of ci');
 const facts = $$('.lv-waitfacts li', lv('ci')).map(text).join(' | ');
 check(facts.includes('until.api | waited 3m') && facts.includes('last status 503 | 2 of 5 unanswered in a row'), 'ci shows the facts ' + facts);
 check(text($('.lv-waitset', lv('ci'))).includes('https://ci.example.com/api/builds/{{ env.BUILD }}'), 'ci shows the settings ' + text($('.lv-waitset', lv('ci'))));
 check(!$('button[data-signal]', lv('ci')), 'a wait on an api offers a signal');
 location.hash = '#step-ready';
 await until(() => visible(lv('ready')), 'the details of ready');
 check($('.lv-wait', lv('ready')) && !$('button[data-signal]', lv('ready')), 'a wait on a file offers a signal');

 // The wait on until.signal offers both; each asks first.
 location.hash = '#step-go';
 await until(() => visible(lv('go')), 'the details of go');
 const release = () => $('button.lv-release[data-signal="go"]', lv('go')), fail = () => $('button.lv-fail[data-signal="go"]', lv('go'));
 check(text(release()) === 'Release…' && text(fail()) === 'Fail…', 'go offers ' + text(release()) + ', ' + text(fail()));
 const ov = () => $('.lm-ov[data-el="signal"]'), sheet = () => $('[role="dialog"]', ov());
 const answer = w => $$('.lm-foot .btn', ov()).find(b => text(b) === w);
 const said = () => $('.signalsaid', ov());

 click(fail());
 await until(() => visible(sheet()), 'the modal of Fail…');
 check(text($('h2', ov())) === 'Fail step go?' && visible($('input', ov())), 'Fail asks ' + text($('h2', ov())));
 click(answer('Keep waiting'));
 await until(() => !visible(ov()), 'Keep waiting to close the modal');
 check(signals.length === 0, 'Keep waiting sent ' + JSON.stringify(signals));

 click(fail());
 await until(() => visible(sheet()), 'the modal of Fail… again');
 $('input', ov()).value = 'not today';
 click(answer('Fail the step'));
 await until(() => visible(said()), 'what became of the failure');
 check(JSON.stringify(signals[0]) === '{"signal":"go","fail":true,"message":"not today"}', 'Fail posted ' + JSON.stringify(signals[0]));
 check(said().classList.contains('refused') && text(said()).includes('it does not take it now'), 'a refused failure says ' + text(said()));
 check(release() && fail(), 'a refused signal changed the step');
 click(answer('Close'));
 await until(() => !visible(ov()), 'Close to close the modal');

 click(release());
 await until(() => visible(sheet()), 'the modal of Release…');
 check(text($('h2', ov())) === 'Release step go?' && !visible($('input', ov())), 'Release asks ' + text($('h2', ov())));
 click(answer('Release the step'));
 await until(() => visible(said()), 'what became of the release');
 check(JSON.stringify(signals[1]) === '{"signal":"go","fail":false,"message":""}', 'Release posted ' + JSON.stringify(signals[1]));
 check(!said().classList.contains('refused') && text(said()) === 'step go took the release', 'a taken release says ' + text(said()));
 click(answer('Close'));
 await until(() => !visible(ov()), 'Close to close the modal');

 // Settled, it offers nothing and says how it ended.
 await send({ type: 'step', step: { name: 'go', path: 'go', kind: 'wait', status: 'passed', started: since, finished: '2026-12-10T10:04:00Z', loops: 1 } });
 await until(() => !$('button[data-signal]', lv('go')), 'the buttons to leave');
 check(text(lv('go')).includes('How it ended') && text(lv('go')).includes('its condition held'), 'the settled wait says ' + text(lv('go')));
 pass();
});
