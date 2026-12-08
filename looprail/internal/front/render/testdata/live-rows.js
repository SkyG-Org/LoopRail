// live-rows.js feeds the live page of rows.toml a faked run and checks
// the rows live-rows.js opens under each for_each stop of the Line view:
// nothing before the run reported a list; a row per item with its state,
// time and last line, its stream and its inputs and outputs; a long list
// folded, sorted and filtered; a done stop folded; a gate's send-back, its
// reason, its taken path and the switch to its earlier run, each run by the
// engine's number for it, with a run cut short said and one never started
// not claimed; and a looprail
// step's rows, the track of each item's run with the loop back inside it,
// the item's own line opened in place to the third level, and a step's
// detail opened from the track.
document.addEventListener('DOMContentLoaded', async function () {
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 const step = (name, status, more) => ({ type: 'step', step: view(name, status, more) });
 const stop = path => $(`.rl-item[data-path="${path}"]`);
 const rows = path => $$(':scope > .rl-fes .rl-fe:not(.is-nested) > .rl-fe-rows > .rl-r', stop(path));
 const sum = path => { const p = $(':scope > .rl-fes .rl-fe-sum', stop(path)); return p ? p.textContent : ''; };
 const note = path => { const p = $(':scope > .rl-row .rl-live', stop(path)); return p && !p.hidden ? p.textContent : ''; };
 const frame = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
 // tap clicks and waits until ok holds, which says what it waits for.
 const tap = async (e, ok, what) => { click(e); await frame(); await until(ok, what); };

 await until(() => document.body.dataset.rail === 'on' && stop('check'), 'the Line view');
 check(stop('check').hasAttribute('data-foreach') && !stop('plan').hasAttribute('data-foreach'), 'the for_each stops are not marked');
 check(stop('check').closest('.rl-lane') === null, 'a stop with an on_fail path runs in a lane');

 // Before the list: the stop repeats per item, with no count and no rows.
 await send({ type: 'snapshot', run: { state: 'running', loop: 'rows', inputs: { '': {}, 'region[0]/': { region: 'eu' } } }, requests: [], steps: [view('plan', 'running'), view('check', 'pending'), view('region', 'pending')] });
 check(!$(':scope > .rl-fes', stop('check')) && $('.rl-tag', stop('check')).textContent === 'repeats per item', 'the check stop shows rows or no tag before its list');
 check(note('check') === '', 'the check stop says ' + JSON.stringify(note('check')) + ' before its list');

 // The list reported: a row per item, in order, with what each did.
 await send(step('plan', 'passed'));
 await send(step('check', 'running', {
  labels: ['"dns"', '"tls"', '"disk"'], begun: { 0: at(1), 1: at(1) }, items: [{ index: 0, status: 'passed', ended: at(3), outputs: { ok: true } }],
  lines: { 0: [{ item: 0, kind: 'command', text: 'echo dns' }, { item: 0, kind: 'log', text: 'dns is fine' }, { item: 0, kind: 'message', text: 'All **clear**.' }], 1: [{ item: 1, kind: 'log', text: 'tls checking' }] }
 }));
 check(sum('check') === '1 of 3 passed · 1 running · 1 waiting', 'the check stop sums up ' + JSON.stringify(sum('check')));
 check(note('check') === '', 'the check stop counts its items twice: ' + JSON.stringify(note('check')));
 let r = rows('check');
 check(r.length === 3 && r.map(e => $('.rl-r-name', e).textContent).join() === 'dns,tls,disk', 'the rows are ' + r.map(e => e.textContent).join('|'));
 check(['passed', 'running', 'pending'].every((st, i) => r[i].classList.contains('st-' + st)), 'the rows are not in their states');
 check($('.rl-time', r[0]).textContent === '2s' && $('.rl-r-last', r[0]).textContent === 'All **clear**.', 'the passed row says ' + r[0].textContent);
 check($('.rl-time', r[1]).dataset.started === at(1) && !$('.rl-time', r[2]), 'the running row does not tick, or the waiting one has a time');
 await send({ type: 'live', name: 'check', line: { item: 1, kind: 'log', text: 'tls is fine' } });
 check($('.rl-r-last', rows('check')[1]).textContent === 'tls is fine', 'a live line did not reach its row');

 // Pressing a row opens nothing; its In and out opens its stream, and its
 // inputs and outputs, in the modal.
 await tap($('.rl-r-main', rows('check')[0]), () => !$('.rl-r-more', stop('check')) && !$('.lio-ov:not([hidden])'), 'nothing opened');
 check(!$('.rl-r-more', stop('check')) && !$('.lio-ov:not([hidden])'), 'pressing a row opened something');
 await tap($('.rl-iob', rows('check')[0]), () => $('.lio-ov:not([hidden]) .rl-io'), 'the row\'s modal');
 const io = $('.lio-ov:not([hidden]) .rl-io');
 check(io && !$('.rl-io', stop('check')) && io.textContent.includes('Ran with each') && $('.jv-line', io) && $('.jv-line', io).textContent === 'dns' && io.textContent.includes('ok'), 'the row\'s inputs and outputs are ' + (io && io.textContent));
 check($$('.lio-live .lv-l').map(e => e.textContent).join('|').includes('dns is fine'), 'the modal of the row has no stream');
 // The item passed, so its last message is whole, and renders as Markdown.
 const said = $$('.lio-live .lv-message').pop();
 check(said && $('.md strong', said) && $('.md strong', said).textContent === 'clear', 'the last message of a passed item is ' + (said && said.innerHTML));
 check($('.lio-name').textContent === 'check · dns', 'the modal of the row is named ' + $('.lio-name').textContent);
 await tap($('.lio-x'), () => $('.lio-ov').hidden, 'the modal closed');
 check($('.lio-ov').hidden, 'the modal of the row did not close');

 // A reset that cut the loop short leaves the next loop none of its lines:
 // its rows wait until they write their own.
 await send(step('check', 'running', { loops: 2, cut: [1], started: at(4), labels: ['"dns"', '"tls"', '"disk"'] }));
 r = rows('check');
 check(r.length === 3 && r.every(e => e.classList.contains('st-pending') && $('.rl-r-last', e).textContent === ''), 'the new loop shows the cut loop\'s lines: ' + r.map(e => e.className + ' ' + e.textContent).join('|'));

 // A long list folds what passed and waits, puts what runs and failed
 // first, and has a filter.
 const many = Array.from({ length: 20 }, (_, i) => '"c' + i + '"');
 const items = many.map((_, i) => ({ index: i, status: i < 12 ? 'passed' : 'failed', error: 'exit 1' })).filter(it => it.index !== 15 && it.index < 16);
 await send(step('check', 'running', { labels: many, items, lines: { 16: [{ item: 16, kind: 'log', text: 'c16 runs' }] } }));
 r = rows('check');
 check(r.map(e => $('.rl-r-name', e).textContent).join() === 'c12,c13,c14,c16', 'a long list shows ' + r.map(e => $('.rl-r-name', e).textContent).join());
 const folds = $$(':scope > .rl-fes .rl-fold', stop('check')).map(e => $('.rl-fold-n', e).textContent);
 check(folds.join() === '4 waiting,12 passed', 'a long list folds ' + folds.join());
 const filter = $(':scope > .rl-fes .rl-fe-filter', stop('check'));
 check(filter, 'a long list has no filter');
 filter.value = 'c1';
 filter.dispatchEvent(new Event('input', { bubbles: true }));
 await until(() => rows('check').length === 11, 'the filtered rows');
 filter.value = '';
 filter.dispatchEvent(new Event('input', { bubbles: true }));

 // The gate sends the run back: its earlier run is kept, said once on the
 // gate, its path is taken, and each stop that ran again has a switch.
 check($('.rl-svg path.e.fail.unused') && !$('.rl-svg path.e.fail.taken'), 'the unused on_fail path is not told apart');
 const first = { kind: 'retry', loop: 1, status: 'failed', started: at(0), finished: at(5), labels: ['"dns"', '"tls"'], items: [{ index: 0, status: 'passed' }, { index: 1, status: 'failed', error: 'run[0] (echo tls) exited 1' }], error: 'item 1: exit 1' };
 await send(step('plan', 'passed', { loops: 2, started: at(6), finished: at(7), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(0), finished: at(1) }] }));
 await send(step('check', 'running', { loops: 2, started: at(8), labels: ['"dns"', '"tls"'], attempts: [first] }));
 check(stop('check').dataset.taken === '1' && $('.rl-svg path.e.fail.taken') && $('.rl-svg .rl-taken').textContent === 'taken ×1', 'the taken path is not marked');
 const why = $('.rl-why', stop('check'));
 check(why && why.textContent.startsWith('Run 1 sent the run back to plan: 1 item failed: tls (exited 1)') && why.textContent.endsWith('Sent back 1 time.'), 'the gate says ' + (why && why.textContent));
 check($$('.rl-why').length === 1, 'the reason is said more than once');
 const runs = path => $$(':scope > .rl-row .rl-run', stop(path)).map(b => b.textContent + (b.classList.contains('is-on') ? '*' : ''));
 check(runs('check').join() === 'run 1 ✗,run 2 …*' && runs('plan').join() === 'run 1 ✓,run 2 ✓*', 'the switches are ' + runs('check') + ' and ' + runs('plan'));
 check(note('check') === '', 'the gate says its run twice: ' + JSON.stringify(note('check')));
 await tap($(':scope > .rl-row .rl-run', stop('check')), () => $(':scope > .rl-fes .rl-fe-was', stop('check')), 'the earlier run');
 check($(':scope > .rl-fes .rl-fe-was', stop('check')) && sum('check') === '1 of 2 passed · 1 failed', 'the earlier run shows ' + sum('check'));
 await tap($$(':scope > .rl-row .rl-run', stop('check'))[1], () => !$(':scope > .rl-fes .rl-fe-was', stop('check')), 'the latest run');
 check(!$(':scope > .rl-fes .rl-fe-was', stop('check')), 'the switch did not go back to the latest run');

 // A done stop with nothing amiss folds its rows.
 await send(step('check', 'passed', { loops: 2, started: at(8), finished: at(9), labels: ['"dns"', '"tls"'], attempts: [first], items: [{ index: 0, status: 'passed' }, { index: 1, status: 'passed' }] }));
 check(rows('check').length === 0 && sum('check') === '2 of 2 passed', 'the done stop keeps its rows open: ' + sum('check'));

 // A looprail step's rows: the track of each item's run, with the loop
 // back inside one zone, said on the row and on the stop.
 await send(step('region', 'running', { labels: ['{"region":"eu"}', '{"region":"us"}'] }));
 await send(step('region[0]/zones', 'passed'));
 await send(step('region[0]/zone', 'running', { kind: 'looprail', labels: ['{"region":"eu","zone":"a"}', '{"region":"eu","zone":"b"}'], items: [{ index: 0, status: 'passed' }] }));
 await send(step('region[0]/zone[0]/canary', 'passed'));
 await send(step('region[0]/zone[0]/probe', 'passed', { kind: 'shell-gate' }));
 await send(step('region[0]/zone[1]/canary', 'running', { loops: 2, started: at(3), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(1), finished: at(2) }] }));
 await send(step('region[0]/zone[1]/probe', 'pending', { kind: 'shell-gate', loops: 1, attempts: [{ kind: 'retry', loop: 1, status: 'failed', started: at(2), finished: at(3) }] }));
 r = rows('region');
 check(r.length === 2 && r[0].classList.contains('st-running') && r[1].classList.contains('st-pending'), 'the region rows are ' + r.map(e => e.className).join('|'));
 const minis = $$('.rl-ms', r[0]);
 check(minis.length === 2 && $('.mini.k-shell', minis[0]) && $('.mini.k-looprail', minis[1]) && minis[0].classList.contains('st-passed'), 'the track does not draw its steps in their shapes and states');
 check($('.rl-ms-c', minis[1]).textContent === '1/2' && $('.rl-ms-loop', minis[1]), 'the zone stop does not count its items or mark the loop inside');
 // The row says only how often, the stop how many items, once.
 check($('.rl-r-at', r[0]).textContent === 'running zone' && $('.rl-r-loop', r[0]).textContent === '↺ 1', 'the row says ' + r[0].textContent);
 const loop = $(':scope > .rl-fes .rl-fe-loop', stop('region'));
 check(loop && loop.textContent === '↺ 1 item looped back insideShow timelines', 'the stop says ' + (loop && loop.textContent));
 const tls = () => $$(':scope > .rl-fes .rl-tls > .rl-tl', stop('region'));
 check(tls().length === 0, 'the timelines are open before they are asked for');
 // The ↺ opens a timeline per gate: a line per round, its steps, and what
 // the gate's max_loops still allows, which a looprail drawn from the
 // run's design does not report.
 await tap($('.rl-r-loop', rows('region')[0]), () => tls().length === 1, 'the timeline');
 const tl = tls()[0], rounds = $$('.rl-tl-round', tl).map(e => e.textContent);
 check($('.rl-tl-g', tl).textContent === 'probe→canary' && $('.rl-tl-n', tl).textContent === 'sent back ×1 · cap not reported' && $('.rl-tl-where', tl).textContent === 'in zone eu/b', 'the timeline says ' + $('.rl-tl-h', tl).textContent);
 check(rounds.length === 3 && rounds[0].startsWith('Round 1canary 1sprobe failed · 1s↩ back to canary') && rounds[1].startsWith('Round 2 · nowcanary') && rounds[2] === 'Nextcap not reported', 'the rounds are ' + rounds.join('|'));
 check($$('.rl-tl-s', tl).map(e => e.className.replace('rl-tl-s ', '')).join() === 'st-passed,st-failed,st-running,st-pending', 'the steps of the rounds are ' + $$('.rl-tl-s', tl).map(e => e.className).join());
 check(!$('.rl-tls', stop('region')).textContent.includes('{'), 'a timeline shows an item\'s value');
 await tap($('.rl-r-loop', rows('region')[0]), () => tls().length === 0, 'the timeline closed');
 // The stop's toggle opens every item's timelines.
 await tap($('.rl-fe-loop .rl-fe-tog', stop('region')), () => tls().length === 1, 'the timelines of the stop');
 await tap($('.rl-fe-loop .rl-fe-tog', stop('region')), () => tls().length === 0, 'the timelines of the stop closed');

 // The item's own line, in place, to the third level, with the arc back.
 await tap($('.rl-r-lab', rows('region')[0]), () => $(':scope > .rl-fes .rl-nest', stop('region')), 'the item\'s line');
 const nest = $(':scope > .rl-fes .rl-nest', stop('region'));
 check(nest && $$(':scope > .rl-nl > .rl-ns', nest).length === 2, 'the item\'s line did not open');
 const zoneRows = $$('.rl-fe.is-nested .rl-r.is-rail', nest);
 check(zoneRows.length === 2 && $('.rl-r-name', zoneRows[1]).textContent === 'eu/b' && $('.rl-tarc', zoneRows[1]) && $('.rl-tarc-n', zoneRows[1]).textContent === '×1', 'the zone rows do not show the way back');
 await tap($('.rl-r-lab', zoneRows[1]), () => $$('.rl-nest .rl-nest .rl-ns', stop('region')).length === 2, 'the third level');
 const deep = $$('.rl-nest .rl-nest .rl-ns', stop('region'));
 check(deep.length === 2 && deep[0].classList.contains('st-running') && $('.rl-ns-note', deep[0]).textContent === 'run 2' && $('.rl-ns-note', deep[1]).textContent === 'sent back ×1', 'the third level says ' + deep.map(e => e.textContent).join('|'));
 // A step of a round opens that run of it.
 await tap($('.rl-r-loop', rows('region')[0]), () => tls().length === 1, 'the timeline');
 const sent = $$('.rl-tl-s', tls()[0])[1];
 check(sent.dataset.goto === 'region[0]/zone[1]/probe' && sent.dataset.gotoLoop === '1', 'the gate of round 1 opens ' + sent.dataset.goto + ' run ' + sent.dataset.gotoLoop);
 await tap(sent, () => $('.lio-ov:not([hidden])'), 'the modal of the gate\'s run');
 await tap($('.lio-x'), () => $('.lio-ov').hidden, 'the modal closed');
 await tap($('.rl-r-loop', rows('region')[0]), () => tls().length === 0, 'the timeline closed');

 // A stop on the track opens that step's detail in the modal.
 await tap($$('.rl-ms', rows('region')[0])[0], () => $('.lio-ov:not([hidden]) .lio-live .lv'), 'the track stop\'s modal');
 const det = $('.lio-ov:not([hidden]) .lio-live .lv');
 check(det && det.textContent.includes('passed') && !$(':scope > .rl-fes .rl-r-more .lv', stop('region')), 'the track stop did not open its detail');
 await tap($('.lio-x'), () => $('.lio-ov').hidden, 'the modal closed');

 // Every run is the engine's number for it. A run cut short while it ran is
 // said, with its number, and the kept run after it is not run 1.
 const runNote = path => { const p = $(':scope > .rl-row .rl-run-note', stop(path)); return p ? p.textContent : ''; };
 await send(step('plan', 'running', { loops: 3, cut: [1], started: at(6), attempts: [{ kind: 'iteration', loop: 2, status: 'passed', started: at(2), finished: at(3) }] }));
 check(runs('plan').join() === 'run 2 ✓,run 3 …*', 'the runs after a cut one are ' + runs('plan'));
 check(runNote('plan') === 'Run 1 is not kept: it was cut short when the run went back.', 'the cut run is said as ' + JSON.stringify(runNote('plan')));
 // The gate's reason names the run that sent the run back.
 const second = Object.assign({}, first, { loop: 2, started: at(4), finished: at(5) });
 await send(step('check', 'running', { loops: 3, cut: [1], started: at(8), labels: ['"dns"', '"tls"'], attempts: [second] }));
 const why2 = $('.rl-why', stop('check'));
 check(why2 && why2.textContent.startsWith('Run 2 sent the run back to plan: 1 item failed: tls'), 'the gate says ' + (why2 && why2.textContent));
 check(runs('check').join() === 'run 2 ✗,run 3 …*', 'the gate runs are ' + runs('check'));
 await tap($(':scope > .rl-row .rl-run', stop('check')), () => $(':scope > .rl-fes .rl-fe-was', stop('check')), 'the earlier run');
 const was = $(':scope > .rl-fes .rl-fe-was', stop('check'));
 check(was && was.textContent.startsWith('Run 2, an earlier run'), 'the earlier run is said as ' + (was && was.textContent));
 await tap($$(':scope > .rl-row .rl-run', stop('check'))[1], () => !$(':scope > .rl-fes .rl-fe-was', stop('check')), 'the latest run');
 // A step sent back before it started, which the engine counted as run 1
 // as it waited for a slot, claims no earlier run: no switch, no note and
 // no run mark.
 await send(step('check', 'running', { loops: 2, started: at(8), labels: ['"dns"', '"tls"'] }));
 check(runs('check').length === 0 && runNote('check') === '' && !note('check').includes('run 2'), 'a step that never started before says ' + JSON.stringify([runs('check'), runNote('check'), note('check')]));
 // A step sent back waits for its next run.
 await send(step('plan', 'pending', { loops: 3, attempts: [{ kind: 'iteration', loop: 2, status: 'passed', started: at(2), finished: at(3) }, { kind: 'iteration', loop: 3, status: 'passed', started: at(6), finished: at(7) }] }));
 check(runs('plan').join() === 'run 2 ✓,run 3 ✓,run 4*', 'the runs of a step sent back are ' + runs('plan'));
 check(!document.body.dataset.failure, document.body.dataset.failure || '');
 pass();
});
