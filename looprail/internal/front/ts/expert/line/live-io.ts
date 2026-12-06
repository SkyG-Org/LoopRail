// live-io is the one way the Line view of the live page shows a node's
// details: the In and out button on every stop, row and nested stop, and a
// mini-stop of a track, opens them in a modal, a sheet up from the bottom
// on a phone and centred on a desktop. Nothing opens under a node. The
// modal holds, top to bottom, what the node does in the run (its state,
// stream, outputs, files, items and attempts, as live-detail draws
// them, and for an item its stream), what it took (the inputs a step
// reads with the values the run was given; for an item the each value,
// and what it wrote or its run gave back), then what its step is, read
// from the step's card and the Setup of its looprail: what it reads and
// writes, its flow, the looprail it runs, its brief, its scripts, its
// agent and decision model with the files that define them, every one,
// and their llm rows, and the rest of its
// configuration. For a looprail that keeps a [state], a State part after
// what it took and gave, from live-state-io.js, which hangs on
// looprail.io as state. While it is open the run's parts follow the
// run, and it closes once its node is gone.
// The modal is a pink one of the shell looprail.modal, data-el
// detail, size bottom: the shell keeps the page behind inert and still,
// focus inside it and given back, and closes it on Esc and the scrim. Its
// foot holds Close, always in view, and its head a close button too. An
// Answer in it closes it before the looprail-answer it sends is heard.
// live-modal loads after this script, so looprail.modal is read
// at ready time or later, never as it loads.
// live-rows and live-track draw the buttons of the rows with
// looprail.io, and live-nodes opens the modal of a node with it:
//   open(key)    Shows the node key, and answers the modal's body, or null
//                when no node drawn has the key or another modal of the
//                shell is open.
//   close(back)  Closes it; back gives focus back to the node's button.
//   isOpen()     Whether it is open.
// The scripts still in JavaScript call it as window.looprailIO, its alias.
namespace looprail.io {
  const L = looprail.live;
  const E = looprail.escape.esc;

  // A Part is a part of a view that follows the run: make draws it again
  // when sig changed.
  export interface Part {
    sig: string;
    make(): HTMLElement;
  }

  // A View is what the modal shows of a node. html is what it took and
  // gave, live what it does in the run and state what it did with the
  // run's state, or null.
  export interface View {
    step: LooprailDesignStep;
    title: string;
    sub: string;
    html: string;
    live: Part | null;
    state: Part | null;
  }

  // Make gives the view of a node each time the modal draws it, or null
  // once the node is gone.
  export type Make = () => View | null;

  // StateViews are the State parts live-state-io.js hangs on state, by
  // the view they go in.
  export interface StateViews {
    stop?(s: LooprailDesignStep, path: string): Part | null;
    step?(s: LooprailDesignStep, name: string, rec: looprail.items.Run | null): Part | null;
    item?(s: LooprailDesignStep, rec: looprail.items.Run, it: looprail.items.Item, rail: boolean): Part | null;
  }

  // state is set by live-state-io.js on a page that keeps a [state].
  export let state: StateViews | null = null;

  // values lists names and values; a long or many-line value, or one that
  // is not text, shows whole in a block, as the detail's list does.
  export function values(obj: Record<string, unknown> | null | undefined): string {
    const o = obj || {};
    const keys = Object.keys(o).sort();
    if (!keys.length) return '';
    return (
      '<dl class="lv-vals">' +
      keys
        .map((k) => {
          const v = o[k];
          const text = typeof v === 'string' ? v : JSON.stringify(v, null, 2);
          const block = text.length > 80 || text.indexOf('\n') >= 0 || (typeof v === 'object' && v !== null);
          return '<dt>' + E(k) + '</dt><dd>' + (block ? '<pre class="lv-block">' + E(text) + '</pre>' : '<code>' + E(text) + '</code>') + '</dd>';
        })
        .join('') +
      '</dl>'
    );
  }

  function part(title: string, body: string, none: string): string {
    return '<div class="rl-io-part"><h4>' + E(title) + '</h4>' + (body || '<p class="lv-more">' + E(none) + '</p>') + '</div>';
  }

  function pretty(raw: string): string {
    try {
      return JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
      return String(raw);
    }
  }

  // prefixOf is the run a step's event name sits in, as run().inputs names
  // it: rollout[0]/ for rollout[0]/zones, empty for a step of the run.
  function prefixOf(name: string): string {
    const i = name.lastIndexOf('/');
    return i < 0 ? '' : name.slice(0, i + 1);
  }

  // given is the values of the inputs of its run that a step reads, all of
  // them when the looprail does not say what it reads, as the run's design.
  function given(s: LooprailDesignStep, name: string): Record<string, unknown> {
    const all: Record<string, unknown> = (L.run().inputs || {})[prefixOf(name)] || {};
    const out: Record<string, unknown> = {};
    if (!s.reads) return Object.assign(out, all);
    s.reads.forEach((r) => {
      const m = /^inputs\.([\w-]+)/.exec(r);
      if (m && Object.prototype.hasOwnProperty.call(all, m[1])) out[m[1]] = all[m[1]];
    });
    return out;
  }

  function txt(e: Element | null): string {
    return e ? (e.textContent || '').replace(/\s+/g, ' ').trim() : '';
  }

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string | null): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  // took is what a step read in its run: the values the run was given for
  // the inputs it reads.
  function took(s: LooprailDesignStep, name: string): string {
    const v = values(given(s, name));
    return v ? '<div class="rl-io">' + part('Given in this run', v, '') + '</div>' : '';
  }

  // stop is the view of the stop of the step s at the page path path: every
  // execution of it, with its attempts.
  function stop(s: LooprailDesignStep, path: string): View {
    const x = s.path ? L.executions(path) : [];
    const last = x[x.length - 1];
    return {
      step: s,
      title: s.name,
      sub: '',
      html: took(s, last ? (last.name as string) : path),
      state: s.path && state && state.stop ? state.stop(s, path) : null,
      live: !s.path
        ? null
        : {
            sig: JSON.stringify(x) + '|' + L.status(path) + '|' + L.requests().length,
            make: () => looprail.detail.section(path) || el('p', 'lv-more', 'It has not run in this run yet.'),
          },
    };
  }

  // step is the view of the step s, run as name, in the run rec of it that
  // a row or a track shows.
  export function step(s: LooprailDesignStep, name: string, rec: looprail.items.Run | null): View {
    const v: LooprailStepView | null = !rec ? null : rec.cur ? rec.v : Object.assign({}, rec.src, { name: rec.v.name, path: rec.v.path, kind: rec.v.kind });
    return {
      step: s,
      title: s.name,
      sub: name === s.name ? '' : name,
      html: took(s, name),
      state: state && state.step ? state.step(s, name, rec) : null,
      live: {
        sig: JSON.stringify(v) + '|' + (rec ? looprail.items.state(rec, name) : ''),
        // The server sends every step view with its path.
        make: () => (v && rec ? looprail.detail.body(v, rec.v.path as string) : el('p', 'lv-more', s.name + ' has not run in this run.')),
      },
    };
  }

  // item is the view of item it of the run rec of the for_each step s;
  // rail when the step runs a looprail. key names its stream.
  export function item(s: LooprailDesignStep, rec: looprail.items.Run, it: looprail.items.Item, rail: boolean, key: string): View {
    let h = part('Ran with each', it.raw !== undefined && it.raw !== null ? '<pre class="lv-block">' + E(pretty(it.raw)) + '</pre>' : '', 'The run did not report its value.');
    // The run event holds the inputs of each looprail step's latest loop.
    if (rail && rec.base) h += part('Its run got', '', 'The run shows the inputs of the latest loop only.');
    else if (rail) h += part('Its run got', values((L.run().inputs || {})[rec.v.name + '[' + it.index + ']/']), 'Its run has not started.');
    h += part(rail ? 'Gave back' : 'Wrote', values(it.outputs), looprail.items.settled(it.status) ? 'Nothing.' : 'Nothing yet.');
    const lines = it.lines || [];
    const lastLine = lines[lines.length - 1];
    return {
      step: s,
      title: s.name + ' · ' + it.label,
      sub: rec.v.name + '[' + it.index + ']',
      html: '<div class="rl-io">' + h + '</div>',
      state: state && state.item ? state.item(s, rec, it, rail) : null,
      live: rail
        ? null
        : {
            sig: it.status + '|' + (it.error || '') + '|' + (it.retries || 0) + '|' + lines.length + ':' + (lastLine ? lastLine.kind + lastLine.text.length : ''),
            make: () => {
              const x = el('div', 'lv');
              x.append(el('h3', 'lv-title', 'In this run · ' + L.says(it.status)));
              if (it.error) x.append(el('pre', 'lv-err', it.error));
              if (it.retries) x.append(el('p', 'lv-more', it.retries + (it.retries === 1 ? ' earlier try' : ' earlier tries') + ' of this item.'));
              if (lines.length) x.append(looprail.detail.feed(lines, key, L.over() || looprail.items.settled(it.status)));
              else x.append(el('p', 'lv-more', it.status === 'pending' ? 'It has not started.' : 'The page has no lines of it.'));
              return x;
            },
          },
    };
  }

  // ---- what the step is, from its card and the Setup of its looprail

  function section(title: string): HTMLElement {
    const s = el('section', 'lio-sec');
    s.append(el('h3', '', title));
    return s;
  }

  // copy is a copy of a part of the page for the modal: without its
  // buttons, and its links to other steps as plain names, as the modal is
  // the one place a step's details show.
  function copy(e: Element): HTMLElement {
    const c = e.cloneNode(true) as HTMLElement;
    c.querySelectorAll('button, .open, .lv').forEach((b) => {
      b.remove();
    });
    c.querySelectorAll('a[href^="#"]').forEach((a) => {
      a.replaceWith(...Array.from(a.childNodes));
    });
    c.removeAttribute('id');
    return c;
  }

  // A Row is a row of a card's list: its label, and the dd beside it.
  interface Row {
    label: string;
    dd: Element;
  }

  function list(rs: Row[]): HTMLElement {
    const dl = el('dl', 'lio-rows');
    rs.forEach((r) => {
      dl.append(el('dt', '', r.label), copy(r.dd));
    });
    return dl;
  }

  function named(card: Element, attr: string, name: string): HTMLElement | null {
    const view = card.closest('.view');
    const all = view ? Array.from(view.querySelectorAll<HTMLElement>('.setup .sitem[data-' + attr + ']')) : [];
    return all.filter((e) => e.dataset[attr] === name)[0] || null;
  }

  // MODEL are the rows of a card's Configuration that say who decides, and
  // SCRIPT those that are what the step runs or sends, whatever its kind.
  const MODEL: Record<string, number> = { agent: 1, 'decision-model': 1 };
  const SCRIPT: Record<string, number> = { run: 1, state: 1, accept: 1, ask: 1, command: 1, url: 1, body: 1, arguments: 1 };

  function brief(sec: Element, out: DocumentFragment, path: string): void {
    const s = section('Brief');
    const text = sec.querySelector('.brieftext');
    s.append(el('p', 'lio-path', txt(sec.querySelector('.path'))));
    if (text) {
      const md = looprail.markdown.brief(text.textContent, path);
      md.classList.add('lio-brief');
      if (looprail.markdown.hasPlaceholder(text.textContent, path)) s.append(el('p', 'lv-more', 'The run fills in each {{ reference }} when the step starts.'));
      s.append(md);
    } else s.append(el('p', 'lv-more', 'The brief file is empty.'));
    out.append(s);
  }

  function config(card: Element, sec: Element, out: DocumentFragment): void {
    const rs: Row[] = [];
    sec.querySelectorAll(':scope > dl > dt').forEach((dt) => {
      // A dt of the page's lists always has its dd after it.
      rs.push({ label: txt(dt), dd: dt.nextElementSibling as Element });
    });
    const scripts = rs.filter((r) => SCRIPT[r.label]);
    const rest = rs.filter((r) => !SCRIPT[r.label] && !MODEL[r.label]);
    if (scripts.length) {
      const sc = section(scripts.length > 1 ? 'Scripts' : 'Script');
      sc.append(list(scripts));
      out.append(sc);
    }
    rs.filter((r) => MODEL[r.label]).forEach((r) => {
      const agent = r.label === 'agent';
      const m = section(agent ? 'Agent' : 'Decision model');
      const name = txt(r.dd.querySelector('code'));
      m.append(list([r]));
      const def = (!agent || /a named agent/.test(r.dd.textContent || '')) && named(card, agent ? 'agent' : 'model', name);
      if (def)
        def.querySelectorAll(':scope > .inhead, :scope > .from, :scope > .ssrc, :scope > ol.llm, :scope > .sllm, :scope > dl').forEach((e) => {
          const c = copy(e);
          c.querySelectorAll('.schips > li[hidden]').forEach((li) => {
            li.removeAttribute('hidden');
          });
          m.append(c);
        });
      out.append(m);
    });
    if (rest.length) {
      const c = section('Configuration');
      c.append(list(rest));
      out.append(c);
    }
  }

  // defined is what the step s is, the same for every run of it: each
  // section of its card.
  function defined(s: LooprailDesignStep): DocumentFragment {
    const out = document.createDocumentFragment();
    const card = s && s.id ? document.getElementById(s.id) : null;
    if (!card) return out;
    card.querySelectorAll(':scope > .secs > *').forEach((sec) => {
      const h = txt(sec.querySelector(':scope > h3'));
      if (sec.classList.contains('brief')) brief(sec, out, s.path);
      else if (h === 'Configuration') config(card, sec, out);
      else {
        const c = copy(sec);
        c.classList.add('lio-sec');
        out.append(c);
      }
    });
    return out;
  }

  // ---- the modal

  const makers = new Map<string, Make>();
  let modal: LooprailModalPart | null = null;
  // The parts of the modal, which build makes before anything draws them.
  let title!: HTMLHeadingElement;
  let sub!: HTMLParagraphElement;
  let livePart!: HTMLDivElement;
  let runPart!: HTMLDivElement;
  let statePart!: HTMLDivElement;
  let defPart!: HTMLDivElement;
  let shown: string | null = null;

  // offer names the view of the node key, which make gives each time the
  // modal draws it; button is its In and out button.
  export function offer(key: string, make: Make): void {
    makers.set(key, make);
  }

  export function button(key: string, make: Make): string {
    offer(key, make);
    return (
      '<button type="button" class="btn rl-iob" data-io="' +
      E(key) +
      '" aria-haspopup="dialog" title="What it does in the run, its inputs and outputs, brief, scripts and models">In and out</button>'
    );
  }

  // build makes the modal on the shell, once. It reads looprail.modal at
  // ready time or later, never as this script loads: live-modal loads
  // after it.
  function build(): LooprailModalPart | null {
    if (modal || !looprail.modal) return modal;
    modal = looprail.modal.make({
      el: 'detail',
      size: 'bottom',
      tint: 'io',
      label: 'lio-title',
      close: '.lio-x',
      cls: { ov: 'lio-ov', scrim: 'lio-scrim', sheet: 'lio-sheet', head: 'lio-head', body: 'lio-body', foot: 'lio-foot' },
      fallback: opener,
      // It shows before it is drawn, so a stream opens at its newest line,
      // and a view that cannot be drawn never leaves a half-drawn modal up.
      onOpen: () => {
        const m = modal as LooprailModalPart;
        let ok = false;
        try {
          ok = draw(true);
        } finally {
          if (!ok) m.close(true);
        }
        if (ok) m.body.scrollTop = 0;
      },
      onClose: () => {
        shown = null;
      },
    });
    if (!modal) return null;
    const names = el('div', 'lio-names');
    const x = el('button', 'btn lio-x');
    const shut = el('button', 'btn lio-close', 'Close');
    title = el('h2', '');
    title.id = 'lio-title';
    sub = el('p', 'lio-sub');
    names.append(title, sub);
    x.type = 'button';
    x.title = 'Close';
    x.setAttribute('aria-label', 'Close');
    x.innerHTML = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 3l10 10M13 3L3 13"/></svg>';
    modal.head.append(names, x);
    livePart = el('div', 'lio-live');
    runPart = el('div', 'lio-run');
    statePart = el('div', 'lio-stpart');
    defPart = el('div', 'lio-def');
    modal.body.append(livePart, runPart, statePart, defPart);
    shut.type = 'button';
    modal.foot.append(shut);
    modal.ov.addEventListener('click', (e) => {
      const t = e.target as Element;
      if (t.closest('.lio-x, .lio-close')) close(true);
      // An Answer in the modal gives way to the question it calls up: it
      // closes before the looprail-answer it sends is heard.
      else if (t.closest('.lv-answer')) close(false);
    });
    return modal;
  }

  // draw fills the modal with the view of the node shown; whole when it
  // just opened, else only what the run changed.
  function draw(whole: boolean): boolean {
    const make = shown !== null ? makers.get(shown) : undefined;
    const v = make ? make() : null;
    if (!v) return false;
    if (whole) {
      const K = looprail.kit;
      const s = v.step;
      title.innerHTML = K.mini(s.kind, 28) + '<span class="lio-name">' + E(v.title) + '</span><span class="pill k-' + E(s.kind) + '">' + K.icon(s.kind) + E(s.kind) + '</span>';
      defPart.replaceChildren(defined(s));
      livePart.replaceChildren();
      delete livePart.dataset.sig;
      statePart.replaceChildren();
      delete statePart.dataset.sig;
    }
    sub.textContent = [v.sub, v.step.desc].filter(Boolean).join(' · ');
    if (!v.live) livePart.replaceChildren();
    else if (livePart.dataset.sig !== v.live.sig) {
      livePart.dataset.sig = v.live.sig;
      looprail.detail.put(livePart, v.live.make());
    }
    if (runPart.dataset.sig !== v.html) {
      runPart.dataset.sig = v.html;
      runPart.innerHTML = v.html;
    }
    if (!v.state) {
      statePart.replaceChildren();
      delete statePart.dataset.sig;
    } else if (statePart.dataset.sig !== v.state.sig) {
      statePart.dataset.sig = v.state.sig;
      swap(statePart, v.state.make());
    }
    return true;
  }

  // swap puts the part p in host, and keeps the focus on the button it
  // was on.
  function swap(host: HTMLElement, p: HTMLElement): void {
    const a = document.activeElement as HTMLElement | null;
    const on = a && host.contains(a) && a.dataset.key ? a.dataset.key : null;
    host.replaceChildren(p);
    if (on === null) return;
    const to = Array.from(host.querySelectorAll<HTMLElement>('button[data-key]')).filter((b) => b.dataset.key === on)[0];
    if (to) to.focus({ preventScroll: true });
  }

  function opener(): HTMLElement | null {
    return Array.from(document.querySelectorAll<HTMLElement>('.railhost .line [data-io]')).filter((b) => b.dataset.io === shown)[0] || null;
  }

  // open shows the modal of the node key, and answers its body, or null
  // when no node drawn has the key or another modal of the shell is open.
  // Open already, it shows the node key instead, or stays as it was.
  export function open(key: string): HTMLElement | null {
    const m = build();
    if (!m) return null;
    if (m.isOpen()) {
      const was = shown;
      let ok = false;
      shown = key;
      try {
        ok = draw(true);
      } finally {
        if (!ok) shown = was;
      }
      if (!ok) {
        draw(true);
        return null;
      }
      m.body.scrollTop = 0;
    } else {
      if (looprail.modal.open()) return null;
      shown = key;
      if (!m.open(null)) {
        shown = null;
        return null;
      }
    }
    (m.sheet.querySelector('.lio-x') as HTMLElement).focus({ preventScroll: true });
    return m.body;
  }

  // close shuts the modal: back gives focus back to the node's In and out
  // button, else focus goes nowhere.
  export function close(back: boolean): void {
    if (!modal || !isOpen()) return;
    const a = document.activeElement as HTMLElement | null;
    if (!back && a && modal.sheet.contains(a)) a.blur();
    modal.close(!back);
  }

  export function isOpen(): boolean {
    return !!modal && modal.isOpen();
  }

  // An In and out button opens the modal, and nothing else on the line
  // hears the click.
  document.addEventListener(
    'click',
    (e) => {
      const t = e.target as HTMLElement;
      const b = t.closest ? t.closest<HTMLElement>('.railhost .line [data-io]') : null;
      if (!b) return;
      e.stopPropagation();
      e.preventDefault();
      open(b.dataset.io as string);
    },
    true,
  );

  // The stops: an In and out button among the actions of every stop, the
  // looprail's inputs too.
  looprail.kit.ready(() => {
    build();
    const root = document.querySelector('.railhost .line');
    const line = looprail.line;
    if (!root || !line) return;
    const paint = (): void => {
      root.querySelectorAll<HTMLElement>('.rl-item[data-id]').forEach((it) => {
        const path = it.dataset.path || '';
        const id = it.dataset.id as string;
        // Every stop line.ts draws has its row and its text.
        const tx = it.querySelector(':scope > .rl-row .rl-tx') as HTMLElement;
        if (tx.querySelector('.rl-iob') || !line.step(id)) return;
        let acts = tx.querySelector(':scope > .rl-acts');
        if (!acts) {
          acts = document.createElement('div');
          acts.className = 'rl-acts';
          tx.append(acts);
        }
        acts.insertAdjacentHTML(
          'beforeend',
          button('io|' + (path || '#' + id), () => {
            const s = line.step(id);
            return s ? stop(s, path) : null;
          }),
        );
      });
      // The rows painted after this named their views anew.
      void Promise.resolve().then(() => {
        if (isOpen() && !draw(false)) close(false);
      });
    };
    L.onPaint(paint);
    document.addEventListener('looprail-line-drawn', paint);
    document.addEventListener('looprail-rows', paint);
  });
}

// The scripts still in JavaScript and the tests call it as
// window.looprailIO.
window.looprailIO = looprail.io;
