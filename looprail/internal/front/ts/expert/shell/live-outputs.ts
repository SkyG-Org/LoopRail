// live-outputs.js shows what the run produced on the live page, once the run
// is over: the looprail's own outputs, by name, as the run's done event
// carries them. A run that did not pass shows the outputs its passed steps set.
// While the run goes, and when the looprail declares none or none has a
// value, it shows nothing. Otherwise the run bar gets an Outputs (n)
// button, beside the words that say the run is over, which stays for as
// long as the page is open, also once looprail stopped serving it. The
// button opens the Outputs modal: a row per output, its name, a Copy
// button and its value whole, which scrolls, prose that is mostly text
// agent steps gave as Markdown, any other string as it is and anything else,
// or a secret's, as looprail.json draws it, masked until revealed, with
// its folds as a reader left them across a redraw; Copy all, which copies
// every output as one pretty JSON object keyed by name; and Close, where
// focus lands. Copy and Copy all copy a secret, whole or at any depth, as
// the mask until a reader reveals it in the tree.
// Focus goes back to the button once it closes. When the page sees the run
// end with outputs, the modal goes into the shell's queue, and opens by
// itself at most once per page: at once when no modal or dialog is open,
// else once the page is free and its turn comes. A page opened on a run
// that was already over shows the button only. The modal is a small,
// green one of the shell looprail.modal, made at ready time with the
// data-el run-outputs: the shell gives the overlay, the dialog, the focus
// trap, Esc and the scrim's click, and this script draws inside its head,
// body and foot.
namespace looprail.liveOutputs {
  const live = looprail.live;
  const KEY = 'run-outputs';

  // Parts are the button in the run bar and the modal it opens, made at
  // ready time.
  interface Parts {
    open: HTMLButtonElement;
    modal: LooprailModalPart;
  }

  // A step view and its earlier attempts each hold an output, outputs and
  // items; an item holds the first two.
  type Gave = LooprailStepView | LooprailAttemptView | LooprailItemView;

  let ui: Parts | null = null;
  let outputs: Record<string, unknown> = {};
  let names: string[] = [];
  let shown = '';
  let queued = false;

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, words?: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  function button(words: string, cls: string): HTMLButtonElement {
    const b = el('button', cls, words);
    b.type = 'button';
    return b;
  }

  // text is a value whole: a string as it is, anything else as JSON.
  function text(v: unknown): string {
    if (typeof v === 'string') return v;
    try {
      return JSON.stringify(v, null, 2);
    } catch {
      return String(v);
    }
  }

  // id names the tree of the output name, so its Copy and Copy all see
  // what a reader revealed of it.
  function id(name: string): string {
    return 'out:' + name;
  }

  // copyOf is the output name as Copy copies it: masked as its tree shows
  // it, a secret's whole and each secret at any depth, until a reader
  // reveals it there.
  function copyOf(name: string): unknown {
    return looprail.json.copiedAs(id(name), outputs[name], name);
  }

  // all is every output as one pretty JSON object keyed by name, each
  // masked as copyOf says.
  function all(): string {
    const o: Record<string, unknown> = {};
    names.forEach((n) => {
      o[n] = copyOf(n);
    });
    try {
      return JSON.stringify(o, null, 2);
    } catch {
      return String(o);
    }
  }

  // copier makes b copy what() on a click, and say whether it did.
  function copier(b: HTMLButtonElement, what: () => string): HTMLButtonElement {
    const words = b.textContent;
    b.addEventListener('click', () => {
      void looprail.kit.copy(what()).then((ok) => {
        b.textContent = ok ? 'Copied' : 'Select and copy';
        setTimeout(() => {
          b.textContent = words;
        }, 1500);
      });
    });
    return b;
  }

  // agentTexts are the prose texts the agent steps of the run gave, each
  // once and the longest first: the output and the outputs of a step, of
  // each of its earlier attempts and of each of their items.
  function agentTexts(): string[] {
    const seen = new Set<string>();
    const out: string[] = [];
    const prose = looprail.markdown.prose;
    function add(s: unknown): void {
      if (typeof s !== 'string' || !prose(s)) return;
      const t = s.trim();
      if (!seen.has(t)) {
        seen.add(t);
        out.push(t);
      }
    }
    function gave(src: Gave | undefined): void {
      if (!src) return;
      add(src.output);
      const o = src.outputs || {};
      Object.keys(o).forEach((k) => {
        add(o[k]);
      });
    }
    live.all().forEach((v) => {
      if (!/^agent/.test(v.kind || '')) return;
      const runs: (LooprailStepView | LooprailAttemptView)[] = [v, ...(v.attempts || [])];
      runs.forEach((a) => {
        gave(a);
        (a.items || []).forEach((it) => {
          gave(it);
        });
      });
    });
    return out.sort((a, b) => b.length - a.length);
  }

  // agentSaid says whether value is prose that agent steps of the run gave:
  // at least half of it is their texts, so an output a template makes of
  // one or more of them, with a few words around, renders too. An output
  // carries no step, so a log or a shell step's words, which Markdown
  // would mangle, show as they are, also when they quote an agent's line.
  // texts are agentTexts(), made once for every output of a draw.
  function agentSaid(value: unknown, texts: string[]): boolean {
    if (typeof value !== 'string' || !looprail.markdown.prose(value)) return false;
    let rest = value.trim();
    const whole = rest.length;
    let said = 0;
    texts.forEach((t) => {
      const at = rest.indexOf(t);
      if (at < 0) return;
      said += t.length;
      rest = rest.slice(0, at) + rest.slice(at + t.length);
    });
    return said * 2 >= whole;
  }

  // value is the element that shows the output name whole: a secret's,
  // masked until revealed, and anything else but text as looprail.json
  // draws it, an agent's prose as Markdown and other text as it is. The
  // row's Copy copies it as copyOf says.
  function value(name: string, texts: string[]): HTMLElement {
    const v = outputs[name];
    const secret = looprail.values.secret(name);
    if (!secret && typeof v === 'string') {
      return agentSaid(v, texts) ? looprail.markdown.container(v, { cls: 'rout-value' }) : el('pre', 'rout-value', v);
    }
    const box = el('div', 'rout-json');
    box.append(looprail.json.view(v, { id: id(name), name, copy: false }));
    return box;
  }

  function row(name: string, texts: string[]): HTMLElement {
    const r = el('div', 'rout');
    r.dataset.output = name;
    const copy = copier(button('Copy', 'btn rout-copy'), () => text(copyOf(name)));
    copy.title = 'Copy the value of ' + name;
    copy.setAttribute('aria-label', copy.title);
    const shown = value(name, texts);
    shown.tabIndex = 0;
    shown.setAttribute('aria-label', 'The value of ' + name);
    r.append(el('code', 'rout-name', name), copy, shown);
    return r;
  }

  function draw(modal: LooprailModalPart): void {
    const n = names.length;
    const end = live.end();
    const how = end === 'failed' ? 'failed' : end === 'cancelled' || end === 'interrupted' ? 'was ' + end : '';
    const sub = (n === 1 ? '1 output' : n + ' outputs') + (how ? ', set by the steps that passed before the run ' + how : ' of the run');
    const title = el('h2', 'rout-title', 'Outputs');
    title.id = 'rout-title';
    modal.head.replaceChildren(title, el('p', 'rout-sub', sub));
    const texts = names.length ? agentTexts() : [];
    modal.body.replaceChildren(...names.map((name) => row(name, texts)));
  }

  function paint(): void {
    if (!ui) return;
    const { open, modal } = ui;
    const run = live.run();
    const over = live.over();
    const o = over && run.outputs && typeof run.outputs === 'object' ? run.outputs : {};
    const ns = Object.keys(o).sort();
    const key = JSON.stringify([run.exit, live.end(), ns.map((n) => [n, o[n]])]);
    if (key !== shown) {
      shown = key;
      outputs = o;
      names = ns;
      open.hidden = !names.length;
      open.textContent = 'Outputs (' + names.length + ')';
      draw(modal);
      if (!names.length) {
        looprail.modal.queue.remove(KEY);
        modal.close(true);
      }
    }
    // The page saw the run end with outputs: the modal opens by itself, once.
    // The store latches that it saw the run go as each message arrives, so a
    // run that starts and ends within one frame, or in a background tab
    // that paints no frame while it goes, still queues the modal.
    if (names.length && live.watched() && !queued) {
      queued = true;
      looprail.modal.queue.add(KEY, () => {
        if (names.length) modal.open(null);
      });
    }
  }

  // This script may load before live-modal.js, so it makes its modal at
  // ready time, never as it loads.
  looprail.kit.ready(() => {
    const bar = document.getElementById('runbar');
    const words = bar && bar.querySelector('.runtext');
    if (!live || !words || !looprail.modal) return;
    const open = button('Outputs (0)', 'btn runouts-open');
    const modal = looprail.modal.make({
      el: 'run-outputs',
      tint: 'out',
      label: 'rout-title',
      close: '.rout-close',
      cls: { head: 'rout-head', body: 'rout-body', foot: 'rout-foot' },
      fallback: () => open,
    });
    if (!modal) return;
    // rout-close and rout-all have no CSS rule of their own: btn and btn
    // primary style them. They are hooks, rout-close for the shell's close
    // selector above, and both for the tests, testdata/live-outputs.js and
    // live-end.js.
    const close = button('Close', 'btn primary rout-close');
    close.addEventListener('click', () => {
      modal.close();
    });
    const copyAll = copier(button('Copy all', 'btn rout-all'), all);
    copyAll.title = 'Copy every output as one JSON object keyed by name';
    modal.foot.append(copyAll, close);
    open.title = 'Show what the run produced';
    open.setAttribute('aria-haspopup', 'dialog');
    open.hidden = true;
    open.addEventListener('click', () => {
      modal.open(open);
    });
    words.after(open);
    ui = { open, modal };
    live.onPaint(paint);
  });
}
