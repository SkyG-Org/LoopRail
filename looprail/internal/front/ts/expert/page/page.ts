document.documentElement.classList.add('js');

namespace looprail.page {
  // hash reads the address as id~mode~target. Only the first two ~ split
  // it, so a target such as an execution of a step named a~b keeps its own,
  // and a part that does not decode is kept as typed rather than stopping
  // the page.
  export function hash(): LooprailHash {
    const h = location.hash.slice(1);
    const i = h.indexOf('~');
    const j = i < 0 ? -1 : h.indexOf('~', i + 1);
    const decode = (t: string): string => {
      try {
        return decodeURIComponent(t);
      } catch {
        return t;
      }
    };
    return { id: decode(i < 0 ? h : h.slice(0, i)), mode: i < 0 ? '' : h.slice(i + 1, j < 0 ? undefined : j), target: j < 0 ? '' : decode(h.slice(j + 1)) };
  }

  // tab holds the base of the tab's text, what comes after the step or
  // mode: the run's title once the live page has one, else the page's name,
  // the template's title until the live page names its looprail. text is
  // the tab's text for the base, the one place the page adds - looprail,
  // and paint, which page.js sets once it routes, puts the step or mode
  // before it. lead, how the run ended once the live page knows it, comes
  // first of all, which whole adds.
  const SUFFIX = ' - looprail';
  const start = document.title;
  export const tab: LooprailTab = {
    name: start.slice(-SUFFIX.length) === SUFFIX ? start.slice(0, -SUFFIX.length) : start,
    title: '',
    lead: '',
    text: (base) => base + SUFFIX,
    whole: (text) => (tab.lead ? tab.lead + ' · ' + text : text),
    base: () => tab.title || tab.name,
    paint: () => {
      document.title = tab.whole(tab.text(tab.base()));
    },
  };

  // tabTitle(title) sets the run's title as the base of the tab's text, and
  // an empty title brings back the page's name. tabName(name) sets that
  // name, as the live page does with its looprail's. Each takes the bare
  // text, keeping what comes before it.
  export function tabTitle(title: string): void {
    if ((title || '') === tab.title) return;
    tab.title = title || '';
    tab.paint();
  }
  export function tabName(name: string): void {
    if (!name || name === tab.name) return;
    tab.name = name;
    tab.paint();
  }
  // tabLead(lead) sets what leads the tab's text, as how the run ended, and
  // an empty lead drops it.
  export function tabLead(lead: string): void {
    if ((lead || '') === tab.lead) return;
    tab.lead = lead || '';
    tab.paint();
  }
}

// page.js routes between the views of a looprail: its Line, the detail of
// one step beside the list of its steps, its Setup, its State when it
// keeps state and, on a live page, its Ask Operator.
namespace looprail.page {
  // A view is one looprail of the page, with its cards and its step list.
  interface View {
    el: HTMLElement;
    id: string;
    name: string;
    overview: HTMLElement;
    cards: HTMLElement[];
    order: Map<string, number>;
    items: Map<string, HTMLElement>;
    entries: Map<string, HTMLElement>;
    edges: { from: string; to: string }[];
    outline: HTMLElement;
    detail: HTMLElement;
    panel: HTMLElement;
    filter: HTMLInputElement;
    tree: HTMLElement;
    nomatch: HTMLElement;
    text: Map<string, string>;
  }

  looprail.kit.ready(() => {
    const $ = (sel: string, root?: ParentNode | null): HTMLElement | null => (root || document).querySelector<HTMLElement>(sel);
    const $$ = (sel: string, root?: ParentNode | null): HTMLElement[] => Array.from((root || document).querySelectorAll<HTMLElement>(sel));
    // must is the element the template always puts there.
    const must = (sel: string, root?: ParentNode | null): HTMLElement => $(sel, root) as HTMLElement;

    const index = document.getElementById('index');
    const line = looprail.line;
    let mode = 'line';
    // depth is how many history entries the detail is past the line it was
    // opened from, kept in each entry's state so the in-page Back can return
    // there rather than add an entry; 0 when it was not opened from the line.
    let depth = 0;
    let routed = false;
    // The titles, and the selectors of the views a page looprail render
    // wrote holds one of per view, which show for their view alone.
    const titles = $$('.top .title, .top > .pageswitch[data-view]');
    const narrow = window.matchMedia('(max-width: 899px)');
    const calm = window.matchMedia('(prefers-reduced-motion: reduce)');
    // Every lookup by an id from the page or the address is a Map, so an id
    // such as constructor or __proto__ finds nothing rather than a built-in.
    const views = new Map<string, View>();
    const owner = new Map<string, View>();
    const cur: { view: View | null; id: string | null; input: string | null } = { view: null, id: null, input: null };
    // The step list beside a step's details: shown or hidden on a desktop, as
    // the person last left it, and a drawer over the details on a phone that
    // starts closed.
    const panelKey = 'looprail-step-panel';
    const scrim = document.createElement('div');
    scrim.className = 'scrim';
    scrim.hidden = true;
    document.body.append(scrim);
    function storedPanel(): boolean {
      try {
        return localStorage.getItem(panelKey) !== 'hidden';
      } catch {
        return true;
      }
    }
    function setPanel(open: boolean, remember: boolean): void {
      document.body.dataset.panel = open ? 'shown' : 'hidden';
      document.body.dataset.hide = open ? '' : 'left';
      scrim.hidden = !(open && narrow.matches && mode === 'detail');
      $$('button[data-panel]').forEach((b) => {
        b.setAttribute('aria-expanded', open ? 'true' : 'false');
        b.textContent = open ? 'Hide steps' : 'Show steps';
      });
      $$('button[data-pane]').forEach((b) => {
        b.setAttribute('aria-pressed', open ? 'true' : 'false');
        b.title = b.ariaLabel = (open ? 'Hide' : 'Show') + ' Steps';
      });
      if (remember && !narrow.matches) {
        try {
          localStorage.setItem(panelKey, open ? 'shown' : 'hidden');
        } catch {
          /* the choice lasts until the page reloads */
        }
      }
    }
    function panelOpen(): boolean {
      return document.body.dataset.panel === 'shown';
    }
    setPanel(!narrow.matches && storedPanel(), false);
    narrow.addEventListener('change', () => {
      setPanel(!narrow.matches && storedPanel(), false);
    });
    scrim.addEventListener('click', () => {
      setPanel(false, false);
    });
    $$('button[data-panel], button[data-pane]').forEach((b) => {
      b.addEventListener('click', () => {
        setPanel(!panelOpen(), true);
      });
    });

    $$('.view').forEach((el) => {
      const v = makeView(el);
      views.set(v.id, v);
      owner.set(v.id, v);
      v.cards.forEach((c) => {
        owner.set(c.id, v);
      });
    });
    const only = views.size === 1 && !index ? (views.values().next().value ?? null) : null;

    function makeView(el: HTMLElement): View {
      const id = el.dataset.view ?? '';
      const v: View = {
        el,
        id,
        name: el.dataset.name ?? '',
        overview: document.getElementById(id) as HTMLElement,
        cards: $$('.cards > .card', el),
        order: new Map(),
        items: new Map(),
        entries: new Map(),
        edges: [],
        outline: must('.outline', el),
        detail: must('.detail', el),
        panel: must('.panel', el),
        filter: must('.filter', el) as HTMLInputElement,
        tree: must('.tree', el),
        nomatch: must('.nomatch', el),
        text: new Map(),
      };
      v.cards.forEach((c, i) => {
        v.order.set(c.id, i);
      });
      // The steps a step is joined to, by needs or on_fail, from the steps
      // the Line view reads.
      $$('.stepdata li[data-id]', el).forEach((s) => {
        const sid = s.dataset.id ?? '';
        (s.dataset.needs || '')
          .split(' ')
          .filter(Boolean)
          .forEach((n) => {
            v.edges.push({ from: n, to: sid });
          });
        if (s.dataset.fail) v.edges.push({ from: sid, to: s.dataset.fail });
      });
      // The filter searches a step's brief as well as its name and description.
      $$('li', v.tree).forEach((li) => {
        const lid = li.dataset.id ?? '';
        const card = document.getElementById(lid);
        const brief = card && $('.brieftext', card);
        v.items.set(lid, li);
        v.entries.set(lid, must('a.entry', li));
        v.text.set(lid, li.dataset.text + (brief ? '\n' + (brief.textContent ?? '').toLowerCase() : ''));
      });
      wire(v);
      return v;
    }

    function show(v: View | null, id: string | null, user: boolean): void {
      cur.view = v;
      cur.id = v && id && v.order.has(id) ? id : null;
      cur.input = null;
      views.forEach((o) => {
        o.el.hidden = o !== v;
      });
      if (index) index.hidden = !!v;
      const key = v ? v.id : 'index';
      titles.forEach((t) => {
        t.hidden = t.dataset.view !== key;
      });
      paint(user);
    }

    // The modes an address can name. Graph, and Steps before it folded into
    // Graph, were views of their own, and Overview came before the Line view:
    // an address that names one of them opens the Line, as the selector's
    // Expert does. Setup opens the agents, decision models and limits the
    // looprail runs with, State, where the view offers it, the state the run
    // keeps or the looprail declares, and, on a live page that offers it,
    // Operator the Ask Operator view.
    const modes = ['line', 'setup', 'state', 'operator', 'graph', 'steps', 'overview'];

    // offers is whether the view v has a view of mode: Operator on the live
    // page, whose header's Ask Operator control opens it; State for a run
    // or a looprail that keeps state, as looprail.state.any says on a live
    // page before the selector's State arrives, else as the selector of v
    // on a page looprail render wrote says.
    function offers(v: View, mode: string): boolean {
      if (mode === 'operator') return !!(looprail as { live?: unknown }).live;
      const st = (looprail as { state?: { any(): boolean } }).state;
      if (mode === 'state' && (looprail as { live?: unknown }).live && st) return st.any();
      return $$('.top .pageswitch[data-view]').some((n) => n.dataset.view === v.id && !!$('[data-to="' + mode + '"]', n));
    }

    function route(user: boolean): void {
      const parts = hash();
      const whole = parts.id + '~' + parts.mode;
      let id = parts.id;
      // A folder's step ids hold a ~ themselves, as checks~list, so an
      // address that is not a view's mode names a step when the whole of it is one.
      if (parts.mode && modes.indexOf(parts.mode) < 0 && owner.has(whole)) id = whole;
      const v = owner.get(id) || only;
      const prevMode = mode;
      const prevView = cur.view;
      const prevDepth = depth;
      mode = v && v.order.has(id) ? 'detail' : v && parts.mode === 'setup' ? 'setup' : v && (parts.mode === 'state' || parts.mode === 'operator') && offers(v, parts.mode) ? parts.mode : 'line';
      depth = 0;
      if (mode === 'detail') {
        let st = history.state;
        if (!st || typeof st.depth !== 'number') {
          const fromLine = routed && prevView === v;
          st = { depth: !fromLine ? 0 : prevMode !== 'detail' ? 1 : prevDepth > 0 ? prevDepth + 1 : 0 };
          history.replaceState(st, '', location.href);
        }
        depth = st.depth;
      }
      routed = true;
      show(v, v && id !== v.id ? id : null, user);
      document.dispatchEvent(new Event('looprail-navigation'));
    }

    // go selects through the address, so the selection is a link and survives
    // a reload. Stepping replaces the entry rather than adding one.
    function go(id: string, replace?: boolean): void {
      if (replace) {
        history.replaceState(mode === 'detail' ? history.state : { depth: 0 }, '', '#' + id);
        route(true);
      } else if (location.hash === '#' + id) {
        route(true);
      } else {
        location.hash = id;
      }
    }

    // back returns to the line the detail was opened from, so the browser's
    // Back from there leaves the line rather than reopening the detail. A
    // detail opened from a link has no line behind it and opens the line.
    function back(): void {
      if (!cur.view) return;
      if (mode === 'detail' && depth > 0) history.go(-depth);
      else go(cur.view.id + '~line', mode === 'detail');
    }

    function paint(user: boolean): void {
      const v = cur.view;
      if (!v) {
        document.body.dataset.mode = 'index';
        if (line) line.sync(null, 'index');
        paintTab();
        return;
      }
      const id = cur.id;
      const i = id ? (v.order.get(id) ?? -1) : -1;
      const copy = cardCopy(id ? v.cards[i] : v.overview);
      v.panel.replaceChildren(copy);
      cardShown(copy);
      v.el.dataset.mode = mode;
      if (narrow.matches && panelOpen()) setPanel(false, false);
      document.body.dataset.mode = mode;
      if (line) line.sync(mode === 'line' ? v.id : null, v.id);
      if (user && narrow.matches && mode === 'detail') window.scrollTo(0, v.detail.getBoundingClientRect().top + window.scrollY);
      if (user && mode === 'detail') {
        const h = $('h2', v.panel);
        if (h) {
          h.tabIndex = -1;
          h.focus({ preventScroll: true });
        }
      }
      paintTab();
      markSelector();
      mark(v);
      if (id) reveal(v, id, user ? motion() : 'auto');
    }

    // markSelector makes the entry of the mode current in the selectors of
    // a page looprail render wrote: Expert for the Line and a step's
    // detail, Setup and State for theirs. A live page's selector is in its
    // title row, which live-header.js marks.
    function markSelector(): void {
      const to = mode === 'line' || mode === 'detail' ? 'expert' : mode;
      $$('.top > .pageswitch a[data-to]').forEach((a) => {
        if (a.dataset.to === to) a.setAttribute('aria-current', 'page');
        else a.removeAttribute('aria-current');
      });
    }

    // paintTab sets the tab's text: the step, Setup, State or Ask Operator,
    // then the view's name when the page has several, before tab's base.
    function paintTab(): void {
      const v = cur.view;
      const base = tab.base();
      if (!v) {
        document.title = tab.whole(tab.text(base));
        return;
      }
      const wf = tab.text(only ? base : v.name + ' - ' + base);
      document.title = tab.whole(
        cur.id
          ? must('.name', v.cards[v.order.get(cur.id) ?? -1]).textContent + ' - ' + wf
          : mode === 'setup'
            ? 'Setup - ' + wf
            : mode === 'state'
              ? 'State - ' + wf
              : mode === 'operator'
                ? 'Ask Operator - ' + wf
                : wf,
      );
    }
    tab.paint = paintTab;

    function motion(): ScrollBehavior {
      return calm.matches ? 'auto' : 'smooth';
    }

    function reads(el: HTMLElement, key: string): boolean {
      return (el.dataset.reads || '').split(' ').indexOf(key) >= 0;
    }

    // lit is what stays clear in the step list: the selected step, the steps
    // it is joined to and, for a looprail step, the steps inside it; or the
    // steps that read the highlighted input.
    function lit(v: View): Set<string> | null {
      const id = cur.id;
      const key = cur.input;
      const on = new Set<string>();
      if (key) {
        v.items.forEach((li, k) => {
          if (reads(li, key)) on.add(k);
        });
        return on;
      }
      if (!id) return null;
      on.add(id);
      v.edges.forEach((e) => {
        if (e.from === id) on.add(e.to);
        if (e.to === id) on.add(e.from);
      });
      $$('li[data-id]', v.items.get(id)).forEach((li) => {
        on.add(li.dataset.id ?? '');
      });
      return on;
    }

    function mark(v: View): void {
      const id = cur.id;
      const key = cur.input;
      const on = lit(v);
      v.items.forEach((item, k) => {
        // An entry that holds a clear entry stays clear, so the clear one reads.
        const dim = !!on && !on.has(k) && !$$('li[data-id]', item).some((d) => on.has(d.dataset.id ?? ''));
        const hl = !!key && !!on && on.has(k);
        const entry = v.entries.get(k);
        item.classList.toggle('dim', dim);
        item.classList.toggle('hl', hl);
        if (!entry) return;
        if (k === id) entry.setAttribute('aria-current', 'step');
        else entry.removeAttribute('aria-current');
      });
      $$('.chip', v.panel).forEach((b) => {
        b.setAttribute('aria-pressed', b.dataset.input === key ? 'true' : 'false');
      });
      showReaders(v);
    }

    // within scrolls box, and nothing around it, until el is in view.
    function within(box: HTMLElement, el: HTMLElement, pad: number, behavior: ScrollBehavior): void {
      const b = box.getBoundingClientRect();
      const r = el.getBoundingClientRect();
      let top = 0;
      let left = 0;
      if (r.top < b.top + pad || r.bottom > b.bottom - pad) {
        top = r.top - b.top - Math.max(pad, (b.height - Math.min(r.height, b.height)) / 2);
      }
      if (r.left < b.left + pad || r.right > b.right - pad) {
        left = r.left - b.left - Math.max(pad, (b.width - Math.min(r.width, b.width)) / 2);
      }
      if (top || left) box.scrollBy({ top, left, behavior });
    }

    // reveal opens the looprail steps in the step list that hold the step id,
    // and scrolls the list to its entry.
    function reveal(v: View, id: string, behavior: ScrollBehavior): void {
      const item = v.items.get(id);
      const entry = v.entries.get(id);
      if (!item || !entry) return;
      for (let p = item.parentNode; p && p !== v.tree; p = p.parentNode) {
        if (p instanceof HTMLDetailsElement) p.open = true;
      }
      within(v.outline, entry, 56, behavior);
    }

    function showReaders(v: View): void {
      $$('.readers', v.panel).forEach((r) => {
        r.remove();
      });
      const key = cur.input;
      const btn = key && $$('.chip', v.panel).filter((b) => b.dataset.input === key)[0];
      if (!key || !btn) return;
      const ids: string[] = [];
      v.items.forEach((li, k) => {
        if (reads(li, key)) ids.push(k);
      });
      ids.sort((a, b) => (v.order.get(a) ?? Number.NaN) - (v.order.get(b) ?? Number.NaN));
      const box = document.createElement('p');
      box.className = 'readers';
      box.setAttribute('role', 'status');
      box.append(ids.length ? 'Read by ' : 'No step reads it.');
      ids.forEach((k, i) => {
        if (i) box.append(', ');
        const a = document.createElement('a');
        a.href = '#' + k;
        a.textContent = must('.nm', v.entries.get(k)).textContent;
        box.append(a);
      });
      btn.closest('li')?.append(box);
    }

    // step does nothing at the overview going back, as the disabled Prev.
    function step(delta: number): void {
      const v = cur.view;
      if (!v) return;
      const i = cur.id ? (v.order.get(cur.id) ?? -1) : -1;
      const to = i < 0 ? (delta > 0 ? 0 : -1) : i + delta;
      if (to >= 0 && to < v.cards.length) go(v.cards[to].id, true);
    }

    function briefScreen(copy: HTMLElement): void {
      const sec = $('.sec.brief', copy);
      if (!sec || !sec.requestFullscreen) return;
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'btn briefscreen';
      b.textContent = 'Full screen';
      b.addEventListener('click', () => {
        if (document.fullscreenElement === sec) void document.exitFullscreen();
        else void sec.requestFullscreen();
      });
      sec.addEventListener('fullscreenchange', () => {
        b.textContent = document.fullscreenElement === sec ? 'Exit full screen' : 'Full screen';
      });
      must('h3', sec).after(b);
    }

    function cardCopy(src: HTMLElement): HTMLElement {
      const copy = src.cloneNode(true) as HTMLElement;
      copy.removeAttribute('id');
      const brief = $('.brieftext', copy);
      if (brief) {
        const md = looprail.markdown.brief(brief.textContent ?? '', copy.dataset.path);
        md.classList.add('brieftext');
        brief.replaceWith(md);
        briefScreen(copy);
      }
      return copy;
    }

    // cardShown tells the live page a copy of a card is showing, to paint it.
    function cardShown(el: HTMLElement): void {
      document.dispatchEvent(new CustomEvent('looprail-card-shown', { detail: { el } }));
    }

    function wire(v: View): void {
      must('.detail-back', v.el).addEventListener('click', back);
      // A step picked from the list on a phone closes the drawer it is in.
      v.tree.addEventListener('click', (e) => {
        if (narrow.matches && (e.target as Element).closest('a.entry')) setPanel(false, false);
      });
      v.panel.addEventListener('click', (e) => {
        const b = (e.target as Element).closest<HTMLElement>('.chip');
        if (!b) return;
        const input = b.dataset.input ?? null;
        cur.input = cur.input === input ? null : input;
        mark(v);
      });
      v.filter.addEventListener('input', () => {
        applyFilter(v);
      });
      v.filter.addEventListener('keydown', (e) => {
        if (e.key === 'Escape' && v.filter.value) {
          v.filter.value = '';
          applyFilter(v);
          e.stopPropagation();
        } else if (e.key === 'Enter') {
          const q = query(v);
          const first = $$('li', v.tree).filter((li) => !li.hidden && (v.text.get(li.dataset.id ?? '') ?? '').indexOf(q) >= 0)[0];
          if (first) go(first.dataset.id ?? '');
        }
      });
    }

    function query(v: View): string {
      return v.filter.value.trim().toLowerCase();
    }

    // On the live page a step's state, as its entry words it, matches too.
    function walk(v: View, ul: Element, q: string, all: boolean): boolean {
      let any = false;
      Array.from(ul.children as HTMLCollectionOf<HTMLElement>).forEach((li) => {
        const own = all || (v.text.get(li.dataset.id ?? '') ?? '').indexOf(q) >= 0 || (li.dataset.state || '').indexOf(q) >= 0;
        const sub = $(':scope > details > ul', li);
        const kids = sub ? walk(v, sub, q, own) : false;
        li.hidden = !(own || kids);
        if (sub && q && kids && sub.parentNode instanceof HTMLDetailsElement) sub.parentNode.open = true;
        any = any || own || kids;
      });
      return any;
    }

    function applyFilter(v: View): void {
      const q = query(v);
      v.nomatch.hidden = walk(v, v.tree, q, !q) || !q;
    }

    // keeps is where a key belongs to the element: typing, a summary that
    // toggles, a pre to read, or anything that scrolls sideways.
    function keeps(t: EventTarget | null): boolean {
      if (!(t instanceof Element) || t === document.body) return false;
      if (t.closest('input, textarea, select, summary, pre, [contenteditable]:not([contenteditable="false"])')) return true;
      const s = getComputedStyle(t);
      return /auto|scroll/.test(s.overflowX) && t.scrollWidth > t.clientWidth;
    }

    document.addEventListener('keydown', (e) => {
      // The Line view has keys of its own.
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || keeps(e.target) || mode === 'line') return;
      const v = cur.view;
      if ((mode === 'setup' || mode === 'state' || mode === 'operator') && e.key !== 'Escape') return;
      if (!e.shiftKey && (e.key === 'ArrowRight' || e.key === 'j')) step(1);
      else if (!e.shiftKey && (e.key === 'ArrowLeft' || e.key === 'k')) step(-1);
      else if (e.key === 'Escape' && narrow.matches && panelOpen()) setPanel(false, false);
      else if (e.key === 'Escape' && v) back();
      else if (e.key === '/' && v) {
        setPanel(true, false);
        v.filter.focus();
      } else return;
      e.preventDefault();
    });

    // A state the live page painted can change what the filter matches.
    document.addEventListener('looprail-update', () => {
      views.forEach(applyFilter);
    });
    window.addEventListener('hashchange', () => {
      route(true);
    });
    route(false);
  });
}
