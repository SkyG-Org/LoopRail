// live-requests.js feeds the live page of ship.toml the requests a
// run makes and answers them as a person would: the inputs form and a
// refused answer, a question, one with choices, which is no failure, a
// checkpoint, a proceed, and failed steps
// through the failure bar and the failure modal, which opens on its own,
// with its keys, its Feedback and Ask box, a refused answer and two
// failures at once. It checks what each posts, that the modal is a real
// dialog whose decision bar stays in view, that two requests show on the
// Line and beside a step's details, and the contrast of the bar and of the
// modal in both themes.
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
   answers.push(route(url, init).body);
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
  { name: 'task', schema: { type: 'string' }, describe: 'string', description: 'What to build.', required: true },
  { name: 'branch', schema: { type: 'string' }, describe: 'string', default: 'main', required: false },
  { name: 'mode', schema: { type: 'string', enum: ['fast', 'slow'] }, describe: 'one of fast, slow', given: 'slow', required: false }] } });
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

 // A form takes any schema: an array or an object is a text area that takes
 // JSON, an integer a numeric line and a boolean a menu, and the run's message
 // for a wrong entry shows under the field.
 await send({ type: 'request', request: { id: 'in2', kind: 'inputs', fields: [
  { name: 'count', schema: { type: 'integer' }, describe: 'integer', required: true },
  { name: 'ready', schema: { type: 'boolean' }, describe: 'boolean', required: true },
  { name: 'tags', schema: { type: 'array', items: { type: 'string' } }, describe: 'array of string', required: true },
  { name: 'meta', schema: { type: 'object' }, describe: 'object', default: '{"a":1}', required: false },
  { name: 'ratio', schema: { type: 'number' }, describe: 'number', required: false }] } });
 const form2 = card('in2'), ins = $$('.lrq-input', form2);
 check(ins.map(i => i.tagName).join() === 'INPUT,SELECT,TEXTAREA,TEXTAREA,INPUT', 'the controls are ' + ins.map(i => i.tagName));
 check(ins[0].inputMode === 'numeric' && ins[4].inputMode === 'decimal', 'a number does not take the numeric keyboard');
 check([...ins[1].options].map(o => o.value).join() === ',true,false', 'the boolean does not offer true and false');
 type(ins[0], '2');
 ins[1].value = 'true';
 type(ins[2], '["a","b"]');
 type(ins[3], '{"k": 1}');
 reply(422, { errors: [{ field: 'tags', msg: '"x" is not an array' }] });
 click(named(form2, 'Start the run'));
 await answered({ id: 'in2', values: { count: '2', ready: 'true', tags: '["a","b"]', meta: '{"k": 1}', ratio: '' } }, 'the JSON inputs form');
 await until(() => $('.lrq-ferr', $$('.lrq-field', form2)[2]).textContent === '"x" is not an array', 'the message of the schema under tags');
 check(ins[2].value === '["a","b"]', 'the form did not keep the JSON typed');
 await send({ type: 'closed', id: 'in2' });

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

 // A failed step: a row in the failure bar, and the modal opens on its
 // own, with the evidence at full width when no operator investigates.
 const ov = $('.lrq-ov'), sheet = $('.lrq-sheet'), bar = $('.lrq-bar');
 const row = id => $('.lrq-row[data-lrq-open="' + id + '"]');
 const labels = () => $$('.lrq-foot .lrq-btn').map(b => $(':scope > span:not(.lrq-star)', b).textContent);
 const choice = words => $$('.lrq-foot .lrq-btn').find(b => $(':scope > span:not(.lrq-star)', b).textContent === words);
 const output = Array.from({ length: 40 }, (_, i) => i === 37 ? '--- FAIL: TestLogin (0.01s)' : 'ok  pkg/' + i).join('\n') + '\n';
 const failure = (id, extra) => ({ type: 'request', request: Object.assign({ id, kind: 'question', step: 'review', path: 'review', ask: 'Step review failed: an old wording. Continue, or stop?',
  choices: ['retry', 'skip', 'stop', 'feedback', 'ask'], failure: { error: 'exit 1: the tests failed', summary: 'The change broke two tests.', output, log: '/tmp/runs/ship-1/logs/review.log' } }, extra) });
 const opener = $('#theme-toggle');
 opener.focus();
 const title = document.title;
 await send(failure('f1'));
 check(!ov.hidden && visible(sheet), 'a new failure did not open the modal');
 check(visible(bar) && visible(row('f1')) && $('.lrq-rowerr', row('f1')).textContent === 'exit 1: the tests failed' && !card('f1'), 'the failure does not show as a row of the bar');
 check($('.lrq-lead', bar).textContent === 'A step failed and the run waits for you', 'the bar says ' + $('.lrq-lead', bar).textContent);
 check(document.title === '(1) failed · ' + title, 'the title is ' + document.title);
 check(sheet.getAttribute('role') === 'dialog' && sheet.getAttribute('aria-modal') === 'true', 'the modal is not a modal dialog');
 check($('#lrq-title').textContent === 'review failed' && $('.lrq-sub', sheet).textContent === 'agent step · ran 42s · the run waits for your answer', 'the modal is titled ' + $('.lrq-mhead', sheet).textContent);
 check($('#lrq-error', sheet).textContent === 'exit 1: the tests failed' && !sheet.textContent.includes('an old wording'), 'the modal does not show failure.error');
 check(sheet.contains(document.activeElement) && document.activeElement === choice('Retry review'), 'focus is not on the first choice');
 check($$('.lrq-etab', sheet).map(b => b.textContent).join() === 'Output40 lines,Explanation', 'the evidence tabs are ' + $$('.lrq-etab', sheet).map(b => b.textContent));
 const term = $('.lrq-term', sheet), hot = $$('.lrq-ln.is-hot', term);
 check($$('.lrq-ln', term).length === 40 && hot.length === 1 && $('.lrq-lnn', hot[0]).textContent === '38', 'the output marks ' + hot.map(l => l.textContent));
 check(term.scrollHeight <= term.clientHeight || term.scrollTop + term.clientHeight >= term.scrollHeight - 2, 'the output is not scrolled to its end');
 check($('.lrq-logp', sheet).textContent === '/tmp/runs/ship-1/logs/review.log' && named(sheet, 'Copy path'), 'the modal does not show the log path');
 // Copy path copies through the page's one clipboard helper: on a page
 // the clipboard API refuses, through a selected field, as the header's
 // path chips do.
 const picked = [], execCommand = document.execCommand;
 Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: () => Promise.reject(new Error('refused')) } });
 document.execCommand = cmd => { const f = document.activeElement; picked.push(cmd + ':' + (f instanceof HTMLTextAreaElement ? f.value : '')); return true; };
 const copyPath = named(sheet, 'Copy path');
 click(copyPath);
 await until(() => copyPath.textContent === 'Copied', 'Copy path to say it copied');
 check(picked.join() === 'copy:/tmp/runs/ship-1/logs/review.log', 'Copy path copied ' + picked.join());
 document.execCommand = execCommand;
 await until(() => copyPath.textContent === 'Copy path', 'Copy path to read Copy path again');
 choice('Retry review').focus();
 click($('.lrq-etab[data-value="summary"]', sheet));
 check($('#lrq-panel', sheet).textContent === 'The change broke two tests.' && document.activeElement === $('.lrq-etab[data-value="summary"]', sheet), 'the Explanation tab shows ' + $('#lrq-panel', sheet).textContent);
 click($('.lrq-etab[data-value="output"]', sheet));
 check($('.lrq-main', sheet).classList.contains('is-solo') && !visible($('.lrq-opcol', sheet)), 'the operator\'s column shows with no operator');
 check(labels().join() === 'Retry review,Skip,Feedback…,Ask the agent…,Stop the run', 'the modal offers ' + labels());
 check(choice('Retry review').classList.contains('primary') && $('.lrq-actsside', sheet).contains(choice('Stop the run')), 'Retry is not first and Stop the run is not apart');
 check(!$('textarea', sheet), 'the modal shows a text box before Feedback or Ask');
 // The entrances end at once, so the modal is where it rests.
 const settle = () => [sheet, bar].forEach(root => root.getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); }));
 settle();
 const foot = $('.lrq-foot', sheet).getBoundingClientRect();
 check(foot.top >= 0 && foot.bottom <= innerHeight + 1, 'the decision bar is out of view: ' + foot.top + ' to ' + foot.bottom + ' of ' + innerHeight);
 check(innerWidth < 900 || row('f1').getBoundingClientRect().height < 60, 'the bar row is ' + row('f1').getBoundingClientRect().height + ' tall');
 check($('#requests').inert && $('.top').inert, 'the page behind the modal is not inert');
 const inside = $$('a[href], button:not([disabled]), textarea, summary, [tabindex="0"]', sheet).filter(visible);
 inside[inside.length - 1].focus();
 key(document.activeElement, 'Tab');
 check(document.activeElement === inside[0], 'Tab from the last control left the modal');
 key(document.activeElement, 'Tab', true);
 check(document.activeElement === inside[inside.length - 1], 'Shift+Tab from the first control left the modal');

 // The contrast of the failure bar and of the modal, in light and in dark.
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
  for (const root of [sheet, bar]) root.getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
  contrast(sheet, 'the modal in ' + t);
  contrast(bar, 'the failure bar in ' + t);
  seen.push(backdrop(sheet).join());
 }
 check(seen[0] !== seen[1], 'the modal looks the same in both themes: ' + seen);
 if (theme) document.documentElement.dataset.theme = theme; else delete document.documentElement.dataset.theme;

 // Esc closes it, posts nothing, gives focus back, and leaves the row.
 let n = posted().length;
 key(document.activeElement, 'Escape');
 check(ov.hidden && posted().length === n, 'Esc did not close the modal without answering');
 check(document.activeElement === opener, 'focus did not return to what opened the modal');
 check(!$('#requests').inert && visible(row('f1')) && document.title.startsWith('(1) failed'), 'the failure left the bar once the modal closed');

 // The row opens it again, and the scrim and Answer later close it.
 click(row('f1'));
 check(!ov.hidden, 'the row did not open the modal');
 click($('.lrq-scrim'));
 check(ov.hidden && posted().length === n && document.activeElement === row('f1'), 'the scrim did not close the modal');
 click(row('f1'));
 check($('.lrq-x', sheet).textContent === 'Answer later', 'the close button says ' + $('.lrq-x', sheet).textContent);
 click($('.lrq-x', sheet));
 check(ov.hidden, 'Answer later did not close the modal');

 // R presses Retry, which sends no text; the modal closes, and a toast
 // says what was sent.
 click(row('f1'));
 key(document.activeElement, 'r');
 await answered({ id: 'f1', action: 'retry' }, 'R');
 await until(() => ov.hidden, 'the modal to close after its answer');
 check($('.lrq-toast').textContent === 'Sent: Retry review.' && $('.lrq-rowopen', row('f1')).textContent === 'Sending…', 'the toast says ' + $('.lrq-toast').textContent);
 await send({ type: 'closed', id: 'f1' });
 check(bar.hidden && $('#requests').hidden && document.title === title, 'the closed failure stays in the bar, or the title');

 await send(failure('f2'));
 click(choice('Stop the run'));
 await answered({ id: 'f2', action: 'stop' }, 'Stop the run');
 await send({ type: 'closed', id: 'f2' });

 // Feedback opens a box, which refuses to send nothing; Ctrl+Enter sends
 // it, and Esc closes the box but not the modal.
 await send(failure('f3'));
 n = posted().length;
 click(choice('Feedback…'));
 const text = () => /** @type {HTMLTextAreaElement} */ ($('#lrq-text', sheet));
 check(visible(text()) && document.activeElement === text() && choice('Feedback…').getAttribute('aria-expanded') === 'true', 'Feedback did not open its box');
 key(text(), 'Escape');
 check(!text() && !ov.hidden, 'Esc in the box did not close only the box');
 key(document.activeElement, 'b');
 check(visible(text()), 'B did not open the Feedback box');
 click(named(sheet, 'Send feedback'));
 check(posted().length === n && $('.lrq-msg', sheet).textContent.startsWith('Write something first'), 'empty feedback posted');
 type(text(), 'Fix the flaky test first.');
 text().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true, cancelable: true }));
 await answered({ id: 'f3', action: 'feedback', text: 'Fix the flaky test first.' }, 'Feedback');
 await send({ type: 'closed', id: 'f3' });

 // A refused answer shows its error and gives the buttons back; Ask sends
 // its box's text.
 await send(failure('f4'));
 reply(409, { error: 'the run no longer waits for this answer' });
 key(document.activeElement, 's');
 check(choice('Skip').disabled, 'the choices stay enabled while the answer is on its way');
 await until(() => $('.lrq-msg', sheet).textContent === 'the run no longer waits for this answer', 'the refused answer in the modal');
 check(!choice('Skip').disabled && !ov.hidden, 'a refused answer did not give the choices back');
 key(document.activeElement, 'a');
 type(text(), 'Why did you change choiceButtons?');
 click(named(sheet, 'Ask'));
 await answered({ id: 'f4', action: 'ask', text: 'Why did you change choiceButtons?' }, 'Ask');
 await send({ type: 'closed', id: 'f4' });

 // Two failures show as two rows and two tabs; answering one shows the other.
 await send(failure('f5'));
 await send(failure('f6', { step: 'code', path: 'code' }));
 check($$('.lrq-row').length === 2 && $('.lrq-lead', bar).textContent === '2 steps failed and the run waits for you' && document.title.startsWith('(2) failed · '), 'two failures show as ' + bar.textContent);
 check($('#lrq-title').textContent === 'review failed' && $$('.lrq-tab', sheet).map(t => t.textContent).join() === 'review,code', 'the modal shows ' + $('.lrq-mhead', sheet).textContent);
 click(choice('Skip'));
 await answered({ id: 'f5', action: 'skip' }, 'Skip of the first of two');
 await until(() => $('#lrq-title').textContent === 'code failed', 'the other failure');
 check(!ov.hidden && sheet.contains(document.activeElement), 'the modal did not move on to the other failure');
 await send({ type: 'closed', id: 'f5' });
 check(!$('.lrq-tab', sheet), 'one failure left still shows tabs');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f6' });

 // Choices that are not non-empty strings are left out.
 await send({ type: 'request', request: { id: 'f7', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.', choices: [null, '', 'retry'], failure: {} } });
 check(!ov.hidden && labels().join() === 'Retry review', 'bad choices offer ' + labels());
 check($('#lrq-error', sheet).textContent === 'Step review failed.' && !$('.lrq-etab', sheet), 'with no failure.error the modal does not fall back to ask');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f7' });
 check(ov.hidden, 'closing the request left its modal open');
 await send({ type: 'request', request: { id: 'f8', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.', choices: [null, 7], failure: {} } });
 check(labels().join() === 'Continue,Stop the run', 'no usable choice offers ' + labels());
 click(choice('Continue'));
 await answered({ id: 'f8', text: 'continue' }, 'Continue on a failure with no choice');
 await send({ type: 'closed', id: 'f8' });

 // looprail-answer opens the modal of a failure seen before.
 await send(failure('f9'));
 key(document.activeElement, 'Escape');
 check(ov.hidden && live.answerAt('review') === true && !ov.hidden, 'looprail-answer for review did not open its failure');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f9' });

 // A human step's question with choices is no failure: a card with a
 // button per choice, which sends the note beside it.
 await send({ type: 'request', request: { id: 'q2', kind: 'question', step: 'approve', path: 'approve', ask: 'Approve the change?', choices: ['approve', 'reject'] } });
 check(ov.hidden && !$('.lrq-row') && visible(card('q2')), 'a question with choices opened the failure modal');
 check(buttons(card('q2')).join() === 'Approve,Reject', 'the choices show as ' + buttons(card('q2')));
 check(live.answerAt('approve') === true && card('q2').classList.contains('is-called') && ov.hidden, 'looprail-answer for approve did not call up its card');
 type($('textarea', card('q2')), 'Too risky today.');
 click(named(card('q2'), 'Reject'));
 await answered({ id: 'q2', action: 'reject', text: 'Too risky today.' }, 'a choice');
 await send({ type: 'closed', id: 'q2' });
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
