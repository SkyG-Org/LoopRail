// v2-status-failure.js feeds the live V2 page status --web served the
// snapshot of a run that stops on its failed step ci, from
// window.statusFed, and checks the failure shows as a row of the failure
// bar, opening no modal on its own; that its row opens the failure modal
// read-only, with the failure whole, its error, its output and its log, a
// line saying it is answered where the run was started, and no decision
// bar; and that the stop's button opens the same modal. It runs after
// testdata/v2-live-prelude.js of the render package.
document.addEventListener('DOMContentLoaded', async function () {
 const fed = window.statusFed;
 const visible = e => !!e && e.getClientRects().length > 0;
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="ci"]'), 'the Line view');
 window.searchRecords = fed.records;
 await send(fed.snapshot);

 // ---- the bar: a row, and no modal of its own ----
 const row = $('#requests .lrq-row'), ov = $('.lrq-ov'), sheet = $('.lrq-sheet');
 check(row && visible(row) && !$('#requests [data-kind="question"]'), 'the failure is not a row of the bar: ' + $('#requests').outerHTML.slice(0, 300));
 check(/exited 1/.test($('.lrq-rowerr', row).textContent) && $('.lrq-rowopen', row).textContent === 'Show', 'the row says ' + row.textContent);
 check(/answered where the run was started/.test($('.lrq-lead').textContent), 'the bar says ' + $('.lrq-lead').textContent);
 check(ov.hidden, 'a failure answered elsewhere opened the modal on its own');

 // ---- the modal: the whole failure, read-only ----
 click(row);
 check(!ov.hidden && /exited 1/.test($('#lrq-error', sheet).textContent), 'the modal says ' + sheet.textContent);
 check($$('.lrq-lnt', sheet).some(e => e.textContent === 'FAIL TestLogin'), 'the modal shows no output: ' + sheet.textContent);
 const log = fed.snapshot.requests[0].failure.log;
 check(log && $('.lrq-logp', sheet).textContent === log, 'the modal shows no log folder: ' + sheet.textContent);
 check(/where the run was started/.test($('.lrq-where', sheet).textContent) && $('.lrq-x', sheet).textContent === 'Close', 'the modal does not say where it is answered');
 check(!$('.lrq-acts, .lrq-btn, textarea', sheet), 'the modal offers a way to answer it: ' + $('.lrq-foot', sheet).outerHTML);
 key(document.activeElement, 'Escape');
 check(ov.hidden, 'Esc did not close the modal');

 // ---- the stop's button opens the same modal ----
 const stop = $('.railhost .line .rl-item[data-node="ci"]');
 await until(() => $('.rl-answer', stop), 'the button of the ci stop');
 check($('.rl-answer', stop).textContent === 'Show the question', 'the ci stop offers ' + $('.rl-answer', stop).textContent);
 click($('.rl-answer', stop));
 check(!ov.hidden && !$('.lrq-btn', sheet), 'the stop did not open the read-only modal');
 check(posted().length === 0, 'the page posted an answer');
 pass();
});
