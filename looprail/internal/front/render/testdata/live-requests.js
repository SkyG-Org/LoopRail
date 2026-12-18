// live-requests.js feeds the live page of ship.toml the requests a run
// makes and answers them as a person would. #requests holds rows only, and
// each request opens by itself in a modal, once, in arrival order: a step's
// question with focus in its box, a refused answer that shows again after a
// close and a reopen, Ctrl+Enter, a checkpoint, a mismatch, the operator
// queue, each with focus where it lands, the operator's command, edited,
// and a sign-in, one server at a time: its three steps, a failure and the
// pasted address; a sign-in to agent harnesses, its methods, its terminal
// and the password field that sending clears, and skip; failed steps through the failure bar and the failure modal, with
// its keys, its Feedback and Ask box, a
// refused answer and two failures at once. With two open requests answering
// the first shows the second, whatever its kind; a request the person
// closed does not open again by itself; Esc closes a modal whose answer is
// in flight; a request or a failure the run closes before the reply to its
// answer moves the modal on at once, in arrival order, and the reply still
// toasts; looprail-answer and a failure that arrive while a modal is
// open wait as their rows; a request marked elsewhere shows read-only from
// its row. It checks what each posts, that the modals are real dialogs
// whose foot stays in view, that two requests show on the Line and beside
// a step's details, and the contrast of the rows and of the modals in both
// themes.
document.addEventListener('DOMContentLoaded', async function () {
 const live = looprail.live;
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
 // hold keeps the next answer on its way until the function it gives is
 // called with the status the server answers.
 const hold = () => {
  const real = window.fetch;
  let done = null;
  window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
   window.fetch = real;
   answers.push(route(url, init).body);
   return new Promise(resolve => { done = status => resolve({ ok: status === 200, status, json: () => Promise.resolve({ ok: true }) }); });
  });
  return status => done(status);
 };
 // The request modal, and the row of each request that is no failure.
 const rov = () => $('.lrc-ov'), rsheet = () => $('.lrc-sheet');
 const rshown = () => !rov().hidden && visible(rsheet());
 const rtitle = () => $('#lrc-title') ? $('#lrc-title').textContent : '';
 const rmsg = () => $('.lrc-foot .lrq-msg').textContent;
 const rbox = () => /** @type {HTMLTextAreaElement} */ ($('textarea', rsheet()));
 const qrow = id => $('.lrq-qrow[data-lrq-req="' + id + '"]', $('#requests'));
 const ids = () => $$('.lrq-qrow', $('#requests')).map(r => r.dataset.lrqReq).join();
 // rowsOnly says #requests holds no card, form or answering button.
 const rowsOnly = () => !$('#requests :is(article, form, textarea, input, select, .lrq-acts, .lrq-msg)') && $$('#requests button').every(b => b.matches('.lrq-row'));
 const question = (id, extra) => ({ type: 'request', request: Object.assign({ id, kind: 'question', step: 'review', path: 'review', ask: 'Ship it?' }, extra) });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const review = $('article.card[data-path="review"]');
 check(review && review.id, 'ship.toml has no card for review');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [
  { name: 'code', path: 'code', kind: 'agent', status: 'passed' },
  { name: 'review', path: 'review', kind: 'agent', status: 'failed', started: '2026-11-12T01:00:00Z', finished: '2026-11-12T01:00:42Z' }], requests: [], limits: {} });
 check($('#requests').hidden, 'the requests show with none open');
 const opener = $('#theme-open');
 opener.focus();

 // A question opens by itself in the request modal, a labelled dialog with
 // focus in its box, and leaves only a row in #requests.
 await send(question('q1'));
 check(rshown(), 'the question did not open in the modal by itself');
 check(rov().dataset.el === 'requests' && rov().dataset.tint === 'ask' && rov().dataset.size === 'default', 'the question is not in the smaller, amber modal of the requests');
 check(rsheet().getAttribute('role') === 'dialog' && rsheet().getAttribute('aria-modal') === 'true' && rsheet().getAttribute('aria-labelledby') === 'lrc-title', 'the modal is not a labelled modal dialog');
 check(rtitle() === 'review asks' && $('.lrq-ask', rsheet()).textContent === 'Ship it?', 'the modal shows ' + rsheet().textContent);
 check(document.activeElement === rbox(), 'focus is not in the question\'s box');
 check($('.lrc-foot').contains(named(rsheet(), 'Send the answer')) && $('.lrc-main').contains(rbox()), 'the box is not in the body, or Send the answer not in the foot');
 check(visible(qrow('q1')) && $('.lrq-rowt', qrow('q1')).textContent === 'review asks' && $('.lrq-rowask', qrow('q1')).textContent === 'Ship it?' && $('.lrq-rowopen', qrow('q1')).textContent === 'Open', 'the question\'s row says ' + (qrow('q1') && qrow('q1').textContent));
 check(rowsOnly(), 'a card shows in #requests');
 check($('#requests').inert, 'the page behind the request modal is not inert');

 // A refused answer gives the buttons back and shows its error, which
 // shows again, with what was typed, after a close and a reopen.
 type(rbox(), 'yes, ship it');
 reply(409, { error: 'the run no longer waits for this answer' });
 click(named(rsheet(), 'Send the answer'));
 check(named(rsheet(), 'Send the answer').disabled && rsheet().getAttribute('aria-busy') === 'true', 'the modal is not busy while the answer is on its way');
 await until(() => rmsg() === 'the run no longer waits for this answer', 'the refused answer in the modal');
 check(!named(rsheet(), 'Send the answer').disabled && rbox().value === 'yes, ship it', 'a refused answer did not give the modal back');
 let n = posted().length;
 key(document.activeElement, 'Escape');
 check(rov().hidden && posted().length === n && document.activeElement === opener, 'Esc did not close the question without answering');
 check(visible(qrow('q1')) && !$('#requests').inert, 'closing the question left no row');
 click(qrow('q1'));
 check(rshown() && rmsg() === 'the run no longer waits for this answer' && rbox().value === 'yes, ship it' && document.activeElement === rbox(), 'the reopened question lost its error or what was typed');

 // Ctrl+Enter in the box sends; the modal closes, and a toast says what
 // was sent.
 rbox().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true, cancelable: true }));
 await answered({ id: 'q1', text: 'yes, ship it' }, 'the question');
 await until(() => rov().hidden, 'the modal to close after its answer');
 check($('.lm-toast').textContent === 'Sent: your answer.' && $('.lrq-rowopen', qrow('q1')).textContent === 'Sending…', 'the toast says ' + $('.lm-toast').textContent);
 check(document.activeElement === qrow('q1'), 'focus did not go back to the row that opened the question');
 await send({ type: 'closed', id: 'q1' });
 check(!qrow('q1') && $('#requests').hidden, 'a closed question left its row');

 // A checkpoint, focus on Continue; a mismatch, focus on Stop; the
 // operator queue, focus on Finish the turns.
 await send({ type: 'request', request: { id: 'c1', kind: 'checkpoint', dir: '/tmp/runs/ship-1', saved: '2026-11-12T01:00:00Z', finished: ['code', 'lint'] } });
 check(rshown() && rtitle() === 'Continue from the checkpoint?' && rsheet().textContent.includes('/tmp/runs/ship-1') && rsheet().textContent.includes('Finished: code, lint.'), 'the checkpoint shows ' + rsheet().textContent);
 check(document.activeElement === named(rsheet(), 'Continue') && $('.lrq-rowask', qrow('c1')).textContent === '/tmp/runs/ship-1', 'focus is not on Continue');
 click(named(rsheet(), 'Continue'));
 await answered({ id: 'c1', continue: true }, 'Continue');
 await until(() => rov().hidden, 'the modal to close after Continue');
 check($('.lm-toast').textContent === 'Sent: Continue.', 'the toast says ' + $('.lm-toast').textContent);
 await send({ type: 'closed', id: 'c1' });
 await send({ type: 'request', request: { id: 'c2', kind: 'checkpoint', dir: '/tmp/runs/ship-1', saved: '2026-11-12T01:00:00Z' } });
 click(named(rsheet(), 'Start over'));
 await answered({ id: 'c2', continue: false }, 'Start over');
 await send({ type: 'closed', id: 'c2' });
 await send({ type: 'request', request: { id: 'p1', kind: 'proceed', dir: '/tmp/runs/ship-1', why: 'The looprail changed since the checkpoint.' } });
 check(rshown() && rtitle() === 'The checkpoint does not match the looprail' && $('.lrq-ask', rsheet()).textContent === 'The looprail changed since the checkpoint.', 'the mismatch shows ' + rsheet().textContent);
 check(document.activeElement === named(rsheet(), 'Stop') && named(rsheet(), 'Proceed'), 'focus is not on Stop');
 click(named(rsheet(), 'Stop'));
 await answered({ id: 'p1', continue: false }, 'Stop');
 await send({ type: 'closed', id: 'p1' });
 await send({ type: 'request', request: { id: 'o1', kind: 'question', about: 'operator_queue', ask: 'The run ended with exit code 0. The operator still has 2 turns queued.', choices: ['finish', 'close'] } });
 check(rshown() && rtitle() === 'The operator asks' && $('.lrq-rowt', qrow('o1')).textContent === 'The operator asks' && qrow('o1').dataset.kind === 'operator', 'the operator queue shows ' + rsheet().textContent);
 check(document.activeElement === named(rsheet(), 'Finish the turns') && named(rsheet(), 'Close the run') && !rbox(), 'focus is not on Finish the turns');
 click(named(rsheet(), 'Finish the turns'));
 await answered({ id: 'o1', action: 'finish' }, 'Finish the turns');
 await send({ type: 'closed', id: 'o1' });
 // A command the operator asks a person to run shows in full, its box
 // holds the command to edit, and Run edited sends the edit as its text.
 const cmd = 'go test ./internal/... -run TestLogin -count=1';
 await send({ type: 'request', request: { id: 'o2', kind: 'question', about: 'operator_command', ask: 'Run it?', choices: ['run', 'run_edited', 'decline'], command: { run: cmd, cwd: '/w', why: 'to see the failure' } } });
 check(rshown() && rtitle() === 'The operator asks you to run a command' && $('.lrq-ask', rsheet()).textContent === cmd && qrow('o2').dataset.kind === 'operator', 'the operator command shows ' + rsheet().textContent);
 check(rbox() && rbox().value === cmd && named(rsheet(), 'Run it') && named(rsheet(), 'Decline'), 'the box does not hold the command');
 type(rbox(), cmd + ' -v');
 click(named(rsheet(), 'Run edited'));
 await answered({ id: 'o2', action: 'run_edited', text: cmd + ' -v' }, 'Run edited');
 await send({ type: 'closed', id: 'o2' });

 // A sign-in shows one server at a time, which of how many: the three
 // steps with the box for the address, a failure with Try again, and the
 // next server once the first is signed in. Send the address posts the box.
 const link = 'https://login.example.com/authorize?state=s1';
 const signin = (a, b) => ({ type: 'request', request: { id: 'a1', kind: 'authorize', authorize: { id: 'a1', file: 'ship.toml', redirect: 'http://127.0.0.1:33418/callback', servers: [
  Object.assign({ name: 'tracker', url: 'https://tracker.example.com/mcp', issuer: 'https://login.example.com', scopes: ['issues:read'] }, a),
  Object.assign({ name: 'docs', url: 'https://docs.example.com/mcp' }, b)] } } });
 const rsub = () => $('#lrc-sub').textContent;
 const strongs = () => $$('.lrq-signin-steps > li > strong', rsheet()).map(s => s.textContent).join();
 await send(signin({ state: 'open', link }, { state: 'pending' }));
 check(rshown() && rtitle() === 'Sign in to tracker' && rsub() === 'Server 1 of 2 for ship.toml. Nothing runs until you have signed in to each.', 'the sign-in shows ' + rtitle() + ': ' + rsub());
 check(strongs() === 'Open the sign-in,Sign in,Come back' && $('a.lrq-signin-open', rsheet()).href === link, 'the sign-in\'s steps are ' + strongs());
 check($$('.lrq-signin-steps > li', rsheet())[2].contains(rbox()) && document.activeElement === rbox() && named(rsheet(), 'Send the address') && named(rsheet(), 'New link'), 'the paste box is not in the third step, with focus');
 await send(signin({ state: 'failed', error: 'the code was refused' }, { state: 'pending' }));
 check(rsub().startsWith('Server 1 of 2 ') && $('.lrq-signin-error', rsheet()).textContent === 'The sign-in failed: the code was refused.' && named(rsheet(), 'Try again') && !strongs() && !rbox(), 'the failed sign-in shows ' + rsheet().textContent);
 await send(signin({ state: 'signed-in' }, { state: 'open', link }));
 check(rtitle() === 'Sign in to docs' && rsub().startsWith('Server 2 of 2 ') && strongs() === 'Open the sign-in,Sign in,Come back', 'the second server shows ' + rtitle() + ': ' + rsub());
 type(rbox(), 'http://127.0.0.1:33418/callback?code=c1&state=s1');
 click(named(rsheet(), 'Send the address'));
 await answered({ id: 'a1', authorize: {} }, 'Send the address');
 check(JSON.stringify(last().authorize) === JSON.stringify({ action: 'paste', url: 'http://127.0.0.1:33418/callback?code=c1&state=s1' }), 'Send the address posted ' + JSON.stringify(last()));
 await send({ type: 'closed', id: 'a1' });

 // A sign-in to agent harnesses shows one harness at a time: its methods
 // to pick from, then its terminal's lines with a password field, which
 // sending clears and a changed form keeps with its focus, Enter sends,
 // and Skip it. The modal stays as the form changes under its id.
 const harness = h => ({ type: 'request', request: { id: 'a2', kind: 'authorize', authorize: { id: 'a2', file: 'ship.toml', redirect: '', servers: [], intake: 'http://127.0.0.1:33419/intake', harnesses: [
  Object.assign({ name: 'pi', command: ['pi', '--acp'], agents: ['coder'], skippable: true, hint: 'run pi login in a terminal',
   methods: [{ id: 'browser', name: 'Browser', type: 'agent' }, { id: 'login', name: 'Log in', description: 'Runs pi login', type: 'terminal', args: ['login'] }] }, h),
  { name: 'codex', command: ['codex-acp'], state: 'pending' }] } } });
 const secret = () => /** @type {HTMLInputElement} */ ($('input.lrq-secret', rsheet()));
 const idle = what => until(() => !rsheet().hasAttribute('aria-busy'), what + ' taken');
 await send(harness({ state: 'choose' }));
 check(rshown() && rtitle() === 'Sign in to pi' && rsub() === 'Harness 1 of 2 for ship.toml. Nothing runs until you have signed in to each.' && qrow('a2').dataset.kind === 'authorize', 'the harness sign-in shows ' + rtitle() + ': ' + rsub());
 check(named(rsheet(), 'Browser') && named(rsheet(), 'Log in').title === 'Runs pi login' && named(rsheet(), 'Skip it') && !secret() && !rbox(), 'the methods show ' + rsheet().textContent);
 click(named(rsheet(), 'Log in'));
 await answered({ id: 'a2', authorize: {} }, 'Log in');
 check(JSON.stringify(last().authorize) === JSON.stringify({ action: 'method', method: 'login' }), 'Log in posted ' + JSON.stringify(last()));
 await idle('the method');
 await send(harness({ state: 'open', method: 'login', terminal: ['Welcome to pi', 'Email:'] }));
 check(rshown() && rtitle() === 'Sign in to pi' && $('.lrq-signin-term', rsheet()).textContent === 'Welcome to pi\nEmail:', 'the terminal shows ' + rsheet().textContent);
 check(secret() && secret().type === 'password' && secret().autocomplete === 'off' && named(rsheet(), 'Send') && !named(rsheet(), 'Browser'), 'the password field shows ' + rsheet().innerHTML);
 type(secret(), 'me@example.com');
 click(named(rsheet(), 'Send'));
 check(secret().value === '', 'the password field still holds what was sent');
 await answered({ id: 'a2', authorize: {} }, 'Send');
 check(JSON.stringify(last().authorize) === JSON.stringify({ action: 'input', text: 'me@example.com' }), 'Send posted ' + JSON.stringify(last()));
 await idle('the input');
 check(rshown() && document.activeElement === secret(), 'focus is not back on the password field');
 type(secret(), '42');
 await send(harness({ state: 'open', method: 'login', terminal: ['Email: ***', 'Code:'] }));
 check($('.lrq-signin-term', rsheet()).textContent === 'Email: ***\nCode:' && secret().value === '42' && document.activeElement === secret(), 'a changed form lost the field, its text or its focus');
 key(secret(), 'Enter');
 await answered({ id: 'a2', authorize: {} }, 'Enter in the password field');
 check(JSON.stringify(last().authorize) === JSON.stringify({ action: 'input', text: '42' }) && secret().value === '', 'Enter posted ' + JSON.stringify(last()));
 await idle('the second input');
 click(named(rsheet(), 'Skip it'));
 await answered({ id: 'a2', authorize: {} }, 'Skip it');
 check(JSON.stringify(last().authorize) === JSON.stringify({ action: 'skip' }), 'Skip it posted ' + JSON.stringify(last()));
 await idle('the skip');
 await send({ type: 'closed', id: 'a2' });

 // With the body full the foot stays in view, on a phone too.
 await send(question('q0', { ask: Array.from({ length: 60 }, (_, i) => 'line ' + i).join('\n') }));
 rov().getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
 const rfoot = $('.lrc-foot').getBoundingClientRect();
 check(rfoot.top >= 0 && rfoot.bottom <= innerHeight + 1, 'the foot of the request modal is out of view: ' + rfoot.top + ' to ' + rfoot.bottom + ' of ' + innerHeight);
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'q0' });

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
 check(visible(bar) && visible(row('f1')) && $('.lrq-rowerr', row('f1')).textContent === 'exit 1: the tests failed' && !qrow('f1'), 'the failure does not show as a row of the bar');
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

 // The contrast of the rows and of the modals, in light and in dark.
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
 // themes checks the contrast of each root in both themes, and that the
 // first looks different in each.
 const themes = roots => {
  const theme = document.documentElement.dataset.theme, seen = [];
  for (const t of ['light', 'dark']) {
   document.documentElement.dataset.theme = t;
   // The colours ease into the theme: end every transition and entrance at once.
   for (const [root] of roots) root.getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
   for (const [root, what] of roots) contrast(root, what + ' in ' + t);
   seen.push(backdrop(roots[0][0]).join());
  }
  check(seen[0] !== seen[1], roots[0][1] + ' looks the same in both themes: ' + seen);
  if (theme) document.documentElement.dataset.theme = theme; else delete document.documentElement.dataset.theme;
 };
 themes([[sheet, 'the failure modal'], [bar, 'the failure bar']]);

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
 check($('.lm-toast').textContent === 'Sent: Retry review.' && $('.lrq-rowopen', row('f1')).textContent === 'Sending…', 'the toast says ' + $('.lm-toast').textContent);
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
 check($$('.lrq-row', bar).length === 2 && $('.lrq-lead', bar).textContent === '2 steps failed and the run waits for you' && document.title.startsWith('(2) failed · '), 'two failures show as ' + bar.textContent);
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

 // Two open requests: the second waits as its row, and answering the
 // first shows it without a click, whatever its kind. A step's question
 // with choices is no failure: a button per choice, which sends the note
 // beside it.
 await send(question('q2', { step: 'approve', path: 'approve', ask: 'Approve the change?', choices: ['approve', 'reject'] }));
 await send({ type: 'request', request: { id: 'c3', kind: 'checkpoint', dir: '/tmp/runs/ship-2' } });
 check(ov.hidden && !$('.lrq-row:not(.lrq-qrow)') && rshown() && rtitle() === 'approve asks', 'a question with choices did not open in the request modal');
 check(ids() === 'q2,c3' && visible(qrow('c3')) && $('.lrq-heading').textContent === 'The run asks 2 things', 'the two requests show as ' + ids() + ', ' + $('.lrq-heading').textContent);
 check($$('.lrq-acts button', rsheet()).map(b => b.textContent).join() === 'Approve,Reject' && document.activeElement === rbox(), 'the choices show as ' + $$('.lrq-acts button', rsheet()).map(b => b.textContent));
 type(rbox(), 'Too risky today.');
 click(named(rsheet(), 'Reject'));
 await answered({ id: 'q2', action: 'reject', text: 'Too risky today.' }, 'a choice');
 await until(() => rtitle() === 'Continue from the checkpoint?', 'the checkpoint after the question');
 check(rshown() && document.activeElement === named(rsheet(), 'Continue') && $('.lm-toast').textContent === 'Sent: Reject.', 'the modal did not move on to the checkpoint with focus on Continue');
 await send({ type: 'closed', id: 'q2' });

 // Closed, a request does not open again by itself: a new one opens, and
 // answering it moves on to none.
 key(document.activeElement, 'Escape');
 check(rov().hidden && visible(qrow('c3')), 'Esc did not close the checkpoint');
 await send(question('q3', { ask: 'Which branch?' }));
 check(rshown() && rtitle() === 'review asks', 'a new question did not open by itself');
 type(rbox(), 'main');
 click(named(rsheet(), 'Send the answer'));
 await answered({ id: 'q3', text: 'main' }, 'the branch');
 await until(() => rov().hidden, 'the modal to close with only a closed request left');
 click(qrow('c3'));
 check(rshown() && rtitle() === 'Continue from the checkpoint?', 'the row did not open the closed checkpoint');
 key(document.activeElement, 'Escape');

 // Two open requests show in both views.
 check(ids() === 'c3,q3' && rowsOnly(), 'two requests do not both show in the Line view as rows, in arrival order: ' + ids());
 location.hash = '#step-code';
 await until(() => document.body.dataset.mode === 'detail', 'the details of code');
 check(visible(qrow('q3')) && visible(qrow('c3')), 'two requests do not both show beside a step\'s details');
 location.hash = '#overview~line';
 await until(() => document.body.dataset.rail === 'on', 'the Line view again');
 await send({ type: 'closed', id: 'q3' });
 await send({ type: 'closed', id: 'c3' });
 check($('#requests').hidden, 'the requests stay shown with none open');

 // A failure answered moves on to a question; a failure that arrives while
 // the request modal is open waits in the bar, and opens once it closed.
 await send(failure('f10'));
 await send(question('q4', { step: 'approve', path: 'approve', ask: 'Post it?' }));
 check(!ov.hidden && rov().hidden && visible(qrow('q4')), 'the question opened over the failure');
 click(choice('Skip'));
 await answered({ id: 'f10', action: 'skip' }, 'Skip before a question');
 await until(() => rshown(), 'the question after the failure');
 check(ov.hidden && rtitle() === 'approve asks' && document.activeElement === rbox(), 'the failure did not move on to the question');
 await send({ type: 'closed', id: 'f10' });
 await send(failure('f11'));
 check(ov.hidden && rshown() && visible(row('f11')), 'a failure opened over the request modal');
 key(document.activeElement, 'Escape');
 check(rov().hidden && !ov.hidden && $('#lrq-title').textContent === 'review failed', 'the failure did not open once the request modal closed');

 // looprail-answer never replaces the modal that is open: the request
 // waits as its row, and opens once the modal closes.
 check(live.answerAt('approve') === true && !ov.hidden && rov().hidden, 'looprail-answer for approve replaced the failure modal');
 key(document.activeElement, 'Escape');
 check(ov.hidden && rshown() && rtitle() === 'approve asks', 'the question looprail-answer asked for did not open once the failure modal closed');
 key(document.activeElement, 'Escape');
 check(live.answerAt('approve') === true && rshown() && rtitle() === 'approve asks', 'looprail-answer did not open the question with the shell free');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f11' });

 // While an answer is in flight the modal is busy with focus on its close
 // button, and Esc closes it.
 click(qrow('q4'));
 type(rbox(), 'yes');
 const done = hold();
 named(rsheet(), 'Send the answer').focus();
 click(named(rsheet(), 'Send the answer'));
 check(named(rsheet(), 'Send the answer').disabled && rsheet().getAttribute('aria-busy') === 'true' && document.activeElement === $('.lrc-x', rsheet()), 'the modal is not busy with focus on its close button');
 key(document.activeElement, 'Escape');
 check(rov().hidden && $('.lrq-rowopen', qrow('q4')).textContent === 'Sending…', 'Esc did not close the busy modal');
 await until(() => sorted(last()) === sorted({ id: 'q4', text: 'yes' }), 'the held answer posted');
 done(200);
 await until(() => $('.lm-toast').textContent === 'Sent: your answer.' && $('.lm-toast').classList.contains('is-on'), 'the toast of the answer sent from a closed modal');
 check(rov().hidden, 'the answer sent from a closed modal opened it again');
 await send({ type: 'closed', id: 'q4' });

 // The run can close a request before the reply to its answer comes: the
 // modal moves on at once, in arrival order, and the reply still toasts.
 await send(question('q6', { ask: 'First?' }));
 await send(question('q7', { step: 'approve', path: 'approve', ask: 'Second?' }));
 check(rshown() && $('.lrq-ask', rsheet()).textContent === 'First?', 'the first question did not open');
 type(rbox(), 'one');
 const early = hold();
 click(named(rsheet(), 'Send the answer'));
 await until(() => sorted(last()) === sorted({ id: 'q6', text: 'one' }), 'the held answer to the first question posted');
 await send({ type: 'closed', id: 'q6' });
 check(rshown() && $('.lrq-ask', rsheet()).textContent === 'Second?' && document.activeElement === rbox(), 'the modal did not move on when the question closed before the reply');
 $('.lm-toast').textContent = '';
 early(200);
 await until(() => $('.lm-toast').textContent === 'Sent: your answer.', 'the toast of an answer whose request closed before the reply');
 check(rshown() && $('.lrq-ask', rsheet()).textContent === 'Second?', 'the late reply moved the modal off the second question');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'q7' });
 // A failure, then a question, then a failure: the first failure closing
 // before its reply moves on to the question, which came first.
 await send(failure('f12'));
 await send(question('q8', { step: 'approve', path: 'approve', ask: 'Between?' }));
 await send(failure('f13', { step: 'code', path: 'code' }));
 check(!ov.hidden && $('#lrq-title').textContent === 'review failed', 'the first failure did not open');
 const late = hold();
 click(choice('Skip'));
 await until(() => sorted(last()) === sorted({ id: 'f12', action: 'skip' }), 'the held Skip posted');
 await send({ type: 'closed', id: 'f12' });
 check(ov.hidden && rshown() && $('.lrq-ask', rsheet()).textContent === 'Between?', 'the failure that closed before its reply did not move on to the question that came first');
 $('.lm-toast').textContent = '';
 late(200);
 await until(() => $('.lm-toast').textContent === 'Sent: Skip.', 'the toast of a failure that closed before the reply');
 check(rshown() && ov.hidden, 'the late reply moved the modal off the question');
 key(document.activeElement, 'Escape');
 check(rov().hidden && !ov.hidden && $('#lrq-title').textContent === 'code failed', 'the second failure did not open once the question closed');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'q8' });
 await send({ type: 'closed', id: 'f13' });

 // The agent's last reply and the explanation of a failure show as
 // Markdown.
 await send(failure('fm', { failure: { error: 'exit 1', reply: MARKDOWN, summary: MARKDOWN } }));
 await until(() => !ov.hidden && $('#lrq-error', sheet).textContent === 'exit 1', 'the failure with Markdown');
 markdownShows($('#lrq-panel', sheet), "the agent's last reply");
 click($('.lrq-etab[data-value="summary"]', sheet));
 markdownShows($('#lrq-panel', sheet), 'the explanation');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'fm' });

 // A request marked elsewhere never opens by itself; its row's Show opens
 // it read-only. The contrast of the request modal and its rows.
 await send(question('q5', { elsewhere: true, ask: MARKDOWN }));
 await send({ type: 'request', request: { id: 'c4', kind: 'checkpoint', dir: '/tmp/runs/ship-3', elsewhere: true } });
 check(rov().hidden && $('.lrq-rowopen', qrow('q5')).textContent === 'Show', 'a question answered elsewhere opened by itself, or has no Show');
 click(qrow('q5'));
 check(rshown() && rsheet().textContent.includes('Answer it where the run was started') && !rbox() && !$('.lrq-acts', rsheet()) && document.activeElement === $('.lrc-x', rsheet()), 'the question answered elsewhere is not read-only');
 markdownShows($('.lrq-ask', rsheet()), 'the question');
 themes([[rsheet(), 'the request modal'], [$('#requests .lrq-heading + .lrq-rows'), 'the rows of the requests']]);
 key(document.activeElement, 'Escape');
 check(rowsOnly(), 'a request answered elsewhere drew a card');
 await send({ type: 'closed', id: 'q5' });
 await send({ type: 'closed', id: 'c4' });
 check(!live.answerAt('review'), 'looprail-answer took a path nothing asks about');
 pass();
});
