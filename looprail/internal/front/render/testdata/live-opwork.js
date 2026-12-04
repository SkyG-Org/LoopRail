// live-opwork.js feeds the live page of ship.toml a faked run whose
// operator works, and checks what the page shows of it: no Ask Operator
// button for a run without one; a snapshot taken mid-turn that brings the
// trail so far; the failure bar's chip and the failure modal's operator
// column while it investigates, with what it does now, its steps updating
// live, its clock, Watch it work and Stop investigating; a turn that is
// starting or queued, stoppable by its id, or that runs beside a note; the
// Ask Operator view's Now with the trail, a tool line that ends in place,
// and Queued with its own Stop; two turns running at once, each with its
// trail and Stop, and a note on several steps with those steps;
// the column's swap to the response once it came, with How the operator
// got there folded under it; and a stopped investigation, which leaves the
// choices as they are without an operator.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const stops = [];
 const real = window.fetch;
 const json = body => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) });
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  const r = route(url, init);
  if (r.is === 'stop') { stops.push(r.body); return json({ ok: true }); }
  if (r.is === 'transcript' && r.params.get('n') === '5') return json({ transcript: '### tool\n\ncall: log_read\n\n### message\n\nThe build ran out of memory.\n' });
  return real(url, init);
 });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const opmode = $('.modes .opmode');
 const ov = $('.lrq-ov'), sheet = $('.lrq-sheet'), col = $('.lrq-opcol');
 const row = id => $('.lrq-row[data-lrq-open="' + id + '"]');
 const chip = id => $('.lrq-chip', row(id));
 const labels = () => $$('.lrq-foot .lrq-btn').map(b => $(':scope > span:not(.lrq-star)', b).textContent);

 // A run with no operator has no Ask Operator button.
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'running' }], requests: [], limits: {} });
 check(!visible(opmode), 'the Ask Operator button shows for a run with no operator');

 // A page that opens mid-turn gets the trail so far, and the new failure's
 // modal opens with the operator at work beside the evidence.
 const started = new Date(Date.now() - 42000).toISOString();
 const failure = operator => ({ id: 'f1', kind: 'question', step: 'code', path: 'code', ask: 'Step code failed.', choices: ['retry', 'skip', 'stop'],
  failure: { error: 'exit 137', operator } });
 const turn = { id: 't1', kind: 'investigation', step: 'code', queued: started, started, n: 5,
  lines: [{ n: 0, kind: 'thought', text: 'Looking at the log first. Then the memory.' }] };
 const run = { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1', operator: { state: 'running', ask: true, stop: true } };
 await send({ type: 'snapshot', run, steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'failed' }], requests: [failure(undefined)], limits: {}, work: { current: turn } });
 check(visible(opmode) && $('.opdot', opmode).classList.contains('is-on') && $('.opdoing', opmode).textContent === 'investigating code',
  'the Ask Operator button shows ' + opmode.textContent);
 check(!ov.hidden && visible(col) && !$('.lrq-main').classList.contains('is-solo'), 'the modal does not show the operator\'s column');
 check($('.lrq-opstate', col).textContent.startsWith('Investigating') && /^4\ds$/.test($('.lrq-clock', col).textContent), 'the column says ' + $('.lrq-optop', col).textContent);
 check($('.lrq-now', col).textContent === 'Looking at the log first.', 'the column says it does ' + $('.lrq-now', col).textContent);
 check($$('.lrq-st', col).length === 1 && $('.lrq-st.is-thought .lrq-stt', col).textContent === 'Looking at the log first. Then the memory.', 'the steps are ' + $('.lrq-steps', col).textContent);
 check(/answer below whenever you are ready/.test(col.textContent), 'the column does not say the person can answer at once');
 check(innerWidth < 900 || col.getBoundingClientRect().left > $('.lrq-ev').getBoundingClientRect().left, 'the operator is not beside the evidence');

 // A tool call shows as plain words, live, in the column and on the chip.
 const first = $('.lrq-st', col);
 await send({ type: 'op_line', id: 't1', op_line: { n: 1, kind: 'tool', text: 'call: mcp__looprail-operator__log_read' } });
 check($('.lrq-now', col).textContent === 'Reading the log of code' && $$('.lrq-st', col).length === 2 && $('.lrq-st', col) === first, 'the tool call shows as ' + $('.lrq-steps', col).textContent);
 check($('.lrq-st.is-now .lrq-stt', col).textContent === 'Reading the log of code' && $('.lrq-st.is-now .lrq-stm', col).textContent === '…', 'the running call is not marked');
 await send({ type: 'op_line', id: 't1', op_line: { n: 1, kind: 'tool', text: 'done: mcp__looprail-operator__log_read' } });
 check($$('.lrq-st', col).length === 2 && $('.lrq-st.is-now .lrq-stm', col).textContent === '✓', 'the call did not end in place');
 const watch = $('[data-lrq-watch]', col);
 check(watch && watch.getAttribute('href') === opmode.getAttribute('href'), 'the column has no Watch it work');

 // Answer later leaves the failure in the bar with the operator's chip.
 click($('.lrq-x', sheet));
 check(ov.hidden && /^operator · reading the log of code/.test(chip('f1').textContent) && $('.lrq-spin', chip('f1')), 'the chip says ' + (chip('f1') && chip('f1').textContent));

 // Stop investigating posts the turn's id.
 click(row('f1'));
 click(named(col, 'Stop investigating'));
 await until(() => stops.length === 1, 'the stop posted');
 check(stops[0].id === 't1', 'stop posted ' + JSON.stringify(stops[0]));

 // A turn that left the queue but has not started shows as starting, and
 // stops by its id; one queued behind another shows as queued.
 await send({ type: 'op_work', work: { current: { id: 't9', kind: 'investigation', step: 'code', queued: started } } });
 check($('.lrq-opstate', col).textContent === 'Starting to investigate' && chip('f1').textContent === 'operator · starting', 'the starting turn shows as ' + $('.lrq-optop', col).textContent);
 click(named(col, 'Stop investigating'));
 await until(() => stops.length === 2, 'the starting turn\'s stop posted');
 check(stops[1].id === 't9', 'the starting turn\'s stop posted ' + JSON.stringify(stops[1]));
 await send({ type: 'op_work', work: { current: { id: 't8', kind: 'note', step: 'review', queued: started, started }, queue: [{ id: 't9', kind: 'investigation', step: 'code', queued: started }] } });
 check($('.lrq-opstate', col).textContent === 'Queued behind writing a note on review' && chip('f1').textContent === 'operator · queued', 'the queued turn shows as ' + $('.lrq-optop', col).textContent);
 // An investigation that runs beside a note is found among the running
 // turns, and works.
 const beside = { id: 't8', kind: 'note', step: 'review', queued: started, started };
 await send({ type: 'op_work', work: { current: beside, running: [beside, { id: 't9', kind: 'investigation', step: 'code', queued: started, started }] } });
 check($('.lrq-opstate', col).textContent.startsWith('Investigating') && $('.lrq-spin', chip('f1')), 'the investigation beside a note shows as ' + $('.lrq-optop', col).textContent + ', its chip ' + chip('f1').textContent);
 await send({ type: 'op_work', work: { current: turn } });
 click(watch.isConnected ? watch : $('[data-lrq-watch]', col));
 await until(() => ov.hidden, 'Watch it work to close the modal');

 // The Ask Operator view shows Now with the live trail, the tool line
 // ending in place, and Queued with its own Stop.
 location.hash = opmode.getAttribute('href');
 const view = $('.opview');
 await until(() => visible(view), 'the Ask Operator view');
 // On a desktop the page itself does not scroll, so the view does.
 const scrolls = getComputedStyle(view).overflowY === 'auto';
 check(scrolls && (innerWidth < 900 || view.getBoundingClientRect().bottom <= innerHeight + 1), 'the Ask Operator view cannot scroll: ' + getComputedStyle(view).overflowY + ', down to ' + view.getBoundingClientRect().bottom + ' of ' + innerHeight);
 check($('.lop-turn', view).textContent.includes('investigating code'), 'Now shows ' + $('.lop-nowbody', view).textContent);
 const feed = () => $('.lop-feed', view);
 check($('.lv-thought', feed()), 'the trail shows ' + feed().innerHTML);
 await send({ type: 'op_line', id: 't1', op_line: { n: 2, kind: 'tool', text: 'call: mcp__looprail-operator__repo_read' } });
 await send({ type: 'op_line', id: 't1', op_line: { n: 2, kind: 'tool', text: 'done: mcp__looprail-operator__repo_read' } });
 check($$('.lv-tool', feed()).length === 1 && $('.lv-tool.lv-done', feed()), 'the tool line did not end in place: ' + feed().innerHTML);
 // A message shows as Markdown once a line after it says it is whole.
 await send({ type: 'op_line', id: 't1', op_line: { n: 3, kind: 'message', text: MARKDOWN } });
 check(!$('.lv-message .md', feed()) && $('.lv-thought .md', feed()), 'a message still streaming shows as Markdown, or a whole thought does not');
 await send({ type: 'op_line', id: 't1', op_line: { n: 4, kind: 'tool', text: 'call: mcp__looprail-operator__repo_list' } });
 markdownShows($('.lv-message .md', feed()), "the operator's message");
 await send({ type: 'op_work', work: { current: Object.assign({}, turn, { lines: undefined }), queue: [{ id: 't2', kind: 'note', step: 'review', queued: new Date().toISOString() }] } });
 check($$('.lv-l', feed()).length === 4, 'the trail lost its lines when the queue changed');
 const queued = $('.lop-queue', view);
 check(visible(queued) && queued.textContent.includes('writing a note on review'), 'Queued shows ' + queued.textContent);
 click(named(queued, '✕ stop'));
 await until(() => stops.length === 3, 'the queued stop posted');
 check(stops[2].id === 't2', 'the queued stop posted ' + JSON.stringify(stops[2]));

 // Every turn the operator takes at once shows in Now, each with its own
 // trail and Stop, a note on several steps with those steps, and the
 // button counts them; Stop ends only the turn it is on.
 const runs = () => $$('.lop-run', view);
 const had = $$('.lv-l', runs()[0]).length;
 const note = { id: 't3', kind: 'note', step: 'review', steps: ['review', 'docs'], queued: started, started };
 await send({ type: 'op_work', work: { current: Object.assign({}, turn, { lines: undefined }), running: [Object.assign({}, turn, { lines: undefined }), note] } });
 check(runs().length === 2 && runs()[1].textContent.includes('writing a note on review, docs') && $$('.lop-steps li', runs()[1]).map(l => l.textContent).join() === 'review,docs',
  'Now shows ' + $('.lop-nowbody', view).textContent);
 check($$('.lv-l', runs()[0]).length === had, 'the first turn lost its lines when a second started');
 check($('.opdoing', opmode).textContent === 'investigating code and 1 more', 'the button says ' + $('.opdoing', opmode).textContent);
 await send({ type: 'op_line', id: 't3', op_line: { n: 0, kind: 'thought', text: 'Both steps passed.' } });
 check($('.lv-thought', runs()[1]) && $$('.lv-l', runs()[0]).length === had, 'the note\'s line went to ' + $('.lop-nowbody', view).innerHTML);
 click(named(runs()[1], '✕ stop'));
 await until(() => stops.length === 4, 'the second turn\'s stop posted');
 check(stops[3].id === 't3', 'the second turn\'s stop posted ' + JSON.stringify(stops[3]));
 await send({ type: 'op_work', work: { current: Object.assign({}, turn, { lines: undefined }), running: [Object.assign({}, turn, { lines: undefined })] } });
 check(runs().length === 1 && runs()[0].textContent.includes('investigating code') && $$('.lv-l', runs()[0]).length === had, 'once the note ended Now shows ' + $('.lop-nowbody', view).textContent);

 // The response takes the column's place, with how it got there folded.
 location.hash = '#' + opmode.getAttribute('href').slice(1).replace(/~operator$/, '~line');
 await until(() => document.body.dataset.rail === 'on', 'the Line view again');
 click(row('f1'));
 const response = { verdict: 'answer', what_happened: 'The build ran out of memory.', likely_cause: 'a leak', confidence: 'medium', recommended: { choice: 'retry' } };
 await send({ type: 'op_turn', turn: Object.assign({}, turn, { id: '', lines: undefined, ended: new Date(Date.parse(started) + 14000).toISOString(), outcome: 'done', verdict: 'answer', result: 'The build ran out of memory.' }) });
 await send({ type: 'op_work', work: {} });
 await send({ type: 'request', request: failure(response) });
 check(!$('.lrq-steps', col) && $('.lrq-diag', col).textContent === 'The build ran out of memory.', 'the response does not show: ' + col.textContent);
 check($('.lrq-opstate', col).textContent === 'Looked into it in 14s', 'the column says ' + $('.lrq-opstate', col).textContent);
 check(/^★ ?operator recommends Retry code$/.test(chip('f1').textContent), 'the chip says ' + chip('f1').textContent);
 const how = /** @type {HTMLDetailsElement} */ ($('.lop-how', col));
 check(how && !how.open && $('summary', how).textContent === 'How the operator got there', 'the response has no closed fold of how it got there');
 how.open = true;
 await until(() => $('.lop-howbody', how).textContent.includes('The build ran out of memory.'), 'the transcript under the response');
 check(!visible($('.opdot.is-on')), 'the dot pulses with no turn');

 // A stopped investigation leaves the choices as they are, saying so.
 await send({ type: 'request', request: Object.assign(failure({ verdict: 'stopped', what_happened: 'A person stopped the operator before it answered.' }), { id: 'f2', step: 'review', path: 'review' }) });
 check(chip('f2').textContent === 'operator stopped', 'the stopped chip says ' + chip('f2').textContent);
 click($('.lrq-tab[data-value="f2"]', sheet));
 check($('#lrq-title').textContent === 'review failed' && $('.lrq-opstate', col).textContent === 'You stopped it', 'the stopped investigation shows as ' + col.textContent);
 check(!$('.lrq-star', $('.lrq-foot')) && labels().join() === 'Retry review,Skip,Stop the run', 'the stopped investigation changed the choices: ' + labels());
 click($('.lrq-x', sheet));

 // History lists the investigation with how it ended.
 location.hash = opmode.getAttribute('href');
 await until(() => visible(view), 'the Ask Operator view again');
 const hist = $('.lop-hist details', view);
 check(visible(hist) && $('.lop-what', hist).textContent === 'investigation of code' && $('.lop-out', hist).textContent === 'answered', 'History shows ' + (hist && hist.textContent));
 check($('.lop-idle', view), 'the view does not say the operator is idle');
 pass();
});
