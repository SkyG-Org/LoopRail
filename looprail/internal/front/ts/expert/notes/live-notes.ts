// live-notes hangs a margin note on each node drawn on the Line view of
// the live page: a stop, an item row, a looprail item row, a nested stop
// and a fold. A note is the
// node's newest rows from looprail.records: a call and its result on one
// line, a thought or a message as its growing last line, a failure's output
// as its first line. A parent rolls up the newest row from inside it, with
// its short path, and a fold the newest row of what it hides. A settled
// node shows the one summary line looprail.records gives for its latest run.
// A drawn node with no rows on the page asks for its newest once it comes
// into view, so only drawn nodes cost anything.
//
// A stop has a note of up to 3 lines, and a stop in a lane of a split, a
// line of its own, up to 2, so it never reaches the note of the lane
// below. The notes sit in the margin right of the Line column, which narrows to
// 600-720 px for them, while the Line pane is 900 px wide or more, by its
// measured width, and under their nodes otherwise. A toggle in the Line's
// head turns them off and on, kept in localStorage; while they are on, the
// item rows hide their own last line. A note line opens its node with
// looprail.nodes.open. Whether the notes are on or not, a node's shape
// pulses once per new record in it.
//
// A note (.ln-note) carries its node key and loop (data-note-key,
// data-note-loop), and each line (.ln-l) its row's first record id
// (data-record), its node key and loop (data-row-key, data-row-loop). Each
// note, an empty one (.is-empty) for a node with no rows, holds a ⟩
// (.ln-sc) with the key of the node's subtree (data-scope), which
// live-link.js gives its meaning. It dispatches looprail-notes on
// document, with { mode }, each time it drew the notes again, and
// looprail-note, with { key, loop, record, note, line }, after a click on
// a note line opened its node.
namespace looprail.liveNotes {
  // A Drawn is a node drawn on the Line, with the element its note goes in
  // (host) and the one it goes before (at), if any.
  interface Drawn extends looprail.notesModel.Node {
    el: HTMLElement;
    host: HTMLElement;
    at: Element | null;
  }

  looprail.kit.ready(() => {
    const L = looprail.live;
    const R = looprail.records;
    const N = looprail.nodes;
    const M = looprail.items;
    const X = looprail.notesModel;
    const hasLine = looprail.line;
    const hasRoot = document.querySelector<HTMLElement>('.railhost .line');
    if (!hasLine || !hasRoot) return;
    const line: LooprailLine = hasLine;
    const root: HTMLElement = hasRoot;
    const hasScroller = root.querySelector<HTMLElement>('.rl-scroll');
    const hasBody = root.querySelector('.rl-body');
    if (!hasScroller || !hasBody) return;
    const scroller: HTMLElement = hasScroller;
    const body: Element = hasBody;
    const head = root.querySelector('.rl-hin');
    // A node that runs, asks or failed asks for its newest rows when it has
    // none.
    const BUSY: Record<string, boolean> = { running: true, asking: true, failed: true };
    let on = X.readToggle(storageOf());
    let mode = '';
    let width = '';
    let chars = 40;
    let queued = false;
    let keep: { top: number; until: number } | null = null;
    let focused: { note: string; record: string } | null = null;
    const observed = new Set<Element>();
    const reduced: { matches: boolean } = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : { matches: false };

    // A page that refuses its storage keeps the choice until it reloads.
    function storageOf(): looprail.notesModel.Storage {
      try {
        return localStorage;
      } catch {
        return {
          getItem: () => null,
          setItem: () => {
            // refused
          },
        };
      }
    }
    function store(): void {
      X.writeToggle(storageOf(), on);
    }
    function shown(e: Element): boolean {
      return !e.closest('[hidden]');
    }
    function keysOf(e: HTMLElement): string[] {
      return e.dataset.node !== undefined
        ? [e.dataset.node]
        : (e.dataset.nodes || e.dataset.hides || '').split(' ').filter(Boolean);
    }
    function stateOf(e: Element): string {
      const m = /(?:^|\s)st-([a-z]+)/.exec(e.className);
      return m ? m[1] : '';
    }

    // ---- what a note says

    // loopOf is the run of the node a note stands for: the one its element
    // shows, else the latest of its step view.
    function loopOf(el: HTMLElement, k: string): number {
      if (el.dataset.loop) return +el.dataset.loop;
      const v = k && L.step(k.replace(/\[\d+\]$/, ''));
      return v ? M.loop(M.record(v, null)) || v.loops || 1 : 1;
    }

    // T is how a note reads, from the data layer.
    const T = X.forData({
      rows: (k) => R.rows(k),
      latest: (k) => R.latest(k),
      crumbs: (k, base) => R.crumbs(k, base),
      parent: (k) => R.parent(k),
      summary: (k, loop) => R.summary(k, loop),
      within: (k, o) => N.within(k, o),
      short: looprail.kit.short,
      esc: looprail.escape.esc,
      elapsed: (a, b) => L.elapsed(a, b),
    });

    // ---- the nodes and their notes

    function node(el: HTMLElement, host: HTMLElement | null, max: number, at: Element | null, fold?: boolean): Drawn | null {
      const ks = keysOf(el);
      if (!ks.length || !host) return null;
      const k = ks.length === 1 && !fold ? ks[0] : null;
      return { el, host, keys: ks, key: k, loop: loopOf(el, k || ks[0]), max, at, fold: !!fold, state: stateOf(el) };
    }

    // nodes is every node drawn, with where its note goes.
    function nodes(): Drawn[] {
      const out: Drawn[] = [];
      function each(sel: string, fn: (e: HTMLElement) => Drawn | null): void {
        root.querySelectorAll<HTMLElement>(sel).forEach((e) => {
          if (!shown(e)) return;
          const n = fn(e);
          if (n) out.push(n);
        });
      }
      each('.rl-item[data-node], .rl-item[data-nodes]', (e) => {
        const tx = e.querySelector<HTMLElement>(':scope > .rl-row > .rl-tx');
        return node(e, tx, e.parentElement && e.parentElement.classList.contains('rl-lane') ? 2 : 3, tx && tx.querySelector(':scope > .rl-acts'));
      });
      each('.rl-r[data-node]', (e) => node(e, e, e.classList.contains('is-rail') ? 2 : 1, null));
      each('.rl-ns[data-node]', (e) => node(e, e, 1, null));
      each('.rl-fold[data-hides]', (e) => node(e, e, 1, null, true));
      return out;
    }

    // hang puts each node's note in place, changing only those that changed,
    // and keeps the reader's place and focus.
    function hang(): void {
      queued = false;
      const drawn = new Set<Element>();
      let changed = false;
      const list = on ? nodes() : [];
      const anchor = mode === 'under' ? anchorOf() : null;
      list.forEach((n) => {
        const c = T.content(n);
        watch(n);
        c.forEach((x) => {
          if ('sum' in x) {
            x.key = n.key;
            x.loop = n.loop;
          }
        });
        const html = T.scopeHTML(n.keys) + c.map((x, i) => T.lineHTML(x, c.length - 1 - i, chars)).join('');
        const sig = mode + '|' + html;
        let note = n.host.querySelector<HTMLElement>(':scope > .ln-note');
        if (!note) {
          note = document.createElement('div');
          note.className = 'ln-note';
          note.dataset.el = 'margin-notes';
          n.host.insertBefore(note, n.at && n.at.parentNode === n.host ? n.at : null);
          changed = true;
        }
        note.classList.toggle('is-empty', !c.length);
        note.dataset.noteKey = n.key || n.keys.join(' ');
        note.dataset.noteLoop = String(n.loop);
        if (note.dataset.sig !== sig) {
          looprail.markup.put(note, html);
          note.dataset.sig = sig;
          changed = true;
        }
        drawn.add(note);
      });
      root.querySelectorAll('.ln-note').forEach((e) => {
        if (!drawn.has(e)) {
          e.remove();
          changed = true;
        }
      });
      forget();
      if (!changed) return;
      place();
      if (mode === 'under') {
        line.draw();
        if (anchor) settle(anchor);
      }
      refocus();
      document.dispatchEvent(new CustomEvent('looprail-notes', { detail: { mode } }));
    }

    function queue(): void {
      if (queued) return;
      queued = true;
      requestAnimationFrame(hang);
    }

    // anchorOf is the first node at the top of the Line and where it is, so
    // notes put in above it leave it in its place.
    function anchorOf(): { el: Element; y: number } | null {
      const top = scroller.getBoundingClientRect().top;
      const e = Array.from(root.querySelectorAll('.rl-item[data-node] > .rl-row, .rl-r[data-node], .rl-ns[data-node]')).filter((x) => {
        const r = x.getBoundingClientRect();
        return r.height && r.bottom > top;
      })[0];
      return e ? { el: e, y: e.getBoundingClientRect().top } : null;
    }
    function settle(a: { el: Element; y: number }): void {
      if (!a.el.isConnected || !scroller.scrollTop) return;
      const dy = a.el.getBoundingClientRect().top - a.y;
      if (Math.abs(dy) >= 1) scroller.scrollTop += dy;
    }

    // focus: a note line the reader focused gets the focus back once a
    // repaint drew it again.
    function noteOf(b: Element): HTMLElement | null {
      return b.closest<HTMLElement>('.ln-note');
    }
    function refocus(): void {
      const f = focused;
      if (!f || (document.activeElement && document.activeElement !== document.body)) return;
      const to = Array.from(root.querySelectorAll<HTMLElement>('.ln-l')).filter((b) => {
        const note = noteOf(b);
        return !!note && note.dataset.noteKey === f.note && (b.dataset.record || '') === f.record;
      })[0];
      if (to) to.focus({ preventScroll: true });
    }
    root.addEventListener('focusin', (e) => {
      const t = e.target as Element | null;
      const b = t && t.closest ? t.closest<HTMLElement>('.ln-l') : null;
      const note = b && noteOf(b);
      focused = b && note ? { note: note.dataset.noteKey || '', record: b.dataset.record || '' } : null;
    });

    // ---- asking for what a node in view lacks

    const seeing = window.IntersectionObserver
      ? new IntersectionObserver(
          (es) => {
            es.forEach((x) => {
              if (!x.isIntersecting) return;
              const e = x.target as HTMLElement;
              const ks = keysOf(e);
              if (seeing) seeing.unobserve(e);
              observed.delete(e);
              if (!BUSY[stateOf(e)]) return;
              ks.forEach((k) => {
                if (!R.rows(k).length && !R.latest(k)) void R.ask(k);
              });
            });
          },
          { root: scroller },
        )
      : null;

    function watch(n: Drawn): void {
      if (!seeing || n.fold || observed.has(n.el) || !BUSY[stateOf(n.el)]) return;
      if (n.keys.every((k) => R.rows(k).length || R.latest(k))) return;
      observed.add(n.el);
      seeing.observe(n.el);
    }
    function forget(): void {
      const s = seeing;
      if (!s) return;
      observed.forEach((e) => {
        if (!e.isConnected) {
          s.unobserve(e);
          observed.delete(e);
        }
      });
    }

    // ---- where the notes go

    function layout(): void {
      const lay = X.layoutFor(root.clientWidth, window.innerWidth, on);
      const next = lay.mode;
      chars = lay.chars;
      root.classList.toggle('ln-on', on);
      root.classList.toggle('ln-margin', next === 'margin');
      root.classList.toggle('ln-under', next === 'under');
      const size = next + ' ' + lay.cw + ' ' + lay.nw + ' ' + lay.cl;
      if (size !== width) {
        // A new column width draws the Line's rows anew, which scrolls it to
        // the top: the reader's place comes back once it is drawn.
        if (scroller.scrollTop) keep = { top: scroller.scrollTop, until: Date.now() + 1000 };
        root.style.setProperty('--ln-cw', lay.cw + 'px');
        root.style.setProperty('--ln-nw', lay.nw + 'px');
        root.style.setProperty('--ln-cl', lay.cl + 'px');
        width = size;
      }
      if (next !== mode) {
        mode = next;
        root.querySelectorAll<HTMLElement>('.ln-note').forEach((e) => {
          delete e.dataset.sig;
        });
      }
      hang();
      place();
    }

    // place sets each note in the margin right of the column.
    function place(): void {
      const ns = Array.from(root.querySelectorAll<HTMLElement>('.ln-note'));
      if (mode !== 'margin') {
        ns.forEach((n) => {
          n.style.left = '';
        });
        return;
      }
      const right = body.getBoundingClientRect().right;
      ns.map((n) => {
        const p = n.offsetParent;
        return p ? p.getBoundingClientRect().left : null;
      }).forEach((x, i) => {
        if (x !== null) ns[i].style.left = Math.round(right - x + X.GAP) + 'px';
      });
    }

    // ---- the toggle

    const toggle = document.createElement('button');
    toggle.type = 'button';
    toggle.className = 'btn ln-toggle';
    toggle.title = "Each node's newest records beside it";
    function paintToggle(): void {
      toggle.setAttribute('aria-pressed', String(on));
      toggle.textContent = on ? 'Notes on' : 'Notes off';
    }
    paintToggle();
    if (head) {
      head.prepend(toggle);
      root.classList.add('ln-has');
    }
    toggle.addEventListener('click', () => {
      on = !on;
      store();
      paintToggle();
      layout();
      line.draw();
    });

    // ---- a click on a note line opens its node

    document.addEventListener(
      'click',
      (e) => {
        const t = e.target as Element | null;
        const b = t && t.closest ? t.closest<HTMLElement>('.railhost .line .ln-l') : null;
        if (!b) return;
        e.stopPropagation();
        e.preventDefault();
        const note = noteOf(b);
        const k = b.dataset.rowKey || '';
        const loop = Number(b.dataset.rowLoop) || null;
        const what = (b.dataset.what || 'detail') as looprail.nodes.What;
        if (!N.open(k, loop, what, b.dataset.file) && note && note.dataset.noteKey && note.dataset.noteKey !== k) {
          N.open(note.dataset.noteKey, Number(note.dataset.noteLoop) || null, 'detail');
        }
        document.dispatchEvent(new CustomEvent('looprail-note', { detail: { key: k, loop, record: b.dataset.record || '', note, line: b } }));
      },
      true,
    );

    // ---- the pulse

    const pings = new Set<string>();
    let pinging = false;
    function ping(): void {
      pinging = false;
      const ks = Array.from(pings);
      pings.clear();
      if (!ks.length) return;
      const hit = new Set<HTMLElement>();
      root.querySelectorAll<HTMLElement>('[data-node], [data-nodes], .rl-fold[data-hides]').forEach((e) => {
        if (!shown(e)) return;
        const mine = keysOf(e);
        if (ks.some((k) => mine.some((m) => m === k || R.inside(k, m)))) hit.add(e);
      });
      hit.forEach((e) => {
        e.dataset.ping = String((Number(e.dataset.ping) || 0) + 1);
        if (reduced.matches) return;
        e.classList.remove('ln-ping');
        void e.offsetWidth;
        e.classList.add('ln-ping');
      });
    }
    root.addEventListener('animationend', (e) => {
      if (!/^ln-ping/.test(e.animationName)) return;
      const t = e.target as Element | null;
      const n = t && t.closest('.ln-ping');
      if (n) n.classList.remove('ln-ping');
    });
    L.onRecord((r) => {
      if (r.source === 'looprail' && r.kind === 'step') return;
      pings.add(R.key(r));
      if (!pinging) {
        pinging = true;
        requestAnimationFrame(ping);
      }
    });

    // ---- when to draw them again

    R.onChange(queue);
    document.addEventListener('looprail-nodes', () => {
      hang();
    });
    document.addEventListener('looprail-update', queue);
    document.addEventListener('looprail-line-drawn', () => {
      queue();
      if (keep && Date.now() < keep.until) {
        const k = keep;
        keep = null;
        setTimeout(() => {
          scroller.scrollTop = k.top;
        }, 0);
      }
    });
    document.addEventListener('looprail-panel', layout);
    window.addEventListener('resize', layout);
    if (window.ResizeObserver) {
      new ResizeObserver(() => {
        requestAnimationFrame(layout);
      }).observe(root);
    }
    layout();
  });
}
