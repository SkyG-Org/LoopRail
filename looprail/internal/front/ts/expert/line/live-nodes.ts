// live-nodes makes every node of the Line view addressable. A node key
// names a node the way a log record does: the record's step, as
// rollout[0]/zone[1]/probe, with [<item>] added when it has an item, as
// preflight[7]; a node's subtree is the keys that start with its key and
// then / or [. A run of a node is its key and the record's loop. The
// stops (live-runs), rows, nested stops and folds (live-rows) and
// mini-stops (live-track) carry the keys; this finds them, and opens a
// node the way a reader would.
//
//   key(step, item)       The node key of a record's step and item.
//   within(key, other)    Whether other is key or in its subtree.
//   of(el)                { el, key, keys, loop } of the node element el is
//                         or lies in; keys are all a stop stands for, and
//                         key is null when there are several.
//   all(key, loop)        Every element drawn for the run of the node, a
//                         mini-stop too; any run without loop.
//   find(key, loop)       The element drawn for it, else the nearest drawn:
//                         the fold that hides it, the row above it, its
//                         stop; null when none is.
//   open(key, loop, what, file, quiet)  Shows the run of the node: flips
//                         the run switch, opens the rows, folds and lines
//                         down to it and scrolls to it. Unless quiet, it
//                         then opens its modal (live-io) at what:
//                         'stream' (calls, thinking and messages),
//                         'failure' (the failed output), 'files' (the fold
//                         of file, else the last file), or 'detail', the
//                         default. A step with no switch shows an earlier
//                         run in the attempts of its detail, which it opens. It answers the
//                         element, or null, changing nothing, when the page
//                         cannot show that run. When margin notes drawn
//                         in the second after move it, it comes back into
//                         view.
//
// It dispatches looprail-nodes on document each time nodes were drawn
// again, by any repaint, so a script that hangs something on a node can
// hang it again. It is looprail.nodes, and the scripts still in JavaScript
// call it as window.looprailNodes, its alias.
namespace looprail.nodes {
  const MARKED = '[data-node], [data-nodes]';

  // A Node is the node an element is or lies in, as of gives it.
  export interface Node {
    el: HTMLElement;
    key: string | null;
    keys: string[];
    loop: number | null;
  }

  // What is the part of a node's modal open brings into view.
  export type What = 'stream' | 'failure' | 'files' | 'detail';

  // A Way is how the page shows a run: the toggles to open, the filters to
  // clear, and the fold of the attempt of its detail, if any.
  interface Way {
    toggles: string[];
    filters: string[];
    attempt?: string;
  }

  interface Route extends Way {
    it: HTMLElement;
    name: string;
    sel: number | null;
    stop: boolean;
  }

  function given<T>(x: T | null | undefined): x is T {
    return x !== undefined && x !== null;
  }
  function host(): Element | null {
    return document.querySelector('.railhost .line');
  }
  export function key(step: string, item?: number | string | null): string {
    return given(item) ? step + '[' + item + ']' : step;
  }
  export function within(k: string, other: string): boolean {
    return other === k || other.indexOf(k + '/') === 0 || other.indexOf(k + '[') === 0;
  }

  // above is the keys k lies in, the nearest first.
  function above(k: string): string[] {
    const out: string[] = [];
    for (let i = k.length - 1; i > 0; i--) if (k[i] === '/' || k[i] === '[') out.push(k.slice(0, i));
    return out;
  }

  function keysOf(e: HTMLElement): string[] {
    return given(e.dataset.node) ? [e.dataset.node] : (e.dataset.nodes || '').split(' ').filter(Boolean);
  }
  function loopOf(e: HTMLElement, attr: string): number | null {
    const l = e.dataset[attr];
    return given(l) && l !== '' ? +l : null;
  }
  function runs(e: HTMLElement, loop: number | null | undefined): boolean {
    return !given(loop) || !given(e.dataset.loop) || +e.dataset.loop === +loop;
  }
  function shown(e: Element): boolean {
    return !e.closest('[hidden]');
  }
  function mini(e: Element): boolean {
    return e.classList.contains('rl-ms');
  }
  function marked(sel: string): HTMLElement[] {
    const r = host();
    return r ? Array.from(r.querySelectorAll<HTMLElement>(sel)).filter(shown) : [];
  }

  export function all(k: string, loop?: number | null): HTMLElement[] {
    return marked(MARKED).filter((e) => keysOf(e).indexOf(k) >= 0 && runs(e, loop));
  }

  // main is the element that stands for the run of the node: a stop, a row
  // or a nested stop, else an open mini-stop.
  function main(k: string, loop: number | null | undefined): HTMLElement | null {
    const es = all(k, loop);
    return es.filter((e) => !mini(e))[0] || es.filter((e) => e.classList.contains('is-open'))[0] || null;
  }

  function hider(k: string, loop: number | null | undefined): HTMLElement | null {
    return marked('.rl-fold[data-hides]').filter((e) => (e.dataset.hides as string).split(' ').indexOf(k) >= 0 && runs(e, loop))[0] || null;
  }

  export function find(k: string, loop?: number | null): HTMLElement | null {
    let e = main(k, loop) || hider(k, loop);
    for (let up = above(k), i = 0; !e && i < up.length; i++) e = main(up[i], null) || hider(up[i], null);
    return e || null;
  }

  export function of(el: EventTarget | null | undefined): Node | null {
    const r = host();
    const n = el as globalThis.Node | null | undefined;
    // An element of the Line is an HTML element or an SVG one, which have
    // the dataset, matches and parentElement this reads alike.
    for (let e = (n && n.nodeType !== 1 ? n.parentElement : n) as HTMLElement | null | undefined; e && e !== r && e.dataset; e = e.parentElement) {
      if (e.matches(MARKED)) {
        const ks = keysOf(e);
        return { el: e, key: ks.length === 1 ? ks[0] : null, keys: ks, loop: loopOf(e, 'loop') };
      }
      if (given(e.dataset.inNode)) {
        const l = loopOf(e, 'inLoop');
        return { el: main(e.dataset.inNode, l) || e, key: e.dataset.inNode, keys: [e.dataset.inNode], loop: l };
      }
    }
    return null;
  }

  // ---- open

  function at(rec: looprail.items.Run): string {
    return rec.cur ? '' : '@' + rec.sel;
  }
  function same(rec: looprail.items.Run | null, loop: number | null | undefined): boolean {
    return !given(loop) || looprail.items.loop(rec) === +loop;
  }

  // reach is how the detail of the step run rec shows the run loop: as
  // itself, or as one of its attempts, by the fold live-detail keys it
  // by.
  function reach(rec: looprail.items.Run | null, loop: number | null | undefined): Way | null {
    if (!rec) return null;
    if (same(rec, loop)) return { toggles: [], filters: [] };
    const a = rec.cur ? rec.v.attempts || [] : [];
    let i = a.length - 1;
    while (i >= 0 && a[i].loop !== Number(loop)) i--;
    return i < 0 ? null : { toggles: [], filters: [], attempt: rec.v.name + '|attempt|' + (i === 0 ? 1 : i + 1 + (rec.v.dropped || 0)) };
  }

  // kept is whether the server keeps the run loop of the step view v.
  function kept(v: LooprailStepView | null, loop: number | null | undefined): boolean {
    if (!v) return false;
    if (!given(loop)) return true;
    return same(looprail.items.record(v, null), loop) || (v.attempts || []).some((a) => a.loop === +loop);
  }

  // rows is the way down from the rows of the for_each step s, run as name
  // in rec, to the node rest names below it, as [i]/…: the toggles to open
  // and the filters to clear, or null when the rows do not show that run.
  function rows(s: LooprailDesignStep, name: string, rec: looprail.items.Run | null, rest: string, loop: number | null | undefined): Way | null {
    const M = looprail.items;
    const m = /^\[(\d+)\](.*)$/.exec(rest);
    if (!m || !rec || (rec.cur && rec.status === 'pending')) return null;
    const rail = s.kind === 'looprail';
    const i = +m[1];
    const tail = m[2];
    const bk = name + at(rec);
    const idx = M.indices(rec, rail);
    if (idx.indexOf(i) < 0) return null;
    const items = idx.map((j) => M.item(rec, j, rail));
    const it = items[idx.indexOf(i)];
    const way: Way = { toggles: ['r|' + bk], filters: [] };
    const typed = !rail && M.filters.get(bk);
    if (typed && !M.matches(it, typed)) way.filters.push(bk);
    if (!typed || way.filters.length) {
      M.layout(items, rail).folds.forEach((g) => {
        if (g.items.indexOf(it) >= 0) way.toggles.push('g|' + bk + '|' + g.group);
      });
    }
    if (!tail) {
      if (!same(rec, loop)) return null;
      way.toggles.push(rail ? 'x|' + name + '[' + i + ']/' + at(rec) : 'i|' + name + '|' + i + at(rec));
      return way;
    }
    if (!rail || tail[0] !== '/') return null;
    way.toggles.push('x|' + name + '[' + i + ']/' + at(rec));
    return join(way, steps(line().kids(s.id), name + '[' + i + ']/', rec, tail.slice(1), loop));
  }

  // steps is the way down from the line of a run (prec) that shows kids,
  // named under prefix, to the node rest names.
  function steps(kids: LooprailDesignStep[], prefix: string, prec: looprail.items.Run, rest: string, loop: number | null | undefined): Way | null {
    const M = looprail.items;
    const L = looprail.live;
    const m = /^([^\/\[]+)(.*)$/.exec(rest);
    const c = m && kids.filter((k) => k.name === m[1])[0];
    if (!m || !c) return null;
    const name = prefix + c.name;
    const tail = m[2];
    if (!tail) return join({ toggles: ['n|' + name + at(prec)], filters: [] }, reach(M.pick(L.step(name), prec), loop));
    if (tail[0] === '[' && c.forEach) return rows(c, name, !prec.cur ? M.pick(L.step(name), prec) : M.record(L.step(name), null), tail, loop);
    if (tail[0] !== '/' || c.kind !== 'looprail' || c.forEach) return null;
    return join({ toggles: ['x|' + name + '/' + at(prec)], filters: [] }, steps(line().kids(c.id), name + '/', prec, tail.slice(1), loop));
  }

  function join(a: Way, b: Way | null): Way | null {
    return b ? { toggles: a.toggles.concat(b.toggles), filters: a.filters.concat(b.filters), attempt: b.attempt } : null;
  }

  // line is the Line, which open makes sure is there before it routes.
  function line(): LooprailLine {
    return looprail.line as LooprailLine;
  }

  // stopOf is the drawn stop nearest the node k, and the key of the step
  // it stands for.
  function stopOf(k: string): { it: HTMLElement; name: string } | null {
    const names = [k].concat(above(k)).filter((p) => p[p.length - 1] !== ']');
    for (let i = 0; i < names.length; i++) {
      const it = marked('.rl-item[data-path]').filter((e) => keysOf(e).indexOf(names[i]) >= 0)[0];
      if (it) return { it, name: names[i] };
    }
    return null;
  }

  // route is how the page shows the run loop of the node k: the run of
  // its stop to choose, the toggles and filters, or null.
  function route(k: string, loop: number | null | undefined): Route | null {
    const M = looprail.items;
    const L = looprail.live;
    const at0 = stopOf(k);
    if (!at0) return null;
    const it = at0.it;
    const v = L.step(at0.name);
    const s = line().step(it.dataset.id as string);
    const rest = k.slice(at0.name.length);
    if (!v || !s) return null;
    // Only a stop with one execution has a switch of its runs.
    const sels: (number | null)[] = [null as number | null].concat(it.dataset.node === at0.name ? (v.attempts || []).map((_a, i) => i) : []);
    let way: Way | null = null;
    let sel: number | null = null;
    for (let j = 0; !way && j < sels.length; j++) {
      const rec = M.record(v, sels[j]);
      sel = sels[j];
      way = !rest ? (same(rec, loop) ? { toggles: [], filters: [] } : null) : s.forEach ? rows(s, at0.name, rec, rest, loop) : null;
    }
    if (!way && !rest) {
      sel = null;
      way = reach(M.record(v, null), loop);
    }
    return way && { it, name: at0.name, sel, toggles: way.toggles, filters: way.filters, attempt: way.attempt, stop: !rest };
  }

  // door is the Go inside button of the looprail step whose stop is
  // nearest k, a node inside it.
  function door(k: string): HTMLElement | null {
    const at0 = stopOf(k);
    return at0 && at0.name !== k && !at0.it.hasAttribute('data-foreach') ? at0.it.querySelector<HTMLElement>(':scope > .rl-row .rl-act[data-act="in"]') : null;
  }

  // part is what to bring into view in the box of the node, for what.
  function part(box: Element, what: What | undefined, file: string | null | undefined): Element | null {
    if (what === 'failure') return box.querySelector('.lv-err');
    if (what === 'stream') return box.querySelector('.lv-output') || box.querySelector('.lv-feed');
    if (what === 'files') {
      const fs = Array.from(box.querySelectorAll<HTMLDetailsElement>('details.lv-file'));
      const f =
        fs.filter((d) => {
          const t = d.querySelector('summary');
          return given(file) && t && (t.textContent || '').indexOf(file) >= 0;
        })[0] || fs[fs.length - 1];
      if (f) {
        looprail.detail.fold(f);
        return f;
      }
      return box.querySelector('.lv-touched');
    }
    return null;
  }

  function cssq(t: string): string {
    return t.replace(/["\\]/g, '\\$&');
  }

  // shownIn opens, in the modal's body, the fold of the node's execution
  // and of its attempt, and answers what to bring into view there.
  function shownIn(body: HTMLElement, k: string, attempt: string | undefined, what: What | undefined, file: string | null | undefined): Element | null {
    let at: Element = body;
    [k + '|exec', attempt].forEach((fk) => {
      const d = fk ? body.querySelector<HTMLDetailsElement>('details[data-k="' + cssq(fk) + '"]') : null;
      if (d) {
        looprail.detail.fold(d);
        at = d;
      }
    });
    return part(at, what, file) || (at === body ? null : at);
  }

  // reopened brings what open showed into view once more when margin notes
  // (live-notes.js) put in above it moved it, and stopped its glide.
  let opened: { to: HTMLElement; until: number } | null = null;

  export function open(k: string, loop?: number | null, what?: What, file?: string | null, quiet?: boolean): HTMLElement | null {
    const M = looprail.items;
    const L = looprail.live;
    const ln = looprail.line;
    if (!M || !ln || !L || !host()) return null;
    const v = L.step(k.replace(/\[\d+\]$/, ''));
    if (!kept(v, loop)) return null;
    // A node inside a looprail step shows once the line went inside it,
    // and the line comes back out when the node is not there either.
    let r = route(k, loop);
    let ins = 0;
    for (let d = !r && door(k); d; d = !r && door(k)) {
      d.click();
      ins++;
      r = route(k, loop);
    }
    if (!r)
      while (ins-- > 0) {
        const h = host();
        const back = h && h.querySelector<HTMLElement>('.rl-back');
        if (back) back.click();
      }
    if (!r) return null;
    if (r.it.dataset.node === r.name && r.sel !== (M.sel.has(r.name) ? M.sel.get(r.name) : null)) {
      if (r.sel === null) M.sel.delete(r.name);
      else M.sel.set(r.name, r.sel);
    }
    r.filters.forEach((f) => {
      M.filters.delete(f);
    });
    r.toggles.forEach((t) => {
      if (!M.on(t, false)) M.flip(t, false);
    });
    document.dispatchEvent(new Event('looprail-rows'));
    const el = r.stop ? r.it : main(k, r.attempt ? null : loop);
    if (!el) return null;
    const reduced = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    opened = { to: el, until: Date.now() + 1000 };
    ln.reveal(el, reduced);
    if (quiet) return el;
    const b = el.matches('[data-io]') ? el : el.querySelector<HTMLElement>(el.classList.contains('rl-item') ? ':scope > .rl-row .rl-iob' : '.rl-iob');
    const body = b && looprail.io.open(b.dataset.io as string);
    const to = body && shownIn(body, k, r.attempt, what, file);
    if (to) to.scrollIntoView({ block: 'nearest' });
    return el;
  }

  function reopened(): void {
    if (!opened || Date.now() > opened.until || !opened.to.isConnected || !looprail.line) return;
    looprail.line.reveal(opened.to, true);
  }

  // ---- drawn again

  function touches(n: globalThis.Node): boolean {
    if (n.nodeType !== 1) return false;
    const e = n as Element;
    return e.matches(MARKED + ', [data-hides]') || !!e.querySelector(MARKED + ', [data-hides]');
  }

  document.addEventListener('looprail-notes', reopened);
  looprail.kit.ready(() => {
    const r = host();
    if (!r || !window.MutationObserver) return;
    new MutationObserver((list) => {
      const again = list.some((m) => {
        if (m.type === 'attributes') return true;
        return Array.from(m.addedNodes).some(touches) || Array.from(m.removedNodes).some(touches);
      });
      if (again) document.dispatchEvent(new Event('looprail-nodes'));
    }).observe(r, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-node', 'data-nodes', 'data-loop', 'data-hides'] });
  });

  // ?node=<loop path>, as the simple page's "See X on the Line" links here,
  // opens that node once the Line first draws it. Its key is the loop path
  // without the loop of each looprail step above it.
  let wanted = new URLSearchParams(location.search).get('node');
  function openWanted(): void {
    if (!wanted || !open(wanted.replace(/@\d+/g, ''), null)) return;
    wanted = null;
    document.removeEventListener('looprail-nodes', openWanted);
  }
  if (wanted) {
    document.addEventListener('looprail-nodes', openWanted);
    looprail.kit.ready(() => {
      setTimeout(openWanted);
    });
  }
}

// The scripts still in JavaScript and the tests call it as
// window.looprailNodes.
window.looprailNodes = looprail.nodes;
