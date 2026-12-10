// live-outline shows each step's state on its entry in the step list beside
// a step's details on the live page, so the filter finds a step by its state
// too.
namespace looprail.liveOutline {
  function all(sel: string): HTMLElement[] {
    return Array.from(document.querySelectorAll<HTMLElement>(sel));
  }

  function byPath(path: string): string {
    return '[data-path="' + CSS.escape(path) + '"]';
  }

  function paintEntry(live: typeof looprail.live, li: HTMLElement, path: string): void {
    const st = live.status(path);
    const a = li.querySelector<HTMLElement>(':scope > a.entry, :scope > details > summary > a.entry');
    if (!a) return;
    let b = a.querySelector<HTMLElement>(':scope > .st');
    if (!st) {
      if (b) b.remove();
      delete li.dataset.status;
      delete li.dataset.state;
      return;
    }
    if (!b) {
      b = document.createElement('span');
      a.insertBefore(b, a.querySelector(':scope > .kd'));
    }
    b.className = 'st st-' + st;
    const said = live.says(st, live.executions(path).map(live.until).filter(Boolean)[0]);
    b.textContent = said;
    li.dataset.status = st;
    li.dataset.state = said;
  }

  export function start(): void {
    const live = looprail.live;
    if (!live) return;
    live.onPaint((paths: Set<string>, whole: boolean) => {
      const entries = whole ? all('.tree li[data-path]') : Array.from(paths).flatMap((p) => all('.tree li' + byPath(p)));
      entries.forEach((li) => paintEntry(live, li, li.dataset.path ?? ''));
    });
  }

  start();
}
