// live-keys.js feeds the live page of rows.toml a faked run and
// checks the keys and the search of live-trail-keys.js: j and k, gg and
// G, o and Enter, [ and ], za and t on the Line view, none in a field; /,
// Enter, n, N and Esc; a search that finds a record older than the page's
// ten through search and opens its episode, walks past its first page
// with the right i/N, says "at least" when the count is capped, keeps to
// the scope and works in a second view; and the Line's keys and those of
// a step's details as before.
document.addEventListener('DOMContentLoaded', async function () {
 const T = window.looprailTrail, M = window.looprailItems, P = window.looprailPanel;
 const base = Date.UTC(2026, 10, 12, 1, 0, 0), at = s => new Date(base + s * 1000).toISOString();
 const phone = innerWidth < 900;
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 const frame = () => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
 let drawn = 0;
 document.addEventListener('looprail-trail', () => drawn++);
 const redrawn = async what => { const n = drawn; await until(() => drawn > n, what || 'the trail drawn'); };

 // The run's records, oldest first; the search answers from them.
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
 status(0, 'plan', 'running'); shell(0.1, 'plan', 'sh rollout.sh plan', 0); status(1, 'plan', 'passed');
 status(1, 'check', 'running');
 ['dns', 'tls', 'disk'].forEach((c, i) => shell(1.2 + i * 0.1, 'check', "sh rollout.sh check '" + c + "'", i === 1 ? 1 : 0, { item: i }));
 rec(4, 'check', 'shell', 'output', 'tls: the certificate is behind\n', { item: 1, block: 'o1', data: { index: 3 } });
 status(5, 'check', 'failed');
 status(6, 'plan', 'running', { loop: 2 }); shell(6.1, 'plan', 'sh rollout.sh plan', 0, { loop: 2 }); status(7, 'plan', 'passed', { loop: 2 });
 status(8, 'check', 'running', { loop: 2 });
 for (let i = 0; i < 10; i++) shell(8.1 + i * 0.05, 'check', "sh rollout.sh check 'c" + i + "'", 0, { item: i, loop: 2 });
 // c5 ticked 120 times: more matches than a page of the search.
 const ticks = Array.from({ length: 120 }, (_, i) => rec(8.6 + i * 0.001, 'check', 'shell', 'call', 'sh tick.sh #' + i, { item: 5, loop: 2, data: { index: 200 + i } }));
 const agent = (t, kind, text, more) => rec(t, 'check', 'agent', kind, text, Object.assign({ item: 10, loop: 2 }, more));
 agent(12, 'thought', 'The canary config ', { block: 'b1' });
 agent(12.2, 'thought', 'pins two zones.', { block: 'b1' });
 status(9, 'region', 'running');
 const zonesEu = shell(9.1, 'region[0]/zones', 'sh rollout.sh zones eu', 0);
 shell(10.1, 'region[0]/zone[0]/canary', 'sh rollout.sh canary eu-a', 0);
 shell(10.2, 'region[0]/zone[1]/canary', 'sh rollout.sh canary eu-b', 0);
 // The last ten records, which the snapshot carries.
 const seeds = [
  rec(12.8, 'region[0]/zone[1]/canary', 'mcp', 'call', 'create_issue on tracker', { loop: 2 }),
  rec(12.9, 'region[0]/zone[1]/canary', 'mcp', 'result', 'ok', { loop: 2, data: { is_error: false } }),
  status(13, 'region[1]/zones', 'running'),
  rec(13.1, 'region[1]/zones', 'shell', 'call', 'sh rollout.sh zones us', { data: { index: 0 } }),
  agent(13.2, 'message', 'The plan ', { block: 'm1' }),
  agent(13.3, 'message', 'looks right.', { block: 'm1' }),
  rec(13.4, 'region[1]/zones', 'harness', 'stderr', 'warming up'),
  agent(13.5, 'call', 'Bash git diff', { block: '8', data: { id: 't2', name: 'Bash' } }),
  agent(13.6, 'result', 'done: Bash git diff', { block: '8', data: { id: 't2' } }),
  status(13.7, 'check', 'running', { item: 10, loop: 2 })
 ];
 window.searchRecords = all;

 const labels = Array.from({ length: 13 }, (_, i) => '"c' + i + '"');
 const run1 = {
  kind: 'retry', loop: 1, status: 'failed', started: at(1), finished: at(5), labels: ['"dns"', '"tls"', '"disk"'], error: 'item 1: exit 1',
  items: [{ index: 0, status: 'passed', ended: at(2) }, { index: 1, status: 'failed', error: 'exited 1', ended: at(4) }, { index: 2, status: 'passed', ended: at(2) }],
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
  view('region[0]/zone[1]/canary', 'running', { loops: 2, started: at(12), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(10.1), finished: at(10.8) }] }),
  view('region[1]/zones', 'running', { started: at(13) })
 ];
 const inputs = { '': {}, 'region[0]/': { region: 'eu' }, 'region[1]/': { region: 'us' }, 'region[0]/zone[0]/': { region: 'eu', zone: 'a' }, 'region[0]/zone[1]/': { region: 'eu', zone: 'b' } };

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item[data-path="check"]'), 'the Line view');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs }, requests: [], steps, records: seeds });
 await until(() => $('.lp .tr-h') && $('.lp .tk-q'), 'the episodes and the search box');
 // The sheet grows on compositor frames, which a busy machine lets fall
 // behind until's virtual clock. This tests the keys, not that animation,
 // so the sheet opens at once. The panel keeps its .lp, so this holds
 // after t closes and opens it below.
 if (phone) { $('.lp').style.transition = 'none'; P.sheet('full'); }
 await until(() => $('.lp-body').clientHeight > 300, 'the trail\'s body open');
 await frame();

 const press = (key, el) => (el || document.body).dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
 const ep = (key, loop) => $(`.tr-h[data-ep="${key}~${loop}"]`);
 const sec = (key, loop) => ep(key, loop) && ep(key, loop).parentElement;
 const marks = () => $$('.lp .tr-host [data-key]');
 const sel = () => T.selected();
 const at0 = () => marks().indexOf(sel() && sel().el);
 const box = el => el.getBoundingClientRect(), body = $('.lp-body');
 const seen = el => { const r = box(el), b = box(body); return r.height > 0 && r.bottom > b.top && r.top < b.bottom; };
 const q = $('.lp .tk-q'), n = () => $('.lp .tk-n').textContent;
 const line = $('.railhost .line');

 // ---- the box in the head, the keys at the foot on a desktop ----
 check(q.closest('.tr-slot'), 'the search box is not in the trail\'s slot');
 const foot = $('.lp .tk-keys');
 check(foot && (phone ? getComputedStyle(foot).display === 'none' : getComputedStyle(foot).display !== 'none' && foot.textContent.includes('za fold')), 'the line of keys is ' + (foot && foot.outerHTML));

 // ---- j and k move the selection and pause following ----
 await until(() => $$('.tr-r', sec('check[1]', 1)).length === 2, 'the rows of tls');
 check(T.follow() && !sel(), 'the trail starts paused or with a selection');
 press('j');
 check(sel() && sel().el && seen(sel().el) && !T.follow(), 'j selected nothing in sight, or left the trail following: ' + JSON.stringify([!!sel(), sel() && !!sel().el, sel() && sel().el && [box(sel().el).top, box(sel().el).bottom], [box(body).top, box(body).bottom], T.follow()]));
 const i0 = at0();
 press('j');
 check(at0() === i0 + 1, 'j moved from ' + i0 + ' to ' + at0());
 press('k'); press('k');
 check(at0() === Math.max(0, i0 - 1), 'k moved to ' + at0() + ' from ' + i0);

 // ---- gg and G go to the top and the bottom; G follows again ----
 press('g'); press('g');
 check(at0() === 0 && body.scrollTop === 0 && !T.follow(), 'gg went to ' + at0() + ' at ' + body.scrollTop);
 press('G');
 check(at0() === marks().length - 1 && T.follow(), 'G went to ' + at0() + ' of ' + marks().length + ', following ' + T.follow());
 await frame();
 check(body.scrollHeight - body.scrollTop - body.clientHeight < 24, 'G did not scroll to the bottom');

 // ---- [ and ] move between episodes ----
 press('g'); press('g');
 press(']');
 check(sel().header && sel().el === $$('.lp .tr-host [data-ep][data-key]')[1], '] went to ' + (sel().el && sel().el.outerHTML.slice(0, 120)));
 press(']'); press('[');
 check(sel().el === $$('.lp .tr-host [data-ep][data-key]')[1], '[ went back to ' + (sel().el && sel().el.outerHTML.slice(0, 120)));

 // ---- za folds and opens the selected row's episode ----
 click($$('.tr-r', sec('check[1]', 1))[0]);
 await until(() => sel() && !sel().header && sel().key === 'check[1]', 'the row of tls selected');
 press('z'); press('a');
 await frame();
 check(!sec('check[1]', 1).classList.contains('is-open') && sel().header && sel().el === ep('check[1]', 1), 'za did not fold tls and select its header');
 press('z'); press('a');
 await frame();
 check(sec('check[1]', 1).classList.contains('is-open'), 'za did not open tls again');

 // ---- o and Enter open the selected row's node on the Line ----
 await until(() => $$('.tr-r', sec('check[1]', 1)).length === 2, 'the rows of tls again');
 const outId = $$('.tr-r', sec('check[1]', 1))[1].dataset.id;
 M.sel.delete('check');
 check(await T.select(outId), 'select found no output of tls');
 press('o');
 const tlsRow = () => $('.rl-r[data-node="check[1]"]', line);
 await until(() => M.sel.get('check') === 0 && tlsRow() && $('.lio-ov:not([hidden]) .lio-live .lv-err'), 'o opening the failure of tls in its modal');
 check($('.lio-sub').textContent.startsWith('check[1]'), 'o opened the modal of ' + $('.lio-sub').textContent);
 window.looprailIO.close(false);
 M.sel.delete('plan');
 T.reveal('plan~1');
 press('Enter');
 await until(() => M.sel.get('plan') === 0, 'Enter flipping plan\'s switch to run 1');
 check($('.lio-ov:not([hidden])') && $('.lio-name').textContent === 'plan', 'Enter did not open the modal of plan');
 window.looprailIO.close(false);

 // ---- t collapses and opens the panel ----
 press('t');
 check(P.collapsed(), 't did not collapse the panel');
 press('j');
 press('t');
 check(!P.collapsed(), 't did not open the panel');
 if (phone) P.sheet('full');
 await redrawn();

 // ---- no key acts in a field ----
 // check's latest run, of thirteen items, has a filter on the Line.
 click($('.rl-item[data-path="check"] .rl-run[data-run=""]'));
 await until(() => $('.rl-fe-filter', line), 'the item filter of check on the Line');
 const filter = $('.rl-fe-filter', line);
 const before = sel().id, coll = P.collapsed(), follow = T.follow();
 // Enter and Esc in the search box are its own: they confirm and clear it.
 for (const k of ['j', 'k', 'G', 'g', 'o', 'Enter', '[', ']', 'z', 'a', 't', 'n', 'N', '/']) { press(k, filter); if (k !== 'Enter') press(k, q); }
 check(sel().id === before && P.collapsed() === coll && T.follow() === follow && document.activeElement !== q, 'a key acted in a field');

 // ---- / focuses the box; a search finds a record older than the page's ----
 check(!seeds.includes(zonesEu) && !sec('region[0]/zones', 1).classList.contains('is-open'), 'the zones of eu are on the page already');
 const s0 = searches.length;
 press('/');
 check(document.activeElement === q, '/ did not focus the search box');
 q.value = 'zones eu';
 press('Enter', q);
 const callEu = all[all.indexOf(zonesEu) - 1];
 await until(() => sel() && sel().id === callEu.id && n() === '1/1', 'the zones of eu found, 1/1: ' + n() + ' ' + (sel() && sel().id));
 check(document.activeElement !== q && !T.follow(), 'Enter left the focus in the box, or the trail following');
 check(sec('region[0]/zones', 1).classList.contains('is-open') && seen(sel().el) && sel().el.classList.contains('is-hit') && $('mark', sel().el).textContent === 'zones eu', 'the hit is not open, in sight and marked: ' + sel().el.outerHTML);
 const asked = searches.slice(s0).filter(p => p.get('q') === 'zones eu');
 check(asked.length && asked[0].get('count') === '1' && asked[0].get('kind') === '!step' && !asked[0].has('step'), 'the search asked ' + asked.join(' | '));
 check($('.tk-hits', ep('region', 1)) && $('.tk-hits', ep('region', 1)).textContent === '1 hit', 'region does not count its hit');

 // ---- n past the first page fetches the next ----
 q.value = 'tick';
 press('/');
 press('Enter', q);
 const tick = i => ticks[ticks.length - 1 - i].id;
 await until(() => n() === '1/120' && sel() && sel().id === tick(0), 'the newest tick, 1/120: ' + n());
 for (let i = 1; i < 52; i++) {
  press('n');
  await until(() => n() === (i + 1) + '/120' && sel() && sel().id === tick(i), 'tick ' + i + ' at ' + (i + 1) + '/120: ' + n() + ' ' + (sel() && sel().id));
 }
 check(searches.some(p => p.get('q') === 'tick' && p.has('before')), 'n past the page asked for no page before it');
 check(seen(sel().el) && sel().el.classList.contains('is-hit') && $$('.lp .is-hit').length > 1, 'the other hits drawn are not marked');
 press('N');
 await until(() => n() === '51/120' && sel().id === tick(50), 'N back to 51/120: ' + n());
 window.searchCap = 100;
 press('Enter', q);
 await until(() => n() === '1/at least 100', 'the capped count: ' + n());
 window.searchCap = 10000;

 // ---- a scoped trail searches within its scope ----
 T.scope('region[0]');
 await redrawn();
 q.value = 'canary';
 press('Enter', q);
 await until(() => n() === '1/2' && sel() && sel().key.startsWith('region[0]/'), 'the scoped search, 1/2: ' + n());
 const scoped = searches.filter(p => p.get('q') === 'canary').pop();
 check(scoped.get('step') === 'region[0]' && scoped.get('count') === '1', 'the scoped search asked ' + scoped);
 T.scope('');
 await until(() => n() === '1/3', 'the search again over the run, 1/3: ' + n());

 // ---- Esc clears the search, then the selection ----
 press('Escape');
 await frame();
 check(q.value === '' && n() === '' && !$('.lp .is-hit') && !$('.lp mark') && !$('.lp .tk-hits') && T.follow(), 'Esc did not clear the search');
 check(sel(), 'Esc cleared the selection with the search');
 press('Escape');
 check(!sel(), 'Esc did not clear the selection');
 q.value = 'tick';
 press('/');
 press('Escape', q);
 check(q.value === '' && document.activeElement === body, 'Esc in the box did not clear it and return to the trail');

 // ---- the keys and the search work in a second view ----
 T.view('flat', { label: 'flat', draw: (host, model) => { host.innerHTML = '<table class="flat">' + model.list.map(e => e.rows.map(w => '<tr data-key="' + e.key + '" data-loop="' + e.loop + '" data-id="' + w.id + '"><td>' + T.clock(w.began) + '</td><td>' + T.esc(w.text) + '</td></tr>').join('')).join('') + '</table>'; } });
 T.show('flat');
 await redrawn();
 check($('.tr-host table.flat tr'), 'the flat view did not draw');
 press('j');
 const f0 = at0();
 press('j');
 check(sel().el && sel().el.tagName === 'TR' && at0() === f0 + 1, 'j in the flat view went from ' + f0 + ' to ' + at0());
 press(']');
 const fe = sel().key + '~' + sel().loop;
 check(sel().el.tagName === 'TR', '] in the flat view selected ' + sel().el);
 press('[');
 check(sel().key + '~' + sel().loop !== fe || at0() === 0, '[ in the flat view stayed in ' + fe);
 q.value = 'certificate';
 press('Enter', q);
 await until(() => n() === '1/1' && sel() && sel().el && sel().el.tagName === 'TR' && sel().el.classList.contains('is-hit'), 'the search in the flat view: ' + n());
 check($('mark', sel().el).textContent === 'certificate', 'the flat row is not marked');
 press('Escape');
 T.show('episodes');
 await redrawn();

 // ---- the Line's and a step's details' own keys work as before ----
 const row = $(':scope > .rl-row .rl-iob', $('.rl-item[data-path="check"]'));
 row.focus();
 T.reveal('plan~1');
 M.sel.delete('plan');
 press('Enter', row);
 await frame();
 check(!$('.rl-det') && !$('.lio-ov:not([hidden])') && M.sel.get('plan') === undefined, 'Enter on a button of the Line opened the trail\'s selection');
 const cards = $$('.view:not([hidden]) .cards > .card'), name = () => $('.view:not([hidden]) .panel .name').textContent;
 const kept = sel() && sel().id;
 location.hash = '#' + cards[0].id;
 await until(() => document.body.dataset.mode === 'detail', 'the details of the first step');
 press('j');
 await until(() => name() === $('.name', cards[1]).textContent, 'j stepping to the second step\'s details');
 check((sel() && sel().id) === kept, 'j on a step\'s details moved the trail\'s selection');
 press('Escape');
 await until(() => document.body.dataset.mode === 'line', 'Esc back to the Line');

 check(document.body.dataset.failure === undefined, document.body.dataset.failure || '');
 pass();
});
