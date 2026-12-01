// live-modal.js is the shell every modal of the live page is built on:
// the overlay, its scrim, a sheet that is a modal dialog with a head, a
// body that scrolls and a foot that stays in view, the focus trap, the
// scroll lock, one modal open at a time, one queue of what waits to open
// by itself, and the page's one toast. live-modal.css draws it. Some
// scripts load before this one, so a script reads window.looprailModal at
// ready time or later, never as it loads. It is window.looprailModal:
//
//   make(opts)     Makes a modal, once; it opens and closes many times.
//                  Answers null, and makes nothing, without opts.el. opts:
//     el           Required: the overlay's data-el name. Give it as a
//                  string literal, first in the options, as in
//                  make({ el: <name>, ... }): the parity check of
//                  front/parity reads the name there.
//     size         'wide' (76rem on a desktop, the failure modal),
//                  'bottom' (a sheet up from the bottom on a phone) or,
//                  by default, a smaller sheet 32 to 52rem wide. On a
//                  phone every size is full width, its body scrolls and
//                  its foot stays in view.
//     tint         The colour of the sheet's top edge and of its head, in
//                  both themes: 'fail' red, 'ask' amber, 'out' green or
//                  'io' pink. The accent by default.
//     label        The id of the element that names the dialog, for
//                  aria-labelledby; describe, the id for aria-describedby.
//     cls          Extra class names per part, each a string: { ov,
//                  scrim, sheet, head, body, foot }.
//     close        A selector, inside the sheet, of its close button,
//                  where focus goes when it goes busy.
//     answers      A selector, inside the sheet, of the controls that
//                  answer, which busy disables; '[data-answer]' by default.
//     first()      The element focus moves to when it opens, and when
//                  focus would leave it: by default the close button, else
//                  the first control.
//     fallback()   Where focus goes back to on close when from is gone.
//     onKey(e)     Hears every key pressed in the modal first, and answers
//                  true when it took the key: Esc and Tab then do nothing.
//     onOpen()     Called once it shows, before focus moves in: draw it.
//     onClose(why) Called once it closed: why is 'esc', 'scrim' or 'call'.
//   A modal m holds its parts, m.ov, m.scrim, m.sheet, m.head, m.body and
//   m.foot, and:
//     m.open(from)   Opens it, the rest of the page inert and its scroll
//                    locked, focus inside it; false, and nothing changes,
//                    while another modal of the shell is open. Opening it
//                    again while it is open only moves focus in.
//     m.close(quiet) Closes it and gives focus back to from, else to
//                    fallback(); quiet gives it back only when focus was
//                    inside the modal.
//     m.isOpen()     Whether it is open.
//     m.focusIn()    Moves focus to first().
//     m.busy(on)     While an answer is in flight: moves focus to the close
//                    button when it is on a control it disables or outside
//                    the sheet, then disables every enabled control answers
//                    names; off enables again those it disabled. Esc keeps
//                    closing it.
//   open()         The open modal of the shell, or null.
//   openName()     The data-el name of that modal, or '' when none is.
//   other()        Whether a dialog that is not the shell's is open: a
//                  visible [aria-modal="true"], such as the brief sheet,
//                  In and out or the chooser.
//   busy()         Whether a modal of the shell or another dialog is open.
//   onFree(fn)     Calls fn() each time the page is free again after a
//                  modal or a dialog was open, once an open or a close has
//                  finished and the queue opened nothing; answers a
//                  function that unsubscribes fn.
//   queue          What waits to open by itself, in arrival order:
//     add(key, fn)   Puts fn under key, or keeps key's place with the new
//                    fn. Whenever the page is free, after any modal or
//                    dialog closes, the first item leaves the queue and
//                    fn() runs, and fn opens its modal.
//     remove(key)    Takes the item key out.
//     has(key)       Whether key waits.
//   hold(fn)       Runs fn() with the queue held: what fn closes and opens
//                  settles once it returns, so one modal gives way to
//                  another and nothing that waits opens between them.
//   toast(words)   Shows words for a moment in the toast, role="status".
//
// Esc and a click on the scrim close the open modal; Tab and focus stay
// inside it.
window.looprailModal = (function () {
  'use strict';
  var current = null, depth = 0, settling = false, again = false, wasBusy = false;
  var subs = [], queue = [], toastEl = null;
  var FOCUSABLE = 'a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), summary, [tabindex]:not([tabindex="-1"])';
  var SIZES = { wide: 1, bottom: 1 }, TINTS = { fail: 1, ask: 1, out: 1, io: 1 };

  function el(tag, cls) {
    var e = document.createElement(tag);
    e.className = cls;
    return e;
  }

  function other() {
    return Array.from(document.querySelectorAll('[aria-modal="true"]')).some(function (e) { return !e.closest('.lm-ov') && e.getClientRects().length > 0; });
  }
  function busy() { return !!current || other(); }

  // settle runs once no open or close is under way: the queue opens what
  // waits while the page is free, then onFree hears that it is free.
  function settle() {
    if (depth) return;
    if (settling) { again = true; return; }
    settling = true;
    try {
      do {
        again = false;
        while (queue.length && !busy()) {
          var it = queue.shift();
          try { it.fn(); } catch (e) { setTimeout(function () { throw e; }); }
        }
      } while (again);
      if (busy()) { wasBusy = true; return; }
      if (!wasBusy) return;
      wasBusy = false;
      subs.slice().forEach(function (fn) {
        if (busy() || subs.indexOf(fn) < 0) return;
        try { fn(); } catch (e) { setTimeout(function () { throw e; }); }
      });
    } finally { settling = false; }
  }

  // A dialog that is not the shell's shows and hides through its hidden
  // attribute: the queue hears when one closes.
  new MutationObserver(function () {
    if (busy()) wasBusy = true;
    else if (wasBusy || queue.length) settle();
  }).observe(document.documentElement, { subtree: true, attributes: true, attributeFilter: ['hidden', 'aria-modal'] });

  function make(opts) {
    opts = opts || {};
    if (typeof opts.el !== 'string' || !opts.el) return null;
    var cls = opts.cls || {};
    var ov = el('div', 'lm-ov' + (cls.ov ? ' ' + cls.ov : ''));
    var scrim = el('div', 'lm-scrim' + (cls.scrim ? ' ' + cls.scrim : ''));
    var sheet = el('div', 'lm-sheet' + (cls.sheet ? ' ' + cls.sheet : ''));
    var head = el('header', 'lm-head' + (cls.head ? ' ' + cls.head : ''));
    var body = el('div', 'lm-body' + (cls.body ? ' ' + cls.body : ''));
    var foot = el('footer', 'lm-foot' + (cls.foot ? ' ' + cls.foot : ''));
    ov.dataset.el = opts.el;
    ov.dataset.size = SIZES[opts.size] ? opts.size : 'default';
    if (TINTS[opts.tint]) ov.dataset.tint = opts.tint;
    ov.hidden = true;
    sheet.setAttribute('role', 'dialog');
    sheet.setAttribute('aria-modal', 'true');
    if (opts.label) sheet.setAttribute('aria-labelledby', opts.label);
    if (opts.describe) sheet.setAttribute('aria-describedby', opts.describe);
    sheet.append(head, body, foot);
    ov.append(scrim, sheet);
    document.body.append(ov);

    var opener = null, inerted = [], disabled = [];
    var m = { ov: ov, scrim: scrim, sheet: sheet, head: head, body: body, foot: foot, name: opts.el, open: open, close: close, isOpen: isOpen, focusIn: focusIn, busy: goBusy, key: key };

    function isOpen() { return current === m; }
    function closer() { return opts.close ? /** @type {HTMLElement} */ (sheet.querySelector(opts.close)) : null; }
    function focusables() {
      return Array.from(sheet.querySelectorAll(FOCUSABLE)).filter(function (e) { return e.getClientRects().length > 0; });
    }
    function focusIn() {
      var f = /** @type {HTMLElement} */ ((opts.first && opts.first()) || closer() || focusables()[0] || null);
      if (f) f.focus({ preventScroll: true });
    }

    function open(from) {
      if (current === m) { if (!sheet.contains(document.activeElement)) focusIn(); return true; }
      if (current) return false;
      depth++;
      try {
        current = m;
        wasBusy = true;
        opener = from && from !== document.body ? from : null;
        inerted = Array.from(document.body.children).filter(function (/** @type {HTMLElement} */ e) {
          return !e.classList.contains('lm-ov') && !e.classList.contains('lm-toast') && !e.inert;
        });
        inerted.forEach(function (/** @type {HTMLElement} */ e) { e.inert = true; });
        ov.hidden = false;
        document.body.classList.add('lm-open');
        if (opts.onOpen) opts.onOpen();
        if (current === m && !sheet.contains(document.activeElement)) focusIn();
      } finally { depth--; }
      var ok = current === m;
      settle();
      return ok;
    }

    function close(quiet, why) {
      if (current !== m) return;
      depth++;
      try {
        var inside = ov.contains(document.activeElement);
        current = null;
        ov.hidden = true;
        document.body.classList.remove('lm-open');
        inerted.forEach(function (/** @type {HTMLElement} */ e) { e.inert = false; });
        inerted = [];
        enable();
        var back = /** @type {HTMLElement} */ (opener);
        opener = null;
        if ((!back || !back.isConnected) && opts.fallback) back = opts.fallback();
        if (back && back.isConnected && (!quiet || inside)) back.focus({ preventScroll: true });
        if (opts.onClose) opts.onClose(why || 'call');
      } finally { depth--; }
      settle();
    }

    function enable() {
      sheet.removeAttribute('aria-busy');
      disabled.forEach(function (/** @type {HTMLButtonElement} */ b) { b.disabled = false; });
      disabled = [];
    }

    function goBusy(on) {
      if (!on) { enable(); return; }
      sheet.setAttribute('aria-busy', 'true');
      var them = Array.from(sheet.querySelectorAll(opts.answers || '[data-answer]')), a = document.activeElement, x = closer();
      if (x && (!sheet.contains(a) || them.indexOf(a) >= 0 || /** @type {HTMLButtonElement} */ (a).disabled)) x.focus({ preventScroll: true });
      them.forEach(function (/** @type {HTMLButtonElement} */ b) {
        if (b.disabled) return;
        b.disabled = true;
        disabled.push(b);
      });
    }

    // key takes a key pressed while the modal is open, wherever focus is:
    // the caller first, then Esc closes it and Tab stays inside.
    function key(e) {
      e.stopPropagation();
      if (opts.onKey && opts.onKey(e)) return;
      if (e.defaultPrevented) return;
      if (e.key === 'Escape') { e.preventDefault(); close(false, 'esc'); return; }
      if (e.key !== 'Tab') return;
      var all = focusables();
      if (!all.length) { e.preventDefault(); return; }
      var first = all[0], last = all[all.length - 1], at = document.activeElement;
      if (e.shiftKey && (at === first || !sheet.contains(at))) { e.preventDefault(); last.focus(); }
      else if (!e.shiftKey && (at === last || !sheet.contains(at))) { e.preventDefault(); first.focus(); }
    }

    ov.addEventListener('keydown', function (e) { if (current === m) key(e); });
    scrim.addEventListener('click', function () { close(false, 'scrim'); });
    return m;
  }

  // A key pressed with focus outside the open modal, on body, still
  // reaches it.
  document.addEventListener('keydown', function (e) {
    if (current && !current.ov.contains(/** @type {Node} */ (e.target))) current.key(e);
  }, true);

  document.addEventListener('focusin', function (e) {
    if (current && !current.ov.contains(/** @type {Node} */ (e.target))) current.focusIn();
  });

  function toast(words) {
    if (!toastEl) {
      toastEl = el('div', 'lm-toast');
      toastEl.setAttribute('role', 'status');
      document.body.append(toastEl);
    }
    toastEl.textContent = words;
    toastEl.classList.remove('is-on');
    void toastEl.offsetWidth;
    toastEl.classList.add('is-on');
    clearTimeout(toastEl.dataset.t ? Number(toastEl.dataset.t) : 0);
    toastEl.dataset.t = String(setTimeout(function () { toastEl.classList.remove('is-on'); }, 3200));
  }

  function onFree(fn) {
    subs.push(fn);
    return function () { var i = subs.indexOf(fn); if (i >= 0) subs.splice(i, 1); };
  }

  function hold(fn) {
    depth++;
    try { fn(); } finally { depth--; }
    settle();
  }

  function at(key) { for (var i = 0; i < queue.length; i++) if (queue[i].key === key) return i; return -1; }

  return {
    make: make,
    open: function () { return current; },
    openName: function () { return current ? current.name : ''; },
    other: other,
    busy: busy,
    onFree: onFree,
    queue: {
      add: function (key, fn) {
        var i = at(key);
        if (i >= 0) queue[i].fn = fn; else queue.push({ key: key, fn: fn });
        settle();
      },
      remove: function (key) { var i = at(key); if (i >= 0) queue.splice(i, 1); },
      has: function (key) { return at(key) >= 0; }
    },
    hold: hold,
    toast: toast
  };
})();
