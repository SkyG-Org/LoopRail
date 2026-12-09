// live-header.js makes the one header of a run's two pages work, on the
// Simple page and the Expert page alike. Its name starts with live, so the
// Expert page carries it in its live set only, and the Simple page names it
// in web2's scripts. The header is header.top.blend.
//
// Three sections fold, each by its chevron, a .fold button whose
// data-fold names it: slots, inputs and now. A folded section's name is
// on the header as c-<name>. Every section starts folded; the address
// names the open ones, as ?open=slots,inputs,now, and each toggle rewrites
// it in place, so a reload or a shared link opens the same sections. The
// page switch carries the same open, so the other page opens them too.
// Nothing else keeps them. Each toggle sends looprail-fold, with the
// section's name, once the header is painted.
//
// The title row and the status bar stay pinned as the page scrolls: the
// status bar sits right under the title row, whatever height that row
// wraps to, through --toph. Once the page scrolled, the header has
// scrolled, which under 700px folds an open status bar to its thin form.
// On a page whose panes scroll in place of the page, a pane a person
// scrolled down gives the header inner, which drops the parts that would
// scroll away, until the pane is back at its top.
//
// An Expert page served beside the Simple page, whose header names the
// Simple page's changes in data-view, draws its Ask Operator control, its
// inputs and its status bar from them: the server draws the three parts
// for the two pages alike. Each part drawn sends looprail-header, with
// the part's name.
//
// The +N chip beside the inputs' chips opens every input of the run in an
// ephemeral modal of looprail.json.sheet, on either page and without
// leaving it: each input by its name, its value as looprail.json.value
// draws it, a secret's masked. The server draws the rows in the inputs
// part, in a <template data-inputs-all>, so the modal shows them as the
// part last drew them. Like the value viewer, the modal is out of the live
// page's modal queue, opens above a modal that is open, and Esc closes it
// alone.
namespace looprail.header {
  export const SECTIONS = ['slots', 'inputs', 'now'];

  // opened is the sections the query search names open, in its order,
  // with what is no section left out.
  export function opened(search: string): string[] {
    const v = new URLSearchParams(search).get('open') || '';
    return v.split(',').filter((s, i, all) => SECTIONS.indexOf(s) >= 0 && all.indexOf(s) === i);
  }

  // withOpen is the query search with open naming the sections open, or
  // no open at all when none is, last, and the rest of it as it was. Its
  // commas stay as they are, so the address reads as a person writes it.
  export function withOpen(search: string, open: string[]): string {
    const q = new URLSearchParams(search);
    q.delete('open');
    const parts = q.toString() ? [q.toString()] : [];
    if (open.length) parts.push('open=' + open.join(','));
    return parts.length ? '?' + parts.join('&') : '';
  }

  // switchTo is the page switch link href with open naming the sections
  // open, so the other page opens the same ones.
  export function switchTo(href: string, open: string[]): string {
    return href.split(/[?#]/)[0] + withOpen('', open);
  }

  function top(): HTMLElement | null {
    return document.querySelector<HTMLElement>('header.top.blend');
  }

  // paint folds each section the address does not name open, says so on
  // its chevron, and carries the open ones on the page switch.
  export function paint(): void {
    const h = top();
    if (!h) return;
    const open = opened(location.search);
    SECTIONS.forEach((s) => h.classList.toggle('c-' + s, open.indexOf(s) < 0));
    h.querySelectorAll<HTMLElement>('.fold[data-fold]').forEach((b) => {
      b.setAttribute('aria-expanded', String(open.indexOf(b.dataset.fold || '') >= 0));
    });
    h.querySelectorAll<HTMLAnchorElement>('.pageswitch a[href]').forEach((a) => {
      a.setAttribute('href', switchTo(a.getAttribute('href') || '', open));
    });
  }

  // toggle opens or folds the section name, and rewrites the address.
  function toggle(name: string): void {
    let open = opened(location.search).filter((s) => s !== name);
    if (top()?.classList.contains('c-' + name)) open = open.concat([name]);
    try {
      history.replaceState(history.state, '', location.pathname + withOpen(location.search, open) + location.hash);
    } catch {
      return;
    }
    paint();
    document.dispatchEvent(new CustomEvent('looprail-fold', { detail: name }));
  }

  // pin keeps --toph the height of the title row, which the status bar is
  // pinned under.
  function pin(h: HTMLElement): void {
    const row = h.querySelector<HTMLElement>('.toprow');
    if (!row) return;
    const set = (): void => document.documentElement.style.setProperty('--toph', row.offsetHeight + 'px');
    set();
    if (typeof ResizeObserver !== 'undefined') new ResizeObserver(set).observe(row);
    else window.addEventListener('resize', set);
  }

  // moved is when a person last turned a wheel, swiped or pressed a key.
  let moved = 0;

  // scrolled marks how far the page, or a pane of it, has scrolled.
  function scrolled(h: HTMLElement, e: Event): void {
    const page = document.scrollingElement || document.documentElement;
    if (e.target === document || e.target === page) {
      h.classList.toggle('scrolled', page.scrollTop > 8);
      return;
    }
    const pane = e.target;
    if (!(pane instanceof HTMLElement) || h.contains(pane) || pane.clientHeight < window.innerHeight * 0.4) return;
    if (page.scrollHeight > window.innerHeight + 1) return;
    if (pane.scrollTop === 0) h.classList.remove('inner');
    // Only a person's own scroll drops them: the Line following the run
    // scrolls its pane too.
    else if (pane.scrollTop > 24 && Date.now() - moved < 800) h.classList.add('inner');
  }

  // follow draws the header's parts from the Simple page's changes at the
  // address src: only the parts it holds, which the server sends whole
  // when they change.
  function follow(h: HTMLElement, src: string): void {
    const names = Array.from(h.querySelectorAll<HTMLElement>('[data-part]')).map((p) => p.dataset.part || '');
    if (!names.length || typeof EventSource === 'undefined') return;
    const shown: Record<string, string> = {};
    const stream = new EventSource(src + '?parts=' + names.join(','));
    stream.onmessage = (e: MessageEvent<string>) => {
      let u: { parts?: Record<string, string> };
      try {
        u = JSON.parse(e.data);
      } catch {
        return;
      }
      Object.keys(u.parts || {}).forEach((name) => {
        const html = (u.parts || {})[name];
        const at = h.querySelector<HTMLElement>('[data-part="' + name + '"]');
        if (!at || shown[name] === html) return;
        shown[name] = html;
        at.innerHTML = html;
        document.dispatchEvent(new CustomEvent('looprail-header', { detail: name }));
      });
    };
  }

  // allInputs opens every input of the run, as the inputs part's template
  // holds them, in an ephemeral modal; b is the +N chip pressed.
  export function allInputs(b: HTMLElement): void {
    const t = b.closest('[data-part="inputs"]')?.querySelector<HTMLTemplateElement>('template[data-inputs-all]');
    if (!t) return;
    const s = looprail.json.sheet(t.dataset.title || 'Inputs', b, [], () => document.querySelector('header.top [data-inputs-all-open]'));
    s.dlg.classList.add('jv-inputs');
    s.body.append(t.content.cloneNode(true));
  }

  function start(): void {
    const h = top();
    if (!h) return;
    paint();
    pin(h);
    document.addEventListener('click', (e) => {
      const t = e.target instanceof Element ? e.target : null;
      const b = t ? t.closest<HTMLElement>('header.top.blend .fold[data-fold]') : null;
      if (b) toggle(b.dataset.fold || '');
      const all = t ? t.closest<HTMLElement>('header.top.blend [data-inputs-all-open]') : null;
      if (all) {
        e.preventDefault();
        allInputs(all);
      }
    });
    document.addEventListener('scroll', (e) => scrolled(h, e), { capture: true, passive: true });
    for (const kind of ['wheel', 'touchmove', 'keydown']) {
      document.addEventListener(
        kind,
        (e) => {
          if (e.isTrusted) moved = Date.now();
        },
        { capture: true, passive: true },
      );
    }
    if (h.dataset.view) follow(h, h.dataset.view);
  }

  if (typeof document !== 'undefined') {
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
    else start();
  }
}
