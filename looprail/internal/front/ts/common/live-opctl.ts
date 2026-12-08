// live-opctl.js keeps the Ask Operator control of a run's header, the one
// both pages show: the server draws it, from the op template of web2's
// page, as the header's op part, and this script counts on its badge how
// many of the operator's status updates are new to this browser. The
// server marks each update it keeps by its content, so a mark stays the
// same across servers that follow the same run. Its name starts with live,
// so the Expert page carries it in its live set only, and the Simple page
// names it in web2's scripts. A click on the control shows the Ask
// Operator view on either page, each in its own way: the Simple page at
// #operator, in place of the run, the Expert page as a view of its own.
namespace looprail.opctl {
  // marks are the marks of the updates the server keeps, oldest first, as
  // the control's data-updates holds them.
  export function marks(attr: string): string[] {
    return attr.split(' ').filter((m) => m !== '');
  }

  // unread is how many of updates, the marks of the kept status updates
  // oldest first, came after seen, the mark of the latest this browser saw:
  // all of them when it saw none, or when the one it saw is kept no more.
  // Two updates the same have the same mark, and the latest of them counts.
  export function unread(updates: string[], seen: string | null): number {
    const i = seen === null ? -1 : updates.lastIndexOf(seen);
    return updates.length - 1 - i;
  }

  // firstSeen is what a browser that never opened the operator counts as
  // seen, from the updates it found as the page loaded: all but the
  // latest, so a backlog reads as one new update.
  export function firstSeen(updates: string[]): string | null {
    return updates.length >= 2 ? updates[updates.length - 2] : null;
  }

  // seenKey is where a browser keeps the mark of the run's latest update it
  // saw.
  export function seenKey(run: string): string {
    return 'looprail-operator-seen:' + run;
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
