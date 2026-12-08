// operator.ts holds what the Simple page decides about its operator with
// no page under it: how many of the operator's status updates are new to
// this browser. The server marks each update it keeps by its content, so a
// mark stays the same across servers that follow the same run.
namespace looprail.operator {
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

  // firstSeen is what a browser that never showed the operator's view counts as seen,
  // from the updates it found as the page loaded: all but the latest, so a
  // backlog reads as one new update.
  export function firstSeen(updates: string[]): string | null {
    return updates.length >= 2 ? updates[updates.length - 2] : null;
  }

  // seenKey is where a browser keeps the mark of the run's latest update it
  // saw.
  export function seenKey(run: string): string {
    return 'looprail-operator-seen:' + run;
  }
}
