// live-outputs.js feeds the live page of ship.toml a run and checks that
// what the run produced shows in a modal once it is over: no button and no
// section while the run goes; once the run ends with outputs, the Outputs
// modal of the shell opens by itself, a dialog named by its title, with a row
// per output, by name, its value whole, a list or an object as JSON, a
// failed run's partial outputs too, and a Copy that copies exactly that
// value, and the run bar shows Outputs (n); Copy all copies every output as
// one JSON object; Esc and Close shut the modal, the page behind is inert
// and does not scroll while it is open, focus goes back to the button and
// the button opens the modal again, also after looprail stopped serving the
// page; and a run that has no outputs shows no button.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 const live = window.looprailLive;
 const modal = () => $('[data-el="run-outputs"]');
 const button = () => $$('#runbar .runouts-btn').find(visible);
 const rows = () => $$('.rout', modal()).map(r => r.dataset.output + '=' + $('.rout-value', r).textContent);
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const steps = [{ name: 'code', path: 'code', kind: 'agent', status: 'passed' }];
 const copied = [];
 Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: text => { copied.push(text); return Promise.resolve(); } } });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 check(!$('#runouts') && !$('.runouts'), 'the page still draws an outputs section in its flow');
 check(!visible(modal()) && !button(), 'the outputs show before any run');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1' }, steps, requests: [], limits: {} });
 check(!visible(modal()) && !button(), 'the outputs show while the run goes');

 // The run ends with outputs: the modal opens by itself.
 const outputs = { artifact: 'out/app', files: ['a', 'b'], report: 'one\ntwo' };
 await send({ type: 'run', run: { state: 'done', loop: 'ship', dir: '/tmp/runs/ship-1', exit: 1, verdict: 'a step failed', outputs } });
 await until(() => visible(modal()), 'the outputs modal once the run is over');
 const btn = button();
 check(btn && btn.textContent === 'Outputs (3)', 'the run bar says ' + (btn && btn.textContent));
 check($('#runbar .runtext').textContent.startsWith('The run is over') && $('#runbar .runtext').nextElementSibling === btn, 'the button is not beside the run bar\'s line');
 const sheet = $('.lm-sheet', modal());
 check(modal().dataset.kind === 'outputs' && !modal().dataset.size, 'the modal is not the small one of the outputs');
 check(sheet.getAttribute('role') === 'dialog' && sheet.getAttribute('aria-modal') === 'true', 'the sheet is not a modal dialog');
 const title = document.getElementById(sheet.getAttribute('aria-labelledby'));
 check(title && title.textContent === 'Outputs', 'the sheet is not named by its title');
 check(sheet.contains(document.activeElement), 'focus did not move into the modal');
 const behind = /** @type {HTMLElement[]} */ ([...document.body.children]).filter(e => !e.classList.contains('lm-ov') && !e.classList.contains('lm-toast'));
 check(behind.length > 2 && behind.every(e => e.inert), 'the page behind the modal is not inert');
 check(document.body.classList.contains('lm-open') && getComputedStyle(document.body).overflow === 'hidden', 'the page behind the modal scrolls');

 const got = rows();
 check(got.length === 3 && got[0] === 'artifact=out/app' && got[1] === 'files=[\n  "a",\n  "b"\n]' && got[2] === 'report=one\ntwo', 'the outputs are ' + JSON.stringify(got));
 check($$('.rout-name', modal()).map(n => n.textContent).join() === 'artifact,files,report', 'the rows are not by name');
 check($$('.rout-value', modal()).every(v => ['auto', 'scroll'].includes(getComputedStyle(v).overflowY)), 'a value does not scroll');

 // Copy copies exactly the value, Copy all every output as one object.
 click(named($('[data-output="files"]', modal()), 'Copy'));
 await until(() => copied.length === 1, 'Copy to reach the clipboard');
 click(named($('[data-output="report"]', modal()), 'Copy'));
 await until(() => copied.length === 2, 'Copy to reach the clipboard');
 check(copied[0] === '[\n  "a",\n  "b"\n]' && copied[1] === 'one\ntwo', 'Copy copied ' + JSON.stringify(copied));
 click(named(modal(), 'Copy all'));
 await until(() => copied.length === 3, 'Copy all to reach the clipboard');
 check(JSON.stringify(JSON.parse(copied[2])) === JSON.stringify(outputs) && Object.keys(JSON.parse(copied[2])).join() === 'artifact,files,report', 'Copy all copied ' + copied[2]);

 // Esc closes it and gives focus back to the button, and the page is free.
 key(document.activeElement, 'Escape');
 check(!visible(modal()) && document.activeElement === btn, 'Esc did not close the modal and focus the button');
 check(behind.every(e => !e.inert) && !document.body.classList.contains('lm-open'), 'the page is still inert or locked');
 check(!!button() && button().textContent === 'Outputs (3)', 'the button went with the modal');

 // The button opens it again, and Close shuts it.
 click(btn);
 check(visible(modal()) && rows().length === 3, 'the button did not reopen the modal');
 click(named($('.lm-foot', modal()), 'Close'));
 check(!visible(modal()) && document.activeElement === btn, 'Close did not close the modal and focus the button');

 // Once looprail stopped serving the page, the button still opens it.
 window.feed.onerror();
 await until(() => live.gone(), 'looprail to be gone');
 check(visible(btn), 'the button went when looprail did');
 click(btn);
 check(visible(modal()) && rows().length === 3, 'the button does not open the modal once looprail is gone');
 key(document.activeElement, 'Escape');
 check(!visible(modal()) && document.activeElement === btn, 'Esc did not close the modal once looprail is gone');

 // A run with no outputs shows no button.
 await send({ type: 'run', run: { state: 'done', loop: 'ship', dir: '/tmp/runs/ship-1', exit: 0, verdict: 'every step passed' } });
 await until(() => !button(), 'the button to go with a run that has no outputs');
 check(!visible(modal()), 'the modal shows for a run that has no outputs');
 pass();
});
