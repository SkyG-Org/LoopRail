// live-state-render.js checks that the page looprail render writes for
// state.toml draws its [state] as the live page draws a run's that changed
// none of it yet. It runs after live-prelude.js, for its helpers, on:
//
//   - the Expert page run --web serves for state.toml, given only the
//     run's design, with no state view yet, and the views part the
//     Simple page's changes draw for it;
//   - the page looprail render writes for state.toml, or with ?page=folder
//     for a folder that holds it, the looprails it runs and ship.toml.
//
// Both show the same chips on the stops of the Line and of the line inside
// ticket, an Its state button on each looprail stop whose looprail keeps
// state, the State entry of the selector after Setup, the State view of the run with each
// entry at its default and never changed, a History that holds the
// default alone, and Show on the line tracing an entry no step wrote. The
// render page also lists the looprails ticket and checks run with their
// own state, opens ticket's from its Its state button, draws the chips of
// the steps a stop shows in place, opens no stop's details from a chip, and
// on a folder offers State only on a looprail that keeps state.
document.addEventListener('DOMContentLoaded', async function () {
 const S = looprail.state, live = !!looprail.live, folder = new URLSearchParams(location.search).get('page') === 'folder';
 const id = folder ? 'state' : 'overview';
 const stop = path => $(`.railhost .rl-item[data-path="${path}"]`);
 const chips = path => $$(':scope > .rl-row .lsl-chips .lst-chip', stop(path)).map(b => b.dataset.kind + ':' + b.textContent);
 const said = path => chips(path).join();
 const link = () => live ? $('header.top .pageswitch a[data-to="state"]') : $$('.top > .pageswitch[data-view]').filter(n => n.dataset.view === id).map(n => $('a[data-to="state"]', n))[0];
 const row = name => $('.stv-row[data-entry="' + name + '"]');
 const title = () => ($('.stv-title') || { textContent: '' }).textContent;
 const names = () => $$('.stv-line').map(b => b.querySelector('.stv-line-n').textContent);
 const values = () => $$('.stv-row').map(r => r.dataset.entry + '=' + $('.stv-val', r).textContent).join();

 if (folder) {
  // A looprail of the folder with no state offers no State view.
  location.hash = '#ship~line';
  await until(() => document.body.dataset.rail === 'on' && $('.railhost .rl-item'), 'the Line of ship');
  check(!S.any() && !$('.lsl-chips, .lsl-open'), 'ship shows state');
  check(!$$('.pageswitch[data-view="ship"] a[data-to="state"]').length, 'ship has a State entry');
  location.hash = '#ship~state';
  await until(() => location.hash === '#ship~state' && document.body.dataset.mode === 'line', 'the Line, for a looprail with no state');
  location.hash = '#state~line';
 }
 await until(() => document.body.dataset.rail === 'on' && stop('plan') && chips('ticket').length, 'the Line with its chips');

 // The stops show what each step references, and ticket what its
 // looprail hands back from its state.
 check(S.any(), 'state.toml declares no state');
 check(said('plan') === '' && said('merge') === '', 'a step that writes the state has ' + said('plan') + ' | ' + said('merge'));
 check(said('ticket') === 'read:open_tickets,back:errors,back:passes,back:pr_url', 'ticket has ' + said('ticket'));
 check(said('report') === 'read:merged' && said('done') === 'read:phase,file:state file', 'the gates have ' + said('report') + ' | ' + said('done'));
 check($(':scope > .rl-row .lsl-chips', stop('ticket')).previousElementSibling.matches('.rl-ds'), 'the chips are not after the description');
 check($(':scope > .rl-row .lsl-open', stop('ticket')) && !$(':scope > .rl-row .lsl-open', stop('plan')), 'the Its state buttons are on the wrong stops');
 check(!$('.rl-r.is-rail, .lsl-pip'), 'a run that has not started shows rows or pips');

 if (!live) {
  // A chip traces its entry and opens no details; Show here draws the
  // chips of the steps inside.
  const ticket = $(':scope > .rl-row', stop('ticket'));
  click($$('.lst-chip', ticket).filter(b => b.textContent === 'errors')[0]);
  await until(() => S.tracing() && S.tracing().entry === 'errors', 'the trace of errors');
  check(!ticket.classList.contains('is-open') && !$('.rl-det'), 'a chip opened the details of ticket');
  click($('.lsl-bar-clear'));
  await until(() => !S.tracing(), 'Clear');
  const here = $(':scope > .rl-row .rl-act[data-act="here"]', stop('ticket'));
  if (here) {
   click(here);
   await until(() => chips('ticket/fix').length, 'the chips of the steps shown in place');
   check(said('ticket/fix') === 'read:mode,read:passes' && said('ticket/checks') === 'back:failures', 'in place, fix has ' + said('ticket/fix') + ' and checks ' + said('ticket/checks'));
   click(here);
  }
 }

 // The line inside ticket.
 click($(':scope > .rl-row .rl-act[data-act="in"]', stop('ticket')));
 await until(() => stop('ticket/pass') && chips('ticket/pass').length, 'the line of single-ticket');
 check(said('ticket/pass') === 'read:passes' && said('ticket/fix') === 'read:mode,read:passes' && said('ticket/pr') === 'read:passes', 'the inner steps have ' + said('ticket/pass') + ' | ' + said('ticket/fix') + ' | ' + said('ticket/pr'));
 check(said('ticket/code') === 'read:mode' && said('ticket/clean') === 'file:state file', 'code and clean have ' + said('ticket/code') + ' | ' + said('ticket/clean'));
 check(said('ticket/checks') === 'back:failures' && said('ticket/collect') === 'back:checks.failures', 'checks and collect have ' + said('ticket/checks') + ' | ' + said('ticket/collect'));
 check($(':scope > .rl-row .lsl-open', stop('ticket/checks')), 'checks has no Its state');
 click($('.rl-back'));
 await until(() => stop('plan'), 'the main line again');

 // The State view of the run: each entry at its default, never changed.
 if (live) await sendParts({ views: window.testViews.split('987654').join('0') });
 check(link() && link().previousElementSibling.dataset.to === 'setup' && link().textContent === 'State0', 'the State entry is ' + (link() || {}).outerHTML);
 click(link());
 await until(() => document.body.dataset.mode === 'state' && title() === 'State of ship-tickets', 'the State view of the run');
 check(link().getAttribute('aria-current') === 'page' && link().getAttribute('aria-label') === 'State, 0 changes', 'the link says ' + link().getAttribute('aria-label'));
 check($('.stv-crumb').textContent === 'ship-tickets' && /Declared by state\.toml, it is kept for the whole run\./.test($('.stv-lead').textContent), 'the head says ' + $('.stv-head').textContent);
 check(values() === 'phase=planbuildmergedone,merged=0,open_tickets=empty list,blocked=false,summary=empty', 'the run holds ' + values());
 check($$('.lst-enum .is-on', row('phase')).map(e => e.textContent).join() === 'plan', 'phase is not at plan');
 check($('.stv-type', row('open_tickets')).textContent === 'array' && $('.stv-ds', row('open_tickets')).textContent === 'The tickets not yet merged.', 'open_tickets shows ' + row('open_tickets').textContent);
 check($$('.stv-row').every(r => $('.stv-default', r) && $('.stv-never', r).textContent === 'Never changed'), 'an entry does not say default and Never changed');
 check($('.stv-touch', row('phase')).textContent === 'Referenced bydone' && $('.stv-touch', row('open_tickets')).textContent === 'Referenced byticket and done (the whole state file)', 'phase and open_tickets are touched by ' + $('.stv-touch', row('phase')).textContent + ' | ' + $('.stv-touch', row('open_tickets')).textContent);
 click($('[data-act="history"]', row('merged')));
 await until(() => { const h = row('merged').nextElementSibling; return h && h.matches('.stv-hist') && $('.stv-story', h); }, 'the History of merged');
 const story = $$('.stv-story tbody tr', row('merged').nextElementSibling);
 check(story.length === 1 && story[0].matches('.stv-start') && story[0].textContent === 'startdefault0', 'the History of merged holds ' + story.map(r => r.textContent).join(' | '));
 check($('.stv-never', row('merged').nextElementSibling).textContent === 'No step changed it.', 'the History does not say no step changed it');

 if (!live) {
  // Each looprail ticket and checks run keeps a state of its own.
  check(names().join() === 'ship-tickets,ticket,checks', 'the runs with state are ' + names().join());
  check(/state-ticket\.toml · 0 changes/.test($$('.stv-line')[1].textContent) && $$('.stv-line')[2].style.getPropertyValue('--depth') === '2', 'the lines say ' + $$('.stv-line').map(b => b.textContent).join(' | '));
 }

 // Show on the line traces an entry no step wrote.
 click($('[data-act="trace"]', row('open_tickets')));
 await until(() => document.body.dataset.mode === 'line' && location.hash === '#' + id + '~line' && S.tracing(), 'the trace on the Line');
 const bar = $('.railhost .lsl-bar');
 check(bar && !bar.hidden && /written by no step yet, referenced by ticket, done reads the whole state/.test(bar.textContent), 'the bar says ' + (bar && bar.textContent));
 check(stop('ticket').classList.contains('lsl-hit') && !stop('plan').classList.contains('lsl-hit'), 'the trace lights the wrong stops');
 click($('.lsl-bar-clear'));
 await until(() => !S.tracing() && bar.hidden, 'Clear');

 if (!live) {
  // ticket's Its state opens the state its own looprail keeps.
  click($(':scope > .rl-row .lsl-open', stop('ticket')));
  await until(() => document.body.dataset.mode === 'state' && title() === 'State of ticket', 'the State of ticket');
  check(location.hash === '#' + id + '~state~' + encodeURIComponent('ticket/'), 'Its state opens ' + location.hash);
  check($('.stv-crumb').textContent === 'ship-tickets › ticket' && /Declared by state-ticket\.toml: this run has its own copy, reads none of ship-tickets's, and hands back errors, passes and pr_url through its \[outputs\]\./.test($('.stv-lead').textContent), 'the head says ' + $('.stv-head').textContent);
  check(values() === 'mode=quickdeep,passes=0,errors=empty list,ci_green=false,pr_url=empty', 'ticket holds ' + values());
  check($('.stv-touch', row('errors')).textContent === 'Referenced byclean (the whole state file)Handed back asoutputs.errors', 'errors is touched by ' + $('.stv-touch', row('errors')).textContent);
  click($$('.stv-line').filter(b => b.querySelector('.stv-line-n').textContent === 'checks')[0]);
  await until(() => title() === 'State of checks', 'the State of checks');
  check(values() === 'failures=empty list,checked=0' && $('.stv-crumb').textContent === 'ship-tickets › ticket › checks', 'checks holds ' + values());
 }
 pass();
});
