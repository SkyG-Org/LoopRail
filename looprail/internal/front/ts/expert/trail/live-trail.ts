// live-trail is the trail beside the Line view, in the frame of
// live-trail-panel: the run's log records grouped as episodes, one per
// step run, nested the way the Line nests, and drawn by a view. It builds
// the episodes from the step views, so the whole run is listed before any
// record of it; holds the rows of the episodes the reader can see, live and
// fetched a page at a time through search, and drops them again once they
// are folded away; folds an episode by the rules of looprail.items; orders
// them, follows the run live, scopes them to a node and keeps a selection;
// and draws the head: the scope, the jump bar that counts the failures and
// send-backs and opens their index, grouped by step, which jumps to one and
// flashes it, the follow button and the view toggle. A click on a row or a
// header opens its node on the Line with looprail.nodes. As looprail.trail:
//
//   view(name, { label, steps, draw(host, model, trail) })  Registers a view; the
//                          first registered draws until another is shown.
//   views(), show(name), current()
//   model()                The episodes drawn: { roots, list, byId }. An
//                          episode is { id, key, loop, depth, parent, kids,
//                          kind, title, crumbs, run, many, old, input,
//                          summary, state, started, finished, open, rows,
//                          earlier, later, starved, folds, more, back, ... }.
//   rows()                 The rows now drawn, in order: { id, ids, key, loop,
//                          el }, ids the records the row holds.
//   selected()             { id, key, loop, el, header } or null.
//   step(n)                Moves the selection n headers or rows down, or up
//                          when n is negative, among those drawn: from the
//                          first in sight when nothing is selected, to the
//                          first or last for -Infinity or Infinity.
//   unselect()             Clears the selection.
//   select(id)             Selects the row of a record id, fetching and
//                          opening the episode that holds it, and scrolls to
//                          it. Resolves to whether it could.
//   reveal(epId)           Selects an episode's header and scrolls to it.
//   open()                 Opens the selection's node on the Line.
//   move(dir)              Selects the previous (-1) or next (1) episode
//                          drawn: its header, or its first row in a view
//                          that draws no headers.
//   fold(key, loop, open)  Folds or opens an episode.
//   toggle()               Folds or opens the selection's episode, and
//                          selects its header.
//   scope(), scope(key)    The node key the trail is scoped to, '' for all.
//   follow(), follow(on)   Whether the trail follows the run live.
//   top(), bottom()        Scrolls to the top, or to the bottom and follows.
//   slot()                 The place in the head for another script's
//                          controls, such as a search box.
//   steps()                Whether the view shown draws step records: a
//                          view registered with steps: true does.
//   text(row), tag(row), tail(row), clock(at), shape(kind, px)  How a row
//                          says itself, for every view alike.
//   peekOf(cls, kind, words)  A span for the phone's peek bar.
//   repaint()
//
// A view marks every header and row with data-key, data-loop and data-id
// (its record's id), a header with data-ep, and its controls with data-act:
// fold, quiet, more, scope, earlier, later, show, expand, all. The trail
// handles them. After every draw it dispatches looprail-trail on document,
// with { view }.
namespace looprail.trail {
  type Row = looprail.records.Row;
  type Run = looprail.items.Run;
  type NamedStep = looprail.items.NamedStep;

  // Back is the send-back an episode's run ended in: the step it sent the
  // run back to, which send-back of its step it was, and its max_loops.
  export interface Back {
    to: string;
    n: number;
    max: number | null | undefined;
  }

  // Fold is a group of a for_each's items folded into one line: how many
  // items, how many of them have an episode, and their calls, null when
  // the page did not see them all.
  export interface Fold {
    group: string;
    words: string;
    n: number;
    eps: number;
    calls: number | null;
  }

  // Crumb is a step or an item of a key, with its own key.
  export interface Crumb {
    key: string;
    label: string;
  }

  // Episode is a step run, or an item of a for_each run, as the trail
  // draws it.
  export interface Episode {
    id: string;
    key: string;
    loop: number;
    parent: Episode | null;
    depth: number;
    kind: string | undefined;
    title: string;
    kids: Episode[];
    items: looprail.items.Item[] | null;
    item: looprail.items.Item | null;
    loops: looprail.items.Gate[];
    forEach: boolean;
    v: NamedStep | null;
    rec: Run | null;
    design: LooprailDesignStep | null;
    run: looprail.items.RunRef | null;
    state: string;
    started: string | null | undefined;
    finished: string | null | undefined;
    many: boolean;
    old: boolean;
    back: Back | null;
    bad: boolean;
    quiet: boolean;
    last: number;
    live: boolean;
    open: boolean;
    rows: Row[];
    earlier: number;
    later: boolean;
    older: boolean;
    starved: number;
    loading: boolean;
    error: string;
    folds: Fold[];
    refold: number;
    more: number;
    shown: Episode[];
    // input is what the episode was given, in words, and given the same as
    // a value, which its header draws as looprail.json.value does.
    input: string;
    given: unknown;
    crumbs: Crumb[];
    summary: string;
    record: string;
  }

  // Model is the episodes drawn: the roots, every episode drawn in order,
  // and every episode built, by id and in order.
  export interface Model {
    roots: Episode[];
    list: Episode[];
    byId: Map<string, Episode>;
    all: Episode[];
  }

  // View is a way to draw the episodes.
  export interface View {
    name: string;
    label?: string;
    steps?: boolean;
    draw(host: HTMLElement, model: Model, trail: typeof looprail.trail): void;
  }

  // Mark is a row drawn, as rows gives it.
  export interface Mark {
    id: string;
    ids: string[];
    key: string;
    loop: number;
    el: HTMLElement;
  }

  // Selected is the selection, as selected gives it.
  export interface Selected {
    id: string;
    key: string;
    loop: number;
    header: boolean;
    el: HTMLElement | null;
  }

  // Tail is how a row ended, and its class.
  export interface Tail {
    text: string;
    cls: string;
  }

  // Detail is the detail of looprail-trail.
  export interface Detail {
    view: string;
  }

  // Hold is what the trail holds of an episode: its records, oldest first,
  // whether older ones are in the logs, the cursor of the later ones when
  // it was shown from the middle, and its rows once folded.
  interface Hold {
    recs: LooprailRecord[];
    ids: Set<string>;
    older: boolean | null;
    later: string;
    loading: boolean;
    asked: boolean;
    rows: Row[] | null;
    pending: Promise<boolean>;
    error: string;
  }

  // Sel is the selection: the header or row's id, and its episode.
  interface Sel {
    id: string;
    ep: Episode;
    header: boolean;
  }

  // Ui is the trail's elements, once mounted.
  interface Ui {
    head: HTMLElement;
    body: HTMLElement;
    host: HTMLElement;
    pill: HTMLElement;
    scopeBar: HTMLElement;
    jumps: HTMLElement;
    followBtn: HTMLElement;
    viewsEl: HTMLElement;
    slot: HTMLElement;
  }

  // Anchor is the header or row a paused trail keeps where it is.
  interface Anchor {
    id: string | undefined;
    ep: string;
    off: number;
  }

  interface JumpRow {
    id: string;
    ep: string;
    back: boolean;
    t: number;
    lead: string;
    item: { text: string; raw: string };
    run: string;
    loop: number;
    tip: string;
    name: string;
  }

  interface JumpGroup {
    id: string;
    back: boolean;
    title: string;
    tip: string;
    rows: JumpRow[];
  }

  // A run of a step view, with what it says of itself.
  interface RunIn {
    r: looprail.items.RunRef;
    rec: Run;
  }

  const L = looprail.live;
  const M = looprail.items;
  const R = looprail.records;
  const P = looprail.panel;
  const TN = looprail.trailNames;
  const F = looprail.format;
  // PER rows of an episode are drawn at first, STEP more each time; BUDGET
  // rows are drawn in all and KIDS episodes of one for_each. PAGE records
  // are fetched at a time, HOLD are held per episode and CAP in all, by at
  // most FETCHES requests at once. LINES lines of a failed output show.
  // What a jump in the jump index reaches flashes for FLASH ms.
  const PER = 30;
  const STEP = 30;
  const BUDGET = 300;
  const KIDS = 100;
  const PAGE = 50;
  const HOLD = 400;
  const CAP = 3000;
  const FETCHES = 4;
  const LINES = 12;
  const FLASH = 1500;
  let registry: View[] = [];
  let active: View | null = null;
  const kept = new Map<string, Hold>();
  const dropped = new Set<string>();
  const calls = new Map<string, number>();
  const activity = new Map<string, number>();
  const S = {
    follow: true,
    scope: '',
    sel: null as Sel | null,
    focus: null as string | null,
    opened: new Map<string, boolean>(),
    quiet: new Set<string>(),
    more: new Set<string>(),
    windows: new Map<string, number>(),
    expanded: new Set<string>(),
    all: new Set<string>(),
    frozen: null as Map<string, number> | null,
    fresh: 0,
    lastBlock: new Map<string, string>(),
    index: false,
    shut: new Set<string>(),
    flash: null as { id: string; until: number } | null,
  };
  let ui: Ui | null = null;
  let drawn: Model = { roots: [], list: [], byId: new Map(), all: [] };
  let queued = false;
  let mine = -1;
  let told = '';
  let running = 0;
  const waiting: (() => Promise<void>)[] = [];

  export const esc = looprail.escape.esc;
  export const clock = F.timeOfDay;
  export const lines = LINES;

  function given<T>(x: T | null | undefined): x is T {
    return x !== undefined && x !== null;
  }
  function time(t: string | null | undefined): number {
    return t ? Date.parse(t) : NaN;
  }
  function lineApi(): LooprailLine | null {
    return looprail.line || null;
  }
  function stepView(name: string): NamedStep | null {
    const v = L.step(name);
    return v && named(v) ? v : null;
  }
  function named(v: LooprailStepView): v is NamedStep {
    return given(v.name);
  }
  function designOf(name: string): LooprailDesignStep | null {
    const l = lineApi();
    const v = L.step(name);
    return l ? l.stepAt(v ? (v.path as string) : name.replace(/\[\d+\]/g, '')) : null;
  }
  function kidsOf(d: LooprailDesignStep | null): LooprailDesignStep[] {
    const l = lineApi();
    return l && d ? l.kids(d.id) : [];
  }
  function idOf(key: string | undefined, loop: number | string | undefined): string {
    return key + '~' + loop;
  }

  // ---- the rows held ----

  function hold(id: string): Hold {
    let h = kept.get(id);
    if (!h) {
      h = { recs: [], ids: new Set(), older: null, later: '', loading: false, asked: false, rows: null, pending: Promise.resolve(false), error: '' };
      kept.set(id, h);
    }
    return h;
  }

  function order(a: LooprailRecord, b: LooprailRecord): number {
    return time(a.at) - time(b.at) || (a.seq || 0) - (b.seq || 0);
  }

  // add puts records into what an episode holds, oldest first, keeping its
  // newest HOLD.
  function add(h: Hold, recs: LooprailRecord[]): void {
    let grew = false;
    recs.forEach((r) => {
      const id = R.id(r);
      if (h.ids.has(id)) return;
      h.ids.add(id);
      h.recs.push(r);
      grew = true;
    });
    if (!grew) return;
    h.recs.sort(order);
    if (h.recs.length > HOLD) {
      h.recs.splice(0, h.recs.length - HOLD).forEach((r) => {
        h.ids.delete(R.id(r));
      });
      h.older = true;
    }
    h.rows = null;
  }

  function rowsOf(id: string): Row[] {
    const h = kept.get(id);
    if (!h) return [];
    if (!h.rows) h.rows = R.fold(h.recs);
    return h.rows;
  }

  function total(): number {
    let n = 0;
    kept.forEach((h) => {
      n += h.recs.length;
    });
    return n;
  }

  // prune drops what the episodes the reader cannot see hold, the longest
  // quiet first, once the trail holds more than CAP records.
  function prune(seen: Set<string>): void {
    if (total() <= CAP) return;
    const gone = Array.from(kept.keys()).filter((id) => !seen.has(id) && !(kept.get(id) as Hold).loading);
    gone.sort((a, b) => (activity.get(a) || 0) - (activity.get(b) || 0));
    for (let i = 0; i < gone.length && total() > CAP * 0.8; i++) {
      kept.delete(gone[i]);
      dropped.add(gone[i]);
    }
  }

  // fresh is whether a live record starts a row of its own.
  function fresh(r: LooprailRecord, run: string): boolean {
    if (r.kind === 'result') return false;
    if (r.block && (r.kind === 'thought' || r.kind === 'message' || r.kind === 'output')) {
      const was = S.lastBlock.get(run);
      S.lastBlock.set(run, r.block);
      if (S.lastBlock.size > 2000) {
        const first = S.lastBlock.keys().next().value;
        if (first !== undefined) S.lastBlock.delete(first);
      }
      return was !== r.block;
    }
    return true;
  }

  function heard(r: LooprailRecord): void {
    const run = R.runOf(r);
    const t = time(r.at) || Date.now();
    activity.set(run, t);
    if (r.source === 'looprail' && r.kind === 'step') {
      queue();
      return;
    }
    if (r.kind === 'call') calls.set(run, (calls.get(run) || 0) + 1);
    if (!S.follow && fresh(r, run)) S.fresh++;
    const h = hold(run);
    // An episode shown from the middle of its records takes no live record
    // until the pages after it reach the newest.
    if (!h.later) add(h, [r]);
    queue();
  }

  // ---- fetching ----

  function limit(job: () => Promise<void>): void {
    if (running >= FETCHES) {
      waiting.push(job);
      return;
    }
    running++;
    void job().then(() => {
      running--;
      const next = waiting.shift();
      if (next) limit(next);
    });
  }

  function filterOf(e: Episode): looprail.records.Filter {
    return Object.assign(R.search.filter(e.key, e.loop), { kind: '!step' });
  }

  // own keeps the records of a page that are the episode's own: a step's
  // filter matches what runs inside it too.
  function own(e: Episode, recs: LooprailRecord[]): LooprailRecord[] {
    const f = R.search.filter(e.key, e.loop);
    return recs.filter((r) => R.key(r) === e.key && (!given(f.loop) || (r.loop || 0) === e.loop));
  }

  // fetchPage asks for a page of an episode's records: its newest, those
  // before or after an id, or around one. A page asked for while another
  // loads waits for it; its newest again is not asked for.
  function fetchPage(e: Episode, at: looprail.records.At | null): Promise<boolean> {
    const h = hold(e.id);
    if (h.loading) return at ? h.pending.then(() => fetchPage(e, at)) : Promise.resolve(false);
    h.loading = true;
    h.pending = new Promise<boolean>((done) => {
      limit(() =>
        R.search.page(filterOf(e), Object.assign({ limit: PAGE }, at || {})).then((p) => {
          h.loading = false;
          if (p.error) {
            h.error = p.error;
            queue();
            done(false);
            return;
          }
          h.error = '';
          const recs = own(e, p.records);
          if (at && at.around && !recs.some((r) => h.ids.has(R.id(r)))) {
            h.recs = [];
            h.ids = new Set();
            h.later = p.after;
          }
          if (at && at.after) h.later = p.after;
          add(h, recs);
          if (!at || at.before || at.around) h.older = !!p.before;
          dropped.delete(e.id);
          queue();
          done(true);
        }),
      );
    });
    return h.pending;
  }

  // complete is whether the page saw every record of the episode live.
  function complete(e: Episode): boolean {
    if (dropped.has(e.id)) return false;
    const since = L.since();
    const h = kept.get(e.id);
    if (h && h.older) return false;
    return !since || time(e.started) >= since;
  }

  // leaf is whether an episode has rows of its own to fetch: a for_each
  // step and a looprail step or item hold only what runs inside them.
  function leaf(e: Episode): boolean {
    return !e.forEach && e.kind !== 'looprail';
  }

  function need(e: Episode): void {
    const h = hold(e.id);
    if (h.asked || h.loading || !leaf(e) || complete(e)) return;
    h.asked = true;
    void fetchPage(e, null);
  }

  // ---- the episodes ----

  // runsIn is the runs of the step view v that started within the run prec
  // of its parent, or every run that started for a top step.
  function runsIn(v: NamedStep | null, prec: Run | null): RunIn[] {
    if (!v) return [];
    let rs = M.runs(v);
    if (!rs.length) rs = [{ sel: null, n: v.loops || 1, retry: v.retry || 0, status: v.status }];
    const from = prec ? time(prec.started) : NaN;
    const to = prec && !prec.cur ? time(prec.finished) : NaN;
    const out: RunIn[] = [];
    rs.forEach((r) => {
      // A step view always has a record of each of its runs.
      const rec = M.record(v, r.sel) as Run;
      const s = time(rec.started);
      if (isNaN(s)) return;
      if (prec && !((isNaN(from) || s >= from - 1000) && (prec.cur || isNaN(to) || s <= to + 1000))) return;
      out.push({ r, rec });
    });
    return out;
  }

  function make(key: string, loop: number, parent: Episode | null, kind: string | undefined): Episode {
    return {
      id: idOf(key, loop),
      key,
      loop,
      parent,
      depth: 0,
      kind,
      title: '',
      kids: [],
      items: null,
      item: null,
      loops: [],
      forEach: false,
      v: null,
      rec: null,
      design: null,
      run: null,
      state: '',
      started: null,
      finished: null,
      many: false,
      old: false,
      back: null,
      bad: false,
      quiet: false,
      last: 0,
      live: false,
      open: false,
      rows: [],
      earlier: 0,
      later: false,
      older: false,
      starved: 0,
      loading: false,
      error: '',
      folds: [],
      refold: 0,
      more: 0,
      shown: [],
      input: '',
      given: undefined,
      crumbs: [],
      summary: '',
      record: '',
    };
  }

  function stepEp(v: NamedStep, x: RunIn, parent: Episode | null): Episode {
    const rec = x.rec;
    const name = v.name;
    const d = designOf(name);
    const kind = d ? d.kind : v.kind;
    const rail = kind === 'looprail';
    // The server numbers every run of a step it lists.
    const e = make(name, x.r.n as number, parent, kind);
    e.v = v;
    e.rec = rec;
    e.design = d;
    e.run = x.r;
    e.state = M.state(rec, name);
    e.started = rec.started;
    e.finished = rec.finished;
    e.title = d ? d.name : name.slice(name.lastIndexOf('/') + 1);
    e.forEach = d ? d.forEach : !!(rec.labels || rec.items.length);
    if (e.forEach) {
      if (!(rec.cur && rec.status === 'pending')) {
        const items = M.indices(rec, rail).map((i) => M.item(rec, i, rail));
        e.items = items;
        e.loops = rail ? M.loops((rec.base || name) + '[', rec) : [];
        items.forEach((it) => {
          if (!it.notRun && (it.status !== 'pending' || it.from)) e.kids.push(itemEp(e, rec, it, rail));
        });
      }
    } else if (rail) nest(e, M.kid(rec), rec);
    return e;
  }

  function itemEp(p: Episode, rec: Run, it: looprail.items.Item, rail: boolean): Episode {
    const e = make(p.key + '[' + it.index + ']', p.loop, p, p.kind);
    e.item = it;
    e.v = p.v;
    e.design = p.design;
    e.rec = rec;
    e.state = it.status;
    e.started = it.from;
    e.finished = it.to;
    e.title = it.label;
    // A loop of a looprail step before its latest has its steps under its
    // loop path.
    if (rail) nest(e, rec.base ? M.kid(rec, it.index) : e.key + '/', rec);
    return e;
  }

  // runs makes an episode of each run x of the step view v, numbers its
  // send-backs and greys every run but the last.
  function runs(v: NamedStep, xs: RunIn[], parent: Episode | null): Episode[] {
    const d = designOf(v.name);
    const l = lineApi();
    let backs = 0;
    return xs.map((x, i) => {
      const e = stepEp(v, x, parent);
      e.many = xs.length > 1 || ((v.loops || 0) > 1 && L.again(v));
      e.old = i < xs.length - 1;
      if (d && d.onFail && !x.rec.cur) {
        const b = M.backs(v, x.rec);
        if (b.n && b.last && b.last.sel === x.rec.sel) {
          const to = l && l.step(d.onFail.to);
          e.back = { to: to ? to.name : d.onFail.to, n: ++backs, max: d.onFail.loops };
        }
      }
      return e;
    });
  }

  function nest(e: Episode, prefix: string, rec: Run): void {
    kidsOf(e.design).forEach((c) => {
      const cv = stepView(prefix + c.name);
      if (cv) e.kids = e.kids.concat(runs(cv, runsIn(cv, rec), e));
    });
    e.loops = M.loops(prefix, rec);
  }

  // quiet is whether an episode folds: the rule a stop folds its rows by,
  // with the episode and its children as the items. The rule reads only
  // an item's status and whether it was stopped.
  function quiet(e: Episode): boolean {
    const as = (status: string, stopped: boolean): looprail.items.Foldable => ({ index: 0, label: '', notRun: false, status, stopped });
    const items = e.kids.map((k) => as(k.bad ? 'failed' : k.state, !!(k.item && k.item.stopped)));
    items.push(as(e.state, !!(e.item && e.item.stopped)));
    return M.quiet({ status: e.state }, items, e.loops);
  }

  function settle(e: Episode): void {
    e.kids.forEach(settle);
    e.bad = (e.state === 'failed' && !(e.item && e.item.stopped)) || e.kids.some((k) => k.bad);
    e.quiet = quiet(e);
    let t = Math.max(time(e.started) || 0, time(e.finished) || 0, activity.get(e.id) || 0);
    e.kids.forEach((k) => {
      t = Math.max(t, k.last);
    });
    e.last = t;
    e.live = e.state === 'running' || e.state === 'asking';
  }

  function tops(): NamedStep[] {
    return L.all().filter(named).filter((v) => v.name.indexOf('/') < 0 && v.name.indexOf('[') < 0);
  }

  function build(): Model {
    let roots: Episode[] = [];
    tops().forEach((v) => {
      roots = roots.concat(runs(v, runsIn(v, null), null));
    });
    roots.forEach(settle);
    const byId = new Map<string, Episode>();
    const all: Episode[] = [];
    const walk = (list: Episode[]): void => {
      list.forEach((e) => {
        byId.set(e.id, e);
        all.push(e);
        walk(e.kids);
      });
    };
    walk(roots);
    return { roots, list: [], all, byId };
  }

  // ---- what is drawn ----

  function inside(e: Episode, id: string): boolean {
    for (let x: Episode | null = e; x; x = x.parent) if (x.id === id) return true;
    return false;
  }
  function holds(e: Episode): boolean {
    return !!S.sel && !!S.sel.ep && inside(S.sel.ep, e.id);
  }

  function isOpen(e: Episode): boolean {
    const o = S.opened.get(e.id);
    if (o !== undefined) return o;
    return e.key === S.scope || !e.quiet || holds(e);
  }

  // sorted orders siblings: while following by their latest activity, the
  // live ones last; while paused as they were when the trail paused, and
  // the new ones after them by their start.
  function sorted(list: Episode[]): Episode[] {
    const a = list.slice();
    const frozen = S.frozen;
    if (S.follow || !frozen) {
      a.sort(
        (x, y) =>
          (x.live ? 1 : 0) - (y.live ? 1 : 0) || (x.live ? (time(x.started) || 0) - (time(y.started) || 0) : x.last - y.last) || x.loop - y.loop,
      );
    } else {
      a.sort((x, y) => {
        const fx = frozen.get(x.id);
        const fy = frozen.get(y.id);
        return (given(fx) ? fx : 1e9 + (time(x.started) || 0)) - (given(fy) ? fy : 1e9 + (time(y.started) || 0));
      });
    }
    return a;
  }

  // lay is the children an open episode shows: a for_each's items that
  // the rows of the Line fold away are folded into a line per group, unless
  // the reader showed them, and at most KIDS more.
  function lay(e: Episode): void {
    let kids = e.kids;
    e.folds = [];
    e.refold = 0;
    if (e.forEach && e.items) {
      const layout = M.layout(e.items, e.kind === 'looprail');
      const away = new Set<Episode>();
      const seen = !L.since() || time(e.started) >= L.since();
      layout.folds.forEach((g) => {
        const eps = kids.filter((k) => !!k.item && g.items.indexOf(k.item) >= 0);
        let n = 0;
        const walk = (x: Episode): void => {
          n += calls.get(x.id) || 0;
          x.kids.forEach(walk);
        };
        eps.forEach((k) => {
          away.add(k);
          walk(k);
        });
        e.folds.push({ group: g.group, words: g.words, n: g.items.length, eps: eps.length, calls: seen ? n : null });
      });
      if (S.quiet.has(e.id)) {
        e.refold = away.size;
        e.folds = [];
      } else kids = kids.filter((k) => !away.has(k));
    }
    kids = sorted(kids);
    // Past KIDS, the newest are drawn: the order puts them last.
    e.more = S.more.has(e.id) ? 0 : Math.max(0, kids.length - KIDS);
    e.shown = e.more ? kids.slice(e.more) : kids;
  }

  function roots0(m: Model): Episode[] {
    if (!S.scope) return m.roots;
    const r = m.all.filter((e) => e.key === S.scope);
    return r.length ? r : m.roots;
  }

  // frame chooses what is drawn: the open episodes in order, and their
  // newest rows, at most BUDGET in all, given out from the selection, else
  // the bottom while following, else the top of what the reader sees.
  function frame(m: Model, anchor: string | null): { list: Episode[]; open: Episode[] } {
    const list: Episode[] = [];
    const openEps: Episode[] = [];
    const walk = (eps: Episode[], depth: number): void => {
      sorted(eps).forEach((e) => {
        e.depth = depth;
        e.open = isOpen(e);
        e.rows = [];
        e.earlier = 0;
        e.starved = 0;
        e.later = false;
        e.input = '';
        e.given = undefined;
        list.push(e);
        if (!e.open) return;
        lay(e);
        if (leaf(e) || rowsOf(e.id).length) openEps.push(e);
        walk(e.shown, depth + 1);
      });
    };
    walk(roots0(m), 0);
    const want = openEps.map((e) => Math.min(rowsOf(e.id).length, S.windows.get(e.id) || PER));
    let focus = S.focus ? openEps.findIndex((e) => e.id === S.focus) : -1;
    if (focus < 0) focus = S.follow ? openEps.length - 1 : Math.max(0, openEps.findIndex((e) => e.id === anchor));
    let left = BUDGET;
    const got = openEps.map(() => 0);
    for (let k = 0; k < 2 * openEps.length && left > 0; k++) {
      const i = focus + (k % 2 ? -(k + 1) / 2 : k / 2);
      if (i < 0 || i >= openEps.length) continue;
      got[i] = Math.min(want[i], left);
      left -= got[i];
    }
    openEps.forEach((e, i) => {
      const r = rowsOf(e.id);
      const h = kept.get(e.id);
      e.rows = got[i] ? r.slice(r.length - got[i]) : [];
      e.starved = want[i] - got[i];
      e.earlier = Math.max(0, r.length - want[i]);
      e.older = leaf(e) && !complete(e) && !(h && h.older === false && h.asked);
      e.later = !!(h && h.later);
      e.loading = !!(h && h.loading);
      e.error = (h && h.error) || '';
    });
    list.forEach((e) => {
      const j = R.join(e.key, e.loop);
      e.input = j.input;
      e.given = j.given;
      e.crumbs = chain(e);
      e.summary = M.settled(e.state) && !e.live ? R.summary(e.key, e.loop) : '';
      const st = R.status(e.key, e.loop);
      e.record = st ? st.id : '';
    });
    return { list, open: openEps };
  }

  // crumbs is the steps and items of a key, each with its own key: region,
  // eu, zone, eu/b for region[0]/zone[1].
  export function crumbs(k: string): Crumb[] {
    const out: Crumb[] = [];
    const re = /(?:^|\/)([^/[]+)|\[(\d+)\]/g;
    let at = '';
    let m: RegExpExecArray | null;
    while ((m = re.exec(k))) {
      if (m[1] !== undefined) {
        at = at ? at + '/' + m[1] : m[1];
        out.push({ key: at, label: m[1] });
        continue;
      }
      const v = L.step(at);
      const i = +m[2];
      let raw: unknown = v && v.labels ? v.labels[i] : null;
      if (!given(raw) && v) {
        const it = (v.items || []).filter((x) => x.index === i)[0];
        raw = it ? it.label : null;
      }
      at += '[' + m[2] + ']';
      out.push({ key: at, label: M.label(raw, i) });
    }
    return out;
  }

  // chain is the crumbs of an episode from the episodes above it, each
  // item named as it was in its own run.
  function chain(e: Episode): Crumb[] {
    const out: Crumb[] = [];
    for (let x: Episode | null = e; x; x = x.parent) out.unshift({ key: x.key, label: x.title });
    return out;
  }

  // ---- how a row says itself ----

  // TAGS is the tag a row of each kind shows; a call shows its source.
  const TAGS: Record<string, string> = { thought: 'think', message: 'msg', output: 'out', file: 'file', result: 'result', stderr: 'err', question: 'ask', answer: 'answer', task: 'task' };
  export function tag(w: Row): string {
    if (w.kind === 'call') return w.source === 'shell' ? '$' : w.source === 'agent' ? 'tool' : w.source;
    return TAGS[w.kind] || w.kind;
  }
  export function tail(w: Row): Tail {
    if (w.kind === 'call') {
      if (!w.end) return { text: '⋯', cls: '' };
      const t = w.source === 'shell' && /^exit 0$/.test(w.end.text) ? '' : w.end.text;
      return { text: (w.failed ? '✗ ' : '✓ ') + t + (w.began && w.ended !== w.began ? ' · ' + F.elapsed(w.began, w.ended) : ''), cls: w.failed ? 'bad' : 'ok' };
    }
    if (w.kind === 'result') return { text: w.failed ? '✗' : '', cls: w.failed ? 'bad' : '' };
    if (w.kind === 'thought' || w.kind === 'message') return { text: F.elapsed(w.began, w.ended), cls: '' };
    if (w.kind === 'output') return { text: '✗', cls: 'bad' };
    return { text: '', cls: '' };
  }
  export function text(w: Row): string {
    if (w.kind !== 'output') return w.text;
    const n = (w.lines || []).length;
    return 'failed output, ' + n + (n === 1 ? ' line' : ' lines');
  }
  export function shape(kind: string | null | undefined, px?: number): string {
    return looprail.kit.mini(kind || 'shell', px || 20);
  }

  // ---- the head ----

  function scopeHTML(): string {
    let h = '<button type="button" class="tr-cr' + (S.scope ? '' : ' is-here') + '" data-act="scope" data-scope="">run</button>';
    if (S.scope) {
      crumbs(S.scope).forEach((c) => {
        h +=
          '<span class="tr-sep">▸</span><button type="button" class="tr-cr' +
          (c.key === S.scope ? ' is-here' : '') +
          '" data-act="scope" data-scope="' +
          esc(c.key) +
          '">' +
          esc(c.label) +
          '</button>';
      });
      h += '<button type="button" class="tr-cr tr-x" data-act="scope" data-scope="" title="Show the whole run" aria-label="Show the whole run">✕</button>';
    }
    return h;
  }

  // ---- the jump index ----

  function path(e: Episode): string {
    return chain(e)
      .map((c) => c.label)
      .join(' ▸ ');
  }

  // said is what the index names an item episode e by: its value when the
  // run cut an object or a list short, which looprail.trailNames reads
  // field by field, else its title, so a string cut short is named as its
  // item is, never by its cut JSON.
  function said(e: Episode): string {
    const r = e.item && e.item.raw;
    if (typeof r !== 'string') return e.title;
    try {
      JSON.parse(r);
      return e.title;
    } catch {
      return looprail.loopback.cutShort(r) ? r : e.title;
    }
  }

  // index is the failures and send-backs of the run grouped as the jump
  // index lists them: a failure under the step that failed, a send-back
  // under the step it sent the run back to, the groups by their first
  // entry and each group's entries oldest first. An entry names the item it
  // ran for and its run when its step ran more than once.
  function index(m: Model): JumpGroup[] {
    const marks: { e: Episode; back: Back | null; t: number; n: number }[] = [];
    m.all.forEach((e) => {
      const t = time(e.finished) || e.last;
      if (e.bad && !e.kids.some((k) => k.bad)) marks.push({ e, back: null, t, n: marks.length });
      if (e.back) marks.push({ e, back: e.back, t, n: marks.length });
    });
    marks.sort((a, b) => a.t - b.t || (a.back ? 1 : 0) - (b.back ? 1 : 0) || a.n - b.n);
    const groups: JumpGroup[] = [];
    const by = new Map<string, JumpGroup>();
    marks.forEach((x) => {
      const e = x.e;
      const s = e.item && e.parent ? e.parent : e;
      const key = s.key.replace(/\[\d+\]/g, '');
      let at: Episode | null = null;
      for (let y: Episode | null = e; y && !at; y = y.parent) if (y.item) at = y;
      const back = x.back;
      const id = back ? 'b:' + back.to : 'f:' + key;
      let g = by.get(id);
      if (!g) {
        g = { id, back: !!back, title: back ? back.to : s.title, tip: back ? 'sent back to ' + back.to : key + ' failed', rows: [] };
        by.set(id, g);
        groups.push(g);
      }
      const item = TN.named(at ? said(at) : '');
      g.rows.push({
        id: back ? e.id + '~back' : e.id,
        ep: e.id,
        back: !!back,
        t: x.t,
        lead: back ? s.title : '',
        item,
        run: s.many ? 'r' + s.loop : '',
        loop: s.loop,
        tip: back ? path(e) + ' sent the run back to ' + back.to : path(e) + ' failed',
        name: '',
      });
    });
    // A group leaves out the path all its items end in.
    groups.forEach((g) => {
      const end = TN.tail(g.rows.filter((r) => r.item.text && !r.item.raw).map((r) => r.item.text));
      g.rows.forEach((r) => {
        const it = !r.item.raw && end ? r.item.text.slice(0, r.item.text.length - end.length) : r.item.text;
        r.name = TN.entry(r.lead, it, r.run, r.loop);
      });
    });
    return groups;
  }

  // jumpHTML is the jump bar: one line counting the failures and
  // send-backs, and below it, once opened, the index of them, which
  // scrolls within itself.
  function jumpHTML(m: Model): string {
    const groups = index(m);
    let fails = 0;
    let backs = 0;
    if (!groups.length) return '';
    groups.forEach((g) => {
      if (g.back) backs += g.rows.length;
      else fails += g.rows.length;
    });
    let h =
      '<div class="tr-jbar"><span class="tr-jl">jump:</span>' +
      (fails ? '<span class="tr-jc" title="' + fails + (fails === 1 ? ' failure' : ' failures') + '"><span class="tr-jx">✗</span> ' + fails + '</span>' : '') +
      (backs ? '<span class="tr-jc" title="' + backs + (backs === 1 ? ' send-back' : ' send-backs') + '"><span class="tr-jb">↩</span> ' + backs + '</span>' : '') +
      '<button type="button" class="tr-jo" data-act="jindex" aria-expanded="' +
      S.index +
      '">' +
      (S.index ? '▾ hide index' : '▸ show index') +
      '</button></div>';
    if (!S.index) return h;
    h += '<div class="tr-jidx" role="group" aria-label="Failures and send-backs">';
    groups.forEach((g) => {
      const shut = S.shut.has(g.id);
      h +=
        '<button type="button" class="tr-jg" data-act="jgroup" data-group="' +
        esc(g.id) +
        '" aria-expanded="' +
        !shut +
        '" title="' +
        esc(g.tip) +
        '">' +
        '<span class="tr-jt">' +
        (shut ? '▸' : '▾') +
        '</span>' +
        (g.back ? '<span class="tr-jb">↩</span>' : '<span class="tr-jx">✗</span>') +
        '<span class="tr-jw">' +
        esc(TN.cut(g.title)) +
        '</span><span class="tr-jn">(' +
        g.rows.length +
        ')</span></button>';
      if (shut) return;
      g.rows.forEach((r) => {
        const here = !!S.sel && S.sel.id === r.id;
        h +=
          '<div class="tr-ji' +
          (here ? ' is-cur' : '') +
          '"><button type="button" class="tr-jump" data-act="jump" data-' +
          (r.back ? 'back' : 'ep') +
          '="' +
          esc(r.ep) +
          '" title="' +
          esc(r.tip) +
          '"' +
          (here ? ' aria-current="true"' : '') +
          '>' +
          '<span class="tr-jw" title="' +
          esc(r.name) +
          '">' +
          esc(TN.cut(r.name)) +
          '</span><span class="tr-jtime">' +
          (r.t ? clock(r.t) : '') +
          '</span></button>' +
          (r.item.raw ? '<span class="tr-jraw">' + looprail.json.value(looprail.json.parse(r.item.raw), { label: 'the raw value of ' + r.name, chip: '{…}' }) + '</span>' : '') +
          '</div>';
      });
    });
    return h + '</div>';
  }

  function set(el: HTMLElement, h: string): void {
    if (el.dataset.h !== h) {
      const back = looprail.json.held(el);
      el.innerHTML = h;
      el.dataset.h = h;
      back(el);
    }
  }

  // keyOf is a selector for a control of the jump bar, to find it again
  // once the bar is drawn anew.
  function keyOf(el: HTMLElement): string {
    const d = el.dataset;
    let sel = '[data-act="' + d.act + '"]';
    if (!d.act) return '';
    ['ep', 'back', 'group', 'raw'].forEach((k) => {
      const v = d[k];
      if (given(v)) sel += '[data-' + k + '="' + v.replace(/["\\]/g, '\\$&') + '"]';
    });
    return sel;
  }

  // paintJumps draws the jump bar, keeping where its index was scrolled to
  // and which of its controls had the focus.
  function paintJumps(u: Ui, m: Model): void {
    let ix = u.jumps.querySelector('.tr-jidx');
    const top = ix ? ix.scrollTop : 0;
    const a = document.activeElement as HTMLElement | null;
    const focus = a && a !== document.body && u.jumps.contains(a) ? keyOf(a) : '';
    set(u.jumps, jumpHTML(m));
    ix = u.jumps.querySelector('.tr-jidx');
    if (ix) ix.scrollTop = top;
    const f = focus ? u.jumps.querySelector<HTMLElement>(focus) : null;
    if (f && f !== document.activeElement) f.focus({ preventScroll: true });
  }

  function paintHead(u: Ui, m: Model): void {
    set(u.scopeBar, scopeHTML());
    paintJumps(u, m);
    u.followBtn.textContent = S.follow ? 'following' : 'paused';
    u.followBtn.classList.toggle('is-on', S.follow);
    u.followBtn.setAttribute('aria-pressed', String(S.follow));
    u.viewsEl.hidden = registry.length < 2;
    set(
      u.viewsEl,
      registry
        .map(
          (v) =>
            '<button type="button" class="tr-b' +
            (v === active ? ' is-on' : '') +
            '" data-act="view" data-view="' +
            esc(v.name) +
            '" aria-pressed="' +
            (v === active) +
            '">' +
            esc(v.label || v.name) +
            '</button>',
        )
        .join(''),
    );
    u.pill.hidden = S.follow || S.fresh <= 0;
    u.pill.textContent = '↓ ' + S.fresh + ' new';
  }

  // peek names the episode that runs, for the phone's peek bar.
  function peek(m: Model): void {
    const run = m.all
      .filter((e) => e.live && !e.kids.some((k) => k.live))
      .sort((a, b) => (activity.get(b.id) || time(b.started) || 0) - (activity.get(a.id) || time(a.started) || 0))[0];
    let words: string;
    let kind: string | undefined | null = null;
    if (run) {
      const r = rowsOf(run.id);
      const w = r[r.length - 1];
      words =
        chain(run)
          .map((c) => c.label)
          .join(' ▸ ') +
        ' · ' +
        (run.state === 'asking'
          ? L.says('asking')
          : !w
            ? L.says(run.state)
            : w.kind === 'thought'
              ? 'thinking…'
              : w.kind === 'message'
                ? 'writing…'
                : text(w).split('\n')[0].slice(0, 60));
      kind = run.kind;
    } else words = 'Trail · ' + (L.over() ? 'the run is over' : m.all.length ? 'nothing runs' : 'the run is starting');
    const now = (kind || '') + '|' + words;
    if (now === told) return;
    told = now;
    P.peek(peekOf('tr-peek' + (run ? ' st-' + run.state : ''), kind, words));
  }

  // peekOf is what the phone's peek bar says: the shape of kind, when it
  // has one, and the words, in a span of the class cls.
  export function peekOf(cls: string, kind: string | null | undefined, words: string): HTMLSpanElement {
    const span = document.createElement('span');
    span.className = cls;
    span.innerHTML = (kind ? shape(kind, 22) : '') + '<span class="tr-peek-t">' + esc(words) + '</span>';
    return span;
  }

  // ---- drawing ----

  // anchorOf is the first header or row below the stuck headers, which a
  // paused trail keeps where it is.
  function anchorOf(u: Ui): Anchor | null {
    const top = u.body.getBoundingClientRect().top;
    const els = u.host.querySelectorAll<HTMLElement>('[data-key]');
    for (let i = 0; i < els.length; i++) {
      const d = els[i].dataset;
      const r = els[i].getBoundingClientRect();
      if (r.bottom > top + 96) return { id: d.ep || d.back || d.id, ep: d.ep || idOf(d.key, d.loop), off: r.top - top };
    }
    return null;
  }

  function find(id: string | null | undefined): HTMLElement | null {
    if (!id || !ui) return null;
    const esc0 = id.replace(/["\\]/g, '\\$&');
    return ui.host.querySelector<HTMLElement>('[data-ep="' + esc0 + '"], [data-back="' + esc0 + '"]') || ui.host.querySelector<HTMLElement>('[data-id="' + esc0 + '"]');
  }

  function scrollBody(y: number): void {
    if (!ui) return;
    ui.body.scrollTop = y;
    mine = ui.body.scrollTop;
  }

  function draw(): void {
    queued = false;
    // A collapsed trail does no work until it opens again.
    if (!ui || !active || P.collapsed()) return;
    const u = ui;
    const v = active;
    const body = u.body;
    // A reader who scrolled up since the last draw pauses it, before the
    // scroll event says so.
    if (S.follow && body.scrollTop < mine - 2 && !atBottom(body)) setFollow(false);
    const a = S.follow ? null : anchorOf(u);
    const m = build();
    const f = frame(m, a ? a.ep : null);
    drawn = { roots: roots0(m).filter((e) => f.list.indexOf(e) >= 0), list: f.list, byId: m.byId, all: m.all };
    if (S.sel && S.sel.ep) S.sel.ep = m.byId.get(S.sel.ep.id) || S.sel.ep;
    f.open.forEach(need);
    prune(new Set(f.open.map((e) => e.id)));
    v.draw(u.host, drawn, looprail.trail);
    // The view may have drawn into a host it made anew.
    const host = u.host;
    host.querySelectorAll('.is-sel').forEach((el) => {
      el.classList.remove('is-sel');
    });
    const sel = S.sel && find(S.sel.id);
    if (sel) sel.classList.add('is-sel');
    // What a jump reached flashes, for as long as FLASH lasts.
    if (S.flash && Date.now() >= S.flash.until) S.flash = null;
    const lit = S.flash && find(S.flash.id);
    host.querySelectorAll('.is-flash').forEach((el) => {
      if (el !== lit) el.classList.remove('is-flash');
    });
    if (lit) lit.classList.add('is-flash');
    host.querySelectorAll<HTMLElement>('[data-started]').forEach((t) => {
      t.textContent = F.elapsed(t.dataset.started);
    });
    if (S.follow) scrollBody(body.scrollHeight);
    else if (a) {
      const back = find(a.id);
      if (back) scrollBody(body.scrollTop + back.getBoundingClientRect().top - body.getBoundingClientRect().top - a.off);
    }
    paintHead(u, m);
    peek(m);
    document.dispatchEvent(new CustomEvent<Detail>('looprail-trail', { detail: { view: v.name } }));
  }

  function queue(): void {
    if (queued || !ui) return;
    queued = true;
    requestAnimationFrame(draw);
  }

  // ---- what the reader does ----

  function setFollow(on: unknown): void {
    const want = !!on;
    if (want === S.follow) {
      if (want) queue();
      return;
    }
    S.follow = want;
    if (want) {
      S.fresh = 0;
      S.frozen = null;
      S.focus = null;
    } else {
      const frozen = new Map<string, number>();
      drawn.list.forEach((e, i) => {
        frozen.set(e.id, i);
      });
      S.frozen = frozen;
    }
    queue();
  }

  function setScope(k: string | null | undefined): void {
    S.scope = k || '';
    S.focus = null;
    queue();
  }

  // unhide opens what hides an episode: its scope, the folds of the
  // episodes above it, the quiet fold and the cap of its for_each.
  function unhide(e: Episode): void {
    if (S.scope && !drawn.all.some((x) => x.key === S.scope && inside(e, x.id))) S.scope = '';
    for (let c: Episode = e, x = e.parent; x; c = x, x = x.parent) {
      S.opened.set(x.id, true);
      lay(x);
      if (x.shown.indexOf(c) >= 0) continue;
      if (x.folds.length) S.quiet.add(x.id);
      S.more.add(x.id);
    }
  }

  function selectEp(e: Episode): Sel {
    const s: Sel = { id: e.id, ep: e, header: true };
    S.sel = s;
    S.focus = e.id;
    setFollow(false);
    return s;
  }

  function into(id: string): boolean {
    draw();
    const el = find(id);
    if (!el || !ui) return false;
    const body = ui.body;
    const r = el.getBoundingClientRect();
    const b = body.getBoundingClientRect();
    scrollBody(body.scrollTop + r.top - b.top - Math.max(0, (b.height - r.height) / 3));
    return true;
  }

  // reveal selects an episode's header, or with back the divider of its
  // send-back, and scrolls to it.
  export function reveal(epId: string, back?: boolean): boolean {
    const e = drawn.byId && drawn.byId.get(epId);
    if (!e) return false;
    unhide(e);
    S.opened.delete(e.id);
    const s = selectEp(e);
    if (back) s.id = e.id + '~back';
    return into(s.id);
  }

  function heldRow(id: string): { run: string; row: Row } | null {
    let out: { run: string; row: Row } | null = null;
    kept.forEach((h, run) => {
      if (out || !h.ids.has(id)) return;
      const w = rowsOf(run).filter((x) => x.ids.indexOf(id) >= 0)[0];
      if (w) out = { run, row: w };
    });
    return out;
  }

  function selectRow(run: string, w: Row): boolean {
    const e = drawn.byId.get(run);
    if (!e) return false;
    unhide(e);
    S.opened.set(e.id, true);
    const r = rowsOf(run);
    const back = r.length - r.indexOf(w);
    if (back > (S.windows.get(run) || PER)) S.windows.set(run, back + 5);
    S.sel = { id: w.id, ep: e, header: false };
    S.focus = e.id;
    setFollow(false);
    return into(w.id);
  }

  export function select(id: string): Promise<boolean> {
    const got = heldRow(id);
    if (got && drawn.byId.get(got.run)) return Promise.resolve(selectRow(got.run, got.row));
    return R.search.page({}, { around: id, limit: 3 }).then((p) => {
      const rec = p.records.filter((r) => R.id(r) === id)[0];
      const e = rec && drawn.byId.get(R.runOf(rec));
      if (!e) return false;
      return fetchPage(e, { around: id }).then(() => {
        const again = heldRow(id);
        return again ? selectRow(again.run, again.row) : reveal(e.id);
      });
    });
  }

  function what(w: Row | null): { what: looprail.nodes.What; file?: string } {
    if (!w) return { what: 'detail' };
    if (w.kind === 'output') return { what: 'failure' };
    if (w.kind === 'file') return { what: 'files', file: w.text };
    return { what: 'stream' };
  }

  // openNode shows the node of an episode on the Line; quiet when a click
  // only selected it, so the modal of its details stays shut.
  function openNode(e: Episode | null, w: Row | null, quiet?: boolean): HTMLElement | null {
    const N = looprail.nodes;
    if (!N || !e) return null;
    const how: { what: looprail.nodes.What; file?: string } = w ? what(w) : { what: e.bad ? 'failure' : 'detail' };
    return N.open(e.key, e.loop, how.what, how.file, quiet);
  }

  function rowAt(el: HTMLElement): { e: Episode; w: Row | null } | null {
    const d = el.dataset;
    const e = drawn.byId.get(d.ep || idOf(d.key, d.loop));
    if (!e) return null;
    const w = d.ep || d.back ? null : rowsOf(e.id).filter((x) => x.id === el.dataset.id)[0] || null;
    return { e, w };
  }

  function more(e: Episode, later: boolean): void {
    const r = rowsOf(e.id);
    const win = S.windows.get(e.id) || PER;
    if (later) {
      const h = kept.get(e.id);
      const last = h && h.recs[h.recs.length - 1];
      if (last) void fetchPage(e, { after: R.id(last) });
      return;
    }
    if (r.length > win) {
      S.windows.set(e.id, win + STEP);
      queue();
      return;
    }
    const h0 = kept.get(e.id);
    const first = h0 && h0.recs[0];
    S.windows.set(e.id, win + STEP);
    void fetchPage(e, first ? { before: R.id(first) } : null);
  }

  function flip(set0: Set<string>, id: string): void {
    if (set0.has(id)) set0.delete(id);
    else set0.add(id);
  }

  function act(b: HTMLElement, ev: Event): void {
    const x = b.closest<HTMLElement>('[data-key]');
    const at = x ? rowAt(x) : null;
    const ep = b.dataset.ep ? drawn.byId.get(b.dataset.ep) : undefined;
    switch (b.dataset.act) {
      case 'fold':
        if (at) {
          S.opened.set(at.e.id, !at.e.open);
          queue();
        }
        break;
      case 'quiet':
        if (ep) {
          flip(S.quiet, ep.id);
          queue();
        }
        break;
      case 'more':
        if (ep) {
          S.more.add(ep.id);
          queue();
        }
        break;
      case 'scope':
        setScope(b.dataset.scope);
        break;
      case 'earlier':
      case 'later':
        if (ep) more(ep, b.dataset.act === 'later');
        break;
      case 'show':
        if (ep) {
          S.focus = ep.id;
          setFollow(false);
          queue();
        }
        break;
      case 'expand':
      case 'all':
        flip(b.dataset.act === 'all' ? S.all : S.expanded, b.dataset.row || '');
        queue();
        break;
      case 'jump': {
        const to = b.dataset.back || b.dataset.ep || '';
        // A flash already lit starts again: the reflow ends its animation.
        if (ui) {
          ui.host.querySelectorAll<HTMLElement>('.is-flash').forEach((el) => {
            el.classList.remove('is-flash');
            void el.offsetWidth;
          });
        }
        S.flash = { id: b.dataset.back ? to + '~back' : to, until: Date.now() + FLASH };
        reveal(to, !!b.dataset.back);
        break;
      }
      case 'jindex':
        S.index = !S.index;
        queue();
        break;
      case 'jgroup':
        flip(S.shut, b.dataset.group || '');
        queue();
        break;
      case 'view':
        show(b.dataset.view || '');
        break;
      case 'follow':
        setFollow(!S.follow);
        break;
      case 'pill':
        bottom();
        break;
    }
    ev.stopPropagation();
  }

  // selOf selects the header, divider or row el, of the episode and row at:
  // a row whose record no episode holds, such as a step record a view
  // draws, by its id.
  function selOf(el: HTMLElement, at: { e: Episode; w: Row | null }): void {
    const d = el.dataset;
    if (at.w) {
      S.sel = { id: at.w.id, ep: at.e, header: false };
      S.focus = at.e.id;
    } else if (!d.ep && !d.back && d.id) {
      S.sel = { id: d.id, ep: at.e, header: false };
      S.focus = at.e.id;
    } else S.sel = { id: d.back || at.e.id, ep: at.e, header: true };
  }

  function click(ev: MouseEvent): void {
    if (!ui) return;
    const t = ev.target as Element;
    // A value chip opens the value viewer and leaves the row, the follow and
    // the Line as they are.
    if (t.closest('.jv-chip')) return;
    const b = t.closest<HTMLElement>('[data-act]');
    if (b && (ui.head.contains(b) || ui.body.contains(b))) {
      act(b, ev);
      return;
    }
    const x = t.closest<HTMLElement>('[data-key]');
    if (!x || !ui.body.contains(x)) return;
    const at = rowAt(x);
    if (!at) return;
    selOf(x, at);
    setFollow(false);
    draw();
    openNode(at.e, at.w, true);
  }

  // ---- the selection, by what is drawn ----

  // STUCK is the room the stuck headers take at the top of the body.
  const STUCK = 96;

  function marks(): HTMLElement[] {
    return ui ? Array.from(ui.host.querySelectorAll<HTMLElement>('[data-key]')) : [];
  }
  function epOf(el: HTMLElement): string {
    return el.dataset.ep || idOf(el.dataset.key, el.dataset.loop);
  }
  function indexOf(els: HTMLElement[]): number {
    const cur = S.sel ? find(S.sel.id) : null;
    return cur ? els.indexOf(cur) : -1;
  }

  // near scrolls the selection into sight when it is out of it.
  function near(): void {
    const el = S.sel && find(S.sel.id);
    if (!el || !ui) return;
    const body = ui.body;
    const r = el.getBoundingClientRect();
    const b = body.getBoundingClientRect();
    const stuck = el.dataset.ep ? 0 : Math.min(STUCK, b.height / 3);
    if (r.top < b.top + stuck) scrollBody(body.scrollTop + r.top - b.top - stuck);
    else if (r.bottom > b.bottom) scrollBody(body.scrollTop + Math.min(r.bottom - b.bottom + 8, r.top - b.top - stuck));
  }

  // pick selects a header, divider or row that is drawn.
  function pick(el: HTMLElement | undefined): boolean {
    const at = el && rowAt(el);
    if (!el || !at) return false;
    selOf(el, at);
    setFollow(false);
    draw();
    near();
    return true;
  }

  // inSight is the index of the first of els below the stuck headers.
  function inSight(u: Ui, els: HTMLElement[]): number {
    const top = u.body.getBoundingClientRect().top + STUCK;
    for (let i = 0; i < els.length; i++) if (els[i].getBoundingClientRect().bottom > top) return i;
    return els.length - 1;
  }

  export function step(n: number): boolean {
    const els = marks();
    if (!els.length || !ui) return false;
    const i = indexOf(els);
    let to: number;
    if (!isFinite(n)) to = n > 0 ? els.length - 1 : 0;
    else if (i < 0) to = inSight(ui, els);
    else to = Math.max(0, Math.min(els.length - 1, i + n));
    return pick(els[to]);
  }

  // move selects the next or previous start of an episode: a header, or
  // in a view with none, a row whose episode is not the one before it.
  export function move(dir: number): boolean {
    const els = marks();
    const heads = els.some((el) => el.dataset.ep);
    const starts: number[] = [];
    els.forEach((el, j) => {
      if (heads ? el.dataset.ep : !el.dataset.back && (!j || epOf(els[j - 1]) !== epOf(el))) starts.push(j);
    });
    if (!starts.length) return false;
    const i = indexOf(els);
    let to: number | undefined;
    if (i < 0) to = dir > 0 ? starts[0] : starts[starts.length - 1];
    else if (dir > 0) to = starts.filter((j) => j > i)[0];
    else to = starts.filter((j) => j < i).pop();
    return to === undefined ? false : pick(els[to]);
  }

  export function toggle(): boolean {
    if (!S.sel) return false;
    const e = drawn.byId.get(S.sel.ep.id) || S.sel.ep;
    S.opened.set(e.id, !e.open);
    S.sel = { id: e.id, ep: e, header: true };
    setFollow(false);
    draw();
    near();
    return true;
  }

  function atBottom(body: HTMLElement): boolean {
    return body.scrollHeight - body.scrollTop - body.clientHeight < 24;
  }

  function scrolled(): void {
    if (!ui) return;
    const body = ui.body;
    if (Math.abs(body.scrollTop - mine) < 2) return;
    const end = atBottom(body);
    if (end && !S.follow) setFollow(true);
    else if (!end && S.follow && body.scrollTop < mine) setFollow(false);
    mine = body.scrollTop;
  }

  // ---- mounting ----

  function mount(): void {
    if (ui || (!L.all().length && !L.records().length)) return;
    const m = P.mount();
    if (!m) return;
    const head = m.head;
    const body = m.body;
    head.innerHTML =
      '<div class="tr-l1"><span class="tr-title">Trail</span><nav class="tr-scope" aria-label="What the trail shows"></nav>' +
      '<span class="tr-views" role="group" aria-label="Views" hidden></span><button type="button" class="tr-b tr-follow" data-act="follow">following</button></div>' +
      '<div class="tr-slot"></div><div class="tr-jumps"></div>';
    body.innerHTML = '<div class="tr-host"></div><button type="button" class="tr-pill" data-act="pill" hidden></button>';
    const part = (root: HTMLElement, sel: string): HTMLElement => root.querySelector(sel) as HTMLElement;
    ui = {
      head,
      body,
      scopeBar: part(head, '.tr-scope'),
      jumps: part(head, '.tr-jumps'),
      followBtn: part(head, '.tr-follow'),
      viewsEl: part(head, '.tr-views'),
      slot: part(head, '.tr-slot'),
      host: part(body, '.tr-host'),
      pill: part(body, '.tr-pill'),
    };
    head.addEventListener('click', click);
    body.addEventListener('click', click);
    body.addEventListener('scroll', scrolled, { passive: true });
    document.body.classList.add('has-trail');
    queue();
  }

  // ---- what it gives other scripts ----

  // It answers the trail, so a caller can chain on it.
  export function view(name: string, def: Omit<View, 'name'>): typeof looprail.trail {
    const v: View = Object.assign({ name }, def);
    registry = registry.filter((x) => x.name !== name).concat([v]);
    if (!active || active.name === name) active = v;
    queue();
    return looprail.trail;
  }
  export function views(): string[] {
    return registry.map((v) => v.name);
  }
  export function show(name: string): boolean {
    const v = registry.filter((x) => x.name === name)[0];
    if (v && v !== active) {
      active = v;
      // Each view draws into a host of its own making.
      if (ui) {
        const host = document.createElement('div');
        host.className = 'tr-host';
        ui.host.replaceWith(host);
        ui.host = host;
      }
      queue();
    }
    return !!v;
  }
  export function current(): string | null {
    return active ? active.name : null;
  }
  export function model(): Model {
    return drawn;
  }
  export function rows(): Mark[] {
    if (!ui) return [];
    const by = new Map<string, Map<string, Row>>();
    return Array.from(ui.host.querySelectorAll<HTMLElement>('[data-key][data-id]:not([data-ep])'), (el) => {
      const d = el.dataset;
      const id = d.id as string;
      const run = idOf(d.key, d.loop);
      let m = by.get(run);
      if (!m) {
        const ws = new Map<string, Row>();
        rowsOf(run).forEach((w) => {
          ws.set(w.id, w);
        });
        by.set(run, ws);
        m = ws;
      }
      const w = m.get(id);
      return { id, ids: w ? w.ids.slice() : [id], key: d.key as string, loop: +(d.loop as string), el };
    });
  }
  export function held(id: string): Row[] {
    return rowsOf(id);
  }
  export function selected(): Selected | null {
    if (!S.sel) return null;
    return { id: S.sel.id, key: S.sel.ep.key, loop: S.sel.ep.loop, header: S.sel.header, el: find(S.sel.id) };
  }
  export function unselect(): void {
    S.sel = null;
    S.focus = null;
    queue();
  }
  export function open(): HTMLElement | null {
    const s = S.sel;
    if (!s) return null;
    const w = s.header ? null : rowsOf(s.ep.id).filter((x) => x.id === s.id)[0] || null;
    return openNode(s.ep, w);
  }
  export function fold(key: string, loop: number, opened: unknown): void {
    S.opened.set(idOf(key, loop), !!opened);
    queue();
  }
  export function scope(k?: string): string {
    if (k !== undefined) setScope(k);
    return S.scope;
  }
  export function follow(on?: unknown): boolean {
    if (on !== undefined) setFollow(on);
    return S.follow;
  }
  export function top(): void {
    setFollow(false);
    draw();
    scrollBody(0);
  }
  export function bottom(): void {
    setFollow(true);
    draw();
  }
  export function slot(): HTMLElement | null {
    return ui ? ui.slot : null;
  }
  export function steps(): boolean {
    return !!(active && active.steps);
  }
  export function expanded(id: string): boolean {
    return S.expanded.has(id);
  }
  export function whole(id: string): boolean {
    return S.all.has(id);
  }
  export function repaint(): void {
    queue();
  }

  L.onRecord(heard);
  // The rows of a step that moved to an earlier loop are that loop's:
  // its episode under the old name starts again.
  document.addEventListener('looprail-moved', (e) => {
    const k = (e as CustomEvent<{ from: string }>).detail.from;
    Array.from(kept.keys()).forEach((id) => {
      if (id.indexOf(k + '~') === 0 || id.indexOf(k + '[') === 0) kept.delete(id);
    });
    queue();
  });
  R.onChange(() => {
    queue();
  });
  L.onPaint(() => {
    if (!ui) mount();
    else queue();
  });
  document.addEventListener('looprail-panel', () => {
    if (ui) queue();
  });
  setInterval(() => {
    if (!ui) return;
    ui.host.querySelectorAll<HTMLElement>('[data-started]').forEach((t) => {
      t.textContent = F.elapsed(t.dataset.started);
    });
  }, 1000);
}
