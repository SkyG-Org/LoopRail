// live-state.js checks what live.js and live-state.js make of a run's
// state, with nothing of it drawn on the page. On the live page of a
// looprail that declares no state, looprail.state says so and holds no
// run, and no element of its own shows. On state.toml, fed
// live-state-run.js: what each run declares and hands back; what a step
// that has not run references, with no writers; the state views a
// snapshot brings, a state message that changes one and one that starts
// one, each telling the listener once; the tree of the runs, each item by
// its label and the checks that ran twice as two runs; what a step wrote
// and one run of it changed; the history of an entry, folded from its
// default and kept apart for the two runs of checks; what a run of a step
// saw at its start; a value drawn by its type and a chip, its trace and
// the address that opens the State view; and a reconnect's snapshot,
// which replaces what was held. The State view the address opens draws
// values of its own, which live-state-view.js checks, so they are not
// counted here.
// json is a value of the run's state as these checks read it, which
// live-state.js holds as unknown: JSON of any shape, so it stays any.
/** @type {(v: unknown) => any} */
const json = v => v;

document.addEventListener('DOMContentLoaded', async function () {
 const L = looprail.live, S = looprail.state, run = window.testStateRun;
 check(L && typeof L.states === 'function' && typeof L.onState === 'function' && S, 'live.js offers no states or onState, or live-state.js is missing');
 await until(() => L.design() && document.body.dataset.rail === 'on', 'the Line view');
 const ours = () => $$('[class*="lst-"]').filter(e => !e.closest('.stview'));

 if (!run) {
  check(!S.any(), 'a looprail with no state says it declares some');
  check(S.declared('') === null && S.tree().length === 0, 'a looprail with no state has ' + S.tree().length + ' runs with state');
  await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, requests: [], steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'running', loops: 1 }] });
  check(L.states().length === 0 && S.views().length === 0, 'a run with no state holds state views');
  check(ours().length === 0, 'the page shows ' + ours().length + ' elements of the state');
  pass();
  return;
 }

 // What the design says, before any step ran.
 check(S.any(), 'state.toml declares no state');
 const names = run => (S.declared(run) || { state: [] }).state.map(e => e.name).join();
 check(names('') === 'phase,merged,open_tickets,blocked,summary', 'the run declares ' + names(''));
 check(names('ticket@1[1]/') === 'mode,passes,errors,ci_green,pr_url' && S.declared('ticket[1]/').looprail === 'single-ticket', 'a ticket declares ' + names('ticket@1[1]/'));
 check(JSON.stringify(S.declared('ticket').outputs) === '{"errors":"errors","passes":"passes","pr_url":"pr_url"}', 'a ticket hands back ' + JSON.stringify(S.declared('ticket').outputs));
 check(names('ticket@1[0]/checks@1/') === 'failures,checked' && S.declared('ticket/checks').outputs.failures === 'failures', 'the checks declare ' + names('ticket/checks'));
 check(JSON.stringify(S.initial(S.entry('', 'phase'))) === '"plan"' && JSON.stringify(S.initial(S.entry('', 'open_tickets'))) === '[]' && S.initial(S.entry('', 'blocked')) === false && S.initial(S.entry('', 'merged')) === 0, 'the defaults are wrong');
 let fix = S.step('ticket/fix');
 check(fix.refs.join() === 'mode,passes' && fix.wrote.length === 0 && !fix.file && fix.run === 'ticket', 'a fix that has not run gives ' + JSON.stringify(fix));
 check(S.step('ticket/clean').file && S.step('done').file && S.step('done').refs.join() === 'phase', 'the gates read no state file');
 const takes = S.step('ticket/collect').takes;
 check(takes.length === 1 && takes[0].step === 'ticket/checks' && takes[0].output === 'failures' && takes[0].entry === 'failures' && takes[0].looprail === 'checks', 'collect takes ' + JSON.stringify(takes));
 check(S.step('ticket/checks').back.map(b => b.output + '=' + b.entry).join() === 'failures=failures', 'checks hands back ' + JSON.stringify(S.step('ticket/checks').back));
 check(S.step('nope') === null, 'a step the design lacks has state');
 check(S.tree().length === 1 && S.tree()[0].name === 'ship-tickets' && S.tree()[0].changes === 0 && S.tree()[0].children.length === 0, 'before any view the tree is ' + JSON.stringify(S.tree().map(n => n.name)));
 check(S.values('').phase === 'plan' && S.values('ticket@1[0]/').mode === 'quick', 'before any view the values are not the defaults');

 // A snapshot brings every view but the last checks, and the run's
 // before the merge.
 const heard = [];
 S.onChange((v, fresh) => heard.push(v.key + (fresh ? '+' : '~')));
 const later = 'ticket@1[2]/checks@1/';
 const states = run.states.filter(s => s.key !== later).map(s => s.key === '' ? run.view('', 9.9) : s);
 window.searchRecords = run.records;
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship-tickets' }, requests: [], steps: run.steps, states });
 check(heard.length === states.length && heard.every(h => h.endsWith('+')), 'the snapshot told ' + heard.join());
 check(L.states().length === 7 && L.state('ticket@1[1]/').values.passes === 2, 'live.js holds ' + L.states().map(s => s.key).join());
 check(S.values('').phase === 'build' && S.values('ticket@1[1]/').mode === 'deep' && json(S.values('ticket@1[1]/checks@1/').failures).length === 2, 'the values are ' + JSON.stringify(S.values('ticket@1[1]/')));

 // A state message changes the run's state, and another starts the last
 // checks: each tells the listener once.
 heard.length = 0;
 await send({ type: 'state', state: run.view('') });
 check(heard.join() === '~', 'a change told ' + heard.join());
 check(S.values('').phase === 'merge' && S.values('').merged === 1 && S.view('').changes === 5, 'after the change the run holds ' + JSON.stringify(S.values('')));
 await send({ type: 'state', state: run.states.filter(s => s.key === later)[0] });
 check(heard.join() === '~,' + later + '+', 'a new run told ' + heard.join());
 check(S.values(later).checked === 1, 'the new run holds ' + JSON.stringify(S.values(later)));

 // The tree: the run, each ticket by its label with its checks, and the
 // checks of 415 as two runs.
 const tree = S.tree(), top = tree[0];
 check(tree.length === 1 && top.key === '' && top.name === 'ship-tickets' && top.changes === 5 && top.looprail === 'ship-tickets', 'the tree starts with ' + JSON.stringify(tree.map(n => n.name)));
 check(top.children.map(n => n.name).join() === 'ticket · 412,ticket · 415,ticket · 419', 'the tickets are ' + top.children.map(n => n.name).join());
 const t415 = top.children[1];
 check(t415.key === 'ticket@1[1]/' && t415.prefix === 'ticket[1]/' && t415.item === 1 && t415.label === '415' && t415.looprail === 'single-ticket' && t415.file.endsWith('state-ticket.toml') && t415.depth === 1 && t415.runs.length === 0 && t415.parent === top,
  'ticket 415 is ' + JSON.stringify({ key: t415.key, label: t415.label, file: t415.file, depth: t415.depth }));
 check(top.children[0].children.map(n => n.key).join() === 'ticket@1[0]/checks@1/' && top.children[0].children[0].runs.length === 0 && top.children[0].children[0].name === 'checks', 'ticket 412 runs ' + top.children[0].children.map(n => n.key).join());
 const checks = t415.children;
 check(checks.map(n => n.name + '@' + n.loop).join() === 'checks@1,checks@2' && checks.every(n => n.runs.length === 2 && n.runs[0] === checks[0] && n.runs[1] === checks[1]),
  'ticket 415 runs ' + checks.map(n => n.key + ' with ' + n.runs.length + ' runs').join());
 check(checks[0].changes === 3 && checks[1].changes === 2 && checks[1].prefix === 'ticket[1]/checks/' && checks[1].depth === 2, 'the two checks changed ' + checks.map(n => n.changes).join());
 check(S.node(later).name === 'checks' && S.node(later).parent.name === 'ticket · 419' && S.node('nope') === null, 'the node of the last checks is wrong');

 // What each step was seen to write, and what one run of it changed.
 fix = S.step('ticket/fix');
 check(fix.refs.join() === 'mode,passes' && fix.wrote.join() === 'mode,errors', 'fix wrote ' + fix.wrote.join());
 check(S.step('ticket/checks/lint').wrote.join() === 'failures' && S.wrote('ticket/checks/lint', 'ticket@1[0]/checks@1/').length === 0, 'lint wrote ' + S.step('ticket/checks/lint').wrote.join());
 check(S.wrote('plan').join() === 'phase,open_tickets' && S.wrote('merge').join() === 'phase,merged,open_tickets', 'plan wrote ' + S.wrote('plan').join());
 check(JSON.stringify(S.made('ticket[1]/collect', 1, 0)) === '{"errors":1}' && JSON.stringify(S.made('ticket[1]/collect', 2, 0)) === '{"errors":1}' && S.made('ticket[1]/collect', 2, 1) === null, 'collect made ' + JSON.stringify(S.made('ticket[1]/collect', 1, 0)));
 check(JSON.stringify(S.made('ticket[1]/fix', 1)) === '{"mode":1,"errors":1}' && JSON.stringify(S.made('ticket[1]/fix', 2)) === '{"errors":1}', 'fix made ' + JSON.stringify(S.made('ticket[1]/fix', 1)));
 check(S.keyOf('ticket[1]/checks/lint') === 'ticket@1[1]/checks@2/' && S.keyOf('ticket@1[1]/checks@1/lint') === 'ticket@1[1]/checks@1/' && S.keyOf('plan') === '', 'lint runs in ' + S.keyOf('ticket[1]/checks/lint'));
 check(JSON.stringify(S.made('ticket[1]/checks/lint', 1)) === '{"failures":1}' && JSON.stringify(S.made('ticket@1[1]/checks@1/lint', 1)) === '{"failures":2}', 'the two lints made ' + JSON.stringify(S.made('ticket[1]/checks/lint', 1)));
 const touch = S.touches('ticket@1[1]/', 'errors');
 check(touch.wrote.join() === 'ticket/pass,ticket/collect,ticket/fix' && touch.file.join() === 'ticket/clean' && touch.back.join() === 'errors' && touch.refs.length === 0, 'errors is touched by ' + JSON.stringify(touch));
 const fails = S.touches('ticket/checks', 'failures');
 check(fails.wrote.join() === 'ticket/checks/lint' && fails.back.join() === 'failures' && fails.takes.join() === 'ticket/collect', 'failures is touched by ' + JSON.stringify(fails));

 // The history of an entry folds set and append from its default, and
 // keeps the two runs of checks apart.
 let h = await S.history('ticket@1[1]/', 'errors');
 check(h.status === 200 && JSON.stringify(h.start) === '[]', 'the history of errors read ' + JSON.stringify(h));
 check(h.changes.map(c => c.op + ':' + c.step + ':' + c.loop + ':' + c.item + ':' + json(c.after).length).join() ===
  'set:ticket[1]/pass:1:null:0,append:ticket[1]/collect:1:0:1,append:ticket[1]/collect:1:1:2,set:ticket[1]/fix:1:null:1,set:ticket[1]/pass:2:null:0,append:ticket[1]/collect:2:0:1,set:ticket[1]/fix:2:null:0',
  'errors changed ' + h.changes.map(c => c.op + ':' + c.step + ':' + c.loop + ':' + c.item + ':' + json(c.after).length).join());
 check(json(h.changes[2].before).length === 1 && json(h.changes[2].after)[1].file === 'invoice.go' && h.changes.every(c => c.at && c.id), 'an append folded ' + JSON.stringify(h.changes[2]));
 h = await S.history('ticket@1[1]/checks@1/', 'failures');
 const h2 = await S.history('ticket@1[1]/checks@2/', 'failures');
 check(h.changes.length === 2 && json(h.changes[1].after).length === 2 && h2.changes.length === 1 && json(h2.changes[0].before).length === 0 && json(h2.changes[0].after).length === 1,
  'the two checks hold ' + h.changes.length + ' and ' + h2.changes.length + ' changes of failures');
 h = await S.history('', 'phase');
 check(h.changes.map(c => c.before + '>' + c.after).join() === 'plan>build,build>merge', 'phase went ' + h.changes.map(c => c.before + '>' + c.after).join());
 check((await S.history('ticket@1[0]/', 'mode')).changes.length === 0, 'mode of 412 changed');

 // What a run of a step saw at its start.
 const fixView = L.step('ticket[1]/fix');
 let seen = await S.saw(fixView);
 check(seen.status === 200 && seen.state.mode === 'deep' && json(seen.state.errors).length === 1, 'fix saw ' + JSON.stringify(seen));
 seen = await S.saw(fixView.attempts[0]);
 check(seen.status === 200 && seen.state.mode === 'quick' && json(seen.state.errors).length === 2, 'the first fix saw ' + JSON.stringify(seen));
 seen = await S.saw(L.step('ticket[1]/collect').items[0]);
 check(seen.status === 200 && seen.state.passes === 2 && json(seen.state.errors).length === 0, 'the item of collect saw ' + JSON.stringify(seen));
 seen = await S.saw('steps/gone/state.json');
 check(seen.status === 404 && seen.state === null && seen.error, 'a pointer no step named gave ' + JSON.stringify(seen));
 seen = await S.saw(L.step('ticket'));
 check(seen.status === 0 && seen.state === null, 'a view with no start state gave ' + JSON.stringify(seen));

 // The pieces the three scripts draw, which this script puts on the page
 // itself to look at.
 const box = document.createElement('div');
 document.body.append(box);
 const phase = S.value('merge', S.entry('', 'phase'));
 check(phase.matches('.lst-enum') && $$('span', phase).length === 4 && $$('.is-on', phase).map(e => e.textContent).join() === 'merge', 'the enum lights ' + phase.outerHTML);
 const ci = S.value(true, S.entry('ticket/', 'ci_green')), off = S.value(false, S.entry('ticket/', 'ci_green'));
 check(ci.matches('.lst-bool.is-on') && $('.lst-sw', ci) && ci.textContent === 'true' && !off.matches('.is-on') && off.textContent === 'false', 'the bool is ' + ci.outerHTML);
 check(S.value(2, S.entry('ticket/', 'passes')).matches('.lst-num') && S.value(2, S.entry('ticket/', 'passes')).textContent === '2', 'the number is wrong');
 check(S.value([1, 2], S.entry('ticket/', 'errors')).textContent === '2 items: 1, 2' && S.value([1], S.entry('ticket/', 'errors')).textContent === '1 item: 1', 'the list is wrong');
 const longList = S.value(Array.from({ length: 30 }, (_, i) => 'error number ' + i), S.entry('ticket/', 'errors'));
 check(longList.matches('button.jv-chip') && longList.textContent.startsWith('30 items: error number 0, ') && longList.textContent.length <= 80, 'the long list is ' + longList.outerHTML);
 check(S.value([], S.entry('ticket/', 'errors')).matches('.jv-line') && S.value([], S.entry('ticket/', 'errors')).textContent === 'empty list', 'the empty list is wrong');
 check(S.value('', S.entry('', 'summary')).textContent === 'empty' && S.value('All merged', S.entry('', 'summary')).textContent === 'All merged', 'the string is wrong');
 const url = S.value('https://github.com/acme/billing/pull/412', S.entry('ticket/', 'pr_url'));
 check(url.tagName === 'A' && url.getAttribute('href') === 'https://github.com/acme/billing/pull/412' && url.getAttribute('rel') === 'noreferrer', 'the URL is ' + url.outerHTML);
 check(S.words([], S.entry('ticket/', 'errors')) === 'empty list' && S.words('', null) === 'empty' && S.words(3, null) === '3', 'the words are wrong');
 // A secret that is set shows the mask; an empty one says it is not set.
 const token = { name: 'api_token', schema: { type: 'string' } };
 check(S.value('abc', token).textContent === '••••' && S.whole('abc', token).textContent === '••••' && S.words('abc', token) === '••••', 'a set secret shows ' + S.value('abc', token).outerHTML);
 check(['', null].every(v => S.value(v, token).textContent === 'not set' && S.whole(v, token).textContent === 'not set' && S.words(v, token) === 'not set'), 'an empty secret shows ' + S.value('', token).outerHTML + ' and ' + S.whole(null, token).outerHTML);
 box.append(phase, ci, url);
 const traces = [];
 document.addEventListener('looprail-state-trace', e => traces.push(e.detail));
 const write = S.chip({ kind: 'write', entry: 'errors', key: 'ticket/' });
 const read = S.chip({ kind: 'read', entry: 'errors', key: 'ticket@1[1]/', label: 'errors' });
 const file = S.chip({ kind: 'file', key: 'ticket/' });
 const back = S.chip({ kind: 'back', entry: 'errors', key: 'ticket/', label: 'errors' });
 box.append(write, read, file, back);
 check([write, read, file, back].every(b => b.tagName === 'BUTTON' && b.type === 'button' && b.tabIndex === 0 && $('svg', b) && b.title), 'a chip is no focusable button');
 check(write.matches('.lst-chip-write') && file.textContent === 'state file' && !file.hasAttribute('aria-pressed') && write.getAttribute('aria-pressed') === 'false', 'the chips are ' + box.innerHTML);
 check(getComputedStyle(write).cursor === 'pointer' && getComputedStyle(file).borderTopStyle === 'dashed', 'live-state.css does not style the chips');
 click(write);
 check(traces.length === 1 && traces[0].entry === 'errors' && traces[0].path === 'ticket' && traces[0].touches.file.join() === 'ticket/clean', 'the chip asked for ' + JSON.stringify(traces));
 check(S.tracing().entry === 'errors' && [write, read, back].every(b => b.getAttribute('aria-pressed') === 'true' && b.matches('.is-on')), 'the chips of the entry traced are not pressed');
 click(read);
 check(traces.length === 2 && traces[1] === null && S.tracing() === null && write.getAttribute('aria-pressed') === 'false', 'a pressed chip did not clear the trace');
 read.addEventListener('click', e => e.preventDefault(), { once: true });
 click(read);
 check(traces.length === 2, 'a chip whose click was prevented asked for a trace');
 S.trace('', 'phase');
 check(traces[2].key === '' && traces[2].touches.refs.join() === 'done' && write.getAttribute('aria-pressed') === 'false', 'a trace of phase asked ' + JSON.stringify(traces[2]));
 S.trace(null, '');

 // Opening the State view at a run and entry.
 const opened = [];
 document.addEventListener('looprail-state-open', e => opened.push(e.detail));
 S.open('ticket@1[1]/checks@2/', 'failures');
 check(location.hash === '#overview~state~' + encodeURIComponent('ticket@1[1]/checks@2/'), 'the address is ' + location.hash);
 check(opened.length === 1 && opened[0].key === 'ticket@1[1]/checks@2/' && opened[0].entry === 'failures', 'opening told ' + JSON.stringify(opened));
 const at = S.target();
 check(at && at.key === 'ticket@1[1]/checks@2/' && at.entry === 'failures', 'the address opens ' + JSON.stringify(at));
 box.remove();

 // A reconnect's snapshot replaces what was held.
 heard.length = 0;
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship-tickets' }, requests: [], steps: run.steps, states: run.states.filter(s => s.key === '' || s.key.startsWith('ticket@1[0]/')) });
 check(L.states().map(s => s.key).join() === ',ticket@1[0]/,ticket@1[0]/checks@1/' && S.view('ticket@1[1]/') === null, 'after a reconnect live.js holds ' + L.states().map(s => s.key).join());
 check(heard.length === 0, 'a snapshot of the views held told ' + heard.join());
 check(S.tree()[0].children.map(n => n.name).join() === 'ticket · 412', 'after a reconnect the tree is ' + S.tree()[0].children.map(n => n.name).join());
 // The Line's chips are live-state-line.js's, which testdata/live-state-line.js checks.
 const drawn = ours().filter(e => !e.closest('.railhost'));
 check(drawn.length === 0, 'the page shows ' + drawn.length + ' elements of the state it drew itself');
 pass();
});
