// live-migrate-reload.js opens the live page of ship.toml after its run
// ended at the offer to update a file with a step left by hand, before
// any design: the snapshot holds no request and no design, only the run's
// view of the offer. The page still says the run ended and why: with
// ?chose=update, that the automatic steps were written and the place left
// by hand; otherwise, that the run was cancelled, never that you
// cancelled it, since the page cannot tell who did.
const heldDesign = window.testDesign;
window.testDesign = null;

document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const box = () => $('#requests');
 const update = new URLSearchParams(location.search).get('chose') === 'update';
 const migrate = { file: 'ship.toml', by_hand: true, chose: update ? 'update' : 'cancel',
  files: [{ path: 'ship.toml', places: [{ fix: 'llm-removed-provider', text: 'Replace an llm row of a removed provider with a harness and a model.', field: 'agents.reviewer.llm[0].provider', line: 12 }] }] };
 const run = update
  ? { state: 'done', exit: 1, end: 'failed', verdict: 'a step failed', migrate }
  : { state: 'done', exit: 130, end: 'cancelled', verdict: 'a signal or its client stopped it', migrate };

 await send({ type: 'snapshot', run, steps: [], requests: [], limits: {} });
 await until(() => document.body.classList.contains('over'), 'the end of the run');
 check(!heldDesign || !$('.view'), 'a Line was drawn with no design');
 const dialog = /** @type {HTMLDialogElement} */ ($('dialog.lrm-sheet', box()));
 check(!dialog || !dialog.open, 'the modal of the offer opened after the end');
 await until(() => visible($('.lrm-end', box())), 'the note of the end');
 const end = $('.lrm-end', box());
 check(!box().hidden, 'the requests box is hidden');
 if (update) {
  check(end.textContent.includes('the automatic steps of ship.toml were written'), 'the note does not say the update was written: ' + end.textContent);
  const place = $('.lrm-place', end);
  check(place && $('.lrm-path', place).textContent === 'ship.toml' && place.textContent.includes('line 12 · agents.reviewer.llm[0].provider') && place.textContent.includes('Replace an llm row'),
   'the place left by hand is ' + (place && place.textContent));
  check($('.lrm-guide code', place).textContent === 'llm-removed-provider', 'the place does not name its guide step');
 } else {
  check(end.textContent.includes('the run was cancelled, so no file was written'), 'the note does not say the run was cancelled: ' + end.textContent);
  check(!/\byou\b/i.test(end.textContent), 'the note says you cancelled it: ' + end.textContent);
  check(!$('.lrm-place', end), 'the note of a cancelled run lists places');
 }
 // A frame more, so an error a painter throws on the empty page fails the
 // scenario.
 await new Promise(resolve => requestAnimationFrame(resolve));
 pass();
});
