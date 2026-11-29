// status.js feeds the live page status --web served the snapshot and
// the records it gave for a run that asks, from window.statusFed, and
// checks the page draws the run as run --web's does: an episode per step
// run in the trail, a settled step's rows fetched through search, the
// notes beside the nodes, the for_each items by name, and the question as
// one to answer on this page, a row of #requests whose modal holds its box
// and its button, and its stop's button that opens it. It posts no answer.
// It runs after testdata/live-prelude.js of the render package.
document.addEventListener('DOMContentLoaded', async function () {
 const R = window.looprailRecords, fed = window.statusFed;
 const frame = () => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
 const node = (k, sel) => $$(`.railhost .line ${sel || ''}[data-node="${k}"]`).filter(e => !e.closest('[hidden]'))[0];
 const noteOf = el => el && (el.matches('.rl-item') ? $(':scope > .rl-row > .rl-tx > .ln-note', el) : $(':scope > .ln-note', el));
 const said = el => { const n = noteOf(el); return n ? $$('.ln-l', n).map(l => l.textContent).join(' | ') : ''; };

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="approve"]'), 'the Line view');
 window.searchRecords = fed.records;
 await send(fed.snapshot);
 await until(() => $('.lp .tr-h'), 'the episodes');
 await frame();

 // ---- the trail: an episode per step run, and a quiet one's rows from search ----
 const ep = (key, loop) => $(`.tr-h[data-ep="${key}~${loop}"]`);
 const sec = (key, loop) => ep(key, loop) && ep(key, loop).parentElement;
 const tops = $$('.tr-host > section > .tr-h').map(h => h.dataset.ep).sort();
 check(tops.join() === 'approve~1,checks~1,each~1,list~1,think~1', 'the top episodes are ' + tops);
 check($('.tr-name', ep('list', 1)).textContent === 'list' && ep('list', 1).classList.contains('is-settled'), 'the list episode says ' + ep('list', 1).textContent);
 await until(() => $$('.tr-h.is-settled').every(e => $('.tr-sum', e).textContent === R.summary(e.dataset.key, +e.dataset.loop)), 'the summaries of the data layer');
 click($('[data-act="fold"]', ep('list', 1)));
 await until(() => $$('.tr-r', sec('list', 1)).length === 2, 'the rows of list');
 const rows = $$('.tr-r', sec('list', 1)).map(e => $('.tr-x', e).textContent);
 check(rows[0] === 'echo listing' && /LOOPRAIL_OUTPUTS/.test(rows[1]), 'list shows ' + JSON.stringify(rows));

 // ---- the notes beside the nodes ----
 for (const k of ['list', 'think', 'checks', 'each']) {
  const stop = node(k, '.rl-item');
  await until(() => noteOf(stop) && said(stop), 'the note of ' + k);
 }
 const summed = el => { const ls = $$('.ln-l', noteOf(el)); return ls.length === 1 && ls[0].classList.contains('is-sum') ? $('.ln-tx', ls[0]).textContent : ''; };
 check(summed(node('list', '.rl-item')) === R.summary('list', 1) && R.summary('list', 1).includes('✓'), 'the list note is ' + said(node('list', '.rl-item')));
 check(summed(node('think', '.rl-item')) === R.summary('think', 1), 'the think note is ' + said(node('think', '.rl-item')));

 // ---- the for_each items, by the names of their list ----
 click($('.rl-fe-tog', node('each', '.rl-item')));
 await until(() => $$('.rl-r.is-rail', node('each', '.rl-item')).length === 2, 'the rows of the each items');
 const names = $$('.rl-r.is-rail .rl-r-name', node('each', '.rl-item')).map(e => e.textContent);
 check(names.join() === 'a,b', 'the each items are named ' + JSON.stringify(names));
 await until(() => noteOf(node('each[0]', '.rl-r.is-rail')), 'the note of the item a');

 // ---- the question, as run --web shows it, to answer here ----
 const row = $('#requests .lrq-row[data-kind="question"]');
 check(row && !$('#requests').hidden && $('.lrq-rowopen', row).textContent === 'Open', 'the question is shown as one asked elsewhere: ' + (row && row.outerHTML.slice(0, 300)));
 check($('.lrq-rowerr', row).textContent === 'Ship it?' && !/where the run was started/.test(row.textContent), 'the question row says ' + row.textContent);
 check(!$('#requests textarea') && !$('#requests form'), 'the question shows a form in #requests: ' + $('#requests').outerHTML.slice(0, 300));
 const sheet = $('.lrr-sheet');
 check(!$('.lrr-ov').hidden && $('.lrq-ask', sheet).textContent === 'Ship it?' && !/where the run was started/.test(sheet.textContent), 'the question modal says ' + sheet.textContent);
 check($('form', sheet) && $('textarea', sheet) && $$('button', sheet).some(b => b.textContent === 'Send the answer'), 'the question modal offers no way to answer it: ' + sheet.outerHTML.slice(0, 300));
 const stop = node('approve', '.rl-item');
 await until(() => $('.rl-answer', stop), 'the button of the approve stop');
 check($('.rl-answer', stop).textContent === 'Answer', 'the approve stop offers ' + $('.rl-answer', stop).textContent);
 check(posted().length === 0, 'the page posted an answer');
 pass();
});
