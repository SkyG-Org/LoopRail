// live-state-io.js checks the State part of In and out, which
// live-state-io.js draws. On a looprail that declares no state, no In and
// out shows one. On state.toml, fed live-state-run.js: each run of fix
// with what it saw at its start and what it changed, the first before of
// each entry what it saw; the same for fix as an agent step, with
// ?agent in the address; an item of a for_each shell step; a start state
// whose file is gone; a run that changes while its part is open; ticket
// and one of its items with the outputs its looprail hands back from its
// state, that state, and Open in State; the keyboard, both themes and no
// overflow. On the run status --web serves of the recorded state run, from
// window.statusFed: fix of ticket 415 with its three runs, no run of any
// step of it disagreeing with its first change, and ticket and its items.
// The prelude comes first, and for state.toml testdata/live-state-run.js.
// agent says fix is an agent step, from the design on.
const agent = new URLSearchParams(location.search).has('agent');
(function () {
 if (!agent || !window.testDesign) return;
 window.testDesign.steps.forEach(s => { if (s.step === 'ticket/fix') s.kind = 'agent'; });
 (window.testStateRun.steps || []).forEach(s => { if (s.path === 'ticket/fix') s.kind = 'agent'; });
})();

document.addEventListener('DOMContentLoaded', async function () {
 const L = looprail.live, IO = looprail.io, run = window.testStateRun, fed = window.statusFed;
 check(L && IO && looprail.state, 'live.js, live-io.js or live-state.js is missing');
 await until(() => L.design() && document.body.dataset.rail === 'on', 'the Line view');

 const shown = () => $('.lio-ov:not([hidden]) .lio-body');
 const part = () => { const b = shown(); return b && $('.lio-stpart .lio-state', b); };
 const ready = () => !!part() && !/Reading/.test(part().textContent);
 const btn = key => $$('.railhost .line [data-io]').filter(b => b.dataset.io === key)[0];
 const open = async key => {
  IO.close(false);
  await until(() => btn(key), 'the In and out button ' + key);
  click(btn(key));
  await until(() => shown(), 'the modal of ' + key);
 };
 const tog = async key => {
  await until(() => $(`.railhost .line [data-tog="${key}"]`), 'the toggle ' + key);
  const t = $(`.railhost .line [data-tog="${key}"]`);
  if (t.dataset.on !== '1') click(t);
  await until(() => { const n = $(`.railhost .line [data-tog="${key}"]`); return n && n.dataset.on === '1'; }, key + ' open');
 };
 // into opens the line of the run of ticket's item i.
 const into = async i => {
  await until(() => $('.railhost .line [data-tog="r|ticket"]') || $(`.railhost .line [data-tog="x|ticket[${i}]/"]`), 'the rows of ticket');
  if ($('.railhost .line [data-tog="r|ticket"]')) await tog('r|ticket');
  await tog(`x|ticket[${i}]/`);
 };
 // count is a value's line with a list said by its size alone, as
 // "3 items" for "3 items: a, b, …".
 const count = t => t.replace(/^(\d+ items?|empty list): [\s\S]*$/, '$1');
 // said is a value as its words, as a change's before and after say it.
 const said = dd => {
  const v = dd.firstElementChild;
  if (v.matches('.lst-enum')) { const on = $('.is-on', v); return on ? on.textContent : 'empty'; }
  if (v.matches('.lst-bool')) return v.matches('.is-on') ? 'true' : 'false';
  return count(v.textContent);
 };
 // runs reads the runs of a step's part: its title, what it saw by entry,
 // and its changes.
 const runs = () => $$('.lio-st-run', part()).map(r => {
  const saw = {};
  $$('.lio-st-saw dd', r).forEach(dd => { saw[dd.dataset.entry] = said(dd); });
  const sub = $(':scope > .lv-sub', r);
  return {
   title: sub ? sub.textContent : '', saw, gone: !!$('.lio-st-saw .lio-st-gone', r), text: r.textContent,
   did: $$('.lio-st-chg > li', r).map(li => ({ entry: li.dataset.entry, op: $('.lio-st-op', li).textContent, was: count($('.lio-st-was', li).textContent), now: count($('.lio-st-now', li).textContent), text: li.textContent }))
  };
 });
 // agree says no run saw at its start other than the before of its first
 // change of an entry.
 const agree = (rs, what) => rs.forEach(r => {
  const first = {};
  r.did.forEach(c => { if (!(c.entry in first)) first[c.entry] = c.was; });
  Object.keys(first).forEach(e => check(!(e in r.saw) || r.saw[e] === first[e], what + ' ' + r.title + ' saw ' + e + ' ' + r.saw[e] + ', and its first change starts from ' + first[e]));
 });
 const children = () => $$('.lio-st-child', part()).map(c => ({ key: c.dataset.key, title: ($(':scope > .lv-sub', c) || { textContent: '' }).textContent, head: $('.lio-st-h', c).textContent, vals: Object.fromEntries($$('dd', c).map(dd => [dd.getAttribute('data-entry'), said(dd)])), open: $('.lio-st-open', c) }));
 const lead = () => ($('.lio-st-lead', part()) || { textContent: '' }).textContent;

 if (!run && !fed) {
  // No state: In and out is as it was, with no State part.
  await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, requests: [], steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'running', loops: 1 }] });
  await open('io|code');
  check(!part() && $('.lio-stpart', shown()).childElementCount === 0 && !$('[class*="lio-st-"]'), 'a run with no state shows a State part');
  IO.close(false);
  pass();
  return;
 }

 if (fed) {
  window.searchRecords = fed.records;
  await send(fed.snapshot);
  await into(1);
  await open('io|ticket[1]/fix');
  await until(ready, 'the State part of fix');
  const rs = runs();
  check(rs.length === 3 && rs.map(r => r.title).join() === 'Run 1,Run 2,Run 3', 'fix of 415 shows the runs ' + JSON.stringify(rs.map(r => r.title)));
  const last = rs[2];
  check(last.saw.errors === '1 item' && last.saw.mode === 'deep', 'run 3 of fix saw ' + JSON.stringify(last.saw));
  check(last.did.length === 1 && last.did[0].entry === 'errors' && last.did[0].op === 'set' && last.did[0].was === '1 item' && last.did[0].now === 'empty list', 'run 3 of fix changed ' + JSON.stringify(last.did));
  agree(rs, 'fix');
  // Every step of ticket 415's run agrees with what it saw.
  for (const name of ['code', 'pass', 'collect', 'clean', 'pr']) {
   await open('io|ticket[1]/' + name);
   await until(ready, 'the State part of ' + name);
   check(runs().length > 0 || /neither/.test(part().textContent), name + ' shows no run');
   agree(runs(), name);
  }
  await checkTicket(['412', '415', '419'], 'ticket@1[1]/');
  IO.close(false);
  pass();
  return;
 }

 // ---- state.toml, fed live-state-run.js
 window.searchRecords = run.records;
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship-tickets' }, requests: [], steps: run.steps, states: run.states.map(s => s.key === '' ? run.view('', 9.9) : s) });

 // The run's own plan: what it saw, and its two changes from the defaults.
 await open('io|plan');
 await until(ready, 'the State part of plan');
 let rs = runs();
 check($('.lio-stpart', shown()).previousElementSibling.matches('.lio-run') && $('h3', part()).textContent === 'State', 'the State part is not after what plan took and gave');
 check(rs.length === 1 && rs[0].title === '' && rs[0].saw.phase === 'plan' && rs[0].saw.open_tickets === 'empty list', 'plan saw ' + JSON.stringify(rs));
 check(rs[0].did.map(c => c.op + ' ' + c.entry + ' ' + c.was + '>' + c.now).join() === 'set open_tickets empty list>3 items,set phase plan>build', 'plan changed ' + JSON.stringify(rs[0].did));
 check(rs[0].did[0].text.includes('+ {"id":"412","title":"Retry the billing webhook on a timeout"}'), 'the change of open_tickets lists no item it added: ' + rs[0].did[0].text);

 // fix of ticket 415, a shell step or, with ?agent, an agent step.
 await into(1);
 await open('io|ticket[1]/fix');
 await until(ready, 'the State part of fix');
 check($('.lio-names .pill', shown().closest('.lio-sheet')).textContent.trim() === (agent ? 'agent' : 'shell'), 'fix is no ' + (agent ? 'agent' : 'shell') + ' step');
 rs = runs();
 check(rs.map(r => r.title).join() === 'Run 1,Run 2', 'fix shows the runs ' + rs.map(r => r.title).join());
 check(JSON.stringify(rs[0].saw) === '{"mode":"quick","passes":"1","errors":"2 items"}' && JSON.stringify(rs[1].saw) === '{"mode":"deep","passes":"2","errors":"1 item"}', 'fix saw ' + JSON.stringify(rs.map(r => r.saw)));
 check(rs[0].did.map(c => c.op + ' ' + c.entry + ' ' + c.was + '>' + c.now).join() === 'set mode quick>deep,set errors 2 items>1 item', 'run 1 of fix changed ' + JSON.stringify(rs[0].did));
 check(rs[1].did.map(c => c.op + ' ' + c.entry + ' ' + c.was + '>' + c.now).join() === 'set errors 1 item>empty list', 'run 2 of fix changed ' + JSON.stringify(rs[1].did));
 check(/− \{[^}]*webhook\.go[^}]*unused variable retries/.test(rs[0].did[1].text) && !/invoice.go/.test(rs[0].did[1].text.replace(/^[^−]*/, '')), 'the change of errors says ' + rs[0].did[1].text);
 agree(rs, 'fix');
 if (agent) { IO.close(false); pass(); return; }

 // An item of collect, a for_each shell step: the item's own run.
 await tog('r|ticket[1]/collect');
 await open('o|ticket[1]/collect|0');
 await until(ready, 'the State part of the item of collect');
 rs = runs();
 check(rs.length === 1 && /Run 2/.test(rs[0].title) && rs[0].saw.errors === 'empty list' && rs[0].did.map(c => c.op + ' ' + c.entry + ' ' + c.was + '>' + c.now).join() === 'append errors empty list>1 item', 'the item of collect shows ' + JSON.stringify(rs));

 // merge, whose start state is gone, says so, and shows its changes as
 // the run makes them while its part is open.
 const mergeAt = L.step('merge').start_state;
 delete window.testStates[mergeAt];
 await open('io|merge');
 await until(ready, 'the State part of merge');
 rs = runs();
 check(rs.length === 1 && rs[0].gone && /is gone/.test(rs[0].text) && rs[0].did.length === 0 && /Nothing/.test(rs[0].text), 'merge before its changes shows ' + JSON.stringify(rs));
 await send({ type: 'state', state: run.view('') });
 await until(() => ready() && runs()[0].did.length === 3, 'the changes of merge');
 rs = runs();
 check(rs[0].gone && rs[0].did.map(c => c.op + ' ' + c.entry + ' ' + c.was + '>' + c.now).join() === 'set phase build>merge,set merged 0>1,set open_tickets 3 items>2 items', 'merge changed ' + JSON.stringify(rs[0].did));

 await checkTicket(['412', '415', '419'], 'ticket@1[1]/');

 // The keyboard: Open in State keeps its focus as the part follows the
 // run, and Enter on it opens the State view.
 await open('o|ticket|1');
 await until(() => part() && $('.lio-st-open', part()), 'Open in State of 415');
 $('.lio-st-open', part()).focus();
 const t415 = run.view('ticket@1[1]/');
 await send({ type: 'state', state: Object.assign({}, t415, { changes: t415.changes + 1, values: Object.assign({}, t415.values, { ci_green: true }) }) });
 await until(() => children()[0] && children()[0].vals.ci_green === 'true', 'the state of 415 after a change');
 check(document.activeElement && document.activeElement.matches('.lio-st-open') && document.activeElement.getAttribute('data-key') === 'ticket@1[1]/', 'Open in State lost the focus as the part followed the run: ' + (document.activeElement && document.activeElement.outerHTML));
 check($('.lio-st-open', part()).tabIndex === 0 && $('.lio-st-open', part()).type === 'button', 'Open in State is no button');

 // Both themes keep the text readable, and the part never overflows.
 await open('io|ticket[1]/fix');
 await until(ready, 'the State part of fix again');
 contrast(part());
 await open('io|ticket');
 contrast(part());
 IO.close(false);
 pass();

 // checkTicket checks In and out of ticket and of the item at key: what
 // its looprail hands back from its state, the state of each run, and
 // Open in State.
 async function checkTicket(labels, key) {
  await open('io|ticket');
  await until(() => part(), 'the State part of ticket');
  check(/^It runs state-ticket\.toml, which keeps its own state, and hands back errors from state\.errors, passes from state\.passes and pr_url from state\.pr_url\.$/.test(lead()), 'ticket says ' + lead());
  let cs = children();
  check(cs.map(c => c.title).join() === labels.join() && cs.every(c => c.open && /Its state (when it ended|now)/.test(c.head)), 'ticket shows the runs ' + JSON.stringify(cs.map(c => c.title + ': ' + c.head)));
  const at = cs.filter(c => c.key === key)[0], want = looprail.state.values(key);
  check(at && at.vals.mode === want.mode && at.vals.passes === String(want.passes) && Object.keys(at.vals).join() === 'mode,passes,errors,ci_green,pr_url', 'ticket shows ' + JSON.stringify(at));
  const i = +/\[(\d+)\]\/$/.exec(key)[1];
  await open('o|ticket|' + i);
  await until(() => part(), 'the State part of the item');
  cs = children();
  check(/hands back errors from state\.errors/.test(lead()) && cs.length === 1 && cs[0].key === key && cs[0].title === '' && /Its state when it ended/.test(cs[0].head) && JSON.stringify(cs[0].vals) === JSON.stringify(at.vals), 'the item shows ' + JSON.stringify(cs));
  const opened = [];
  const hear = e => opened.push(e.detail);
  document.addEventListener('looprail-state-open', hear);
  cs[0].open.focus();
  click(cs[0].open);
  document.removeEventListener('looprail-state-open', hear);
  check(!shown() && opened.length === 1 && opened[0].key === key && location.hash.endsWith('~state~' + encodeURIComponent(key)), 'Open in State opened ' + JSON.stringify(opened) + ' at ' + location.hash);
  history.replaceState(null, '', location.pathname);
 }

 // contrast checks each text of the part in light and dark, at 4.5 to 1,
 // and that it is no wider than the modal.
 function contrast(root) {
  const rgba = c => { const n = (c.match(/-?[\d.]+(e-?\d+)?/g) || []).map(Number); return c.startsWith('color(') ? [n[0] * 255, n[1] * 255, n[2] * 255, n.length > 3 ? n[3] : 1] : [n[0], n[1], n[2], n.length > 3 ? n[3] : 1]; };
  const over = (top, under) => [0, 1, 2].map(i => top[i] * top[3] + under[i] * (1 - top[3]));
  const lum = c => { const f = v => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); }; return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]); };
  const background = (e, theme) => {
   const layers = [];
   for (let n = e; n && n.nodeType === 1; n = n.parentElement) { const c = rgba(getComputedStyle(n).backgroundColor); if (c[3] > 0) { layers.push(c); if (c[3] >= 1) break; } }
   let base = theme === 'dark' ? [0, 0, 0] : [255, 255, 255];
   for (let i = layers.length - 1; i >= 0; i--) base = over(layers[i], base);
   return base;
  };
  const was = document.documentElement.dataset.theme;
  // The buttons fade to a theme's colours, which the check does not wait
  // for.
  $$('.btn', root).forEach(b => { b.style.transition = 'none'; });
  for (const theme of ['light', 'dark']) {
   document.documentElement.dataset.theme = theme;
   let n = 0;
   [root].concat($$('*', root)).filter(e => [...e.childNodes].some(x => x.nodeType === 3 && x.textContent.trim())).forEach(e => {
    const st = getComputedStyle(e);
    if (st.display === 'none' || st.visibility === 'hidden') return;
    const bg = background(e, theme), fg = over(rgba(st.color), bg), a = lum(fg), b = lum(bg), ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    check(ratio >= 4.5, theme + ': ' + JSON.stringify(e.textContent.slice(0, 40)) + ' (' + e.className + ') has a contrast of ' + ratio.toFixed(2));
    n++;
   });
   check(n > 5, theme + ': the contrast checked ' + n + ' texts');
  }
  if (was) document.documentElement.dataset.theme = was; else delete document.documentElement.dataset.theme;
  const body = root.closest('.lio-body');
  check(body.scrollWidth <= body.clientWidth + 1 && $$('*', root).every(e => e.getBoundingClientRect().right <= body.getBoundingClientRect().right + 1), 'the State part is wider than the modal: ' + body.scrollWidth + ' > ' + body.clientWidth);
 }
});
