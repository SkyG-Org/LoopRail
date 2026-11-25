// status-failure.js feeds the live page status --web served the
// snapshot of a run that stops on its failed step ci, from
// window.statusFed, and checks the page shows the failure as run --web
// does, to answer here: a row of the failure bar that says the run waits
// for an answer, and the failure modal, opened on its own, with the
// failure whole, its error, its output and its log, and the choices that
// answer it; and that the stop's button opens the same modal. It posts no
// answer. It runs after testdata/live-prelude.js of the render package.
document.addEventListener('DOMContentLoaded', async function () {
 const fed = window.statusFed;
 const visible = e => !!e && e.getClientRects().length > 0;
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="ci"]'), 'the Line view');
 window.searchRecords = fed.records;
 await send(fed.snapshot);

 // ---- the bar: a row, and the modal it opens on its own ----
 const row = $('#requests .lrq-row'), ov = $('.lrq-ov'), sheet = $('.lrq-sheet');
 check(row && visible(row) && !$('#requests [data-kind="question"]'), 'the failure is not a row of the bar: ' + $('#requests').outerHTML.slice(0, 300));
 check(/exited 1/.test($('.lrq-rowerr', row).textContent) && $('.lrq-rowopen', row).textContent === 'Open', 'the row says ' + row.textContent);
 check($('.lrq-lead').textContent === 'A step failed and the run waits for you', 'the bar says ' + $('.lrq-lead').textContent);

 // ---- the modal: the whole failure, and its choices ----
 check(!ov.hidden && /exited 1/.test($('#lrq-error', sheet).textContent), 'the failure did not open the modal: ' + sheet.textContent);
 check($$('.lrq-lnt', sheet).some(e => e.textContent === 'FAIL TestLogin'), 'the modal shows no output: ' + sheet.textContent);
 const log = fed.snapshot.requests[0].failure.log;
 check(log && $('.lrq-logp', sheet).textContent === log, 'the modal shows no log folder: ' + sheet.textContent);
 const labels = $$('.lrq-foot .lrq-btn', sheet).map(b => $(':scope > span:not(.lrq-star)', b).textContent);
 check(labels.length === 3 && !/where the run was started/.test(sheet.textContent), 'the modal offers ' + JSON.stringify(labels));
 key(document.activeElement, 'Escape');
 check(ov.hidden, 'Esc did not close the modal');

 // ---- the stop's button opens the same modal ----
 const stop = $('.railhost .line .rl-item[data-node="ci"]');
 await until(() => $('.rl-answer', stop), 'the button of the ci stop');
 check($('.rl-answer', stop).textContent === 'Answer', 'the ci stop offers ' + $('.rl-answer', stop).textContent);
 click($('.rl-answer', stop));
 check(!ov.hidden && $$('.lrq-foot .lrq-btn', sheet).length === 3, 'the stop did not open the modal');
 check(posted().length === 0, 'the page posted an answer');
 pass();
});
