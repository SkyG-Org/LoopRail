// live-state-io.js draws the State part of In and out (live-io.js), for a
// looprail that declares [state] or runs one that does. For a step, each
// run of it the page keeps: what it saw of the state at its start (the
// entries it references or changed, every entry when it reads the state
// file) and what it changed, each set or append with the entry and its
// value before and after, the first before taken from what it saw. For a
// looprail step, that its looprail keeps its own state and which outputs
// come from it, the state of each of its runs as it ended, and Open in
// State; for an item of one, the state of the item's run. A run of a file
// with no state shows no part.
//
// It hangs on live-io.js's looprail.io as state: stop(s, path),
// step(s, name, rec) and item(s, rec, it, rail), the same views live-io.js
// makes, each answering null for no part, or { sig, make }: make gives the
// part again when sig changed. What a run saw and the records of its
// changes are read once and kept, the changes again when the run's state
// view changed. A change a truncated history does not know a value of
// says unknown, but for what the run saw at its start and the value after
// the run's own change of the entry just before it, when known. It reads
// looprail.state, and the helpers it shares, only when it draws, as
// live-state.js comes after it.
namespace looprail.stateIO {
  type State = typeof looprail.state;
  type Part = looprail.io.Part;
  type Rec = looprail.items.Run;

  // Info is what a step does with the state of its run.
  interface Info {
    refs: string[];
    file: boolean;
    wrote: string[];
  }

  // RunOf is a run of a step the part shows, as runsOf gives it: src the
  // attempt, step view or item it is, loop and retry the run's, item its
  // for_each item or null, from and to when it started and ended, and
  // label the item's name.
  interface RunOf {
    src: LooprailAttemptView | LooprailItemView;
    loop: number | undefined;
    item: number | null;
    retry: number;
    from: string | undefined;
    to: string | null | undefined;
    label: string;
  }

  // Told is the history of an entry, with the entry.
  type Told = looprail.state.History & { entry: string };

  // ChildKey is a run of a looprail step, as childKeys gives it.
  interface ChildKey {
    key: string;
    title: string;
    ended: boolean;
  }

  // seen keeps what each start_state held, read once, and told the
  // history of each entry of a run, by key and entry, with the number of
  // changes of the run it was read at.
  const seen = new Map<string, Promise<looprail.state.Saw>>();
  const told = new Map<string, { n: number; p: Promise<looprail.state.History> }>();

  function St(): State | null {
    const S = looprail.state;
    return S.any() ? S : null;
  }
  // H is looprail.state, for its helpers, read as they are called.
  function H(): State {
    return looprail.state;
  }
  function time(t: string | null | undefined): number {
    return H().time(t);
  }
  function file(path: string | null | undefined): string {
    return String(path || '').split('/').pop() || '';
  }
  // nameOf is a step view's name, which the server always sends.
  function nameOf(v: LooprailStepView): string {
    return v.name || '';
  }

  // line is an item of a list in a few words: an object by its values,
  // with the value under each secret key in it masked.
  function line(v: unknown): string {
    const said = (x: unknown): string => (typeof x === 'string' ? x : JSON.stringify(x));
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      const o = v as Record<string, unknown>;
      return Object.keys(o)
        .map((k) => said(looprail.json.hide(o[k], k)))
        .join(' · ');
    }
    return said(looprail.json.hide(v));
  }

  // one is an item of a list: text as it is, and anything else as
  // looprail.json draws it, by the tree id.
  function one(v: unknown, id: string): Node | string {
    return typeof v === 'string' ? v : looprail.json.view(v, { id });
  }

  // value draws a value by its type, and a list's items under it, but a
  // secret's, which shows masked.
  function value(S: State, v: unknown, decl: LooprailDesignState | null): HTMLElement {
    const dd = H().el('dd');
    dd.append(S.value(v, decl));
    const name = decl ? decl.name : '';
    if (Array.isArray(v) && v.length && !looprail.values.secret(name)) {
      const ul = H().el('ul', 'lio-st-items');
      v.forEach((x, i) => {
        const li = H().el('li');
        li.append(one(x, 'lio-st|' + name + '|' + i));
        ul.append(li);
      });
      dd.append(ul);
    }
    return dd;
  }

  // values lists entries of the run of a key, prefix or page path, in file
  // order, with their values in vals.
  function values(S: State, run: string, names: string[], vals: Record<string, unknown>): HTMLElement {
    const dl = H().el('dl', 'lv-vals lio-st-vals');
    names.forEach((n) => {
      const dt = H().el('dt', '', n);
      const dd = value(S, vals[n], S.entry(run, n));
      dt.dataset.entry = n;
      dd.dataset.entry = n;
      dl.append(dt, dd);
    });
    return dl;
  }

  function order(S: State, run: string, names: string[]): string[] {
    const dc = S.declared(run);
    const all = dc ? dc.state.map((e) => e.name) : [];
    return all.filter((n) => names.indexOf(n) >= 0);
  }

  // ---- what a run of a step saw and changed

  function sawOf(S: State, src: { start_state?: string } | null | undefined): Promise<looprail.state.Saw> {
    const at = src && src.start_state;
    if (!at) return S.saw(src);
    let p = seen.get(at);
    if (!p) {
      p = S.saw(src).then((r) => {
        if (r.status !== 200) seen.delete(at);
        return r;
      });
      seen.set(at, p);
    }
    return p;
  }

  function historyOf(S: State, key: string, entry: string): Promise<looprail.state.History> {
    const v = S.view(key);
    const n = v ? v.changes : 0;
    const k = key + '|' + entry;
    let h = told.get(k);
    if (!h || h.n !== n) {
      h = {
        n,
        p: S.history(key, entry).then((r) => {
          if (r.status !== 200) told.delete(k);
          return r;
        }),
      };
      told.set(k, h);
    }
    return h.p;
  }

  // runsOf are the runs of the step view v the page keeps, oldest first:
  // { src, loop, item, retry, label, from, to }; one per item for the
  // for_each step each, or only item only; only the run rec names when it
  // is an earlier run of its parent.
  function runsOf(v: LooprailStepView, rec: Rec | null, each: boolean, only?: number | null): RunOf[] {
    // The step view reads as the attempt of its current run.
    let all: LooprailAttemptView[] = (v.attempts || []).slice();
    const out: RunOf[] = [];
    if (v.started || v.status !== 'pending') all.push(v);
    if (rec && !rec.cur && rec.src) all = all.filter((a) => a === rec.src);
    // An item's row is of one run of its step.
    else if (H().given(only) && rec) all = all.filter((a) => a === v);
    all.forEach((a) => {
      const loop = a === v ? v.loops : a.loop;
      const retry = a.retry || 0;
      if (!each) {
        out.push({ src: a, loop, item: null, retry, from: a.started, to: a.finished, label: '' });
        return;
      }
      const begun: Record<number, string> = a.begun || {};
      (a.items || []).forEach((it) => {
        if (H().given(only) && it.index !== only) return;
        out.push({ src: it, loop, item: it.index, retry, from: it.started || begun[it.index] || a.started, to: it.ended || null, label: labelOf(a, it) });
      });
    });
    return out;
  }

  function labelOf(a: LooprailAttemptView, it: LooprailItemView): string {
    const raw = a.labels && H().given(a.labels[it.index]) ? a.labels[it.index] : it.label;
    return looprail.items.label(raw, it.index);
  }

  function runName(r: RunOf): string {
    return 'Run ' + (r.loop || 1) + (r.retry ? ', retry ' + r.retry : '') + (r.label ? ' · ' + r.label : '');
  }

  // mine are the changes of the run r of the step name, each { entry, c },
  // from the histories of its entries; by its time too when another run
  // shares its loop.
  function mine(hs: Told[], name: string, r: RunOf, shared: boolean): { entry: string; c: looprail.state.Change }[] {
    const me = H().local(H().pathOf(name));
    const from = time(r.from) - 1000;
    const to = r.to ? time(r.to) + 1000 : Infinity;
    const out: { entry: string; c: looprail.state.Change }[] = [];
    hs.forEach((h) => {
      (h.changes || []).forEach((c) => {
        if (H().local(H().pathOf(c.step)) !== me || (c.loop || 0) !== (r.loop || 0) || (H().given(c.item) ? c.item : null) !== r.item) return;
        if (shared && !(time(c.at) >= from && time(c.at) <= to)) return;
        out.push({ entry: h.entry, c });
      });
    });
    return out.sort((a, b) => time(a.c.at) - time(b.c.at));
  }

  // ended is the value after the change c from before, which is unknown
  // unless knew: known when the history knows it, or when an append adds
  // to a known before.
  function ended(c: looprail.state.Change, before: unknown, knew: boolean): { known: boolean; end: unknown } {
    const known = c.known || (knew && c.op === 'append');
    return { known, end: c.known ? c.after : known ? (Array.isArray(before) ? before : []).concat(c.value || []) : null };
  }

  // diff is the change c from before, which is unknown unless knew, to its
  // value after, as ended says. An append whose after is unknown shows the
  // items it added.
  function diff(S: State, c: looprail.state.Change, before: unknown, knew: boolean, decl: LooprailDesignState | null): HTMLElement {
    const d = H().el('span', 'lio-st-diff');
    const arrow = H().el('span', 'lio-st-arrow');
    const { known, end } = ended(c, before, knew);
    arrow.append(H().el('span', 'lio-st-was', knew ? S.words(before, decl) : 'unknown'), ' → ', H().el('span', 'lio-st-now', known ? S.words(end, decl) : 'unknown'));
    d.append(arrow);
    if (!knew || !known) {
      if (c.op === 'append' && Array.isArray(c.value)) c.value.forEach((x) => d.append(H().el('span', 'lio-st-add', '+ ' + line(x))));
      return d;
    }
    if (Array.isArray(end)) {
      const after: unknown[] = end;
      const was: unknown[] = Array.isArray(before) ? before : [];
      const key = (x: unknown): string => JSON.stringify(x);
      const now = after.map(key);
      const then = was.map(key);
      was.forEach((x) => {
        if (now.indexOf(key(x)) < 0) d.append(H().el('span', 'lio-st-del', '− ' + line(x)));
      });
      after.forEach((x) => {
        if (then.indexOf(key(x)) < 0) d.append(H().el('span', 'lio-st-add', '+ ' + line(x)));
      });
    }
    return d;
  }

  // prior is the id of the change of the entry just before c in its
  // history in hs, '' for none.
  function prior(hs: Told[], entry: string, c: looprail.state.Change): string {
    const h = hs.filter((t) => t.entry === entry)[0];
    const i = h ? h.changes.indexOf(c) : -1;
    return i > 0 ? h.changes[i - 1].id : '';
  }

  // histories read the history of each of entries of the run key, each
  // with its entry.
  function histories(S: State, key: string, entries: string[]): Promise<Told[]> {
    return Promise.all(entries.map((e) => historyOf(S, key, e).then((h) => Object.assign({ entry: e }, h))));
  }

  // run fills box with what the run r of the step view v, in the run key,
  // saw at its start and changed; info is what the step does with state.
  function run(S: State, box: HTMLElement, v: LooprailStepView, key: string, r: RunOf, info: Info, shared: boolean): void {
    const at = H().pathOf(key);
    const made = S.made(nameOf(v), r.loop, r.item, key) || {};
    const entries = order(S, at, Object.keys(made));
    const sawBox = H().el('div', 'lio-st-saw');
    const chgBox = H().el('div', 'lio-st-did');
    const head = H().el('p', 'lio-st-h', 'Saw at its start');
    if (info.file) head.append(' (the whole state, through ', H().code('$LOOPRAIL_STATE'), ')');
    sawBox.append(H().el('p', 'lv-more', 'Reading what it saw…'));
    chgBox.append(H().el('p', 'lv-more', entries.length ? 'Reading its changes…' : 'Nothing.'));
    box.append(head, sawBox, H().el('p', 'lio-st-h', 'Changed'), chgBox);
    void Promise.all([sawOf(S, r.src), histories(S, key, entries)]).then(([saw, hs]) => {
      const bad = hs.filter((h) => h.status !== 200)[0];
      const did = mine(hs, nameOf(v), r, shared);
      const all = (S.declared(at) || { state: [] }).state.map((e) => e.name);
      const names = info.file ? all : order(S, at, info.refs.concat(entries));
      const state = saw.status === 200 ? saw.state || {} : null;
      sawBox.replaceChildren();
      if (!state) sawBox.append(H().el('p', 'lv-more lio-st-gone', saw.status === 0 ? 'The page has no state of its start.' : 'The state it saw at its start is gone: ' + saw.error + '.'));
      else if (names.length) sawBox.append(values(S, at, names, state));
      else sawBox.append(H().el('p', 'lv-more', 'It reads none of the state.'));
      chgBox.replaceChildren();
      if (bad) chgBox.append(H().el('p', 'lv-more lio-st-gone', 'Could not read its changes: ' + bad.error + '.'));
      if (!did.length) {
        if (!bad) chgBox.append(H().el('p', 'lv-more', 'Nothing.'));
        return;
      }
      const ul = H().el('ul', 'lio-st-chg');
      const first: Record<string, boolean> = {};
      // last is the latest change of each entry drawn, with its value after
      // when it is known.
      const last: Record<string, { id: string; end: unknown }> = {};
      did.forEach((x) => {
        const n = x.entry;
        const c = x.c;
        let before = c.before;
        let knew = c.knew;
        const had = last[n];
        // The first change of an entry starts from what the run saw, and
        // one the history knows no value before from the value after the
        // change drawn last, when that is the one just before it.
        if (!first[n] && state && Object.prototype.hasOwnProperty.call(state, n)) {
          before = state[n];
          knew = true;
        } else if (!knew && had && prior(hs, n, c) === had.id) {
          before = had.end;
          knew = true;
        }
        first[n] = true;
        const after = ended(c, before, knew);
        if (after.known) last[n] = { id: c.id, end: after.end };
        else delete last[n];
        const li = H().el('li');
        li.dataset.entry = n;
        li.append(H().el('span', 'lio-st-op lio-st-op-' + (c.op === 'append' ? 'append' : 'set'), c.op), H().code(n), diff(S, c, before, knew, S.entry(at, n)));
        ul.append(li);
      });
      chgBox.append(ul);
    });
  }

  // ---- the parts

  function section(): HTMLElement {
    const s = H().el('section', 'lio-sec lio-state');
    s.append(H().el('h3', '', 'State'));
    return s;
  }

  // stepInfo is what the step at the page path does with the state of its
  // run, or null when its run keeps none.
  function stepInfo(S: State, path: string): Info | null {
    if (!S.declared(H().parentPath(path))) return null;
    const st = S.step(path);
    return st ? { refs: st.refs, file: st.file, wrote: st.wrote } : { refs: [], file: false, wrote: [] };
  }

  // stepRuns draws the runs of the step views vs in box.
  function stepRuns(S: State, box: HTMLElement, vs: LooprailStepView[], rec: Rec | null, info: Info, each: boolean, only?: number | null): void {
    vs.forEach((v) => {
      const key = S.keyOf(nameOf(v));
      const rs = runsOf(v, rec, each, only);
      if (vs.length > 1) box.append(H().el('p', 'lio-st-inst', v.name));
      if (!rs.length) {
        box.append(H().el('p', 'lv-more', 'It has not run yet.'));
        return;
      }
      if (key === null) {
        box.append(H().el('p', 'lv-more', 'The page holds no state of its run yet.'));
        return;
      }
      rs.forEach((r) => {
        const shared = rs.some((o) => o !== r && o.loop === r.loop && o.item === r.item);
        const div = H().el('div', 'lio-st-run');
        if (rs.length > 1 || r.label) div.append(H().el('p', 'lv-sub', runName(r)));
        run(S, div, v, key, r, info, shared);
        box.append(div);
      });
    });
  }

  function stepSig(S: State, vs: LooprailStepView[]): string {
    return JSON.stringify(
      vs.map((v) => {
        const key = S.keyOf(nameOf(v));
        const sv = key !== null ? S.view(key) : null;
        return [
          v.name,
          v.status,
          v.loops,
          v.start_state,
          (v.attempts || []).map((a) => [a.loop, a.status, a.start_state, (a.items || []).length]),
          (v.items || []).map((it) => [it.index, it.status, it.start_state]),
          key,
          sv ? sv.changes : -1,
        ];
      }),
    );
  }

  // plain is the part of a step that is no looprail step, run as the step
  // views vs at the page path; each for a for_each step, of whose items
  // it shows only only when given.
  function plain(S: State, path: string, vs: LooprailStepView[], rec: Rec | null, each: boolean, only?: number | null): Part | null {
    const info = stepInfo(S, path);
    if (!info) return null;
    const found: Info = info;
    const sig = 'p|' + stepSig(S, vs) + '|' + String(rec && !rec.cur ? rec.sel : '') + '|' + String(H().given(only) ? only : '');
    return {
      sig,
      make() {
        const s = section();
        // A step that runs may change the state yet.
        const running = vs.some((v) => v.status === 'running');
        if (!found.refs.length && !found.file && !found.wrote.length && !running) {
          s.append(H().el('p', 'lv-more', 'It neither reads nor changes the state.'));
          return s;
        }
        if (!vs.length) {
          s.append(H().el('p', 'lv-more', 'It has not run yet.'));
          return s;
        }
        stepRuns(S, s, vs, rec, found, each, only);
        return s;
      },
    };
  }

  // child is the state of the run of a looprail step at key: its values as
  // it ended, or now while it runs, and Open in State.
  function child(S: State, box: HTMLElement, key: string, title: string, ended: boolean): void {
    const div = H().el('div', 'lio-st-run lio-st-child');
    const dc = S.declared(key);
    const v = S.view(key);
    div.dataset.key = key;
    if (title) div.append(H().el('p', 'lv-sub', title));
    div.append(H().el('p', 'lio-st-h', v ? (ended ? 'Its state when it ended' : 'Its state now') : 'It has not started'));
    if (v && dc)
      div.append(
        values(
          S,
          key,
          dc.state.map((e) => e.name),
          S.values(key),
        ),
      );
    if (v) {
      const b = H().el('button', 'btn lio-st-open', 'Open in State');
      b.type = 'button';
      b.dataset.key = key;
      b.title = 'Open the State view at this run';
      b.addEventListener('click', () => {
        looprail.io.close(false);
        S.open(key, '');
      });
      const p = H().el('p', 'lio-st-acts');
      p.append(b);
      div.append(p);
    }
    box.append(div);
  }

  // hands says which outputs of the looprail at the page path come from
  // its state.
  function hands(dc: looprail.state.Declared): HTMLElement {
    const p = H().el('p', 'lio-st-lead');
    const outs = Object.keys(dc.outputs || {}).sort();
    p.append('It runs ', H().code(file(dc.path) || dc.looprail), ', which keeps its own state');
    if (outs.length) {
      p.append(', and hands back ');
      outs.forEach((o, i) => {
        if (i) p.append(i === outs.length - 1 ? ' and ' : ', ');
        p.append(H().code(o), ' from ', H().code('state.' + dc.outputs[o]));
      });
    } else p.append(', and hands back none of it');
    p.append('.');
    return p;
  }

  function settled(st: string | null | undefined): boolean {
    return st === 'passed' || st === 'failed' || st === 'skipped' || st === 'stopped';
  }

  // childKeys are the runs of the looprail step view v, in the run rec of
  // it, else its latest loop: { key, title, ended }, one per item of a
  // for_each step.
  function childKeys(S: State, v: LooprailStepView, rec: Rec | null): ChildKey[] {
    const src: LooprailAttemptView = rec && !rec.cur ? rec.src : v;
    let n = src === v ? v.loops : src.loop;
    const rounds = v.rounds || [];
    const latest = rounds.length ? Math.max(v.loops || 0, rounds[rounds.length - 1].n) : v.loops || 1;
    let at0 = rec && rec.base;
    if (!at0) {
      n = src === v ? latest : n;
      at0 = (v.loop_path || v.name) + '@' + (n || 1);
    }
    const base: string = at0;
    const at = /@(\d+)$/.exec(base);
    const loop = at ? +at[1] : n || 1;
    const loopSaid = latest > 1 ? 'run ' + loop + ' of ' + latest : '';
    const idx = (src.labels || []).map((_, i) => i);
    (src.items || []).forEach((it) => {
      if (idx.indexOf(it.index) < 0) idx.push(it.index);
    });
    // An earlier loop the page keeps no items of shows the runs it held.
    if (!idx.length && rec && rec.base)
      S.views().forEach((x) => {
        const m = x.key.slice(base.length).match(/^\[(\d+)\]\/$/);
        if (x.key.indexOf(base) === 0 && m) idx.push(+m[1]);
      });
    if (!idx.length && !(src.labels || v.labels)) return [{ key: base + '/', title: loopSaid ? loopSaid.charAt(0).toUpperCase() + loopSaid.slice(1) : '', ended: settled(src.status) }];
    return idx
      .sort((a, b) => a - b)
      .map((i) => {
        const it = (src.items || []).filter((x) => x.index === i)[0];
        const node = S.node(base + '[' + i + ']/');
        const label = node && node.label !== null ? node.label : 'item ' + (i + 1);
        return { key: base + '[' + i + ']/', title: label + (loopSaid ? ' · ' + loopSaid : ''), ended: it ? settled(it.status) : settled(src.status) };
      });
  }

  function railSig(S: State, keys: ChildKey[]): string {
    return JSON.stringify(
      keys.map((k) => {
        const v = S.view(k.key);
        return [k.key, k.title, k.ended, v ? v.changes : -1, v ? v.values : null];
      }),
    );
  }

  // rail is the part of a looprail step at the page path, run as the step
  // views vs.
  function rail(S: State, path: string, vs: LooprailStepView[], rec: Rec | null): Part | null {
    const dc = S.declared(path);
    if (!dc) return null;
    const decl: looprail.state.Declared = dc;
    const sets = vs.map((v) => ({ v, keys: childKeys(S, v, rec) }));
    return {
      sig: 'r|' + JSON.stringify(sets.map((x) => [x.v.name, railSig(S, x.keys)])),
      make() {
        const s = section();
        s.append(hands(decl));
        if (!sets.length) s.append(H().el('p', 'lv-more', 'It has not run yet.'));
        sets.forEach((x) => {
          if (sets.length > 1) s.append(H().el('p', 'lio-st-inst', x.v.name));
          x.keys.forEach((k) => child(S, s, k.key, x.keys.length > 1 || k.title ? k.title : '', k.ended));
        });
        return s;
      },
    };
  }

  // ---- what live-io.js asks

  // stop is the part of the stop of the step s at the page path path: of
  // every execution of it.
  function stop(s: LooprailDesignStep, path: string): Part | null {
    const S = St();
    if (!S || !path) return null;
    const vs = looprail.live.executions(path);
    return s.kind === 'looprail' ? rail(S, path, vs, null) : plain(S, path, vs, null, !!s.forEach);
  }

  // step is the part of the step s, run as name, in the run rec of it.
  function step(s: LooprailDesignStep, name: string, rec: Rec | null): Part | null {
    const S = St();
    if (!S) return null;
    const path = H().pathOf(name);
    const v = rec ? rec.v : looprail.live.step(name);
    return s.kind === 'looprail' ? rail(S, path, v ? [v] : [], rec) : plain(S, path, v ? [v] : [], rec, !!s.forEach);
  }

  // item is the part of item it of the run rec of the for_each step s:
  // the state of its own run for a looprail step, else what it saw and
  // changed.
  function item(_s: LooprailDesignStep, rec: Rec, it: looprail.items.Item, isRail: boolean): Part | null {
    const S = St();
    if (!S || !rec) return null;
    const v = rec.v;
    const path = H().pathOf(v.name);
    if (!isRail) return plain(S, path, [v], rec, true, it.index);
    const dc = S.declared(path);
    if (!dc) return null;
    const decl: looprail.state.Declared = dc;
    const tail = '[' + it.index + ']/';
    const keys = childKeys(S, v, rec).filter((k) => k.key.slice(-tail.length) === tail);
    const src = rec.cur ? v : rec.src;
    const raw = (src.items || []).filter((x) => x.index === it.index)[0];
    const key = keys.length ? keys[0].key : (rec.base || (v.loop_path || v.name) + '@' + (v.loops || 1)) + tail;
    const ended = raw ? settled(raw.status) : settled(it.status);
    return {
      sig: 'i|' + railSig(S, [{ key, title: '', ended }]),
      make() {
        const s = section();
        s.append(hands(decl));
        child(S, s, key, '', ended);
        return s;
      },
    };
  }

  looprail.io.state = { stop, step, item };
}
