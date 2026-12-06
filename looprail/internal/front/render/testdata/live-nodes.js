// live-nodes.js feeds the live page of rows.toml a faked run, a gate
// sent back after a run of twelve checks and a looprail step's items with
// nested looprail items, and checks looprail.nodes: every stop, row,
// nested stop and mini-stop answers its node key and loop and is found by
// them; a node behind a fold or a closed line finds the nearest element
// drawn; open flips the run switch, unfolds, opens each line down to the
// node, scrolls to it and opens its stream, failure or files, and answers
// nothing for a run the server does not keep; and looprail-nodes fires
// after a repaint from an event and from a toggle.
document.addEventListener('DOMContentLoaded', async function () {
 const N = looprail.nodes, M = looprail.items;
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const kinds = { plan: 'shell', check: 'shell-gate', region: 'looprail' };
 const view = (name, status, more) => Object.assign({ name, path: name.replace(/\[\d+\]/g, ''), kind: kinds[name] || 'shell', status, loops: status === 'pending' ? 0 : 1 },
  status === 'pending' ? {} : { started: at(0) }, status === 'running' || status === 'pending' ? {} : { finished: at(5) }, more);
 const step = (name, status, more) => ({ type: 'step', step: view(name, status, more) });
 const stop = path => $(`.rl-item[data-path="${path}"]`);
 const node = (k, sel) => $(`.railhost .line ${sel || ''}[data-node="${k}"]`);
 let drawn = 0;
 document.addEventListener('looprail-nodes', () => drawn++);
 // Every click below opens, folds or switches rows, which draws nodes again.
 const tap = async e => { const n = drawn; click(e); await until(() => drawn > n, 'looprail-nodes after a click'); };
 const runs = path => $$(':scope > .rl-row .rl-run', stop(path)).map(b => b.textContent + (b.classList.contains('is-on') ? '*' : ''));
 const inView = e => { const r = e.getBoundingClientRect(), s = $('.rl-scroll').getBoundingClientRect(); return r.height > 0 && r.top >= s.top - 1 && r.top < s.bottom; };
 const toggles = () => $$('.railhost .line [data-tog]').map(b => b.dataset.tog + '=' + b.dataset.on).join() + '|' + JSON.stringify([...M.sel]) + '|' + $('.rl-scroll').scrollTop;

 await until(() => document.body.dataset.rail === 'on' && stop('check'), 'the Line view');

 // The gate's run 1 checked twelve and one failed: the run went back.
 const labels = Array.from({ length: 12 }, (_, i) => '"c' + i + '"');
 const first = {
  kind: 'retry', loop: 1, status: 'failed', started: at(0), finished: at(5), labels, error: 'item 11: exit 1',
  items: labels.map((_, i) => i < 11 ? { index: i, status: 'passed' } : { index: i, status: 'failed', error: 'run[0] (echo c11) exited 1\nno route to c11' }),
  lines: { 3: [{ item: 3, kind: 'log', text: 'c3 is fine' }, { item: 3, kind: 'file', text: 'a.go\npackage a' }], 11: [{ item: 11, kind: 'log', text: 'c11 fails' }] }
 };
 await send({
  type: 'snapshot', run: { state: 'running', loop: 'rows', inputs: { '': {} } }, requests: [], steps: [
   view('plan', 'passed', { loops: 2, started: at(6), finished: at(7), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(0), finished: at(1) }] }),
   view('check', 'running', { loops: 2, started: at(8), labels: ['"dns"', '"tls"'], items: [{ index: 0, status: 'passed' }], lines: { 1: [{ item: 1, kind: 'log', text: 'tls runs' }] }, attempts: [first] }),
   view('region', 'running', { labels: ['{"region":"eu"}', '{"region":"us"}'] }),
   view('region[0]/zones', 'passed'),
   view('region[0]/zone', 'running', { kind: 'looprail', labels: ['{"region":"eu","zone":"a"}', '{"region":"eu","zone":"b"}'], items: [{ index: 0, status: 'passed' }] }),
   view('region[0]/zone[0]/canary', 'passed'),
   view('region[0]/zone[0]/probe', 'passed', { kind: 'shell-gate' }),
   view('region[0]/zone[1]/canary', 'running', { loops: 2, started: at(3), attempts: [{ kind: 'iteration', loop: 1, status: 'passed', started: at(1), finished: at(2) }] }),
   view('region[0]/zone[1]/probe', 'pending', { kind: 'shell-gate', loops: 1, attempts: [{ kind: 'retry', loop: 1, status: 'failed', started: at(2), finished: at(3), error: 'the probe failed' }] })
  ]
 });

 // The stops, rows and mini-stops carry their keys and loops.
 check(node('plan', '.rl-item').dataset.loop === '2' && node('check', '.rl-item').dataset.loop === '2' && node('region', '.rl-item').dataset.loop === '1', 'the stops carry no keys or loops');
 check(node('check[0]', '.rl-r').dataset.loop === '2' && node('check[1]', '.rl-r') && node('region[0]', '.rl-r.is-rail') && node('region[1]', '.rl-r.is-rail'), 'the rows carry no keys');
 check(node('region[0]/zones', '.rl-ms').dataset.loop === '1' && node('region[0]/zone', '.rl-ms'), 'the mini-stops carry no keys');

 // Opened down to the third level, every node answers its key and loop,
 // and the key finds it back.
 await tap($('.rl-r-lab', node('region[0]', '.rl-r')));
 await tap($('.rl-r-lab', node('region[0]/zone[1]', '.rl-r')));
 check(node('region[0]/zones', '.rl-ns') && node('region[0]/zone', '.rl-ns') && node('region[0]/zone[0]', '.rl-r.is-rail'), 'the item\'s line carries no keys');
 check(node('region[0]/zone[1]/canary', '.rl-ns').dataset.loop === '2' && node('region[0]/zone[1]/probe', '.rl-ns') && node('region[0]/zone[1]/canary', '.rl-ms'), 'the third level carries no keys');
 const marked = $$('.railhost .line [data-node], .railhost .line [data-nodes]').filter(e => !e.closest('[hidden]'));
 check(marked.length >= 20, 'only ' + marked.length + ' nodes are marked');
 marked.forEach(e => {
  const o = N.of(e), want = e.dataset.loop === undefined ? null : +e.dataset.loop;
  check(o && o.el === e && o.loop === want, 'an element answers ' + JSON.stringify(o && [o.key, o.loop]) + ' for ' + e.outerHTML.slice(0, 120));
  o.keys.forEach(k => check(N.all(k, o.loop).includes(e), k + ' does not find its element back'));
 });
 check(N.find('region[0]/zone[1]/probe', 2) === node('region[0]/zone[1]/probe', '.rl-ns'), 'the nested stop is not found');
 check(N.within('region[0]', 'region[0]/zone[1]/probe') && N.within('check', 'check[3]') && !N.within('check', 'checks'), 'the subtree is wrong');

 // A node inside a closed line finds the item's row.
 await tap($('.rl-r-lab', node('region[0]', '.rl-r')));
 const row0 = node('region[0]', '.rl-r');
 check(N.find('region[0]/zone[1]/probe', 2) === row0 && N.find('region[0]/zones', 1) === row0, 'a node inside a closed line finds ' + (N.find('region[0]/zone[1]/probe', 2) || {}).outerHTML);

 // A run not shown finds its stop, and an item behind a fold the fold.
 check(N.find('check[3]', 1) === stop('check'), 'an item of a run not shown does not find its stop');
 await tap($(':scope > .rl-row .rl-run', stop('check')));
 const fold = $(':scope > .rl-fes .rl-fold', stop('check'));
 check(fold && $('.rl-fold-n', fold).textContent === '11 passed' && N.find('check[3]', 1) === fold, 'an item behind a fold finds ' + (N.find('check[3]', 1) || {}).outerHTML);
 await tap($$(':scope > .rl-row .rl-run', stop('check'))[1]);
 check(runs('check').join() === 'run 1 ✗,run 2 …*', 'the switch did not go back: ' + runs('check'));

 // A run the server does not keep opens nothing and changes nothing.
 const before = toggles();
 check(N.open('check[3]', 7, 'stream') === null && N.open('region[0]/zone[1]/canary', 9) === null, 'a run not kept opens');
 check(toggles() === before, 'opening a run not kept changed the page');

 // open flips the switch to run 1, unfolds the group, scrolls to the row
 // and opens its stream in the modal; quiet, it opens no modal.
 const IO = looprail.io, modal = () => $('.lio-ov:not([hidden]) .lio-body');
 let el = N.open('check[3]', 1, 'stream', undefined, true);
 check(el && el.matches('.rl-r[data-node="check[3]"][data-loop="1"]') && !modal(), 'a quiet open answers ' + (el && el.outerHTML.slice(0, 120)) + ', or opened the modal');
 el = N.open('check[3]', 1, 'stream');
 check(el && el.matches('.rl-r[data-node="check[3]"][data-loop="1"]') && !$('.rl-r-more', stop('check')), 'open answers ' + (el && el.outerHTML.slice(0, 120)));
 check(runs('check').join() === 'run 1 ✗*,run 2 …', 'open did not flip the switch: ' + runs('check'));
 check($(':scope > .rl-fes .rl-fold .rl-fe-tog', stop('check')).dataset.on === '1', 'open did not unfold the group');
 let box = modal();
 check(box && $('.lio-sub').textContent.startsWith('check[3]') && $$('.lv-l', box).some(l => l.textContent.includes('c3 is fine')), 'open did not open the stream');
 await until(() => inView(el), 'the row in view');

 // With files, it opens the file's fold; with failure, the failed output.
 el = N.open('check[3]', 1, 'files');
 const file = $('details.lv-file', modal());
 check(file && file.open && file.textContent.includes('a.go'), 'open did not open the file');
 el = N.open('check[11]', 1, 'failure');
 const err = el && $('.lv-err', modal());
 check(err && err.textContent.includes('no route to c11'), 'open did not show the failed output');
 IO.close(false);

 // A step three levels inside a looprail item opens each line down to it.
 check(!node('region[0]/zone[1]/probe', '.rl-ns'), 'the item\'s line is still open');
 el = N.open('region[0]/zone[1]/probe', 2);
 check(el && el.matches('.rl-ns') && el.dataset.node === 'region[0]/zone[1]/probe', 'open answers ' + (el && el.outerHTML.slice(0, 120)));
 check(node('region[0]', '.rl-r').classList.contains('is-open') && node('region[0]/zone[1]', '.rl-r').classList.contains('is-open'), 'open did not open each line down');
 check($('.lio-sub').textContent.startsWith('region[0]/zone[1]/probe') && $('.lio-live .lv', modal()), 'open did not open the step\'s detail');
 await until(() => inView(el), 'the nested step in view');
 // Its earlier run, which only its attempts keep, opens there.
 el = N.open('region[0]/zone[1]/probe', 1, 'failure');
 const att = el && $('details.lv-att[open]', modal());
 check(att && $('.lv-err', att).textContent === 'the probe failed', 'open did not open the earlier attempt\'s failure');

 // A stop opens its run and its modal.
 el = N.open('plan', 1);
 check(el === stop('plan') && runs('plan').join() === 'run 1 ✓*,run 2 ✓' && !$(':scope > .rl-det', el) && $(':scope > .rl-was', el) && $('.lio-name').textContent === 'plan' && $('.lio-live .lv', modal()), 'open of a stop\'s run did not show it');
 IO.close(false);

 // The nodes drawn again tell, after an event and after a toggle.
 let n = drawn;
 await send(step('check', 'running', { loops: 2, started: at(8), labels: ['"dns"', '"tls"'], items: [{ index: 0, status: 'passed' }, { index: 1, status: 'passed' }], attempts: [first] }));
 await until(() => drawn > n, 'looprail-nodes after an event');
 n = drawn;
 await tap($('.rl-r-lab', node('region[1]', '.rl-r')));
 await until(() => drawn > n, 'looprail-nodes after a toggle');

 // The folding rules are looprail.items'.
 const fake = Array.from({ length: 10 }, (_, i) => ({ index: i, label: 'x' + i, status: i === 4 ? 'failed' : i < 8 ? 'passed' : 'pending', notRun: false, stopped: false }));
 const lay = M.layout(fake, false);
 check(lay.first.map(it => it.index).join() === '4' && lay.folds.map(g => g.items.length + ' ' + g.words).join() === '2 waiting,7 passed', 'the folding rules are ' + JSON.stringify(lay));
 check(M.layout(fake.slice(0, 8), true).folds.length === 0 && M.layout(fake, true).folds[0].group === 'passed' && M.filtered(fake) === false, 'the rules of a looprail step\'s rows are wrong');
 check(!document.body.dataset.failure, document.body.dataset.failure || '');
 pass();
});
