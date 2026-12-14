// live-model reads, for the rows of the Line view, what the run reports
// of each for_each step's items and of every step's runs: an item's label,
// state, time, last line and outputs; the runs a step kept; how often a
// gate sent its run back; and the loops back inside an item's own run. It
// invents nothing: an item exists once the run reported its step's list,
// and a total is only a total the run produced. It also holds what the
// reader opened, closed, filtered and chose on the rows, as
// looprail.items.
//
//   record(v, sel)      The run of step view v shown: the current one, or
//                       the earlier one kept at v.attempts[sel].
//   rounds(v)           The loops of a looprail step v that ran more than
//                       once, oldest first, each { n, name, status,
//                       started, finished, items, latest }, name what the
//                       server calls the loop; none for one that ran once,
//                       which shows no loops.
//   round(v, n)         The run of loop n of v, as record gives one.
//   kid(rec, i)         The prefix of the steps of the run rec of a
//                       looprail step: of its item i, or its own run
//                       without i. A loop of it before its latest has its
//                       steps under its loop path, as w@1[0]/, which
//                       rec.base holds.
//   runs(v)             The runs of v the page can show, oldest first.
//   said(r)             A run of runs(v) in words, as run 2, retry 1.
//   pick(cv, rec)       The run of a child's view cv that ran in rec.
//   indices(rec, rail)  The items of the run rec, by index.
//   item(rec, i, rail)  What the row of item i shows.
//   state(rec, name)    The state of the run rec of the step name.
//   backs(v, rec)       How often the gate of v sent its run back, and the
//                       runs that did.
//   loops(prefix, rec)  The gates under prefix that sent their run back.
//   byItem(l, base)     { items, other }: the gates of loops(base + '[',
//                       rec) by the item of base they are in, and those in
//                       none, so a count leaves none out.
//   where(name, base, rec)  The steps and items of name below base, as the
//                       run rec labelled them, each { step, text, full },
//                       with a label equal to the one before left out.
//   timeline(x, rec)    The rounds of a gate of loops(): for each run of it
//                       that sent the run back, and the round after the
//                       last, its steps from the one it went back to.
//   label(raw, i)       An item's name from its value as JSON, short, as
//                       live-loopback names it.
//   loop(rec)           The engine's loop of the run rec, as records name
//                       it, or null for a step that never ran.
//   on(key, dflt), flip(key, now), sel, filters   What the reader chose.
//   forget(prefix)      Forgets what the reader chose on the toggles whose
//                       keys start with prefix, so they take their default.
//
// The folding rules of a for_each step's items, shared by the rows of the
// Line and the episodes of the trail, with no HTML:
//
//   group(it)           The group an item of item() folds by: notrun,
//                       stopped, or its state.
//   tally(items)        How many items each group has.
//   layout(items, rail) { first, folds }: the items shown first, in order,
//                       and the groups folded away, each { group, words,
//                       items }.
//   filtered(items)     Whether the rows have a filter.
//   matches(it, typed)  Whether a filter's text keeps the item.
//   quiet(rec, items, loops)  Whether a stop folds its rows: settled, with
//                       none failed or asking and no loop back inside.
namespace looprail.items {
  // Run is a run of a step the rows show, as record and round give it:
  // the step view v, and what src, the run itself, says. cur is set for
  // the step's current run, and sel is the index of an earlier one in
  // v.attempts. base is the prefix the steps of a looprail step's loop
  // before its latest are named under, and count how many items a loop
  // the run kept no try of had.
  export interface Run {
    v: LooprailStepView;
    cur: boolean;
    sel: number | null;
    status?: string;
    labels: string[] | null;
    items: LooprailItemView[];
    lines: Record<number, LooprailLiveLine[]>;
    begun: Record<number, string>;
    recent: LooprailLiveLine[];
    started?: string;
    finished?: string;
    outputs?: Record<string, unknown>;
    error?: string;
    output?: string;
    outcome?: string;
    retry: number;
    feedback?: string;
    // src is the step view itself for its current run, which reads as an
    // attempt with no loop.
    src: LooprailAttemptView;
    base?: string;
    count?: number;
  }

  // Round is a loop of a looprail step, as rounds gives it.
  export interface Round {
    n: number;
    name: string;
    status?: string;
    started?: string;
    finished?: string;
    items: number;
    latest: boolean;
  }

  // RunRef is a run of a step, as runs gives it: sel is its index in the
  // step's attempts, or null for the current run, n the engine's run of
  // the step and retry the person's retry within it.
  export interface RunRef {
    sel: number | null;
    n?: number;
    retry: number;
    status?: string;
  }

  // Item is what the row of an item shows, as item gives it. raw is its
  // value as JSON, label its name and title the name whole for a hover;
  // from and to are when it started and ended, and last its last line.
  export interface Item {
    index: number;
    raw: string | null | undefined;
    label: string;
    title: string;
    status: string;
    notRun: boolean;
    from: string | null;
    to: string | null;
    stopped: boolean;
    last: string;
    error: string | null | undefined;
    outcome: string | null | undefined;
    outputs: Record<string, unknown> | null | undefined;
    lines: LooprailLiveLine[];
    retries: number;
    // until is the condition an item that waits on one waits on, else empty.
    until: string;
  }

  // Foldable is what the folding rules read of an item: the trail folds
  // its own items by them too.
  export type Foldable = Pick<Item, 'index' | 'label' | 'status' | 'notRun' | 'stopped'>;

  // Fold is a group of items folded away, words its name.
  export interface Fold<T extends Foldable = Item> {
    group: string;
    words: string;
    items: T[];
  }

  export interface Layout<T extends Foldable = Item> {
    first: T[];
    folds: Fold<T>[];
  }

  // NamedStep is a step view the run named, as every view under a prefix
  // is.
  export type NamedStep = LooprailStepView & { name: string };

  // Sent is a kept run of a gate that sent its run back, by its index in
  // the gate's attempts.
  export interface Sent {
    sel: number;
    run: LooprailAttemptView;
  }

  export interface Backs {
    n: number;
    more: boolean;
    last: Sent | null;
    sent: Sent[];
  }

  // Gate is a gate that sent its run back, as loops gives it: v its view,
  // step and to its step and its on_fail step as the Line draws them, n
  // how often it sent the run back, at least, when more is set, and max
  // its max_loops.
  export interface Gate {
    v: NamedStep;
    step: LooprailDesignStep;
    to: LooprailDesignStep | null;
    n: number;
    more: boolean;
    max: number | null | undefined;
    sent: Sent[];
  }

  export interface ByItem {
    items: Record<string, Gate[]>;
    other: Gate[];
  }

  // LapStep is a step of a round of timeline; key and loop open its run.
  export interface LapStep {
    name: string;
    key: string;
    loop: number | null | undefined;
    status: string;
    started?: string;
    finished?: string;
  }

  // Lap is a round of timeline: sent is set for one the gate ended by
  // sending the run back, word says how, and now is set for the round
  // that runs; key and loop open its run.
  export interface Lap {
    n: number;
    steps: LapStep[];
    started: string | null | undefined;
    finished: string | null | undefined;
    sent: boolean;
    word: string;
    now: boolean;
    key: string;
    loop: number | null | undefined;
  }

  const SETTLED = new Set(['passed', 'failed', 'skipped']);
  // A list longer than FOLD folds what passed or waits, and puts what
  // asks, failed, was stopped, runs or waits on its condition FIRST, in
  // that order; a list longer than FILTER has a filter. A looprail step's
  // list folds only what passed.
  const FOLD = 8;
  const FILTER = 12;
  const FIRST = new Map([
    ['asking', 0],
    ['failed', 1],
    ['stopped', 2],
    ['running', 3],
    ['waiting', 4],
  ]);
  const GROUPS: [string, string][] = [
    ['notrun', 'did not run'],
    ['pending', 'waiting'],
    ['passed', 'passed'],
    ['skipped', 'skipped'],
  ];
  const toggles = new Map<string, boolean>();
  export const sel = new Map<string, number>();
  export const filters = new Map<string, string>();

  // live is the core of the live page, read when called, so the rules
  // that need no page load without one.
  function live(): typeof looprail.live {
    return looprail.live;
  }

  // drawn is the Line view the live page paints the run on, read when
  // called: line.js sets it once kit is ready, before the run is painted.
  function drawn(): LooprailLine {
    const line = looprail.line;
    if (!line) throw new Error('live-model: the Line view is not drawn yet');
    return line;
  }

  function given<T>(x: T | null | undefined): x is T {
    return x !== undefined && x !== null;
  }

  function time(t: string | null | undefined): number {
    return t ? Date.parse(t) : NaN;
  }

  export function settled(st: string | null | undefined): boolean {
    return given(st) && SETTLED.has(st);
  }

  export function record(v: LooprailStepView | null | undefined, at?: number | null): Run | null {
    return v ? recordOf(v, at) : null;
  }

  function recordOf(v: LooprailStepView, at?: number | null): Run {
    let a: LooprailAttemptView | undefined;
    let sel: number | null = null;
    if (given(at) && v.attempts && v.attempts[at]) {
      a = v.attempts[at];
      sel = at;
    }
    const src: LooprailAttemptView = a || v;
    const r: Run = {
      v,
      cur: !a,
      sel,
      status: src.status,
      labels: src.labels || null,
      items: src.items || [],
      lines: src.lines || {},
      begun: src.begun || {},
      recent: src.recent || [],
      started: src.started,
      finished: src.finished,
      outputs: src.outputs,
      error: src.error,
      output: src.output,
      outcome: src.outcome,
      retry: src.retry || 0,
      feedback: src.feedback,
      src,
    };
    const n = a ? a.loop : v.loops;
    if (v.kind === 'looprail' && given(n) && (v.earlier || n !== latest(v))) r.base = base(v, n);
    return r;
  }

  // latest is the loop of the looprail step v its run's latest steps are
  // of, and base the prefix the steps of its loop n are named under once
  // a loop after it ran, its loop path with the loop, as wave@1[0]/w@2.
  function latest(v: LooprailStepView): number | undefined {
    const r = v.rounds || [];
    return r.length ? Math.max(v.loops || 0, r[r.length - 1].n) : v.loops;
  }

  function base(v: LooprailStepView, n: number): string {
    return (v.loop_path || v.name) + '@' + n;
  }

  export function rounds(v: LooprailStepView | null | undefined): Round[] {
    if (!v || !v.rounds || v.rounds.length < 2) return [];
    const last = latest(v);
    return v.rounds.map((x) => ({
      n: x.n,
      name: x.name || '',
      status: x.n === last ? v.status : x.status,
      started: x.started,
      finished: x.finished,
      items: x.items || 0,
      latest: x.n === last,
    }));
  }

  // round is the run of loop n of v: the latest try of it v kept, else
  // what its round says, with no items, which its steps then tell.
  export function round(v: LooprailStepView, n: number): Run {
    if (n === latest(v)) return recordOf(v, null);
    const a = v.attempts || [];
    for (let i = a.length - 1; i >= 0; i--) if (a[i].loop === n) return recordOf(v, i);
    const x: Partial<LooprailRoundView> = (v.rounds || []).filter((r) => r.n === n)[0] || {};
    const src: LooprailAttemptView = { loop: n, status: x.status, started: x.started, finished: x.finished };
    return {
      v,
      cur: false,
      sel: null,
      status: x.status || 'pending',
      labels: null,
      items: [],
      lines: {},
      begun: {},
      recent: [],
      started: x.started,
      finished: x.finished,
      retry: 0,
      src,
      base: base(v, n),
      count: x.items || 0,
    };
  }

  export function kid(rec: Run, i?: number | null): string {
    const b = rec.base || rec.v.name;
    return given(i) ? b + '[' + i + ']/' : b + '/';
  }

  // runs lists { sel, n, retry, status } for each run of v kept, and the
  // current one last. n is the engine's run of the step, which the server
  // gives each kept run, and retry the person's retry within it. A step
  // sent back and not yet started again waits for its next run, which the
  // engine counts on when it starts it; a person's retry stays in its run.
  // A view with no loops counts on from its last kept run, so the current
  // run never reads as run undefined or run NaN.
  export function runs(v: LooprailStepView | null | undefined): RunRef[] {
    if (!v || !v.attempts || !v.attempts.length) return [];
    const a = v.attempts;
    const last = a[a.length - 1];
    const retried = (v.retry || 0) > (last.retry || 0);
    const next = v.status === 'pending' && !v.started && !retried;
    const kept = given(last.loop) ? last.loop : a.length;
    const n = given(v.loops) ? (next ? v.loops + 1 : v.loops) : retried ? kept : kept + 1;
    return a
      .map((x, i): RunRef => ({ sel: i, n: x.loop, retry: x.retry || 0, status: x.status }))
      .concat([{ sel: null, n, retry: next ? 0 : v.retry || 0, status: v.status }]);
  }

  export function said(r: RunRef): string {
    return 'run ' + r.n + (r.retry ? ', retry ' + r.retry : '');
  }

  // pick is the current run of a child's view for the current run of its
  // parent, else the latest kept run that started within the parent's.
  export function pick(cv: LooprailStepView | null | undefined, rec: Run | null | undefined): Run | null {
    if (!cv) return null;
    if (!rec || rec.cur || rec.base || cv.earlier) return recordOf(cv, null);
    const from = time(rec.started);
    const to = time(rec.finished);
    const all: { started?: string }[] = [...(cv.attempts || []), cv];
    if (isNaN(from)) return null;
    for (let i = all.length - 1; i >= 0; i--) {
      const s = time(all[i].started);
      if (s >= from - 1000 && (isNaN(to) || s <= to + 1000)) return recordOf(cv, i < all.length - 1 ? i : null);
    }
    return null;
  }

  export function label(raw: unknown, i: number): string {
    return loopback.named(raw, i).text;
  }

  // borrow is the first title on the items of the steps of an item's run,
  // for an item with no value of its own, or none with a name in it,
  // which shows as item 1.
  function borrow(kids: Run[]): loopback.Named | null {
    for (const k of kids) {
      const ls = k.labels || [];
      for (let j = 0; j < ls.length; j++) {
        const n = given(ls[j]) && ls[j] !== '' ? loopback.named(ls[j], j) : null;
        if (n && n.title) return n;
      }
    }
    return null;
  }

  function under(prefix: string): NamedStep[] {
    return live()
      .all()
      .filter((v): v is NamedStep => given(v.name) && v.name.indexOf(prefix) === 0);
  }

  // asks is whether an open request names the step name, an item i of it,
  // or a step of that item's run.
  function asks(name: string, i?: number | null): boolean {
    return live()
      .requests()
      .some((r) => {
        if (!r.step) return false;
        if (!given(i)) return r.step === name || r.step.indexOf(name + '[') === 0 || r.step.indexOf(name + '/') === 0;
        return (r.step === name && r.item === i) || r.step.indexOf(name + '[' + i + ']/') === 0;
      });
  }

  export function indices(rec: Run, rail?: boolean): number[] {
    if (rec.labels) return rec.labels.map((_x, i) => i);
    const seen: Record<string, 1> = {};
    rec.items.forEach((it) => {
      seen[it.index] = 1;
    });
    Object.keys(rec.lines).forEach((k) => {
      seen[k] = 1;
    });
    for (let c = 0; c < (rec.count || 0); c++) seen[c] = 1;
    if (rail && (rec.cur || rec.base)) {
      const at = (rec.base || rec.v.name) + '[';
      under(at).forEach((v) => {
        const m = /^(\d+)\]\//.exec(v.name.slice(at.length));
        if (m) seen[m[1]] = 1;
      });
    }
    return Object.keys(seen)
      .map(Number)
      .sort((a, b) => a - b);
  }

  function firstLine(t: string | null | undefined): string {
    return String(t || '').split('\n')[0];
  }

  export function item(rec: Run, i: number, rail?: boolean): Item {
    const it = rec.items.filter((x) => x.index === i)[0] || null;
    const name = rec.v.name || '';
    const kids = rail
      ? under(kid(rec, i))
          .map((cv) => pick(cv, rec))
          .filter((k): k is Run => !!k)
      : [];
    let st = it ? it.status : rec.base && kids.length ? told(kids) : 'pending';
    let from: string | null = rec.begun[i] || null;
    let to: string | null = (it && it.ended) || null;
    const lines = rec.lines[i] || [];
    for (const k of kids) if (k.started && (!from || time(k.started) < time(from))) from = k.started;
    const ran = rail ? kids.some((k) => k.started) : lines.length > 0;
    if (!settled(st)) st = ran && rec.cur && rec.status === 'running' ? 'running' : 'pending';
    if (settled(st) && !to) for (const k of kids) if (k.finished && (!to || time(k.finished) > time(to))) to = k.finished;
    const wait = rec.cur && it && it.wait && !settled(st) ? it.wait : null;
    if (wait) st = 'waiting';
    if (rec.cur && asks(name, i)) st = 'asking';
    const said = lines.filter((l) => l.kind !== 'decision').pop();
    // An item the engine cancelled when another failed fails with the
    // context's error: it was stopped, not wrong.
    const stopped = st === 'failed' && /context canceled/.test((it && it.error) || '');
    const raw = rec.labels ? rec.labels[i] : it && it.label;
    let n = loopback.named(raw, i);
    const b = !given(raw) || raw === '' || n.bare ? borrow(kids) : null;
    if (b) n = { text: b.text, full: 'item ' + (i + 1) + ' · ' + b.full, title: true };
    if (it && it.title) n = { text: it.title, full: 'item ' + (i + 1) + ' · ' + it.title, title: true };
    return {
      index: i,
      raw,
      label: n.text,
      title: n.full,
      status: st,
      notRun: st === 'pending' && settled(rec.status),
      from,
      to: settled(st) ? to : null,
      stopped,
      last: stopped
        ? 'stopped when another item failed'
        : wait
          ? live().waitLine(wait)
          : it && it.error
            ? firstLine(it.error).replace(/^run\[\d+\] \(.*?\):? /, '')
            : said
              ? firstLine(said.text)
              : '',
      error: it && it.error,
      outcome: it && it.outcome,
      outputs: it && it.outputs,
      lines,
      retries: it && it.attempts ? it.attempts.length + (it.dropped || 0) : 0,
      until: (wait && wait.until) || '',
    };
  }

  // told is how the run of an item of a loop before ended, as its steps
  // tell it when the run kept no try of the loop.
  function told(kids: Run[]): string {
    if (kids.some((k) => k.status === 'failed')) return 'failed';
    if (kids.some((k) => k.status === 'running')) return 'running';
    return kids.some((k) => k.status === 'passed') ? 'passed' : 'pending';
  }

  export function state(rec: Run | null | undefined, name: string): string {
    if (!rec) return 'pending';
    if (rec.cur && asks(name)) return 'asking';
    if (rec.cur && live().waiting(rec.v)) return 'waiting';
    return rec.status || 'pending';
  }

  // backs counts the runs of the gate of v that sent its run back: each
  // kept run that failed, or was rejected by a gate whose on_fail goes
  // ahead, and was not followed by a person's retry; within the run rec of
  // a parent, when rec is an earlier one. more is set when runs are no
  // longer kept, so the count is at least n.
  export function backs(v: LooprailStepView | null | undefined, rec?: Run | null): Backs {
    if (!v) return { n: 0, more: false, last: null, sent: [] };
    const a = v.attempts || [];
    const from = rec && !rec.cur ? time(rec.started) : NaN;
    const to = rec && !rec.cur ? time(rec.finished) : NaN;
    const sent: Sent[] = [];
    let last: Sent | null = null;
    a.forEach((x, i) => {
      const next: LooprailAttemptView = a[i + 1] || v;
      const s = time(x.started);
      if (!isNaN(from) && !(s >= from - 1000 && (isNaN(to) || s <= to + 1000))) return;
      if ((x.status === 'failed' || x.outcome === 'rejected') && !((next.retry || 0) > (x.retry || 0))) {
        last = { sel: i, run: x };
        sent.push(last);
      }
    });
    return { n: sent.length, more: !!v.dropped, last, sent };
  }

  export function loops(prefix: string, rec?: Run | null): Gate[] {
    const line = drawn();
    const out: Gate[] = [];
    under(prefix).forEach((v) => {
      const s = given(v.path) ? line.stepAt(v.path) : null;
      if (!s || !s.onFail) return;
      const b = backs(v, rec);
      if (b.n) out.push({ v, step: s, to: line.step(s.onFail.to), n: b.n, more: b.more, max: s.onFail.loops, sent: b.sent });
    });
    return out;
  }

  export function byItem(l: Gate[], base: string): ByItem {
    const items: Record<string, Gate[]> = {};
    const other: Gate[] = [];
    l.forEach((x) => {
      const m = /^(\d+)\]\//.exec(x.v.name.slice(base.length + 1));
      if (m) (items[m[1]] = items[m[1]] || []).push(x);
      else other.push(x);
    });
    return { items, other };
  }

  // where reads each item's label from the run of its step that ran in
  // rec, not the step's latest, which may be of another run.
  export function where(name: string, base: string, rec: Run | null | undefined): loopback.Part[] {
    const parts = name.slice(base.length).split('/');
    const out: loopback.Part[] = [];
    let at = base;
    parts.slice(0, -1).forEach((p) => {
      const m = /^(.*)\[(\d+)\]$/.exec(p);
      if (!m) {
        out.push({ step: p, text: '', full: '' });
        at += p + '/';
        return;
      }
      const r = pick(live().step(at + m[1]), rec);
      const i = +m[2];
      const n = loopback.named(r && r.labels ? r.labels[i] : null, i);
      out.push({ step: m[1], text: n.text, full: n.full });
      at += p + '/';
    });
    return loopback.path(out);
  }

  // A run of a step of a timeline: run is the step view itself for its
  // current run, whose sel is null.
  interface Kept {
    sel: number | null;
    run: LooprailAttemptView;
    v: LooprailStepView;
  }

  // timeline splits the runs of the steps from the gate's on_fail step to
  // the gate into rounds, by when each run of the gate that sent the run
  // back ended: a run started from the end of the round before, and
  // before the end of its own, is of it. A gate whose on_fail step comes
  // after it has only itself in its rounds. Each round is { n, steps,
  // started, finished, sent, word, key, loop, now }, each step { name,
  // key, loop, status, started, finished }; key and loop open the run.
  export function timeline(x: Gate, rec?: Run | null): Lap[] {
    const line = drawn();
    const s = x.step;
    const v = x.v;
    const pre = v.name.slice(0, v.name.length - s.name.length);
    // A step with no parent has no siblings to find: kids('') is [] as
    // kids(null) was.
    const sibs = line.kids(s.parent ?? '');
    const ids = sibs.map((t) => t.id);
    const gi = ids.indexOf(s.id);
    const ti = x.to ? ids.indexOf(x.to.id) : -1;
    const span = ti >= 0 && gi >= 0 && ti < gi ? sibs.slice(ti, gi + 1) : [s];
    const lo = rec && !rec.cur ? time(rec.started) : NaN;
    const hi = rec && !rec.cur ? time(rec.finished) : NaN;
    const runsOf = (t: LooprailDesignStep): Kept[] => {
      const cv = live().step(pre + t.name);
      if (!cv) return [];
      return (cv.attempts || []).map((a, i): Kept => ({ sel: i, run: a, v: cv })).concat([{ sel: null, run: cv, v: cv }]);
    };
    const all = span.map(runsOf);
    const out: Lap[] = [];
    let from = NaN;
    const at = (st: number): boolean => !isNaN(st) && (isNaN(lo) || st >= lo - 1000) && (isNaN(hi) || st <= hi + 1000);
    const cut = (to: number, gate: Kept | null, last: boolean): Lap => {
      const steps = span
        .map((t, k): LapStep | null => {
          let mine: Kept | null = t.id === s.id && gate ? gate : null;
          if (!mine)
            for (const r of all[k]) {
              const st = time(r.run.started);
              if (at(st) && (isNaN(from) || st >= from) && (isNaN(to) || st < to)) mine = r;
            }
          if (!mine && last && (!rec || rec.cur)) mine = all[k].filter((r) => r.sel === null && !r.run.started)[0] || null;
          if (!mine) return null;
          const loop = given(mine.run.loop) ? mine.run.loop : mine.sel === null ? mine.v.loops : null;
          return {
            name: t.name,
            key: pre + t.name,
            loop,
            status:
              mine === gate
                ? 'failed'
                : mine.sel === null && (!rec || rec.cur)
                  ? state(recordOf(mine.v, null), pre + t.name)
                  : mine.run.status || 'pending',
            started: mine.run.started,
            finished: mine.run.finished,
          };
        })
        .filter((st): st is LapStep => !!st);
      const on = steps.filter((st) => st.started);
      const now: LapStep | undefined = steps.filter((st) => !settled(st.status))[0];
      return {
        n: 0,
        steps,
        started: on.length ? on[0].started : null,
        finished: gate ? gate.run.finished : last && !now && on.length ? on[on.length - 1].finished : null,
        sent: !!gate,
        word: gate && gate.run.outcome === 'rejected' ? 'rejected' : 'failed',
        now: last && !!now && (!rec || rec.cur),
        key: gate ? v.name : (now || steps[0] || { key: v.name }).key,
        loop: gate ? gate.run.loop : now ? now.loop : steps.length ? steps[0].loop : null,
      };
    };
    (x.sent || []).forEach((b) => {
      const to = time(b.run.finished);
      out.push(cut(to, { sel: b.sel, run: b.run, v }, false));
      from = to;
    });
    const tail = cut(NaN, null, true);
    if (tail.steps.length) out.push(tail);
    out.forEach((r, k) => {
      r.n = x.more && r.sent && given(r.loop) ? r.loop : x.more ? (out[k - 1] ? out[k - 1].n + 1 : k + 1) : k + 1;
    });
    return out;
  }

  // loop is the run of runs(v) that rec is, by the engine's number for it.
  export function loop(rec: Run | null | undefined): number | null | undefined {
    if (!rec) return null;
    if (!rec.cur) return given(rec.src.loop) ? rec.src.loop : null;
    const r = runs(rec.v);
    return r.length ? r[r.length - 1].n : rec.v.loops || null;
  }

  export function group(it: Foldable): string {
    return it.notRun ? 'notrun' : it.stopped ? 'stopped' : it.status;
  }

  export function tally(items: Foldable[]): Record<string, number> {
    const n: Record<string, number> = {};
    items.forEach((it) => {
      n[group(it)] = (n[group(it)] || 0) + 1;
    });
    return n;
  }

  export function filtered(items: Foldable[]): boolean {
    return items.length > FILTER;
  }

  export function matches(it: Foldable, typed: unknown): boolean {
    return it.label.toLowerCase().indexOf(String(typed).toLowerCase()) >= 0;
  }

  function rank(it: Foldable): number {
    return FIRST.get(group(it)) ?? 0;
  }

  export function layout<T extends Foldable>(items: T[], rail?: boolean): Layout<T> {
    if (items.length <= FOLD) return { first: items, folds: [] };
    const folds = (rail ? [['passed', 'passed']] : GROUPS)
      .map(([g, words]) => ({ group: g, words, items: items.filter((it) => group(it) === g) }))
      .filter((f) => f.items.length);
    const first = rail
      ? items.filter((it) => group(it) !== 'passed')
      : items.filter((it) => FIRST.has(group(it))).sort((a, b) => rank(a) - rank(b) || a.index - b.index);
    return { first, folds };
  }

  // quiet takes the run as a status: the trail asks it of an episode.
  export function quiet(rec: { status?: string }, items: Foldable[], loops?: Gate[] | null): boolean {
    const n = tally(items);
    return settled(rec.status) && !(n.failed || n.asking || (loops && loops.length));
  }

  export function on(key: string, dflt?: boolean): boolean {
    const v = toggles.get(key);
    return v !== undefined ? v : !!dflt;
  }

  export function flip(key: string, now: boolean): void {
    toggles.set(key, !now);
  }

  export function forget(prefix: string): void {
    Array.from(toggles.keys()).forEach((k) => {
      if (k.indexOf(prefix) === 0) toggles.delete(k);
    });
  }
}
