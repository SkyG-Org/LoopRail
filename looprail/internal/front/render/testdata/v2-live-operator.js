// v2-live-operator.js feeds the live V2 page of ship.toml a faked run with
// an operator and checks what the page shows of it: a note line under a
// step's row, from the snapshot and from a note message, that opens the
// whole note; the operator's response under a failure question, revised
// under the same id without losing what was typed, with the recommended
// answer marked and a fix field whose edited text Fix posts; the ask box
// and its answer; and the Self-reflect, offered only once the run ended.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const item = path => $('.railhost .rl-item[data-path="' + path + '"]');
 const card = id => $('[data-lrq-id="' + id + '"]', $('#requests'));
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const asked = [], notes = [];
 let reflected = 0;
 const real = window.fetch;
 const json = body => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) });
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  if (url === 'ask') { asked.push(JSON.parse(init.body)); return json({ answer: 'It waits on **review**.', path: '/tmp/runs/ship-1/operator/answers/1.md' }); }
  if (url === 'reflect') { reflected++; return json({ reflection: '# Reflection\n\nreview failed twice on a missing fixture.', path: '/tmp/runs/ship-1/operator/reflection.md' }); }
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

 // The panel shows the operator's state and its note on the run.
 const panel = $('.lop');
 check(visible(panel) && $('.lop-note', panel).textContent === 'The run started.', 'the operator panel does not show its run note');
 check(!visible(named(panel, 'Self-reflect')), 'Self-reflect shows while the run goes');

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

 // The ask box puts a question to the operator and shows its answer.
 const box = /** @type {HTMLTextAreaElement} */ ($('.lop-box', panel));
 check(visible(box), 'the ask box does not show');
 box.value = 'why is the run slow?';
 click($('.lop-ask button[type="submit"]', panel));
 await until(() => $('.lop-a', panel), 'the operator\'s answer');
 check(JSON.stringify(asked) === '[{"question":"why is the run slow?"}]', 'the page asked ' + JSON.stringify(asked));
 check($('.lop-q', panel).textContent === 'why is the run slow?' && $('.lop-a', panel).textContent.includes('It waits on review.'), 'the answer shows as ' + $('.lop-answers', panel).textContent);
 check($('.lop-a .op-mark', panel), 'the answer is not marked as the operator\'s');

 // Self-reflect shows once the run ended, and shows the reflection.
 await send({ type: 'run', run: Object.assign({}, run, { state: 'done', exit: 1, verdict: 'a step failed' }) });
 const reflect = named(panel, 'Self-reflect');
 check(visible(reflect), 'Self-reflect does not show once the run ended');
 click(reflect);
 await until(() => visible($('.lop-reflection', panel)), 'the reflection');
 check(reflected === 1 && $('.lop-reflection :is(h1, h2, h3, h4)', panel) && $('.lop-reflection', panel).textContent.includes('missing fixture'), 'the reflection shows as ' + $('.lop-reflection', panel).textContent);
 pass();
});
