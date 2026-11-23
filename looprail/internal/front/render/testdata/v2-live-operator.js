// v2-live-operator.js feeds the live V2 page of ship.toml a faked run with
// an operator and checks what the page shows of it: a note line under a
// step's row, from the snapshot and from a note message, that opens the
// whole note; the operator's response under a failure question, revised
// under the same id without losing what was typed, with the recommended
// answer marked and a fix field whose edited text Fix posts; the Ask
// Operator button and view, which alone hold the ask box, and an answer
// as its turn's record brings it; and, once the run ended and its events
// with it, the Self-reflect and a question, each shown as waiting until
// its reply comes and then from the turn the reply names.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const item = path => $('.railhost .rl-item[data-path="' + path + '"]');
 const card = id => $('[data-lrq-id="' + id + '"]', $('#requests'));
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const asked = [], notes = [];
 let reflected = 0, ended = false;
 const real = window.fetch;
 const json = body => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) });
 // Once the run ended a reply waits until the scenario sends it.
 const replies = [];
 const later = body => new Promise(resolve => replies.push(() => resolve({ ok: true, status: 200, json: () => Promise.resolve(body) })));
 const done = (n, kind, extra) => Object.assign({ n, kind, queued: new Date().toISOString(), started: new Date().toISOString(), ended: new Date().toISOString(), outcome: 'done' }, extra);
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  if (url === 'ask' && ended) {
   asked.push(JSON.parse(init.body));
   return later({ answer: 'It failed on review.', path: '/tmp/runs/ship-1/operator/answers/2.md', turn: done(9, 'answer', { ask: 'and now?', result: 'It failed on **review**.' }) });
  }
  if (url === 'ask') { asked.push(JSON.parse(init.body)); return json({ answer: 'It waits on **review**.', path: '/tmp/runs/ship-1/operator/answers/1.md' }); }
  if (url === 'reflect') {
   reflected++;
   const result = '# Reflection\n\nreview failed twice on a missing fixture.';
   return later({ reflection: result, path: '/tmp/runs/ship-1/operator/reflection.md', turn: done(8, 'reflection', { result }) });
  }
  if (url === 'turn?n=7') return json({ transcript: '### thought\n\nThe run waits on review.\n' });
  if (url.startsWith('note?')) { notes.push(new URLSearchParams(url.slice(5)).get('step')); return json({ note: 'code passed in 40s, and wrote the whole change.', issues: ['one flaky test'] }); }
  return real(url, init);
 });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const run = { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1', operator: { state: 'running', ask: true, note: 'The run started.' } };
 await send({ type: 'snapshot', run, steps: [
  { name: 'code', path: 'code', kind: 'agent', status: 'passed', note: 'code passed in 40s.' },
  { name: 'review', path: 'review', kind: 'agent', status: 'failed' }], requests: [], limits: {} });

 // A note from the snapshot shows under its step's row, marked as the operator's.
 const line = () => $(':scope > .rl-op', item('code'));
 check(visible(line()) && $('.rl-optext', line()).textContent === 'code passed in 40s.', 'the note line under code does not show');
 check($('.op-mark', line()).textContent === 'operator', 'the note is not marked as the operator\'s');
 check(!$(':scope > .rl-op', item('review')), 'review shows a note it has none of');

 // A note message reaches its step.
 await send({ type: 'note', name: 'review', note: 'review failed: a fixture is missing.' });
 check($('.rl-optext', $(':scope > .rl-op', item('review'))).textContent === 'review failed: a fixture is missing.', 'the note message did not reach review');

 // Tapping the note opens it whole, with its issues.
 click($('.rl-opnote', line()));
 await until(() => $('.rl-opbody .rl-opall', line()), 'the whole note');
 check(notes.join() === 'code', 'the page read the notes of ' + notes.join());
 check($('.rl-opall', line()).textContent.includes('wrote the whole change') && $('.rl-opissues', line()).textContent === 'one flaky test', 'the whole note shows ' + $('.rl-opbody', line()).textContent);
 check($('.rl-opnote', line()).getAttribute('aria-expanded') === 'true', 'the open note does not say so');

 // The Line view holds no ask box: the Ask Operator button opens the view
 // that does, with the operator's state and its note on the run.
 const panel = $('.opview');
 check(!visible(panel) && !visible($('.lop-box')), 'the ask box shows on the Line view');
 const opmode = $('.modes .opmode');
 check(visible(opmode) && opmode.textContent.includes('Ask Operator'), 'the Ask Operator button does not show');

 // A failure question, then its revision with the operator's response.
 const failure = (operator, choices) => ({ type: 'request', request: { id: 'f1', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.',
  choices, failure: { error: 'exit 1: the tests failed', operator } } });
 await send(failure(undefined, ['retry', 'skip', 'stop', 'feedback', 'ask']));
 check(!$('.lrq-op', card('f1')), 'the response panel shows before the operator investigated');
 $('textarea.lrq-box', card('f1')).value = 'look at the fixture';
 const response = {
  verdict: 'answer', what_happened: 'The tests read a fixture that is not there.', likely_cause: 'testdata/fixture.json was never copied', confidence: 'high',
  recommended: { choice: 'retry', text: 'after the fix', evidence: 'test.log line 12' },
  fix: { number: 1, kind: 'shell', description: 'copy the fixture', commands: ['cp testdata/fixture.json .tmp/'] }, would_help: ['the CI log']
 };
 await send(failure(response, ['retry', 'skip', 'stop', 'feedback', 'ask', 'fix']));
 const op = $('.lrq-op', card('f1'));
 check(visible(op) && $('.op-mark', op).textContent === 'operator', 'the response panel does not show under the question, marked');
 check(op.textContent.includes('The tests read a fixture') && op.textContent.includes('high confidence') && op.textContent.includes('Access it did not have') && op.textContent.includes('none'),
  'the panel shows ' + op.textContent);
 check($('textarea.lrq-box', card('f1')).value === 'look at the fixture', 'the revision lost what was typed');
 const retry = $('.lrq-acts button.is-recommended', card('f1'));
 check(retry && retry.dataset.value === 'retry' && $('.lrq-rec', retry), 'the recommended answer is not marked');
 const fix = /** @type {HTMLTextAreaElement} */ ($('textarea.lrq-fix', card('f1')));
 check(fix && fix.value === 'cp testdata/fixture.json .tmp/', 'the fix field holds ' + (fix && fix.value));

 // An edit to the fix survives another revision, and Fix posts it.
 fix.value = 'cp testdata/fixture.json .tmp/fixture.json';
 await send(failure(Object.assign({}, response, { would_help: ['the CI log', 'the runner'] }), ['retry', 'skip', 'stop', 'feedback', 'ask', 'fix']));
 check($('textarea.lrq-fix', card('f1')).value === 'cp testdata/fixture.json .tmp/fixture.json', 'the revision lost the edit to the fix');
 const n = posted().length;
 click(named(card('f1'), 'Fix'));
 await until(() => posted().length > n, 'the fix posted');
 const got = posted()[n];
 check(got.id === 'f1' && got.action === 'fix' && got.text === 'cp testdata/fixture.json .tmp/fixture.json', 'Fix posted ' + JSON.stringify(got));
 await send({ type: 'closed', id: 'f1' });

 // The Ask Operator view shows the state, the note on the run and the ask box.
 location.hash = opmode.getAttribute('href');
 await until(() => visible(panel), 'the Ask Operator view');
 check(document.body.dataset.rail === 'off' && opmode.getAttribute('aria-current') === 'page', 'the Ask Operator view does not replace the Line');
 check($('.lop-note', panel).textContent === 'The run started.', 'the view does not show the run note');
 check($('.lop-idle', panel).textContent.includes('idle'), 'the idle operator shows as ' + $('.lop-nowbody', panel).textContent);
 check(!visible(named(panel, 'Self-reflect')), 'Self-reflect shows while the run goes');
 const box = /** @type {HTMLTextAreaElement} */ ($('.lop-box', panel));
 check(visible(box), 'the ask box does not show in the view');

 // A question asked shows one status line under the box while its turn
 // waits, never in Queued, then only its answer under Past questions.
 box.value = 'why is the run slow?';
 click($('.lop-ask button[type="submit"]', panel));
 await until(() => asked.length === 1, 'the question posted');
 check(JSON.stringify(asked) === '[{"question":"why is the run slow?"}]', 'the page asked ' + JSON.stringify(asked));
 const queued = { id: 't3', kind: 'answer', ask: 'why is the run slow?', queued: new Date().toISOString() };
 await send({ type: 'op_work', work: { queue: [queued] } });
 check($('.lop-pending .lop-q', panel).textContent === 'why is the run slow?' && $('.lop-pending .lop-status.is-queued', panel), 'the waiting question shows as ' + $('.lop-pending', panel).textContent);
 check(!visible($('.lop-queue', panel)), 'the waiting question shows under Queued as well');
 await send({ type: 'op_turn', turn: Object.assign({}, queued, { id: '', n: 7, started: queued.queued, ended: new Date().toISOString(), outcome: 'done', result: 'It waits on **review**.' }) });
 await send({ type: 'op_work', work: {} });
 check(!$('.lop-pending .lop-status', panel), 'the status line stays once the answer came');
 const past = $('.lop-past details', panel);
 check(visible(past) && $('.lop-what', past).textContent === 'why is the run slow?' && $('.lop-out', past).textContent === 'answered', 'the past question shows as ' + (past && past.textContent));
 past.open = true;
 check($('.lop-a', past).textContent.includes('It waits on review.') && $('.lop-a .op-mark', past), 'the answer shows as ' + $('.lop-donebody', past).textContent);
 const how = /** @type {HTMLDetailsElement} */ ($('.lop-how', past));
 check(how && !how.open, 'the answer has no closed fold of how the operator got there');
 how.open = true;
 await until(() => $('.lop-howbody', how).textContent.includes('The run waits on review.'), 'the transcript');

 // Self-reflect shows once the run ended. The run's events ended with it,
 // so the page shows the reflection waiting until its reply comes, and
 // then the reflection the reply's turn holds.
 await send({ type: 'run', run: Object.assign({}, run, { state: 'done', exit: 1, verdict: 'a step failed' }) });
 ended = true;
 const reflect = named(panel, 'Self-reflect');
 check(visible(reflect), 'Self-reflect does not show once the run ended');
 click(reflect);
 await until(() => reflected === 1 && replies.length === 1, 'the Self-reflect posted');
 await until(() => $('.lop-reflect .lop-status', panel), 'the reflection\'s status line');
 check(!$('.lop-reflect .lop-stop', panel) && !visible($('.lop-reflection', panel)) && reflect.disabled, 'the waiting reflection shows as ' + $('.lop-reflect', panel).textContent);
 replies.shift()();
 await until(() => visible($('.lop-reflection', panel)), 'the reflection');
 check(!$('.lop-reflect .lop-status', panel), 'the reflection keeps its status line');
 check($('.lop-reflection :is(h1, h2, h3, h4)', panel) && $('.lop-reflection', panel).textContent.includes('missing fixture'), 'the reflection shows as ' + $('.lop-reflection', panel).textContent);
 check($('.lop-reflection .lop-how', panel), 'the reflection folds no transcript');
 await until(() => $$('.lop-hist .lop-what', panel).some(e => e.textContent === 'reflection on the run'), 'the reflection in History');

 // A question asked once the run ended shows waiting, then its answer.
 box.value = 'and now?';
 click($('.lop-ask button[type="submit"]', panel));
 await until(() => replies.length === 1, 'the question posted');
 await until(() => $('.lop-pending .lop-status', panel), 'the question\'s status line');
 check($('.lop-pending .lop-q', panel).textContent === 'and now?', 'the waiting question shows as ' + $('.lop-pending', panel).textContent);
 replies.shift()();
 await until(() => !$('.lop-pending .lop-status', panel), 'the status line to go');
 const newest = $('.lop-past details', panel);
 check($('.lop-what', newest).textContent === 'and now?' && $('.lop-out', newest).textContent === 'answered' && $$('.lop-past .lop-done', panel).length === 2, 'Past questions show ' + $('.lop-past', panel).textContent);
 newest.open = true;
 check($('.lop-a', newest).textContent.includes('It failed on review.'), 'the answer shows as ' + newest.textContent);
 pass();
});
