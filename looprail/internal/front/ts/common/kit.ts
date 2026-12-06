// kit draws the step kinds, so the Line view, lists and chips all draw a
// kind the same way. It also starts the page's scripts: each waits with
// ready(fn) for the page's looprail to be drawn, which on a page looprail
// render wrote is as the document loads, and on the live page once live.js
// drew the run's design and called start().
namespace looprail.kit {
  const waiting: (() => void)[] = [];
  let started = false;

  // ready runs fn once the page's looprail is drawn: now, when it is.
  export function ready(fn: () => void): void {
    if (started) fn();
    else waiting.push(fn);
  }

  // start runs every script waiting on ready, once. One that throws does
  // not stop the rest: its error is thrown again on its own.
  export function start(): void {
    if (started) return;
    started = true;
    for (const fn of waiting.splice(0)) {
      try {
        fn();
      } catch (e) {
        setTimeout(() => {
          throw e;
        });
      }
    }
  }

  // On the live page, live.js puts looprail.live on the root before the
  // document loads, and starts the scripts itself. No other page carries
  // live.js, so which page this is is a check at run time.
  if (typeof document !== 'undefined') {
    document.addEventListener('DOMContentLoaded', () => {
      const page = looprail as { live?: unknown };
      if (!page.live) start();
    });
  }

  export const esc = looprail.escape.esc;

  // mini is a small square picture of the kind, for lists, stops and chips,
  // in HTML or SVG, px wide and high, 28 by default. The kind is escaped
  // wherever it is written, its fill too.
  export function mini(kind: string, px?: number): string {
    const f = 'var(--f-' + esc(kind) + ')';
    let g: string;
    if (kind === 'agent') g = '<rect x="3" y="3" width="26" height="26" rx="4" fill="' + f + '"/><path d="M5 3H27Q29 3 29 5V10L3 7V5Q3 3 5 3z" fill="var(--f-cap)"/><circle cx="20" cy="20" r="5" fill="var(--f-eye)"/><circle cx="19.2" cy="20.8" r="2.1" fill="var(--f-pupil)"/>';
    else if (kind === 'shell-gate') g = '<path d="M6 3H26Q29 3 29 6V16C29 23 21 26 16 29C11 26 3 23 3 16V6Q3 3 6 3z" fill="' + f + '" stroke="color-mix(in srgb, ' + f + ' 55%, var(--ink))" stroke-width="1.5" stroke-linejoin="round"/><path d="M11 14.5l3.5 3.5 6.5-7" fill="none" stroke="var(--ink)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>';
    else if (kind === 'inputs') g = '<rect x="8" y="2" width="16" height="26" rx="3" fill="' + f + '"/><rect x="11" y="6" width="10" height="7" rx="1.5" fill="var(--ink)" opacity=".16"/><rect x="11" y="17" width="10" height="8" rx="1.5" fill="var(--ink)" opacity=".16"/><circle cx="21" cy="15" r="1.7" fill="var(--f-knob)" stroke="var(--ink)" stroke-width=".8"/><rect x="5" y="28" width="22" height="2.5" rx="1.25" fill="var(--wheel)"/>';
    else if (kind === 'looprail') g = '<rect x="3" y="6" width="26" height="20" rx="9" fill="color-mix(in srgb, ' + f + ' 16%, var(--panel))" stroke="' + f + '" stroke-width="2" stroke-dasharray="2.5 4.5" stroke-linecap="round"/><use class="ic" href="#icon-looprail" x="9" y="9" width="14" height="14"/>';
    else g = '<rect x="2" y="7" width="28" height="18" rx="9" fill="' + f + '"/><use class="ic" href="#icon-' + esc(kind) + '" x="9" y="9" width="14" height="14"/>';
    return '<svg class="mini k-' + esc(kind) + '" width="' + (px || 28) + '" height="' + (px || 28) + '" viewBox="0 0 32 32" aria-hidden="true">' + g + '</svg>';
  }

  // icon is the kind's line icon as inline HTML, in its colour.
  export function icon(kind: string): string {
    return '<svg class="ic" viewBox="0 0 16 16" aria-hidden="true" focusable="false"><use href="#icon-' + esc(kind) + '"/></svg>';
  }

  // defs is the arrowheads of one <svg>: url(#PREFIX-arrow),
  // url(#PREFIX-arrow-fail) and url(#PREFIX-arrow-hot).
  export function defs(prefix: string): string {
    const m = (id: string, cls: string): string =>
      '<marker id="' + prefix + id + '" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" markerUnits="userSpaceOnUse" orient="auto"><path class="arrow' + cls + '" d="M0 0L8 4L0 8z"/></marker>';
    return '<defs>' + m('-arrow', '') + m('-arrow-fail', ' fail') + m('-arrow-hot', ' hot') + '</defs>';
  }

  // short is a path as the page shows it short: its last two parts after
  // …/ when it has more. path is a string, kept as it is with two parts or
  // fewer, or its parts.
  export function short(path: string | string[]): string {
    const parts = typeof path === 'string' ? path.split(/[\\/]/).filter(Boolean) : path;
    if (parts.length > 2) return '…/' + parts.slice(-2).join('/');
    return typeof path === 'string' ? path : parts.join('/');
  }

  // count is a count of tokens as the page shows it: as it is under 1000,
  // then in k, M and B.
  export function count(n: number): string {
    if (n < 1000) return String(n);
    if (n < 1e6) return (n / 1000).toFixed(1) + 'k';
    if (n < 1e9) return (n / 1e6).toFixed(2) + 'M';
    return (n / 1e9).toFixed(2) + 'B';
  }

  // copy is a promise of whether text reached the clipboard: through the
  // clipboard API, else, on a page it refuses, through a selected field.
  // The field goes beside what has the focus, so a dialog that keeps the
  // focus in it keeps the field's too.
  export function copy(text: string): Promise<boolean> {
    const field = (): boolean => {
      const ta = document.createElement('textarea');
      const had = document.activeElement;
      let ok = false;
      ta.value = text;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      ((had instanceof HTMLElement && had !== document.body && had.parentElement) || document.body).append(ta);
      ta.select();
      try {
        ok = document.execCommand('copy');
      } catch {
        ok = false;
      }
      ta.remove();
      if (had instanceof HTMLElement) had.focus();
      return ok;
    };
    try {
      return navigator.clipboard.writeText(text).then(() => true, field);
    } catch {
      return Promise.resolve(field());
    }
  }

  // ---- JSON Schema ----
  // What the forms and the state view draw, they draw from the schema an
  // input or a state entry carries (LRP-0031): its type names, its enum and,
  // for an array of objects, the properties of its items. What the schema
  // says beyond that is the server's to check. A schema is JSON of any
  // shape, so each reads it a field at a time, through field.

  // field is the value of name in s when s is an object, and undefined
  // when it is not.
  function field(s: unknown, name: string): unknown {
    return s !== null && typeof s === 'object' ? (s as Record<string, unknown>)[name] : undefined;
  }

  // values is the schema's enum when it is an array.
  function values(s: unknown): unknown[] | null {
    const e = field(s, 'enum');
    return Array.isArray(e) ? e : null;
  }

  // types is the names of the schema's type, in the order written.
  function types(s: unknown): string[] {
    const t = field(s, 'type');
    return typeof t === 'string' ? [t] : Array.isArray(t) ? t.filter((x): x is string => typeof x === 'string') : [];
  }

  // only is whether name is the schema's one type.
  function only(s: unknown, name: string): boolean {
    const t = types(s);
    return t.length === 1 && t[0] === name;
  }

  // numeric is whether every type of the schema is a number's.
  function numeric(s: unknown): boolean {
    const t = types(s);
    return t.length > 0 && t.every((x) => x === 'integer' || x === 'number');
  }

  // word is a value as a person types it: a string as it is, any other
  // value as JSON.
  function word(v: unknown): string {
    return typeof v === 'string' ? v : JSON.stringify(v);
  }

  // choices is the texts of the schema's enum, or null.
  function choices(s: unknown): string[] | null {
    const e = values(s);
    return e && e.length ? e.map(word) : null;
  }

  // typeWord is the type as a pill says it.
  function typeWord(s: unknown): string {
    const e = values(s);
    if (e && e.length) return 'enum';
    return types(s).join(' or ') || 'any';
  }

  // Control is how a form takes a value: kind is select, string, json or
  // text, values the choices of a select, and mode the keyboard of a text.
  interface Control {
    kind: string;
    values?: string[];
    mode?: string;
  }

  // control is how a form takes a value of the schema: a select of values
  // for an enum and a boolean, a text area for a string, a text area of JSON
  // for an array or an object, and a line for anything else, with the
  // keyboard a number takes.
  function control(s: unknown): Control {
    const listed = choices(s);
    const t = types(s);
    if (listed) return { kind: 'select', values: listed };
    if (only(s, 'boolean')) return { kind: 'select', values: ['true', 'false'] };
    if (only(s, 'string')) return { kind: 'string' };
    if (t.length && t.every((x) => x === 'array' || x === 'object')) return { kind: 'json' };
    return { kind: 'text', mode: numeric(s) ? (t.includes('number') ? 'decimal' : 'numeric') : '' };
  }

  // hasNull is whether v holds a null anywhere: no value in a looprail is
  // null, so the run reads no such JSON.
  function hasNull(v: unknown): boolean {
    if (v === null) return true;
    if (Array.isArray(v)) return v.some(hasNull);
    if (typeof v === 'object') return Object.values(v as Record<string, unknown>).some(hasNull);
    return false;
  }

  // typeOf is whether v is a value of the type name.
  function typeOf(v: unknown, name: string): boolean {
    switch (name) {
      case 'string':
        return typeof v === 'string';
      case 'integer':
        return typeof v === 'number' && Number.isInteger(v);
      case 'number':
        return typeof v === 'number';
      case 'boolean':
        return typeof v === 'boolean';
      case 'array':
        return Array.isArray(v);
      case 'object':
        return v !== null && typeof v === 'object' && !Array.isArray(v);
    }
    return false;
  }

  // fits is whether v is of one of the schema's types, when it names any,
  // and one of its enum, when it has one. What else the schema says is the
  // run's to check.
  function fits(s: unknown, v: unknown): boolean {
    const t = types(s);
    if (t.length && !t.some((x) => typeOf(v, x))) return false;
    const e = values(s);
    return !e || e.some((x) => word(x) === word(v));
  }

  // read is the value text stands for, as the run reads text (FromText in
  // the schema package): a string is the text, and an enum value its own
  // text. A type that names no string is the JSON of the text when it is
  // JSON, and the text when not, which the run refuses. Any other is the
  // JSON when it is JSON that fits the schema, and the text when not.
  function read(s: unknown, text: string): unknown {
    if (only(s, 'string')) return text;
    const t = text.trim();
    const e = values(s);
    if (e) {
      const hit = e.filter((v) => word(v) === t);
      if (hit.length) return hit[0];
    }
    let v: unknown;
    try {
      v = JSON.parse(t);
    } catch {
      return t;
    }
    if (hasNull(v)) return t;
    const named = types(s);
    if (named.length && !named.includes('string')) return v;
    return fits(s, v) ? v : t;
  }

  // empty is the value of the schema's one type that holds nothing.
  function empty(s: unknown): unknown {
    if (only(s, 'boolean')) return false;
    if (numeric(s)) return 0;
    if (only(s, 'array')) return [];
    if (only(s, 'object')) return {};
    return '';
  }

  // Column is a property of the items of an array of objects: its name,
  // its type words and its description.
  interface Column {
    name: string;
    words: string;
    description: string;
  }

  // columns is each property of the items of an array of objects, or [].
  function columns(s: unknown): Column[] {
    const props = field(field(s, 'items'), 'properties');
    if (!props || typeof props !== 'object') return [];
    return Object.keys(props).map((name) => {
      const p = (props as Record<string, unknown>)[name] || {};
      const description = field(p, 'description');
      return { name, words: typeWord(p), description: typeof description === 'string' ? description : '' };
    });
  }

  export const schema = { types, only, numeric, word, choices, typeWord, control, read, empty, columns };
}
