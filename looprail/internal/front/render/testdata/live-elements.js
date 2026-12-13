// live-elements.js feeds the live page of rows.toml a run that shows every
// element of the web inventory, and checks each is found by its data-el:
// the run bar, header, controls, line, run switcher, rows, detail,
// outline, requests, failure view, operator status, operator view, notes,
// margin notes, trail, setup, State view, selector of the views and
// version. The chooser is a folder's, which testdata/page.js finds.
// rows.toml keeps no state, so the State view is there but hidden, with no
// entry for it: live-state-view.js checks it shown.
document.addEventListener('DOMContentLoaded', async function () {
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const found = name => $$('[data-el="' + name + '"]');
 const one = (name, ok) => { const all = found(name); check(all.length > 0 && (!ok || all.some(ok)), 'no element is found by data-el="' + name + '"'); };

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]'), 'the Line view');
 window.searchRecords = [
  { id: 'r1', v: 1, seq: 1, at: at(1), source: 'shell', kind: 'call', step: 'plan', text: 'sh plan.sh', loop: 1 },
  { id: 'r2', v: 1, seq: 2, at: at(2), source: 'shell', kind: 'output', step: 'plan', text: 'planned three checks', loop: 1 }
 ];
 const failure = { id: 'f1', kind: 'question', step: 'check', path: 'check', item: 1, ask: 'Step check failed.', choices: ['retry', 'skip', 'stop'], failure: { error: 'exit 1', output: 'tls expired' } };
 await send({
  type: 'snapshot',
  run: { state: 'running', loop: 'rows', controls: true, operator: { state: 'running', ask: true, note: 'The run started.' } },
  steps: [
   { name: 'plan', path: 'plan', kind: 'shell', status: 'passed', loops: 2, started: at(3), finished: at(4), note: 'plan wrote three checks.',
    attempts: [{ kind: 'loop', loop: 1, status: 'passed', started: at(0), finished: at(1) }] },
   { name: 'check', path: 'check', kind: 'shell-gate', status: 'running', loops: 1, started: at(5), labels: ['"dns"', '"tls"'],
    items: [{ index: 0, status: 'passed' }, { index: 1, status: 'failed', error: 'exit 1' }] }
  ],
  requests: [failure], limits: {}, records: window.searchRecords,
  work: { current: { id: 't1', kind: 'investigation', step: 'check', item: 1, queued: at(6), started: at(6) }, queue: [] }
 });

 one('run-bar', e => e.id === 'runbar');
 one('header', e => e.tagName === 'HEADER');
 one('version');
 await until(() => found('controls').some(e => !e.hidden), 'the controls');
 one('line', e => e.classList.contains('railhost'));
 await until(() => found('run-switcher').length, 'the run switcher of plan');
 await until(() => found('rows').length, 'the rows of check');
 one('outline', e => e.tagName === 'NAV' && !!$('.tree li[data-path="check"]', e));
 one('detail', e => e.tagName === 'ASIDE');
 one('requests', e => e.id === 'requests');
 one('setup', e => e.classList.contains('setup'));
 one('state-view', e => e.classList.contains('stview') && e.hidden);
 one('view-selector', e => e.tagName === 'NAV' && !$('[data-to="simple"]', e));
 check(!$('.pageswitch [data-to="state"]'), 'a looprail with no state has a State entry');
 await until(() => found('notes').length, 'the operator\'s note on plan');
 await until(() => found('margin-notes').length, 'the margin notes');
 await until(() => found('trail').length, 'the trail');

 // The failure view, with the operator's status in it.
 await until(() => found('failure').length && found('operator-status').length, 'the failure view');
 check(found('operator-status')[0].closest('[data-el="failure"]'), 'the operator status is not in the failure view');

 // The operator view.
 location.hash = '#overview~operator';
 await until(() => document.body.dataset.mode === 'operator' && found('operator').some(e => e.classList.contains('opview')), 'the operator view');
 pass();
});
