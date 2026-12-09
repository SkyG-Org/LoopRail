// live-parity.js feeds the live page the snapshot the server sends for a
// recorded run, window.testSnapshot, with every record of the run for the
// trail's search, window.testRecords, waits until the page drew it, with
// the first failure shown in the failure modal, and reads the facts each
// element of window.testElements shows: a list of { web, facts }, each a
// data-el and the facts to read off it, as front/parity.toml names them.
// The requests are read off the rows of #requests, and the typed
// questions off the request modal, which it opens from each question's
// row in turn. It puts what it read on the body as data-facts, JSON of
// { <data-el>: { <fact>: [lines] } }, for front/parity's replay, which
// reads the same facts off the TUI's panes and compares them. Each fact
// reads as the TUI's reader does, one line per row: see facts.go in
// front/parity for the words of each.
document.addEventListener('DOMContentLoaded', async function () {
 const snap = window.testSnapshot;
 const text = e => (e ? e.textContent : '').replace(/\s+/g, ' ').trim();
 const isFailure = r => r.kind === 'question' && !r.about && !!r.failure;
 const stops = el => $$('.rl-item[data-path]', el);

 // A run that offers to update its files has no design yet, and the page
 // draws no Line until one comes.
 if (window.testDesign) await until(() => document.body.dataset.rail === 'on', 'the Line view');
 window.searchRecords = window.testRecords || [];
 await send(snap);
 if ((snap.requests || []).some(r => r.kind === 'migrate')) await until(() => $('[data-el="requests"] dialog.lrm-sheet[open]'), 'the offer to update the files');
 // What the page draws after the snapshot, each once it shows.
 const listed = (snap.steps || []).filter(s => (s.items || []).length && s.status !== 'pending');
 await until(() => listed.every(s => $('.rl-item[data-path="' + s.path + '"] [data-el="rows"]')), 'the rows of each for_each step');
 if ((snap.records || []).length) await until(() => $$('[data-el="trail"] .tr-h').length > 0, 'the trail');
 // showFailure shows the first failure in the failure modal: a modal open
 // before it closes, and the queue opens the failure, else its row does.
 const showFailure = () => {
  if (!$('[data-el="failure"]').hidden && $$('[data-el="failure"] .lrq-acts .lrq-btn').length > 0) return true;
  const open = looprail.modal.open(), row = $('#requests .lrq-row[data-lrq-open]');
  if (open) open.close(true); else if (row) click(row);
  return false;
 };
 if ((snap.requests || []).some(isFailure)) await until(showFailure, 'the failure');
 // shown opens the request of a row in the request modal, closing what is
 // open before it, and gives the modal's sheet, or null.
 const shown = row => {
  const ov = $('.lm-ov[data-el="requests"]'), sheet = $('.lm-sheet', ov);
  for (let i = 0; i < 50; i++) {
   if (!ov.hidden && sheet.dataset.lrqId === row.dataset.lrqReq) return sheet;
   const open = looprail.modal.open();
   if (open) open.close(true); else click(row);
  }
  return null;
 };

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
  // requests: what each open request is about, off its row: a failure or
  // a question and its step, operator, or the kind of request.
  requests: el => $$('.lrq-row', el).map(r => r.dataset.kind === 'failure' || r.dataset.kind === 'question' ? r.dataset.kind + ' ' + text($('.lrq-rowstep', r)) : r.dataset.kind || '?'),
  // asks: each open typed question, a step's agent's or a human step's with
  // input, read off the request modal, opened from its row in turn: its
  // kind by the control it draws, the ids of its options, in the order they
  // show, and proposal when the operator's proposal shows. A question with
  // no kind draws no control, and reads as nothing.
  asks: el => el.id !== 'requests' ? [] : $$('.lrq-qrow[data-kind="question"]', el).flatMap(r => {
   const c = shown(r);
   if (!c || !$('.lra-vbody', c)) return [];
   const kind = $('[data-lra="confirm"]', c) ? 'confirm' : $('.lra-choices input[type="radio"]', c) ? 'choice'
    : $('.lra-choices input[type="checkbox"]', c) ? 'multi_choice' : $('textarea.lra-text', c) ? 'text'
    : $('.lra-answer .lrq-field', c) ? 'form' : '?';
   return [[kind].concat($$('.lra-choices input', c).map(b => b.value), $('.lra-proposal', c) ? ['proposal'] : []).join(' ')];
  }),
  // migrate: the open dialog of the offer to update the files, each file
  // with its counts and what runs it, each place left by hand with where it
  // is and its guide step, and each choice, sorted: the buttons of its
  // footer, without their key, and show the diff, which each file draws.
  migrate: el => $$('dialog.lrm-sheet[open]', el).flatMap(d => {
   const files = $$('.lrm-file', d);
   const label = b => { const s = text(b.firstChild); return s.charAt(0).toLowerCase() + s.slice(1); };
   const toggle = $('.lrm-toggle', d);
   return files.map(f => 'file ' + text($('.lrm-path', f)) + ': ' + text($('.lrm-counts', f)) + ', '
    + ($('.lrm-by code', f) ? 'run by step ' + text($('.lrm-by code', f)) : 'the looprail'))
    .concat(files.flatMap(f => $$('.lrm-place', f).map(p => 'place ' + text($('.lrm-path', f)) + ' '
     + (text($('.lrm-at', p)).replace(/ · /g, ', ') || 'anywhere') + ': guide step ' + text($('.lrm-guide code', p)))))
    .concat($$('.lrq-acts button', d).concat(toggle ? [toggle] : []).map(b => 'choice ' + label(b)).sort());
  }),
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
