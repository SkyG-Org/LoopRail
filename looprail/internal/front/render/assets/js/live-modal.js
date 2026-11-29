// live-modal.js is the shared shell of the live page's modals: the overlay,
// the scrim and the sheet with a head, a body that scrolls and a foot that
// stays in view, and what every modal does the same way. A caller makes its
// modal once, at ready time or later, and opens it many times; each modal
// keeps its own overlay, so its own data-el, ids and class names. An open
// modal makes the rest of the page inert and stops it scrolling, moves
// focus in and keeps it in (Tab and focusin), and gives focus back when it
// closes: to the element that opened it, else to the one the caller names.
// Esc and a click on the scrim close it, after the caller took the key it
// wants. One modal of the shell is open at a time. The sheet is wide (the
// failure modal's), by default about 32 to 52rem, or a bottom sheet on a
// phone; its top edge and its head take the tint of its kind, red for a
// failure, amber for an ask, green for outputs and pink for In and out. One
// toast serves the page. It is window.looprailModal:
//
//   make(opts)     Makes a modal, hidden, and answers it; the caller sets
//                  the data-el of its overlay, el.dataset.el, which names
//                  the modal for current(). opts: title, the id of the
//                  element that names the sheet, and describedby, the id of
//                  the one that describes it; kind, failure, ask, outputs
//                  or io; size,
//                  wide or, by default, a smaller sheet; cls, extra class
//                  names per part, as {ov, scrim, sheet, head, body, foot};
//                  first(), the element to focus when the modal opens;
//                  fallback(), the element to give focus back to when the
//                  opener is gone; onOpen(), called once the modal shows,
//                  before focus moves in; onKey(e), called first for each
//                  key in the modal, true when it took the key; onClose(),
//                  called when the modal closes, whatever closed it.
//   busy()         Whether a modal of the shell is open.
//   current()      The data-el of the open modal, '' when none is.
//   onFree(fn)     Registers fn(), called each time the shell is free again,
//                  after a modal closed: a request that waited opens next.
//   toast(words)   Shows words in the page's toast for a moment.
//
// A modal made by make has el, sheet, head, body and foot, its elements,
// and:
//
//   open(from)     Opens the modal, giving focus back to from once it
//                  closes; false while another modal of the shell is open,
//                  true when this one is open already.
//   close(quiet)   Closes the modal; quiet gives focus back only when it
//                  was in the modal.
//   isOpen()       Whether the modal is open.
//   focus()        Moves focus to the first element, first() or else the
//                  first control of the sheet.
(function () {
  'use strict';
  var current = null, free = [], inerted = [], toastEl = null;

  function el(tag, cls) {
    var e = document.createElement(tag);
    e.className = cls;
    return e;
  }

  function focusables(root) {
    return Array.from(root.querySelectorAll('a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), summary, [tabindex]:not([tabindex="-1"])'))
      .filter(function (e) { return e.getClientRects().length > 0; });
  }

  // The toast carries lrq-toast too, the name the failure modal's tests read.
  function theToast() {
    if (!toastEl) {
      toastEl = el('div', 'lm-toast lrq-toast');
      toastEl.setAttribute('role', 'status');
      document.body.append(toastEl);
    }
    return toastEl;
  }

  function toast(words) {
    var t = theToast();
    t.textContent = words;
    t.classList.remove('is-on');
    void t.offsetWidth;
    t.classList.add('is-on');
    clearTimeout(t.dataset.t ? Number(t.dataset.t) : 0);
    t.dataset.t = String(setTimeout(function () { t.classList.remove('is-on'); }, 3200));
  }

  function make(o) {
    var cls = o.cls || {}, opener = null, shown = false;
    var ov = el('div', 'lm-ov' + (cls.ov ? ' ' + cls.ov : ''));
    ov.dataset.kind = o.kind || '';
    if (o.size) ov.dataset.size = o.size;
    ov.hidden = true;
    var scrim = el('div', 'lm-scrim' + (cls.scrim ? ' ' + cls.scrim : ''));
    var sheet = el('div', 'lm-sheet' + (cls.sheet ? ' ' + cls.sheet : ''));
    sheet.tabIndex = -1;
    sheet.setAttribute('role', 'dialog');
    sheet.setAttribute('aria-modal', 'true');
    if (o.title) sheet.setAttribute('aria-labelledby', o.title);
    if (o.describedby) sheet.setAttribute('aria-describedby', o.describedby);
    var head = el('header', 'lm-head' + (cls.head ? ' ' + cls.head : ''));
    var body = el('div', 'lm-body' + (cls.body ? ' ' + cls.body : ''));
    var foot = el('footer', 'lm-foot' + (cls.foot ? ' ' + cls.foot : ''));
    sheet.append(head, body, foot);
    ov.append(scrim, sheet);
    theToast();
    document.body.append(ov);

    function focus() {
      var first = (o.first && o.first()) || focusables(sheet)[0] || sheet;
      first.focus({ preventScroll: true });
    }

    function show(from) {
      if (shown) return true;
      if (current) return false;
      current = m;
      shown = true;
      opener = from && from !== document.body ? from : null;
      inerted = Array.from(document.body.children).filter(function (/** @type {HTMLElement} */ e) {
        return !e.classList.contains('lm-ov') && e !== toastEl && !e.inert;
      });
      inerted.forEach(function (/** @type {HTMLElement} */ e) { e.inert = true; });
      ov.hidden = false;
      document.body.classList.add('lm-open');
      if (o.onOpen) o.onOpen();
      if (shown) focus();
      return shown;
    }

    function close(quiet) {
      if (!shown) return;
      var inside = ov.contains(document.activeElement);
      shown = false;
      current = null;
      ov.hidden = true;
      document.body.classList.remove('lm-open');
      inerted.forEach(function (/** @type {HTMLElement} */ e) { e.inert = false; });
      inerted = [];
      var back = /** @type {HTMLElement} */ (opener);
      opener = null;
      if ((!back || !back.isConnected) && o.fallback) back = o.fallback();
      if (o.onClose) o.onClose();
      if (back && back.isConnected && (!quiet || inside)) back.focus({ preventScroll: true });
      free.slice().forEach(function (fn) { fn(); });
    }

    // A key in the modal stays in it: the caller takes it first, then Esc
    // closes the modal and Tab goes round its controls.
    ov.addEventListener('keydown', function (e) {
      e.stopPropagation();
      if (o.onKey && o.onKey(e)) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        close();
        return;
      }
      if (e.key !== 'Tab') return;
      var all = focusables(sheet);
      if (!all.length) { e.preventDefault(); return; }
      var first = all[0], last = all[all.length - 1], at = document.activeElement;
      if (e.shiftKey && (at === first || !sheet.contains(at))) { e.preventDefault(); last.focus(); }
      else if (!e.shiftKey && (at === last || !sheet.contains(at))) { e.preventDefault(); first.focus(); }
    });
    scrim.addEventListener('click', function () { close(); });

    var m = { el: ov, sheet: sheet, head: head, body: body, foot: foot, open: show, close: close, isOpen: function () { return shown; }, focus: focus };
    return m;
  }

  document.addEventListener('focusin', function (e) {
    if (current && !current.el.contains(/** @type {Node} */ (e.target))) current.focus();
  });

  window.looprailModal = {
    make: make,
    busy: function () { return !!current; },
    current: function () { return current ? current.el.dataset.el : ''; },
    onFree: function (fn) { free.push(fn); },
    toast: toast
  };
})();
