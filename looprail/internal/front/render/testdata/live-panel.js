// live-panel.js checks the trail's frame of live-trail-panel.js on the
// live page of ship.toml, with a stand-in mounted in it. Unmounted, the
// page is as it was. On a desktop the panel sits right of the Line, which
// is redrawn narrower; its grip drags the width between the minimum and
// 70% of the window, shuts it past the minimum and opens it when dragged
// out; a double-click resets it; and the arrows, Shift, Enter, Home and End
// work on the focused grip. On a phone it is a sheet whose handle snaps to
// peek, half and full when dragged and cycles them when tapped, whose fold
// button hides it, and whose peek bar says what it was given. It leaves a
// step's details. With ?phase=reload it checks the width and the collapse saved
// by the first phase.
document.addEventListener('DOMContentLoaded', async function () {
 const P = looprail.panel;
 const host = $('.railhost'), line = $('.railhost > .line'), lp = () => $('.lp');
 const box = el => el.getBoundingClientRect();
 const near = (a, b, what) => check(Math.abs(a - b) <= 2, what + ' is ' + a + ', not ' + b);
 const shown = el => !!(el && el.offsetParent);
 const told = [];
 document.addEventListener('looprail-panel', e => told.push(e.detail));
 let drawn = 0;
 document.addEventListener('looprail-line-drawn', () => drawn++);
 const frame = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
 const pointer = (el, type, x, y) => el.dispatchEvent(new PointerEvent(type, {
  bubbles: true, cancelable: true, pointerId: 7, pointerType: 'touch', isPrimary: true, button: 0, buttons: type === 'pointerup' ? 0 : 1, clientX: x, clientY: y
 }));
 const key = (el, k, shift) => el.dispatchEvent(new KeyboardEvent('keydown', { key: k, shiftKey: !!shift, bubbles: true, cancelable: true }));
 const wide = innerWidth >= 900, max = Math.round(innerWidth * 0.7);
 const reload = new URLSearchParams(location.search).get('phase') === 'reload';

 await until(() => document.body.dataset.rail === 'on' && $('.rl-item'), 'the Line view');
 if (reload) {
  const m = P.mount();
  check(m && P.collapsed(), 'the saved collapse is gone after a reload');
  check(host.classList.contains('lp-shut') && shown($('.lp-open')), 'the collapsed panel has no button to open it after a reload');
  if (wide) {
   check(P.width() === 620, 'the saved width is ' + P.width() + ' after a reload, not 620');
   near(box(lp()).width, 44, 'the collapsed panel after a reload');
   click($('.lp-open'));
   await until(() => Math.abs(box(lp()).width - 620) <= 1, 'the saved width when opened');
  } else {
   check(!shown($('.lp-peek')), 'the hidden sheet shows after a reload');
  }
  pass();
  return;
 }

 check(!host.classList.contains('has-lp') && (!lp() || lp().hidden) && !shown($('.lp-grip')), 'the panel shows with nothing mounted');
 near(box(line).width, box(host).width, 'the width of the Line with nothing mounted');
 near(box(line).height, box(host).height, 'the height of the Line with nothing mounted');
 const W0 = box(line).width, H = box(host).height;
  const m = P.mount();
 check(m && m.head && m.body && lp().contains(m.head) && lp().contains(m.body), 'mount did not answer where to put a head and a body');
 m.head.innerHTML = '<b class="stand-in">Trail</b>';
 m.body.innerHTML = '<div class="stand-in" style="height: 3000px">A stand-in for the trail.</div>';
 check(!lp().hidden && host.classList.contains('has-lp'), 'the panel is hidden after a mount');
 check(P.mount().body === m.body, 'a second mount answered another body');
 P.peek('review · thinking');
 check($('.lp-peek-t').textContent === 'review · thinking', 'the peek bar does not say what it was given');

 // goDetail checks an address of the old Graph view keeps the panel on the
 // Line, and the panel leaves a step's details and comes back on the Line.
 const goDetail = async () => {
  location.hash = '#overview~graph';
  await until(() => document.body.dataset.rail === 'on' && shown(lp()), 'the panel on the Line from ~graph');
  location.hash = '#step-code';
  await until(() => document.body.dataset.mode === 'detail', 'the details of code');
  check(!shown(lp()) && !shown($('.lp-open')), 'the panel shows beside a step\'s details');
  location.hash = '#overview~line';
  await until(() => document.body.dataset.rail === 'on' && shown(lp()), 'the panel back on the Line view');
 };

 if (wide) {
  await until(() => Math.abs(box(lp()).width - 460) <= 1, 'the panel at 460 px');
  near(box(line).width, W0 - 460, 'the Line beside the panel');
  check(box(lp()).left >= box(line).right - 1, 'the panel is not right of the Line');
  check(box($('.rl-body')).right <= box(line).right, 'the stops of the Line run under the panel');
  check(P.width() === 460 && !P.collapsed(), 'the panel does not start at 460 px, open');

  const grip = $('.lp-grip'), badge = $('.lp-wd'), y = box(grip).top + 200;
  check(shown(grip) && getComputedStyle(grip).cursor === 'col-resize', 'the grip has no col-resize cursor');
  check(grip.getAttribute('role') === 'separator' && grip.getAttribute('aria-valuemin') === '300' && grip.getAttribute('aria-valuemax') === String(max) && grip.getAttribute('aria-valuenow') === '460',
   'the grip does not say its value, minimum and maximum');
  let x0 = box(grip).left + box(grip).width / 2;
  pointer(grip, 'pointerdown', x0, y);
  let n = drawn;
  pointer(grip, 'pointermove', x0 - 100, y);
  pointer(grip, 'pointermove', x0 - 200, y);
  check(P.width() === 660 && host.classList.contains('lp-dragging') && badge.textContent === '660px' && !badge.hidden, 'a drag to 660 px shows ' + P.width() + ', ' + badge.textContent);
  near(box(line).width, W0 - 660, 'the Line beside the dragged panel');
  pointer(grip, 'pointermove', x0 - 2000, y);
  check(P.width() === max && /max/.test(badge.textContent), 'a drag past 70% of the window gives ' + P.width() + ', not ' + max);
  // The Line's column is 720 px at most, so its track is drawn again once
  // the Line is narrower than that.
  const track = () => { const w = box($('.rl-body')).width; return w < 700 && w <= box(line).width && Math.abs(+$('.rl-svg').getAttribute('width') - w) <= 1; };
  // The track redraws from a ResizeObserver and then a frame, and a busy
  // machine paints frames further apart than until's virtual time allows.
  await frame();
  await frame();
  await until(() => drawn > n && track(), 'the track of the Line redrawn while the grip is dragged');
  pointer(grip, 'pointermove', x0 + 190, y);
  check(P.width() === 300 && !P.collapsed() && /min/.test(badge.textContent), 'a drag just under the minimum gives ' + P.width());
  pointer(grip, 'pointermove', x0 + 230, y);
  check(P.collapsed() && badge.classList.contains('is-snap'), 'a drag past the minimum does not shut the panel');
  pointer(grip, 'pointerup', x0 + 230, y);
  check(!host.classList.contains('lp-dragging') && badge.hidden, 'the drag did not end');
  check(localStorage.getItem('looprail-trail-collapsed') === '1', 'the collapse was not saved');
  await until(() => Math.abs(box(lp()).width - 44) <= 1, 'the shut panel at 44 px');
  check(shown($('.lp-open')) && !shown($('.lp-body')), 'the shut panel shows its body or no button to open it');
  near(box(line).width, W0 - 44, 'the Line beside the shut panel');

  x0 = box(grip).left + box(grip).width / 2;
  pointer(grip, 'pointerdown', x0, y);
  pointer(grip, 'pointermove', x0 - 150, y);
  check(P.collapsed(), 'a short drag out opened the panel');
  pointer(grip, 'pointermove', x0 - 300, y);
  pointer(grip, 'pointerup', x0 - 300, y);
  check(!P.collapsed() && P.width() === 344, 'a drag out of the shut edge gives ' + P.width() + ', not 344 and open');
  check(localStorage.getItem('looprail-trail-width') === '344' && localStorage.getItem('looprail-trail-collapsed') === '', 'the width after the drag was not saved');
  grip.dispatchEvent(new MouseEvent('dblclick', { bubbles: true, cancelable: true }));
  check(P.width() === 460, 'a double-click gives ' + P.width() + ', not 460');

  grip.focus();
  const keys = [['ArrowLeft', false, 480], ['ArrowLeft', true, 560], ['ArrowRight', false, 540], ['ArrowRight', true, 460], ['Home', false, 300]];
  for (const [k, shift, w] of keys) {
   key(grip, k, shift);
   check(P.width() === w && grip.getAttribute('aria-valuenow') === String(w), (shift ? 'Shift ' : '') + k + ' gives ' + P.width() + ', not ' + w);
  }
  key(grip, 'ArrowRight');
  check(P.collapsed() && grip.getAttribute('aria-valuetext') === 'collapsed', 'ArrowRight at the minimum does not shut the panel');
  key(grip, 'Enter');
  check(!P.collapsed() && P.width() === 300, 'Enter does not open the panel');
  key(grip, 'End');
  check(P.width() === max, 'End gives ' + P.width() + ', not ' + max);
  key(grip, 'Enter');
  check(P.collapsed(), 'Enter does not shut the panel');
  key(grip, 'Enter');
  check(!P.collapsed() && told.length && told[told.length - 1].width === max && told[told.length - 1].collapsed === false, 'looprail-panel did not tell the width');

  click($('.lp-top .lp-fold'));
  check(P.collapsed() && told[told.length - 1].collapsed, 'the collapse button does not shut the panel');
  click($('.lp-open'));
  check(!P.collapsed(), 'the open button does not open the panel');
  P.collapse();
  check(P.collapsed(), 'collapse() does not shut the panel');
  P.open();
  check(!P.collapsed(), 'open() does not open the panel');

  await goDetail();
  key(grip, 'Home');
  for (let i = 0; i < 4; i++) key(grip, 'ArrowLeft', true);
  key(grip, 'Enter');
  check(P.width() === 620 && P.collapsed(), 'the panel to save is ' + P.width() + ', collapsed ' + P.collapsed());
  pass();
  return;
 }

 const handle = $('.lp-peek'), room = () => box(host).height, height = () => box(lp()).height;
 check(!shown($('.lp-grip')) && !shown($('.lp-top .lp-fold')) && shown(handle), 'the phone shows the grip, or no handle');
 check(P.sheet() === 'peek', 'the sheet starts at ' + P.sheet());
 await until(() => Math.abs(height() - 52) <= 1, 'the sheet at peek');
 near(box(line).height, H - 52, 'the Line above the peek bar');
 check(box(line).bottom <= box(lp()).top + 1, 'the peek bar covers the Line');
 near(box(line).width, W0, 'the width of the Line above the sheet');

 const settle = async (s, h) => {
  check(P.sheet() === s && host.dataset.lpSheet === s, 'the sheet is ' + P.sheet() + ', not ' + s);
  // The sheet eases to its height: end the transition at once, as headless
  // Chromium may not run it to its end.
  lp().getAnimations().forEach(a => a.finish());
  await until(() => Math.abs(height() - h) <= 2, 'the sheet at ' + s);
 };
 const tap = () => { const r = box(handle); pointer(handle, 'pointerdown', r.left + 60, r.top + 10); pointer(handle, 'pointerup', r.left + 60, r.top + 10); };
 tap();
 await settle('half', room() * 0.55);
 check(told[told.length - 1].sheet === 'half', 'looprail-panel did not tell the sheet');
 tap();
 await settle('full', room());
 tap();
 await settle('peek', 52);

 const pull = async (to, s, h) => {
  const r = box(handle), x = r.left + 60, from = lp().offsetHeight;
  pointer(handle, 'pointerdown', x, r.top + 10);
  pointer(handle, 'pointermove', x, r.top - 20);
  pointer(handle, 'pointermove', x, to);
  check(host.classList.contains('lp-pulling') && lp().style.height, 'the handle does not drag the sheet');
  near(height(), Math.max(52, Math.min(room(), from + r.top + 10 - to)), 'the height of the dragged sheet');
  pointer(handle, 'pointerup', x, to);
  check(!host.classList.contains('lp-pulling') && !lp().style.height, 'the drag of the sheet did not end');
  await settle(s, h);
 };
 await pull(box(host).top + 40, 'full', room());
 await pull(box(host).bottom - room() * 0.5, 'half', room() * 0.55);
 await pull(box(host).bottom - 30, 'peek', 52);
 handle.focus();
 key(handle, 'Enter');
 await settle('half', room() * 0.55);
 P.sheet(/** @type {looprail.panel.Sheet} */ (/** @type {string} */ ('nowhere')));
 check(P.sheet() === 'half', 'sheet() took a state that is none');
 P.sheet('peek');
 await settle('peek', 52);

 click($('.lp-peek .lp-fold'));
 check(P.collapsed() && host.classList.contains('lp-shut'), 'the fold button does not hide the sheet');
 check(!shown(handle) && shown($('.lp-open')), 'the hidden sheet shows, or nothing brings it back');
 near(box(line).height, H, 'the Line with the sheet hidden');
 click($('.lp-open'));
 check(!P.collapsed() && shown(handle), 'the open button does not bring the sheet back');
 await until(() => Math.abs(height() - 52) <= 1, 'the sheet back at peek');

 await goDetail();
 P.collapse();
 check(localStorage.getItem('looprail-trail-collapsed') === '1', 'the collapse was not saved');
 pass();
});
