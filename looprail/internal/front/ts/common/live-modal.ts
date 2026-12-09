// live-modal.js is the shell every modal of the live page is built on:
// the overlay, its scrim, a sheet that is a modal dialog with a head, a
// body that scrolls and a foot that stays in view, the focus trap, the
// scroll lock, one modal open at a time, one queue of what waits to open
// by itself, and the page's one toast. live-modal.css draws it. Some
// scripts load before this one, so a script reads looprail.modal at
// ready time or later, never as it loads. It is looprail.modal:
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
//                  When it throws, the open is undone without onClose,
//                  open() answers false and the error is thrown again
//                  once open() returned.
//     onClose(why) Called once it closed: why is 'esc', 'scrim' or 'call'.
//   A modal m holds its parts, m.ov, m.scrim, m.sheet, m.head, m.body and
//   m.foot, its name m.name, opts.el, and:
//     m.open(from)   Opens it, the rest of the page inert and its scroll
//                    locked, focus inside it; false, and nothing changes,
//                    while another modal of the shell is open. Opening it
//                    again while it is open only moves focus in.
//     m.close(quiet, why)
//                    Closes it and gives focus back to from, else to
//                    fallback(); quiet gives it back only when focus was
//                    inside the modal. why, 'esc', 'scrim' or 'call' by
//                    default, is what onClose hears.
//     m.isOpen()     Whether it is open.
//     m.key(e)       Takes a key pressed while it is open, wherever focus
//                    is: onKey first, then Esc closes it and Tab stays
//                    inside.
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
// inside it. The header's inputs stay pressable above the scrim, the
// modal's top below them, so a value chip or +N there opens its viewer
// above the modal. An ephemeral dialog of looprail.json.sheet, as the value
// viewer, is no modal of the shell: it opens above the open modal, in the
// top layer, out of the queue, and while it shows the shell leaves its
// keys and its focus to it, never makes it inert, and busy() does not
// count it. Both pages carry this script, from ts/common/.
namespace looprail.modal {
  type Options = LooprailModalOptions;

  let current: LooprailModalPart | null = null;
  let depth = 0;
  let settling = false;
  let again = false;
  let wasBusy = false;
  const subs: (() => void)[] = [];
  const waiting: { key: string; fn: () => void }[] = [];
  let toastEl: HTMLElement | null = null;
  const FOCUSABLE =
    'a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), summary, [tabindex]:not([tabindex="-1"])';
  const SIZES = new Set(['wide', 'bottom']);
  const TINTS = new Set(['fail', 'ask', 'out', 'io']);

  // EPHEMERAL is an ephemeral dialog of looprail.json.sheet.
  const EPHEMERAL = 'dialog.jv-dlg';

  // ephemeral says an ephemeral dialog shows, so the open modal leaves the
  // keys and the focus to it.
  function ephemeral(): boolean {
    return !!document.querySelector(EPHEMERAL + '[open]');
  }

  // KEEP is the header's row of inputs, which an open modal leaves
  // pressable, so its fold, a value chip or +N works above the modal.
  const KEEP = 'header.top .inrow';

  function kept(t: EventTarget | null): boolean {
    return t instanceof Element && !!t.closest(KEEP);
  }

  // around gives the page's elements a modal makes inert: every child of
  // body but the shell's own, and around the header's row of inputs every
  // sibling on the way down to it, so it alone stays pressable. A page
  // fills the parts it swaps in in place, so they stay inert.
  function around(): HTMLElement[] {
    const keep = document.querySelector(KEEP);
    const out: HTMLElement[] = [];
    let kids = Array.from(document.body.children) as HTMLElement[];
    for (;;) {
      let down: HTMLElement | null = null;
      for (const e of kids) {
        if (e === keep || e.inert || e.classList.contains('lm-ov') || e.classList.contains('lm-toast') || e.matches(EPHEMERAL)) continue;
        if (keep && e.contains(keep)) down = e;
        else out.push(e);
      }
      if (!down) return out;
      kids = Array.from(down.children) as HTMLElement[];
    }
  }

  let watched: Element | null = null;
  const sized = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => {
    if (current) lift(current.ov);
  });

  // lift sets the room an open modal leaves at its top for the header's
  // row of inputs while it shows, which the scrim does not cover; again
  // when the row folds, unfolds or wraps.
  function lift(ov: HTMLElement): void {
    const row = document.querySelector(KEEP);
    if (sized && row !== watched) {
      if (watched) sized.unobserve(watched);
      if (row) sized.observe(row);
      watched = row;
    }
    const r = row && row.getClientRects().length ? row.getBoundingClientRect() : null;
    const on = !!r && r.bottom > 0 && r.top < window.innerHeight;
    document.body.classList.toggle('lm-keep', on);
    if (on && r) ov.style.setProperty('--lm-top', Math.ceil(r.bottom) + 'px');
    else ov.style.removeProperty('--lm-top');
  }

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    e.className = cls;
    return e;
  }

  // later throws e once the caller is done, so one failing callback stops
  // none of the others.
  function later(e: unknown): void {
    setTimeout(() => {
      throw e;
    });
  }

  export function other(): boolean {
    return Array.from(document.querySelectorAll('[aria-modal="true"]')).some((e) => !e.closest('.lm-ov') && e.getClientRects().length > 0);
  }

  export function busy(): boolean {
    return !!current || other();
  }

  // settle runs once no open or close is under way: the queue opens what
  // waits while the page is free, then onFree hears that it is free.
  function settle(): void {
    if (depth) return;
    if (settling) {
      again = true;
      return;
    }
    settling = true;
    try {
      do {
        again = false;
        while (waiting.length && !busy()) {
          const it = waiting.shift();
          if (!it) break;
          try {
            it.fn();
          } catch (e) {
            later(e);
          }
        }
      } while (again);
      if (busy()) {
        wasBusy = true;
        return;
      }
      if (!wasBusy) return;
      wasBusy = false;
      subs.slice().forEach((fn) => {
        if (busy() || subs.indexOf(fn) < 0) return;
        try {
          fn();
        } catch (e) {
          later(e);
        }
      });
    } finally {
      settling = false;
    }
  }

  // dialogIn is whether the record's target is, or holds, a dialog.
  function dialogIn(r: MutationRecord): boolean {
    const t = r.target;
    return t instanceof Element && (t.matches('[aria-modal="true"]') || !!t.querySelector('[aria-modal="true"]'));
  }

  // A dialog that is not the shell's shows and hides through its hidden
  // attribute, on itself or on what holds it: the queue hears when one
  // closes. With nothing open, nothing busy before and nothing waiting,
  // only a change on or around a dialog is worth a look at the page.
  new MutationObserver((records) => {
    if (!current && !wasBusy && !waiting.length && !records.some(dialogIn)) return;
    if (busy()) wasBusy = true;
    else if (wasBusy || waiting.length) settle();
  }).observe(document.documentElement, { subtree: true, attributes: true, attributeFilter: ['hidden', 'aria-modal'] });

  export function make(opts: Options): LooprailModalPart | null {
    if (!opts || typeof opts.el !== 'string' || !opts.el) return null;
    const o = opts;
    const cls = o.cls || {};
    const ov = el('div', 'lm-ov' + (cls.ov ? ' ' + cls.ov : ''));
    const scrim = el('div', 'lm-scrim' + (cls.scrim ? ' ' + cls.scrim : ''));
    const sheet = el('div', 'lm-sheet' + (cls.sheet ? ' ' + cls.sheet : ''));
    const head = el('header', 'lm-head' + (cls.head ? ' ' + cls.head : ''));
    const body = el('div', 'lm-body' + (cls.body ? ' ' + cls.body : ''));
    const foot = el('footer', 'lm-foot' + (cls.foot ? ' ' + cls.foot : ''));
    ov.dataset.el = o.el;
    ov.dataset.size = o.size && SIZES.has(o.size) ? o.size : 'default';
    if (o.tint && TINTS.has(o.tint)) ov.dataset.tint = o.tint;
    ov.hidden = true;
    sheet.setAttribute('role', 'dialog');
    sheet.setAttribute('aria-modal', 'true');
    if (o.label) sheet.setAttribute('aria-labelledby', o.label);
    if (o.describe) sheet.setAttribute('aria-describedby', o.describe);
    sheet.append(head, body, foot);
    ov.append(scrim, sheet);
    document.body.append(ov);

    let opener: Element | null = null;
    let inerted: HTMLElement[] = [];
    let disabled: HTMLButtonElement[] = [];
    const m: LooprailModalPart = { ov, scrim, sheet, head, body, foot, name: o.el, open, close, isOpen, focusIn, busy: goBusy, key };

    function isOpen(): boolean {
      return current === m;
    }

    function closer(): HTMLElement | null {
      return o.close ? sheet.querySelector<HTMLElement>(o.close) : null;
    }

    function focusables(): HTMLElement[] {
      return Array.from(sheet.querySelectorAll<HTMLElement>(FOCUSABLE)).filter((e) => e.getClientRects().length > 0);
    }

    function focusIn(): void {
      // first may give any element; the callers give one that takes focus.
      const f = ((o.first && o.first()) || closer() || focusables()[0] || null) as HTMLElement | null;
      if (f) f.focus({ preventScroll: true });
    }

    function open(from?: Element | null): boolean {
      if (current === m) {
        if (!sheet.contains(document.activeElement)) focusIn();
        return true;
      }
      if (current) return false;
      depth++;
      try {
        current = m;
        wasBusy = true;
        opener = from && from !== document.body ? from : null;
        inerted = around();
        inerted.forEach((e) => {
          e.inert = true;
        });
        ov.hidden = false;
        document.body.classList.add('lm-open');
        lift(ov);
        try {
          if (o.onOpen) o.onOpen();
        } catch (e) {
          // A failed open changes nothing: it is undone, unless onOpen
          // closed it already, and the caller hears no onClose.
          if (current === m) undo(false);
          later(e);
        }
        if (current === m && !sheet.contains(document.activeElement)) focusIn();
      } finally {
        depth--;
      }
      const ok = current === m;
      settle();
      return ok;
    }

    function close(quiet?: boolean, why?: string): void {
      if (current !== m) return;
      depth++;
      try {
        undo(quiet);
        if (o.onClose) o.onClose(why || 'call');
      } finally {
        depth--;
      }
      settle();
    }

    // undo takes down what open put up, and gives focus back as close
    // says.
    function undo(quiet?: boolean): void {
      const inside = ov.contains(document.activeElement);
      current = null;
      ov.hidden = true;
      document.body.classList.remove('lm-open', 'lm-keep');
      inerted.forEach((e) => {
        e.inert = false;
      });
      inerted = [];
      enable();
      // from and fallback may give any element; the callers give one that
      // takes focus.
      let back = opener as HTMLElement | null;
      opener = null;
      if ((!back || !back.isConnected) && o.fallback) back = o.fallback() as HTMLElement | null;
      if (back && back.isConnected && (!quiet || inside)) back.focus({ preventScroll: true });
    }

    function enable(): void {
      sheet.removeAttribute('aria-busy');
      disabled.forEach((b) => {
        b.disabled = false;
      });
      disabled = [];
    }

    function goBusy(on: boolean): void {
      if (!on) {
        enable();
        return;
      }
      sheet.setAttribute('aria-busy', 'true');
      const them = Array.from(sheet.querySelectorAll<HTMLButtonElement>(o.answers || '[data-answer]'));
      const a = document.activeElement as HTMLButtonElement | null;
      const x = closer();
      if (x && (!sheet.contains(a) || (a && them.indexOf(a) >= 0) || (a && a.disabled))) x.focus({ preventScroll: true });
      them.forEach((b) => {
        if (b.disabled) return;
        b.disabled = true;
        disabled.push(b);
      });
    }

    // key takes a key pressed while the modal is open, wherever focus is:
    // the caller first, then Esc closes it and Tab stays inside.
    function key(e: KeyboardEvent): void {
      e.stopPropagation();
      if (o.onKey && o.onKey(e)) return;
      if (e.defaultPrevented) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        close(false, 'esc');
        return;
      }
      if (e.key !== 'Tab') return;
      const all = focusables();
      if (!all.length) {
        e.preventDefault();
        return;
      }
      const first = all[0];
      const last = all[all.length - 1];
      const at = document.activeElement;
      if (e.shiftKey && (at === first || !sheet.contains(at))) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && (at === last || !sheet.contains(at))) {
        e.preventDefault();
        first.focus();
      }
    }

    ov.addEventListener('keydown', (e) => {
      if (current === m) key(e);
    });
    scrim.addEventListener('click', () => {
      close(false, 'scrim');
    });
    return m;
  }

  // A key pressed with focus outside the open modal, on body, still
  // reaches it.
  document.addEventListener(
    'keydown',
    (e) => {
      if (current && !current.ov.contains(e.target as Node | null) && !ephemeral()) current.key(e);
    },
    true,
  );

  document.addEventListener('focusin', (e) => {
    if (current && !current.ov.contains(e.target as Node | null) && !ephemeral() && !kept(e.target)) current.focusIn();
  });

  // A section of the header folded or unfolded, or a part of it drawn
  // again, moves or resizes the row of inputs at once: the modal is lifted
  // then, not on a later frame as the row's observer would.
  const relift = (): void => {
    if (current) lift(current.ov);
  };
  window.addEventListener('resize', relift);
  document.addEventListener('looprail-fold', relift);
  document.addEventListener('looprail-header', relift);

  export function open(): LooprailModalPart | null {
    return current;
  }

  export function openName(): string {
    return current ? current.name : '';
  }

  export function toast(words: string): void {
    if (!toastEl) {
      toastEl = el('div', 'lm-toast');
      toastEl.setAttribute('role', 'status');
      document.body.append(toastEl);
    }
    const t = toastEl;
    t.textContent = words;
    t.classList.remove('is-on');
    void t.offsetWidth;
    t.classList.add('is-on');
    clearTimeout(t.dataset.t ? Number(t.dataset.t) : 0);
    t.dataset.t = String(
      setTimeout(() => {
        t.classList.remove('is-on');
      }, 3200),
    );
  }

  export function onFree(fn: () => void): () => void {
    subs.push(fn);
    return () => {
      const i = subs.indexOf(fn);
      if (i >= 0) subs.splice(i, 1);
    };
  }

  export function hold(fn: () => void): void {
    depth++;
    try {
      fn();
    } finally {
      depth--;
    }
    settle();
  }

  function at(key: string): number {
    for (let i = 0; i < waiting.length; i++) if (waiting[i].key === key) return i;
    return -1;
  }

  export const queue = {
    add(key: string, fn: () => void): void {
      const i = at(key);
      if (i >= 0) waiting[i].fn = fn;
      else waiting.push({ key, fn });
      settle();
    },
    remove(key: string): void {
      const i = at(key);
      if (i >= 0) waiting.splice(i, 1);
    },
    has(key: string): boolean {
      return at(key) >= 0;
    },
  };
}
