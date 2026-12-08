// live-opupdate.js feeds the live page of ship.toml a faked run whose
// operator posts status updates, and checks what the Ask Operator view
// shows of them: no block before the first; the latest update, marked as
// the operator's, with its headline, its detail as Markdown, each worry as
// text and its estimate, unknown with no eta; then, after a second, the
// time left as of now with its confidence, source, basis and check, and the first folded
// under Earlier updates, a fold that stays open as a third comes, newest
// first; and a status turn named in words in Now, on the Ask Operator
// button and in History.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const operator = { state: 'running', ask: true };
 const run = op => ({ state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1', operator: Object.assign({}, operator, op) });
 await send({ type: 'snapshot', run: run({}), steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'running' }], requests: [], limits: {} });

 const opmode = $('.modes .opmode'), panel = $('.opview');
 location.hash = opmode.getAttribute('href');
 await until(() => visible(panel), 'the Ask Operator view');

 // A run with no update shows no block for one.
 const block = $('.lop-update', panel);
 check(block && block.dataset.el === 'operator-update' && !visible(block) && !block.children.length, 'the view shows an update block before the first update');

 // The first update, with no estimate, shows as the operator's, its
 // detail as Markdown and its worries as text.
 const first = { headline: 'Coding the parser.', detail: 'The coder is on its **second** try.\n\n' + MARKDOWN, worries: ['<b>a flaky test</b>', 'the disk fills'], confidence: 'medium' };
 await send({ type: 'run', run: run({ status: first }) });
 const now = () => $('.lop-upnow', block);
 check(visible(block) && $('.op-mark', now()).textContent === 'operator', 'the update is not marked as the operator\'s: ' + block.textContent);
 check($('.lop-headline', now()).textContent === 'Coding the parser.', 'the headline shows as ' + $('.lop-uphead', now()).textContent);
 markdownShows($('.lop-detail', now()), 'the update\'s detail');
 check($$('.lop-worries li', now()).map(li => li.textContent).join('|') === '<b>a flaky test</b>|the disk fills' && !$('.lop-worries b', now()), 'the worries show as ' + $('.lop-worries', now()).innerHTML);
 check($('.lop-etaw', now()).textContent === 'unknown' && $('.lop-conf', now()).textContent === 'medium confidence', 'the estimate shows as ' + $('.lop-eta', now()).textContent);
 check(!$('.lop-earlier', block), 'the first update shows earlier ones');

 // A second update says the time left as of now, and folds the first
 // under it.
 const at = Date.now();
 const eta = { from: new Date(at + 12 * 60e3 - 5000).toISOString(), to: new Date(at + 20 * 60e3 - 5000).toISOString(), basis: 'two steps left, each about 5 min', source: 'operator', check: 'looprail counts 40 to 70 min' };
 const second = { headline: 'Testing the parser.', worries: [], eta, confidence: 'high' };
 await send({ type: 'run', run: run({ status: second, statuses: [first] }) });
 check($('.lop-headline', now()).textContent === 'Testing the parser.' && !$('.lop-detail', now()) && !$('.lop-worries', now()), 'the second update shows as ' + now().textContent);
 check($('.lop-etaw', now()).textContent === 'about 12 to 20 min more' && $('.lop-conf', now()).textContent === 'high confidence' &&
  $('.lop-basis', now()).textContent === 'two steps left, each about 5 min' && $('.lop-by', now()).textContent === "operator's own" &&
  $('.lop-check', now()).textContent === 'Check: looprail counts 40 to 70 min', 'the estimate shows as ' + $('.lop-eta', now()).textContent);
 const fold = () => /** @type {HTMLDetailsElement} */ ($('.lop-earlier', block));
 check(fold() && !fold().open && $('summary', fold()).textContent === 'Earlier updates 1', 'the earlier update is not folded: ' + (fold() && fold().outerHTML));
 fold().open = true;
 const olds = () => $$('.lop-upold', fold());
 check(visible(olds()[0]) && $('.lop-headline', olds()[0]).textContent === 'Coding the parser.' && $('.lop-etaw', olds()[0]).textContent === 'unknown' &&
  !$('.op-mark', olds()[0]), 'the earlier update shows as ' + fold().textContent);

 // A third keeps the fold open, newest first.
 await send({ type: 'run', run: run({ status: { headline: 'Reviewing.' }, statuses: [first, second] }) });
 check(fold().open && olds().map(e => $('.lop-headline', e).textContent).join('|') === 'Testing the parser.|Coding the parser.', 'the earlier updates show as ' + fold().textContent);
 check(/^ends \d\d:\d\d to \d\d:\d\d$/.test($('.lop-etaw', olds()[0]).textContent), 'an earlier estimate shows as ' + $('.lop-etaw', olds()[0]).textContent);
 check($('.lop-etaw', now()).textContent === 'unknown' && !$('.lop-conf', now()), 'the latest update with no estimate shows as ' + $('.lop-eta', now()).textContent);

 // A status turn is named in words where the operator's turns are.
 const started = new Date().toISOString();
 const turn = { id: 's1', kind: 'status', queued: started, started, lines: [] };
 await send({ type: 'op_work', work: { running: [turn] } });
 check($('.lop-turn strong', panel).textContent === 'writing a status update' && $('.opdoing', opmode).textContent === 'writing a status update',
  'the running status turn shows as ' + $('.lop-nowbody', panel).textContent);
 await send({ type: 'op_turn', turn: Object.assign({}, turn, { id: '', n: 3, lines: undefined, ended: new Date().toISOString(), outcome: 'done' }) });
 await send({ type: 'op_work', work: {} });
 check($('.lop-hist .lop-what', panel).textContent === 'status update', 'the status turn shows in History as ' + $('.lop-hist', panel).textContent);

 pass();
});
