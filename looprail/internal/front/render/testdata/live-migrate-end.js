// live-migrate-end.js feeds the live page of ship.toml the offer to update
// a file with a step left by hand, before any design: the modal lists the
// place and its guide step, its first button reads as the stop choice and
// U presses it, a refused answer shows why and gives the buttons back,
// Cancel posts update false, and the run that ends there, with no design,
// leaves a page that says it ended and why, with no error.
const heldDesign = window.testDesign;
window.testDesign = null;

document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const box = () => $('#requests');
 const dialog = () => /** @type {HTMLDialogElement} */ ($('dialog.lrm-sheet', box()));
 const first = () => /** @type {HTMLButtonElement} */ ($('.lrq-acts button', dialog()));
 const cancel = () => /** @type {HTMLButtonElement} */ ($('.lrm-cancel', dialog()));
 const offer = { id: 'migrate', kind: 'migrate', migrate: { file: 'ship.toml', from_version: '0.9.0', to_version: '1.0.0', by_hand: true,
  files: [{ path: 'ship.toml', version: '0.9.0', automatic: 6, by_hand: 1, counts: '6 automatic, 1 by hand', writable: true,
   places: [{ fix: 'llm-removed-provider', text: 'Replace an llm row of a removed provider with a harness and a model.', field: 'agents.reviewer.llm[0].provider', line: 12 }] }],
  actions: [{ id: 'update', key: 'u', label: 'update what is automatic and stop' }, { id: 'diff', key: 'd', label: 'show the diff' }, { id: 'cancel', key: 'c', label: 'cancel' }] } };
 const refuse = (status, body) => {
  const real = window.fetch;
  window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
   window.fetch = real;
   answers.push(route(url, init).body);
   return Promise.resolve({ ok: false, status, json: () => Promise.resolve(body) });
  });
 };

 await send({ type: 'snapshot', run: { state: 'starting' }, steps: [], requests: [offer], limits: {} });
 await until(() => dialog() && dialog().open, 'the modal of the offer');
 check(!heldDesign || !$('.view'), 'a Line was drawn before the design');

 // The place left by hand, with its guide step, and the stop choice first.
 const place = $('.lrm-place', dialog());
 check(place && place.textContent.includes('line 12 · agents.reviewer.llm[0].provider') && place.textContent.includes('Replace an llm row'), 'the place left by hand is ' + (place && place.textContent));
 check($('.lrm-guide code', place).textContent === 'llm-removed-provider', 'the place does not name its guide step');
 check($('.lrm-lead', dialog()).textContent.includes('stops the run'), 'the modal does not say Update stops the run');
 check(first().textContent.startsWith('Update what is automatic and stop'), 'the first button reads ' + first().textContent);
 check(document.activeElement === first(), 'the stop choice does not have the keys');

 // U presses it; the run refuses, and the modal says why with its buttons back.
 refuse(409, { error: 'ship.toml is not writable' });
 dialog().dispatchEvent(new KeyboardEvent('keydown', { key: 'u', bubbles: true, cancelable: true }));
 await until(() => posted().length === 1, 'the answer posted');
 check(JSON.stringify(posted()[0].migrate) === '{"update":true}', 'U posted ' + JSON.stringify(posted()[0]));
 await until(() => $('.lrq-msg', dialog()).textContent === 'ship.toml is not writable', 'the refusal shown');
 check(!first().disabled && !cancel().disabled && dialog().open, 'a refused answer left the modal busy');

 // The same offer sent again, as a snapshot after the stream reconnects,
 // keeps the refusal and where the files are scrolled to; so does one whose
 // files changed, which draws the dialog again.
 const style = document.createElement('style');
 style.textContent = 'dialog.lrm-sheet .lrm-main { max-height: 60px; overflow: auto; }';
 document.head.append(style);
 const main = () => /** @type {HTMLElement} */ ($('.lrm-main', dialog()));
 main().scrollTop = 30;
 const top = main().scrollTop;
 check(top > 0, 'the files do not scroll');
 await send({ type: 'snapshot', run: { state: 'starting' }, steps: [], requests: [JSON.parse(JSON.stringify(offer))], limits: {} });
 await new Promise(resolve => requestAnimationFrame(resolve));
 check($('.lrq-msg', dialog()).textContent === 'ship.toml is not writable', 'the same offer again wiped the refusal: ' + $('.lrq-msg', dialog()).textContent);
 check(main().scrollTop === top, 'the same offer again scrolled the files to ' + main().scrollTop);
 const changed = JSON.parse(JSON.stringify(offer));
 changed.migrate.files[0].backup = 'ship.toml.bak';
 await send({ type: 'snapshot', run: { state: 'starting' }, steps: [], requests: [changed], limits: {} });
 await until(() => dialog().textContent.includes('ship.toml.bak'), 'the changed offer drawn');
 check($('.lrq-msg', dialog()).textContent === 'ship.toml is not writable', 'drawing the offer again wiped the refusal: ' + $('.lrq-msg', dialog()).textContent);
 check(main().scrollTop === top, 'drawing the offer again scrolled the files to ' + main().scrollTop);
 style.remove();

 // Cancel posts update false.
 click(cancel());
 await until(() => posted().length === 2, 'Cancel posted');
 check(posted()[1].id === 'migrate' && JSON.stringify(posted()[1].migrate) === '{"update":false}', 'Cancel posted ' + JSON.stringify(posted()[1]));

 // The run ends at the offer, with no design: the page says it ended, and why.
 await send({ type: 'closed', id: 'migrate' });
 await send({ type: 'run', run: { state: 'done', exit: 2, verdict: 'the run could not start' } });
 await until(() => document.body.classList.contains('over'), 'the end of the run');
 check(!dialog().open, 'the modal stayed after the end');
 check($('#runbar').textContent.includes('The run failed, exit 2: the run could not start.') && document.body.dataset.end === 'failed', 'the run bar does not say the run ended: ' + $('#runbar').textContent);
 const end = $('.lrm-end', box());
 check(visible(end) && !box().hidden && end.textContent.includes('you cancelled it, so no file was written'), 'the page does not say why the run ended: ' + (end && end.textContent));
 // A frame more, so an error a painter throws on the empty page fails the
 // scenario.
 await new Promise(resolve => requestAnimationFrame(resolve));
 pass();
});
