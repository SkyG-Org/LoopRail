// live-trail.js feeds the live page of rows.toml a faked run and
// checks the trail of live-trail.js and live-trail-episodes.js: nested
// episodes, one per step run, each header with its shape, name, crumbs,
// run, inputs, state and time, or the data layer's summary once settled;
// quiet ones folded, running and failed ones open, a for_each's quiet items
// one line with their count, a send-back a divider with run 1 kept and
// greyed, a failed output open and capped at twelve lines; every kind of
// row, a pair or block as one, and no step record a row; the rows of an
// episode not on the page fetched through search; the jump bar and the
// scope; follow-live paused by scrolling up, with the pill, and no reorder
// while paused; a click opening the node on the Line; a third view; the
// peek bar on a phone; and 300 items within the bounds. #phase=<n> stops
// before phase n, for a screenshot.
document.addEventListener('DOMContentLoaded', async function () {
 const T = looprail.trail, R = looprail.records, M = looprail.items, P = looprail.panel;
 const stop = Number((/phase=(\d+)/.exec(location.hash) || [])[1] || 99);
 const base = Date.UTC(2026, 10, 12, 1, 0, 0), at = s => new Date(base + s * 1000).toISOString();
 const phone = innerWidth < 900;
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 const frame = () => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
 let drawn = 0;
 document.addEventListener('looprail-trail', () => drawn++);
 const redrawn = async what => { const n = drawn; await until(() => drawn > n, what || 'the trail drawn'); };
 const tap = async e => { const n = drawn; click(e); await until(() => drawn > n, 'the trail drawn after a click'); };

 // The run's records, oldest first, as the server writes them; the search
 // answers from them.
 let seq = 0;
 const all = [];
 const rec = (t, step, source, kind, text, more) => {
  const r = Object.assign({ v: 1, id: 'r' + (++seq), seq, at: at(t), session: 1, source, kind, step, loop: 1, item: null, block: '', text, data: null }, more);
  all.push(r);
  return r;
 };
 const status = (t, step, s, more) => rec(t, step, 'looprail', 'step', s, Object.assign({ data: { status: s, loops: (more && more.loop) || 1 } }, more));
 const shell = (t, step, cmd, exit, more) => {
  const i = seq;
  rec(t, step, 'shell', 'call', cmd, Object.assign({ data: { index: i } }, more));
  return rec(t + 0.5, step, 'shell', 'result', 'exit ' + exit, Object.assign({ data: { index: i, exit } }, more));
 };
 // plan, run 1 and run 2.
 status(0, 'plan', 'running'); shell(0.1, 'plan', 'sh rollout.sh plan', 0); status(1, 'plan', 'passed');
 // check, run 1: tls fails with fifteen lines of output.
 status(1, 'check', 'running');
 ['dns', 'tls', 'disk'].forEach((c, i) => shell(1.2 + i * 0.1, 'check', "sh rollout.sh check '" + c + "'", i === 1 ? 1 : 0, { item: i }));
 const out = Array.from({ length: 15 }, (_, i) => 'tls: line ' + (i + 1) + (i === 14 ? ': the certificate is behind' : '')).join('\n');
 rec(4, 'check', 'shell', 'output', out.slice(0, 40), { item: 1, block: 'o1', data: { index: 3 } });
 rec(4.1, 'check', 'shell', 'output', out.slice(40) + '\n', { item: 1, block: 'o1', data: { index: 3 } });
 status(5, 'check', 'failed');
 status(6, 'plan', 'running', { loop: 2 }); shell(6.1, 'plan', 'sh rollout.sh plan', 0, { loop: 2 }); status(7, 'plan', 'passed', { loop: 2 });
 // check, run 2: twelve checks, ten passed, one runs as an agent.
 status(8, 'check', 'running', { loop: 2 });
 for (let i = 0; i < 10; i++) shell(8.1 + i * 0.05, 'check', "sh rollout.sh check 'c" + i + "'", 0, { item: i, loop: 2 });
 const agent = (t, kind, text, more) => rec(t, 'check', 'agent', kind, text, Object.assign({ item: 10, loop: 2 }, more));
 agent(12, 'thought', 'The canary config ', { block: 'b1' });
 agent(12.2, 'thought', 'pins two zones.', { block: 'b1' });
 agent(12.4, 'call', 'Read deploy.yaml', { block: '7', data: { id: 't1', name: 'Read' } });
 agent(12.6, 'result', 'done: Read deploy.yaml', { block: '7', data: { id: 't1' } });
 agent(12.7, 'file', 'deploy.yaml', { data: { read: true, edited: false } });
 // region: eu's zones passed; zone a passed, zone b's probe sent its canary back.
 status(9, 'region', 'running');
 shell(9.1, 'region[0]/zones', 'sh rollout.sh zones eu', 0);
 shell(10.1, 'region[0]/zone[0]/canary', 'sh rollout.sh canary eu-a', 0);
 shell(10.2, 'region[0]/zone[1]/canary', 'sh rollout.sh canary eu-b', 0);
 rec(11, 'region[0]/zone[0]/probe', 'api', 'call', 'GET https://eu-a.example/health');
 rec(11.2, 'region[0]/zone[0]/probe', 'api', 'result', '200', { data: { status: 200 } });
 shell(11.1, 'region[0]/zone[1]/probe', 'sh rollout.sh probe eu-b', 1);
 rec(11.7, 'region[0]/zone[1]/probe', 'shell', 'output', 'probe: eu/b answers 503\n', { block: 'o2', data: { index: 0 } });
 // The last ten records, which the snapshot carries: canary run 2, zones of us, the agent's message.
 const seeds = [
  rec(12.8, 'region[0]/zone[1]/canary', 'mcp', 'call', 'create_issue on tracker', { loop: 2 }),
  rec(12.9, 'region[0]/zone[1]/canary', 'mcp', 'result', 'ok', { loop: 2, data: { is_error: false } }),
  status(13, 'region[1]/zones', 'running'),
  rec(13.1, 'region[1]/zones', 'shell', 'call', 'sh rollout.sh zones us', { data: { index: 0 } }),
  agent(13.2, 'message', 'The plan ', { block: 'm1' }),
  agent(13.3, 'message', 'looks right.\n\n' + MARKDOWN, { block: 'm1' }),
  rec(13.4, 'region[1]/zones', 'harness', 'stderr', 'warming up'),
  agent(13.5, 'call', 'Bash git diff', { block: '8', data: { id: 't2', name: 'Bash' } }),
  agent(13.6, 'result', 'done: Bash git diff', { block: '8', data: { id: 't2' } }),
  status(13.7, 'check', 'running', { item: 10, loop: 2 })
 ];
 window.searchRecords = all;

 const labels = Array.from({ length: 12 }, (_, i) => '"c' + i + '"');
 const run1 = {
  kind: 'retry', loop: 1, status: 'failed', started: at(1), finished: at(5), labels: ['"dns"', '"tls"', '"disk"'], error: 'item 1: exit 1',
  items: [{ index: 0, status: 'passed', ended: at(2) }, { index: 1, status: 'failed', error: 'run[0] (sh rollout.sh check tls) exited 1', ended: at(4) }, { index: 2, status: 'passed', ended: at(2) }],
  begun: { 0: at(1.2), 1: at(1.3), 2: at(1.4) }
 };
 const begun = {};
 labels.forEach((_, i) => { if (i < 11) begun[i] = at(8.1 + i * 0.05); });
 const steps = [
  view('plan', 'passed', { loops: 2, started: at(6), finished: at(7), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(0), finished: at(1) }] }),
  view('check', 'running', { loops: 2, started: at(8), labels, begun, attempts: [run1], items: labels.slice(0, 10).map((_, index) => ({ index, status: 'passed', ended: at(9) })), lines: { 10: [{ item: 10, kind: 'log', text: 'c10 runs' }] } }),
  view('region', 'running', { started: at(9), labels: ['{"region":"eu"}', '{"region":"us"}'] }),
  view('region[0]/zones', 'passed', { started: at(9), finished: at(9.6) }),
  view('region[0]/zone', 'running', { kind: 'looprail', started: at(10), labels: ['{"region":"eu","zone":"a"}', '{"region":"eu","zone":"b"}'], items: [{ index: 0, status: 'passed', ended: at(11.5) }] }),
  view('region[0]/zone[0]/canary', 'passed', { started: at(10), finished: at(10.6) }),
  view('region[0]/zone[0]/probe', 'passed', { kind: 'shell-gate', started: at(11), finished: at(11.5) }),
  view('region[0]/zone[1]/canary', 'running', { loops: 2, started: at(12), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(10.1), finished: at(10.8) }] }),
  view('region[0]/zone[1]/probe', 'pending', { kind: 'shell-gate', loops: 1, attempts: [{ kind: 'retry', loop: 1, status: 'failed', started: at(11), finished: at(11.8), error: 'the probe failed' }] }),
  view('region[1]/zones', 'running', { started: at(13) })
 ];
 const inputs = { '': {}, 'region[0]/': { region: 'eu' }, 'region[1]/': { region: 'us', note: 'a rollout note long enough that a line of eighty characters cannot hold it whole' }, 'region[0]/zone[0]/': { region: 'eu', zone: 'a' }, 'region[0]/zone[1]/': { region: 'eu', zone: 'b' } };

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]'), 'the Line view');
 check(T && typeof T.view === 'function' && T.views().join() === 'episodes,flat' && T.current() === 'episodes', 'the trail offers no registry, or not the episodes and flat: ' + (T && T.views()));
 check(!$('.railhost').classList.contains('has-lp'), 'the trail shows before the run');
 const n0 = searches.length;
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: seeds });
 await until(() => $('.lp .tr-h'), 'the episodes');
 // The sheet grows on compositor frames, which a busy machine lets fall
 // behind the virtual clock, and the jumps and follow-live below read the
 // body's height. This tests the trail, not that animation, so the sheet
 // opens at once, here and when it returns from peek.
 if (phone) { $('.lp').style.transition = 'none'; P.sheet('full'); }
 await frame();

 // ---- the episodes, one per step run, nested as the Line ----
 const ep = (key, loop) => $(`.tr-h[data-ep="${key}~${loop}"]`);
 const sec = (key, loop) => ep(key, loop) && ep(key, loop).parentElement;
 const kids = (key, loop) => $$(':scope > section > .tr-h', sec(key, loop)).map(h => h.dataset.ep);
 const tops = () => $$('.tr-host > section > .tr-h').map(h => h.dataset.ep);
 check(tops().sort().join() === 'check~1,check~2,plan~1,plan~2,region~1', 'the top episodes are ' + tops());
 const h = ep('plan', 1);
 check($('.mini.k-shell', h) && $('.tr-name', h).textContent === 'plan' && $('.tr-run', h).textContent === 'run 1' && h.classList.contains('is-old'), 'plan run 1 says ' + h.outerHTML.slice(0, 300));
 const deep = ep('region[0]/zone[1]/canary', 2);
 check(deep && $('.mini.k-shell', deep) && $('.tr-name', deep).textContent === 'canary' && $$('.tr-crumbs .tr-cr', deep).map(b => b.textContent).join() === '…,eu/b', 'the canary of eu/b says ' + (deep && deep.textContent));
 check($('.tr-run', deep).textContent === 'run 2' && $('.tr-in', deep).textContent === '{"region":"eu","zone":"b"}' && $('.rl-st', deep).classList.contains('st-running') && $('.rl-time', deep).dataset.started === at(12), 'the canary\'s run, inputs, state or time are ' + deep.textContent);
 check(kids('region', 1).join() === 'region[0]~1,region[1]~1' && kids('region[0]', 1).sort().join() === ['region[0]/zone~1', 'region[0]/zones~1'].sort().join(), 'region nests ' + kids('region', 1) + ' and ' + kids('region[0]', 1));
 check(kids('region[0]/zone[1]', 1).join() === 'region[0]/zone[1]/canary~1,region[0]/zone[1]/probe~1,region[0]/zone[1]/canary~2', 'zone b nests ' + kids('region[0]/zone[1]', 1));
 check(ep('check[1]', 1) && $('.tr-name', ep('check[1]', 1)).textContent === 'tls' && $('.tr-in', ep('check[1]', 1)).textContent === '{"each":"tls"}', 'the item tls says ' + (ep('check[1]', 1) || {}).textContent);
 // The header's one line cuts what an episode was given, so even a value
 // its line holds is a chip that opens it whole.
 check($('.tr-in .jv-chip', ep('check[1]', 1)) && !$('.tr-in .jv-line', ep('check[1]', 1)), 'the item tls\'s input is no chip: ' + $('.tr-in', ep('check[1]', 1)).innerHTML);
 check(getComputedStyle(h).position === 'sticky' && getComputedStyle(ep('region[0]/zone[1]/canary', 2)).position !== 'sticky', 'the top three levels do not stick, or the fourth does');

 // Folded when quiet, open while running or failed.
 const open = (key, loop) => sec(key, loop).classList.contains('is-open');
 check(!open('plan', 2) && !open('region[0]/zones', 1) && !open('check[0]', 1), 'a quiet episode is open');
 check(open('check', 1) && open('check[1]', 1) && open('check', 2) && open('check[10]', 2) && open('region[0]/zone[1]/probe', 1) && open('region[0]/zone[1]/canary', 2), 'a running or failed episode is folded');
 // A for_each's quiet items: one line with their count.
 const folds = $$(':scope > .tr-fold', sec('check', 2)).map(e => e.textContent);
 check(folds.sort().join('|') === '1 waiting|▸ 10 passed · show', 'check run 2 folds ' + JSON.stringify(folds));
 check(kids('check', 2).join() === 'check[10]~2', 'check run 2 shows ' + kids('check', 2));
 // A send-back: a divider after run 1, which stays greyed.
 const back = sec('check', 1).nextElementSibling;
 check(back && back.classList.contains('tr-back') && back.textContent.startsWith('↩ sent back to plan (1 of 1)') && ep('check', 1).classList.contains('is-old'), 'the send-back is ' + (back && back.outerHTML));
 const back2 = sec('region[0]/zone[1]/probe', 1).nextElementSibling;
 check(back2 && back2.textContent.startsWith('↩ sent back to canary (1 of 2)'), 'the probe\'s send-back is ' + (back2 && back2.textContent));

 // The rows of an episode not on the page come from search, without step records.
 await until(() => $$('.tr-r', sec('check[1]', 1)).length === 2, 'the rows of tls in run 1');
 const asked = searches.slice(n0).filter(q => q.get('step') === 'check' && q.get('item') === '1' && q.get('loop') === '1' && !q.has('count'));
 check(asked.length === 1 && asked[0].get('kind') === '!step', 'tls was asked for as ' + asked.join(' | '));
 const outRow = $$('.tr-r', sec('check[1]', 1))[1];
 check($('.lv-tag', outRow).textContent === 'out' && $('.tr-x', outRow).textContent === 'failed output, 15 lines' && $('.tr-pre', outRow).textContent.split('\n').length === 12, 'the failed output shows ' + outRow.textContent);
 await tap($('[data-act="all"]', outRow));
 check($('.tr-pre', $$('.tr-r', sec('check[1]', 1))[1]).textContent.split('\n').length === 15, 'show all did not show the fifteen lines');

 // Every kind of row, each pair and block one row, and no step record a row.
 await until(() => $$('.tr-r', sec('check[10]', 2)).length === 5, 'the rows of c10');
 const said = e => $('.lv-tag', e).textContent + ' ' + $('.tr-x', e).textContent + ' ' + $('.tr-tail', e).textContent;
 const c10 = $$('.tr-r', sec('check[10]', 2)).map(said);
 const want = ['think ▸"The canary config pins two zones." 0s', 'tool Read deploy.yaml ✓ done: Read deploy.yaml · 0s', 'file deploy.yaml ', 'msg ▸"' + ('The plan looks right.\n\n' + MARKDOWN).replace(/\s+/g, ' ') + '" 0s', 'tool Bash git diff ✓ done: Bash git diff · 0s'];
 check(c10.join('|') === want.join('|'), 'c10 shows ' + JSON.stringify(c10));
 // An opened message shows as Markdown.
 const msg = () => $$('.tr-r', sec('check[10]', 2))[3];
 await tap($('[data-act="expand"]', msg()));
 markdownShows($('.tr-x > .md', msg()), 'the opened message');
 await tap($('[data-act="expand"]', msg()));
 check(!$('.md', msg()), 'the folded message still shows its Markdown');
 check(said($('.tr-r', sec('region[1]/zones', 1))) === '$ sh rollout.sh zones us ⋯' && said($$('.tr-r', sec('region[1]/zones', 1))[1]) === 'err warming up ', 'the zones of us show ' + $$('.tr-r', sec('region[1]/zones', 1)).map(said));
 check($$('.tr-r', sec('region[0]/zone[1]/canary', 2)).map(said)[0] === 'mcp create_issue on tracker ✓ ok · 0s', 'the mcp call shows ' + $$('.tr-r', sec('region[0]/zone[1]/canary', 2)).map(said));
 await tap($('[data-act="fold"]', ep('region[0]/zone[0]', 1)));
 await tap($('[data-act="fold"]', ep('region[0]/zone[0]/probe', 1)));
 await until(() => $$('.tr-r', sec('region[0]/zone[0]/probe', 1)).length === 1, 'the api row');
 check(said($('.tr-r', sec('region[0]/zone[0]/probe', 1))).startsWith('api GET https://eu-a.example/health ✓ 200'), 'the api call shows ' + said($('.tr-r', sec('region[0]/zone[0]/probe', 1))));
 const shellRow = $('.tr-r', sec('region[0]/zone[1]/probe', 1));
 await until(() => $$('.tr-r', sec('region[0]/zone[1]/probe', 1)).length === 2, 'the probe\'s rows');
 check(said($$('.tr-r', sec('region[0]/zone[1]/probe', 1))[0]).startsWith('$ sh rollout.sh probe eu-b ✗ exit 1'), 'the failed shell call shows ' + said($$('.tr-r', sec('region[0]/zone[1]/probe', 1))[0]) + shellRow);
 const stepIds = new Set(all.filter(r => r.kind === 'step').map(r => r.id));
 check(T.rows().every(r => !stepIds.has(r.id)), 'a step record is a row');
 // A settled episode says the data layer's summary.
 await until(() => $$('.tr-h.is-settled').length && $$('.tr-h.is-settled').every(e => $('.tr-sum', e).textContent === R.summary(e.dataset.key, +e.dataset.loop)), 'the summaries of the data layer');
 check($('.tr-sum', ep('plan', 2)).textContent === R.summary('plan', 2) && !!R.summary('plan', 2), 'plan run 2 sums up as ' + $('.tr-sum', ep('plan', 2)).textContent);

 if (stop <= 2) return;

 // ---- the jump bar counts the failures and send-backs, its index reaches each ----
 const counts = () => $$('.lp .tr-jc').map(e => e.textContent).join('|');
 check(counts() === '✗ 2|↩ 2' && $('.lp [data-act="jindex"]').textContent === '▸ show index' && !$('.lp .tr-jidx'), 'the jump bar says ' + $('.lp .tr-jumps').textContent);
 await tap($('.lp [data-act="jindex"]'));
 const groups = () => $$('.lp .tr-jg').map(g => g.textContent).join('|');
 check(groups() === '▾✗check(1)|▾↩plan(1)|▾✗probe(1)|▾↩canary(1)', 'the index groups ' + groups());
 const jumps = () => $$('.lp .tr-jump');
 const names = () => jumps().map(b => $('.tr-jw', b).textContent).join('|');
 check(names() === 'tls r1|check r1|eu/b|probe · eu/b' && jumps().every(b => /^\d\d:\d\d:\d\d$/.test($('.tr-jtime', b).textContent)), 'the index lists ' + jumps().map(b => b.textContent));
 check(getComputedStyle($('.lp .tr-jidx')).overflowY === 'auto' && getComputedStyle($('.lp .tr-jidx')).maxHeight === '220px', 'the index does not scroll within itself');
 const box = el => el.getBoundingClientRect(), body = $('.lp-body');
 const seen = el => { const r = box(el), b = box(body); return r.height > 0 && r.bottom > b.top && r.top < b.bottom; };
 await tap($(':scope > .tr-h [data-act="fold"]', sec('region[0]/zone[1]/probe', 1)));
 check(!open('region[0]/zone[1]/probe', 1), 'the probe did not fold');
 for (const [i, sel] of /** @type {[number, () => Element][]} */ ([[0, () => ep('check[1]', 1)], [1, () => sec('check', 1).nextElementSibling], [2, () => ep('region[0]/zone[1]/probe', 1)], [3, () => sec('region[0]/zone[1]/probe', 1).nextElementSibling]])) {
  await tap(jumps()[i]);
  check(sel() && sel().classList.contains('is-sel') && sel().classList.contains('is-flash') && seen(sel()), 'the jump ' + jumps()[i].textContent + ' did not reach or flash ' + (sel() && sel().outerHTML.slice(0, 120)));
  check($$('.lp .tr-ji.is-cur').length === 1 && $$('.lp .tr-ji')[i].classList.contains('is-cur'), 'the index marks ' + $$('.lp .tr-ji.is-cur').map(e => e.textContent) + ' as where the jump went');
 }
 check(open('region[0]/zone[1]/probe', 1), 'a jump left its failure folded');
 check(!T.follow(), 'a jump left the trail following');
 // A group folds and opens; the index closes to its one line.
 await tap($('.lp .tr-jg[data-group="f:check"]'));
 check(groups().startsWith('▸✗check(1)|') && jumps().length === 3, 'the check group did not fold: ' + groups());
 await tap($('.lp .tr-jg[data-group="f:check"]'));
 check(jumps().length === 4, 'the check group did not open again');
 await tap($('.lp [data-act="jindex"]'));
 check(!$('.lp .tr-jidx') && counts() === '✗ 2|↩ 2', 'the index did not close');
 T.follow(false);
 await tap($('.tr-follow'));
 check(T.follow() && $('.tr-follow').textContent === 'following', 'the follow button did not resume');

 // ---- the scope: a header's crumb sets it, the bar widens it ----
 await tap($$('.tr-crumbs .tr-cr', ep('region[0]/zone[1]/canary', 2)).find(b => b.textContent === 'eu/b'));
 check(T.scope() === 'region[0]/zone[1]' && tops().join() === 'region[0]/zone[1]~1', 'the crumb scoped the trail to ' + T.scope() + ': ' + tops());
 check($$('.tr-scope .tr-cr').map(b => b.textContent).join() === 'run,region,eu,zone,eu/b,✕', 'the scope bar says ' + $$('.tr-scope .tr-cr').map(b => b.textContent));
 check(open('region[0]/zone[1]', 1) && !ep('plan', 1), 'the scope shows more than its subtree, or folds its root');
 await tap($$('.tr-scope .tr-cr').find(b => b.textContent === 'region'));
 check(T.scope() === 'region' && tops().join() === 'region~1', 'the bar widened to ' + T.scope());
 await tap($('.tr-scope .tr-x'));
 check(T.scope() === '' && tops().length === 5, 'the bar did not widen to the run');

 // ---- follow-live: scrolling up pauses it, the pill or the bottom resume it ----
 const more = (n, from) => Array.from({ length: n }, (_, i) => rec(14 + (from + i) * 0.01, 'check', 'shell', 'call', 'sh rollout.sh check c10 #' + (from + i), { item: 10, loop: 2, data: { index: 100 + from + i } }));
 for (const r of more(60, 0)) window.feed.onmessage({ data: JSON.stringify({ type: 'record', record: r }) });
 await redrawn('the trail after sixty records');
 await frame();
 check(body.scrollHeight > body.clientHeight + 100 && body.scrollHeight - body.scrollTop - body.clientHeight < 4, 'the following trail is not at its bottom: ' + [body.scrollHeight, body.scrollTop, body.clientHeight]);
 // The browser fires no scroll event under virtual time, so it is sent here.
 const scroll = y => { body.scrollTop = y; body.dispatchEvent(new Event('scroll')); };
 scroll(0);
 check(!T.follow(), 'scrolling up did not pause');
 await redrawn();
 check($('.tr-follow').textContent === 'paused' && $('.tr-pill').hidden, 'the paused trail says ' + $('.tr-follow').textContent + ' or shows the pill with nothing new');
 const order = tops().join() + '|' + kids('region[0]/zone[1]', 1).join();
 for (const r of [rec(15, 'region[0]/zone[1]/canary', 'shell', 'call', 'sh late.sh', { loop: 2, data: { index: 9 } }), rec(15.1, 'plan', 'harness', 'stderr', 'late', { loop: 2 }), ...more(3, 60)]) await push({ type: 'record', record: r });
 await frame();
 check(!$('.tr-pill').hidden && $('.tr-pill').textContent === '↓ 5 new', 'the pill says ' + $('.tr-pill').textContent + (($('.tr-pill').hidden) ? ' (hidden)' : ''));
 check(tops().join() + '|' + kids('region[0]/zone[1]', 1).join() === order, 'the paused trail reordered: ' + tops());
 check(body.scrollTop < 50, 'the paused trail scrolled to ' + body.scrollTop);
 await tap($('.tr-pill'));
 check(T.follow() && $('.tr-pill').hidden && body.scrollHeight - body.scrollTop - body.clientHeight < 4, 'the pill did not resume following');
 scroll(0);
 check(!T.follow(), 'scrolling up again did not pause');
 scroll(body.scrollHeight);
 check(T.follow(), 'reaching the bottom did not resume');

 // ---- a click opens the node on the Line with the fitting detail ----
 const line = $('.railhost .line');
 const tlsOut = () => $$('.tr-r', sec('check[1]', 1))[1];
 click(tlsOut());
 await until(() => M.sel.get('check') === 0, 'the run switch flipped to run 1');
 await until(() => $(':scope > .rl-row .rl-run.is-on', $('.rl-item[data-path="check"]')).textContent.startsWith('run 1'), 'run 1 on the switch');
 check(tlsOut().classList.contains('is-sel') && T.selected().id === tlsOut().dataset.id, 'the clicked row is not the selection');
 const tlsRow = () => $('.rl-r[data-node="check[1]"]', line);
 await until(() => tlsRow() && tlsRow().getClientRects().length > 0, 'tls shown on the Line');
 check(!$('.lio-ov:not([hidden])'), 'a click in the trail opened the modal');
 // A value chip in a header opens the viewer, and leaves the selection,
 // follow-live and the Line as they were.
 T.follow(true);
 const zonesIn = $('.tr-in .jv-chip', ep('region[1]/zones', 1)), selBefore = T.selected().id, n1 = drawn;
 click(zonesIn);
 const zonesView = $('dialog.jv-dlg[open]');
 check(zonesView && T.selected().id === selBefore && T.follow() && drawn === n1 && M.sel.get('check') === 0 && zonesIn.isConnected, 'the input chip of us also pressed its row: ' + [!!zonesView, T.selected().id, T.follow(), drawn - n1]);
 click($('.jv-close', zonesView));
 T.follow(false);
 // A row of a folded item: c3 passed in run 2, behind the fold of ten.
 await push({ type: 'record', record: rec(16, 'check', 'shell', 'call', "sh rollout.sh check 'c3' again", { item: 3, loop: 2, data: { index: 77 } }) });
 await tap($('[data-act="quiet"]', sec('check', 2)));
 await tap($('[data-act="fold"]', ep('check[3]', 2)));
 await until(() => $('.tr-r', sec('check[3]', 2)), 'the row of c3');
 check(!$('.rl-r[data-node="check[3]"]', line), 'c3 is not folded on the Line');
 click($$('.tr-r', sec('check[3]', 2)).pop());
 await until(() => M.sel.get('check') === undefined && $('.rl-r[data-node="check[3]"]', line), 'c3 unfolded on the Line');
 // The greyed run 1 of a send-back flips the switch back.
 click(ep('plan', 1));
 await until(() => M.sel.get('plan') === 0, 'plan\'s run switch on run 1');

 // ---- select by a record's id, fetching the episode that holds it ----
 const old = all.find(r => r.step === 'check' && r.item === 1 && r.kind === 'call');
 await tap($(':scope > .tr-h [data-act="fold"]', sec('check[1]', 1)));
 check(await T.select(old.id), 'select did not find ' + old.id);
 check(T.selected().id === old.id && T.selected().el && T.selected().el.classList.contains('is-sel') && seen(T.selected().el), 'select did not show ' + old.id);
 check(T.rows().length && T.rows().every(r => r.key && r.id && Number.isInteger(r.loop)), 'the rows are not marked');
 T.follow(true);

 if (stop <= 3) return;

 // ---- a third view, registered from here ----
 T.view('plain', { label: 'plain', draw: (host, model) => { host.innerHTML = '<table class="plain">' + model.list.map(e => e.rows.map(w => '<tr data-key="' + e.key + '" data-loop="' + e.loop + '" data-id="' + w.id + '"><td>' + T.clock(w.began) + '</td><td>' + T.text(w) + '</td></tr>').join('')).join('') + '</table>'; } });
 await redrawn();
 const toggle = $('.lp .tr-views');
 check(!toggle.hidden && $$('button', toggle).map(b => b.textContent).join() === 'episodes,flat,plain', 'the toggle shows ' + toggle.outerHTML);
 await tap($('[data-view="plain"]', toggle));
 check(T.current() === 'plain' && $('.tr-host table.plain tr') && !$('.tr-host .tr-h'), 'the plain view did not draw');
 await tap($('[data-view="episodes"]', toggle));
 check(T.current() === 'episodes' && $('.tr-host .tr-h'), 'the episodes did not come back');

 // ---- the phone's peek bar names the running episode ----
 if (phone) {
  P.sheet('peek');
  await push({ type: 'record', record: rec(17, 'region[0]/zone[1]/canary', 'shell', 'call', 'sh canary.sh', { loop: 2, data: { index: 10 } }) });
  await until(() => $('.lp-peek-t').textContent.includes('eu/b ▸ canary'), 'the peek bar naming the canary');
  check($('.lp-peek-t .mini.k-shell') && $('.lp-peek-t').textContent.includes('sh canary.sh'), 'the peek bar says ' + $('.lp-peek-t').textContent);
  P.sheet('full');
 }

 // ---- 300 items stay within bounds ----
 const many = Array.from({ length: 300 }, (_, i) => '"x' + i + '"');
 // x292 fails with a label that is JSON cut short.
 const json = '{"against":"","base":"origin/main","branch":"bug/410/kill-a-step-s-process-group-at-once-when-the-timeout';
 many[292] = json;
 const items = many.map((_, index) => ({ index, status: index < 290 ? 'passed' : index < 294 ? 'failed' : 'running', ended: at(21), error: index >= 290 && index < 294 ? 'exit 1' : undefined })).filter(it => it.status !== 'running');
 const begun2 = {};
 many.forEach((_, i) => { begun2[i] = at(20); });
 const burst = [];
 many.forEach((_, i) => { burst.push(rec(20 + i * 0.001, 'check', 'shell', 'call', 'x' + i, { item: i, loop: 2, data: { index: 1000 + i } })); });
 for (let i = 294; i < 300; i++) for (let j = 0; j < 80; j++) burst.push(rec(21 + j * 0.01, 'check', 'shell', 'call', 'x' + i + ' #' + j, { item: i, loop: 2, data: { index: 5000 + i * 100 + j } }));
 const lines2 = {};
 for (let i = 294; i < 300; i++) lines2[i] = [{ item: i, kind: 'log', text: 'x' + i + ' runs' }];
 await tap($('[data-act="quiet"]', sec('check', 2)));
 check(!kids('check', 2).includes('check[3]~2'), 'the quiet items did not fold again');
 await send({ type: 'step', step: view('check', 'running', { loops: 2, started: at(20), labels: many, begun: begun2, attempts: [run1], items, lines: lines2 }) });
 // The step's own drawing is done before the burst is counted.
 await frame();
 const beforeBurst = drawn;
 for (const r of burst) window.feed.onmessage({ data: JSON.stringify({ type: 'record', record: r }) });
 await redrawn('the trail after the burst');
 await frame();
 // The records of a burst, which arrive in one task, draw the trail once,
 // not once a record: a bound that holds however slow the machine is.
 const burstDraws = drawn - beforeBurst;
 check(burstDraws === 1, 'the burst of ' + burst.length + ' records drew the trail ' + burstDraws + ' times');
 const f300 = $$(':scope > .tr-fold', sec('check', 2)).map(e => e.textContent);
 const calls300 = f300.map(t => /^▸ 290 passed \((\d+) calls\) · show$/.exec(t)).filter(Boolean)[0];
 check(calls300 && +calls300[1] >= 290, 'the 300 items fold as ' + JSON.stringify(f300));
 check(kids('check', 2).length === 10, 'the 300 items show ' + kids('check', 2).length + ' items');
 const rowsDrawn = $$('.lp .tr-r').length, headers = $$('.lp .tr-h').length;
 check(rowsDrawn <= 300 && rowsDrawn >= 150 && headers < 80, 'the trail draws ' + rowsDrawn + ' rows and ' + headers + ' headers');
 // Asked for every earlier row of the running items, it still draws at most 300.
 for (let n = 0; n < 3; n++) for (let i = 294; i < 300; i++) {
  const b = $(':scope > .tr-gap [data-act="earlier"]', sec('check[' + i + ']', 2));
  if (b) await tap(b);
 }
 const most = $$('.lp .tr-r').length;
 check(most <= 300 && most > rowsDrawn && $$('.lp .tr-gap [data-act="show"]').length, 'with every earlier row asked for, the trail draws ' + most + ' rows');
 // The index names x292 by its branch, cut in the middle, and its raw
 // value is a chip, {…}, that opens it in the value viewer.
 check(counts() === '✗ 6|↩ 2', 'with the failed items the jump bar says ' + counts());
 await tap($('.lp [data-act="jindex"]'));
 const rawBox = $('.lp .tr-jraw'), rawBtn = rawBox && $('.jv-chip', rawBox), full = 'bug/410/kill-a-step-s-process-group-at-once-when-the-timeout r2', jw = rawBox && $('.tr-jw', rawBox.previousElementSibling);
 check(jw && jw.textContent === looprail.trailNames.cut(full) && jw.textContent.includes('…') && jw.title === full, 'the JSON item says ' + (jw && jw.textContent));
 check(rawBtn && rawBtn.textContent === '{…}' && rawBtn.getAttribute('aria-haspopup') === 'dialog', 'the raw value is no chip: ' + (rawBox && rawBox.innerHTML));
 click(rawBtn);
 // JSON cut short is no value: it shows as the text it is.
 const raw = $('dialog.jv-dlg[open]');
 check(raw && $('.jv-text', raw) && $('.jv-text', raw).textContent === json, 'the JSON item shows ' + (raw && raw.textContent));
 click($('.jv-close', raw));
 check(document.body.dataset.failure === undefined, document.body.dataset.failure || '');
 pass();
});
