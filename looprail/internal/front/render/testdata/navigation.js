window.EventSource = class {
 constructor() { window.feed = this; }
 close() {}
};
// Headless virtual time advances timers but draws frames only now and then.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
window.addEventListener('error', function(e) { document.body.dataset.failure = e.message; });
// The answers the page posts, which a test run takes without a server.
const posts = [];
window.fetch = (url, opts) => { posts.push(JSON.parse(opts.body)); return Promise.resolve({ok:true, json:() => Promise.resolve({ok:true})}); };
let updates = 0;
document.addEventListener('looprail-update', () => updates++);
// geometry is where Go drew each part of the graph. This listener runs
// before page.js's, so the first call sees Go's layout with every looprail step
// open, and page.js's must match it once the test opens them all.
const geometry = () => [document.querySelector('svg.flow').getAttribute('viewBox')].concat([...document.querySelectorAll('svg.flow :is(.fl, .sub, .node, .node > .box, .toggle, .e, .elabel)')].map(e =>
 ['transform', 'width', 'height', 'd', 'x', 'y'].map(a => e.getAttribute(a)).join(' ')));
let drawn;
document.addEventListener('DOMContentLoaded', async function () {
 drawn = drawn || geometry();
 const check = (ok, message) => { if (!ok) throw Error(message); };
 const until = async (ok, what) => {
  for (const end = Date.now() + 3000; !ok();) {
   if (Date.now() > end) throw Error('timed out waiting for ' + what);
   await new Promise(resolve => setTimeout(resolve, 10));
  }
 };
 const mode = m => until(() => document.body.dataset.mode === m, m + ' mode');
 const send = async m => { const n = updates; window.feed.onmessage({data:JSON.stringify(m)}); await until(() => updates > n, 'a ' + m.type + ' painted'); };
 const visibleUnit = () => document.querySelector('.panel .unit:not([hidden])');
 const phone = innerWidth < 900;
 const shown = e => !!e && e.getClientRects().length > 0;
 const rect = sel => document.querySelector(sel).getBoundingClientRect();
 // Every control a finger presses is at least 44px tall.
 const touchTargets = where => {
  const small = [...document.querySelectorAll('button, .btn, select, textarea, input:not([type=checkbox]), summary, a.entry, .execution-row, .live-controls label, .others a')]
   .filter(e => shown(e) && e.getBoundingClientRect().height < 44);
  check(!small.length, 'touch targets under 44px in ' + where + ': ' + small.map(e => e.tagName + '.' + e.className + ' "' + e.textContent.slice(0, 30) + '" ' + e.getBoundingClientRect().height).join('; '));
 };
 const panel = () => document.querySelector('button[data-panel]');
 const front = () => [...document.querySelectorAll('.stack .xcard')].pop();
 const order = box => [...box.children].map(c => c.matches('.ess') ? c.querySelector('h4').textContent : c.matches('.statusline') ? 'status' : c.matches('pre.err') ? 'error' : 'other');
 const step = (name, status, extra) => Object.assign({name, path:'w/ticket/ci', status, started:'2026-11-12T01:00:00Z'}, extra);
 const snapshot = {type:'snapshot', run:{state:'running'}, steps:[
  step('w[0]/ticket[710]/ci', 'passed', {loops:2, output:'Recovered ticket #710', recent:[{kind:'log',text:Array.from({length:80}, (_,i) => 'output line ' + i).join('\n')}], attempts:[{kind:'retry', status:'failed', output:'failed attempt only', error:'retry me'}]}),
  step('w[1]/ticket[711]/ci', 'running', {waiting:'capacity: agent'}),
  step('w[1]/ticket[712]/ci', 'pending', {waiting:'dependency: build'})
 ], requests:[{id:'q1', kind:'question', step:'w[1]/ticket[711]/ci', path:'w/ticket/ci', ask:'Continue ticket #711?'}, {id:'q2',kind:'question',step:'w[1]/ticket[712]/ci',path:'w/ticket/ci',ask:'Continue ticket #712?'}]};
 try {
  await until(() => window.feed, 'the event source');
  await send(snapshot);
  check(document.body.dataset.mode === 'graph' && location.hash === '#overview~graph', 'the live page opens on the graph');
  check(document.querySelector('.live-controls input[type="checkbox"]').checked, 'Follow live starts on');
  document.querySelector('[data-mode="overview"]').click(); await mode('overview');
  await send(snapshot);
  check(document.body.dataset.mode === 'overview', 'Follow live took the person out of Overview');
  check(!shown(document.querySelector('.stage')), 'graph hidden on overview');
  check(!document.querySelector('[data-mode="steps"]'), 'the Steps view is still there');
  check(document.querySelectorAll('.request').length === 2, 'concurrent questions');
  const wave = g => document.querySelector('.overview-group[data-group="' + g + '"]');
  check(wave('w[0]') && !wave('w[0]').open && wave('w[1]') && wave('w[1]').open, 'overview groups by wave, with finished waves collapsed');
  check(wave('w[1]').querySelector('summary').textContent.includes('2 needs input'), 'wave counts');
  check(document.documentElement.scrollWidth <= innerWidth, 'page overflows');
  touchTargets('overview');
  const draft = document.querySelector('textarea'); draft.closest('details').open = true; draft.value = 'unsent answer'; draft.focus();
  await send(snapshot);
  check(document.querySelector('textarea') === draft && draft.value === 'unsent answer', 'reconnect lost draft');
  check(wave('w[1]').open, 'live update closed an open wave');
  document.querySelector('[data-mode="graph"]').click(); await mode('graph');
  if (phone) {
   check(!shown(document.querySelector('.outline')) && panel().getAttribute('aria-expanded') === 'false', 'the step list starts open on a phone');
   panel().click();
   check(shown(document.querySelector('.outline')) && getComputedStyle(document.querySelector('.outline')).position === 'fixed' && shown(document.querySelector('.scrim')), 'the step list is not a drawer over the graph on a phone');
  } else {
   check(shown(document.querySelector('.outline')) && rect('.outline').right <= rect('.graph').left && rect('.graph').right <= rect('.side').left, 'Graph does not show the step list, the graph and the dock side by side');
   panel().click();
   check(rect('.outline').width < 80 && panel().getAttribute('aria-expanded') === 'false' && localStorage.getItem('looprail-step-panel') === 'hidden', 'Hide steps did not hide and remember the step list');
   panel().click();
   check(shown(document.querySelector('.outline')) && localStorage.getItem('looprail-step-panel') === 'shown', 'Show steps did not bring the step list back');
  }
  touchTargets('the step list');
  check(getComputedStyle(document.querySelector('.outline > .tree')).display === 'none', 'static outline shown beside the execution list');
  const filter = document.querySelector('.filter'); filter.value = '711'; filter.dispatchEvent(new Event('input'));
  const status = document.querySelector('.status-filter'); status.value = 'asking'; status.dispatchEvent(new Event('change'));
  check(document.querySelectorAll('.execution-row:not([hidden])').length === 1, 'execution search and status filter');
  document.querySelector('.execution-row:not([hidden])').click(); await mode('detail');
  check(document.querySelectorAll('.panel .unit:not([hidden])').length === 1 && visibleUnit().textContent.includes('711'), 'sibling execution leaked into detail');
  check(!phone || document.body.dataset.panel === 'hidden', 'the drawer stayed open over the detail');
  check(shown(document.querySelector('.graph')) && (phone ? rect('.detail').top >= rect('.graph').bottom : rect('.detail').left >= rect('.graph').right), 'the detail is not beside the graph');
  touchTargets('the detail');
  check(!visibleUnit().textContent.includes('Recovered after retry'), 'unresolved work marked recovered');
  const others = document.querySelector('.others');
  check(others && others.getClientRects().length > 0 && others.querySelectorAll('a').length === 1 && others.textContent.includes('ticket[712]'), 'other open question hidden in detail');
  const target = [...document.querySelectorAll('.execution-row')].find(a => a.dataset.name.includes('710')).hash;
  location.hash = target; await until(() => visibleUnit() && visibleUnit().id.includes('710'), 'the 710 execution');
  const recovered = visibleUnit();
  check(recovered.textContent.includes('Recovered after retry'), 'recovered retry label');
  check(order(recovered).slice(0, 5).join() === 'status,Inputs,Outputs,Tokens,Files', 'the detail does not start with the status line, inputs, outputs, tokens and files: ' + order(recovered));
  check([...recovered.querySelectorAll('details.execution')].some(d => d.id.endsWith('-attempt-1') && d.textContent.includes('failed attempt only')), 'independent attempt output');
  check(![...recovered.querySelectorAll('details.execution')].some(d => d.id.endsWith('-attempt-2') && d.textContent.includes('failed attempt only')), 'attempt outputs merged');
  const selected = location.hash;
  const pane = document.querySelector('.detail');
  if (innerWidth < 900) window.scrollTo(0, 120); else pane.scrollTop = 120;
  const readingY = innerWidth < 900 ? window.scrollY : pane.scrollTop;
  await send({type:'step', step:step('w[2]/ticket[713]/ci', 'running')});
  check(location.hash === selected && draft.value === 'unsent answer', 'live update stole selection');
  check(Math.abs((innerWidth < 900 ? window.scrollY : pane.scrollTop) - readingY) < 2, 'live update moved reading position');
  const closed = document.querySelector('.execution-group'); closed.open = false;
  await send({type:'step', step:step('w[1]/ticket[711]/ci', 'running')});
  check(!closed.open, 'live update reopened a closed group');
  document.querySelector('.detail-back').click(); await mode('graph');
  check(filter.value === '711' && status.value === 'asking', 'back lost filters');
  history.back(); await mode('overview');
  history.forward(); await mode('graph');
  check(location.hash !== selected, 'in-page Back added an entry');
  document.querySelector('.execution-row:not([hidden])').click(); await mode('detail');
  document.querySelector('.detail-back').click(); await mode('graph');
  history.back(); await mode('overview');
  location.hash = 'overview~steps'; await mode('graph');
  location.hash = 'step-w.ci~detail~%E0%A4%A'; await mode('detail');
  check(!document.body.dataset.failure && location.hash.startsWith('#step-w.ci'), 'a malformed address stopped routing: ' + document.body.dataset.failure);
  location.hash = '%E0%A4%A~graph'; await mode('graph');
  location.hash = 'step-w.ci'; await mode('detail');
  document.querySelector('[data-mode="graph"]').click(); await mode('graph');
  check(getComputedStyle(document.querySelector('.stage')).display !== 'none', 'graph workspace');
  check(document.documentElement.scrollWidth <= innerWidth, 'graph escaped workspace');
  check(document.querySelector('svg.flow .node.nest.expanded'), 'Follow live did not open the looprail step that holds what runs');
  // Dragging the graph pans the graph and nothing around it.
  const g = document.querySelector('.graph');
  check(/contain/.test(getComputedStyle(g).overscrollBehaviorX) && /contain/.test(getComputedStyle(g).overscrollBehaviorY), 'scrolling past the graph scrolls the page');
  for (let i = 0; i < 4; i++) document.querySelector('[data-graph="in"]').click();
  const pageY = window.scrollY, pageX = window.scrollX, at = [g.scrollLeft, g.scrollTop], gb = g.getBoundingClientRect();
  const cx = gb.left + gb.width / 2, cy = gb.top + gb.height / 2;
  g.dispatchEvent(new PointerEvent('pointerdown', {bubbles:true, button:0, pointerType:'mouse', clientX:cx, clientY:cy}));
  window.dispatchEvent(new PointerEvent('pointermove', {bubbles:true, pointerType:'mouse', clientX:cx - 60, clientY:cy - 40}));
  window.dispatchEvent(new PointerEvent('pointerup', {bubbles:true, pointerType:'mouse'}));
  check((g.scrollLeft !== at[0] || g.scrollTop !== at[1]) && window.scrollY === pageY && window.scrollX === pageX && document.documentElement.scrollWidth <= innerWidth, 'a drag did not pan only the graph: ' + [at, g.scrollLeft, g.scrollTop, pageY, window.scrollY]);
  await new Promise(resolve => setTimeout(resolve, 5));
  document.querySelector('[data-graph="fit"]').click();
  document.querySelector('.live-controls input[type="checkbox"]').click();
  [...document.querySelectorAll('svg.flow .node.nest.expanded > .toggle')].reverse().forEach(t => t.dispatchEvent(new MouseEvent('click', {bubbles:true})));
  const shut = () => [...document.querySelectorAll('svg.flow .node.nest:not(.expanded) > .toggle')].filter(t => !t.parentNode.parentNode.closest('.node.nest:not(.expanded)'));
  check(shut().length === 1 && document.querySelector('svg.flow .node.nest').getBBox().height === +document.querySelector('svg.flow .node.nest').dataset.h, 'looprail steps start closed');
  const box = document.querySelector('.graph').getBoundingClientRect(), pic = document.querySelector('svg.flow').getBoundingClientRect();
  check(Math.abs((pic.left + pic.right) - (box.left + box.right)) < 4 && Math.abs((pic.top + pic.bottom) - (box.top + box.bottom)) < 4, 'graph not centred');
  for (let t; (t = shut()[0]);) { const before = location.hash; t.dispatchEvent(new MouseEvent('click', {bubbles:true})); check(location.hash === before && t.getAttribute('aria-expanded') === 'true', 'toggle did not open its run block'); }
  window.looprailGraph.unwrapped();
  const opened = geometry(), wide = document.querySelector('svg.flow').viewBox.baseVal;
  const wideW = wide.width, wideH = wide.height;
  // In a tall, narrow box the open graph wraps into rows, with no two boxes
  // of one picture overlapping.
  const graphBox = document.querySelector('.graph');
  graphBox.style.cssText = 'flex: none; width: 300px; height: 1400px; max-height: none';
  document.querySelector('[data-graph="fit"]').click();
  const tall = document.querySelector('svg.flow').viewBox.baseVal;
  check(tall.width < wideW && tall.height > wideH, 'a wide graph in a narrow box did not wrap into rows: ' + [tall.width, tall.height, wideW, wideH]);
  const xy = n => n.getAttribute('transform').match(/-?\d+/g).map(Number);
  document.querySelectorAll('svg.flow .fl').forEach(fl => {
    const boxes = [...fl.querySelectorAll(':scope > .node')].map(n => { const [x, y] = xy(n), b = n.querySelector(':scope > .box'); return [x, y, x + +b.getAttribute('width'), y + +b.getAttribute('height')]; });
    boxes.forEach((a, i) => boxes.slice(i + 1).forEach(b => check(a[2] <= b[0] || b[2] <= a[0] || a[3] <= b[1] || b[3] <= a[1], 'boxes overlap: ' + a + ' and ' + b)));
  });
  graphBox.style.cssText = '';
  document.querySelector('[data-graph="fit"]').click();
  check(opened.length === drawn.length && opened.every((g, i) => g === drawn[i]), 'page.js laid the open graph out unlike graph.go: ' + opened.find((g, i) => g !== drawn[i]) + ' != ' + drawn[opened.findIndex((g, i) => g !== drawn[i])]);
  const inputs = {'w[0]/': {title:'Wave one'}, 'w[0]/ticket/': {ticket:'710'}, 'w[1]/ticket/': {ticket:'711'}, 'w[0]/ticket[710]/': {ticket:'710'}};
  await send({type:'run', run:{state:'running', inputs}});
  await send({type:'step', step:Object.assign({}, snapshot.steps[0], {outputs:{summary:'all green', report:'line one\nline two'}})});
  await send({type:'run', run:{state:'running', inputs}});
  const lines = path => [...document.querySelectorAll('svg.flow .node[data-path="' + path + '"] > .nin')];
  const said = t => [...t.childNodes].pop().textContent;
  check(lines('w/ci').length === 1 && said(lines('w/ci')[0]) === 'title: Wave one', 'a box does not show the input it reads: ' + lines('w/ci').map(said));
  check(lines('w/ticket/ci').length === 1 && said(lines('w/ticket/ci')[0]) === 'ticket: 2 values' && /710\n711/.test(lines('w/ticket/ci')[0].textContent), 'the items\' values do not show as a count');
  const childCi = document.querySelector('svg.flow .node[data-path="w/ci"]');
  check(+childCi.querySelector(':scope > .box').getAttribute('height') === +childCi.dataset.h0 + 15, 'the box did not grow for its input line');
  const first = document.querySelector('svg.flow .node.nest > .toggle');
  first.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', bubbles:true}));
  check(first.getAttribute('aria-expanded') === 'false' && !first.parentNode.classList.contains('expanded'), 'Enter did not close a looprail step');
  const drill = document.querySelector('[aria-label="Drill into a run group"]'); drill.value = drill.options[1].value; drill.dispatchEvent(new Event('change'));
  document.querySelector('[data-graph="in"]').click(); document.querySelector('[data-graph="out"]').click(); document.querySelector('[data-graph="parent"]').click(); document.querySelector('[data-graph="focus"]').click(); document.querySelector('[data-graph="fit"]').click();
  const ciBox = document.querySelector('svg.flow .node[data-path="w/ticket/ci"]');
  check(document.querySelectorAll('.dock .act').length === 3, 'the dock lists what runs or asks now: ' + [...document.querySelectorAll('.dock .act')].map(a => a.dataset.name).join(', '));
  check(ciBox.classList.contains('many') && /of 4/.test(ciBox.querySelector('.ncount').textContent), 'a box run four times shows its count');
  const stepView = document.querySelector('[data-graph="step"]');
  ciBox.dispatchEvent(new MouseEvent('click', {bubbles:true}));
  check(document.body.dataset.mode === 'graph' && ciBox.classList.contains('sel') && !stepView.disabled && stepView.textContent === 'Step view: ci', 'a click did not select the box: ' + stepView.textContent);
  check(document.body.dataset.mode === 'graph' && !document.querySelector('.deck').hidden, 'picking a box in the live graph left the graph');
  const dealt = () => document.querySelector('.deckcount').textContent;
  check(dealt() === '2 of 4 executions' && document.querySelector('.stack .xcard .xname').textContent === 'w[1]/ticket[711]/ci', 'the deck opens on the running execution: ' + dealt());
  document.querySelector('.deck').dispatchEvent(new KeyboardEvent('keydown', {key:'ArrowRight', bubbles:true}));
  check(dealt() === '3 of 4 executions' && document.body.dataset.mode === 'graph', 'arrow did not flip the deck');
  document.querySelector('[aria-label="Previous execution"]').click();
  check(dealt() === '2 of 4 executions', 'previous did not flip back');
  await send({type:'live', name:'w[1]/ticket[711]/ci', line:{kind:'tool', text:'call: Read /w/notes.md'}});
  await send({type:'live', name:'w[1]/ticket[711]/ci', line:{kind:'tool', text:'done: Read /w/notes.md'}});
  await send({type:'live', name:'w[1]/ticket[711]/ci', line:{kind:'file', text:'/w/notes.md\nthe notes'}});
  check(front().querySelectorAll('.fl-tool').length === 1 && front().querySelector('.fl-tool.fl-done'), 'a finished tool call is one line');
  check(front().querySelector('.fl-file summary').textContent.includes('/w/notes.md') && front().querySelector('.fl-file pre').textContent === 'the notes', 'a file read shows its text');
  check(document.querySelector('.act.on') && document.querySelector('.act.on').dataset.name === 'w[1]/ticket[711]/ci', 'the strip marks the dealt execution');
  check(order(front()).slice(0, 5).join() === 'status,Inputs,Outputs,Tokens,Files', 'the deck card does not start with the status line, inputs, outputs, tokens and files: ' + order(front()));
  touchTargets('the deck');
  document.querySelector('.live-controls .btn').click();
  check(document.body.dataset.mode === 'graph', 'Jump to active left the graph');
  document.querySelector('.deckhead .btn:last-child').click();
  check(document.querySelector('.deck').hidden, 'Close kept the deck');
  // A failed box opens its failure in a modal with a button per choice.
  const failAsk = 'Step ci failed: exit status 1\nthe whole trace. Continue, or stop?';
  await send({type:'step', step:Object.assign(step('w[2]/ci', 'running'), {path:'w/ci', output:'Checked half of it'})});
  await send({type:'request', request:{id:'f1', kind:'question', step:'w[2]/ci', path:'w/ci', ask:failAsk, failure:{error:'exit status 1\nthe whole trace', summary:'could not generate summary'}}});
  const failBox = document.querySelector('svg.flow .node[data-path="w/ci"]'), dialog = document.querySelector('dialog.failmodal');
  failBox.dispatchEvent(new MouseEvent('click', {bubbles:true}));
  check(dialog.open && dialog.querySelector('pre.err').textContent === 'exit status 1\nthe whole trace' && dialog.querySelector('pre.summary').textContent === 'could not generate summary', 'a failed box did not open its failure: ' + dialog.textContent);
  const buttons = () => [...dialog.querySelectorAll('.actions .btn')].map(b => b.textContent);
  check(buttons().join() === 'Continue,Stop the run' && !dialog.querySelector('textarea'), 'the modal does not offer Continue and Stop: ' + buttons());
  touchTargets('the failure modal');
  dialog.querySelector('.actions .btn').click();
  await until(() => !dialog.open, 'the modal to close once answered');
  check(JSON.stringify(posts.pop()) === JSON.stringify({text:'continue', id:'f1'}), 'Continue did not post the text answer');
  await send({type:'closed', id:'f1'});
  await send({type:'request', request:{id:'f2', kind:'question', step:'w[2]/ci', path:'w/ci', ask:failAsk, choices:['retry', {action:'x'}, 'skip', 'stop'], failure:{error:'exit status 1'}}});
  const card = [...document.querySelectorAll('.request.failure')].find(f => f.dataset.id === 'f2');
  check(shown(card), 'the failure request is not in Graph');
  card.querySelector('.actions .btn').click();
  check(dialog.open && buttons().join() === 'Retry Step,Skip,Stop' && !dialog.querySelector('textarea') && !dialog.querySelector('pre.summary'), 'a failure request did not open the modal with its choices: ' + buttons());
  check(!/investigat/i.test(dialog.textContent), 'the modal offers investigate');
  dialog.querySelector('.actions .btn').click();
  await until(() => !dialog.open, 'the modal to close once retried');
  check(JSON.stringify(posts.pop()) === JSON.stringify({action:'retry', id:'f2'}), 'Retry Step did not post the action alone');
  await send({type:'closed', id:'f2'});
  await send({type:'request', request:{id:'f3', kind:'question', step:'w[2]/ci', path:'w/ci', ask:failAsk, choices:['retry', 'skip', 'stop', 'feedback', 'ask'], failure:{error:'exit status 1', reply:'The flag is wrong.'}}});
  failBox.dispatchEvent(new MouseEvent('click', {bubbles:true}));
  check(dialog.open && buttons().join() === 'Retry Step,Skip,Stop,Feedback,Ask' && dialog.querySelector('textarea') && dialog.querySelector('pre.summary').textContent === 'The flag is wrong.', 'the modal does not offer feedback and ask: ' + buttons());
  dialog.querySelector('textarea').value = 'try the other flag';
  dialog.querySelector('.actions .btn[data-action="feedback"]').click();
  await until(() => !dialog.open, 'the modal to close once the feedback went');
  check(JSON.stringify(posts.pop()) === JSON.stringify({action:'feedback', text:'try the other flag', id:'f3'}), 'Feedback did not post its text');
  await send({type:'closed', id:'f3'});
  // A string input is a multiline box; a number stays a single line.
  await send({type:'request', request:{id:'i1', kind:'inputs', fields:[{name:'idea', type:'string', describe:'text'}, {name:'count', type:'int', describe:'integer'}]}});
  const inForm = [...document.querySelectorAll('.request')].find(f => f.dataset.id === 'i1');
  const idea = inForm.elements.namedItem('idea'), count = inForm.elements.namedItem('count');
  check(idea.tagName === 'TEXTAREA' && idea.rows > 1 && count.tagName === 'INPUT', 'a string input is not a multiline box: ' + idea.tagName + ' ' + count.tagName);
  idea.value = 'one\ntwo'; count.value = '3';
  idea.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', ctrlKey:true, bubbles:true}));
  await until(() => posts.length, 'Ctrl+Enter to send the inputs');
  check(JSON.stringify(posts.pop()) === JSON.stringify({values:{idea:'one\ntwo', count:'3'}, id:'i1'}), 'the inputs did not post the multiline text');
  await send({type:'closed', id:'i1'});
  // A failed box the run no longer asks about still opens its failure,
  // with nothing to answer.
  await send({type:'step', step:Object.assign(step('w[2]/ci', 'failed'), {path:'w/ci', error:'exit status 1', output:'Checked half of it'})});
  failBox.dispatchEvent(new MouseEvent('click', {bubbles:true}));
  check(dialog.open && dialog.querySelector('pre.err').textContent === 'exit status 1' && !dialog.querySelector('pre.summary') && !buttons().length, 'a failed box with no request did not open its failure: ' + dialog.textContent);
  dialog.querySelector('.failhead .btn').click();
  await until(() => !dialog.open, 'the modal to close');
  // Follow live keeps the deck on what runs, and Jump to active finds it
  // once Follow live is off.
  const followBox = document.querySelector('.live-controls input[type="checkbox"]');
  followBox.click();
  check(followBox.checked && front().querySelector('.xname').textContent === 'w[1]/ticket[711]/ci', 'Follow live did not deal what runs: ' + front().querySelector('.xname').textContent);
  await send({type:'closed', id:'q1'});
  await send({type:'step', step:step('w[1]/ticket[711]/ci', 'passed')});
  check(front().querySelector('.xname').textContent === 'w[1]/ticket[712]/ci', 'Follow live left the deck on a finished execution: ' + front().querySelector('.xname').textContent);
  followBox.click();
  await send({type:'closed', id:'q2'});
  await send({type:'step', step:step('w[1]/ticket[712]/ci', 'passed')});
  check(!followBox.checked && front().querySelector('.xname').textContent === 'w[1]/ticket[712]/ci', 'the deck moved with Follow live off');
  document.querySelector('.live-controls .btn').click();
  check(front().querySelector('.xname').textContent !== 'w[1]/ticket[712]/ci' && document.body.dataset.mode === 'graph', 'Jump to active did not deal what runs');
  // Follow live deals what starts after a pause with nothing running, and
  // outside the graph it opens the running step's output.
  followBox.click();
  check(front().querySelector('.xname').textContent === 'w[2]/ticket[713]/ci', 'Follow live did not deal what runs: ' + front().querySelector('.xname').textContent);
  await send({type:'step', step:step('w[2]/ticket[713]/ci', 'passed')});
  await send({type:'step', step:step('w[2]/ticket[714]/ci', 'running', {recent:[{kind:'message', text:'working on 714'}]})});
  check(front().querySelector('.xname').textContent === 'w[2]/ticket[714]/ci', 'Follow live did not deal the step that started after a pause: ' + front().querySelector('.xname').textContent);
  document.querySelector('[data-mode="overview"]').click(); await mode('overview');
  await send({type:'live', name:'w[2]/ticket[714]/ci', line:{kind:'message', text:'still on 714'}});
  await mode('detail');
  const output714 = document.getElementById('execution-' + encodeURIComponent('w[2]/ticket[714]/ci') + '-output');
  check(output714 && output714.open && shown(output714) && output714.textContent.includes('still on 714'), 'Follow live did not open the running step\'s output');
  followBox.click();
  document.querySelector('[data-mode="graph"]').click(); await mode('graph');
  await send({type:'step', step:step('w[2]/ticket[714]/ci', 'passed')});
  document.querySelector('.deckhead .btn:last-child').click();
  ciBox.dispatchEvent(new MouseEvent('click', {bubbles:true}));
  stepView.click(); await mode('detail');
  const unit710 = document.getElementById('execution-' + encodeURIComponent('w[0]/ticket[710]/ci'));
  const pairs = unit710 ? [...unit710.querySelectorAll('dl.vals dt')].map(dt => dt.textContent + '=' + dt.nextElementSibling.textContent) : [];
  check(pairs.includes('inputs.ticket=710'), 'the detail does not show the value of the input the step reads: ' + pairs);
  check(pairs.includes('summary=all green') && unit710.querySelector('dl.vals pre') && unit710.querySelector('dl.vals pre').textContent === 'line one\nline two', 'the detail does not show the step\'s outputs: ' + pairs);
  check(location.hash === '#' + ciBox.dataset.id, 'Step view did not open the selected step');
  await send({type:'step', step:step('w[3]/ticket[x~y]/ci', 'passed')});
  const tilde = [...document.querySelectorAll('.execution-row')].find(a => a.dataset.name.includes('x~y'));
  tilde.click(); await until(() => visibleUnit() && visibleUnit().id.includes('x~y'), 'the execution of a step named with ~');
  check(document.querySelectorAll('.panel .unit:not([hidden])').length === 1, 'a step named with ~ shows its siblings');
  document.querySelector('[data-mode="graph"]').click(); await mode('graph');
  document.querySelector('[data-mode="overview"]').click(); await mode('overview');
  check(!document.body.dataset.failure, document.body.dataset.failure);
  document.querySelectorAll('.request details').forEach(d => d.open = false);
  if (new URLSearchParams(location.search).get('screen') === 'detail') {
   location.hash = document.querySelector('.execution-row').hash; await mode('detail');
   document.querySelector('.panel details.execution').open = true;
  }
  if (new URLSearchParams(location.search).get('screen') === 'failure') {
   document.querySelector('[data-mode="graph"]').click(); await mode('graph');
   await send({type:'request', request:{id:'f3', kind:'question', step:'w[2]/ci', path:'w/ci', ask:'Step ci failed: exit status 2: go test ./... failed in example/cmd/looprail. Continue, or stop?'}});
   document.querySelector('svg.flow .node[data-path="w/ci"]').dispatchEvent(new MouseEvent('click', {bubbles:true}));
  }
  document.body.dataset.test = 'passed';
 } catch(e) { document.body.dataset.test = 'failed: ' + e.stack; }
});
