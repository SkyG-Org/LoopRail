// live-opctl.js keeps the Ask Operator control of a run's header, the one
// both pages show: the server draws it, from the op template of web2's
// page, as the header's op part, and this script counts on its badge how
// many of the operator's status updates are new to this browser. The
// server marks each update it keeps by its place among every update the
// run posted, 1 for the first, so two updates that say the same count as
// two, and a mark stays the same across servers that follow the same run.
// Its name starts with live, so the Expert page carries it in its live set
// only, and the Simple page names it in web2's scripts.
//
// The control works the same on both pages. Ask Operator opens the
// Operator view: the Simple page shows it at #operator, in place of the
// run, and the Expert page as a view of its own. While the view shows,
// the control reads Close Operator and is the page current, and the page
// switch's link to the page itself is no longer current, so both of its
// links lead out of the view, each to its mode. Close Operator returns to
// the mode the view was opened from: the page's own, once the page showed
// its run since it loaded; else the mode last used in this browser, which
// can be the other page's.
namespace looprail.opctl {
  // Mode is a page of the run a person works in: the Simple page or the
  // Expert page.
  export type Mode = 'simple' | 'expert';

  // modeKey is where a browser keeps the mode last used.
  export const modeKey = 'looprail-mode';

  // label is what the control reads: Close Operator while the Operator
  // view shows, else Ask Operator.
  export function label(showing: boolean): string {
    return showing ? 'Close Operator' : 'Ask Operator';
  }

  // closeTo is the mode Close Operator returns to: origin, the mode the
  // view was opened from, when the page knows it; else last, the mode last
  // used in this browser, when it is one; else here, the page's own.
  export function closeTo(origin: Mode | null, last: string | null, here: Mode): Mode {
    if (origin) return origin;
    if (last === 'simple' || last === 'expert') return last;
    return here;
  }

  // used keeps mode as the one last used in this browser.
  export function used(mode: Mode): void {
    try {
      localStorage.setItem(modeKey, mode);
    } catch {
      // no storage: Close Operator returns to the page's own mode
    }
  }

  // lastUsed is the mode last used in this browser, as it keeps it, or
  // null for none.
  export function lastUsed(): string | null {
    return stored(modeKey);
  }

  // switchLink is the page switch's link to mode.
  export function switchLink(mode: Mode): HTMLAnchorElement | null {
    return document.querySelector<HTMLAnchorElement>('.pageswitch a[data-switch="' + mode + '"]');
  }

  // paint says, on the page of mode here, whether the Operator view
  // shows: the control's label, the control current while it shows, and
  // the page switch's link to here current only while it does not. What
  // the view shows is seen.
  export function paint(showing: boolean, here: Mode): void {
    const ctl = control();
    if (ctl) {
      const cta = ctl.querySelector<HTMLElement>('.opcta');
      if (cta && cta.textContent !== label(showing)) cta.textContent = label(showing);
      if (showing) ctl.setAttribute('aria-current', 'page');
      else ctl.removeAttribute('aria-current');
    }
    const self = switchLink(here);
    if (self) {
      self.classList.toggle('on', !showing);
      if (showing) self.removeAttribute('aria-current');
      else self.setAttribute('aria-current', 'page');
    }
    fresh(showing);
  }

  // marks are the marks of the updates the server keeps, oldest first, as
  // the control's data-updates holds them.
  export function marks(attr: string): string[] {
    return attr.split(' ').filter((m) => m !== '');
  }

  // unread is how many of updates, the marks of the kept status updates
  // oldest first, came after seen, the mark of the latest this browser saw:
  // those numbered after it, also once the server keeps it no more, and
  // all of them when it saw none, or a mark that is not a number.
  export function unread(updates: string[], seen: string | null): number {
    const last = seen === null ? NaN : Number(seen);
    if (!Number.isInteger(last)) return updates.length;
    return updates.filter((m) => Number(m) > last).length;
  }

  // firstSeen is what a browser that never opened the operator counts as
  // seen, from the updates it found as the page loaded: all but the
  // latest, so a backlog reads as one new update.
  export function firstSeen(updates: string[]): string | null {
    return updates.length >= 2 ? updates[updates.length - 2] : null;
  }

  // seenKey is where a browser keeps the mark of the run's latest update it
  // saw. It is not the key of the marks by content an older looprail kept,
  // which no update has now.
  export function seenKey(run: string): string {
    return 'looprail-operator-seen-n:' + run;
  }

  // seen is the mark of the latest update this page counts as seen while the
  // browser stores none: null for none, undefined until the page finds the
  // control.
  let seen: string | null | undefined;

  // control is the header's control, when the run has an operator.
  export function control(): HTMLElement | null {
    return document.querySelector<HTMLElement>('[data-op-open]');
  }

  // fresh writes how many of the operator's updates are new to this browser
  // on the control's badge. While showing, the page shows the operator's
  // updates drawn as they are now, so all of them are seen.
  export function fresh(showing: boolean): void {
    const ctl = control();
    const badge = ctl?.querySelector<HTMLElement>('[data-op-new]');
    if (!ctl || !badge) return;
    const updates = marks(ctl.dataset.updates ?? '');
    const key = seenKey(ctl.dataset.run ?? '');
    if (seen === undefined) seen = firstSeen(updates);
    if (showing) {
      seen = updates.length > 0 ? updates[updates.length - 1] : null;
      try {
        if (seen !== null) localStorage.setItem(key, seen);
      } catch {
        // no storage: the mark lasts until the page reloads
      }
    }
    const k = unread(updates, stored(key) ?? seen);
    badge.hidden = k === 0;
    badge.textContent = k > 0 ? k + ' new' : '';
  }

  function stored(key: string): string | null {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  }
}
