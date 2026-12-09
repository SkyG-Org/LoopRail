// live-ask-human.js feeds the live page of ship.toml the typed questions a
// human step with input asks (LRP-0040), and answers each as a person would
// in the request modal, where each opens by itself as an agent's does: the
// head words it for the step; a multi_choice draws its options under a
// heading per group, the groups in the order each first appears and the
// options with none first, with the selected options checked, so a Send
// with nothing changed takes them; the files it shows are the question's;
// a choice starts on its selected option; and an empty text answer sends
// nothing. None offers Let the agent decide or Add files, as a step's
// question takes its value alone.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const last = () => posted()[posted().length - 1];
 // canon is v as JSON with its keys sorted.
 const canon = v => Array.isArray(v) ? '[' + v.map(canon).join() + ']'
  : v && typeof v === 'object' ? '{' + Object.keys(v).sort().map(k => JSON.stringify(k) + ':' + canon(v[k])).join() + '}' : JSON.stringify(v);
 const answered = async (want, what) => {
  const n = posted().length;
  await until(() => posted().length > n || document.body.dataset.failure, what + ' posted');
  check(posted().length === n + 1 && canon(last()) === canon(want),what + ' posted ' + JSON.stringify(posted().slice(n)) + ', not ' + JSON.stringify(want));
 };
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const ov = () => $('.lrc-ov'), sheet = () => $('.lrc-sheet'), body = () => $('.lrc-main'), foot = () => $('.lrc-foot');
 const shown = () => !ov().hidden && visible(sheet());
 const msg = () => $('.lrq-msg', foot()).textContent;
 const acts = () => $$('.lrq-acts button', foot()).map(b => b.textContent).join();
 const row = id => $('.lrq-qrow[data-lrq-req="' + id + '"]', $('#requests'));
 const alone = what => check(acts() === 'Send the answer' && !$('input[type="file"]', sheet()) && !sheet().textContent.includes('Add files') && !sheet().textContent.includes('agent'),
  what + ' offers ' + acts() + ', or files, or names the agent: ' + sheet().textContent);
 const ask = (id, extra) => ({ type: 'request', request: Object.assign({ id, kind: 'question', step: 'approve', path: 'approve', ask: 'The legacy ask of ' + id }, extra) });
 const closed = async id => {
  await send({ type: 'closed', id });
  check(!row(id) && ov().hidden, 'the closed question ' + id + ' left its row or its modal');
 };

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [
  { name: 'review', path: 'review', kind: 'agent-gate', status: 'passed' },
  { name: 'approve', path: 'approve', kind: 'human', status: 'running', started: '2026-11-12T01:00:00Z' }], requests: [], limits: {} });

 // multi_choice: the groups' headings in order, the ungrouped option first,
 // the selected options checked, and Send with nothing changed takes them.
 await send(ask('h1', { question_kind: 'multi_choice', prompt: 'Which tickets **ship**?', default: ['b', 'd'],
  options: [{ id: 'a', group: 'Now' }, { id: 'b', label: 'Bee', group: 'Later', selected: true }, { id: 'c', description: 'No group.' }, { id: 'd', group: 'Now', selected: true }],
  attachments: [{ name: 'tickets.md', label: 'The tickets', type: 'text/markdown' }] }));
 await until(shown, 'the request modal');
 check($('#lrc-title').textContent === 'approve asks' && $('.lrc-sub', sheet()).textContent === 'The step asks, and the run waits for your answer.', 'the head says ' + $('.lrc-titlerow', sheet()).textContent);
 check($('.lra-prompt strong', body()).textContent === 'ship' && !sheet().textContent.includes('The legacy ask'), 'the prompt is not its Markdown');
 check($$('.lra-glabel', body()).map(l => l.textContent).join() === 'Now,Later', 'the group headings are ' + $$('.lra-glabel', body()).map(l => l.textContent));
 const boxes = () => $$('input[type="checkbox"]', body());
 check(boxes().map(b => b.value + (b.checked ? '+' : '')).join() === 'c,a,d+,b+', 'the checkboxes are ' + boxes().map(b => b.value + b.checked));
 check($$('.lra-group', body()).map(g => $$('input', g).map(b => b.value).join(' ')).join('|') === 'a d|b', 'the groups hold ' + $$('.lra-group', body()).map(g => g.textContent).join('|'));
 check(document.activeElement === boxes()[0], 'focus is not on the first option');
 const files = $('.lra-files', body());
 check(files && files.getAttribute('aria-label') === 'Files the question shows' && $('.lra-flink', files).getAttribute('href') === 'content?of=attachment&id=h1&index=0', 'the files show as ' + (files && files.outerHTML));
 alone('a multi_choice');
 click(named(foot(), 'Send the answer'));
 await answered({ id: 'h1', values: ['d', 'b'] }, 'the selected options');
 await closed('h1');

 // choice: the selected option starts checked with no default.
 await send(ask('h2', { question_kind: 'choice', prompt: 'Which branch?', options: [{ id: 'main' }, { id: 'next', selected: true }], choices: ['main', 'next'] }));
 await until(shown, 'the choice');
 const radios = $$('input[type="radio"]', body());
 check(radios.length === 2 && !radios[0].checked && radios[1].checked && !$('.lra-glabel', body()), 'the radio buttons are ' + radios.map(r => r.value + r.checked));
 alone('a choice');
 click(named(foot(), 'Send the answer'));
 await answered({ id: 'h2', values: 'next' }, 'the selected choice');
 await closed('h2');

 // text: an empty answer sends nothing, and says so without the agent.
 await send(ask('h3', { question_kind: 'text', prompt: 'Why?' }));
 await until(shown, 'the text question');
 alone('a text question');
 const n = posted().length;
 click(named(foot(), 'Send the answer'));
 check(posted().length === n && msg() === 'Write an answer first.', 'an empty answer posted, or says ' + msg());
 $('textarea', body()).value = 'It is ready.';
 click(named(foot(), 'Send the answer'));
 await answered({ id: 'h3', values: 'It is ready.' }, 'the text');
 await closed('h3');
 check($('#requests').hidden, 'the questions left something open');
 pass();
});
