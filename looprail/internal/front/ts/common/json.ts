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
//
// value is the one value component of every page: a value gets a line of
// at most LINE characters, a list as "N items: first, second, …" and
// anything else as its text, clipped, with each secret's value masked
// first. A value its line holds whole shows inline as that line; any other
// is a chip, a button with the line, that opens the viewer: an ephemeral
// native <dialog> of sheet, out of the live page's modal queue and above
// any modal open, which shows a string as text cut to TEXT characters,
// anything else as a tree with Expand all and Copy, and a value longer than
// MOST as bounded cuts it, one level open. render/value.go draws the same
// markup, and json.cases.json holds the two to it too.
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

  // ---- the value component ----

  // ValueOpts are how a caller draws a value with value.
  export interface ValueOpts {
    // name is the name the value goes by: a secret's masks it.
    name?: string;
    // label is what the viewer's heading and the chip's label call the
    // value, name when it is not given.
    label?: string;
    // schema is the value's JSON Schema, which says an empty value is an
    // empty list.
    schema?: unknown;
    // chip, given, makes the value a chip whatever its line, which shows
    // chip in place of the line: for a place that has no room for the
    // line, as a Trail row's raw value, {…}. render.Value has none.
    chip?: string;
    // press makes the value a chip whatever its line, unless it is empty,
    // which shows the line: for a place too narrow to show a whole line, which cuts it, as
    // a Trail header's input. render.Value has none.
    press?: boolean;
  }

  // LINE is how long a value's line may be, TEXT how much of a string the
  // viewer shows, and MOST how long a value's compact JSON may be to show
  // whole as a tree in the viewer.
  export const LINE = 80;
  export const TEXT = 4000;
  export const MOST = 64000;

  // text is a value as plain text: a string as it is, anything else as
  // compact JSON, its keys sorted.
  export function text(v: unknown): string {
    return typeof v === 'string' ? v : compact(v);
  }

  // clip cuts s to n characters, at a word when it can, with an ellipsis.
  export function clip(s: string, n: number): string {
    const r = Array.from(s);
    if (r.length <= n) return s;
    const c = r.slice(0, Math.max(n - 1, 0));
    const i = c.lastIndexOf(' ');
    if (i > n / 2) c.length = i;
    return c.join('').replace(/[ ,;:.]+$/, '') + '…';
  }

  function width(s: string): number {
    return Array.from(s).length;
  }

  // items is how many items a list holds, in words.
  export function items(n: number): string {
    return n === 0 ? 'empty list' : count(n, 'item', 'items');
  }

  function isEmpty(v: unknown): boolean {
    return v === null || v === undefined || v === '';
  }

  // listSchema says the JSON Schema s takes only a list.
  function listSchema(s: unknown): boolean {
    if (!isObject(s)) return false;
    const t = s.type;
    return t === 'array' || (Array.isArray(t) && t.length === 1 && t[0] === 'array');
  }

  // words is a value as a line says it: a list by its size, nothing or an
  // empty string as empty, an empty list when its schema says a list, and
  // anything else as text says it.
  export function words(v: unknown, schema?: unknown): string {
    if (Array.isArray(v)) return items(v.length);
    if (isEmpty(v)) return listSchema(schema) ? 'empty list' : 'empty';
    return text(v);
  }

  // summary is a value cut to a line of about n characters: a list by its
  // size and as many of its first items as fit, anything else as words
  // says it, clipped.
  export function summary(v: unknown, n: number, schema?: unknown): string {
    if (!Array.isArray(v) || v.length === 0) return clip(words(v, schema), n);
    const head = items(v.length) + ': ';
    const hw = width(head);
    const shown: string[] = [];
    let used = hw;
    for (const x of v) {
      const t = clip(text(x), Math.max(n - hw, 8));
      const w = width(t);
      if (shown.length > 0 && used + w + 2 > n) break;
      shown.push(t);
      used += w + 2;
    }
    return head + shown.join(', ') + (shown.length < v.length ? ', …' : '');
  }

  // holds says the line summary drew of v shows all of it: a list with
  // every item there and whole, or a value it did not clip.
  export function holds(line: string, v: unknown): boolean {
    if (Array.isArray(v)) return v.length === 0 || line === items(v.length) + ': ' + v.map(text).join(', ');
    return line === text(v);
  }

  // lineOf is the line of the value v, named name: the mask for a
  // secret's that is not empty, else summary of v with the value under
  // each secret's key masked, at most LINE characters.
  export function lineOf(v: unknown, name?: string, schema?: unknown): string {
    if (name && secret(name) && !isEmpty(v)) return looprail.values.mask;
    return summary(hide(v), LINE, schema);
  }

  // long says the value v, named name, whose line is line, shows as a
  // chip: it is not empty, and its line does not hold it whole, which a
  // secret's mask never does.
  export function long(line: string, v: unknown, name?: string): boolean {
    if (isEmpty(v)) return false;
    return (!!name && secret(name)) || !holds(line, v);
  }

  // BOUNDS are the ways bounded cuts a value, from the least to the most:
  // how many entries a list or an object keeps, how long a string or a key
  // is cut to, and how deep it goes.
  const BOUNDS = [
    { items: 50, text: 400, depth: 8 },
    { items: 20, text: 200, depth: 6 },
    { items: 10, text: 100, depth: 5 },
    { items: 5, text: 60, depth: 4 },
    { items: 3, text: 40, depth: 3 },
  ];

  // cut is v with at most n entries in each list and object, the last of
  // them saying how many more it leaves out, each string and key cut to t
  // characters, and each list or object at depth said in words.
  function cut(v: unknown, n: number, t: number, depth: number): unknown {
    if (typeof v === 'string') return clip(v, t);
    if (Array.isArray(v)) {
      if (depth === 0) return '[' + count(v.length, 'item', 'items') + ']';
      const keep = v.length > n ? n - 1 : v.length;
      const out = v.slice(0, keep).map((x) => cut(x, n, t, depth - 1));
      if (keep < v.length) out.push('… ' + (v.length - keep) + ' more not shown');
      return out;
    }
    if (!isObject(v)) return v;
    const ks = keys(v);
    if (depth === 0) return '{' + count(ks.length, 'key', 'keys') + '}';
    const keep = ks.length > n ? n - 1 : ks.length;
    const out: Record<string, unknown> = {};
    let left = ks.length - keep;
    ks.slice(0, keep).forEach((k) => {
      const short = clip(k, t);
      if (Object.prototype.hasOwnProperty.call(out, short)) {
        left++;
        return;
      }
      // A cut key that no longer says it is a secret's masks its value here.
      out[short] = secret(k) && !secret(short) ? looprail.values.mask : cut(v[k], n, t, depth - 1);
    });
    if (left > 0) out['…'] = left + ' more not shown';
    return out;
  }

  // bounded is v cut until its compact JSON fits MOST.
  export function bounded(v: unknown): unknown {
    let out: unknown = v;
    for (const b of BOUNDS) {
      out = cut(v, b.items, b.text, b.depth);
      if (compact(out).length <= MOST) break;
    }
    return out;
  }

  // bounds says the viewer shows v as a bounded tree.
  function bounds(v: unknown): boolean {
    return typeof v !== 'string' && compact(v).length > MOST;
  }

  // viewed is v as the viewer shows it, as compact JSON: a string cut to
  // TEXT, and a value bounds says is too long as bounded cuts it.
  function viewed(v: unknown): string {
    if (typeof v === 'string') return compact(clip(v, TEXT));
    return compact(bounds(v) ? bounded(v) : v);
  }

  // value is v drawn as the value component: its line inline when the
  // line holds it, else a chip that shows the line and opens the whole
  // value in the viewer. render.Value draws the same markup.
  export function value(v: unknown, opts?: ValueOpts): string {
    if (v === undefined) v = null;
    const o = opts || {};
    const line = lineOf(v, o.name, o.schema);
    const press = !!o.press && !isEmpty(v);
    if (o.chip === undefined && !press && !long(line, v, o.name)) return '<span class="jv jv-line">' + E(line) + '</span>';
    const label = o.label || o.name || '';
    let h = '<button type="button" class="jv jv-chip" data-v="' + E(viewed(v)) + '"';
    if (o.name) h += ' data-name="' + E(o.name) + '"';
    if (label !== (o.name || '')) h += ' data-label="' + E(label) + '"';
    if (bounds(v)) h += ' data-open="1"';
    h += ' aria-haspopup="dialog" aria-label="View ' + (label ? 'all of ' + E(label) : 'the whole value') + '"';
    if (o.chip !== undefined || press) h += ' title="' + E(line) + '"';
    return h + '>' + E(o.chip ?? line) + '</button>';
  }

  // ---- on a page ----

  // valueEl is v drawn as the value component, as an element.
  export function valueEl(v: unknown, opts?: ValueOpts): HTMLElement {
    const box = document.createElement('span');
    box.innerHTML = value(v, opts);
    const first = box.firstElementChild;
    return first instanceof HTMLElement ? first : box;
  }

  // dialogs counts the dialogs sheet made, so each heading has an id of
  // its own.
  let dialogs = 0;

  // Sheet is an ephemeral dialog sheet made: the dialog, its head, whose
  // heading names it, its body, and the buttons of its head before Close.
  export interface Sheet {
    dlg: HTMLDialogElement;
    head: HTMLElement;
    body: HTMLElement;
  }

  // sheet opens an ephemeral dialog titled title, a native <dialog> of its
  // own that the modal shell of the live page does not queue or trap: it
  // shows above any modal open, in the top layer, Esc closes it alone,
  // and it goes from the page once it closes, the focus back on from, or,
  // when a redraw took from off the page, on what again finds in its
  // place. extra are buttons its head shows before Close.
  export function sheet(title: string, from: Element | null, extra?: HTMLElement[], again?: () => Element | null, onClose?: () => void): Sheet {
    const dlg = document.createElement('dialog');
    dlg.className = 'jv-dlg';
    const id = 'jv-h-' + ++dialogs;
    dlg.setAttribute('aria-labelledby', id);
    const head = document.createElement('div');
    head.className = 'jv-head';
    const h = document.createElement('h2');
    h.id = id;
    h.textContent = title;
    const sp = document.createElement('span');
    sp.className = 'jv-sp';
    const close = document.createElement('button');
    close.type = 'button';
    close.className = 'btn primary jv-close';
    close.textContent = 'Close';
    head.append(h, sp, ...(extra || []), close);
    const body = document.createElement('div');
    body.className = 'jv-body';
    dlg.append(head, body);
    // done takes the dialog down once, as Close or its close event, which
    // Esc fires, says.
    let shut = false;
    const done = (): void => {
      if (shut) return;
      shut = true;
      if (dlg.open) dlg.close();
      dlg.remove();
      if (onClose) onClose();
      const back = from && from.isConnected ? from : again ? again() : null;
      if (back instanceof HTMLElement && back.isConnected) back.focus({ preventScroll: true });
    };
    close.addEventListener('click', done);
    // A key in the dialog stays in it: the page's own keys do not hear it.
    dlg.addEventListener('keydown', (e) => e.stopPropagation());
    dlg.addEventListener('close', done);
    document.body.append(dlg);
    dlg.showModal();
    close.focus({ preventScroll: true });
    return { dlg, head, body };
  }

  // VIEWER is the id the viewer's tree goes by. Each opening starts as
  // the tree is drawn, every secret masked.
  const VIEWER = 'jv';

  function forget(id: string): void {
    [opened, shown].forEach((m: Map<string, unknown>) => {
      Array.from(m.keys()).forEach((k) => {
        if (k.startsWith(id + '\n')) m.delete(k);
      });
    });
  }

  // viewAll opens the viewer on the whole value of the chip b: a string as
  // text, anything else as a tree with Expand all, its secrets masked
  // until revealed, and Copy, which copies it as the tree shows it.
  export function viewAll(b: HTMLElement): HTMLDialogElement {
    const d = b.dataset;
    const v = parse(d.v || 'null');
    const name = d.name || '';
    forget(VIEWER);
    const expand = document.createElement('button');
    expand.type = 'button';
    expand.className = 'btn jv-expand';
    expand.textContent = 'Expand all';
    const copyB = document.createElement('button');
    copyB.type = 'button';
    copyB.className = 'btn jv-copy';
    copyB.textContent = 'Copy';
    // A chip drawn again in place of b, as a part of the Simple page swapped
    // in, takes the focus back: it shows the same value under the same name.
    const same = (): Element | null =>
      Array.from(document.querySelectorAll<HTMLElement>('button.jv-chip')).filter(
        (c) => c.dataset.v === d.v && c.dataset.name === d.name && c.dataset.label === d.label && c.getClientRects().length > 0,
      )[0] || null;
    const s = sheet(d.label || name || 'Value', b, [expand, copyB], same, () => forget(VIEWER));
    s.dlg.classList.add('jv-viewer');
    const o: Opts = { id: VIEWER, copy: false };
    if (name) o.name = name;
    if (d.open !== undefined) o.open = +d.open;
    const masked = !!name && secret(name);
    if (typeof v === 'string' && !masked) {
      const pre = document.createElement('pre');
      pre.className = 'jv-text';
      pre.textContent = v;
      s.body.append(pre);
    } else s.body.append(view(v, o));
    const folds = (): HTMLDetailsElement[] => Array.from(s.body.querySelectorAll<HTMLDetailsElement>('details.jt-n'));
    expand.hidden = !folds().length;
    expand.addEventListener('click', () => {
      const open = expand.textContent === 'Expand all';
      folds().forEach((f) => {
        if (open || !f.parentElement?.classList.contains('jt-tree')) f.open = open;
      });
      expand.textContent = open ? 'Collapse all' : 'Expand all';
    });
    copyB.title = 'Copy the value' + (name ? ' of ' + name : '') + ', its secrets as they show';
    copyB.addEventListener('click', () => {
      const c = copiedAs(VIEWER, v, name || undefined);
      void copyText(typeof c === 'string' ? c : JSON.stringify(c, null, 2)).then((ok) => {
        copyB.textContent = ok ? 'Copied' : 'Select and copy';
        setTimeout(() => {
          copyB.textContent = 'Copy';
        }, 1500);
      });
    });
    return s.dlg;
  }

  // open says an ephemeral dialog of sheet shows, or holds el.
  export function sheetOpen(el?: EventTarget | null): boolean {
    if (el instanceof Element) return !!el.closest('dialog.jv-dlg');
    return !!document.querySelector('dialog.jv-dlg[open]');
  }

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
  // and Show more shows the next entries; and a value's chip opens the
  // viewer.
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
      const chip = target instanceof Element ? target.closest<HTMLButtonElement>('button.jv-chip') : null;
      if (chip) {
        e.preventDefault();
        viewAll(chip);
        return;
      }
      const b = target instanceof Element ? target.closest<HTMLButtonElement>('button.jt-copy, button.jt-more') : null;
      const t = b && b.closest<HTMLElement>('.jt-tree');
      if (!b || !t) return;
      if (b.classList.contains('jt-copy')) copy(b, t);
      else more(b, t);
    });
  }

  if (typeof document !== 'undefined') keep(document);
}
