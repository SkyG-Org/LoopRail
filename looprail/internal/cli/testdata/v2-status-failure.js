// v2-status-failure.js feeds the live V2 page status --web2 served the
// snapshot of a run that stops on its failed step ci, from
// window.statusFed, and checks the failure's card shows the failure whole,
// its error, the end of its output and its log folder, marked to be
// answered where the run was started with nothing to answer it with, and
// that the stop's button shows the card and never opens the failure modal.
// It runs after testdata/v2-live-prelude.js of the render package.
document.addEventListener('DOMContentLoaded', async function () {
 const fed = window.statusFed;
 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="ci"]'), 'the Line view');
 window.searchRecords = fed.records;
 await send(fed.snapshot);

 // ---- the card: the whole failure, and no way to answer it ----
 const card = $('#requests [data-kind="question"]');
 check(card && !$('#requests').hidden && card.classList.contains('is-failure') && card.classList.contains('is-elsewhere'),
  'the failure is not shown as one answered elsewhere: ' + (card && card.outerHTML.slice(0, 300)));
 check(/exited 1/.test($('.lrq-error', card).textContent), 'the failure card says ' + card.textContent);
 const pres = $$('.lrq-pre', card).map(e => e.textContent);
 check(pres.includes('FAIL TestLogin'), 'the failure card shows no output: ' + JSON.stringify(pres));
 const log = fed.snapshot.requests[0].failure.log;
 check(log && $$('code', card).some(e => e.textContent === log), 'the failure card shows no log folder: ' + card.textContent);
 check(/where the run was started/.test(card.textContent), 'the failure card says ' + card.textContent);
 check(!$('textarea, input, button', card) && card.tagName === 'ARTICLE', 'the failure card offers a way to answer it: ' + card.outerHTML.slice(0, 300));

 // ---- the stop's button shows the card, and opens no modal ----
 const stop = $('.railhost .line .rl-item[data-node="ci"]');
 await until(() => $('.rl-answer', stop), 'the button of the ci stop');
 check($('.rl-answer', stop).textContent === 'Show the question', 'the ci stop offers ' + $('.rl-answer', stop).textContent);
 click($('.rl-answer', stop));
 await until(() => card.classList.contains('is-called'), 'the card called up by the stop');
 check($('.lrq-ov').hidden && !$('.lrq-sheet').children.length, 'the stop opened the failure modal');
 check(posted().length === 0, 'the page posted an answer');
 pass();
});
