// live-modal.js makes modals on the shell of the live page, window.looprailModal,
// and opens them as the live page's modals are: the page behind is inert and
// does not scroll, focus moves in, Tab stays in and focus goes back to the
// opener, or to the fallback when it is gone; Esc, which the caller can take
// first, and the scrim close it and the caller hears of it; a second modal
// does not open while one is open and opens once the shell is free; the head
// and the foot stay in view while the body scrolls; the toast shows; each
// kind tints the sheet's top edge in both themes; and the sheet fits a
// phone's width and a desktop's, wide or not.
document.addEventListener('DOMContentLoaded', async function () {
 const M = window.looprailModal;
 const visible = e => !!e && e.getClientRects().length > 0;
 const key = (target, k, shift) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, shiftKey: !!shift, bubbles: true, cancelable: true }));
 const phone = window.innerWidth < 900;
 const near = (a, b) => Math.abs(a - b) <= 1;
 // settle ends the sheet's entrance, which moves it a little as it opens.
 const settle = m => m.sheet.getAnimations().forEach(an => { if (isFinite(an.effect.getComputedTiming().endTime)) an.finish(); });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 check(M && ['make', 'busy', 'current', 'onFree', 'toast'].every(f => typeof M[f] === 'function'), 'looprailModal lacks a function');
 check(!M.busy() && M.current() === '', 'the shell is busy before a modal opens');

 // fallback is where focus goes when the opener is gone.
 const opener = $('#theme-toggle');
 const fallback = $('#theme-toggle');
 const events = [];
 let holdEsc = false;
 const make = (name, kind, size, extra) => {
  const m = M.make(Object.assign({
   kind, size, title: name + '-title', cls: { sheet: name + '-sheet', body: name + '-body', foot: name + '-foot' },
   fallback: () => fallback,
   onOpen: () => events.push(name + ' open'),
   onClose: () => events.push(name + ' close'),
   onKey: e => { if (e.key === 'Escape' && holdEsc) { e.preventDefault(); events.push(name + ' esc'); return true; } return e.key === 'x'; }
  }, extra));
  m.el.dataset.el = name;
  const h = document.createElement('h2');
  h.id = name + '-title';
  h.textContent = name + ' title';
  m.head.append(h);
  for (let i = 0; i < 80; i++) {
   const p = document.createElement('p');
   p.textContent = name + ' line ' + i;
   m.body.append(p);
  }
  m.body.prepend(Object.assign(document.createElement('button'), { textContent: 'first', type: 'button' }));
  m.foot.append(Object.assign(document.createElement('button'), { textContent: 'last', type: 'button' }));
  return m;
 };

 // The parts: the overlay, the scrim, a dialog sheet named by its title, and
 // the caller's own class names.
 const a = make('ta', 'ask');
 check(a.el.hidden && !a.isOpen() && a.el.dataset.el === 'ta' && a.el.dataset.kind === 'ask', 'a new modal is not hidden or lacks its data-el and kind');
 check($('.lm-scrim', a.el) && $('.lm-sheet.ta-sheet', a.el) && $('.lm-head', a.sheet) && $('.lm-body.ta-body', a.sheet) && $('.lm-foot.ta-foot', a.sheet), 'the modal lacks a part or a class name of the caller');
 check(a.sheet.getAttribute('role') === 'dialog' && a.sheet.getAttribute('aria-modal') === 'true' && a.sheet.getAttribute('aria-labelledby') === 'ta-title', 'the sheet is not a dialog named by its title');
 check($$('.lm-toast').length === 1 && $('.lm-toast').getAttribute('role') === 'status', 'the page has not one toast with role status');

 // Open: the page behind is inert and does not scroll, focus is in.
 opener.focus();
 check(a.open(opener) === true && a.isOpen() && !a.el.hidden && visible(a.sheet), 'open did not show the modal');
 check(M.busy() && M.current() === 'ta' && events.join() === 'ta open', 'the shell does not know the modal is open: ' + events);
 const behind = /** @type {HTMLElement[]} */ ([...document.body.children]).filter(e => !e.classList.contains('lm-ov') && !e.classList.contains('lm-toast'));
 check(behind.length > 2 && behind.every(e => e.inert), 'the page behind the modal is not inert');
 check(!$('.lm-toast').inert, 'the toast is inert');
 check(document.body.classList.contains('lm-open') && getComputedStyle(document.body).overflow === 'hidden', 'the page behind the modal can scroll');
 check(a.sheet.contains(document.activeElement), 'focus did not move into the modal');
 check(a.open(opener) === true && events.join() === 'ta open', 'opening an open modal again did something');

 // Tab goes round the modal's controls, and focusin brings focus back in.
 const inside = $$('button', a.sheet).filter(visible);
 const first = inside[0], last = inside[inside.length - 1];
 check(first.textContent === 'first' && last.textContent === 'last', 'the modal lacks its controls');
 last.focus();
 key(last, 'Tab');
 check(document.activeElement === first, 'Tab from the last control left the modal');
 key(first, 'Tab', true);
 check(document.activeElement === last, 'Shift+Tab from the first control left the modal');
 last.focus();
 $('#requests').dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
 check(document.activeElement === first, 'focus outside the modal was not brought back in');

 // The body scrolls and the head and the foot stay in view.
 const body = a.body;
 settle(a);
 check(getComputedStyle(body).overflowY === 'auto' && body.scrollHeight > body.clientHeight + 100, 'the body does not scroll');
 body.scrollTop = body.scrollHeight;
 const inView = e => { const r = e.getBoundingClientRect(); return r.top >= -1 && r.bottom <= window.innerHeight + 1 && r.height > 0; };
 check(body.scrollTop > 0 && inView(a.head) && inView(a.foot) && inView(last), 'the head or the foot left the view as the body scrolled');

 // A second modal does not open while one is open.
 const b = make('tb', 'outputs');
 let freed = 0, next = false;
 M.onFree(() => { freed++; if (next) { next = false; b.open(opener); } });
 check(b.open(opener) === false && !b.isOpen() && b.el.hidden && M.current() === 'ta' && a.isOpen(), 'a second modal opened over the first');
 check(events.join() === 'ta open', 'the refused modal told its caller: ' + events);

 // The caller takes a key first, and the letter keys stay.
 holdEsc = true;
 key(first, 'Escape');
 check(a.isOpen() && events.join() === 'ta open,ta esc', 'Esc closed a modal whose caller took it: ' + events);
 holdEsc = false;
 const x = new KeyboardEvent('keydown', { key: 'x', bubbles: true, cancelable: true });
 first.dispatchEvent(x);
 check(a.isOpen(), 'the caller did not take the letter key');

 // Esc closes it, tells the caller and gives focus back to the opener.
 key(first, 'Escape');
 check(!a.isOpen() && a.el.hidden && !M.busy() && M.current() === '' && events.slice(-1)[0] === 'ta close', 'Esc did not close the modal: ' + events);
 // The live page's own body never scrolls, so the lock shows as its class.
 check(behind.every(e => !e.inert) && !document.body.classList.contains('lm-open'), 'the page is still inert or locked once the modal closed');
 check(document.activeElement === opener, 'focus did not go back to the opener');
 check(freed === 1, 'the shell did not say it was free');

 // A modal that waited opens once the shell is free, and a click on the
 // scrim closes it.
 a.open(opener);
 next = true;
 const nfreed = freed;
 key(document.activeElement, 'Escape');
 check(freed === nfreed + 1 && b.isOpen() && M.current() === 'tb' && !a.isOpen(), 'the modal that waited did not open: ' + events);
 check(behind.every(e => e.inert) && b.sheet.contains(document.activeElement), 'the modal that waited did not take the page or focus');
 click($('.lm-scrim', b.el));
 check(!b.isOpen() && b.el.hidden && behind.every(e => !e.inert) && events.slice(-1)[0] === 'tb close', 'a click on the scrim did not close the modal: ' + events);
 check(document.activeElement === opener, 'focus did not go back to the opener after the scrim');

 // The opener gone, focus goes to the fallback.
 const gone = document.createElement('button');
 document.body.append(gone);
 gone.focus();
 a.open(gone);
 gone.remove();
 a.close();
 check(!a.isOpen() && document.activeElement === fallback, 'focus did not go to the fallback');
 // A quiet close leaves focus where it is when it was not in the modal.
 a.open(opener);
 /** @type {HTMLElement} */ (document.activeElement).blur();
 a.close(true);
 check(document.activeElement !== opener, 'a quiet close gave focus back though it was not in the modal');

 // The toast.
 M.toast('Sent: Retry review.');
 const toast = $('.lm-toast');
 check(toast.textContent === 'Sent: Retry review.' && toast.classList.contains('is-on') && $$('.lm-toast').length === 1, 'the toast says ' + toast.textContent);
 a.open(opener);
 M.toast('Again');
 check(toast.textContent === 'Again' && !toast.inert, 'the toast does not show over an open modal');
 a.close();

 // The sheet fits the screen: a desktop's centred and sized, a phone's a
 // bottom sheet, and the wide one a phone's full screen.
 const w = make('tw', 'failure', 'wide');
 const rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
 const place = async (m, what) => {
  m.open(opener);
  await new Promise(resolve => requestAnimationFrame(resolve));
  settle(m);
  const r = m.sheet.getBoundingClientRect();
  check(near(r.left + r.width / 2, window.innerWidth / 2), what + ' is not centred: ' + r.left + ' ' + r.width);
  return r;
 };
 let r = await place(a, 'the default sheet');
 if (phone) check(near(r.width, window.innerWidth) && near(r.bottom, window.innerHeight) && r.top > 0, 'the default sheet is not a bottom sheet on a phone: ' + JSON.stringify(r));
 else check(r.width >= 32 * rem - 1 && r.width <= 52 * rem + 1 && r.bottom < window.innerHeight && r.top > 0, 'the default sheet is ' + r.width + ' wide on a desktop');
 a.close();
 r = await place(w, 'the wide sheet');
 if (phone) check(near(r.width, window.innerWidth) && near(r.height, window.innerHeight), 'the wide sheet does not fill a phone: ' + JSON.stringify(r));
 else check(near(r.width, Math.min(76 * rem, window.innerWidth - 4 * rem)) && r.height < window.innerHeight, 'the wide sheet is ' + r.width + ' wide on a desktop');
 check(inView(w.head) && inView(w.foot), 'the wide sheet\'s head or foot is out of view');
 w.close();

 // The tint of each kind, in both themes: the sheet's top edge and its head.
 const probe = name => {
  const e = document.createElement('i');
  e.style.color = 'var(' + name + ')';
  document.body.append(e);
  const c = getComputedStyle(e).color;
  e.remove();
  return c;
 };
 const kinds = { failure: '--st-failed', ask: '--st-asking', outputs: '--st-running', io: '--accent' };
 const theme = document.documentElement.dataset.theme, edges = new Set();
 for (const t of ['light', 'dark']) {
  document.documentElement.dataset.theme = t;
  for (const [kind, name] of Object.entries(kinds)) {
   const m = make('tk-' + kind + '-' + t, kind);
   await until(() => getComputedStyle(m.sheet).borderTopColor === probe(name), 'the ' + kind + ' edge in ' + t);
   check(getComputedStyle(m.sheet).borderTopWidth === '4px', 'the ' + kind + ' sheet has no top edge');
   await until(() => getComputedStyle(m.head).backgroundColor !== getComputedStyle(m.sheet).backgroundColor, 'the ' + kind + ' head tint in ' + t);
   edges.add(probe(name));
  }
 }
 check(edges.size === 8, 'the kinds do not tint differently in both themes: ' + [...edges]);
 if (theme) document.documentElement.dataset.theme = theme; else delete document.documentElement.dataset.theme;
 pass();
});
