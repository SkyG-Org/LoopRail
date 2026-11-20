// v2-live-graph.js feeds the live V2 page a faked run and checks what
// live-graph.js shows on the Graph view. On ship.toml: each state on the
// shapes and the step list, in words that read in both themes, the steps
// that run with their edges hot, a loop, a retry, a gate that sent the run
// back, several executions, and a pick of a failed box. On fanout.toml: a
// box for each item of a for_each step, and the room the graph makes.
document.addEventListener('DOMContentLoaded', async function () {
 const live = window.looprailLive;
 const node = p => $('.flow .node[data-path="' + p + '"]');
 const entry = p => $('.tree li[data-path="' + p + '"]');
 const pillText = (n, cls) => { const t = $(':scope > .nlive .' + cls + ' .ptext', n); return t ? t.textContent : null; };
 const visible = e => !!e && e.getClientRects().length > 0;
 const answers = [];
 document.addEventListener('looprail-answer', e => answers.push(e.detail));

 await until(() => window.feed, 'the event source');
 location.hash = '#overview~graph';
 await until(() => document.body.dataset.mode === 'graph', 'the Graph view');
 if (node('check')) await fanout(); else await ship();
 pass();

 async function ship() {
  const kinds = { code: 'agent', lint: 'shell', vet: 'shell', join: 'shell-gate', review: 'agent-gate', 'docs/stale': 'decision-model' };
  const step = (path, status, more) => send({ type: 'step', step: Object.assign({ name: path, path, kind: kinds[path], status, loops: 1 }, more) });
  await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [], requests: [] });
  check(!$('.flow .node[class*="st-"]') && !$('.tree .entry .st'), 'a step shows a state before the run reached it');

  // Each state shows on the shape and the step list of an agent, a
  // shell-gate, an agent-gate, a plain step and a step in a looprail step.
  for (const path of ['code', 'join', 'review', 'lint', 'docs/stale']) {
   const n = node(path), li = entry(path);
   check(n && li, 'no box or entry for ' + path);
   const into = $$('.flow .e:not(.fail)[data-to="' + n.dataset.id + '"]');
   for (const st of ['pending', 'running', 'passed', 'failed', 'skipped']) {
    await step(path, st);
    const words = live.says(st);
    check(n.classList.contains('st-' + st), path + ' is not ' + st + ' on its shape: ' + n.getAttribute('class'));
    check(pillText(n, 'pstate') === words, path + ' says ' + pillText(n, 'pstate') + ' for ' + st);
    check(n.getAttribute('aria-label').endsWith('— ' + words), path + ' is labelled ' + n.getAttribute('aria-label'));
    const tag = $('.entry .st', li);
    check(tag && tag.textContent === words && tag.classList.contains('st-' + st) && li.dataset.status === st, path + ' does not show ' + st + ' in the step list');
    check(!!$(':scope > .nlive .pstate .pmark', n), path + ' shows ' + st + ' with no mark');
    check(n.classList.contains('active') === (st === 'running'), path + ' is marked active while ' + st);
    into.forEach(e => {
     const hot = st === 'running';
     check(e.classList.contains('alive') === hot && e.getAttribute('marker-end') === (hot ? 'url(#arrow-hot)' : 'url(#arrow)'), 'an edge into ' + path + ' is ' + e.getAttribute('class') + ' while ' + st);
    });
    if (st === 'running' && path === 'docs/stale') check(node('docs').classList.contains('expanded'), 'Follow live did not open the looprail step that runs docs/stale');
   }
   check(['lint', 'join', 'review'].indexOf(path) < 0 || into.length > 0, path + ' has no edge into it');
  }
  check($$('.flow .node.st-failed').every(n => $(':scope > .nlive .pstate path.pmark', n)), 'a failed box has no mark');

  // Every state's words keep a contrast of 4.5 to 1 on their plate, on the
  // graph and in the step list, in light and in dark.
  for (const st of ['pending', 'running', 'asking', 'passed', 'failed', 'skipped']) {
   if (st === 'asking') await send({ type: 'request', request: { id: 'q', kind: 'question', step: 'lint', path: 'lint', ask: 'Go on?' } });
   else await step('lint', st);
   check(node('lint').classList.contains('st-' + st), 'lint is not ' + st);
   for (const theme of ['light', 'dark']) {
    document.documentElement.dataset.theme = theme;
    const t = $(':scope > .nlive .pstate .ptext', node('lint')), bg = $(':scope > .nlive .pstate .pbg', node('lint')), tag = $('.entry .st', entry('lint'));
    const onShape = contrast(getComputedStyle(t).fill, getComputedStyle(bg).fill), onList = contrast(getComputedStyle(tag).color, getComputedStyle(tag).backgroundColor);
    check(onShape >= 4.5, st + ' on the graph in ' + theme + ' has a contrast of ' + onShape.toFixed(2));
    check(onList >= 4.5, st + ' in the step list in ' + theme + ' has a contrast of ' + onList.toFixed(2));
   }
   if (st === 'asking') await send({ type: 'closed', id: 'q' });
  }
  delete document.documentElement.dataset.theme;

  // A loop shows the run a step is on, a person's retry shows, and a gate
  // that sent the run back draws its on_fail edge hot until it runs again.
  const back = $('.flow .e.fail[data-from="' + node('join').dataset.id + '"][data-to="' + node('code').dataset.id + '"]');
  check(back, 'no on_fail edge from join to code');
  await step('join', 'failed');
  await step('code', 'running', { loops: 2, attempts: [{ kind: 'iteration', loop: 1, status: 'passed' }] });
  await step('join', 'pending');
  check(pillText(node('code'), 'ploop') === 'run 2', 'code on its second run says ' + pillText(node('code'), 'ploop'));
  check(back.classList.contains('alive') && back.getAttribute('marker-end') === 'url(#arrow-fail)', 'the on_fail edge of the gate that sent the run back is not hot');
  await step('join', 'running', { loops: 2 });
  check(!back.classList.contains('alive'), 'the on_fail edge stays hot once the gate runs again');
  check(pillText(node('lint'), 'ploop') === null, 'a step on its first run shows a run');
  await step('review', 'running', { retry: 1 });
  check(pillText(node('review'), 'pretry') === 'retry 1', 'a retried step says ' + pillText(node('review'), 'pretry'));

  // A step in a looprail step that runs per item stands for each execution.
  await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, requests: [], steps: [
   { name: 'docs[0]/stale', path: 'docs/stale', kind: 'decision-model', status: 'passed', loops: 1 },
   { name: 'docs[1]/stale', path: 'docs/stale', kind: 'decision-model', status: 'running', loops: 1 },
   { name: 'lint', path: 'lint', kind: 'shell', status: 'failed', loops: 1 }] });
  check(pillText(node('docs/stale'), 'pmany') === '1 of 2 running' && node('docs/stale').classList.contains('many'), 'docs/stale says ' + pillText(node('docs/stale'), 'pmany'));
  await step('docs[1]/stale', 'passed', { path: 'docs/stale', kind: 'decision-model' });
  check(pillText(node('docs/stale'), 'pmany') === '2 executions', 'docs/stale says ' + pillText(node('docs/stale'), 'pmany'));
  check(!node('code').classList.contains('st-running') && !$('.tree li[data-path="code"] .st'), 'the snapshot did not clear code');

  // Picking a failed box asks for what the run asks about it; picking one
  // that passed shows its card.
  answers.length = 0;
  click(node('lint'));
  check(answers.length === 1 && answers[0].path === 'lint' && answers[0].item === null, 'clicking the failed box sent ' + JSON.stringify(answers));
  click(node('docs/stale'));
  check(answers.length === 1, 'clicking a passed box asked for an answer');
  await until(() => $('.sidecard .card .name') && $('.sidecard .card .name').textContent === 'stale', 'the card of the passed box');

  // The filter matches a state's words, and again when the state changes.
  const filter = $('.filter');
  filter.value = 'failed';
  filter.dispatchEvent(new Event('input'));
  check(!entry('lint').hidden && entry('vet').hidden, 'filtering by failed does not show lint alone');
  await step('lint', 'passed');
  check(entry('lint').hidden, 'the filter did not run again when lint passed');
  filter.value = '';
  filter.dispatchEvent(new Event('input'));
 }

 async function fanout() {
  const items = [
   { index: 0, label: '{"name":"a long check name"}', status: 'passed' },
   { index: 1, status: 'failed' },
   { index: 2, label: '{"name":"format"}', status: 'running' }];
  const base = { name: 'check', path: 'check', kind: 'shell-gate', status: 'running', loops: 1, items };
  const nest = node('check');
  check(nest.matches('.nest[data-foreach]'), 'the for_each step is not a nested box');
  const boxes = () => $$(':scope > .sub > .fl > .node.item', nest);
  const height = () => nest.getBBox().height;
  await send({ type: 'snapshot', run: { state: 'running' }, steps: [base], requests: [] });
  check(boxes().length === 3 && boxes().map(b => b.dataset.item).join() === '0,1,2', 'one box per item: ' + boxes().length);
  check(!nest.classList.contains('expanded') && !boxes().some(visible), 'the for_each box does not start closed');
  const closed = height();
  click($(':scope > .toggle', nest));
  await until(() => nest.classList.contains('expanded') && boxes().every(visible), 'the items to show');
  check(height() >= closed + 3 * 48, 'the for_each box made no room for the items: ' + closed + ' then ' + height());
  check(boxes()[0].querySelector('.nname').textContent === '{"name":"a long che…' && boxes()[1].querySelector('.nname').textContent === 'item 1' && boxes()[2].querySelector('.nname').textContent === '{"name":"format"}', 'an item box is not named by its item');
  items.forEach((it, i) => {
   check(boxes()[i].classList.contains('st-' + it.status) && pillText(boxes()[i], 'pstate') === live.says(it.status), 'item ' + i + ' does not show ' + it.status);
  });
  const ys = boxes().map(b => b.getBoundingClientRect().top);
  check(ys[0] < ys[1] && ys[1] < ys[2], 'the item boxes are not stacked');
  const overlap = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
  const others = ['list', 'report'].map(p => $(':scope > .box', node(p)).getBoundingClientRect());
  check(boxes().every(b => others.every(o => !overlap(b.getBoundingClientRect(), o))), 'an item box overlaps another step');
  const frame = $(':scope > .sub > .frame', nest);
  check(visible(frame) && boxes().every(b => { const r = b.getBoundingClientRect(), f = frame.getBoundingClientRect(); return r.left >= f.left && r.right <= f.right && r.top >= f.top && r.bottom <= f.bottom; }), 'the items are not framed in the shield');

  answers.length = 0;
  click(boxes()[1]);
  check(answers.length === 1 && answers[0].path === 'check' && answers[0].item === 1, 'clicking the failed item sent ' + JSON.stringify(answers));
  click(boxes()[0]);
  check(answers.length === 1, 'clicking a passed item asked for an answer');

  const open = height();
  await send({ type: 'step', step: Object.assign({}, base, { items: items.concat([{ index: 3, label: 'lint', status: 'pending' }]) }) });
  check(boxes().length === 4 && boxes()[3].querySelector('.nname').textContent === 'lint' && boxes()[3].classList.contains('st-pending'), 'a new item got no box');
  check(height() >= open + 48, 'the for_each box made no room for the new item: ' + open + ' then ' + height());
 }

 function channels(s) {
  let m = /^rgba?\(([^)]+)\)/.exec(s);
  if (m) return m[1].split(/[\s,/]+/).slice(0, 3).map(x => +x / 255);
  m = /^color\(srgb ([^)]+)\)/.exec(s);
  if (m) return m[1].split(/[\s/]+/).slice(0, 3).map(Number);
  throw Error('cannot read the colour ' + s);
 }
 function luminance(s) {
  const [r, g, b] = channels(s).map(c => c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
 }
 function contrast(a, b) {
  const x = luminance(a), y = luminance(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
 }
});
