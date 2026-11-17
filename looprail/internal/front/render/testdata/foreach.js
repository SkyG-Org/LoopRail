window.EventSource = class {
 constructor() { window.feed = this; }
 close() {}
};
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
window.fetch = () => Promise.resolve({ok:true, json:() => Promise.resolve({ok:true})});
let updates = 0;
document.addEventListener('looprail-update', () => updates++);
document.addEventListener('DOMContentLoaded', async function () {
 const check = (ok, message) => { if (!ok) throw Error(message); };
 const until = async (ok, what) => {
  for (const end = Date.now() + 3000; !ok();) {
   if (Date.now() > end) throw Error('timed out waiting for ' + what);
   await new Promise(resolve => setTimeout(resolve, 10));
  }
 };
 const send = async m => { const n = updates; window.feed.onmessage({data:JSON.stringify(m)}); await until(() => updates > n, 'a ' + m.type + ' painted'); };
 const items = [
  {index:0, label:'{"name":"a long check name"}', status:'passed', output:'first ok', started:'2026-11-12T01:00:00Z', finished:'2026-11-12T01:00:03Z'},
  {index:1, status:'failed', error:'second broke', started:'2026-11-12T01:00:00Z', finished:'2026-11-12T01:00:02Z'},
  {index:2, label:'{"name":"format"}', status:'running', started:'2026-11-12T01:00:03Z'}
 ];
 const base = {name:'check', path:'check', kind:'shell', status:'running', started:'2026-11-12T01:00:00Z', items,
  recent:[{kind:'log', item:0, text:'zero says hi'}, {kind:'log', item:2, text:'two says hi'}]};
 try {
  await until(() => window.feed, 'the event source');
  await send({type:'snapshot', run:{state:'running'}, steps:[base], requests:[]});
  const nest = document.querySelector('svg.flow .node.nest[data-foreach]');
  check(nest && nest.querySelector('.fic') && nest.dataset.path === 'check', 'the for_each step is not a nested box with an icon');
  const boxes = () => [...nest.querySelectorAll(':scope > .sub > .fl > .node.item')];
  check(boxes().length === 3 && boxes().map(b => b.dataset.item).join() === '0,1,2', 'one box per item: ' + boxes().length);
  check(boxes()[0].querySelector('.nname').textContent === '{"name":"a long che…' && boxes()[1].querySelector('.nname').textContent === 'item 1' && boxes()[2].querySelector('.nname').textContent === '{"name":"format"}' && boxes()[2].getAttribute('aria-label') === '{"name":"format"}', 'an item box is not named by its value');
  check(boxes()[1].classList.contains('st-failed') && boxes()[2].classList.contains('st-running'), 'an item box does not show its state');
  check(nest.getBBox().height === +nest.dataset.h, 'the for_each box does not start closed');
  nest.querySelector(':scope > .toggle').dispatchEvent(new MouseEvent('click', {bubbles:true}));
  check(nest.classList.contains('expanded') && boxes().every(b => b.getClientRects().length > 0), 'the for_each box did not open on its items');
  const ys = boxes().map(b => b.getBoundingClientRect().top);
  check(ys[0] < ys[1] && ys[1] < ys[2], 'the item boxes are not stacked');
  boxes()[1].dispatchEvent(new MouseEvent('click', {bubbles:true}));
  const deck = document.querySelector('.deck');
  check(!deck.hidden && deck.querySelector('.decktitle').textContent.endsWith('· item 1'), 'picking an item did not open its own card');
  check(deck.querySelector('.deckcount').textContent === '2 of 3 items' && deck.querySelector('.xcard .err').textContent === 'second broke', 'the item card shows the step rather than the item');
  check(boxes()[1].classList.contains('picked') && !nest.classList.contains('picked'), 'the picked item is not marked');
  document.querySelector('[aria-label="Next item"]').click();
  check(deck.querySelector('.decktitle').textContent.endsWith('· {"name":"format"}'), 'the item card is not named by its value');
  check(deck.querySelector('.deckcount').textContent === '3 of 3 items' && deck.querySelector('.xcard .feed').textContent.includes('two says hi') && !deck.querySelector('.xcard .feed').textContent.includes('zero says hi'), 'the next item shows another item\'s lines');
  const card = document.querySelector('.cards > .card[data-path="check"]');
  const unit = card.querySelector('.live .itemunit#' + CSS.escape('execution-check-item-1'));
  check(unit && unit.textContent.includes('second broke') && card.querySelectorAll('.live .itemunit').length === 3, 'the step card does not list its items open');
  document.body.dataset.test = 'passed';
 } catch(e) { document.body.dataset.test = 'failed: ' + e.stack; }
});
