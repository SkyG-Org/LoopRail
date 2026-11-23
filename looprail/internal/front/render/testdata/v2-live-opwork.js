// v2-live-opwork.js feeds the live V2 page of ship.toml a faked run whose
// operator works, and checks what the page shows of it: no Ask Operator
// button for a run without one; a snapshot taken mid-turn that brings the
// trail so far; the one-line status on a failure's card and modal while
// the operator investigates it, with what it does in plain words, watch,
// stop and its last lines; the Ask Operator view's Now with the trail, a
// tool line that ends in place, and Queued with its own Stop; the swap of
// the status line for the response, with How the operator got there
// under it; and a stopped investigation, which leaves the choices as they
// are without an operator.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const card = id => $('[data-lrq-id="' + id + '"]', $('#requests'));
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const stops = [];
 const real = window.fetch;
 const json = body => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) });
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  if (url === 'stop') { stops.push(JSON.parse(init.body)); return json({ ok: true }); }
  if (url === 'turn?n=5') return json({ transcript: '### tool\n\ncall: log_read\n\n### message\n\nThe build ran out of memory.\n' });
  return real(url, init);
 });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const opmode = $('.modes .opmode');

 // A run with no operator has no Ask Operator button.
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'running' }], requests: [], limits: {} });
 check(!visible(opmode), 'the Ask Operator button shows for a run with no operator');

 // A page that opens mid-turn gets the trail so far.
 const started = new Date(Date.now() - 42000).toISOString();
 const failure = operator => ({ id: 'f1', kind: 'question', step: 'code', path: 'code', ask: 'Step code failed.', choices: ['retry', 'skip', 'stop'],
  failure: { error: 'exit 137', operator } });
 const turn = { id: 't1', kind: 'investigation', step: 'code', queued: started, started, n: 5,
  lines: [{ n: 0, kind: 'thought', text: 'Looking at the log first. Then the memory.' }] };
 const run = { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1', operator: { state: 'running', ask: true, stop: true } };
 await send({ type: 'snapshot', run, steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'failed' }], requests: [failure(undefined)], limits: {}, work: { current: turn } });
 check(visible(opmode) && $('.opdot', opmode).classList.contains('is-on') && $('.opdoing', opmode).textContent === 'investigating code',
  'the Ask Operator button shows ' + opmode.textContent);

 // The failure's card shows one status line above its choices.
 const status = () => $('.lop-status', card('f1'));
 await until(() => status(), 'the status line on the card');
 check(status().nextElementSibling === $('.lrq-acts', card('f1')), 'the status line is not above the choices');
 check($('.op-mark', status()).textContent === 'operator' && $('.lop-now', status()).textContent === 'looking at the log first', 'the status line says ' + status().textContent);
 check(/^4\ds$/.test($('.lop-clock', status()).textContent), 'the status line\'s time is ' + $('.lop-clock', status()).textContent);
 check($('.lop-watch', status()).getAttribute('href') === opmode.getAttribute('href') && named(status(), '✕ stop'), 'the status line has no watch and stop');
 check($('.lop-pop', status()).textContent.includes('Looking at the log first'), 'the popover holds ' + $('.lop-pop', status()).textContent);
 const height = status().getBoundingClientRect().height;

 // A tool call shows as plain words, in the same line.
 await send({ type: 'op_line', id: 't1', op_line: { n: 1, kind: 'tool', text: 'call: mcp__looprail-operator__log_read' } });
 check($('.lop-now', status()).textContent === 'reading the log of code', 'the tool call shows as ' + status().textContent);
 check(status().getBoundingClientRect().height === height, 'the status line changed height');
 check($$('.lop-pop .lv-l', status()).length === 2, 'the popover holds ' + $('.lop-pop', status()).textContent);

 // The modal shows the status line too.
 click(named(card('f1'), 'Answer the failure'));
 await until(() => $('.lrq-sheet .lop-status'), 'the status line in the modal');
 check($('.lrq-sheet .lop-now').textContent === 'reading the log of code', 'the modal\'s status line says ' + $('.lrq-sheet .lop-status').textContent);
 click($('.lrq-sheet [data-lrq="dismiss"]'));
 await until(() => !visible($('.lrq-sheet')), 'the modal closed');

 // Stop on the card posts the turn's id.
 click(named(status(), '✕ stop'));
 await until(() => stops.length === 1, 'the stop posted');
 check(stops[0].id === 't1', 'stop posted ' + JSON.stringify(stops[0]));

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
 check($('.lv-thought', feed()) && $('.lv-tool.lv-call', feed()), 'the trail shows ' + feed().innerHTML);
 await send({ type: 'op_line', id: 't1', op_line: { n: 2, kind: 'tool', text: 'done: mcp__looprail-operator__log_read' } });
 check($$('.lv-tool', feed()).length === 1 && $('.lv-tool.lv-done', feed()), 'the tool line did not end in place: ' + feed().innerHTML);
 await send({ type: 'op_work', work: { current: Object.assign({}, turn, { lines: undefined }), queue: [{ id: 't2', kind: 'note', step: 'review', queued: new Date().toISOString() }] } });
 check($$('.lv-l', feed()).length === 2, 'the trail lost its lines when the queue changed');
 const queued = $('.lop-queue', view);
 check(visible(queued) && queued.textContent.includes('writing a note on review'), 'Queued shows ' + queued.textContent);
 click(named(queued, '✕ stop'));
 await until(() => stops.length === 2, 'the queued stop posted');
 check(stops[1].id === 't2', 'the queued stop posted ' + JSON.stringify(stops[1]));

 // The response swaps for the status line, with how it got there folded.
 location.hash = '#' + opmode.getAttribute('href').slice(1).replace(/~operator$/, '~line');
 await until(() => document.body.dataset.rail === 'on', 'the Line view again');
 const response = { verdict: 'answer', what_happened: 'The build ran out of memory.', likely_cause: 'a leak', confidence: 'medium', recommended: { choice: 'retry' } };
 await send({ type: 'op_turn', turn: Object.assign({}, turn, { id: '', lines: undefined, ended: new Date().toISOString(), outcome: 'done', verdict: 'answer', result: 'The build ran out of memory.' }) });
 await send({ type: 'op_work', work: {} });
 await send({ type: 'request', request: failure(response) });
 check(!status(), 'the status line stays once the response came');
 const op = $('.lrq-op', card('f1'));
 check(visible(op) && op.textContent.includes('ran out of memory'), 'the response does not show');
 const how = /** @type {HTMLDetailsElement} */ ($('.lop-how', op));
 check(how && !how.open && $('summary', how).textContent === 'How the operator got there', 'the response has no closed fold of how it got there');
 how.open = true;
 await until(() => $('.lop-howbody', how).textContent.includes('The build ran out of memory.'), 'the transcript under the response');
 check(!visible($('.opdot.is-on')), 'the dot pulses with no turn');

 // A stopped investigation leaves the choices as they are, saying so.
 await send({ type: 'request', request: Object.assign(failure({ verdict: 'stopped', what_happened: 'A person stopped the operator before it answered.' }), { id: 'f2', step: 'review', path: 'review' }) });
 check($('.lrq-opstopped', card('f2')).textContent.includes('stopped by you') && !$('.lrq-op', card('f2')), 'the stopped investigation shows as ' + card('f2').textContent);
 check(!$('.is-recommended', card('f2')) && ['Retry Step', 'Skip', 'Stop'].every(w => named(card('f2'), w)), 'the stopped investigation changed the choices');

 // History lists the investigation with how it ended.
 location.hash = opmode.getAttribute('href');
 await until(() => visible(view), 'the Ask Operator view again');
 const hist = $('.lop-hist details', view);
 check(visible(hist) && $('.lop-what', hist).textContent === 'investigation of code' && $('.lop-out', hist).textContent === 'answered', 'History shows ' + (hist && hist.textContent));
 check($('.lop-idle', view), 'the view does not say the operator is idle');
 pass();
});
