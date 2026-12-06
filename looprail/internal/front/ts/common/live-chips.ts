// live-chips.js makes the path chips of a page's header work, on the
// Simple page and the Expert page alike. Its name starts with live, so the
// Expert page carries it in its live set only, where its chips are, and
// the Simple page names it in web2's scripts. A path chip is a button, .pathchip in a
// .runchips box under .top, that holds its path in data-path, the path
// relative to the folder the run started in in data-rel, its name in
// data-chip and what it names in data-what. While the pointer is on it or
// it has the focus, the box's .chiptip shows its relative path under it; a
// click, or Enter or Space, copies its absolute path and flashes "copied",
// and the box's .chipsaid tells a screen reader.
namespace looprail.chips {
  // FLASH is how long a chip says it copied, in milliseconds.
  const FLASH = 1200;

  // relative is a path as the header shows it: relative to root, the
  // folder the run started in, or short, as looprail.kit.short says, when
  // it lies outside root or the page was not told it.
  export function relative(path: string, root: string | undefined): string {
    if (root) {
      const r = String(root).replace(/[\\/]+$/, '');
      if (path === r) return '.';
      if (path.indexOf(r) === 0 && /[\\/]/.test(path.charAt(r.length))) return path.slice(r.length + 1);
    }
    return looprail.kit.short(path);
  }

  // said is what a screen reader hears once a chip naming what, with path,
  // copied it, or did not.
  export function said(what: string, path: string, ok: boolean): string {
    return ok ? 'Copied the absolute path of ' + what + '.' : 'Could not copy the path of ' + what + ': ' + path;
  }

  const timers = new WeakMap<HTMLElement, number>();

  // over is the chip the pointer is on, null when it is on none.
  let over: HTMLElement | null = null;
  let wired = false;

  function chipOf(t: EventTarget | null): HTMLButtonElement | null {
    return t instanceof Element ? t.closest<HTMLButtonElement>('.top .runchips .pathchip') : null;
  }

  function boxOf(c: HTMLElement): HTMLElement | null {
    return c.closest<HTMLElement>('.runchips');
  }

  // sync shows the tip of box's chips under the chip the pointer is on,
  // else the one with the focus, focused or the active element, and hides
  // it when neither is.
  function sync(box: HTMLElement | null, focused?: EventTarget | null): void {
    const tip = box && box.querySelector<HTMLElement>('.chiptip');
    if (!box || !tip) return;
    const f = focused === undefined ? document.activeElement : focused;
    const c = over && box.contains(over) ? over : f instanceof HTMLElement && box.contains(f) && f.matches('.pathchip') ? f : null;
    tip.textContent = c ? c.dataset.rel || '' : '';
    tip.hidden = !tip.textContent;
    if (c && !tip.hidden) place(tip, c);
  }

  // place puts tip under chip c, starting at its left edge and moved left
  // only as far as it must to stay inside the line that holds it.
  function place(tip: HTMLElement, c: HTMLElement): void {
    const host = tip.offsetParent || document.body;
    const hb = host.getBoundingClientRect();
    const cb = c.getBoundingClientRect();
    tip.style.left = '0px';
    const room = Math.max(0, hb.width - tip.offsetWidth);
    tip.style.left = Math.round(Math.max(0, Math.min(cb.left - hb.left, room))) + 'px';
    tip.style.top = Math.round(cb.bottom - hb.top + 6) + 'px';
  }

  function flash(c: HTMLElement, ok: boolean): void {
    clearTimeout(timers.get(c));
    if (!c.style.minWidth) c.style.minWidth = c.offsetWidth + 'px';
    c.textContent = ok ? 'copied' : 'not copied';
    c.classList.toggle('copied', ok);
    c.classList.toggle('uncopied', !ok);
    const box = boxOf(c);
    const sr = box && box.querySelector('.chipsaid');
    if (sr) sr.textContent = said(c.dataset.what || '', c.dataset.path || '', ok);
    timers.set(
      c,
      setTimeout(() => {
        c.textContent = c.dataset.chip ?? null;
        c.classList.remove('copied', 'uncopied');
        c.style.minWidth = '';
        if (sr) sr.textContent = '';
      }, FLASH),
    );
  }

  function copy(c: HTMLElement): void {
    const path = c.dataset.path || '';
    if (path)
      void looprail.kit.copy(path).then((ok) => {
        flash(c, ok);
      });
  }

  // wire makes the page's path chips work, as they are now and as they
  // are drawn again: once, however often it is called.
  export function wire(): void {
    if (wired || typeof document === 'undefined') return;
    wired = true;
    document.addEventListener('click', (e) => {
      const c = chipOf(e.target);
      if (c) copy(c);
    });
    document.addEventListener('mouseover', (e) => {
      const c = chipOf(e.target);
      if (c) {
        over = c;
        sync(boxOf(c));
      }
    });
    document.addEventListener('mouseout', (e) => {
      const c = chipOf(e.target);
      if (!c || c.contains(e.relatedTarget as Node | null)) return;
      if (over === c) over = null;
      sync(boxOf(c));
    });
    document.addEventListener('focusin', (e) => {
      const c = chipOf(e.target);
      if (c) sync(boxOf(c), c);
    });
    document.addEventListener('focusout', (e) => {
      const c = chipOf(e.target);
      if (c) sync(boxOf(c), e.relatedTarget);
    });
  }
}
