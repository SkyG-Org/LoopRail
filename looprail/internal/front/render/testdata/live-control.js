// live-control.js feeds the live page of ship.toml a faked run and
// checks the run's controls in the run bar: they show only while the run
// goes and the server offers them, Pause and Resume post their action and
// follow the run's pause state, the pill says pausing and paused, Kill asks in
// a modal and posts only once a person presses Kill the run, a refused action shows the server's
// reason, and the controls leave once the run is over.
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
 check(toggle().textContent === 'Pause' && kill().textContent === 'Kill', 'the controls read ' + toggle().textContent + ', ' + kill().textContent);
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

 // Kill asks in a modal of the page: Keep running, Esc and the scrim post
 // nothing, and Kill the run posts the kill once.
 window.confirm = () => { throw new Error('the page asked with window.confirm'); };
 const sheet = () => $('.lck-ov .lm-sheet'), shown = () => visible(sheet());
 const button = words => $$('.lck-ov button').find(b => b.textContent === words);
 const closed = what => {
  check(!shown() && document.activeElement === kill() && controls.length === 2, what + ' left the modal open, focus off Kill or a post: ' + posted());
 };
 click(kill());
 check(shown() && sheet().getAttribute('role') === 'dialog' && sheet().getAttribute('aria-modal') === 'true', 'Kill opened no dialog');
 const title = document.getElementById(sheet().getAttribute('aria-labelledby'));
 check(title && title.textContent === 'Kill the run?' && sheet().textContent.includes('Its running steps end at once, with no grace.'), 'the dialog says ' + sheet().textContent);
 check(document.activeElement === button('Keep running') && button('Kill the run'), 'focus is on ' + document.activeElement.textContent);
 click(button('Keep running'));
 closed('Keep running');
 click(kill());
 document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
 closed('Esc');
 click(kill());
 click($('.lck-ov .lm-scrim'));
 closed('the scrim');
 click(kill());
 click(button('Kill the run'));
 await until(() => controls.length === 3, 'the kill posted');
 check(!shown() && posted() === '["pause","resume","kill"]', 'Kill posted ' + posted());
 await until(() => !kill().disabled, 'Kill ready again');
 check(document.activeElement === kill(), 'focus is on ' + document.activeElement.tagName + ' after the kill');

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
 await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, verdict: 'stopped', resume: 'looprail resume /tmp/runs/ship-1', controls: true } });
 check(!visible(toggle()) && !visible(kill()), 'the controls show once the run is over');
 check(pill().textContent === 'run over', 'the ended run shows ' + pill().textContent);
 pass();
});
