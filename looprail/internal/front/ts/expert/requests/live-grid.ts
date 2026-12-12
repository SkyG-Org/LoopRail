// live-grid.js draws a form's list field, one whose type is array, as a
// small spreadsheet in the request modal of live-ask.js: a row per item,
// and a column per key of an object item, or one column for a list of
// strings, numbers, whole numbers, yes or no, or a string enum. A cell left
// blank leaves the key out of its item; a row left blank is no item.
//
// A column the schema types says its type, fixed: Text, Number, Whole
// number, Yes/No or Choice, and reads a cell as it, 3 as a number and yes
// or true as a boolean. An object item whose schema allows keys its
// properties do not name has Add column, which adds a key the person names.
// When the schema leaves those keys' values open, the person sets each such
// column's type: Auto, which reads a cell's type from what is typed (3 a
// number, true a boolean, anything else text), Text, Number, Yes/No, JSON,
// whose cell holds any JSON value, or Choice, whose allowed values they
// edit, filled from the column's values when they pick it. When the schema
// types those keys, the columns take its type.
//
// The keys: the arrows move between cells, Left and Right once the caret
// is at the cell's edge; a cell reached by a key has its text selected, so
// typing overwrites it; Enter moves down, and on the last row adds an item;
// Delete on a cell selected whole, or empty, removes its item; and a block
// pasted from a spreadsheet, its cells split by tabs and its rows by new
// lines, fills the cells from the one pasted into, adding items. A Choice
// or Yes/No cell offers its values in a list under it, or above it near the
// bottom of the view, filtered by what is typed: Down and Up move in it,
// Enter or a click picks, and Esc closes it. A JSON cell opens in the
// editor of live-jsonedit.js under the grid on Alt+Down or its { } button,
// where Done, or Ctrl+Enter, writes it back and Esc leaves it. In a column's
// key, Down or Enter moves to its first cell. A string enum list has Add
// from list, which adds the values ticked, the ones not yet in it when its
// items are unique.
//
// A value of the wrong type, a value outside the enum or the schema's
// bounds (minimum, maximum, minLength, maxLength, pattern), an item
// repeated under uniqueItems, a key an item requires left blank, a column
// with no key or a repeated one, and too few or too many items are flagged
// in place, on the cell or the column's key, and listed under the grid,
// with the list's JSON as it stands; live-ask.js sends nothing while one
// shows. A pattern is checked in the page only when it is cheap to run:
// one with a repeat that holds a repeat or a |, a value it would take too
// many tries on, and the cells past the tries a check of the whole list may
// spend are left to the server. Edit as JSON edits the whole list in the editor instead, where an
// item the grid cannot show is written; Edit as a grid goes back when the
// JSON is a list the grid can show. It is looprail.grid:
//
//   specOf(f)          The grid's spec of a form field.
//   columns(spec)      The grid's columns as it starts, before the person
//                      adds any.
//   typeOf(col)        A column's type in words.
//   cell(text, col)    What a cell's text is as its column's type.
//   read(spec, rows, cols)  The list rows of cells give, and its problems.
//   checkList(spec, v) The problems of a list given as JSON.
//   layout(spec, v, cols)   The columns and the rows of cells that show a
//                      list, keeping the person's columns of cols, or null
//                      when the grid cannot show it.
//   pasted(text)       The rows of cells a pasted block holds.
//   placed(path)       The item and the key a server's error names.
//   make(spec, value, labelId)  A grid editor of the list value.
namespace looprail.grid {
  // Value is what a value of a column, or of an item, may be: its type,
  // the values of its enum and its bounds, as the schema says. A column the
  // person adds may also be auto or json, and the type of an object item's
  // other keys is '' when they may hold any value.
  export interface Value {
    type: string;
    enum?: string[];
    minimum?: number;
    maximum?: number;
    exclusive_minimum?: number;
    exclusive_maximum?: number;
    min_length?: number;
    max_length?: number;
    pattern?: string;
  }

  // Column is a column of the grid: a property of an object item, a key
  // the person added when free is set, or, with no name, the item itself.
  export interface Column extends Value {
    name: string;
    title?: string;
    required?: boolean;
    free?: boolean;
  }

  // Spec is what the grid edits: its items' type, enum and bounds, the
  // columns of an object item and what its other keys hold, when it allows
  // them, and the bounds of the list.
  export interface Spec extends Value {
    columns?: Column[];
    extra?: Value;
    unique?: boolean;
    min?: number;
    max?: number;
  }

  // Problem is something wrong with the list: at a row and a column of the
  // grid, or for the whole row when col is -1; at a column's key when row
  // is -1, or for the whole list when col is -1 too. key names the column
  // by its key instead, as the server does.
  export interface Problem {
    row: number;
    col: number;
    msg: string;
    key?: string;
  }

  // Result is the list as it stands and what is wrong with it. value is
  // undefined when the list holds nothing.
  export interface Result {
    value: unknown[] | undefined;
    problems: Problem[];
  }

  // Layout is the columns and the rows of cells that show a list.
  export interface Layout {
    cols: Column[];
    rows: string[][];
  }

  // State is what a grid holds, to draw it again as it was: its columns,
  // its rows of cells, and the text of its JSON while it edits as JSON.
  export interface State {
    cols: Column[];
    rows: string[][];
    json: string | null;
  }

  // Grid is a grid drawn: its root, the list it gives, what it holds, and
  // mark, which flags the problems the server found.
  export interface Grid {
    root: HTMLElement;
    result(): Result;
    state(): State;
    restore(s: State): void;
    mark(problems: Problem[]): void;
    first(): HTMLElement | null;
  }

  type Cell = { v: unknown; err?: undefined } | { v?: undefined; err: string } | { v?: undefined; err?: undefined; blank: true };

  const typeWords: Record<string, string> = { string: 'Text', number: 'Number', integer: 'Whole number', boolean: 'Yes/No', auto: 'Auto', json: 'JSON', '': 'Any' };
  // kinds are the types a person may give a column the schema leaves open.
  const kinds: [string, string][] = [
    ['auto', 'Auto'],
    ['string', 'Text'],
    ['number', 'Number'],
    ['boolean', 'Yes/No'],
    ['json', 'JSON'],
    ['choice', 'Choice'],
  ];
  const numberRe = /^-?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/;
  const yes = ['true', 'yes'];
  const no = ['false', 'no'];

  function bounds(from: Value, to: Value): void {
    if (from.minimum !== undefined) to.minimum = from.minimum;
    if (from.maximum !== undefined) to.maximum = from.maximum;
    if (from.exclusive_minimum !== undefined) to.exclusive_minimum = from.exclusive_minimum;
    if (from.exclusive_maximum !== undefined) to.exclusive_maximum = from.exclusive_maximum;
    if (from.min_length !== undefined) to.min_length = from.min_length;
    if (from.max_length !== undefined) to.max_length = from.max_length;
    if (from.pattern) to.pattern = from.pattern;
  }

  export function specOf(f: LooprailFormField): Spec {
    const it: LooprailFormItems = f.items || { type: 'string', enum: f.enum };
    const s: Spec = { type: it.type || 'string' };
    if (it.enum && it.enum.length) s.enum = it.enum;
    bounds(it, s);
    if (it.columns && it.columns.length) s.columns = it.columns;
    if (it.extra) s.extra = it.extra;
    if (f.unique_items) s.unique = true;
    if (typeof f.min_items === 'number') s.min = f.min_items;
    if (typeof f.max_items === 'number') s.max = f.max_items;
    return s;
  }

  // freeColumn is a column of a key the person adds: of the type the schema
  // gives an object item's other keys, else of the type its values have, or
  // Auto when it has none.
  function freeColumn(spec: Spec, name: string, values?: unknown[]): Column {
    if (spec.extra && spec.extra.type) return { ...spec.extra, name, free: true };
    let type = 'auto';
    if (values && values.length) type = ['number', 'boolean', 'string'].find((t) => values.every((x) => typeof x === t && fits(x, { type: t }))) || 'json';
    return { name, type, free: true };
  }

  export function columns(spec: Spec): Column[] {
    if (spec.type === 'object') {
      const cols = (spec.columns || []).map((c) => ({ ...c }));
      if (!cols.length && spec.extra) cols.push(freeColumn(spec, ''));
      return cols;
    }
    const col: Column = { name: '', type: spec.type };
    if (spec.enum) col.enum = spec.enum;
    bounds(spec, col);
    return [col];
  }

  export function typeOf(col: Column): string {
    return col.enum && (col.enum.length || col.free) ? 'Choice' : (typeWords[col.type] ?? col.type);
  }

  // kindOf is the type a person sees a column they may type as.
  function kindOf(col: Column): string {
    return col.enum ? 'choice' : col.type;
  }

  // choices are the values a cell offers in its list.
  function choices(col: Column): string[] {
    if (col.enum && col.enum.length) return col.enum;
    return col.type === 'boolean' ? ['true', 'false'] : [];
  }

  function quoted(v: string): string {
    return JSON.stringify(v);
  }

  function enumWords(values: string[]): string {
    return values.map(quoted).join(', ');
  }

  // Pattern is a schema's pattern compiled for the page, with the choices
  // a backtracking engine makes on it, which shape counts.
  interface Pattern extends Shape {
    re: RegExp;
  }

  // patterns holds each pattern compiled, and null for one only the
  // server checks, with Go's RE2.
  const patterns = new Map<string, Pattern | null>();

  function pattern(p: string): Pattern | null {
    let pt = patterns.get(p);
    if (pt === undefined) {
      const js = asJS(p);
      const s = js === null ? null : shape(js);
      try {
        pt = js === null || s === null ? null : { ...s, re: new RegExp(js, 'u') };
      } catch {
        pt = null;
      }
      patterns.set(p, pt);
    }
    return pt;
  }

  // Shape is what a backtracking engine may try on a pattern: its repeats
  // that leave a choice of count, such as *, + and {2,}, and its |.
  export interface Shape {
    repeats: number;
    bars: number;
  }

  // shape counts the choices of a pattern given as JavaScript, or gives
  // null when a repeat holds a repeat or a |, as ^(a+)+$ and (a|a)*$ do:
  // the browser's engine backtracks through such a pattern in time that
  // grows exponentially with the value, and the page must not hang on an
  // agent's pattern, so only the server, whose RE2 runs in linear time,
  // checks it. Patterns that reach the page compile in RE2, so they hold
  // no backreference and no lookaround.
  export function shape(js: string): Shape | null {
    const open: boolean[] = []; // whether each open group holds a choice
    const s: Shape = { repeats: 0, bars: 0 };
    const mark = (): void => {
      if (open.length) open[open.length - 1] = true;
    };
    for (let i = 0; i < js.length; i++) {
      const ch = js[i];
      let held = false;
      if (ch === '\\') i++;
      else if (ch === '[') {
        if (js[i + 1] === '^') i++;
        for (i++; i < js.length && js[i] !== ']'; i++) if (js[i] === '\\') i++;
      } else if (ch === '(') {
        open.push(false);
        continue;
      } else if (ch === ')') held = open.pop() ?? false;
      else if (ch === '|') {
        s.bars++;
        mark();
        continue;
      }
      const q = quantifier(js, i + 1);
      if (q) {
        if (held) return null;
        if (q.choice) {
          s.repeats++;
          mark();
        }
        i += q.len;
      }
      if (held) mark();
    }
    return s;
  }

  // quantifier reads the quantifier at js[i], if there is one: its length,
  // with a lazy ?, and whether it leaves a choice of count, as {3} does not.
  function quantifier(js: string, i: number): { len: number; choice: boolean } | null {
    let q: { len: number; choice: boolean } | null = null;
    if ('*+?'.indexOf(js[i]) >= 0) q = { len: 1, choice: true };
    else if (js[i] === '{') {
      const m = /^\{(\d+)(,(\d*))?\}/.exec(js.slice(i));
      if (m) q = { len: m[0].length, choice: m[2] !== undefined && m[3] !== m[1] };
    }
    if (q && js[i + q.len] === '?') q.len++;
    return q;
  }

  // valueTries is the most tries the page lets a pattern make on one
  // value, and checkTries the most it lets the patterns make on all the
  // values of one check of the list, which runs on every keystroke. V8
  // spends about 0.5 to 1 ns a try on a laptop, and the 5.4 s that
  // ^(a+)+$ takes on 30 characters is about 5 ns a step: at that slower
  // rate a value costs at most 0.5 ms and a whole check at most 5 ms, however
  // many rows the grid has.
  const valueTries = 1e5;
  const checkTries = 1e6;

  // Budget is the tries the patterns of one check have left.
  export interface Budget {
    tries: number;
  }

  // tries is the most tries the engine makes testing a pattern on a value
  // of n characters, or Infinity above valueTries. With no repeat holding
  // a choice, it tries at most every start, every split of the value among
  // the repeats and every side of each |: (n+1) · C(n+repeats, repeats) ·
  // 2^bars. A value it cannot afford only the server checks, so a long
  // value, a pattern of many repeats or a grid of many rows cannot stall
  // the page either.
  export function tries(s: Shape, n: number): number {
    let t = (n + 1) * Math.pow(2, s.bars);
    for (let k = 1; k <= s.repeats && t <= valueTries; k++) t = (t * (n + k)) / k;
    return t <= valueTries ? t : Infinity;
  }

  // asJS gives an RE2 pattern as a JavaScript one of the same meaning, or
  // null when it holds what the two read differently, so the page never
  // blocks a value the server takes. RE2's . skips only \n, while
  // JavaScript's also skips \r, U+2028 and U+2029; \s and \S differ in the
  // spaces they cover, and \p and \P in the names they know. What else
  // JavaScript reads differently it rejects with the 'u' flag, such as
  // POSIX classes, \A, \z and \Q, so the compile leaves it out.
  export function asJS(p: string): string | null {
    let out = '';
    let inClass = false;
    for (let i = 0; i < p.length; i++) {
      const ch = p[i];
      if (ch === '\\') {
        const next = p[i + 1];
        if (next === undefined || 'sSpP'.indexOf(next) >= 0) return null;
        out += ch + next;
        i++;
      } else if (inClass) {
        if (ch === ']') inClass = false;
        out += ch;
      } else if (ch === '[') {
        inClass = true;
        out += ch;
        if (p[i + 1] === '^') out += p[++i];
      } else out += ch === '.' ? '[^\\n]' : ch;
    }
    return out;
  }

  // parse reads a cell's text as its column's type, and nothing more.
  function parse(text: string, col: Value): Cell {
    const t = text.trim();
    if (!t) return { blank: true };
    switch (col.type) {
      case 'number':
      case 'integer': {
        if (!numberRe.test(t)) return { err: quoted(t) + ' is not a number' };
        const n = Number(t);
        if (!isFinite(n)) return { err: quoted(t) + ' is not a number' };
        if (col.type === 'integer' && !Number.isInteger(n)) return { err: t + ' is not a whole number' };
        return { v: n };
      }
      case 'boolean': {
        const w = t.toLowerCase();
        if (yes.indexOf(w) >= 0) return { v: true };
        if (no.indexOf(w) >= 0) return { v: false };
        return { err: quoted(t) + ' is not yes or no' };
      }
      case 'json': {
        const p = looprail.jsonedit.check(t);
        if (p) return { err: 'is not valid JSON: line ' + p.line + ', column ' + p.col + ': ' + p.msg };
        return { v: JSON.parse(t) as unknown };
      }
      case 'auto':
        if (numberRe.test(t) && isFinite(Number(t))) return { v: Number(t) };
        if (t === 'true' || t === 'false') return { v: t === 'true' };
    }
    return { v: text };
  }

  // rule is what a value breaks of its column's enum and bounds, worded as
  // the server words it, or '' when it keeps them. Its pattern is tested
  // only while the tries it needs fit in what budget has left.
  function rule(v: unknown, col: Value, budget: Budget): string {
    if (typeof v === 'number') {
      if (col.minimum !== undefined && v < col.minimum) return v + ' is below minimum ' + col.minimum;
      if (col.maximum !== undefined && v > col.maximum) return v + ' is above maximum ' + col.maximum;
      if (col.exclusive_minimum !== undefined && v <= col.exclusive_minimum) return v + ' is not above ' + col.exclusive_minimum;
      if (col.exclusive_maximum !== undefined && v >= col.exclusive_maximum) return v + ' is not below ' + col.exclusive_maximum;
    }
    if (typeof v === 'string') {
      if (col.enum && col.enum.length && col.enum.indexOf(v) < 0) return quoted(v) + ' is not one of ' + enumWords(col.enum);
      const n = Array.from(v).length;
      if (col.min_length !== undefined && n < col.min_length) return quoted(v) + ' is ' + n + ' characters, below minLength ' + col.min_length;
      if (col.max_length !== undefined && n > col.max_length) return quoted(v) + ' is ' + n + ' characters, above maxLength ' + col.max_length;
      const pt = col.pattern ? pattern(col.pattern) : null;
      const t = pt ? tries(pt, n) : Infinity;
      if (pt && col.pattern && t <= budget.tries) {
        budget.tries -= t;
        if (!pt.re.test(v)) return quoted(v) + ' does not match pattern ' + quoted(col.pattern);
      }
    }
    return '';
  }

  export function cell(text: string, col: Value, budget: Budget = { tries: valueTries }): Cell {
    const c = parse(text, col);
    if (c.err !== undefined || 'blank' in c) return c;
    const msg = rule(c.v, col, budget);
    return msg ? { err: msg } : c;
  }

  // typeProblem is what is wrong with the type of a value of a column,
  // given as JSON, or '' when it is of it.
  function typeProblem(v: unknown, col: Value): string {
    const shown = JSON.stringify(v);
    switch (col.type) {
      case 'number':
        return typeof v === 'number' ? '' : shown + ' is not a number';
      case 'integer':
        return typeof v === 'number' && Number.isInteger(v) ? '' : shown + ' is not a whole number';
      case 'boolean':
        return typeof v === 'boolean' ? '' : shown + ' is not true or false';
      case 'string':
        return typeof v === 'string' ? '' : shown + ' is not text';
      case 'auto':
        return primitive(v) ? '' : shown + ' is not text, a number or true or false';
    }
    return '';
  }

  function valueProblem(v: unknown, col: Value, budget: Budget): string {
    return typeProblem(v, col) || rule(v, col, budget);
  }

  function isObject(v: unknown): v is Record<string, unknown> {
    return !!v && typeof v === 'object' && !Array.isArray(v);
  }

  // canon is a value as JSON with its keys sorted, so equal items compare
  // equal.
  function canon(v: unknown): string {
    if (Array.isArray(v)) return '[' + v.map(canon).join(',') + ']';
    if (isObject(v))
      return (
        '{' +
        Object.keys(v)
          .sort()
          .map((k) => JSON.stringify(k) + ':' + canon(v[k]))
          .join(',') +
        '}'
      );
    return JSON.stringify(v);
  }

  // listProblems adds what is wrong with the list as a whole, its items at
  // the rows rowOf names: an item repeated under uniqueItems, and too few
  // or too many items.
  function listProblems(spec: Spec, items: unknown[], rowOf: number[], problems: Problem[]): void {
    if (spec.unique) {
      const seen = new Map<string, number>();
      items.forEach((v, i) => {
        const k = canon(v);
        const at = seen.get(k);
        if (at === undefined) seen.set(k, i);
        else problems.push({ row: rowOf[i], col: -1, msg: 'repeats item ' + (rowOf[at] + 1) + ': the items must be unique' });
      });
    }
    const n = items.length;
    if (n > 0 && spec.min !== undefined && n < spec.min) problems.push({ row: -1, col: -1, msg: 'needs at least ' + spec.min + (spec.min === 1 ? ' item' : ' items') + ', and has ' + n });
    if (spec.max !== undefined && n > spec.max) problems.push({ row: -1, col: -1, msg: 'takes at most ' + spec.max + (spec.max === 1 ? ' item' : ' items') + ', and has ' + n });
  }

  // keyProblems adds what is wrong with the keys of the columns the person
  // added: one left blank while its column holds a value, and one repeated.
  function keyProblems(cols: Column[], rows: string[][], problems: Problem[]): void {
    cols.forEach((col, c) => {
      if (!col.free) return;
      if (!col.name.trim()) {
        if (rows.some((r) => (r[c] || '').trim())) problems.push({ row: -1, col: c, msg: 'needs a key' });
        return;
      }
      const at = cols.findIndex((k) => k.name === col.name);
      if (at !== c) problems.push({ row: -1, col: c, msg: 'repeats the key ' + quoted(col.name) + ' of column ' + (at + 1) });
    });
  }

  function blankRow(row: string[]): boolean {
    return row.every((t) => !t.trim());
  }

  export function read(spec: Spec, rows: string[][], cols: Column[] = columns(spec)): Result {
    const problems: Problem[] = [];
    const items: unknown[] = [];
    const rowOf: number[] = [];
    const budget: Budget = { tries: checkTries };
    if (spec.type === 'object') keyProblems(cols, rows, problems);
    rows.forEach((row, r) => {
      if (blankRow(row)) return;
      if (spec.type !== 'object') {
        const c = cell(row[0] || '', cols[0], budget);
        if (c.err !== undefined) problems.push({ row: r, col: 0, msg: c.err });
        items.push(c.err !== undefined ? row[0] : c.v);
        rowOf.push(r);
        return;
      }
      const item: Record<string, unknown> = {};
      cols.forEach((col, i) => {
        if (col.free && !col.name.trim()) return;
        const c = cell(row[i] || '', col, budget);
        if (c.err !== undefined) problems.push({ row: r, col: i, msg: c.err });
        else if (c.v !== undefined) item[col.name] = c.v;
        else if (col.required) problems.push({ row: r, col: i, msg: 'needs ' + (col.title || col.name) });
      });
      items.push(item);
      rowOf.push(r);
    });
    listProblems(spec, items, rowOf, problems);
    return { value: items.length ? items : undefined, problems };
  }

  export function checkList(spec: Spec, v: unknown): Problem[] {
    if (!Array.isArray(v)) return [{ row: -1, col: -1, msg: 'must be a list, in [ ]' }];
    const cols = spec.type === 'object' ? spec.columns || [] : columns(spec);
    const problems: Problem[] = [];
    const budget: Budget = { tries: checkTries };
    v.forEach((item, r) => {
      if (spec.type !== 'object') {
        const msg = valueProblem(item, cols[0], budget);
        if (msg) problems.push({ row: r, col: 0, msg });
        return;
      }
      if (!isObject(item)) {
        problems.push({ row: r, col: -1, msg: JSON.stringify(item) + ' is not an object' });
        return;
      }
      for (const k of Object.keys(item)) {
        if (cols.some((c) => c.name === k)) continue;
        if (!spec.extra) {
          problems.push({ row: r, col: -1, msg: 'has ' + quoted(k) + ', which is not one of its properties' });
          continue;
        }
        const msg = valueProblem(item[k], spec.extra, budget);
        if (msg) problems.push({ row: r, col: -1, msg: quoted(k) + ': ' + msg });
      }
      cols.forEach((col, i) => {
        if (!(col.name in item)) {
          if (col.required) problems.push({ row: r, col: i, msg: 'needs ' + (col.title || col.name) });
          return;
        }
        const msg = valueProblem(item[col.name], col, budget);
        if (msg) problems.push({ row: r, col: i, msg });
      });
    });
    listProblems(
      spec,
      v,
      v.map((_, i) => i),
      problems,
    );
    return problems;
  }

  // text is a value as a cell of its column shows it, '' for none.
  function text(v: unknown, col: Value): string {
    if (v === undefined) return '';
    if (col.type === 'json') return JSON.stringify(v);
    if (v === null) return '';
    if (typeof v === 'string') return v;
    if (typeof v === 'number' || typeof v === 'boolean') return String(v);
    return JSON.stringify(v);
  }

  function primitive(v: unknown): boolean {
    return typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean';
  }

  // fits reports a value a cell of the column shows and reads back as it
  // is, whether it keeps the column's enum and bounds or not.
  function fits(v: unknown, col: Value): boolean {
    const c = parse(text(v, col), col);
    return c.err === undefined && !('blank' in c) && canon(c.v) === canon(v);
  }

  export function layout(spec: Spec, v: unknown, prev?: Column[]): Layout | null {
    const kept = (prev || []).filter((c) => c.free).map((c) => ({ ...c }));
    if (v === undefined || v === null) {
      const cols = columns(spec);
      if (kept.length) return { cols: cols.filter((c) => !c.free).concat(kept), rows: [] };
      return { cols, rows: [] };
    }
    if (!Array.isArray(v)) return null;
    if (spec.type !== 'object') {
      const col = columns(spec)[0];
      if (!v.every((item) => fits(item, col))) return null;
      return { cols: [col], rows: v.map((item) => [text(item, col)]) };
    }
    if (!v.every(isObject)) return null;
    const items = v as Record<string, unknown>[];
    const cols = (spec.columns || []).map((c) => ({ ...c }));
    // The keys no property names, in the order they first appear.
    const keys: string[] = [];
    for (const item of items) for (const k of Object.keys(item)) if (!cols.some((c) => c.name === k) && keys.indexOf(k) < 0) keys.push(k);
    if (keys.length && !spec.extra) return null;
    for (const k of keys) {
      const values = items.filter((item) => k in item).map((item) => item[k]);
      const was = kept.find((c) => c.name === k);
      cols.push(was && values.every((x) => fits(x, was)) ? was : freeColumn(spec, k, values));
    }
    // The columns the person added and left empty stay.
    for (const c of kept) if (!cols.some((k) => k.name === c.name)) cols.push(c);
    if (!cols.length) cols.push(freeColumn(spec, ''));
    const rows: string[][] = [];
    for (const item of items) {
      if (cols.some((c) => c.name in item && !fits(item[c.name], c))) return null;
      rows.push(cols.map((c) => (c.name in item ? text(item[c.name], c) : '')));
    }
    return { cols, rows };
  }

  export function pasted(t: string): string[][] {
    const lines = t.replace(/\r\n?/g, '\n').split('\n');
    while (lines.length && !lines[lines.length - 1].trim()) lines.pop();
    return lines.map((l) => l.split('\t'));
  }

  // placed reads where a message of the server's says the problem is: an
  // item, from 0, and a key of it, as in [2].port: …, with the rest of the
  // message.
  export function placed(msg: string): { item: number; prop: string; msg: string } | null {
    const m = /^\[(\d+)\](?:\.([^:\s]+))?: (.*)$/s.exec(msg);
    return m ? { item: Number(m[1]), prop: m[2] || '', msg: m[3] } : null;
  }

  // The grid drawn.

  let seq = 0;

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  function btn(words: string, cls: string): HTMLButtonElement {
    const b = el('button', 'btn ' + cls, words);
    b.type = 'button';
    return b;
  }

  // scroller is the box that clips e as it scrolls, or null for the view.
  function scroller(e: HTMLElement): HTMLElement | null {
    for (let p = e.parentElement; p; p = p.parentElement) {
      const o = getComputedStyle(p).overflowY;
      if (o === 'auto' || o === 'scroll' || o === 'hidden') return p;
    }
    return null;
  }

  export function make(spec: Spec, value: unknown, labelId: string): Grid {
    const id = 'lrg-' + ++seq;
    const root = el('div', 'lrg');
    const wrap = el('div', 'lrg-wrap');
    const table = el('table', 'lrg-table');
    const head = el('thead');
    const body = el('tbody');
    const tools = el('div', 'lrg-tools');
    const add = btn('+ Add item', 'lrg-addrow');
    const addCol = spec.type === 'object' && spec.extra ? btn('+ Add column', 'lrg-addcol') : null;
    const fromList = spec.type === 'string' && spec.enum && spec.enum.length ? btn('+ Add from list', 'lrg-addlist') : null;
    const mode = btn('Edit as JSON', 'lrg-mode');
    const picker = el('div', 'lrg-picker');
    const pop = el('ul', 'lrg-pop');
    const problemsList = el('ul', 'lrg-problems');
    const out = el('div', 'lrg-out');
    const outHead = el('p', 'lrg-outhead', 'JSON');
    const outCode = el('pre', 'lrg-outcode');
    const hint = el(
      'p',
      'lrg-hint',
      'Arrows move, Enter moves down and adds an item, Delete on a selected cell removes its item, and a block pasted from a spreadsheet adds many.' +
        (addCol ? ' Add column adds a key; Auto reads each cell’s type from what is typed, and Alt+Down opens a JSON cell in the editor.' : ''),
    );
    const note = el('p', 'lrg-note');
    note.setAttribute('role', 'status');
    let cols: Column[] = columns(spec);
    let rows: string[][] = [];
    let editor: looprail.jsonedit.Editor | null = null;
    let cellPanel: HTMLElement | null = null;
    let server: Problem[] = [];
    let open: { input: HTMLInputElement; col: Column; at: number; items: string[] } | null = null;

    root.setAttribute('role', 'group');
    root.setAttribute('aria-labelledby', labelId);
    root.id = id;
    table.setAttribute('role', 'grid');
    table.setAttribute('aria-labelledby', labelId);
    pop.id = id + '-pop';
    pop.setAttribute('role', 'listbox');
    pop.hidden = true;
    picker.hidden = true;
    problemsList.hidden = true;
    out.setAttribute('aria-label', 'The list as JSON');

    table.append(head, body);
    wrap.append(table);
    tools.append(add);
    if (addCol) tools.append(addCol);
    if (fromList) tools.append(fromList);
    tools.append(mode);
    out.append(outHead, outCode);
    root.append(wrap, pop, tools, picker, note, problemsList, out, hint);

    const blank = (): string[] => cols.map(() => '');

    const inputAt = (r: number, c: number): HTMLInputElement | null => body.querySelector<HTMLInputElement>('input[data-r="' + r + '"][data-c="' + c + '"]');
    const keyAt = (c: number): HTMLInputElement | null => head.querySelector<HTMLInputElement>('.lrg-key[data-c="' + c + '"]');

    // settable reports a column whose type the person sets: a key they
    // added, whose values the schema leaves open.
    const settable = (col: Column): boolean => !!col.free && !!spec.extra && !spec.extra.type;

    function where(input: HTMLElement): [number, number] {
      return [Number(input.dataset.r), Number(input.dataset.c)];
    }

    function colName(c: number): string {
      const col = cols[c];
      return col ? col.title || col.name : '';
    }

    function cellLabel(r: number, c: number): string {
      const name = colName(c);
      return 'Item ' + (r + 1) + (name ? ', ' + name : '');
    }

    function drawHead(): void {
      const tr = el('tr');
      tr.append(el('th', 'lrg-n', '#'));
      cols.forEach((col, c) => {
        const th = el('th', 'lrg-th');
        th.scope = 'col';
        const n = String(c + 1);
        if (col.free) {
          const key = el('input', 'lrg-key');
          key.type = 'text';
          key.value = col.name;
          key.placeholder = 'key';
          key.dataset.c = String(c);
          key.autocomplete = 'off';
          key.spellcheck = false;
          key.setAttribute('aria-label', 'Key of column ' + n);
          th.append(key);
        } else if (col.name) th.append(el('span', 'lrg-cname', col.title || col.name));
        if (settable(col)) {
          const sel = el('select', 'lrg-type');
          sel.dataset.c = String(c);
          sel.setAttribute('aria-label', 'Type of column ' + n);
          for (const [k, words] of kinds) {
            const o = el('option', '', words);
            o.value = k;
            sel.append(o);
          }
          sel.value = kindOf(col);
          th.append(sel);
          if (col.enum) {
            const vals = el('input', 'lrg-vals');
            vals.type = 'text';
            vals.value = col.enum.join(', ');
            vals.placeholder = 'allowed values: a, b';
            vals.dataset.c = String(c);
            vals.autocomplete = 'off';
            vals.spellcheck = false;
            vals.setAttribute('aria-label', 'Allowed values of column ' + n + ', separated by commas');
            th.append(vals);
          }
        } else th.append(el('span', 'lrg-ctype', typeOf(col)));
        if (col.required) th.append(el('span', 'lrg-creq', 'required'));
        if (col.free) {
          const del = btn('×', 'lrg-delcol');
          del.dataset.c = String(c);
          del.setAttribute('aria-label', 'Remove column ' + n);
          th.append(del);
        }
        tr.append(th);
      });
      const actTh = el('th', 'lrg-act');
      actTh.append(el('span', 'lrg-sr', 'Remove'));
      tr.append(actTh);
      head.replaceChildren(tr);
    }

    // dress gives a cell the keyboard and the role of its column's type.
    function dress(input: HTMLInputElement, col: Column): void {
      input.inputMode = col.type === 'number' ? 'decimal' : col.type === 'integer' ? 'numeric' : 'text';
      const choice = choices(col).length > 0;
      if (choice) {
        input.setAttribute('role', 'combobox');
        input.setAttribute('aria-autocomplete', 'list');
        if (!input.hasAttribute('aria-expanded')) input.setAttribute('aria-expanded', 'false');
        input.setAttribute('aria-controls', pop.id);
      } else {
        for (const a of ['role', 'aria-autocomplete', 'aria-expanded', 'aria-controls']) input.removeAttribute(a);
      }
      input.parentElement?.classList.toggle('lrg-choice', choice);
    }

    function drawRows(): void {
      closePop();
      closeCell();
      drawHead();
      if (!rows.length) rows.push(blank());
      const trs: HTMLElement[] = [];
      rows.forEach((row, r) => {
        const tr = el('tr');
        const n = el('th', 'lrg-n', String(r + 1));
        n.scope = 'row';
        tr.append(n);
        cols.forEach((col, c) => {
          const td = el('td', 'lrg-cell');
          const input = el('input', 'lrg-in');
          input.type = 'text';
          input.value = row[c] || '';
          input.dataset.r = String(r);
          input.dataset.c = String(c);
          input.setAttribute('aria-label', cellLabel(r, c));
          input.autocomplete = 'off';
          input.spellcheck = false;
          td.append(input);
          if (col.type === 'json') {
            td.classList.add('lrg-jsoncell');
            input.setAttribute('aria-keyshortcuts', 'Alt+ArrowDown');
            const edit = btn('{ }', 'lrg-jsonbtn');
            edit.tabIndex = -1;
            edit.dataset.r = String(r);
            edit.dataset.c = String(c);
            edit.setAttribute('aria-label', 'Edit ' + cellLabel(r, c) + ' as JSON');
            td.append(edit);
          }
          tr.append(td);
        });
        const act = el('td', 'lrg-act');
        const del = btn('×', 'lrg-del');
        del.dataset.r = String(r);
        del.setAttribute('aria-label', 'Remove item ' + (r + 1));
        act.append(del);
        tr.append(act);
        trs.push(tr);
      });
      body.replaceChildren(...trs);
      paint();
    }

    function result(): Result {
      if (editor) {
        const t = editor.area.value;
        if (!t.trim()) return { value: undefined, problems: [] };
        const p = editor.problem();
        if (p) return { value: undefined, problems: [{ row: -1, col: -1, msg: 'is not valid JSON: line ' + p.line + ', column ' + p.col + ': ' + p.msg }] };
        const v = JSON.parse(t) as unknown;
        const problems = checkList(spec, v);
        return { value: Array.isArray(v) && v.length ? v : undefined, problems };
      }
      return read(spec, rows, cols);
    }

    function problemWords(p: Problem): string {
      if (p.row < 0 && p.col < 0) return 'The list ' + p.msg;
      if (p.row < 0) return 'Column ' + (p.col + 1) + (cols[p.col] && cols[p.col].name ? ' (' + cols[p.col].name + ')' : '') + ': ' + p.msg;
      const name = !editor && p.col >= 0 ? colName(p.col) : '';
      return 'Item ' + (p.row + 1) + (name ? ', ' + name : '') + ': ' + p.msg;
    }

    function flag(t: HTMLInputElement | null, p: Problem, li: HTMLElement): void {
      if (!t) return;
      t.setAttribute('aria-invalid', 'true');
      t.title = p.msg;
      const d = t.getAttribute('aria-describedby');
      t.setAttribute('aria-describedby', (d ? d + ' ' : '') + li.id);
    }

    // paint flags each problem on its cell, its row or its column's key,
    // and lists them, and shows the list's JSON.
    function paint(): void {
      const res = result();
      const all = res.problems.concat(server);
      root.querySelectorAll('.lrg-in, .lrg-key').forEach((i) => {
        i.removeAttribute('aria-invalid');
        i.removeAttribute('title');
        i.removeAttribute('aria-describedby');
      });
      body.querySelectorAll<HTMLInputElement>('.lrg-in').forEach((i) => {
        const col = cols[Number(i.dataset.c)];
        if (col) dress(i, col);
      });
      body.querySelectorAll('tr.is-bad').forEach((tr) => tr.classList.remove('is-bad'));
      const items: HTMLElement[] = [];
      all.forEach((p, i) => {
        const li = el('li', '', problemWords(p));
        li.id = id + '-p' + i;
        items.push(li);
        if (editor) return;
        if (p.row < 0) {
          if (p.col >= 0) flag(keyAt(p.col), p, li);
          return;
        }
        const targets = p.col >= 0 ? [inputAt(p.row, p.col)] : cols.map((_, c) => inputAt(p.row, c));
        for (const t of targets) flag(t, p, li);
        if (p.col < 0) inputAt(p.row, 0)?.closest('tr')?.classList.add('is-bad');
      });
      problemsList.replaceChildren(...items);
      problemsList.hidden = !items.length;
      root.classList.toggle('is-bad', items.length > 0);
      if (editor) {
        out.hidden = true;
        return;
      }
      out.hidden = false;
      const shown = res.value === undefined ? '[]' : JSON.stringify(res.value);
      looprail.jsonedit.paint(outCode, shown);
    }

    function changed(): void {
      server = [];
      paint();
      root.dispatchEvent(new Event('input', { bubbles: true }));
    }

    function focusCell(r: number, c: number, select: boolean): void {
      const input = inputAt(r, c);
      if (!input) return;
      input.focus();
      if (select) input.select();
    }

    function addRow(after: number, focusCol: number): void {
      rows.splice(after + 1, 0, blank());
      drawRows();
      focusCell(after + 1, focusCol, true);
      changed();
    }

    function removeRow(r: number, focusCol: number): void {
      rows.splice(r, 1);
      drawRows();
      focusCell(Math.min(r, rows.length - 1), focusCol, true);
      changed();
    }

    // The columns the person adds.

    function addColumn(): void {
      cols.push(freeColumn(spec, ''));
      rows.forEach((row) => row.push(''));
      drawRows();
      keyAt(cols.length - 1)?.focus();
      say('Added column ' + cols.length + ': name its key.');
      changed();
    }

    function removeColumn(c: number): void {
      const name = cols[c].name;
      cols.splice(c, 1);
      rows.forEach((row) => row.splice(c, 1));
      if (!cols.length) {
        cols.push(freeColumn(spec, ''));
        rows = rows.map(() => ['']);
      }
      drawRows();
      (keyAt(Math.min(c, cols.length - 1)) || inputAt(0, 0))?.focus();
      say('Removed column ' + (c + 1) + (name ? ' (' + name + ').' : '.'));
      changed();
    }

    // setKind gives column c the type kind; Choice starts with the values
    // the column holds.
    function setKind(c: number, kind: string): void {
      const col = cols[c];
      if (kind === 'choice') {
        const seen: string[] = [];
        for (const row of rows) {
          const t = (row[c] || '').trim();
          if (t && seen.indexOf(t) < 0) seen.push(t);
        }
        col.type = 'string';
        col.enum = seen;
      } else {
        col.type = kind;
        delete col.enum;
      }
      drawRows();
      head.querySelector<HTMLSelectElement>('.lrg-type[data-c="' + c + '"]')?.focus();
      say('Column ' + (c + 1) + ' is now ' + typeOf(col) + '.');
      changed();
    }

    head.addEventListener('input', (e) => {
      const t = e.target;
      if (!(t instanceof HTMLInputElement)) return;
      const col = cols[Number(t.dataset.c)];
      if (!col) return;
      if (t.classList.contains('lrg-key')) col.name = t.value;
      else if (t.classList.contains('lrg-vals'))
        col.enum = t.value
          .split(',')
          .map((v) => v.trim())
          .filter((v, i, all) => v && all.indexOf(v) === i);
      else return;
      changed();
    });

    head.addEventListener('change', (e) => {
      const t = e.target;
      if (t instanceof HTMLSelectElement && t.classList.contains('lrg-type')) setKind(Number(t.dataset.c), t.value);
    });

    head.addEventListener('click', (e) => {
      const del = e.target instanceof Element ? e.target.closest<HTMLButtonElement>('.lrg-delcol') : null;
      if (del) {
        e.preventDefault();
        removeColumn(Number(del.dataset.c));
      }
    });

    head.addEventListener('keydown', (e) => {
      const t = e.target;
      if (!(t instanceof HTMLInputElement) || !t.classList.contains('lrg-key') || e.isComposing) return;
      if (e.key === 'ArrowDown' || (e.key === 'Enter' && !e.ctrlKey && !e.metaKey)) {
        e.preventDefault();
        e.stopPropagation();
        focusCell(0, Number(t.dataset.c), true);
      }
    });

    // The editor of a JSON cell.

    function closeCell(): void {
      if (!cellPanel) return;
      cellPanel.remove();
      cellPanel = null;
    }

    function openCell(r: number, c: number): void {
      closePop();
      closeCell();
      const words = cellLabel(r, c);
      const panel = el('div', 'lrg-celled');
      const title = el('p', 'lrg-celltitle', words + ' as JSON');
      title.id = id + '-cell';
      panel.setAttribute('role', 'group');
      panel.setAttribute('aria-labelledby', title.id);
      const was = rows[r][c] || '';
      const ed = looprail.jsonedit.make(was.trim() ? (looprail.jsonedit.format(was) ?? was) : '', words);
      ed.area.setAttribute('aria-labelledby', title.id);
      const acts = el('div', 'lrg-pickacts');
      const ok = btn('Done', 'primary lrg-cellok');
      const cancel = btn('Cancel', 'lrg-cellno');
      acts.append(ok, cancel);
      panel.append(title, ed.root, acts);
      const sync = (): void => {
        ok.disabled = !!ed.problem();
      };
      const done = (): void => {
        const t = ed.area.value.trim();
        if (t && ed.problem()) return;
        rows[r][c] = t ? JSON.stringify(JSON.parse(t)) : '';
        closeCell();
        drawRows();
        focusCell(r, c, true);
        changed();
      };
      const leave = (): void => {
        closeCell();
        focusCell(r, c, true);
      };
      ed.area.addEventListener('input', (e) => {
        // The cell changes only on Done.
        e.stopPropagation();
        sync();
      });
      ok.addEventListener('click', done);
      cancel.addEventListener('click', leave);
      panel.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') {
          e.preventDefault();
          e.stopPropagation();
          leave();
        } else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
          e.preventDefault();
          e.stopPropagation();
          done();
        }
      });
      cellPanel = panel;
      wrap.after(panel);
      sync();
      ed.area.focus();
    }

    // The list of a Choice or Yes/No cell.

    function closePop(): void {
      if (!open) return;
      open.input.setAttribute('aria-expanded', 'false');
      open.input.removeAttribute('aria-activedescendant');
      open = null;
      pop.hidden = true;
      pop.replaceChildren();
    }

    function showActive(): void {
      if (!open) return;
      const opts = Array.from(pop.children) as HTMLElement[];
      opts.forEach((o, i) => o.setAttribute('aria-selected', i === open?.at ? 'true' : 'false'));
      const active = opts[open.at];
      if (active) {
        open.input.setAttribute('aria-activedescendant', active.id);
        active.scrollIntoView({ block: 'nearest' });
      } else open.input.removeAttribute('aria-activedescendant');
    }

    function openPop(input: HTMLInputElement, all: boolean): void {
      const [, c] = where(input);
      const col = cols[c];
      const values = choices(col);
      if (!values.length) return;
      const typed = input.value.trim().toLowerCase();
      const items = all || !typed ? values : values.filter((v) => v.toLowerCase().indexOf(typed) >= 0);
      if (!items.length) {
        closePop();
        return;
      }
      open = { input, col, at: Math.max(0, items.indexOf(input.value)), items };
      pop.replaceChildren(
        ...items.map((v, i) => {
          const li = el('li', 'lrg-opt', v);
          li.id = pop.id + '-' + i;
          li.setAttribute('role', 'option');
          li.dataset.value = v;
          return li;
        }),
      );
      pop.hidden = false;
      input.setAttribute('aria-expanded', 'true');
      place(input);
      showActive();
    }

    // place puts the list under its cell, or above it when there is more
    // room above in the box that clips the modal's body.
    function place(input: HTMLInputElement): void {
      const cellBox = input.getBoundingClientRect();
      const rootBox = root.getBoundingClientRect();
      const clip = scroller(root);
      const bottom = clip ? Math.min(clip.getBoundingClientRect().bottom, window.innerHeight) : window.innerHeight;
      const top = clip ? Math.max(clip.getBoundingClientRect().top, 0) : 0;
      const height = Math.min(pop.scrollHeight, 192);
      const below = bottom - cellBox.bottom;
      const above = cellBox.top - top;
      const up = below < height && above > below;
      pop.classList.toggle('is-up', up);
      pop.style.left = cellBox.left - rootBox.left + 'px';
      pop.style.minWidth = cellBox.width + 'px';
      pop.style.top = (up ? cellBox.top - rootBox.top - height - 2 : cellBox.bottom - rootBox.top + 2) + 'px';
      pop.style.maxHeight = Math.max(Math.min(up ? above : below, 192) - 4, 64) + 'px';
    }

    function pick(value: string): void {
      if (!open) return;
      const input = open.input;
      const [r, c] = where(input);
      input.value = value;
      rows[r][c] = value;
      closePop();
      input.focus();
      input.select();
      changed();
    }

    pop.addEventListener('mousedown', (e) => {
      // A click on the list keeps focus in the cell.
      e.preventDefault();
      const li = e.target instanceof Element ? e.target.closest<HTMLElement>('.lrg-opt') : null;
      if (li && li.dataset.value !== undefined) pick(li.dataset.value);
    });

    // Typing, keys and paste in a cell.

    body.addEventListener('input', (e) => {
      const input = e.target;
      if (!(input instanceof HTMLInputElement)) return;
      const [r, c] = where(input);
      rows[r][c] = input.value;
      if (choices(cols[c]).length) openPop(input, false);
      changed();
    });

    body.addEventListener('focusout', (e) => {
      if (open && e.target === open.input) closePop();
    });

    body.addEventListener('click', (e) => {
      const t = e.target instanceof Element ? e.target : null;
      const del = t ? t.closest<HTMLButtonElement>('.lrg-del') : null;
      if (del) {
        e.preventDefault();
        removeRow(Number(del.dataset.r), 0);
        return;
      }
      const json = t ? t.closest<HTMLButtonElement>('.lrg-jsonbtn') : null;
      if (json) {
        e.preventDefault();
        const [r, c] = where(json);
        openCell(r, c);
        return;
      }
      if (t instanceof HTMLInputElement && t.classList.contains('lrg-in') && !open && choices(cols[where(t)[1]]).length) openPop(t, true);
    });

    function atStart(i: HTMLInputElement): boolean {
      return (i.selectionStart === 0 && i.selectionEnd === 0) || whole(i);
    }

    function atEnd(i: HTMLInputElement): boolean {
      const n = i.value.length;
      return (i.selectionStart === n && i.selectionEnd === n) || whole(i);
    }

    function whole(i: HTMLInputElement): boolean {
      return i.value.length > 0 && i.selectionStart === 0 && i.selectionEnd === i.value.length;
    }

    body.addEventListener('keydown', (e) => {
      const input = e.target;
      if (!(input instanceof HTMLInputElement) || !input.classList.contains('lrg-in') || e.isComposing) return;
      const [r, c] = where(input);
      const mod = e.ctrlKey || e.metaKey;
      const stop = (): void => {
        e.preventDefault();
        e.stopPropagation();
      };
      if (open && open.input === input) {
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
          stop();
          const n = open.items.length;
          open.at = (open.at + (e.key === 'ArrowDown' ? 1 : n - 1)) % n;
          showActive();
          return;
        }
        if (e.key === 'Enter' && !mod) {
          stop();
          pick(open.items[open.at]);
          return;
        }
        if (e.key === 'Escape') {
          stop();
          closePop();
          return;
        }
        if (e.key === 'Tab') closePop();
      }
      if (mod) return;
      if (e.key === 'ArrowDown' && e.altKey && cols[c].type === 'json') {
        stop();
        openCell(r, c);
      } else if (e.key === 'ArrowDown' && e.altKey && choices(cols[c]).length) {
        stop();
        openPop(input, true);
      } else if (e.key === 'ArrowDown' && r < rows.length - 1) {
        stop();
        focusCell(r + 1, c, true);
      } else if (e.key === 'ArrowUp' && r > 0) {
        stop();
        focusCell(r - 1, c, true);
      } else if (e.key === 'ArrowUp' && keyAt(c)) {
        stop();
        keyAt(c)?.focus();
      } else if (e.key === 'ArrowLeft' && c > 0 && atStart(input)) {
        stop();
        focusCell(r, c - 1, true);
      } else if (e.key === 'ArrowRight' && c < cols.length - 1 && atEnd(input)) {
        stop();
        focusCell(r, c + 1, true);
      } else if (e.key === 'Enter' && !e.altKey && !e.shiftKey) {
        stop();
        if (r < rows.length - 1) focusCell(r + 1, c, true);
        else if (!blankRow(rows[r])) addRow(r, c);
      } else if (e.key === 'Delete' && (whole(input) || (!input.value && blankRow(rows[r])))) {
        // Delete removes the item when the cell's text is selected, or in
        // an empty cell of an item that holds nothing else; in an empty
        // cell beside other values it does nothing, so no data is lost.
        stop();
        if (rows.length === 1) {
          rows[0] = blank();
          drawRows();
          focusCell(0, c, true);
          changed();
        } else removeRow(r, c);
      }
    });

    body.addEventListener('paste', (e) => {
      const input = e.target;
      if (!(input instanceof HTMLInputElement) || !e.clipboardData) return;
      const t = e.clipboardData.getData('text/plain');
      if (!/[\t\n]/.test(t.replace(/\r?\n$/, ''))) return;
      e.preventDefault();
      const [r, c] = where(input);
      let block = pasted(t);
      if (spec.type !== 'object') block = ([] as string[][]).concat(...block.map((row) => row.map((x) => [x])));
      block.forEach((cells, i) => {
        const at = r + i;
        while (rows.length <= at) rows.push(blank());
        cells.forEach((x, j) => {
          if (c + j < cols.length) rows[at][c + j] = x.trim();
        });
      });
      drawRows();
      focusCell(Math.min(r + block.length - 1, rows.length - 1), c, true);
      say('Pasted ' + block.length + (block.length === 1 ? ' row.' : ' rows.'));
      changed();
    });

    function say(words: string): void {
      note.textContent = words;
    }

    // The tools under the grid.

    add.addEventListener('click', () => {
      const last = rows.length - 1;
      if (blankRow(rows[last])) focusCell(last, 0, true);
      else addRow(last, 0);
    });

    addCol?.addEventListener('click', addColumn);

    function drawPicker(): void {
      const values = spec.enum || [];
      const have = new Set(read(spec, rows, cols).value || []);
      const set = el('fieldset', 'lrg-pickset');
      set.append(el('legend', '', 'Add from the allowed values'));
      values.forEach((v, i) => {
        const lab = el('label', 'lra-opt');
        const box = el('input');
        box.type = 'checkbox';
        box.value = v;
        box.id = id + '-pick-' + i;
        box.disabled = !!spec.unique && have.has(v);
        lab.htmlFor = box.id;
        lab.append(box, el('span', 'lra-olabel', v));
        set.append(lab);
      });
      const acts = el('div', 'lrg-pickacts');
      const ok = btn('Add the ticked', 'primary lrg-pickok');
      const cancel = btn('Cancel', 'lrg-pickno');
      acts.append(ok, cancel);
      picker.replaceChildren(set, acts);
      ok.addEventListener('click', () => {
        const ticked = Array.from(set.querySelectorAll<HTMLInputElement>('input:checked')).map((b) => b.value);
        rows = rows.filter((row) => !blankRow(row)).concat(ticked.map((v) => [v]));
        closePicker();
        drawRows();
        say(ticked.length ? 'Added ' + ticked.length + (ticked.length === 1 ? ' item.' : ' items.') : 'Added nothing.');
        changed();
        focusCell(rows.length - 1, 0, false);
      });
      cancel.addEventListener('click', () => {
        closePicker();
        fromList?.focus();
      });
      picker.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') {
          e.preventDefault();
          e.stopPropagation();
          closePicker();
          fromList?.focus();
        }
      });
    }

    function closePicker(): void {
      picker.hidden = true;
      picker.replaceChildren();
      fromList?.setAttribute('aria-expanded', 'false');
    }

    if (fromList) {
      fromList.setAttribute('aria-expanded', 'false');
      fromList.addEventListener('click', () => {
        if (!picker.hidden) {
          closePicker();
          return;
        }
        drawPicker();
        picker.hidden = false;
        fromList.setAttribute('aria-expanded', 'true');
        picker.querySelector<HTMLInputElement>('input:not([disabled])')?.focus();
      });
    }

    function toJSON(text: string): looprail.jsonedit.Editor {
      closePicker();
      closePop();
      closeCell();
      const ed = looprail.jsonedit.make(text, 'the list as JSON');
      ed.area.setAttribute('aria-labelledby', labelId);
      ed.area.classList.add('lrg-json');
      ed.area.addEventListener('input', changed);
      editor = ed;
      wrap.hidden = true;
      add.hidden = true;
      if (addCol) addCol.hidden = true;
      if (fromList) fromList.hidden = true;
      hint.hidden = true;
      wrap.after(ed.root);
      mode.textContent = 'Edit as a grid';
      paint();
      return ed;
    }

    // showGrid leaves the JSON editor for the grid of back.
    function showGrid(back: Layout): void {
      if (editor) editor.root.remove();
      editor = null;
      cols = back.cols;
      rows = back.rows;
      wrap.hidden = false;
      add.hidden = false;
      if (addCol) addCol.hidden = false;
      if (fromList) fromList.hidden = false;
      hint.hidden = false;
      mode.textContent = 'Edit as JSON';
      drawRows();
    }

    function toGrid(): boolean {
      if (!editor) return true;
      const t = editor.area.value;
      let back: Layout | null = layout(spec, undefined, cols);
      if (t.trim()) {
        if (editor.problem()) {
          say('Fix the JSON first: the grid shows only a valid list.');
          return false;
        }
        back = layout(spec, JSON.parse(t), cols);
        if (!back) {
          say('The grid cannot show this JSON: keep editing it as JSON.');
          return false;
        }
      }
      if (back) showGrid(back);
      return true;
    }

    mode.addEventListener('click', () => {
      say('');
      if (editor) {
        if (toGrid()) {
          focusCell(0, 0, true);
          changed();
        }
        return;
      }
      const res = read(spec, rows, cols);
      const shown = res.value === undefined ? '' : JSON.stringify(res.value, null, 2);
      toJSON(shown).area.focus();
      changed();
    });

    const start = layout(spec, value);
    if (start) {
      cols = start.cols;
      rows = start.rows;
      drawRows();
    } else {
      rows = [];
      drawRows();
      toJSON(JSON.stringify(value, null, 2));
    }

    return {
      root,
      result,
      state: () => ({ cols: cols.map((c) => ({ ...c, enum: c.enum && c.enum.slice() })), rows: rows.map((r) => r.slice()), json: editor ? editor.area.value : null }),
      restore: (s: State) => {
        if (s.cols && s.cols.length) cols = s.cols.map((c) => ({ ...c }));
        if (s.json !== null) {
          if (editor) editor.area.value = s.json;
          else {
            rows = [];
            drawRows();
            toJSON(s.json);
          }
        } else showGrid({ cols, rows: s.rows.map((r) => cols.map((_, c) => r[c] || '')) });
        paint();
      },
      mark: (problems: Problem[]) => {
        // The server counts the items it got, which leave out blank rows,
        // and names a column by its key.
        const rowOf: number[] = [];
        if (!editor) rows.forEach((row, r) => !blankRow(row) && rowOf.push(r));
        server = problems.map((p) => {
          let col = p.col;
          let msg = p.msg;
          if (p.key !== undefined) {
            col = spec.type === 'object' ? (p.key ? cols.findIndex((k) => k.name === p.key) : -1) : 0;
            if (col < 0 && p.key) msg = quoted(p.key) + ': ' + msg;
          }
          return { row: p.row < 0 || editor ? p.row : (rowOf[p.row] ?? p.row), col, msg };
        });
        paint();
      },
      first: () => (editor ? editor.area : inputAt(0, 0) || keyAt(0)),
    };
  }
}
