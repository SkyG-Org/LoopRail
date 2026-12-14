// live-header.js makes the one header of a run's two pages work, on the
// Simple page and the Expert page alike. Its name starts with live, so the
// Expert page carries it in its live set only, and the Simple page names it
// in web/simple's scripts. The header is header.top.blend.
//
// Three sections fold, each by its chevron, a .fold button whose
// data-fold names it: slots, inputs and now. A folded section's name is
// on the header as c-<name>. Every section starts folded; the address
// names the open ones, as ?open=slots,inputs,now, and each toggle rewrites
// it in place, so a reload or a shared link opens the same sections. The
// selector of the views carries the same open, so the other page opens
// them too. Nothing else keeps them. Each toggle sends looprail-fold, with
// the section's name, once the header is painted.
//
// The selector of the views, .pageswitch, is the same on both pages, and
// the server draws it as the views part: Simple, Expert, which shows the
// Line, Setup and, for a run that keeps state, State. One entry is
// current, by aria-current: Simple on the Simple page, and on the Expert
// page the entry of its view; none while the Operator view shows. A plain
// click on an entry of the Expert page, while it shows, changes its view
// in place.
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
// selector of the views, its inputs and its status bar from them: the
// server draws the four parts for the two pages alike. Each part drawn
// sends looprail-header, with the part's name, and keeps the focus on the
// entry it was on.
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

  // switchTo is the href of an entry of the selector with open naming the
  // sections open, so the page it leads to opens the same ones, and its
  // #… as it was, and its view, as Gen's simple?view=gen. An href that is
  // only a #… names a view of this page, and stays as it is.
  export function switchTo(href: string, open: string[]): string {
    const at = href.indexOf('#');
    const [page, query] = (at < 0 ? href : href.slice(0, at)).split('?');
    if (!page) return href;
    const view = new URLSearchParams(query || '').get('view');
    return page + withOpen(view ? 'view=' + encodeURIComponent(view) : '', open) + (at < 0 ? '' : href.slice(at));
  }

  // current is the entry of the selector that is current on page, gen,
  // simple or expert, showing mode: Gen on its view of the Simple page,
  // Simple on the Simple page, and on the Expert
  // page Expert for the Line and a step's detail, Setup and State for
  // theirs; none while the Operator view shows.
  export function current(page: string, mode: string): string {
    if (mode === 'operator') return '';
    if (page === 'simple' || page === 'gen') return page;
    if (mode === 'line' || mode === 'detail') return 'expert';
    return mode === 'setup' || mode === 'state' ? mode : '';
  }

  function top(): HTMLElement | null {
    return document.querySelector<HTMLElement>('header.top.blend');
  }

  // here is the page shown: gen, the Simple page's view of that name,
  // simple, or else expert, whatever its address.
  function here(): string {
    if (document.body.dataset.page !== 'simple') return 'expert';
    return document.body.dataset.view === 'gen' ? 'gen' : 'simple';
  }

  // mark makes the entry of the selector current that current says.
  export function mark(): void {
    const to = current(here(), document.body.dataset.mode || '');
    top()
      ?.querySelectorAll<HTMLElement>('.pageswitch a[data-to]')
      .forEach((a) => {
        if (a.dataset.to === to) a.setAttribute('aria-current', 'page');
        else a.removeAttribute('aria-current');
      });
  }

  // paint folds each section the address does not name open, says so on
  // its chevron, carries the open ones on the selector of the views, and
  // marks its current entry.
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
    mark();
  }

  // plain is a click with the main button and no key held, which a page
  // may take in place of following the link.
  export function plain(e: MouseEvent): boolean {
    return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;
  }

  // stay changes the Expert page's view in place, for a plain click on an
  // entry of its selector but Simple: to the view the entry's #… names.
  function stay(e: MouseEvent, a: HTMLAnchorElement): void {
    if (here() !== 'expert' || a.dataset.to === 'simple' || a.dataset.to === 'gen' || !a.hash || !plain(e)) return;
    e.preventDefault();
    if (location.hash !== a.hash) location.hash = a.hash;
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
        const on = document.activeElement;
        const to = on instanceof HTMLElement && at.contains(on) ? on.dataset.to : undefined;
        looprail.markup.put(at, html);
        if (name === 'views') paint();
        if (to) at.querySelector<HTMLElement>('[data-to="' + to + '"]')?.focus({ preventScroll: true });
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
      const entry = t ? t.closest<HTMLAnchorElement>('header.top.blend .pageswitch a[data-to]') : null;
      if (entry) stay(e, entry);
    });
    document.addEventListener('looprail-navigation', mark);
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
