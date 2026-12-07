// status-gone.js feeds the live page status --web served for a run whose
// looprail file was deleted the snapshot it gave, from window.statusFed,
// and checks the page draws the run's Line and its Setup from the design
// event. It runs after testdata/live-prelude.js of the render package.
document.addEventListener('DOMContentLoaded', async function () {
 const fed = window.statusFed;
 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="ask"]'), 'the Line view');
 check($$('.railhost .rl-item').map(e => e.dataset.path).join() === 'first,ask', 'the Line draws ' + $$('.railhost .rl-item').map(e => e.dataset.path));
check($('.top .lrname').textContent === 'gone' && $('.top .runtitle').textContent === 'gone', 'the header names ' + $('.top .lrname').textContent);
 window.searchRecords = fed.records;
 await send(fed.snapshot);
 location.hash = '#overview~setup';
 await until(() => document.body.dataset.mode === 'setup', 'the Setup view');
 const shell = $('.setup tr[data-limit="shell"]');
 check(shell && $('td.lmax', shell).textContent === '3', 'the Setup has no shell limit of 3: ' + (shell && shell.textContent));
 pass();
});
