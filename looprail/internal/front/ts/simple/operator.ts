// operator.ts holds what the Simple page decides about its operator with
// no page under it: how many of the operator's status updates are new to
// this browser.
namespace looprail.operator {
  // unread is how many of updates status updates are new: those after the
  // count this browser stored when it last opened the sheet. A browser that
  // never opened it counts the updates after the first it found, at, so a
  // backlog reads as one new update.
  export function unread(updates: number, stored: number | null, at: number): number {
    const seen = stored !== null && Number.isFinite(stored) ? stored : Math.max(at - 1, 0);
    return Math.max(updates - Math.min(seen, updates), 0);
  }

  // seenKey is where a browser keeps the count of the run's updates it saw.
  export function seenKey(run: string): string {
    return 'looprail-operator-seen:' + run;
  }
}
