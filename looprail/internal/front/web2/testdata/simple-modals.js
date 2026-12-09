// simple-modals.js runs on the Simple page after render's
// live-prelude.js, which stands in for the server: it feeds the run's
// events to the Expert page's scripts the page carries and checks that
// they answer the run on it as on the Expert page. A question opens by
// itself in the request modal and leaves a "needs you" row in #requests; a
// failure opens the failure modal from the Steps panel's row; the run's
// Pause and Stop… show in the status bar, and Stop… asks in the Stop
// modal; a long value in an open modal is a chip that opens the value
// viewer above it, out of the modal queue, and Esc closes the viewer
// alone; the header's inputs stay pressable over an open modal, and their
// +N chip opens every input above it, in a modal of its own;
// and once the run ended with outputs, the Outputs modal opens by itself.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 const shut = dlg => click($('.jv-close', dlg));
 const rov = () => $('.lrc-ov'), rsheet = () => $('.lrc-sheet');
 const fov = () => $('.lm-ov[data-el="failure"]');
 const viewer = () => $('dialog.jv-dlg[open]');
 try {
  check(!$('form[data-reply-form]') && !$('dialog[data-op-sheet]') && !$('dialog[data-stop-dialog]') && !$('dialog[data-value-dialog]'), 'the page still draws a card or a dialog of its own');
  check($('#requests') && $('#requests').hidden, 'the page has no #requests, or shows it with nothing open');

  // The run's controls are the Expert page's, in the status bar.
  await send({ type: 'snapshot', run: { state: 'running', loop: 'demo', controls: true }, steps: [
   { name: 'build', path: 'build', kind: 'shell', status: 'failed', started: '2026-11-12T01:00:00Z', finished: '2026-11-12T01:00:42Z' },
   { name: 'ask', path: 'ask', kind: 'agent', status: 'running', started: '2026-11-12T01:00:00Z' }], requests: [], limits: {} });
  const kill = () => $('header.top .nowbox .runcontrols .runkill');
  await until(() => visible(kill()), 'Stop… in the status bar');
  click(kill());
  const cov = $('.lm-ov[data-el="controls"]');
  check(cov && !cov.hidden, 'Stop… opened no Stop modal');
  click(named(cov, 'Stop the run'));
  await until(() => controls.length === 1, 'the kill posted');
  check(JSON.stringify(controls[0]) === JSON.stringify({ action: 'kill' }), 'Stop posted ' + JSON.stringify(controls[0]));

  // A question opens by itself in the request modal, and leaves a row.
  await send({ type: 'request', request: { id: 'q1', kind: 'question', source: 'agent', question_kind: 'text', step: 'ask', path: 'ask', ask: 'Which way?',
   proposal: { value: { plan: 'the long way round, through every town on the coast and back again by the hills', steps: [1, 2, 3] }, text: 'it is safer' } } });
  await until(() => !rov().hidden, 'the request modal');
  check(visible($('#requests .lrq-qrow[data-lrq-req="q1"]')), 'the question left no row in #requests');

  // A long value in the modal is a chip that opens the viewer above it.
  const chip = $('.jv-chip', rsheet());
  check(chip, 'the proposal shows no chip: ' + rsheet().textContent);
  click(chip);
  check(viewer() && viewer().matches(':modal'), 'the chip opened no viewer');
  check(!rov().hidden && looprail.modal.openName() === 'requests' && !looprail.modal.queue.has('jv'), 'the viewer took the place of the modal, or joined its queue');
  check(viewer().textContent.includes('through every town'), 'the viewer shows ' + viewer().textContent);
  check(viewer().contains(document.activeElement), 'the focus is not in the viewer');
  key(document.activeElement, 'Escape');
  check(!rov().hidden, 'Esc in the viewer closed the request modal');
  shut(viewer());
  await until(() => !viewer(), 'the viewer to close');
  check(!rov().hidden, 'closing the viewer closed the request modal');
  click(named(rsheet(), 'Use this answer'));
  await until(() => posted().length === 1, 'the proposal posted');
  await send({ type: 'closed', id: 'q1' });
  await until(() => rov().hidden, 'the request modal to close');

  // A failure opens from the Steps panel's row.
  await send({ type: 'request', request: { id: 'f1', kind: 'question', step: 'build', path: 'build', ask: 'Step build failed.', choices: ['retry', 'skip', 'stop'], failure: { error: 'exit 1' } } });
  await until(() => fov() && !fov().hidden, 'the failure modal by itself');
  looprail.modal.open().close();
  await until(() => fov().hidden, 'the failure modal to close');
  const row = $('#steps .lv-answer');
  check(row, 'the Steps panel has no row for the failure');
  click(row);
  check(!fov().hidden, 'the Steps panel\'s row opened no failure modal');

  // The header's inputs stay pressable above the open modal, which starts
  // below them, and the +N chip opens every input above it, out of the
  // queue; Esc closes that alone.
  const more = $('header.top [data-inputs-all-open]');
  check(more && !more.closest('[inert]'), 'the header has no +N chip, or it is inert under the failure modal');
  if (!visible(more)) click($('header.top .fold[data-fold="inputs"]'));
  await until(() => visible(more), 'the +N chip shown over the failure modal');
  await until(() => $('.lm-sheet', fov()).getBoundingClientRect().top >= $('header.top .inrow').getBoundingClientRect().bottom - 1, 'the failure modal below the inputs');
  const at = more.getBoundingClientRect(), hit = document.elementFromPoint(at.left + at.width / 2, at.top + at.height / 2);
  check(hit && more.contains(hit), 'the +N chip is under ' + (hit && hit.outerHTML.slice(0, 120)));
  click(more);
  check(viewer() && $$('dt', viewer()).length === 5 && viewer().textContent.includes('••••') && !viewer().textContent.includes('hunter2'), 'the +N chip shows ' + (viewer() && viewer().textContent));
  check(!fov().hidden && looprail.modal.openName() === 'failure' && !looprail.modal.queue.has('jv'), 'the inputs modal took the place of the failure modal, or joined its queue');
  key(document.activeElement, 'Escape');
  check(!fov().hidden, 'Esc in the inputs modal closed the failure modal');
  shut(viewer());
  await until(() => !viewer(), 'the inputs modal to close');
  check(!fov().hidden, 'closing the inputs modal closed the failure modal');
  looprail.modal.open().close();
  await send({ type: 'closed', id: 'f1' });

  // A form's list is the Expert page's grid, with its JSON editor: a wrong
  // type is flagged on its cell and holds the answer back.
  await send({ type: 'request', request: { id: 'q2', kind: 'question', source: 'agent', question_kind: 'form', step: 'ask', path: 'ask', ask: 'Which ports?',
   form: [{ name: 'ports', type: 'array', items: { type: 'integer' } }] } });
  await until(() => !rov().hidden && $('.lrg', rsheet()), 'the grid in the request modal');
  const cell = () => $('.lrg-in', rsheet());
  check(visible(cell()) && document.activeElement === cell(), 'the grid\'s first cell is hidden or has no focus');
  cell().value = 'x';
  cell().dispatchEvent(new Event('input', { bubbles: true }));
  click(named(rsheet(), 'Send the answer'));
  check(posted().length === 1 && cell().getAttribute('aria-invalid') === 'true', 'a wrong type sent, or is not flagged');
  click(named(rsheet(), 'Edit as JSON'));
  const area = $('.lje-area', rsheet());
  check(visible(area) && $('.lje-badge', rsheet()).textContent === 'Valid JSON' && area.value === '[\n  "x"\n]', 'Edit as JSON shows ' + (area && area.value));
  area.value = '[80, 443]';
  area.dispatchEvent(new Event('input', { bubbles: true }));
  click(named(rsheet(), 'Send the answer'));
  await until(() => posted().length === 2, 'the list posted');
  check(posted()[1].id === 'q2' && JSON.stringify(posted()[1].values) === '{"ports":[80,443]}', 'the list posted ' + JSON.stringify(posted()[1]));
  await send({ type: 'closed', id: 'q2' });
  await until(() => rov().hidden, 'the request modal to close');

  // A human step's typed question is the Expert page's too: its options
  // under their groups' headings, the selected ones picked, which Send
  // takes, and no Let the agent decide or Add files.
  await send({ type: 'request', request: { id: 'q3', kind: 'question', question_kind: 'multi_choice', step: 'build', path: 'build', ask: 'Which ship?', default: ['b'],
   options: [{ id: 'a', group: 'Now' }, { id: 'b', group: 'Later', selected: true }] } });
  await until(() => !rov().hidden && $('.lra-choices', rsheet()), 'the step\'s question in the request modal');
  check($$('.lra-glabel', rsheet()).map(l => l.textContent).join() === 'Now,Later' && $$('.lra-choices input:checked', rsheet()).map(b => b.value).join() === 'b',
   'the step\'s question draws ' + rsheet().textContent);
  check(!named(rsheet(), 'Let the agent decide') && !$('input[type="file"]', rsheet()), 'the step\'s question offers to decline or to add files');
  click(named(rsheet(), 'Send the answer'));
  await until(() => posted().length === 3, 'the step\'s answer posted');
  check(posted()[2].id === 'q3' && JSON.stringify(posted()[2].values) === '["b"]', 'the step\'s answer posted ' + JSON.stringify(posted()[2]));
  await send({ type: 'closed', id: 'q3' });
  await until(() => rov().hidden, 'the request modal to close');

  // The run ends with outputs: the Outputs modal opens by itself.
  await send({ type: 'run', run: { state: 'done', loop: 'demo', exit: 0, verdict: 'every step passed', outputs: { report: 'done' } } });
  await until(() => $('.lm-ov[data-el="run-outputs"]') && !$('.lm-ov[data-el="run-outputs"]').hidden, 'the Outputs modal');
  check(visible($('#runbar .runouts-open')), 'the run bar has no Outputs button');
  pass();
 } catch (e) { failed(String(e && e.message || e)); }
});
