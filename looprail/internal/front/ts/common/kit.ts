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
  // says beyond that is the server's to check, but for check, which read
  // needs to take text as the run does. A schema is JSON of any shape, so
  // each reads it a field at a time, through field.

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

  // ---- The run's check ----
  // check and the functions under it are the run's check of a value against
  // a schema (Check in the schema package), rule for rule, as a pass or a
  // fail: read takes text as the run does only with all of it. Two things
  // are JavaScript's, not Go's: a number is a float, so a whole number past
  // 2^53 compares as its nearest float, and a pattern is a RegExp, so a
  // leading (?i), (?m) or (?s) becomes its flag, and a pattern JavaScript
  // cannot compile is passed over, as the run passes over one Go cannot.
  // ts/common/schema.cases.json holds the page and the run to the same
  // cases, those patterns among them.

  type Table = Record<string, unknown>;

  // Seen is what a schema evaluated of a value: the properties and the
  // items its keywords applied to, which unevaluatedProperties and
  // unevaluatedItems leave out.
  interface Seen {
    props: Set<string>;
    items: Set<number>;
  }

  function merge(into: Seen, from: Seen): void {
    from.props.forEach((p) => into.props.add(p));
    from.items.forEach((i) => into.items.add(i));
  }

  function has(o: object, name: string): boolean {
    return Object.prototype.hasOwnProperty.call(o, name);
  }

  function isTable(v: unknown): v is Table {
    return v !== null && typeof v === 'object' && !Array.isArray(v);
  }

  // num is a bound as a number: one that is not a number is 0, as the run
  // reads it.
  function num(v: unknown): number {
    return typeof v === 'number' ? v : 0;
  }

  // name is a property name as the run reads one from a list: what is not
  // a string is ''.
  function name(v: unknown): string {
    return typeof v === 'string' ? v : '';
  }

  // equal compares two values as JSON does.
  function equal(a: unknown, b: unknown): boolean {
    if (Array.isArray(a)) return Array.isArray(b) && a.length === b.length && a.every((x, i) => equal(x, b[i]));
    if (isTable(a)) {
      if (!isTable(b)) return false;
      const keys = Object.keys(a);
      return keys.length === Object.keys(b).length && keys.every((k) => has(b, k) && equal(a[k], b[k]));
    }
    return a === b;
  }

  const patterns = new Map<string, RegExp | null>();

  // pattern is re as a RegExp, or null when JavaScript cannot compile it.
  function pattern(re: string): RegExp | null {
    const known = patterns.get(re);
    if (known !== undefined) return known;
    const flags = /^\(\?([ims]+)\)/.exec(re);
    let out: RegExp | null = null;
    try {
      out = new RegExp(flags ? re.slice(flags[0].length) : re, 'u' + (flags ? Array.from(new Set(flags[1])).join('') : ''));
    } catch {
      out = null;
    }
    patterns.set(re, out);
    return out;
  }

  // decimal is a finite x as a whole number times a power of ten, read from
  // its shortest text, as the run reads it for multipleOf, or null.
  function decimal(x: number): [bigint, number] | null {
    const m = /^(-?)(\d+)(?:\.(\d+))?(?:e([+-]?\d+))?$/.exec(String(x));
    if (!m) return null;
    const frac = m[3] || '';
    return [BigInt(m[1] + m[2] + frac), Number(m[4] || 0) - frac.length];
  }

  // multiple is whether v is a whole multiple of m, read as decimal
  // numbers, so that 0.3 is a multiple of 0.1.
  function multiple(v: number, m: number): boolean {
    const a = decimal(v);
    const b = decimal(m);
    if (!a || !b || b[0] === BigInt(0)) return false;
    const d = a[1] - b[1];
    const zero = BigInt(0);
    return d >= 0 ? (a[0] * BigInt(10) ** BigInt(d)) % b[0] === zero : a[0] % (b[0] * BigInt(10) ** BigInt(-d)) === zero;
  }

  function numberRules(t: Table, v: number): boolean {
    if (has(t, 'minimum') && v < num(t.minimum)) return false;
    if (has(t, 'maximum') && v > num(t.maximum)) return false;
    if (has(t, 'exclusiveMinimum') && v <= num(t.exclusiveMinimum)) return false;
    if (has(t, 'exclusiveMaximum') && v >= num(t.exclusiveMaximum)) return false;
    return !has(t, 'multipleOf') || multiple(v, num(t.multipleOf));
  }

  function stringRules(t: Table, s: string): boolean {
    const n = Array.from(s).length;
    if (has(t, 'minLength') && n < num(t.minLength)) return false;
    if (has(t, 'maxLength') && n > num(t.maxLength)) return false;
    const re = typeof t.pattern === 'string' ? pattern(t.pattern) : null;
    return !re || re.test(s);
  }

  function arrayRules(t: Table, a: unknown[]): boolean {
    if (has(t, 'minItems') && a.length < num(t.minItems)) return false;
    if (has(t, 'maxItems') && a.length > num(t.maxItems)) return false;
    if (t.uniqueItems === true) {
      for (let j = 0; j < a.length; j++) for (let i = 0; i < j; i++) if (equal(a[i], a[j])) return false;
    }
    return true;
  }

  function objectRules(t: Table, o: Table): boolean {
    if (Array.isArray(t.required) && t.required.some((n) => !has(o, name(n)))) return false;
    const n = Object.keys(o).length;
    if (has(t, 'minProperties') && n < num(t.minProperties)) return false;
    if (has(t, 'maxProperties') && n > num(t.maxProperties)) return false;
    const deps = isTable(t.dependentRequired) ? t.dependentRequired : {};
    for (const [key, needs] of Object.entries(deps)) {
      if (has(o, key) && Array.isArray(needs) && needs.some((x) => !has(o, name(x)))) return false;
    }
    return true;
  }

  // assertions checks the keywords that hold no schema.
  function assertions(t: Table, v: unknown): boolean {
    if (has(t, 'type') && !types(t).some((x) => typeOf(v, x))) return false;
    if (Array.isArray(t.enum) && !t.enum.some((e) => equal(e, v))) return false;
    if (has(t, 'const') && !equal(t.const, v)) return false;
    if (typeof v === 'number') return numberRules(t, v);
    if (typeof v === 'string') return stringRules(t, v);
    if (Array.isArray(v)) return arrayRules(t, v);
    if (isTable(v)) return objectRules(t, v);
    return true;
  }

  function applyItems(t: Table, v: unknown, ev: Seen): boolean {
    if (!Array.isArray(v)) return true;
    const prefix = Array.isArray(t.prefixItems) ? t.prefixItems : [];
    for (let i = 0; i < prefix.length && i < v.length; i++) {
      if (!evaluate(prefix[i], v[i])) return false;
      ev.items.add(i);
    }
    if (!has(t, 'items')) return true;
    for (let i = prefix.length; i < v.length; i++) {
      if (!evaluate(t.items, v[i])) return false;
      ev.items.add(i);
    }
    return true;
  }

  function applyContains(t: Table, v: unknown, ev: Seen): boolean {
    if (!Array.isArray(v) || !has(t, 'contains')) return true;
    let count = 0;
    v.forEach((e, i) => {
      if (!evaluate(t.contains, e)) return;
      count++;
      ev.items.add(i);
    });
    const lower = typeof t.minContains === 'number' ? Math.trunc(t.minContains) : 1;
    if ((count === 0 && lower > 0) || count < lower) return false;
    return !has(t, 'maxContains') || count <= num(t.maxContains);
  }

  function applyProperties(t: Table, v: unknown, ev: Seen): boolean {
    if (!isTable(v)) return true;
    const props = isTable(t.properties) ? t.properties : {};
    for (const key of Object.keys(props)) {
      if (!has(v, key)) continue;
      if (!evaluate(props[key], v[key])) return false;
      ev.props.add(key);
    }
    const byPattern = isTable(t.patternProperties) ? t.patternProperties : {};
    for (const [re, sch] of Object.entries(byPattern)) {
      const c = pattern(re);
      if (!c) continue;
      for (const key of Object.keys(v)) {
        if (!c.test(key)) continue;
        if (!evaluate(sch, v[key])) return false;
        ev.props.add(key);
      }
    }
    if (has(t, 'additionalProperties')) {
      for (const key of Object.keys(v)) {
        if (ev.props.has(key)) continue;
        if (!evaluate(t.additionalProperties, v[key])) return false;
        ev.props.add(key);
      }
    }
    return !has(t, 'propertyNames') || Object.keys(v).every((key) => evaluate(t.propertyNames, key));
  }

  function applyDependentSchemas(t: Table, v: unknown, ev: Seen): boolean {
    if (!isTable(v) || !isTable(t.dependentSchemas)) return true;
    for (const [key, sch] of Object.entries(t.dependentSchemas)) {
      if (!has(v, key)) continue;
      const sub = evaluate(sch, v);
      if (!sub) return false;
      merge(ev, sub);
    }
    return true;
  }

  // passing is what each schema of list that v passes evaluated of it.
  function passing(list: unknown[], v: unknown): Seen[] {
    return list.map((sch) => evaluate(sch, v)).filter((x): x is Seen => x !== null);
  }

  function applyCombinators(t: Table, v: unknown, ev: Seen): boolean {
    if (Array.isArray(t.allOf)) {
      for (const sch of t.allOf) {
        const sub = evaluate(sch, v);
        if (!sub) return false;
        merge(ev, sub);
      }
    }
    if (Array.isArray(t.anyOf)) {
      const subs = passing(t.anyOf, v);
      if (!subs.length) return false;
      subs.forEach((sub) => merge(ev, sub));
    }
    if (Array.isArray(t.oneOf)) {
      const subs = passing(t.oneOf, v);
      if (subs.length !== 1) return false;
      merge(ev, subs[0]);
    }
    if (has(t, 'not') && evaluate(t.not, v)) return false;
    if (has(t, 'if')) {
      const cond = evaluate(t.if, v);
      if (cond) merge(ev, cond);
      const branch = cond ? 'then' : 'else';
      if (has(t, branch)) {
        const sub = evaluate(t[branch], v);
        if (!sub) return false;
        merge(ev, sub);
      }
    }
    return true;
  }

  function applyUnevaluatedItems(t: Table, v: unknown, ev: Seen): boolean {
    if (!Array.isArray(v) || !has(t, 'unevaluatedItems')) return true;
    for (let i = 0; i < v.length; i++) {
      if (ev.items.has(i)) continue;
      if (!evaluate(t.unevaluatedItems, v[i])) return false;
      ev.items.add(i);
    }
    return true;
  }

  function applyUnevaluatedProperties(t: Table, v: unknown, ev: Seen): boolean {
    if (!isTable(v) || !has(t, 'unevaluatedProperties')) return true;
    for (const key of Object.keys(v)) {
      if (ev.props.has(key)) continue;
      if (!evaluate(t.unevaluatedProperties, v[key])) return false;
      ev.props.add(key);
    }
    return true;
  }

  // evaluate is what the schema sch evaluated of v, or null when v fails
  // it. A schema that is neither a table nor false passes anything.
  function evaluate(sch: unknown, v: unknown): Seen | null {
    if (sch === false) return null;
    const ev: Seen = { props: new Set(), items: new Set() };
    if (!isTable(sch)) return ev;
    const ok =
      assertions(sch, v) &&
      applyItems(sch, v, ev) &&
      applyContains(sch, v, ev) &&
      applyProperties(sch, v, ev) &&
      applyDependentSchemas(sch, v, ev) &&
      applyCombinators(sch, v, ev) &&
      applyUnevaluatedItems(sch, v, ev) &&
      applyUnevaluatedProperties(sch, v, ev);
    return ok ? ev : null;
  }

  // check is whether v passes the schema s, as the run checks it.
  function check(s: unknown, v: unknown): boolean {
    return evaluate(s, v) !== null;
  }

  // ---- Text as the run reads it ----

  // Reading is the value text stands for, and the JSON it was read from,
  // trimmed, or null when the value is the text itself.
  interface Reading {
    value: unknown;
    json: string | null;
  }

  // reading reads text as the run does (FromText in the schema package),
  // trimmed unless the type is only string, as the page sends it: with type
  // string the text is the value. With a type that names no string, it is
  // the JSON of the text when that is JSON, and the text when not, which
  // the run refuses. Otherwise it is the JSON when that is JSON and passes
  // the schema, and the text when not.
  function reading(s: unknown, text: string): Reading {
    if (only(s, 'string')) return { value: text, json: null };
    const t = text.trim();
    let v: unknown;
    try {
      v = JSON.parse(t);
    } catch {
      return { value: t, json: null };
    }
    if (hasNull(v)) return { value: t, json: null };
    const named = types(s);
    if ((named.length && !named.includes('string')) || check(s, v)) return { value: v, json: t };
    return { value: t, json: null };
  }

  // read is the value text stands for, as the run reads it.
  function read(s: unknown, text: string): unknown {
    return reading(s, text).value;
  }

  // compact is JSON with no space outside its strings.
  function compact(text: string): string {
    let out = '';
    let quoted = false;
    let escaped = false;
    for (const ch of text) {
      if (quoted) {
        if (escaped) escaped = false;
        else if (ch === '\\') escaped = true;
        else if (ch === '"') quoted = false;
      } else if (ch === ' ' || ch === '\t' || ch === '\n' || ch === '\r') continue;
      else if (ch === '"') quoted = true;
      out += ch;
    }
    return out;
  }

  // json is the JSON of the value text stands for, as the run reads it: the
  // JSON the text holds, as written but for its spaces, so that a number
  // keeps its digits, or the text as a JSON string.
  function json(s: unknown, text: string): string {
    const r = reading(s, text);
    return r.json === null ? JSON.stringify(r.value) : compact(r.json);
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

  export const schema = { types, only, numeric, word, choices, typeWord, control, check, read, json, empty, columns };
}
