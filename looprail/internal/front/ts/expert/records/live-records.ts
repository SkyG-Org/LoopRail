// live-records turns the run's log records, which live.ts hands on, into
// what the live trail draws: rows, each node's newest rows, the joins a
// record lacks, a node's summary and a client for search. It draws nothing,
// and holds only what is bounded by the nodes of the run, never the run.
// It is looprail.records.
//
// A node key names a node the way a record does: its step, as checks[1]/probe,
// with [<item>] when it has an item, as preflight[7]. A node's subtree is the
// keys that start with its key and then / or [. A step run is a key and a
// loop.
//
//   id(r), key(r), runOf(r)  A record's identity, node key and step run.
//   parent(k), inside(k, b)  A key's parent, '' for a top step, and whether k
//                            lies in b's subtree.
//   fold(records)            The rows of records given oldest first. A row
//                            is a call with its result, a block of thought,
//                            message or output pieces, or one record; a step
//                            record is no row.
//   rows(k)                  The newest NEWEST rows of node k, oldest first.
//   latest(k)                { row, path } of the newest row in k's subtree,
//                            with its path below k in short crumbs.
//   status(k, loop)          The last step record of the step run.
//   ask(k)                   Fetches the newest rows of a node with none.
//   onChange(fn)             fn(keys), once per animation frame, with the
//                            node keys whose rows, status or count changed.
//   join(k, loop)            What the design and the step views say of a
//                            node: kind, name, view, label, inputs, crumbs.
//   crumbs(k, base)          The steps and item labels of k below base.
//   summary(k, loop)         The one-line summary of a settled node.
//   search                   filter(k, loop), page(f, at), count(f).
//   held()                   How much it holds, by kind.
namespace looprail.records {
  // NEWEST is the rows kept per node, OPEN the calls and blocks a record may
  // still join, TEXT the characters of a row's text, IDS the ids of a row.
  const NEWEST = 3;
  const OPEN = 200;
  const TEXT = 16000;
  const IDS = 64;

  // Ending is how a call ended: its result's text, and whether it failed.
  export interface Ending {
    text: string;
    failed: boolean;
  }

  // Row is a row of the trail: a call with its result, a block of thought,
  // message or output pieces, or one record. id is its first record's, ids
  // the first and the newest IDS - 1 of its records, began and ended the
  // times of its first and last record. end is how a call ended, open
  // whether it waits for its result, lines an output's lines, and cut
  // whether its text lost its start.
  export interface Row {
    id: string;
    ids: string[];
    key: string;
    step: string;
    item: number | null;
    loop: number;
    source: string;
    kind: string;
    type: string;
    began: string;
    ended: string;
    text: string;
    end: Ending | null;
    failed: boolean;
    open: boolean;
    lines: string[] | null;
    cut?: boolean;
  }

  // Latest is the newest row in a node's subtree, with its path below the
  // node in short crumbs.
  export interface Latest {
    row: Row;
    path: string;
  }

  // Status is the last step record of a step run.
  export interface Status {
    status?: string;
    input: string;
    error: string;
    outcome: string;
    at: string;
    id: string;
  }

  // Join is what the design and the step views say of a node in a loop.
  export interface Join {
    key: string;
    loop: number | null | undefined;
    name: string;
    item: number | null;
    kind: string | null | undefined;
    title: string;
    step: LooprailDesignStep | null;
    view: LooprailStepView | null;
    label: string | null;
    inputs: Record<string, unknown>;
    // input is what the node was given, in words, and given the same as a
    // value, which looprail.json.value draws: the record's input text, or
    // its inputs.
    input: string;
    given: unknown;
    crumbs: string;
    path: string;
  }

  // Filter is what a search asks for, each as the server reads it: source
  // and kind one value or several, all but them after a leading !.
  export interface Filter {
    q?: string;
    step?: string;
    item?: number;
    loop?: number;
    source?: string | string[];
    kind?: string | string[];
  }

  // At is where a page of a search lies: the newest limit records, or those
  // before, after or around a record's id.
  export interface At {
    limit?: number;
    before?: string;
    after?: string;
    around?: string;
  }

  // Reply is what the server answers a search, its searchPage, or an error.
  export interface Reply {
    records?: LooprailRecord[];
    before?: string;
    after?: string;
    count?: number;
    capped?: boolean;
    error?: string;
  }

  // Page is a page of a search: its records newest first, its rows oldest
  // first, the cursors of the pages before and after it, '' for none, and
  // how many match in the whole run when asked, capped when the count
  // stopped short.
  export interface Page {
    records: LooprailRecord[];
    rows: Row[];
    before: string;
    after: string;
    count?: number;
    capped?: boolean;
    error?: string;
  }

  // Count is how many records a search matches, capped when it stopped short.
  export interface Count {
    count: number;
    capped: boolean;
    error?: string;
  }

  // Held is how much it holds, by kind.
  export interface Held {
    records: number;
    nodes: number;
    rows: number;
    latest: number;
    open: number;
    steps: number;
    calls: number;
    counts: number;
  }

  // Got is a row a record made or grew, fresh when it is new.
  interface Got {
    row: Row;
    fresh: boolean;
  }

  interface Folder {
    add(r: LooprailRecord): Got | null;
    size(): number;
  }

  // Data is what the rows read of a record's data: a shell call's exit and
  // index, an API call's status, an MCP call's is_error and an agent call's
  // id.
  interface Data {
    exit?: number | null;
    status?: number;
    // not_yet marks an answer a wait on until.api keeps waiting on.
    not_yet?: boolean;
    is_error?: boolean;
    index?: number | null;
    id?: string;
  }

  // StepData is the data of a step record.
  interface StepData {
    status?: string;
    input?: string;
    error?: string;
    outcome?: string;
  }

  // Tally is a count of calls, capped when a search stopped short.
  interface Tally {
    n: number;
    capped: boolean;
  }

  interface Parsed {
    name: string;
    item: number | null;
  }

  // Try is how one run of a node went: its state, how many failed in it,
  // when it began and ended, and the run.
  interface Try {
    st: string | undefined;
    bad: number;
    from: string | null | undefined;
    to: string | null | undefined;
    rec: looprail.items.Run;
  }

  const newest = new Map<string, Row[]>();
  const up = new Map<string, Row>();
  const steps = new Map<string, Status>();
  const calls = new Map<string, Map<number, number>>();
  const counts = new Map<string, Partial<Tally>>();
  const asked = new Set<string>();
  const changed = new Set<string>();
  const hearers: ((keys: Set<string>) => void)[] = [];
  let queued = false;
  const fed = folder();

  function given<T>(x: T | null | undefined): x is T {
    return x !== undefined && x !== null;
  }
  function time(t: string | null | undefined): number {
    return t ? Date.parse(t) : NaN;
  }
  function dataOf<T>(r: LooprailRecord): T {
    return (r.data || {}) as T;
  }

  export function id(r: LooprailRecord): string {
    return r.id ? String(r.id) : r.step + '#' + r.seq;
  }
  export function key(r: LooprailRecord): string {
    return (r.step || '') + (given(r.item) ? '[' + r.item + ']' : '');
  }
  export function runOf(r: LooprailRecord): string {
    return key(r) + '~' + (r.loop || 0);
  }

  export function parent(k: string): string | null {
    if (!k) return null;
    if (/\]$/.test(k)) return k.replace(/\[\d+\]$/, '');
    const i = k.lastIndexOf('/');
    return i < 0 ? '' : k.slice(0, i);
  }

  export function inside(k: string, base: string): boolean {
    if (base === '') return k !== '';
    return k.length > base.length && k.indexOf(base) === 0 && (k.charAt(base.length) === '/' || k.charAt(base.length) === '[');
  }

  // parse is the step view a key names and its item: rollout and 0 for
  // rollout[0], the key itself for a step.
  function parse(k: string): Parsed {
    const m = /^(.*)\[(\d+)\]$/.exec(k);
    return m ? { name: m[1], item: +m[2] } : { name: k, item: null };
  }

  // ---- rows ----

  function ending(r: LooprailRecord): Ending {
    const d = dataOf<Data>(r);
    const text = r.text || '';
    let bad: boolean;
    if (r.source === 'shell') bad = given(d.exit) ? d.exit !== 0 : !/^exit 0$/.test(text);
    else if (r.source === 'api') bad = !d.not_yet && (!d.status || d.status >= 400);
    else if (r.source === 'mcp') bad = !!d.is_error;
    else bad = /^failed\b/.test(text);
    return { text, failed: bad };
  }

  function lines(t: string): string[] {
    return t.replace(/\n$/, '').split('\n');
  }

  function make(r: LooprailRecord): Row {
    const w: Row = {
      id: id(r),
      ids: [id(r)],
      key: key(r),
      step: r.step || '',
      item: given(r.item) ? r.item : null,
      loop: r.loop || 0,
      source: r.source,
      kind: r.kind,
      type: r.source + ' ' + r.kind,
      began: r.at,
      ended: r.at,
      text: r.text || '',
      end: null,
      failed: false,
      open: r.kind === 'call',
      lines: null,
    };
    if (r.kind === 'result') {
      w.end = ending(r);
      w.failed = w.end.failed;
    }
    if (r.kind === 'output') {
      w.failed = true;
      w.lines = lines(w.text);
    }
    return w;
  }

  function also(w: Row, r: LooprailRecord): void {
    w.ids.push(id(r));
    if (w.ids.length > IDS) w.ids.splice(1, 1);
    w.ended = r.at;
  }

  function grow(w: Row, r: LooprailRecord): void {
    also(w, r);
    w.text += r.text || '';
    if (w.text.length > TEXT) {
      w.text = w.text.slice(-TEXT);
      w.cut = true;
    }
    if (w.lines) w.lines = lines(w.text);
  }

  function close(w: Row, r: LooprailRecord): void {
    also(w, r);
    w.end = ending(r);
    w.failed = w.end.failed;
    w.open = false;
  }

  // folder folds records, in the order written, into rows. add answers
  // { row, fresh } for a row made or grown, fresh when it is new, or null
  // for a step record. It keeps at most OPEN calls and blocks open.
  function folder(): Folder {
    const open = new Map<string, Row>();
    function hold(k: string, w: Row): void {
      open.delete(k);
      open.set(k, w);
      if (open.size > OPEN) {
        const first = open.keys().next();
        if (!first.done) open.delete(first.value);
      }
    }
    function pairOf(r: LooprailRecord, run: string): string | null {
      const d = dataOf<Data>(r);
      if (r.source === 'shell' && given(d.index)) return run + '|shell|' + d.index;
      if (r.source === 'agent' && d.id) return run + '|agent|' + d.id;
      return null;
    }
    function add(r: LooprailRecord): Got | null {
      if (r.source === 'looprail' && r.kind === 'step') return null;
      const run = runOf(r);
      const last = open.get(run + '|last');
      let w: Row | undefined;
      let pk: string | null = null;
      if (r.kind === 'result') {
        pk = pairOf(r, run);
        // An API or MCP call pairs with the result that comes next in its
        // step run.
        const mate = pk ? open.get(pk) : last && last.kind === 'call' && last.source === r.source && (r.source === 'api' || r.source === 'mcp') ? last : null;
        if (mate && mate.open) {
          close(mate, r);
          if (pk) open.delete(pk);
          hold(run + '|last', mate);
          return { row: mate, fresh: false };
        }
      } else if ((r.kind === 'thought' || r.kind === 'message' || r.kind === 'output') && r.block) {
        pk = run + '|block|' + r.block;
        w = open.get(pk);
        if (w && w.kind === r.kind) {
          grow(w, r);
          hold(run + '|last', w);
          return { row: w, fresh: false };
        }
      } else if (r.kind === 'call') pk = pairOf(r, run);
      w = make(r);
      if (pk && r.kind !== 'result') hold(pk, w);
      hold(run + '|last', w);
      return { row: w, fresh: true };
    }
    return { add, size: () => open.size };
  }

  export function fold(records: LooprailRecord[] | null | undefined): Row[] {
    const f = folder();
    const out: Row[] = [];
    (records || []).forEach((r) => {
      const got = f.add(r);
      if (got && got.fresh) out.push(got.row);
    });
    return out;
  }

  // ---- each node's newest ----

  function mark(k: string): void {
    changed.add(k);
    if (queued) return;
    queued = true;
    requestAnimationFrame(() => {
      queued = false;
      const keys = new Set(changed);
      changed.clear();
      hearers.forEach((fn) => {
        try {
          fn(keys);
        } catch (e) {
          setTimeout(() => {
            throw e;
          });
        }
      });
    });
  }

  function same(a: Row, b: Row): boolean {
    return a.id === b.id || a.ids.indexOf(b.id) >= 0 || b.ids.indexOf(a.id) >= 0;
  }

  // place puts a row among its node's newest and rolls it up to each
  // parent: a live row as the newest, a fetched one where its time puts it.
  function place(w: Row, isLive: boolean): void {
    const list = newest.get(w.key) || [];
    if (list.some((x) => same(x, w))) return;
    if (isLive) list.push(w);
    else {
      let i = list.length;
      while (i > 0 && time(list[i - 1].began) > time(w.began)) i--;
      list.splice(i, 0, w);
    }
    if (list.length > NEWEST) list.splice(0, list.length - NEWEST);
    newest.set(w.key, list);
    mark(w.key);
    for (let a = parent(w.key); a !== null; a = parent(a)) {
      const was = up.get(a);
      if (isLive || !was || !(time(was.began) > time(w.began))) {
        up.set(a, w);
        mark(a);
      }
    }
  }

  function touched(w: Row): void {
    mark(w.key);
    for (let a = parent(w.key); a !== null; a = parent(a)) if (up.get(a) === w) mark(a);
  }

  function take(r: LooprailRecord): void {
    if (r.source === 'looprail' && r.kind === 'step') {
      const d = dataOf<StepData>(r);
      steps.set(runOf(r), { status: d.status, input: d.input || '', error: d.error || '', outcome: d.outcome || '', at: r.at, id: id(r) });
      mark(key(r));
      return;
    }
    const got = fed.add(r);
    if (!got) return;
    if (r.kind === 'call') {
      const k = key(r);
      const by = calls.get(k) || new Map<number, number>();
      by.set(r.loop || 0, (by.get(r.loop || 0) || 0) + 1);
      calls.set(k, by);
    }
    if (got.fresh) place(got.row, true);
    else touched(got.row);
  }

  export function rows(k: string): Row[] {
    return (newest.get(k) || []).slice();
  }

  export function latest(k: string): Latest | null {
    const w = up.get(k);
    return w ? { row: w, path: looprail.kit.short(crumbs(w.key, k)) } : null;
  }

  export function status(k: string, loop: number | null | undefined): Status | null {
    return steps.get(k + '~' + loop) || null;
  }

  // ask fetches the newest rows of a node the page has none of, once.
  export function ask(k: string): Promise<Row[]> {
    if (rows(k).length || asked.has(k)) return Promise.resolve(rows(k));
    asked.add(k);
    return page(Object.assign(filter(k, null), { kind: '!step' }), { limit: 12 }).then((p) => {
      if (p.error) asked.delete(k);
      p.rows.forEach((w) => place(w, false));
      return rows(k);
    });
  }

  export function onChange(fn: (keys: Set<string>) => void): void {
    hearers.push(fn);
  }

  // ---- joins ----

  function design(name: string): LooprailDesignStep | null {
    const v = looprail.live.step(name);
    const line = looprail.line;
    const at = v ? v.path : name.replace(/\[\d+\]/g, '');
    return line && given(at) ? line.stepAt(at) : null;
  }

  function kindOf(name: string): string | null | undefined {
    const s = design(name);
    const v = looprail.live.step(name);
    return s ? s.kind : v ? v.kind : null;
  }

  // raw is the value of item i of the step view name, as JSON: in the run
  // loop of the step when it keeps it, else in its current run.
  function raw(name: string, i: number, loop?: number | null): string | null {
    const M = looprail.items;
    const v = looprail.live.step(name);
    const r = given(loop) ? M.runs(v).filter((x) => x.n === loop)[0] : null;
    const src = r ? M.record(v, r.sel) : v;
    if (!src) return null;
    if (src.labels && given(src.labels[i])) return src.labels[i];
    const it = (src.items || []).filter((x) => x.index === i)[0];
    return it && given(it.label) ? it.label : null;
  }

  export function crumbs(k: string, base?: string | null): string[] {
    let at = base || '';
    const rest = k.slice(at.length);
    const parts: string[] = [];
    const re = /(?:^|\/)([^/[]+)|\[(\d+)\]/g;
    let mine = false;
    let m: RegExpExecArray | null;
    while ((m = re.exec(rest))) {
      if (m[1] !== undefined) {
        at = at ? at + '/' + m[1] : m[1];
        parts.push(m[1]);
        mine = true;
        continue;
      }
      const label = looprail.items.label(raw(at, +m[2]), +m[2]);
      if (mine) parts[parts.length - 1] += ' ' + label;
      else parts.push(label);
      at += '[' + m[2] + ']';
    }
    return parts;
  }

  function prefixOf(name: string): string {
    const i = name.lastIndexOf('/');
    return i < 0 ? '' : name.slice(0, i + 1);
  }

  function oneLine(obj: Record<string, unknown>): string {
    return Object.keys(obj)
      .sort()
      .map((k) => {
        // JSON.stringify answers undefined for a value it cannot say. A
        // secret's value, or one under a secret key, says the mask.
        const v: string | undefined = JSON.stringify(looprail.json.hide(obj[k], k));
        return k + '=' + (v && v.length > 40 ? v.slice(0, 39) + '…' : v);
      })
      .join(', ');
  }

  export function join(k: string, loop: number | null | undefined): Join {
    const p = parse(k);
    const v = looprail.live.step(p.name);
    const s = design(p.name);
    const kind = kindOf(p.name);
    const all = looprail.live.run().inputs || {};
    let inputs: Record<string, unknown> = {};
    if (given(p.item) && kind === 'looprail') inputs = Object.assign({}, all[k + '/'] || {});
    else {
      const run: Record<string, unknown> = all[prefixOf(p.name)] || {};
      // A step whose reads the design does not say shows its run's inputs.
      if (!s || !s.reads) inputs = Object.assign({}, run);
      else
        s.reads.forEach((r) => {
          const m = /^inputs\.([\w-]+)/.exec(r);
          if (m && Object.prototype.hasOwnProperty.call(run, m[1])) inputs[m[1]] = run[m[1]];
        });
    }
    const each = given(p.item) ? raw(p.name, p.item, loop) : null;
    if (given(each)) {
      try {
        inputs.each = JSON.parse(each);
      } catch {
        inputs.each = each;
      }
    }
    const st = steps.get(k + '~' + loop);
    const parts = crumbs(k, '');
    return {
      key: k,
      loop,
      name: p.name,
      item: p.item,
      kind,
      title: s ? s.name : p.name.slice(p.name.lastIndexOf('/') + 1),
      step: s,
      view: v,
      label: given(p.item) ? looprail.items.label(each, p.item) : null,
      inputs,
      input: st && st.input ? st.input : oneLine(inputs),
      given: st && st.input ? st.input : Object.keys(inputs).length ? inputs : undefined,
      crumbs: looprail.kit.short(parts),
      path: parts.join('/'),
    };
  }

  // ---- the summary ----

  // tries is how each run of the node up to loop went: its state, how many
  // failed in it, and when it began and ended.
  function tries(p: Parsed, v: LooprailStepView, loop: number, rail: boolean): Try[] {
    const M = looprail.items;
    let rs: { sel: number | null; n?: number }[] = M.runs(v);
    if (!rs.length) rs = [{ sel: null, n: v.loops }];
    const out: Try[] = [];
    // A run with no n is never up to loop, as undefined <= loop is false.
    rs.filter((r) => (r.n ?? NaN) <= loop).forEach((r) => {
      // record answers null only for no view, and v is one.
      const rec = M.record(v, r.sel) as looprail.items.Run;
      if (given(p.item)) {
        const it = M.item(rec, p.item, rail);
        if (!(it.status === 'pending' && !it.from)) out.push({ st: it.status, bad: 1, from: it.from, to: it.to, rec });
        return;
      }
      const bad = rec.items.filter((x) => x.status === 'failed').length;
      out.push({ st: rec.status, bad: bad || 1, from: rec.started, to: rec.finished, rec });
    });
    return out;
  }

  function said(ts: Try[]): string {
    const fails: string[] = [];
    const last = ts[ts.length - 1];
    ts.forEach((t, i) => {
      if (t.st === 'failed') fails.push('✗' + t.bad + (ts.length > 1 ? ' on try ' + (i + 1) : ''));
    });
    if (last.st === 'failed') return fails.join(', ');
    const end = last.st === 'passed' ? '✓' : looprail.live.says(last.st || '');
    if (fails.length) return fails.join(', ') + ', then ' + end;
    return ts.length > 1 ? ts.length + ' runs, ' + end : end;
  }

  // seen counts the calls of node k up to loop from the records the page
  // saw: the node's own records by their loop, those of a nested run all.
  function seen(k: string, name: string, loop: number): number {
    let n = 0;
    calls.forEach((by, at) => {
      if (at !== k && !inside(at, k)) return;
      const level = parse(at).name === name;
      by.forEach((c, l) => {
        if (!level || l <= loop) n += c;
      });
    });
    return n;
  }

  // counted counts the calls of node k up to loop through search, once, and
  // tells the listeners when the count arrives: null until then.
  function counted(k: string, loop: number, latestLoop: number | undefined, rail: boolean): Tally | null {
    const ck = k + '|' + loop;
    const c = counts.get(ck);
    if (c) return c.n === undefined ? null : { n: c.n, capped: !!c.capped };
    counts.set(ck, {});
    const f: Filter = Object.assign(filter(k, null), { kind: 'call' });
    const loops: (number | null)[] = [];
    // A step with no loops is never at its latest, as loop >= undefined is false.
    if (rail || loop >= (latestLoop ?? NaN)) loops.push(null);
    else for (let l = 1; l <= loop; l++) loops.push(l);
    void Promise.all(loops.map((l) => count(given(l) ? Object.assign({}, f, { loop: l }) : f))).then((all) => {
      if (all.some((a) => a.error)) {
        counts.delete(ck);
        return;
      }
      counts.set(ck, { n: all.reduce((s, a) => s + a.count, 0), capped: all.some((a) => a.capped) });
      mark(k);
    });
    return null;
  }

  export function summary(k: string, loop: number): string {
    const p = parse(k);
    const v = looprail.live.step(p.name);
    if (!v) return '';
    const rail = kindOf(p.name) === 'looprail';
    const ts = tries(p, v, loop, rail);
    const out: string[] = [];
    if (!ts.length) return '';
    const lastRec = ts[ts.length - 1].rec;
    const s = design(p.name);
    if (!given(p.item) && ((s && s.forEach) || lastRec.labels || lastRec.items.length)) {
      const n = lastRec.labels ? lastRec.labels.length : looprail.items.indices(lastRec, rail).length;
      out.push(n + (n === 1 ? ' item' : ' items'));
    }
    const from = ts[0].from;
    const since = looprail.live.since();
    let c: Tally | null;
    if (!since || (from && time(from) >= since)) c = { n: seen(k, p.name, loop), capped: false };
    else c = counted(k, loop, v.loops, rail);
    if (c) out.push(c.n + (c.capped ? '+' : '') + (c.n === 1 && !c.capped ? ' call' : ' calls'));
    out.push(said(ts));
    if (from) out.push(looprail.format.elapsed(from, ts[ts.length - 1].to));
    return out.join(' · ');
  }

  // ---- search ----

  // filter is what search asks for the records of node k in a loop: a
  // plain item by its step and item, a step or a looprail item's own run by
  // its step, and the loop only where the records carry the node's own.
  function filter(k: string, loop: number | null | undefined): Filter {
    const p = parse(k);
    const rail = kindOf(p.name) === 'looprail';
    const f: Filter = {};
    if (given(p.item) && !rail) {
      f.step = p.name;
      f.item = p.item;
    } else if (k) f.step = k;
    if (given(loop) && !rail) f.loop = loop;
    return f;
  }

  const PARAMS = ['q', 'step', 'item', 'loop', 'source', 'kind', 'limit', 'before', 'after', 'around', 'count'];

  function query(f: Filter, extra?: At & { count?: number }): Promise<Reply> {
    const q = new URLSearchParams({ of: 'search' });
    const all = Object.assign({}, f, extra || {}) as Record<string, unknown>;
    PARAMS.forEach((k) => {
      const v = all[k];
      if (given(v) && v !== '') q.set(k, Array.isArray(v) ? v.join(',') : String(v));
    });
    return Promise.resolve()
      .then(() => fetch('content?' + q.toString()))
      .then((res) =>
        res.json().then(
          (j: Reply) => (res.ok ? j : { error: j.error || 'status ' + res.status }),
          () => ({ error: 'status ' + res.status }),
        ),
      )
      .catch((e: unknown) => ({ error: 'Could not search: ' + e }));
  }

  // page asks for a page of the records f matches, newest first: the newest,
  // or with at { before | after | around: id, limit }, and with count: 1
  // how many match in the whole run. It answers the records, the before
  // and after cursors, the rows, oldest first, and count and capped when
  // asked. Who asks owns the page.
  function page(f: Filter, at?: At & { count?: number }): Promise<Page> {
    return query(f, at).then((j): Page => {
      if (j.error) return { error: j.error, records: [], rows: [], before: '', after: '', count: 0, capped: false };
      const recs = j.records || [];
      const p: Page = { records: recs, rows: fold(recs.slice().reverse()), before: j.before || '', after: j.after || '' };
      if (given(j.count)) {
        p.count = j.count;
        p.capped = !!j.capped;
      }
      return p;
    });
  }

  function count(f: Filter): Promise<Count> {
    return query(f, { count: 1, limit: 1 }).then((j) =>
      j.error ? { error: j.error, count: 0, capped: false } : { count: j.count || 0, capped: !!j.capped },
    );
  }

  export const search = { filter, page, count };

  export function held(): Held {
    let n = 0;
    newest.forEach((l) => {
      n += l.length;
    });
    return {
      records: looprail.live.records().length,
      nodes: newest.size,
      rows: n,
      latest: up.size,
      open: fed.size(),
      steps: steps.size,
      calls: calls.size,
      counts: counts.size,
    };
  }

  looprail.live.onRecord(take);
  // A step that moved to an earlier loop of its looprail step starts again
  // under its old name: what was held of it is that loop's.
  document.addEventListener('looprail-moved', (e) => {
    const k = (e as CustomEvent<{ from: string; to: string }>).detail.from;
    const mine = (x: string): boolean => x === k || x.indexOf(k + '~') === 0 || x.indexOf(k + '[') === 0;
    [newest, up, steps, calls, counts].forEach((m: Map<string, unknown>) => {
      Array.from(m.keys()).forEach((x) => {
        if (mine(x)) m.delete(x);
      });
    });
    Array.from(asked).forEach((x) => {
      if (mine(x)) asked.delete(x);
    });
    mark(k);
  });
}
