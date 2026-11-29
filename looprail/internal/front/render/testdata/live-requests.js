// live-requests.js feeds the live page of ship.toml the requests a
// run makes and answers them as a person would. Each open request is a
// slim row of #requests, with no form, text box or button that answers, and
// opens in a modal of the shell by itself: the inputs the run needs, in the
// start review's modal with only its Inputs section, a refused answer, its
// Cancel, a question with the text kept over a close, a checkpoint, a
// proceed and the operator's queue, each posting what it should; a request
// that arrives while another modal is open waits as its row and opens
// next, answering one moves on to the next, and a request answered
// elsewhere shows read-only. Failed steps go through the failure bar and
// the failure modal, which opens on its own, with its keys, its Feedback
// and Ask box, a refused answer and two failures at once. It checks what
// each posts, that each modal is a real dialog whose buttons stay in view,
// that two requests show on the Line and beside a step's details, and the
// contrast of the bar and of the modals in both themes.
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
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const card = id => $('[data-lrq-id="' + id + '"]', $('#requests'));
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
 // The request modal, whose rows are in #requests with the failure bar's.
 const atitle = () => $('#lrr-title').textContent;
 const arow = id => $('.lrq-row[data-lrq-open="' + id + '"]');
 const nothingAnswers = () => $$('#requests form, #requests textarea, #requests input, #requests select, #requests .lrq-acts, #requests [data-lrq]').length === 0;

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const aov = $('.lrr-ov'), asheet = $('.lrr-sheet'), afoot = $('.lrr-foot');
 const review = $('article.card[data-path="review"]');
 check(review && review.id, 'ship.toml has no card for review');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [
  { name: 'code', path: 'code', kind: 'agent', status: 'passed' },
  { name: 'review', path: 'review', kind: 'agent', status: 'failed', started: '2026-11-12T01:00:00Z', finished: '2026-11-12T01:00:42Z' }], requests: [], limits: {} });
 check($('#requests').hidden && aov.hidden, 'the requests show with none open');

 // The inputs request opens the start review's modal with only its Inputs
 // section; a 422 shows under its fields, Esc keeps what was typed and the
 // row brings the modal back, and Cancel declines.
 const opener = $('#theme-toggle');
 opener.focus();
 await send({ type: 'request', request: { id: 'in1', kind: 'inputs', fields: [
  { name: 'task', type: 'string', describe: 'string', description: 'What to build.', required: true },
  { name: 'branch', type: 'string', describe: 'string', default: 'main', required: false },
  { name: 'mode', type: 'enum', describe: 'one of fast, slow', values: ['fast', 'slow'], given: 'slow', required: false }] } });
 check(!$('#requests').hidden && visible(arow('in1')) && nothingAnswers(), 'the inputs request is not a bare row');
 check(arow('in1').textContent.includes('The run needs its inputs') && $('.lrq-rowopen', arow('in1')).textContent === 'Open', 'the inputs row says ' + arow('in1').textContent);
 check(!aov.hidden && visible(asheet) && asheet.getAttribute('role') === 'dialog' && asheet.getAttribute('aria-modal') === 'true', 'the inputs request did not open its modal');
 check(asheet.getAttribute('aria-labelledby') === 'lrr-title' && atitle() === 'The run needs its inputs' && aov.dataset.kind === 'ask', 'the modal is titled ' + atitle());
 check($('.lrr-sub', asheet).textContent === 'the run waits for your answer', 'the sub line says ' + $('.lrr-sub', asheet).textContent);
 check($$('.lrc-sec', asheet).map(s => $('.lrc-title', s).textContent).join() === 'Inputs' && !asheet.textContent.includes('Models') && !asheet.textContent.includes('Limits'), 'the inputs modal does not hold only Inputs');
 check($$('.lrc-sec .lrc-body', asheet).every(b => !b.hidden), 'the inputs are not open to fill in');
 const fields = $$('.lrc-field', asheet);
 check(fields.length === 3, 'the form has ' + fields.length + ' fields');
 check($('.lrq-name', fields[0]).textContent === 'task' && $('.lrq-desc', fields[0]).textContent === 'What to build.', 'the task field lacks its name or description');
 check($('textarea', fields[0]) && $('textarea', fields[1]).placeholder === 'main' && !$('input', fields[1]), 'the string fields are not multi-line boxes or the branch field does not show its default');
 const select = $('select', fields[2]);
 check(select && select.value === 'slow' && [...select.options].map(o => o.value).join() === ',fast,slow', 'the mode field does not offer its values with slow given');
 check($('.lrq-type', fields[2]).textContent === 'one of fast, slow', 'the mode field does not say what it takes');
 for (const f of fields) {
  const input = $('.lrq-input', f);
  check($('label', f).htmlFor === input.id, 'a field label names no input');
 }
 check($$('button', afoot).map(b => b.textContent).join() === 'Start the run,Cancel,Copy as command line', 'the foot offers ' + $$('button', afoot).map(b => b.textContent));
 check(document.activeElement === named(afoot, 'Start the run'), 'Start does not have the keys');
 check($('#requests').inert && $('.top').inert, 'the page behind the modal is not inert');
 type($('.lrq-input', fields[0]), 'x');
 type($('.lrq-input', fields[1]), 'dev');
 reply(422, { errors: [{ field: 'task', msg: 'task is too short' }, { field: '', msg: 'the inputs do not agree' }] });
 click(named(afoot, 'Start the run'));
 await answered({ id: 'in1', values: { task: 'x', branch: 'dev', mode: 'slow' } }, 'the inputs form');
 await until(() => $('.lrq-ferr', fields[0]).textContent === 'task is too short', 'the error under task');
 check($('.lrq-input', fields[0]).getAttribute('aria-invalid') === 'true' && !$('.lrq-input', fields[1]).getAttribute('aria-invalid'), 'the field in error is not marked');
 check($('.lrq-input', fields[0]).value === 'x' && $('.lrq-input', fields[1]).value === 'dev' && select.value === 'slow', 'the form did not keep what was typed');
 check(document.activeElement === $('.lrq-input', fields[0]), 'focus is not on the first field in error');
 check($('.lrq-msg', afoot).textContent === 'the inputs do not agree', 'the error with no field does not show');
 check(!named(afoot, 'Start the run').disabled && !aov.hidden, 'a 422 closed the modal or left it disabled');
 // Esc closes it, sends nothing, gives focus back; the row brings it back
 // with what was typed and the errors.
 let n = posted().length;
 key(document.activeElement, 'Escape');
 check(aov.hidden && posted().length === n && !$('#requests').inert, 'Esc did not close the modal without answering');
 check(document.activeElement === arow('in1') && visible(arow('in1')), 'focus did not return to the row');
 click(arow('in1'));
 check(!aov.hidden && $('.lrq-input', $$('.lrc-field', asheet)[0]).value === 'x' && $('.lrq-input', $$('.lrc-field', asheet)[1]).value === 'dev', 'the row did not bring back what was typed');
 check($('.lrq-ferr', $$('.lrc-field', asheet)[0]).textContent === 'task is too short', 'the row did not bring back the error');
 click(named(afoot, 'Cancel'));
 await answered({ id: 'in1', cancel: true }, 'Cancel of the inputs');
 await until(() => aov.hidden, 'the modal to close after its answer');
 check($('.lm-toast').textContent === 'Sent: Cancel.' && $('.lrq-rowopen', arow('in1')).textContent === 'Sending…', 'the toast says ' + $('.lm-toast').textContent);
 await send({ type: 'closed', id: 'in1' });
 check(!arow('in1') && $('#requests').hidden, 'a closed request left its row');

 // A question: its step, its ask and a box in the modal, a refused answer,
 // what was typed kept over a close, and Ctrl+Enter.
 await send({ type: 'request', request: { id: 'q1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?' } });
 check(!aov.hidden && nothingAnswers() && atitle() === 'review asks', 'the question does not open its modal: ' + atitle());
 check($('.lrq-ask', asheet).textContent === 'Ship it?' && $('.lrq-rowstep', arow('q1')).textContent === 'review' && $('.lrq-rowerr', arow('q1')).textContent === 'Ship it?', 'the question does not show its ask');
 check(document.activeElement === $('textarea', asheet) && $('label', asheet).htmlFor === $('textarea', asheet).id, 'focus is not in the box of the question');
 type($('textarea', asheet), 'yes, ship it');
 key(document.activeElement, 'Escape');
 check(aov.hidden, 'Esc did not close the question');
 click(arow('q1'));
 check($('textarea', asheet).value === 'yes, ship it', 'the box did not keep what was typed over a close');
 reply(409, { error: 'the run no longer waits for this answer' });
 click(named(afoot, 'Send the answer'));
 check(named(afoot, 'Send the answer').disabled, 'the button is not disabled while the answer is on its way');
 await until(() => $('.lrq-msg', afoot).textContent === 'the run no longer waits for this answer', 'the refused answer in the modal');
 check(!named(afoot, 'Send the answer').disabled && $('textarea', asheet).value === 'yes, ship it' && !aov.hidden, 'a refused answer did not give the modal back');
 n = posted().length;
 $('textarea', asheet).dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true, cancelable: true }));
 await answered({ id: 'q1', text: 'yes, ship it' }, 'the question');
 await until(() => aov.hidden, 'the question to close after its answer');
 click(arow('q1'));
 check(named(afoot, 'Send the answer').disabled, 'the modal is enabled again before its request closed');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'q1' });

 // A checkpoint, a proceed and the operator's queue, each in its modal.
 await send({ type: 'request', request: { id: 'c1', kind: 'checkpoint', dir: '/tmp/runs/ship-1', saved: '2026-11-12T01:00:00Z', finished: ['code', 'lint'] } });
 check(!aov.hidden && nothingAnswers() && atitle() === 'A checkpoint was found' && asheet.textContent.includes('/tmp/runs/ship-1') && asheet.textContent.includes('Finished: code, lint.'), 'the checkpoint does not say what it saved');
 check($$('button', afoot).map(b => b.textContent).join() === 'Continue,Start over', 'the checkpoint offers ' + $$('button', afoot).map(b => b.textContent));
 click(named(afoot, 'Continue'));
 await answered({ id: 'c1', continue: true }, 'Continue');
 await send({ type: 'closed', id: 'c1' });
 await send({ type: 'request', request: { id: 'c2', kind: 'checkpoint', dir: '/tmp/runs/ship-1', saved: '2026-11-12T01:00:00Z' } });
 click(named(afoot, 'Start over'));
 await answered({ id: 'c2', continue: false }, 'Start over');
 await send({ type: 'closed', id: 'c2' });
 await send({ type: 'request', request: { id: 'p1', kind: 'proceed', dir: '/tmp/runs/ship-1', why: 'The looprail changed since the checkpoint.' } });
 check(!aov.hidden && $('.lrq-ask', asheet).textContent === 'The looprail changed since the checkpoint.' && $$('button', afoot).map(b => b.textContent).join() === 'Proceed,Stop', 'the proceed does not say why');
 click(named(afoot, 'Stop'));
 await answered({ id: 'p1', continue: false }, 'Stop');
 await send({ type: 'closed', id: 'p1' });
 await send({ type: 'request', request: { id: 'oq', kind: 'question', about: 'operator_queue', ask: 'The operator has 2 turns queued.', choices: ['finish', 'close'] } });
 check(!aov.hidden && atitle() === 'The run ended and its operator asks' && $('.lrq-ask', asheet).textContent === 'The operator has 2 turns queued.' && $$('button', afoot).map(b => b.textContent).join() === 'Finish the turns,Close the run', 'the operator queue shows as ' + asheet.textContent);
 check($('.lrq-rowerr', arow('oq')).textContent === 'The operator has 2 turns queued.' && arow('oq').dataset.about === 'operator_queue', 'the operator row says ' + arow('oq').textContent);
 click(named(afoot, 'Finish the turns'));
 await answered({ id: 'oq', action: 'finish' }, 'Finish the turns');
 await send({ type: 'closed', id: 'oq' });
 check(aov.hidden && $('#requests').hidden, 'the answered requests left a modal or a row');

 // A request answered elsewhere does not open by itself: its row says Show
 // and opens it read-only.
 await send({ type: 'request', request: { id: 'e1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?', elsewhere: true } });
 check(aov.hidden && $('.lrq-rowopen', arow('e1')).textContent === 'Show', 'a request answered elsewhere opened by itself');
 click(arow('e1'));
 check(!aov.hidden && !$('textarea', asheet) && $$('button', afoot).length === 0 && asheet.textContent.includes('Answer it where the run was started') && $('.lrq-ask', asheet).textContent === 'Ship it?', 'the read-only modal offers a way to answer');
 check($('.lrr-x', asheet).textContent === 'Close' && document.activeElement === $('.lrr-x', asheet), 'the read-only modal does not close by its button');
 click($('.lrr-x', asheet));
 check(aov.hidden && document.activeElement === arow('e1'), 'the read-only modal did not close');
 await send({ type: 'closed', id: 'e1' });

 // A failed step: a row in the failure bar, and the modal opens on its
 // own, with the evidence at full width when no operator investigates.
 const ov = $('.lrq-ov'), sheet = $('.lrq-sheet'), bar = $('.lrq-bar');
 const row = id => $('.lrq-row[data-lrq-open="' + id + '"]');
 const labels = () => $$('.lrq-foot .lrq-btn').map(b => $(':scope > span:not(.lrq-star)', b).textContent);
 const choice = words => $$('.lrq-foot .lrq-btn').find(b => $(':scope > span:not(.lrq-star)', b).textContent === words);
 const output = Array.from({ length: 40 }, (_, i) => i === 37 ? '--- FAIL: TestLogin (0.01s)' : 'ok  pkg/' + i).join('\n') + '\n';
 const failure = (id, extra) => ({ type: 'request', request: Object.assign({ id, kind: 'question', step: 'review', path: 'review', ask: 'Step review failed: an old wording. Continue, or stop?',
  choices: ['retry', 'skip', 'stop', 'feedback', 'ask'], failure: { error: 'exit 1: the tests failed', summary: 'The change broke two tests.', output, log: '/tmp/runs/ship-1/logs/review.log' } }, extra) });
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
 n = posted().length;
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
 await send({ type: 'request', request: { id: 'f7', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.', choices: [null, '', 'retry'] } });
 check(!ov.hidden && labels().join() === 'Retry review', 'bad choices offer ' + labels());
 check($('#lrq-error', sheet).textContent === 'Step review failed.' && !$('.lrq-etab', sheet), 'with no failure.error the modal does not fall back to ask');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f7' });
 check(ov.hidden, 'closing the request left its modal open');
 await send({ type: 'request', request: { id: 'f8', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.', choices: [null, 7] } });
 check(labels().join() === 'Continue,Stop the run', 'no usable choice offers ' + labels());
 click(choice('Continue'));
 await answered({ id: 'f8', text: 'continue' }, 'Continue on a failure with no choice');
 await send({ type: 'closed', id: 'f8' });

 // looprail-answer opens the modal of a failure seen before, and a
 // question with choices is a failure.
 await send({ type: 'request', request: { id: 'q2', kind: 'question', step: 'approve', path: 'approve', ask: 'Approve the change?', choices: ['approve', 'reject'] } });
 check(labels().join() === 'Approve,Reject', 'the choices show as ' + labels());
 key(document.activeElement, 'Escape');
 check(live.answerAt('approve') === true && !ov.hidden, 'looprail-answer for approve opened nothing');
 click(choice('Reject'));
 await answered({ id: 'q2', action: 'reject' }, 'a choice');
 await send({ type: 'closed', id: 'q2' });
 check(!live.answerAt('review'), 'looprail-answer took a path nothing asks about');

 // Two open requests show as two rows in both views; the first opens by
 // itself and the second waits as its row, then opens once the first closes.
 await send({ type: 'request', request: { id: 'q3', kind: 'question', step: 'review', path: 'review', ask: 'Which branch?' } });
 await send({ type: 'request', request: { id: 'c3', kind: 'checkpoint', dir: '/tmp/runs/ship-2' } });
 const both = () => visible(arow('q3')) && visible(arow('c3'));
 check(both() && $$('#requests .lrq-row').map(e => e.dataset.lrqOpen).join() === 'q3,c3' && nothingAnswers(), 'two requests do not both show as rows in the Line view');
 check($('.lrq-heading').textContent === 'The run asks 2 things', 'the heading says ' + $('.lrq-heading').textContent);
 check(!aov.hidden && atitle() === 'review asks', 'the request that arrived second opened before the first');
 location.hash = '#step-code';
 await until(() => document.body.dataset.mode === 'detail', 'the details of code');
 check(both(), 'two requests do not both show beside a step\'s details');
 location.hash = '#overview~line';
 await until(() => document.body.dataset.rail === 'on', 'the Line view again');

 // The modal of an ask, in both themes, with its buttons in view.
 const settleAsk = () => asheet.getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
 settleAsk();
 const afootBox = afoot.getBoundingClientRect();
 check(afootBox.top >= 0 && afootBox.bottom <= innerHeight + 1, 'the buttons are out of view: ' + afootBox.top + ' to ' + afootBox.bottom + ' of ' + innerHeight);
 for (const t of ['light', 'dark']) {
  document.documentElement.dataset.theme = t;
  settleAsk();
  contrast(asheet, 'the request modal in ' + t);
  contrast(arow('c3'), 'the row of a request in ' + t);
 }
 if (theme) document.documentElement.dataset.theme = theme; else delete document.documentElement.dataset.theme;

 // Answering the first shows the second without a click, as the failure
 // modal does; the toast says what was sent.
 click(named(afoot, 'Send the answer'));
 await answered({ id: 'q3', text: '' }, 'the first of two requests');
 await until(() => atitle() === 'A checkpoint was found', 'the second request');
 check(!aov.hidden && asheet.contains(document.activeElement) && $('.lm-toast').textContent === 'Sent: your answer.', 'the modal did not move on to the second request');
 await send({ type: 'closed', id: 'q3' });
 check(!aov.hidden && atitle() === 'A checkpoint was found' && !arow('q3'), 'the modal closed with a request open');
 key(document.activeElement, 'Escape');
 check(aov.hidden && visible(arow('c3')) && document.activeElement === arow('c3'), 'Esc did not leave the request as its row');

 // A request that arrives while a modal is open waits as its row, and the
 // modal of the shell is not taken from it: a failure waits in the bar.
 await send({ type: 'request', request: { id: 'q4', kind: 'question', step: 'review', path: 'review', ask: 'Which branch?' } });
 check(!aov.hidden && atitle() === 'review asks', 'a new question did not open its modal');
 await send(failure('f9', { step: 'code', path: 'code' }));
 check(!aov.hidden && ov.hidden && visible(row('f9')), 'a failure took the modal of a question, or is not in the bar');
 key(document.activeElement, 'Escape');
 check(aov.hidden && ov.hidden, 'a failure opened its modal once the question closed');
 await send({ type: 'closed', id: 'f9' });
 await send({ type: 'closed', id: 'q4' });
 await send({ type: 'closed', id: 'c3' });

 // looprail-answer for a plain question's path opens its modal, with focus
 // in its box; with the failure modal open, the question waits as its row
 // and opens next.
 await send({ type: 'request', request: { id: 'q5', kind: 'question', step: 'review', path: 'review', ask: 'Which branch?' } });
 key(document.activeElement, 'Escape');
 check(live.answerAt('review') === true && !aov.hidden && document.activeElement === $('textarea', asheet) && ov.hidden, 'looprail-answer for a plain question did not open its modal');
 key(document.activeElement, 'Escape');
 await send(failure('f10', { step: 'code', path: 'code' }));
 click(row('f10'));
 check(!ov.hidden && aov.hidden, 'the failure modal did not open');
 check(live.answerAt('review') === true && aov.hidden && !ov.hidden && visible(arow('q5')), 'looprail-answer opened a second modal over the first');
 key(document.activeElement, 'Escape');
 check(ov.hidden && !aov.hidden && atitle() === 'review asks', 'the request did not open once the failure modal closed');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f10' });
 await send({ type: 'closed', id: 'q5' });
 check($('#requests').hidden && aov.hidden, 'the requests stay shown with none open');
 pass();
});
