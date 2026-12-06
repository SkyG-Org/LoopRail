// json draws a JSON value as every page shows one. A scalar, and an
// object or a list whose compact JSON fits WIDE characters, shows inline,
// coloured by type. A longer one is a tree of native <details> folds: each
// says how many keys or items it holds, a list or an object shows its
// first MORE entries and Show N more, and the tree has Copy, which copies
// the whole value as indented JSON. A value under a key that names a
// secret, by looprail.values.secret and at any depth, shows the mask
// until a person reveals it, and keeps a tree from showing inline; Copy
// copies it as the mask until then too.
// Objects show their keys sorted, as the server writes them. A string at
// the root is text, shown as it is.
//
// html, parse and hide hold no DOM; view draws a tree as an element, keep
// wires the folds, Copy and Show more of the trees under a root, restore
// draws again the trees of markup the server drew, and held keeps the
// focus on a node as a caller draws its tree again. Each tree
// is named by an id its caller gives: what a reader opened, revealed or
// showed more of is kept by that id and the node's path, so it holds when
// a caller redraws the value from scratch. render/json.go draws the same
// markup on the server, for the Simple page and a page looprail render
// wrote, and json.cases.json holds the two to the same cases.
namespace looprail.json {
  // Opts are how a caller draws a value.
  export interface Opts {
    // id names the tree, so what a reader did to it holds across redraws.
    id?: string;
    // name is the name the value goes by: a secret's masks the value whole.
    name?: string;
    // open is how many levels of folds start open, OPEN by default.
    open?: number;
    // more is how many entries a fold shows before Show N more, MORE by
    // default.
    more?: number;
    // copy false leaves out the tree's Copy, when its caller has one.
    copy?: boolean;
  }

  // WIDE is how long, in characters, a value's compact JSON may be to
  // show inline, OPEN how many levels of folds start open, and MORE how
  // many entries a fold shows at first, and how many more each Show more
  // adds.
  export const WIDE = 80;
  export const OPEN = 2;
  export const MORE = 50;

  // opened holds the folds and secrets a reader opened or closed, and
  // shown how many entries they showed of a fold, by tree id and the
  // node's data-jk.
  const opened = new Map<string, boolean>();
  const shown = new Map<string, number>();

  interface Ctx {
    id: string;
    open: number;
    more: number;
  }

  function E(s: unknown): string {
    return looprail.escape.esc(s);
  }

  function secret(k: string): boolean {
    return looprail.values.secret(k);
  }

  // keys are an object's keys that hold a value, sorted.
  function keys(o: Record<string, unknown>): string[] {
    return Object.keys(o)
      .filter((k) => o[k] !== undefined)
      .sort();
  }

  function isObject(v: unknown): v is Record<string, unknown> {
    return v !== null && typeof v === 'object' && !Array.isArray(v);
  }

  // compact is v as JSON on one line, its objects' keys sorted, as Go's
  // encoding/json writes it.
  export function compact(v: unknown): string {
    if (Array.isArray(v)) return '[' + v.map((x) => (x === undefined ? 'null' : compact(x))).join(',') + ']';
    if (isObject(v)) {
      return (
        '{' +
        keys(v)
          .map((k) => JSON.stringify(k) + ':' + compact(v[k]))
          .join(',') +
        '}'
      );
    }
    const s = JSON.stringify(v);
    return s === undefined ? 'null' : s;
  }

  // parse is raw as the value its JSON writes, or raw itself when it is
  // not JSON.
  export function parse(raw: string): unknown {
    try {
      return JSON.parse(raw);
    } catch {
      return raw;
    }
  }

  // hide is v with the value under every secret's key, at any depth, as
  // the mask, and v whole as the mask when name is a secret's: for a value
  // a line says in words.
  export function hide(v: unknown, name?: string): unknown {
    if (name !== undefined && secret(name)) return looprail.values.mask;
    if (Array.isArray(v)) return v.map((x) => hide(x));
    if (!isObject(v)) return v;
    const out: Record<string, unknown> = {};
    Object.keys(v).forEach((k) => {
      out[k] = hide(v[k], k);
    });
    return out;
  }

  // hasSecret says a key at any depth of v names a secret.
  function hasSecret(v: unknown): boolean {
    if (Array.isArray(v)) return v.some(hasSecret);
    if (!isObject(v)) return false;
    return Object.keys(v).some((k) => secret(k) || hasSecret(v[k]));
  }

  // folds says v is an object or a list with entries.
  function folds(v: unknown): boolean {
    return Array.isArray(v) ? v.length > 0 : isObject(v) && keys(v).length > 0;
  }

  // fits says v shows inline beside a label of n characters.
  function fits(v: unknown, n: number): boolean {
    return !folds(v) || (!hasSecret(v) && Array.from(compact(v)).length + n <= WIDE);
  }

  function punct(s: string): string {
    return '<span class="jt-p">' + s + '</span>';
  }

  // inline is v on one line, each token coloured by its type.
  function inline(v: unknown): string {
    if (v === null || v === undefined) return '<span class="jt-null">null</span>';
    if (typeof v === 'boolean') return '<span class="jt-bool">' + v + '</span>';
    if (typeof v === 'number') return '<span class="jt-num">' + compact(v) + '</span>';
    if (typeof v === 'string') return '<span class="jt-str">' + E(JSON.stringify(v)) + '</span>';
    if (Array.isArray(v)) return punct('[') + v.map(inline).join(punct(', ')) + punct(']');
    if (!isObject(v)) return '<span class="jt-null">null</span>';
    const o = v;
    return (
      punct('{') +
      keys(o)
        .map((k) => '<span class="jt-key">' + E(JSON.stringify(k)) + '</span>' + punct(': ') + inline(o[k]))
        .join(punct(', ')) +
      punct('}')
    );
  }

  // seg is a key as one segment of a node's path, as a JSON Pointer
  // writes it.
  function seg(k: string): string {
    return k.replace(/~/g, '~0').replace(/\//g, '~1');
  }

  function isOpen(c: Ctx, jk: string, at: boolean): boolean {
    return opened.get(c.id + '\n' + jk) ?? at;
  }

  // label is the key of an entry, before its value: a key as JSON, an
  // item by its index.
  function label(k: string | number): string {
    if (typeof k === 'number') return '<span class="jt-idx">' + k + '</span>' + punct(': ');
    return '<span class="jt-key">' + E(JSON.stringify(k)) + '</span>' + punct(': ');
  }

  function labelWidth(k: string | number): number {
    return typeof k === 'number' ? String(k).length + 2 : Array.from(JSON.stringify(k)).length + 2;
  }

  // node is the entry k of a fold, its value v at path.
  function node(c: Ctx, v: unknown, k: string | number, path: string, depth: number): string {
    const head = label(k);
    if (typeof k === 'string' && secret(k)) return '<div class="jt-r">' + head + hidden(c, v, k, path, depth) + '</div>';
    if (fits(v, labelWidth(k))) return '<div class="jt-r">' + head + inline(v) + '</div>';
    return fold(c, v, head, path, depth);
  }

  // hidden is the value v of the secret name at path: the mask, and the
  // value under Reveal.
  function hidden(c: Ctx, v: unknown, name: string, path: string, depth: number): string {
    let body: string;
    if (depth === 0 && typeof v === 'string') body = '<span class="jt-text">' + E(v) + '</span>';
    else if (fits(v, 0)) body = inline(v);
    else body = fold(c, v, '', path, depth);
    const jk = 's' + path;
    return (
      '<details class="jt-sec" data-jk="' +
      E(jk) +
      '"' +
      (isOpen(c, jk, false) ? ' open' : '') +
      '><summary><span class="jt-mask" aria-hidden="true">' +
      looprail.values.mask +
      '</span><span class="jt-rv">Reveal<span class="jt-sr"> ' +
      E(name) +
      '</span></span><span class="jt-hd">Hide<span class="jt-sr"> ' +
      E(name) +
      '</span></span></summary>' +
      body +
      '</details>'
    );
  }

  function count(n: number, one: string, many: string): string {
    return n + ' ' + (n === 1 ? one : many);
  }

  // fold is the object or list v at path, under head, as a fold of its
  // entries.
  function fold(c: Ctx, v: unknown, head: string, path: string, depth: number): string {
    const list = Array.isArray(v) ? v : null;
    const o = isObject(v) ? v : {};
    const ks = list ? [] : keys(o);
    const n = list ? list.length : ks.length;
    const shut = list ? ']' : '}';
    const jk = 'f' + path;
    let h =
      '<details class="jt-n" data-jk="' +
      E(jk) +
      '"' +
      (isOpen(c, jk, depth < c.open) ? ' open' : '') +
      '><summary>' +
      head +
      punct(list ? '[' : '{') +
      '<span class="jt-c">' +
      (list ? count(n, 'item', 'items') : count(n, 'key', 'keys')) +
      '</span><span class="jt-p jt-shut">' +
      shut +
      '</span></summary><div class="jt-kids">';
    const upto = Math.min(n, shown.get(c.id + '\nm' + path) ?? c.more);
    for (let i = 0; i < upto; i++) {
      if (list) h += node(c, list[i], i, path + '/' + i, depth + 1);
      else h += node(c, o[ks[i]], ks[i], path + '/' + seg(ks[i]), depth + 1);
    }
    if (upto < n) {
      const left = n - upto;
      const next = Math.min(c.more, left);
      h += '<button type="button" class="jt-more" data-jk="' + E('m' + path) + '">Show ' + next + ' more' + (left > next ? ' of ' + left : '') + '</button>';
    }
    return h + '</div><span class="jt-p jt-end">' + shut + '</span></details>';
  }

  function ctx(o: Opts): Ctx {
    return { id: o.id || '', open: o.open ?? OPEN, more: Math.max(1, o.more ?? MORE) };
  }

  // html is v drawn as markup: a string as text, a value that fits inline
  // as one line, anything else as a tree.
  export function html(v: unknown, opts?: Opts): string {
    if (v === undefined) return '';
    const o = opts || {};
    const c = ctx(o);
    const named = o.name !== undefined && o.name !== '';
    const masked = named && secret(o.name as string);
    if (!masked && typeof v === 'string') return '<span class="jt jt-text">' + E(v) + '</span>';
    if (!masked && fits(v, 0)) return '<span class="jt jt-line">' + inline(v) + '</span>';
    const copy = o.copy !== false && !masked;
    let attrs = ' data-jt="' + E(c.id) + '" data-v="' + E(compact(v)) + '"';
    if (named) attrs += ' data-name="' + E(o.name) + '"';
    if (o.open !== undefined) attrs += ' data-open="' + c.open + '"';
    if (o.more !== undefined) attrs += ' data-more="' + c.more + '"';
    if (!copy) attrs += ' data-copy="0"';
    return (
      '<div class="jt jt-tree"' +
      attrs +
      '>' +
      (copy ? '<button type="button" class="jt-copy" aria-label="Copy the value' + (named ? ' of ' + E(o.name) : '') + ' as JSON">Copy</button>' : '') +
      (masked ? hidden(c, v, o.name as string, '', 0) : fold(c, v, '', '', 0)) +
      '</div>'
    );
  }

  // ---- on a page ----

  // view is v drawn as an element, its tree wired by keep.
  export function view(v: unknown, opts?: Opts): HTMLElement {
    keep(document);
    const box = document.createElement('div');
    box.innerHTML = html(v, opts);
    const first = box.firstElementChild;
    return first instanceof HTMLElement ? first : box;
  }

  // optsOf are the options a tree on the page was drawn with.
  function optsOf(t: HTMLElement): Opts {
    const d = t.dataset;
    const o: Opts = { id: d.jt || '' };
    if (d.name !== undefined) o.name = d.name;
    if (d.open !== undefined) o.open = +d.open;
    if (d.more !== undefined) o.more = +d.more;
    if (d.copy === '0') o.copy = false;
    return o;
  }

  function copyText(text: string): Promise<boolean> {
    const K = (looprail as { kit?: typeof looprail.kit }).kit;
    if (K && K.copy) return K.copy(text);
    try {
      return navigator.clipboard.writeText(text).then(
        () => true,
        () => false,
      );
    } catch {
      return Promise.resolve(false);
    }
  }

  // copied is v of the tree id as Copy copies it: the value under each
  // secret's key, at any depth, as the mask, unless a reader revealed it.
  export function copied(id: string, v: unknown, path = ''): unknown {
    if (Array.isArray(v)) return v.map((x, i) => copied(id, x, path + '/' + i));
    if (!isObject(v)) return v;
    const out: Record<string, unknown> = {};
    Object.keys(v).forEach((k) => {
      const at = path + '/' + seg(k);
      out[k] = secret(k) && opened.get(id + '\ns' + at) !== true ? looprail.values.mask : copied(id, v[k], at);
    });
    return out;
  }

  // copiedAs is v, which goes by name, as the tree id's Copy copies it: the
  // mask when name is a secret's and a reader did not reveal it, as
  // copied otherwise. It is for a caller that draws its own Copy.
  export function copiedAs(id: string, v: unknown, name?: string): unknown {
    if (name !== undefined && name !== '' && secret(name) && opened.get(id + '\ns') !== true) return looprail.values.mask;
    return copied(id, v);
  }

  function copy(b: HTMLButtonElement, t: HTMLElement): void {
    const text = JSON.stringify(copied(t.dataset.jt || '', parse(t.dataset.v || 'null')), null, 2);
    void copyText(text).then((ok) => {
      b.textContent = ok ? 'Copied' : 'Select and copy';
      setTimeout(() => {
        b.textContent = 'Copy';
      }, 1500);
    });
  }

  // more shows the next entries of the fold of the button b, and keeps
  // the focus on the fold.
  function more(b: HTMLElement, t: HTMLElement): void {
    const o = optsOf(t);
    const path = (b.dataset.jk || 'm').slice(1);
    const key = (o.id || '') + '\nm' + path;
    const step = Math.max(1, o.more ?? MORE);
    shown.set(key, (shown.get(key) ?? step) + step);
    const fresh = view(parse(t.dataset.v || 'null'), o);
    t.replaceWith(fresh);
    const at = (jk: string): HTMLElement | undefined => Array.from(fresh.querySelectorAll<HTMLElement>('[data-jk]')).filter((e) => e.dataset.jk === jk)[0];
    const again = at('m' + path);
    const to = again || (at('f' + path) || fresh).querySelector<HTMLElement>('summary');
    if (to) to.focus({ preventScroll: true });
  }

  // restore draws again each tree under root that a reader opened,
  // revealed or showed more of, as they left it: for markup the server
  // drew, which knows none of it.
  export function restore(root: ParentNode): void {
    root.querySelectorAll<HTMLElement>('.jt-tree').forEach((t) => {
      const id = (t.dataset.jt || '') + '\n';
      const touched = (m: Map<string, unknown>): boolean => Array.from(m.keys()).some((k) => k.startsWith(id));
      if (touched(opened) || touched(shown)) t.replaceWith(view(parse(t.dataset.v || 'null'), optsOf(t)));
    });
  }

  // held notes the node of a tree under root that has the focus, and
  // answers what puts the focus back on that node of the same tree under
  // into, once a caller drew it again; it does nothing when the focus
  // was elsewhere, or moved on since.
  export function held(root: Element): (into: Element) => void {
    const a = document.activeElement;
    const t = a instanceof HTMLElement ? a.closest<HTMLElement>('.jt-tree') : null;
    if (!a || !t || !root.contains(t)) return () => {};
    const id = t.dataset.jt || '';
    const on = a.closest<HTMLElement>('[data-jk]');
    const jk = a.classList.contains('jt-copy') ? '' : on ? on.dataset.jk || '' : '';
    return (into) => {
      const now = document.activeElement;
      if (now && now !== document.body && now !== a && now.isConnected) return;
      const nt = Array.from(into.querySelectorAll<HTMLElement>('.jt-tree')).filter((x) => (x.dataset.jt || '') === id)[0];
      if (!nt) return;
      const n = jk ? Array.from(nt.querySelectorAll<HTMLElement>('[data-jk]')).filter((x) => x.dataset.jk === jk)[0] : null;
      const to = !jk ? nt.querySelector<HTMLElement>('.jt-copy') : n && n.tagName === 'DETAILS' ? n.querySelector<HTMLElement>(':scope > summary') : n;
      if (to) to.focus({ preventScroll: true });
    };
  }

  const kept = new WeakSet<object>();

  // keep wires the trees under root, once: a fold or a secret a reader
  // opens or closes stays so in every redraw, Copy copies the value whole
  // and Show more shows the next entries.
  export function keep(root: Document | HTMLElement): void {
    if (kept.has(root)) return;
    kept.add(root);
    root.addEventListener(
      'toggle',
      (e) => {
        const d = e.target;
        if (!(d instanceof HTMLDetailsElement) || !d.dataset.jk) return;
        const t = d.closest<HTMLElement>('.jt-tree');
        if (t) opened.set((t.dataset.jt || '') + '\n' + d.dataset.jk, d.open);
      },
      true,
    );
    root.addEventListener('click', (e) => {
      const target = e.target;
      const b = target instanceof Element ? target.closest<HTMLButtonElement>('button.jt-copy, button.jt-more') : null;
      const t = b && b.closest<HTMLElement>('.jt-tree');
      if (!b || !t) return;
      if (b.classList.contains('jt-copy')) copy(b, t);
      else more(b, t);
    });
  }

  if (typeof document !== 'undefined') keep(document);
}
