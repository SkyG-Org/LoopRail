// live-where.js makes the identity line of the live page's header work,
// once live.js filled it. A path chip, a button, shows its path relative
// to the folder the run started in, in a tip under it, while the pointer
// is on it or it has the focus; a click, or Enter or Space, copies its absolute path and
// flashes "copied", and a screen reader hears it. A click on the
// description, or Enter or Space on it, opens it to its full text and
// closes it again; its title keeps the full text too.
namespace looprail.liveWhere {
  // FLASH is how long a chip says it copied, in milliseconds.
  const FLASH = 1200;
  const timers = new WeakMap<HTMLElement, number>();

  // over is the chip the pointer is on, null when it is on none.
  let over: HTMLElement | null = null;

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
    const said = box && box.querySelector('.chipsaid');
    if (said) said.textContent = ok ? 'Copied the absolute path of ' + c.dataset.what + '.' : 'Could not copy the path of ' + c.dataset.what + ': ' + c.dataset.path;
    timers.set(
      c,
      setTimeout(() => {
        c.textContent = c.dataset.chip ?? null;
        c.classList.remove('copied', 'uncopied');
        c.style.minWidth = '';
        if (said) said.textContent = '';
      }, FLASH),
    );
  }

  function copy(c: HTMLElement): void {
    const path = c.dataset.path || '';
    if (path)
      void window.LooprailKit.copy(path).then((ok) => {
        flash(c, ok);
      });
  }

  function toggle(lead: HTMLElement): void {
    const open = !lead.classList.contains('open');
    lead.classList.toggle('open', open);
    lead.setAttribute('aria-expanded', String(open));
  }

  function leadOf(t: EventTarget | null): HTMLElement | null {
    return t instanceof Element ? t.closest<HTMLElement>('.top .vtitle .lead[aria-expanded]') : null;
  }

  document.addEventListener('click', (e) => {
    const c = chipOf(e.target);
    if (c) {
      copy(c);
      return;
    }
    const lead = leadOf(e.target);
    const sel = window.getSelection();
    // Selecting part of the description to copy it leaves it as it is.
    if (lead && !(sel && !sel.isCollapsed && lead.contains(sel.anchorNode))) toggle(lead);
  });
  document.addEventListener('keydown', (e) => {
    const lead = leadOf(e.target);
    if (lead && e.target === lead && (e.key === 'Enter' || e.key === ' ')) {
      e.preventDefault();
      toggle(lead);
    }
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
