// live-favicon.js feeds the live page of ship.toml each state of a run and
// checks the tab's icon: the bot it was served with while the page
// connects, reconnects or heard no run, the green arrow while the run
// goes, the orange shield while a question, a failed step, the inputs
// form or a checkpoint is open or the run is pausing or paused, also with
// other steps running, the green disc once it passed, the red octagon
// once it failed, the brown square once it was cancelled, the amber
// triangle once it was interrupted, passed or failed from the exit when
// the server sends no end, and the bot again once looprail stopped
// following it with no exit known. The page writes the link's href only
// when the icon changes, and changes it with no animation frame, as in a
// hidden tab.
document.addEventListener('DOMContentLoaded', async function () {
 const link = /** @type {HTMLLinkElement} */ ($('link[rel="icon"]'));
 check(!!link && $$('link[rel="icon"]').length === 1, 'the page has not one icon link');
 const bot = link.getAttribute('href'), icons = window.looprailIcons;
 check(bot.startsWith('data:image/svg+xml;base64,'), 'the served icon is ' + bot.slice(0, 40));
 for (const name of ['running', 'waiting', 'passed', 'failed', 'cancelled', 'interrupted']) {
  check(typeof icons[name] === 'string' && icons[name].startsWith('data:image/svg+xml;base64,') && icons[name] !== bot, 'the page has no ' + name + ' icon');
 }
 const name = () => Object.keys(icons).find(k => icons[k] === link.getAttribute('href')) || (link.getAttribute('href') === bot ? 'bot' : link.getAttribute('href'));
 let writes = 0;
 new MutationObserver(list => { writes += list.length; }).observe(link, { attributes: true, attributeFilter: ['href'] });
 const is = (want, what) => check(name() === want, what + ' shows the ' + name() + ' icon, not ' + want);

 // Connecting, and a snapshot with no run in it, keep the bot.
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 is('bot', 'a page that is connecting');
 await send({ type: 'snapshot', steps: [], requests: [] });
 is('bot', 'a page that heard no run');

 const run = { state: 'running', loop: 'ship' };
 const step = (s, status) => ({ name: s, path: s, kind: 'agent', status });
 await send({ type: 'snapshot', run, steps: [step('code', 'running')], requests: [] });
 is('running', 'a run that goes');

 // A paint that changes nothing writes nothing.
 let n = writes;
 await send({ type: 'step', step: step('code', 'passed') });
 await send({ type: 'step', step: step('lint', 'running') });
 await send({ type: 'limits', limits: { agents: { max: 2, in_use: 1 } } });
 check(writes === n, 'paints that kept the icon wrote its href ' + (writes - n) + ' times');

 // Each request waits, also while other steps run, and the last one
 // answered brings the arrow back.
 const requests = [
  { id: 'q1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?', choices: ['yes', 'no'] },
  { id: 'f1', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed. Continue, or stop?', choices: ['retry', 'skip', 'stop'], failure: { error: 'exit 1' } },
  { id: 'i1', kind: 'inputs', fields: [] },
  { id: 'c1', kind: 'checkpoint', dir: '/tmp/runs/ship-1' }
 ];
 for (const r of requests) {
  await send({ type: 'request', request: r });
  is('waiting', 'an open ' + r.id);
  await send({ type: 'closed', id: r.id });
  is('running', 'a run with ' + r.id + ' answered');
 }
 await send({ type: 'request', request: requests[0] });
 await send({ type: 'request', request: requests[3] });
 n = writes;
 await send({ type: 'step', step: step('lint', 'running') });
 is('waiting', 'a run with two requests open and a step running');
 await send({ type: 'closed', id: 'q1' });
 is('waiting', 'a run with one of two requests answered');
 check(writes === n, 'requests that kept the icon wrote its href ' + (writes - n) + ' times');
 await send({ type: 'closed', id: 'c1' });
 is('running', 'a run with its last request answered');
 check(writes === n + 1, 'the arrow coming back wrote the href ' + (writes - n) + ' times');

 // A run a person pauses waits until it is resumed.
 await send({ type: 'run', run: Object.assign({}, run, { pause: 'pausing' }) });
 is('waiting', 'a pausing run');
 await send({ type: 'run', run: Object.assign({}, run, { pause: 'paused' }) });
 is('waiting', 'a paused run');
 await send({ type: 'run', run });
 is('running', 'a resumed run');

 // A hidden tab runs no animation frame, and its icon still follows each
 // event and a dropped connection at once.
 const raf = window.requestAnimationFrame, held = [];
 window.requestAnimationFrame = cb => { held.push(cb); return 0; };
 const deliver = m => window.feed.onmessage({ data: JSON.stringify(m) });
 deliver({ type: 'request', request: requests[0] });
 is('waiting', 'a hidden tab with a question open');
 deliver({ type: 'closed', id: 'q1' });
 is('running', 'a hidden tab with the question answered');
 window.feed.onerror();
 is('bot', 'a hidden tab that lost the run');
 deliver({ type: 'run', run });
 is('running', 'a hidden tab that heard the run again');
 window.requestAnimationFrame = raf;
 held.forEach(cb => raf(cb));

 // A dropped connection shows the bot until the page hears from the run.
 window.feed.onerror();
 await until(() => name() === 'bot', 'the bot while the page reconnects');
 await send({ type: 'snapshot', run, steps: [step('code', 'running')], requests: [requests[0]] });
 is('waiting', 'a reconnected run with a question open');

 // A run that ended shows its end, from its exit when the server sends
 // none, and one looprail stopped following with no exit the bot. An
 // ended run closes what it asked. The snapshot is what the page of
 // status --web hears of a run that already ended.
 await send({ type: 'snapshot', run: { state: 'done', loop: 'ship', exit: 0, verdict: 'passed' }, steps: [step('code', 'passed')], requests: [] });
 is('passed', 'a run that ended with exit 0');
 await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, verdict: 'failed: review rejected' } });
 is('failed', 'a run that ended with exit 1');
 await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 130, verdict: 'killed' } });
 is('failed', 'a run that ended with exit 130');
 await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, end: 'cancelled', verdict: 'a signal or its client stopped it' } });
 is('cancelled', 'a cancelled run');
 await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, end: 'interrupted', verdict: 'its server went away' } });
 is('interrupted', 'an interrupted run');
 await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 0, end: 'passed', verdict: 'every step passed or was skipped' } });
 is('passed', 'a run that passed');
 await send({ type: 'run', run: { state: 'done', loop: 'ship', verdict: 'looprail stopped following the run' } });
 is('bot', 'a run looprail stopped following');
 pass();
});
