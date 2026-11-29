// live-parity.js feeds the live page the snapshot the server sends for a
// recorded run, window.testSnapshot, with every record of the run for the
// trail's search, window.testRecords, waits until the page drew it, and
// reads the facts each element of window.testElements shows: a list of
// { web, facts }, each a data-el and the facts to read off it, as
// front/parity.toml names them. It puts what it read on the body as
// data-facts, JSON of { <data-el>: { <fact>: [lines] } }, for
// front/parity's replay, which reads the same facts off the TUI's panes
// and compares them. Each fact reads as the TUI's reader does, one line
// per row: see facts.go in front/parity for the words of each. The requests
// fact is read off the slim rows of #requests, one per open request, not off
// the modal that a row opens.
document.addEventListener('DOMContentLoaded', async function () {
 const snap = window.testSnapshot;
 const text = e => (e ? e.textContent : '').replace(/\s+/g, ' ').trim();
 const isFailure = r => r.kind === 'question' && !r.about && !!(r.failure || (r.choices || []).length);
 const stops = el => $$('.rl-item[data-path]', el);

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 window.searchRecords = window.testRecords || [];
 await send(snap);
 // What the page draws after the snapshot, each once it shows.
 const listed = (snap.steps || []).filter(s => (s.items || []).length && s.status !== 'pending');
 await until(() => listed.every(s => $('.rl-item[data-path="' + s.path + '"] [data-el="rows"]')), 'the rows of each for_each step');
 if ((snap.records || []).length) await until(() => $$('[data-el="trail"] .tr-h').length > 0, 'the trail');
 if ((snap.requests || []).some(isFailure)) await until(() => $$('[data-el="failure"] .lrq-acts .lrq-btn').length > 0, 'the failure');

 const readers = {
  // run: the run bar's pill.
  run: el => [text($('.runstate', el))],
  // steps: each stop of the Line, its path and the words of its state.
  steps: el => stops(el).map(it => it.dataset.path + ' ' + (text($(':scope > .rl-row .rl-stw', it)) || '(no state)')),
  // counts: the run, retry or executions a stop says it is on.
  counts: el => stops(el).flatMap(it => text($(':scope > .rl-row .rl-live', it)).split(' · ')
   .filter(n => /^(retry|run) \d+$|^\d+ executions$/.test(n)).map(n => it.dataset.path + ' ' + n)),
  // items: each row of a for_each step, its label and the words of its
  // state, or a fold and what it holds.
  items: el => {
   const it = el.closest('.rl-item[data-path]'), path = it ? it.dataset.path : '?', rows = $('.rl-fe-rows', el);
   if (!rows) {
    const m = /^Show (\d+) rows?$/.exec(text($('.rl-fe-head .rl-fe-tog', el)));
    return [path + ' folded ' + (m ? m[1] + ' items' : '?')];
   }
   return [...rows.children].flatMap(r => r.classList.contains('rl-r') ? [path + ' ' + text($('.rl-r-name', r)) + ' ' + text($('.rl-stw', r))]
    : r.classList.contains('rl-fold') ? [path + ' folded ' + text($('.rl-fold-n', r))] : []);
  },
  // requests: what each open request is about, read off its row: a failure
  // or a question and its step, or the kind of request. The failures come
  // first, as the failure bar has them, then the rest in the order they
  // arrived.
  requests: el => {
   const rows = $$('.lrq-row', el), failed = r => r.dataset.kind === 'failure';
   return rows.filter(failed).map(r => 'failure ' + text($('.lrq-rowstep', r)))
    .concat(rows.filter(r => !failed(r)).map(r => r.dataset.about === 'operator_queue' ? 'operator'
     : r.dataset.kind === 'question' ? 'question ' + text($('.lrq-rowstep', r)) : r.dataset.kind || '?'));
  },
  // choices: the decision bar of the failure shown, each button's words.
  choices: el => $$('.lrq-acts .lrq-btn', el).map(b => text($('span:not([class])', b)).replace(/…$/, '')),
  // trail: each run of a step the trail has an episode for, its step, as
  // its key, and its run, once, sorted.
  trail: el => [...new Set($$('.tr-h', el).filter(h => +h.dataset.loop > 0).map(h => h.dataset.key + ' run ' + h.dataset.loop))].sort()
 };

 const facts = {};
 for (const e of window.testElements) {
  facts[e.web] = {};
  for (const f of e.facts) {
   const read = readers[f];
   check(read, 'no reader of the fact ' + f);
   facts[e.web][f] = $$('[data-el="' + e.web + '"]').flatMap(read);
  }
 }
 document.body.dataset.facts = JSON.stringify(facts);
 pass();
});
