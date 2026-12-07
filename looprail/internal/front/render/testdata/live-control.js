// live-control.js feeds the live page of ship.toml a faked run and
// checks the run's controls in the run bar: they show only while the run
// goes and the server offers them, Pause and Resume post their action and
// follow the run's pause state, the pill says pausing and paused, Stop… asks
// in a modal of the page and posts only from its Stop the run, focus goes
// back to Stop… and stays there while the kill is sent, a refused action
// shows the server's reason, and the controls leave once the run is over,
// the Stop… modal with them.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const pill = () => $('#runbar .runstate'), words = () => $('#runbar .runtext').textContent;
 const toggle = () => $('#runbar .runpause'), kill = () => $('#runbar .runkill'), note = () => $('#runbar .runcontrolnote');
 const posted = () => JSON.stringify(controls.map(c => c.action));
 const run = { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1' };
 const code = { name: 'code', path: 'code', kind: 'agent', status: 'running', started: '2026-11-12T01:00:00Z' };

 // A run the server offers no control of shows none.
 await send({ type: 'snapshot', run, steps: [code], requests: [], limits: {} });
 check(toggle() && !visible(toggle()) && !visible(kill()), 'the controls show for a run the server offers none of');

 // Offered, Pause and Kill show beside the server's note.
 const offered = Object.assign({}, run, { controls: true, control_note: 'Kill asks the process to end the run.' });
 await send({ type: 'run', run: offered });
 check(visible(toggle()) && visible(kill()), 'the controls do not show while the run goes');
 check(toggle().textContent === 'Pause' && kill().textContent === 'Stop…', 'the controls read ' + toggle().textContent + ', ' + kill().textContent);
 check(visible(note()) && note().textContent === offered.control_note, 'the note reads ' + note().textContent);

 // Pause posts pause; the pill reads pausing, then paused, and the toggle Resume.
 click(toggle());
 await until(() => controls.length === 1, 'the pause posted');
 check(posted() === '["pause"]', 'Pause posted ' + posted());
 await send({ type: 'run', run: Object.assign({}, offered, { pause: 'pausing' }) });
 check(pill().textContent === 'pausing' && words().includes('no new step starts'), 'the bar shows ' + pill().textContent + ': ' + words());
 await send({ type: 'run', run: Object.assign({}, offered, { pause: 'paused' }) });
 check(pill().textContent === 'paused' && pill().classList.contains('st-asking'), 'the bar shows ' + pill().className + ' ' + pill().textContent);
 await until(() => !toggle().disabled, 'the toggle ready again');
 check(toggle().textContent === 'Resume', 'a paused run offers ' + toggle().textContent);

 // Resume posts resume, and the pill goes back to the run's state.
 click(toggle());
 await until(() => controls.length === 2, 'the resume posted');
 check(posted() === '["pause","resume"]', 'Resume posted ' + posted());
 await send({ type: 'run', run: offered });
 check(pill().textContent === 'running' && toggle().textContent === 'Pause', 'a resumed run shows ' + pill().textContent + ', ' + toggle().textContent);

 // Kill asks in a modal of the page, with focus on Keep running.
 const ask = () => $('.lm-ov[data-el="controls"]'), sheet = () => $('[role="dialog"]', ask());
 const answer = words => $$('.lm-foot .btn', ask()).find(b => b.textContent === words);
 const keep = () => answer('Keep running'), yes = () => answer('Stop the run');
 const open = () => {
  click(kill());
  check(visible(sheet()), 'Kill opened no modal');
  check(document.activeElement === keep(), 'focus is on ' + document.activeElement.textContent + ', not Keep running');
 };
 const closed = how => {
  check(!visible(ask()), how + ' left the modal open');
  check(document.activeElement === kill(), 'after ' + how + ' focus is on ' + document.activeElement.tagName + ' ' + document.activeElement.textContent);
  check(controls.length === 2, how + ' posted ' + posted());
 };
 open();
 const title = document.getElementById(sheet().getAttribute('aria-labelledby'));
 check(sheet().getAttribute('aria-modal') === 'true' && title && title.textContent === 'Stop the run?', 'the modal is not a labelled dialog');
 check(sheet().textContent.includes('The run keeps its checkpoint'), 'the modal reads ' + sheet().textContent);

 // Keep running, Esc and the scrim post nothing, and give focus back to Kill.
 click(keep());
 closed('Keep running');
 open();
 keep().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
 closed('Esc');
 open();
 click($('.lm-scrim', ask()));
 closed('the scrim');

 // Kill the run posts kill once, and focus stays on Kill while it is sent.
 const plain = window.fetch;
 let sent = () => {};
 window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
  window.fetch = plain;
  controls.push(route(url, init).body);
  return new Promise(resolve => { sent = () => resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true }) }); });
 });
 open();
 click(yes());
 check(!visible(ask()), 'Kill the run left the modal open');
 await until(() => controls.length === 3, 'the kill posted');
 check(posted() === '["pause","resume","kill"]', 'Kill posted ' + posted());
 check(document.activeElement === kill() && !kill().disabled && kill().getAttribute('aria-disabled') === 'true', 'while the kill is sent focus is on ' + document.activeElement.tagName + ' ' + document.activeElement.textContent);
 click(kill());
 check(!visible(ask()) && controls.length === 3, 'Kill asked again while the kill was sent');
 sent();
 await until(() => !kill().hasAttribute('aria-disabled'), 'Kill ready again');
 check(document.activeElement === kill() && posted() === '["pause","resume","kill"]', 'after the kill focus is on ' + document.activeElement.tagName + ', and the page posted ' + posted());

 // A refused action shows the server's reason.
 const real = window.fetch;
 window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
  window.fetch = real;
  controls.push(route(url, init).body);
  return Promise.resolve({ ok: false, status: 409, json: () => Promise.resolve({ error: 'the run is already paused' }) });
 });
 await until(() => !toggle().disabled, 'the toggle ready again');
 click(toggle());
 await until(() => note().textContent === 'the run is already paused', 'the refusal shown');
 check(note().classList.contains('refused'), 'a refusal does not look like one');

 // The server takes the controls away, and a run that is over shows none.
 await send({ type: 'run', run });
 check(!visible(toggle()) && !visible(kill()), 'the controls show once the server takes them away');
 await send({ type: 'run', run: Object.assign({}, offered, { pause: 'paused' }) });
 check(visible(toggle()), 'the controls do not come back');
 // The Kill modal closes itself when the run ends while it is open.
 open();
 await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, verdict: 'stopped', resume: 'looprail resume /tmp/runs/ship-1', controls: true } });
 check(!visible(ask()) && controls.length === 4, 'the Kill modal stays open once the run is over');
 check(!visible(toggle()) && !visible(kill()), 'the controls show once the run is over');
 check(pill().textContent === 'failed', 'the ended run shows ' + pill().textContent);
 pass();
});
