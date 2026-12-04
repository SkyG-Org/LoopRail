// live-io.js checks In and out, window.looprailIO, as a modal of the shell
// window.looprailModal on a run of ship.toml: a pink bottom modal named
// detail, a labelled dialog, the page behind inert and not scrolling,
// focus moved in, kept in and given back, its foot with Close in view, a
// sheet up from the bottom on a phone and centred on a desktop; Esc, the
// scrim, the head's button and Close each close it; open answers null for
// a node no one drew and while another modal of the shell is open; and an
// Answer in it closes it before the looprail-answer it sends is heard,
// which then opens the question's modal.
document.addEventListener('DOMContentLoaded', async function () {
 const M = window.looprailModal, IO = window.looprailIO;
 const visible = e => !!e && e.getClientRects().length > 0;
 const key = (target, k, shift) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, shiftKey: !!shift, bubbles: true, cancelable: true }));
 const settle = root => root.getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
 const stop = path => $(`.railhost .rl-item[data-path="${path}"]`);
 const iob = path => $(':scope > .rl-row .rl-iob', stop(path));
 const ago = s => new Date(Date.now() - s * 1000).toISOString();
 const phone = innerWidth < 900, rem = parseFloat(getComputedStyle(document.documentElement).fontSize);

 await until(() => document.body.dataset.rail === 'on' && iob('notify'), 'the In and out button of notify');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship', inputs: { '': { task: 'Add a button' } } }, requests: [], limits: {},
  steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'passed', started: ago(60), finished: ago(50), outputs: { notes: 'two **bugs**', n: 2 } },
   { name: 'notify', path: 'notify', kind: 'api', status: 'running', started: ago(5), recent: Array.from({ length: 80 }, (_, i) => ({ kind: 'command', text: 'curl ' + i })) }] });

 // A pink bottom modal of the shell, named detail, that keeps its parts'
 // class names.
 const ov = $('.lio-ov'), sheet = $('.lio-sheet', ov);
 check(ov && ov.matches('.lm-ov') && ov.dataset.el === 'detail' && ov.dataset.size === 'bottom' && ov.dataset.tint === 'io' && ov.hidden, 'In and out is not a pink bottom modal of the shell named detail');
 check(sheet && sheet.matches('.lm-sheet') && sheet.getAttribute('role') === 'dialog' && sheet.getAttribute('aria-modal') === 'true' && sheet.getAttribute('aria-labelledby') === 'lio-title' && $('#lio-title', sheet), 'In and out is not a labelled modal dialog');
 check($('.lio-head', sheet).matches('.lm-head') && $('.lio-x', $('.lio-head', sheet)) && $('.lio-body', sheet).matches('.lm-body') && $('.lio-foot', sheet).matches('.lm-foot') && $('.lio-foot .lio-close', sheet), 'In and out lacks its head, body, or foot with Close');
 check(!document.body.classList.contains('lio-open'), 'the page still uses lio-open');

 // Its button opens it: the page behind inert and still, focus inside.
 const open = () => { const b = iob('notify'); b.focus(); click(b); settle(ov); return b; };
 open();
 check(IO.isOpen() && !ov.hidden && M.openName() === 'detail' && visible(sheet), 'the button did not open In and out');
 check($('#lio-title').textContent.includes('notify'), 'the title is ' + $('#lio-title').textContent);
 const behind = /** @type {HTMLElement[]} */ ([...document.body.children]).filter(e => !e.classList.contains('lm-ov') && !e.classList.contains('lm-toast'));
 check(behind.length > 0 && behind.every(e => e.inert), 'the page behind is not inert: ' + behind.filter(e => !e.inert).map(e => e.className).join());
 check(document.body.classList.contains('lm-open') && getComputedStyle(document.body).overflowY === 'hidden', 'the page behind still scrolls');
 check(document.activeElement === $('.lio-x', sheet), 'focus is not on the close button');

 // The foot stays in view: a sheet up from the bottom on a phone, centred
 // on a desktop.
 const r = sheet.getBoundingClientRect(), foot = $('.lio-foot', sheet).getBoundingClientRect();
 check(visible($('.lio-close', sheet)) && foot.top >= 0 && foot.bottom <= innerHeight + 1 && foot.bottom <= r.bottom + 1, 'the foot is out of view: ' + foot.top + ' to ' + foot.bottom + ' of ' + innerHeight);
 if (phone) check(Math.abs(r.bottom - innerHeight) < 2 && Math.abs(r.width - innerWidth) < 2, 'on a phone In and out does not come up from the bottom: ' + JSON.stringify(r));
 else {
  check(Math.abs((r.left + r.right) / 2 - innerWidth / 2) < 2 && Math.abs((r.top + r.bottom) / 2 - innerHeight / 2) < 2, 'on a desktop In and out is not centred: ' + JSON.stringify(r));
  check(r.width <= 56 * rem + 1, 'In and out is ' + r.width / rem + 'rem wide');
 }

 // Tab stays inside.
 const inside = $$('a[href], button:not([disabled]), summary', sheet).filter(visible);
 inside[inside.length - 1].focus();
 key(document.activeElement, 'Tab');
 check(document.activeElement === inside[0], 'Tab from the last control left In and out');
 key(document.activeElement, 'Tab', true);
 check(document.activeElement === inside[inside.length - 1], 'Shift+Tab from the first control left In and out');

 // Esc, the scrim, the head's button and Close each close it and give
 // focus back to its button.
 const ways = { Esc: () => key(document.activeElement, 'Escape'), scrim: () => click($('.lio-scrim', ov)), 'the head\'s button': () => click($('.lio-x', sheet)), Close: () => click($('.lio-close', sheet)) };
 for (const [way, shut] of Object.entries(ways)) {
  if (!IO.isOpen()) open();
  check(IO.isOpen(), 'In and out did not open again before ' + way);
  shut();
  check(!IO.isOpen() && ov.hidden && M.openName() === '', way + ' did not close In and out');
  check(document.activeElement === iob('notify'), way + ' did not give focus back to the button');
  check(behind.every(e => !e.inert) && !document.body.classList.contains('lm-open'), 'the page stayed inert once ' + way + ' closed In and out');
 }

 // open answers the body, or null for a node no one drew, and null while
 // another modal of the shell is open.
 const io = iob('notify').dataset.io;
 check(IO.open('io|nowhere') === null && !IO.isOpen() && ov.hidden, 'open of a node no one drew answered a body');
 const other = M.make({ el: 'demo-' + 'other', close: '.x' });
 other.head.innerHTML = '<button type="button" class="x">Close</button>';
 check(other.open(iob('notify')), 'the other modal did not open');
 check(IO.open(io) === null && !IO.isOpen() && ov.hidden && M.openName() === 'demo-other', 'open answered a body while another modal of the shell is open');
 other.close();
 const body = IO.open(io);
 check(body === $('.lio-body', sheet) && IO.isOpen() && M.openName() === 'detail', 'open did not answer the body once the shell was free');
 IO.close(true);
 check(!IO.isOpen(), 'close did not close In and out');

 // An Answer in it closes it before the looprail-answer it sends is heard,
 // and the question's modal opens once the shell is free.
 await send({ type: 'request', request: { id: 'q1', kind: 'question', step: 'notify', path: 'notify', ask: 'Go on?' } });
 check(M.openName() === 'requests', 'the question did not open in the request modal by itself');
 M.open().close();
 open();
 await until(() => visible($('.lio-live .lv-answer', sheet)), 'the Answer of notify in In and out');
 let heard = null;
 const watch = () => { heard = { open: IO.isOpen(), hidden: ov.hidden, inert: behind.some(e => e.inert) }; };
 document.addEventListener('looprail-answer', watch, true);
 click($('.lio-live .lv-answer', sheet));
 document.removeEventListener('looprail-answer', watch, true);
 check(heard && !heard.open && heard.hidden && !heard.inert, 'In and out was still open when looprail-answer was heard: ' + JSON.stringify(heard));
 check(!IO.isOpen() && M.openName() === 'requests', 'the Answer left In and out open, or did not open the question');
 M.open().close();
 await send({ type: 'closed', id: 'q1' });

 // A brief shows the values its run has in place of its references, and
 // marks the rest.
 const refs = window.looprailLive.refs('review');
 check(refs('inputs.task') === 'Add a button' && refs('steps.code.outputs.notes') === 'two **bugs**' && refs('steps.code.outputs.n') === '2' &&
  refs('steps.code.outputs.none') === undefined && refs('steps.notify.outputs.x') === undefined && refs('each.x') === undefined, 'the run gives the wrong values of references');
 const codeIO = iob('code');
 codeIO.focus();
 click(codeIO);
 settle(ov);
 await until(() => $('.lio-brief', sheet), 'the brief of code');
 const brief = $('.lio-brief', sheet);
 check(brief.classList.contains('md') && $('code', brief).textContent === 'Add a button' && !$('.ph', brief) && $('li', brief) && $('h4', brief), 'the brief of code shows ' + brief.innerHTML);
 check(!brief.parentElement.textContent.includes('The run fills in'), 'a brief whose references all have values says the run fills them in');
 IO.close(true);
 pass();
});
