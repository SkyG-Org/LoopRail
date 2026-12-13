// live-state-view.js checks the State view of the Expert page run --web
// serves, whose selector's State entry the Simple page's changes draw,
// with the count of changes. It runs after live-prelude.js, on one of
// three runs:
//
//   - a looprail that declares no state (ship.toml): no State entry, and an
//     address that names the State view opens the Line;
//   - the run live-state-run.js sets on state.toml: the entry and its count,
//     which keeps the focus as it changes,
//     the list of runs, each entry's type, description, value by type and
//     changes, a History, the runs of checks, Show on the line, a value
//     that changes live and flashes its row, a run that starts, the
//     keyboard, light and dark and the narrow layout, and a reload that
//     opens the same run with the same values;
//   - the recorded run status --web serves (window.statusFed, from
//     internal/cli's statusweb_state_pages_test.go), with the views part
//     its server drew (window.statusFed.views): the count it draws the
//     same as the page counts, its three tickets with
//     their checks, ticket 415's 13 changes of errors in its History, and
//     the three runs of its checks.
document.addEventListener('DOMContentLoaded', async function () {
 const S = looprail.state, run = window.testStateRun, fed = window.statusFed;
 // A reload of the State view's address opens it, not the Line.
 await until(() => looprail.live.design() && (document.body.dataset.rail === 'on' || document.body.dataset.mode === 'state'), 'the page');
 const link = () => $('header.top .pageswitch a[data-to="state"]');
 // views is the views part the Simple page's changes draw for a run that
 // keeps state and made n changes to it.
 const views = n => window.testViews.split('987654').join(String(n));
 // counted checks the State entry the server drew says n changes.
 const counted = n => link() && $('.stcount', link()).textContent === String(n) && link().getAttribute('aria-label') === 'State, ' + n + ' changes';
 const view = () => $('.stview');
 const lineNames = () => $$('.stv-line').map(b => b.querySelector('.stv-line-n').textContent);
 const lineOf = (name, n) => $$('.stv-line').filter(b => b.querySelector('.stv-line-n').textContent === name)[n || 0];
 const row = name => $('.stv-row[data-entry="' + name + '"]');
 const title = () => ($('.stv-title') || { textContent: '' }).textContent;
 const open = async (b, want) => {
  click(b);
  await until(() => title() === 'State of ' + want, 'the State of ' + want + ', not ' + title());
 };
 const historyOf = async name => {
  const b = $('[data-act="history"]', row(name));
  check(b.getAttribute('aria-expanded') === 'false', 'the History of ' + name + ' is open already');
  click(b);
  await until(() => { const h = row(name).nextElementSibling; return h && h.matches('.stv-hist') && $('.stv-story', h); }, 'the History of ' + name);
  const h = row(name).nextElementSibling, again = $('[data-act="history"]', row(name));
  check(again.getAttribute('aria-expanded') === 'true' && again.getAttribute('aria-controls') === h.id && again.textContent === 'Hide history', 'the History button of ' + name + ' does not say it is open');
  return $$('.stv-story tbody tr', h);
 };
 const total = () => S.views().reduce((n, v) => n + v.changes, 0);

 if (!run && !fed) {
  check(!S.any() && !link(), 'a looprail with no state has a State link');
  location.hash = '#overview~state';
  await until(() => location.hash === '#overview~state' && document.body.dataset.mode === 'line', 'the Line, for a run with no state');
  check(view() && view().hidden, 'the State view of a run with no state shows');
  pass();
  return;
 }

 if (fed) {
  // The recorded run: the run, its three tickets by their labels and the
  // checks under each, ticket 415's errors and its three checks.
  window.searchRecords = fed.records;
  await send(fed.snapshot);
  // The server counts the changes the page counts, in the State entry it
  // draws after Setup.
  await sendParts({ views: fed.views });
  check(link() && link().previousElementSibling.dataset.to === 'setup', 'the recorded run has no State entry after Setup');
  check(total() > 0 && counted(total()), 'the server counts ' + link().getAttribute('aria-label') + ', the page ' + total());
  location.hash = '#overview~state';
  await until(() => document.body.dataset.mode === 'state' && title() === 'State of ship-tickets', 'the State view on the run');
  check(lineNames().join() === 'ship-tickets,ticket · 412,checks,ticket · 415,checks,ticket · 419,checks', 'the runs with state are ' + lineNames().join());
  check($('.stv-line[aria-current]') === lineOf('ship-tickets'), 'the view does not open on the run');
  check(/3 runs/.test(lineOf('checks', 1).textContent) && /2 runs/.test(lineOf('checks', 2).textContent) && !/runs/.test(lineOf('checks', 0).textContent), 'the checks say ' + $$('.stv-line').map(b => b.textContent).join(' | '));
  await open(lineOf('ticket · 415'), 'ticket · 415');
  check($('.stv-count', row('errors')).textContent === '13 changes', 'ticket 415\'s errors says ' + $('.stv-chg', row('errors')).textContent);
  const story = await historyOf('errors');
  check(story.length === 14 && story[0].matches('.stv-start') && story[0].textContent.includes('default'), 'the History of errors holds ' + story.length + ' rows');
  const changes = story.slice(1), times = changes.map(r => $('time', r).dateTime);
  check(times.every((t, i) => !i || times[i - 1] <= t), 'the History is not oldest first: ' + times.join());
  check(changes.every(r => $('.stv-who code', r) && /^(set|append)$/.test($('.stv-op', r).textContent) && $('.stv-arrow', r).textContent.includes('→')), 'a change lacks its step, op or before and after');
  check(changes.some(r => $('.stv-who .stv-tag', r)), 'no change of errors names its run or item');
  await open(lineOf('checks', 1), 'checks');
  const picks = $$('.stv-pick button');
  check(picks.map(b => b.textContent).join() === 'run 1,run 2,run 3' && /each run started from the defaults/.test($('.stv-pick').textContent), 'the checks of 415 offer ' + picks.map(b => b.textContent).join());
  check(picks[2].getAttribute('aria-pressed') === 'true', 'the latest run of checks is not the one shown');
  click(picks[0]);
  await until(() => location.hash === '#overview~state~' + encodeURIComponent('ticket@1[1]/checks@1/') && $('.stv-pick button[aria-pressed="true"]').textContent === 'run 1', 'run 1 of the checks');
  pass();
  return;
 }

 // The fixture's run.
 check(S.any(), 'state.toml keeps no state');
 const later = 'ticket@1[2]/checks@1/';
 const states = run.states.filter(s => s.key !== later).map(s => s.key === '' ? run.view('', 9.9) : s);
 window.searchRecords = run.records;
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship-tickets' }, requests: [], steps: run.steps, states });
 await sendParts({ views: views(total()) });
 check(link().previousElementSibling.dataset.to === 'setup' && link().textContent === 'State' + total() && counted(total()), 'the State entry is ' + link().outerHTML);

 const reloaded = sessionStorage.getItem('stv-reload');
 if (reloaded) {
  // A reload opens the run the address names, with the same values.
  sessionStorage.removeItem('stv-reload');
  await until(() => document.body.dataset.mode === 'state' && $('.stv-pick button[aria-pressed="true"]'), 'the State view after a reload');
  const was = JSON.parse(reloaded);
  check($('.stv-pick button[aria-pressed="true"]').textContent === 'run 1' && title() === 'State of checks', 'a reload shows ' + title());
  check($$('.stv-row').map(r => r.dataset.entry + '=' + $('.stv-val', r).textContent).join() === was.values, 'a reload shows ' + $$('.stv-row').map(r => $('.stv-val', r).textContent).join());
  pass();
  return;
 }

 // The view opens on the run.
 click(link());
 await until(() => document.body.dataset.mode === 'state' && title() === 'State of ship-tickets', 'the State view on the run');
 check(document.title.startsWith('State - ') && link().getAttribute('aria-current') === 'page', 'the tab says ' + document.title);
 check(lineNames().join() === 'ship-tickets,ticket · 412,checks,ticket · 415,checks,ticket · 419', 'the runs with state are ' + lineNames().join());
 check($('.stv-line[aria-current]') === lineOf('ship-tickets') && /state\.toml · 2 changes/.test(lineOf('ship-tickets').textContent), 'the run\'s line says ' + lineOf('ship-tickets').textContent);
 check(/state-ticket\.toml · 11 changes/.test(lineOf('ticket · 415').textContent) && /state-checks\.toml · 5 changes · 2 runs/.test(lineOf('checks', 1).textContent), 'the lines say ' + $$('.stv-line').map(b => b.textContent).join(' | '));
 check($('.stv-crumb').textContent === 'ship-tickets' && /Declared by state\.toml/.test($('.stv-lead').textContent), 'the head says ' + $('.stv-head').textContent);
 check($$('.stv-row').map(r => r.dataset.entry).join() === 'phase,merged,open_tickets,blocked,summary', 'the entries are ' + $$('.stv-row').map(r => r.dataset.entry).join());

 // Each entry's type, description and value by its type.
 const phase = row('phase');
 check($('.stv-type', phase).textContent === 'enum' && $('.stv-ds', phase).textContent === 'Where the run is.' && $$('.lst-enum .is-on', phase).map(e => e.textContent).join() === 'build', 'phase shows ' + phase.textContent);
 check(!$('.stv-default', phase) && $('.stv-count', phase).textContent === '1 change' && /last by plan at \d\d:\d\d:\d\d/.test($('.stv-last', phase).textContent), 'phase\'s changes say ' + $('.stv-chg', phase).textContent);
 check($('.stv-touch', phase).textContent === 'Written byplanReferenced bydone', 'phase is touched by ' + $('.stv-touch', phase).textContent);
 for (const name of ['merged', 'blocked', 'summary']) {
  const r = row(name);
  check($('.stv-default', r) && $('.stv-never', r).textContent === 'Never changed', name + ' does not say default and Never changed: ' + r.textContent);
 }
 check($('.lst-bool', row('blocked')) && !$('.lst-bool.is-on', row('blocked')) && $('.lst-num', row('merged')).textContent === '0' && $('.lst-none', row('summary')).textContent === 'empty', 'the defaults show as ' + [row('blocked'), row('merged'), row('summary')].map(r => $('.stv-val', r).textContent).join());
 check(/the whole state file/.test($('.stv-touch', row('open_tickets')).textContent), 'done reads open_tickets through the state file, the view says no');
 const tickets = $('details.stv-list', row('open_tickets'));
 check(tickets && $('summary', tickets).textContent === '3 items' && !tickets.open, 'open_tickets is ' + $('.stv-val', row('open_tickets')).innerHTML);
 click($('summary', tickets));
 await until(() => tickets.open, 'open_tickets to open');
 check($$('th', tickets).map(e => e.textContent).join() === 'id,title' && $$(':scope tbody tr', tickets).map(r => $('td', r).textContent).join() === '412,415,419', 'open_tickets lists ' + $('table', tickets).textContent);

 // A value that changes: the row updates and flashes once, and the list
 // stays open.
 await send({ type: 'state', state: run.view('') });
 await until(() => $$('.lst-enum .is-on', row('phase')).map(e => e.textContent).join() === 'merge', 'phase to change');
 check(row('phase').matches('.is-flash') && row('merged').matches('.is-flash') && row('open_tickets').matches('.is-flash') && !row('blocked').matches('.is-flash'), 'the rows that flash are ' + $$('.stv-row.is-flash').map(r => r.dataset.entry).join());
 check($('.lst-num', row('merged')).textContent === '1' && !$('.stv-default', row('merged')) && $('summary', row('open_tickets')).textContent === '2 items', 'after the change merged is ' + $('.stv-val', row('merged')).textContent);
 check($('details.stv-list', row('open_tickets')).open, 'the list of open_tickets shut when it changed');
 // The count changes in the entry with the focus, which keeps it.
 link().focus();
 await sendParts({ views: views(total()) });
 check(counted(total()) && document.activeElement === link(), 'the State entry after the change is ' + link().outerHTML + ', the focus on ' + document.activeElement.outerHTML);
 await until(() => !row('phase').matches('.is-flash'), 'the flash to end');
 const story = await historyOf('phase');
 check(story.length === 3, 'the History of phase holds ' + story.length + ' rows');
 check(story[0].textContent === 'startdefaultplan' && $('.stv-who', story[1]).textContent === 'plan' && story[1].cells[3].textContent === 'plan → build' && story[2].cells[3].textContent === 'build → merge', 'phase went ' + story.map(r => r.textContent).join(' | '));
 check(/^\d\d:\d\d:\d\d \+1s$/.test(story[1].cells[0].textContent) && /\+10s$/.test(story[2].cells[0].textContent), 'the times are ' + story.map(r => r.cells[0].textContent).join());

 // A run that starts shows under its ticket.
 await send({ type: 'state', state: run.states.filter(s => s.key === later)[0] });
 await until(() => lineNames().join() === 'ship-tickets,ticket · 412,checks,ticket · 415,checks,ticket · 419,checks', 'the checks of 419');

 // Ticket 415: its head, and errors with its writers, readers, output and
 // History.
 await open(lineOf('ticket · 415'), 'ticket · 415');
 check(location.hash === '#overview~state~' + encodeURIComponent('ticket@1[1]/') && $('.stv-line[aria-current]') === lineOf('ticket · 415'), 'the address is ' + location.hash);
 check($('.stv-crumb').textContent === 'ship-tickets › ticket · 415', 'the crumb is ' + $('.stv-crumb').textContent);
 const lead = $('.stv-lead').textContent;
 check(/state-ticket\.toml/.test(lead) && /own copy, reads none of ship-tickets's/.test(lead) && /hands back errors, passes and pr_url through its \[outputs\]/.test(lead) && !$('.stv-pick'), 'the lead says ' + lead);
 const errors = row('errors');
 check($('.stv-count', errors).textContent === '7 changes' && /last by fix run 2 at/.test($('.stv-last', errors).textContent), 'errors says ' + $('.stv-chg', errors).textContent);
 const touch = $('.stv-touch', errors).textContent;
 check(/Written by\s*pass, collect and fix/.test(touch) && /Referenced by\s*clean \(the whole state file\)/.test(touch) && /Handed back as\s*outputs\.errors/.test(touch), 'errors is touched by ' + touch);
 check($('.jv-line', errors) && $('.jv-line', errors).textContent === 'empty list', 'errors is ' + $('.stv-val', errors).textContent);
 check($('a.lst-url', row('pr_url')).href === 'https://github.com/acme/billing/pull/415' && $('.lst-num', row('passes')).textContent === '2', 'pr_url and passes are ' + $('.stv-val', row('pr_url')).textContent + ', ' + $('.stv-val', row('passes')).textContent);
 await until(() => $('.stv-spark', row('passes')), 'the step line of passes');
 check($('.stv-default', row('ci_green')) && $('.stv-never', row('ci_green')) && $$('.lst-enum .is-on', row('mode')).map(e => e.textContent).join() === 'deep', 'ci_green and mode show as ' + $('.stv-val', row('ci_green')).textContent + ', ' + $('.stv-val', row('mode')).textContent);
 const errs = await historyOf('errors');
 check(errs.length === 8 && errs[0].textContent === 'startdefaultempty list', 'the History of errors holds ' + errs.map(r => r.textContent).join(' | '));
 const did = errs.slice(1).map(r => $('.stv-who', r).textContent + ':' + $('.stv-op', r).textContent);
 check(did.join() === 'pass:set,collect webhook.go:append,collect invoice.go:append,fix:set,pass run 2:set,collect run 2 invoice.go:append,fix run 2:set', 'errors changed ' + did.join());
 const lintLine = '{"file":"webhook.go","message":"unused variable retries"}';
 check(errs[2].cells[3].textContent === 'empty list → 1 item: ' + lintLine + '+ ' + lintLine && /^2 items: .* → 1 item: .*− \{"file":"webhook\.go","message":"unused variable retries"\}$/.test(errs[4].cells[3].textContent),
  'the list changes say ' + errs[2].cells[3].textContent + ' and ' + errs[4].cells[3].textContent);
 click($('[data-act="history"]', row('errors')));
 await until(() => !row('errors').nextElementSibling || !row('errors').nextElementSibling.matches('.stv-hist'), 'the History to shut');

 // The checks of 415 ran twice, each run from the defaults.
 await open(lineOf('checks', 1), 'checks');
 const picks = $$('.stv-pick button');
 check(picks.map(b => b.textContent).join() === 'run 1,run 2' && /The step checks ran 2 times, and each run started from the defaults/.test($('.stv-pick').textContent) && picks[1].getAttribute('aria-pressed') === 'true', 'the checks offer ' + $('.stv-pick').textContent);
 check($('.stv-crumb').textContent === 'ship-tickets › ticket · 415 › checks' && /hands back failures/.test($('.stv-lead').textContent), 'the checks\' head says ' + $('.stv-head').textContent);
 check(/Handed back as\s*outputs\.failures, taken by collect/.test($('.stv-touch', row('failures')).textContent), 'failures is touched by ' + $('.stv-touch', row('failures')).textContent);
 picks[0].focus();
 click(picks[0]);
 await until(() => $('.stv-pick button[aria-pressed="true"]').textContent === 'run 1' && $('summary', row('failures')) && $('summary', row('failures')).textContent === '2 items', 'run 1 of the checks');
 check(document.activeElement && document.activeElement.textContent === 'run 1', 'the focus left run 1 for ' + (document.activeElement && document.activeElement.outerHTML));
 check(location.hash === '#overview~state~' + encodeURIComponent('ticket@1[1]/checks@1/'), 'the address of run 1 is ' + location.hash);

 // The keyboard reaches every button and run, and each shows its focus.
 const stops = $$('button, summary, a[href]', view());
 check(stops.length > 8 && stops.every(e => e.tabIndex === 0), 'a control of the view is out of the tab order');
 for (const e of stops) {
  e.focus();
  check(document.activeElement === e && getComputedStyle(e).outlineStyle !== 'none', 'the focus does not show on ' + e.outerHTML.slice(0, 80));
 }
 // Escape goes back to the Line, as from Setup.
 $('.stv-pick button').focus();
 document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
 await until(() => document.body.dataset.mode === 'line', 'Escape to go back to the Line');
 history.back();
 await until(() => document.body.dataset.mode === 'state' && $('.stv-pick button[aria-pressed="true"]') && $('.stv-pick button[aria-pressed="true"]').textContent === 'run 1', 'Back to the State view');

 // Light and dark, and the layout: side by side on a desktop, the list
 // over the entries at 820px and narrower, with nothing wider than the
 // window.
 const side = $('.stv-side'), main = $('.stv-main');
 const bg = () => getComputedStyle(side).backgroundColor;
 document.documentElement.dataset.theme = 'light';
 const light = bg();
 document.documentElement.dataset.theme = 'dark';
 check(bg() !== light, 'the list is ' + light + ' in light and dark');
 delete document.documentElement.dataset.theme;
 const a = side.getBoundingClientRect(), b = main.getBoundingClientRect();
 if (innerWidth <= 820) check(a.bottom <= b.top + 1 && Math.abs(a.width - b.width) < 2, 'at ' + innerWidth + 'px the list is beside the entries');
 else check(a.right <= b.left + 1 && Math.abs(a.top - b.top) < 2, 'at ' + innerWidth + 'px the list is not beside the entries');
 check(document.documentElement.scrollWidth <= innerWidth + 1 && main.scrollWidth <= main.clientWidth + 1, 'at ' + innerWidth + 'px the view is ' + main.scrollWidth + 'px wide');

 // Show on the line asks for the trace of the entry, and opens the Line.
 const traced = [];
 document.addEventListener('looprail-state-trace', e => traced.push(e.detail));
 click($('[data-act="trace"]', row('checked')));
 await until(() => document.body.dataset.mode === 'line', 'the Line');
 check(traced.length === 1 && traced[0].key === 'ticket@1[1]/checks@1/' && traced[0].entry === 'checked' && S.tracing().entry === 'checked', 'Show on the line asked for ' + JSON.stringify(traced));
 S.trace(null, '');

 // A reload of the address of run 1 shows the same run and values.
 history.back();
 await until(() => document.body.dataset.mode === 'state' && $('.stv-pick button[aria-pressed="true"]'), 'Back to the State view');
 sessionStorage.setItem('stv-reload', JSON.stringify({ values: $$('.stv-row').map(r => r.dataset.entry + '=' + $('.stv-val', r).textContent).join() }));
 location.reload();
});
