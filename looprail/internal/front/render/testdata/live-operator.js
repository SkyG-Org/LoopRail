// live-operator.js feeds the live page of ship.toml a faked run with
// an operator and checks what the page shows of it: a note line under a
// step's row, from the snapshot and from a note message, that opens the
// whole note; the operator's response in the failure modal, revised under
// the same id without losing what was typed, with its recommended choice
// first, empty sections left out, what it checked folded, and a fix field
// whose edit survives a revision, can be undone, and Run fix posts; a
// response that found no answer; the Ask Operator button and view, which
// alone hold the ask box, and an answer as its turn's record brings it;
// and, once the run ended and its events with it, the Self-reflect and a
// question, each shown as waiting with a Stop that ends it, and then from
// the turn the reply names; and, once the events drop, both greyed out
// with a note that names looprail runs reflect and looprail runs ask.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const item = path => $('.railhost .rl-item[data-path="' + path + '"]');
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 const said = () => $('.lop-ask .lrq-msg');
 const asked = [], notes = [];
 let reflected = 0, ended = false;
 const real = window.fetch;
 const json = body => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) });
 // Once the run ended a reply waits until the scenario sends it, or until
 // the page aborts its post.
 const replies = [];
 const later = (body, /** @type {{ signal?: AbortSignal }} */ init) => new Promise((resolve, reject) => {
  replies.push(() => resolve({ ok: true, status: 200, json: () => Promise.resolve(body) }));
  if (init && init.signal) init.signal.addEventListener('abort', () => reject(new DOMException('The post was aborted.', 'AbortError')));
 });
 const done = (n, kind, extra) => Object.assign({ n, kind, queued: new Date().toISOString(), started: new Date().toISOString(), ended: new Date().toISOString(), outcome: 'done' }, extra);
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string, signal?: AbortSignal }} */ init) => {
  const r = route(url, init);
  if (r.is === 'ask' && ended) {
   asked.push(r.body);
   return later({ answer: 'It failed on review.', path: '/tmp/runs/ship-1/operator/answers/2.md', turn: done(9, 'answer', { ask: 'and now?', result: 'It failed on **review**.' }) }, init);
  }
  if (r.is === 'ask') { asked.push(r.body); return json({ answer: 'It waits on **review**.', path: '/tmp/runs/ship-1/operator/answers/1.md' }); }
  if (r.is === 'reflect') {
   reflected++;
   const result = '# Reflection\n\nreview failed twice on a missing fixture.';
   return later({ reflection: result, path: '/tmp/runs/ship-1/operator/reflection.md', turn: done(8, 'reflection', { result }) }, init);
  }
  if (r.is === 'transcript' && r.params.get('n') === '7') return json({ transcript: '### thought\n\nThe run waits on review.\n\n' + MARKDOWN });
  if (r.is === 'note') { notes.push(r.params.get('step')); return json({ note: 'code passed in 40s, and wrote the whole change.\n\n' + MARKDOWN, issues: ['one flaky test'] }); }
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
 markdownShows($('.rl-opall', line()), 'the whole note');
 check($('.rl-opnote', line()).getAttribute('aria-expanded') === 'true', 'the open note does not say so');

 // The Line view holds no ask box: the Ask Operator button opens the view
 // that does, with the operator's state and its note on the run.
 const panel = $('.opview');
 check(!visible(panel) && !visible($('.lop-box')), 'the ask box shows on the Line view');
 const opmode = $('.modes .opmode');
 check(visible(opmode) && opmode.textContent.includes('Ask Operator'), 'the Ask Operator button does not show');

 // A failure question opens the modal, with no operator's column before
 // it investigated; its revision brings the operator's response.
 const ov = $('.lrq-ov'), sheet = $('.lrq-sheet'), col = $('.lrq-opcol');
 const btns = () => $$('.lrq-foot .lrq-btn');
 const labels = () => btns().map(b => $(':scope > span:not(.lrq-star)', b).textContent);
 const choice = words => btns().find(b => $(':scope > span:not(.lrq-star)', b).textContent === words);
 const type = (input, text) => { input.value = text; input.dispatchEvent(new Event('input', { bubbles: true })); };
 const failure = (operator, choices, id) => ({ type: 'request', request: { id: id || 'f1', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.',
  choices, failure: { error: 'exit 1: the tests failed', operator } } });
 const all = ['retry', 'skip', 'stop', 'feedback', 'ask'];
 await send(failure(undefined, all));
 check(!ov.hidden && !visible(col) && $('.lrq-main').classList.contains('is-solo'), 'the operator\'s column shows before the operator investigated');
 click(choice('Feedback…'));
 type($('#lrq-text'), 'look at the fixture');
 const response = {
  verdict: 'answer', what_happened: 'The tests read a fixture that is not there.', likely_cause: 'testdata/fixture.json was never copied\n\n' + MARKDOWN, confidence: 'high',
  recommended: { choice: 'retry', text: 'after the fix\n\n' + MARKDOWN, evidence: 'test.log line 12' }, access_missing: [], looked_at: [],
  fix: { number: 1, kind: 'shell', description: 'copy the fixture', commands: ['cp testdata/fixture.json .tmp/'], verify: ['test -f .tmp/fixture.json'], reverts: 'rm .tmp/fixture.json', checked: ['the fixture is in testdata'] }, would_help: ['the CI log']
 };
 await send(failure(response, all.concat('fix')));
 check(visible(col) && $('.op-mark', col).textContent === 'operator' && $('.lrq-diag', col).textContent === 'The tests read a fixture that is not there.', 'the response does not show: ' + col.textContent);
 check($('.lrq-conf', col).textContent === 'high confidence' && col.textContent.includes('testdata/fixture.json was never copied'), 'the likely cause shows as ' + col.textContent);
 markdownShows($('.lrq-optext', col), 'the likely cause');
 markdownShows($('.lrq-recbox .lrq-optext', col), 'what the operator recommends');
 check($('.lrq-diag.md', col) && $('.lrq-evid.md', col), 'what happened and the evidence are not in the Markdown box');
 check(!col.textContent.includes('Access it did not have') && !col.textContent.includes('Looked at') && !/\bnone\b/.test(col.textContent), 'empty sections show: ' + col.textContent);
 const more = /** @type {HTMLDetailsElement} */ ($('.lrq-more', col));
 check(more && !more.open && $('summary', more).textContent === 'What it checked1 what else would help', 'what it checked is not folded: ' + (more && more.outerHTML));
 check($('.lrq-rech', col).textContent === '★ Recommends Retry review' && $('.lrq-recbox', col).textContent.includes('after the fix') && $('.lrq-evid', col).textContent === 'Evidence: test.log line 12',
  'the recommendation shows as ' + $('.lrq-recbox', col).textContent);
 check(labels().join() === 'Retry review,Skip,Feedback…,Ask the agent…,Run fix-1,Stop the run' && btns()[0].classList.contains('primary') && $('.lrq-star', btns()[0]), 'the choices are ' + labels());
 check($('#lrq-text').value === 'look at the fixture', 'the revision lost what was typed');
 check(/^★ ?operator recommends Retry review$/.test($('.lrq-row .lrq-chip').textContent), 'the chip says ' + $('.lrq-row .lrq-chip').textContent);
 const fix = () => /** @type {HTMLTextAreaElement} */ ($('#lrq-fix', col)), undo = () => $('[data-lrq-undo]', col);
 check(fix() && fix().value === 'cp testdata/fixture.json .tmp/' && !visible(undo()), 'the fix field holds ' + (fix() && fix().value));
 check($('.lrq-fixbox', col).textContent.includes('Then it verifies, in the same step:test -f .tmp/fixture.json') && $('.lrq-fixbox', col).textContent.includes('To revert it:rm .tmp/fixture.json') &&
  $('.lrq-fixbox', col).textContent.includes('What it checked before proposing it:the fixture is in testdata'), 'the fix box shows ' + $('.lrq-fixbox', col).textContent);

 // An edit to the fix survives another revision and can be undone, and
 // Run fix posts it.
 type(fix(), 'cp testdata/fixture.json .tmp/fixture.json');
 check(visible(undo()), 'Undo my edit does not show once the fix was edited');
 more.open = true;
 await send(failure(Object.assign({}, response, { would_help: ['the CI log', 'the runner'] }), all.concat('fix')));
 check(fix().value === 'cp testdata/fixture.json .tmp/fixture.json' && visible(undo()), 'the revision lost the edit to the fix');
 check($('.lrq-more', col).open, 'the revision folded what it checked');
 click(undo());
 check(fix().value === 'cp testdata/fixture.json .tmp/' && !visible(undo()), 'Undo my edit left ' + fix().value);
 type(fix(), 'cp testdata/fixture.json .tmp/fixture.json');
 const n = posted().length;
 click(choice('Run fix-1'));
 await until(() => posted().length > n, 'the fix posted');
 const got = posted()[n];
 check(got.id === 'f1' && got.action === 'fix' && got.text === 'cp testdata/fixture.json .tmp/fixture.json', 'Run fix posted ' + JSON.stringify(got));
 await send({ type: 'closed', id: 'f1' });

 // F runs the fix as proposed, with no text.
 await send(failure(response, all.concat('fix'), 'f2'));
 key(document.activeElement, 'f');
 await until(() => posted().length > n + 1, 'the unedited fix posted');
 check(JSON.stringify(posted()[n + 1]) === '{"action":"fix","id":"f2"}', 'F posted ' + JSON.stringify(posted()[n + 1]));
 await send({ type: 'closed', id: 'f2' });

 // A response that found no answer says what would help first, open.
 await send(failure({ verdict: 'give_up', what_happened: 'The investigation found no answer.', would_help: ['the CI log'], looked_at: ['test.log'] }, all, 'f3'));
 check($('.lrq-opstate', col).textContent === 'Found no answer' && $('.lrq-help', col).textContent === 'What would helpthe CI log' && !$('.lrq-more', col) && col.textContent.includes('test.log'),
  'the response that found no answer shows as ' + col.textContent);
 check($('.lrq-row .lrq-chip').textContent === 'operator found no answer' && !$('.lrq-star', $('.lrq-foot')), 'the chip says ' + $('.lrq-row .lrq-chip').textContent);
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'f3' });
 check(ov.hidden && $('#requests').hidden, 'the failures stay');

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
 markdownShows($('.lop-howbody > .md', how), 'the transcript');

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
 check($('.lop-reflect .lop-stop', panel) && !visible($('.lop-reflection', panel)) && reflect.disabled, 'the waiting reflection shows as ' + $('.lop-reflect', panel).textContent);
 // Its Stop aborts the post, which ends the turn, and it shows as stopped.
 click($('.lop-reflect .lop-stop', panel));
 await until(() => !$('.lop-reflect .lop-status', panel), 'the stopped reflection\'s status line to go');
 check(!reflect.disabled && !$('.lop-reflect .lrq-msg', panel).textContent, 'the stopped reflection left ' + $('.lop-reflect', panel).textContent);
 await until(() => $$('.lop-hist details', panel).some(d => $('.lop-what', d).textContent === 'reflection on the run' && $('.lop-out', d).textContent === 'stopped'), 'the stopped reflection in History');
 replies.shift();
 click(reflect);
 await until(() => reflected === 2 && replies.length === 1, 'the Self-reflect posted again');
 await until(() => $('.lop-reflect .lop-status', panel), 'the reflection\'s status line again');
 replies.shift()();
 await until(() => visible($('.lop-reflection', panel)), 'the reflection');
 check(!$('.lop-reflect .lop-status', panel), 'the reflection keeps its status line');
 check($('.lop-reflection :is(h1, h2, h3, h4)', panel) && $('.lop-reflection', panel).textContent.includes('missing fixture'), 'the reflection shows as ' + $('.lop-reflection', panel).textContent);
 check($('.lop-reflection .lop-how', panel), 'the reflection folds no transcript');
 await until(() => $$('.lop-hist details', panel).some(d => $('.lop-what', d).textContent === 'reflection on the run' && $('.lop-out', d).textContent === 'done'), 'the reflection in History');

 // A question asked once the run ended shows waiting with its Stop, which
 // ends it; asked again, its answer.
 box.value = 'and now?';
 click($('.lop-ask button[type="submit"]', panel));
 await until(() => replies.length === 1, 'the question posted');
 await until(() => $('.lop-pending .lop-status', panel), 'the question\'s status line');
 check($('.lop-pending .lop-q', panel).textContent === 'and now?', 'the waiting question shows as ' + $('.lop-pending', panel).textContent);
 click($('.lop-pending .lop-stop', panel));
 await until(() => !$('.lop-pending .lop-status', panel), 'the stopped question\'s status line to go');
 check($('.lop-out', $('.lop-past details', panel)).textContent === 'stopped' && box.value === 'and now?' && !said().textContent, 'the stopped question shows as ' + $('.lop-past', panel).textContent);
 replies.shift();
 click($('.lop-ask button[type="submit"]', panel));
 await until(() => replies.length === 1, 'the question posted again');
 await until(() => $('.lop-pending .lop-status', panel), 'the question\'s status line again');
 replies.shift()();
 await until(() => !$('.lop-pending .lop-status', panel), 'the status line to go');
 const newest = $('.lop-past details', panel);
 check($('.lop-what', newest).textContent === 'and now?' && $('.lop-out', newest).textContent === 'answered' && $$('.lop-past .lop-done', panel).length === 3, 'Past questions show ' + $('.lop-past', panel).textContent);
 newest.open = true;
 check($('.lop-a', newest).textContent.includes('It failed on review.'), 'the answer shows as ' + newest.textContent);

 // Once looprail stopped serving the page, its events drop: Self-reflect
 // and the ask box are greyed out, with a tooltip and a note that name
 // looprail runs reflect and looprail runs ask, and nothing posts.
 const gone = () => $('.lop-gone', panel);
 check(!visible(gone()) && !reflect.disabled && !box.disabled, 'the page is greyed out while looprail serves it');
 window.feed.onerror();
 await until(() => reflect.disabled, 'Self-reflect greyed out');
 const ask = $('.lop-ask button[type="submit"]', panel);
 check(visible(reflect) && reflect.title.includes('looprail runs reflect /tmp/runs/ship-1'), 'Self-reflect\'s tooltip is ' + reflect.title);
 check(visible(box) && box.disabled && ask.disabled && ask.title.includes('looprail runs ask'), 'the ask box once looprail stopped: ' + box.disabled + ' ' + ask.disabled + ' ' + ask.title);
 check(visible(gone()) && gone().textContent === 'looprail stopped serving this page. Run looprail runs reflect /tmp/runs/ship-1 (or looprail runs ask) instead.', 'the note says ' + (gone() && gone().textContent));
 box.value = 'still there?';
 click(reflect);
 click(ask);
 await new Promise(resolve => requestAnimationFrame(resolve));
 check(reflected === 2 && asked.length === 3, 'a greyed-out button posted: ' + reflected + ' reflections, ' + asked.length + ' questions');
 check(!panel.textContent.includes('TypeError'), 'the view shows ' + panel.textContent);
 pass();
});
