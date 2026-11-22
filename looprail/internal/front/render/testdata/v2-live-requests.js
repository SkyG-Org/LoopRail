// v2-live-requests.js feeds the live V2 page of ship.toml the requests a
// run makes and answers them as a person would: the inputs form and a
// refused answer, a question, a checkpoint, a proceed, and a failed step
// through its card and through the failure modal. It checks what each
// posts, that the modal is a real dialog, that two requests show on the
// Line and beside a step's details, and the contrast of a card and of the modal in both themes.
document.addEventListener('DOMContentLoaded', async function () {
 const live = window.looprailLive;
 const visible = e => !!e && e.getClientRects().length > 0;
 const sorted = o => JSON.stringify(o, Object.keys(o).sort());
 const last = () => posted()[posted().length - 1];
 const answered = async (want, what) => {
  const n = posted().length;
  await until(() => posted().length > n || document.body.dataset.failure, what + ' posted');
  check(posted().length === n + 1, what + ' posted ' + JSON.stringify(posted().slice(n)));
  check(sorted(last()) === sorted(want), what + ' posted ' + JSON.stringify(last()) + ', not ' + JSON.stringify(want));
 };
 const card = id => $('[data-lrq-id="' + id + '"]', $('#requests'));
 const buttons = root => $$('.lrq-acts button', root).map(b => b.textContent);
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const type = (input, text) => { input.value = text; input.dispatchEvent(new Event('input', { bubbles: true })); };
 const key = (target, k, shift) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, shiftKey: !!shift, bubbles: true, cancelable: true }));
 // reply makes the next answer get status and body from the server.
 const reply = (status, body) => {
  const real = window.fetch;
  window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
   window.fetch = real;
   answers.push(JSON.parse(init.body));
   return Promise.resolve({ ok: false, status, json: () => Promise.resolve(body) });
  });
 };

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const review = $('article.card[data-path="review"]');
 check(review && review.id, 'ship.toml has no card for review');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [
  { name: 'code', path: 'code', kind: 'agent', status: 'passed' },
  { name: 'review', path: 'review', kind: 'agent', status: 'failed', started: '2026-11-12T01:00:00Z', finished: '2026-11-12T01:00:42Z' }], requests: [], limits: {} });
 check($('#requests').hidden, 'the requests show with none open');

 // The inputs form: a field per entry, a 422 under its fields, and closed.
 await send({ type: 'request', request: { id: 'in1', kind: 'inputs', fields: [
  { name: 'task', type: 'string', describe: 'string', description: 'What to build.', required: true },
  { name: 'branch', type: 'string', describe: 'string', default: 'main', required: false },
  { name: 'mode', type: 'enum', describe: 'one of fast, slow', values: ['fast', 'slow'], given: 'slow', required: false }] } });
 const form = card('in1');
 check(!$('#requests').hidden && visible(form) && form.tagName === 'FORM', 'the inputs form does not show');
 const fields = $$('.lrq-field', form);
 check(fields.length === 3, 'the form has ' + fields.length + ' fields');
 check($('.lrq-name', fields[0]).textContent === 'task' && $('.lrq-req', fields[0]) && $('.lrq-desc', fields[0]).textContent === 'What to build.', 'the task field lacks its name, required or description');
 check(!$('.lrq-req', fields[1]) && $('.lrq-hint', fields[1]).textContent === 'Default: main', 'the branch field does not show its default');
 const select = $('select', fields[2]);
 check(select && select.value === 'slow' && [...select.options].map(o => o.value).join() === ',fast,slow', 'the mode field does not offer its values with slow given');
 check($('.lrq-type', fields[2]).textContent === 'one of fast, slow', 'the mode field does not say what it takes');
 for (const f of fields) {
  const input = $('.lrq-input', f);
  check($('label', f).htmlFor === input.id, 'a field label names no input');
 }
 type($('.lrq-input', fields[0]), 'x');
 type($('.lrq-input', fields[1]), 'dev');
 reply(422, { errors: [{ field: 'task', msg: 'task is too short' }, { field: '', msg: 'the inputs do not agree' }] });
 click(named(form, 'Start the run'));
 await answered({ id: 'in1', values: { task: 'x', branch: 'dev', mode: 'slow' } }, 'the inputs form');
 await until(() => $('.lrq-ferr', fields[0]).textContent === 'task is too short', 'the error under task');
 check($('.lrq-input', fields[0]).getAttribute('aria-invalid') === 'true' && !$('.lrq-input', fields[1]).getAttribute('aria-invalid'), 'the field in error is not marked');
 check($('.lrq-input', fields[0]).value === 'x' && $('.lrq-input', fields[1]).value === 'dev' && select.value === 'slow', 'the form did not keep what was typed');
 check(document.activeElement === $('.lrq-input', fields[0]), 'focus is not on the first field in error');
 check($('.lrq-msg', form).textContent === 'the inputs do not agree', 'the error with no field does not show');
 check(!named(form, 'Start the run').disabled, 'the form stays disabled after a 422');
 await send({ type: 'closed', id: 'in1' });
 check(!card('in1') && $('#requests').hidden, 'a closed request left its form');

 // A question: its step as a link, a refused answer, then the text.
 await send({ type: 'request', request: { id: 'q1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?' } });
 const q = card('q1');
 check($('.lrq-step', q).getAttribute('href') === '#' + review.id && $('.lrq-step', q).textContent === 'review', 'the question does not link its step');
 check($('.lrq-ask', q).textContent === 'Ship it?', 'the question does not show its ask');
 type($('textarea', q), 'yes, ship it');
 reply(409, { error: 'the run no longer waits for this answer' });
 click(named(q, 'Send the answer'));
 check(named(q, 'Send the answer').disabled, 'the button is not disabled while the answer is on its way');
 await until(() => $('.lrq-msg', q).textContent === 'the run no longer waits for this answer', 'the refused answer on the card');
 check(!named(q, 'Send the answer').disabled && $('textarea', q).value === 'yes, ship it', 'a refused answer did not enable the card again');
 click(named(q, 'Send the answer'));
 await answered({ id: 'q1', text: 'yes, ship it' }, 'the question');
 check(named(q, 'Send the answer').disabled, 'the card is enabled again before its request closed');
 await send({ type: 'closed', id: 'q1' });

 // A question with choices posts the choice as its action.
 await send({ type: 'request', request: { id: 'q2', kind: 'question', step: 'approve', path: 'approve', ask: 'Approve the change?', choices: ['approve', 'reject'] } });
 check(buttons(card('q2')).join() === 'Answer the failure,Approve,Reject', 'the choices show as ' + buttons(card('q2')));
 click(named(card('q2'), 'Reject'));
 await answered({ id: 'q2', action: 'reject' }, 'a choice');
 await send({ type: 'closed', id: 'q2' });

 // A checkpoint and a proceed.
 await send({ type: 'request', request: { id: 'c1', kind: 'checkpoint', dir: '/tmp/runs/ship-1', saved: '2026-11-12T01:00:00Z', finished: ['code', 'lint'] } });
 check(card('c1').textContent.includes('/tmp/runs/ship-1') && card('c1').textContent.includes('Finished: code, lint.'), 'the checkpoint does not say what it saved');
 click(named(card('c1'), 'Continue'));
 await answered({ id: 'c1', continue: true }, 'Continue');
 await send({ type: 'closed', id: 'c1' });
 await send({ type: 'request', request: { id: 'c2', kind: 'checkpoint', dir: '/tmp/runs/ship-1', saved: '2026-11-12T01:00:00Z' } });
 click(named(card('c2'), 'Start over'));
 await answered({ id: 'c2', continue: false }, 'Start over');
 await send({ type: 'closed', id: 'c2' });
 await send({ type: 'request', request: { id: 'p1', kind: 'proceed', dir: '/tmp/runs/ship-1', why: 'The looprail changed since the checkpoint.' } });
 check($('.lrq-ask', card('p1')).textContent === 'The looprail changed since the checkpoint.', 'the proceed does not say why');
 click(named(card('p1'), 'Stop'));
 await answered({ id: 'p1', continue: false }, 'Stop');
 await send({ type: 'closed', id: 'p1' });

 // A failed step: looprail-answer opens the modal, which shows the error.
 const failure = id => ({ type: 'request', request: { id, kind: 'question', step: 'review', path: 'review', ask: 'Step review failed: an old wording. Continue, or stop?',
  choices: ['retry', 'skip', 'stop', 'feedback', 'ask'], failure: { error: 'exit 1: the tests failed', summary: 'The change broke two tests.' } } });
 await send(failure('f1'));
 check(card('f1').classList.contains('is-failure') && $('.lrq-error', card('f1')).textContent === 'exit 1: the tests failed', 'the failure card does not show failure.error');
 const ov = $('.lrq-ov'), sheet = $('.lrq-sheet');
 const opener = $('#theme-toggle');
 opener.focus();
 check(live.answerAt('review') === true, 'looprail-answer for review opened nothing');
 check(!ov.hidden && visible(sheet), 'the modal does not show');
 check(sheet.getAttribute('role') === 'dialog' && sheet.getAttribute('aria-modal') === 'true', 'the modal is not a modal dialog');
 check($('#lrq-title').textContent === 'Step review failed', 'the modal is titled ' + $('#lrq-title').textContent);
 check($('#lrq-error', sheet).textContent === 'exit 1: the tests failed' && !sheet.textContent.includes('an old wording'), 'the modal does not show failure.error');
 check(sheet.textContent.includes('The change broke two tests.'), 'the modal does not show the summary');
 check(buttons(sheet).join() === 'Retry Step,Skip,Stop,Feedback,Ask', 'the modal offers ' + buttons(sheet));
 check(sheet.contains(document.activeElement), 'focus did not move into the modal');
 check($('#requests').inert && $('.top').inert, 'the page behind the modal is not inert');
 const inside = $$('a[href], button:not([disabled]), textarea', sheet);
 inside[inside.length - 1].focus();
 key(document.activeElement, 'Tab');
 check(document.activeElement === inside[0], 'Tab from the last control left the modal');
 key(document.activeElement, 'Tab', true);
 check(document.activeElement === inside[inside.length - 1], 'Shift+Tab from the first control left the modal');

 // The contrast of a card and of the modal, in light and in dark.
 const canvas = document.createElement('canvas');
 canvas.width = canvas.height = 1;
 const paint = canvas.getContext('2d', { willReadFrequently: true });
 const rgba = c => {
  paint.clearRect(0, 0, 1, 1);
  paint.fillStyle = '#000';
  paint.fillStyle = c;
  paint.fillRect(0, 0, 1, 1);
  const d = paint.getImageData(0, 0, 1, 1).data;
  return [d[0], d[1], d[2], d[3] / 255];
 };
 const over = (top, under) => top.slice(0, 3).map((v, i) => v * top[3] + under[i] * (1 - top[3])).concat(1);
 const backdrop = e => {
  const layers = [];
  for (let n = e; n; n = n.parentElement) {
   const c = rgba(getComputedStyle(n).backgroundColor);
   if (c[3] > 0) layers.push(c);
   if (c[3] === 1) break;
  }
  return layers.reverse().reduce((under, top) => over(top, under), [255, 255, 255, 1]);
 };
 const lum = c => {
  const [r, g, b] = c.slice(0, 3).map(v => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
 };
 const ratio = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
 const contrast = (root, what) => {
  let n = 0;
  for (const e of [root, ...$$('*', root)]) {
   if (!visible(e) || e.disabled || ![...e.childNodes].some(t => t.nodeType === 3 && t.textContent.trim())) continue;
   const bg = backdrop(e), fg = over(rgba(getComputedStyle(e).color), bg), r = ratio(fg, bg);
   check(r >= 4.5, what + ': "' + e.textContent.trim().slice(0, 40) + '" has a contrast of ' + r.toFixed(2));
   n++;
  }
  check(n > 3, what + ' has only ' + n + ' texts');
 };
 const theme = document.documentElement.dataset.theme, seen = [];
 for (const t of ['light', 'dark']) {
  document.documentElement.dataset.theme = t;
  // The colours ease into the theme: end every transition and entrance at once.
  for (const root of [sheet, $('#requests')]) root.getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
  contrast(sheet, 'the modal in ' + t);
  contrast(card('f1'), 'the failure card in ' + t);
  seen.push(backdrop(sheet).join());
 }
 check(seen[0] !== seen[1], 'the modal looks the same in both themes: ' + seen);
 if (theme) document.documentElement.dataset.theme = theme; else delete document.documentElement.dataset.theme;

 // Esc closes it, posts nothing, and gives focus back.
 let n = posted().length;
 key(document.activeElement, 'Escape');
 check(ov.hidden && posted().length === n, 'Esc did not close the modal without answering');
 check(document.activeElement === opener, 'focus did not return to what opened the modal');
 check(!$('#requests').inert, 'the page stays inert after the modal closed');

 // The scrim closes it too; Retry Step from the card's modal sends no text.
 click(named(card('f1'), 'Answer the failure'));
 check(!ov.hidden, 'Answer the failure did not open the modal');
 click($('.lrq-scrim'));
 check(ov.hidden && posted().length === n && document.activeElement === named(card('f1'), 'Answer the failure'), 'the scrim did not close the modal');
 click(named(card('f1'), 'Answer the failure'));
 type($('textarea', sheet), 'not sent with a retry');
 click(named(sheet, 'Retry Step'));
 await answered({ id: 'f1', action: 'retry' }, 'Retry Step');
 await until(() => ov.hidden, 'the modal to close after its answer');
 await send({ type: 'closed', id: 'f1' });

 await send(failure('f2'));
 check(live.answerAt('review', null), 'looprail-answer did not open f2');
 click(named(sheet, 'Stop'));
 await answered({ id: 'f2', action: 'stop' }, 'Stop');
 await send({ type: 'closed', id: 'f2' });

 await send(failure('f3'));
 live.answerAt('review');
 click(named(sheet, 'Feedback'));
 await answered({ id: 'f3', action: 'feedback' }, 'Feedback with an empty box');
 await until(() => ov.hidden, 'the modal to close after feedback');
 await send({ type: 'closed', id: 'f3' });
 await send(failure('f4'));
 live.answerAt('review');
 type($('textarea', sheet), 'Fix the flaky test first.');
 click(named(sheet, 'Feedback'));
 await answered({ id: 'f4', action: 'feedback', text: 'Fix the flaky test first.' }, 'Feedback');
 await send({ type: 'closed', id: 'f4' });

 // Choices that are not non-empty strings are left out.
 await send({ type: 'request', request: { id: 'f5', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.', choices: [null, '', 'retry'] } });
 check(live.answerAt('review'), 'a failure with bad choices did not open');
 check(buttons(sheet).join() === 'Retry Step', 'bad choices offer ' + buttons(sheet));
 check($('#lrq-error', sheet).textContent === 'Step review failed.', 'with no failure.error the modal does not fall back to ask');
 check(!$('textarea', sheet), 'the modal has a box though no choice takes text');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f5' });
 check(ov.hidden, 'closing the request left its modal open');
 await send({ type: 'request', request: { id: 'f6', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.', choices: [null, 7] } });
 live.answerAt('review');
 check(buttons(sheet).join() === 'Continue,Stop the run', 'no usable choice offers ' + buttons(sheet));
 click(named(sheet, 'Continue'));
 await answered({ id: 'f6', text: 'continue' }, 'Continue on a failure with no choice');
 await send({ type: 'closed', id: 'f6' });
 check(!live.answerAt('review'), 'looprail-answer took a path nothing asks about');

 // Two open requests show in both views.
 await send({ type: 'request', request: { id: 'q3', kind: 'question', step: 'review', path: 'review', ask: 'Which branch?' } });
 await send({ type: 'request', request: { id: 'c3', kind: 'checkpoint', dir: '/tmp/runs/ship-2' } });
 const both = () => visible(card('q3')) && visible(card('c3'));
 check(both() && $$('.lrq', $('#requests')).map(e => e.dataset.lrqId).join() === 'q3,c3', 'two requests do not both show in the Line view');
 check($('.lrq-heading').textContent === 'The run asks 2 things', 'the heading says ' + $('.lrq-heading').textContent);

 // looprail-answer for a plain question brings its card up, with focus in
 // its box, and opens no modal.
 check(live.answerAt('review') === true, 'looprail-answer for a plain question was not taken');
 check(card('q3').classList.contains('is-called') && document.activeElement === $('textarea', card('q3')), 'the question card was not called up');
 check(ov.hidden, 'a plain question opened the failure modal');
 location.hash = '#step-code';
 await until(() => document.body.dataset.mode === 'detail', 'the details of code');
 check(both(), 'two requests do not both show beside a step\'s details');
 location.hash = '#overview~line';
 await until(() => document.body.dataset.rail === 'on', 'the Line view again');
 await send({ type: 'closed', id: 'q3' });
 await send({ type: 'closed', id: 'c3' });
 check($('#requests').hidden, 'the requests stay shown with none open');
 pass();
});
