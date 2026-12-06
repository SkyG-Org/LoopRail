// live-where.js makes the identity line of the live page's header work,
// once live.js filled it. Its path chips work as looprail.chips says: a
// tip under a chip shows its path relative to the folder the run started
// in, and a click, or Enter or Space, copies its absolute path and
// flashes "copied", which a screen reader hears. A click on the
// description, or Enter or Space on it, opens it to its full text and
// closes it again; its title keeps the full text too.
namespace looprail.liveWhere {
  looprail.chips.wire();

  function toggle(lead: HTMLElement): void {
    const open = !lead.classList.contains('open');
    lead.classList.toggle('open', open);
    lead.setAttribute('aria-expanded', String(open));
  }

  function leadOf(t: EventTarget | null): HTMLElement | null {
    return t instanceof Element ? t.closest<HTMLElement>('.top .vtitle .lead[aria-expanded]') : null;
  }

  document.addEventListener('click', (e) => {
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
}
