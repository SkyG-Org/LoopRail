// live-state-view.js draws the State view of the live page, which the
// header's State link opens (page.js routes #<view>~state~<key> to it). The
// link shows only when the looprail, or one it runs, declares [state], and
// counts the changes the run made to it. The view (.stview) holds, on the
// left, Runs with state: the run, each run of a looprail step under the run
// it ran in, and each for_each item by its label, the runs of one step
// under one line that says how many; and on the right, for the run chosen,
// its path, what declares its state and what it hands back, a picker of
// the runs of its step when it ran more than once, and a table of its
// entries in file order: each with its type, description, the steps seen
// writing it and those that reference it, its value now drawn by its type,
// and its changes, with History, which opens the default and every change
// under the row, and Show on the line, which asks for its trace. A history
// the page read only the newest part of says how many older changes it
// does not show in place of the default, and unknown for each value
// before its first set. A value updates as its change arrives and its row
// flashes once. Everything it shows comes from looprail.state, its
// helpers too, read only once the page started, for live-state.js is
// carried after this file. A page looprail render
// wrote carries it too, under its header, for a looprail that keeps state:
// every run there is one that changed none of it.
namespace looprail.stateView {
  type StateNode = looprail.state.Node;

  // A Line is a line of the list: the runs of one looprail step, of one
  // item, under the same run.
  interface Line {
    id: string;
    runs: StateNode[];
    depth: number;
    changes: number;
  }

  // A Row is the drawn row of an entry of the run shown, and its history
  // when it is open.
  interface Row {
    sig: string;
    els: HTMLElement[];
  }

  // A Story is the history of an entry of a run as it was read, after n
  // changes: res is null while it is read.
  interface Story {
    n: number;
    res: looprail.state.History | null;
  }

  // A Who is the step a change names, with its run and item.
  interface Who {
    step: string;
    loop: number;
    item?: number | null;
  }

  // Parts are the elements of the view, made at ready time.
  interface Parts {
    view: HTMLElement;
    list: HTMLElement;
    head: HTMLElement;
    body: HTMLElement;
  }

  const K = looprail.kit;
  const NS = 'http://www.w3.org/2000/svg';
  // FLASH is how long a changed row stays lit, in milliseconds.
  const FLASH = 1600;
  let L: looprail.state.Source | null = null;
  let ui: Parts | null = null;
  let due = false;
  let lineSig = '';
  let headSig = '';
  // rows are the drawn rows of the run shown, by entry.
  const rows = new Map<string, Row>();
  let rowsOf: string | null = null;
  // opened are the histories open and lists the lists open, by key|entry;
  // stories the histories read, by key|entry.
  const opened = new Set<string>();
  const lists = new Set<string>();
  const stories = new Map<string, Story>();
  // seen are the values each run held when last heard, by key, and lit the
  // entries of a run whose row flashes on the next paint, as key|entry.
  const seen = new Map<string, Record<string, unknown>>();
  const lit = new Set<string>();
  let aim: looprail.state.Target | null = null;

  function S(): typeof looprail.state {
    return looprail.state;
  }
  function button(cls: string, words: string, focus: string): HTMLButtonElement {
    const b = S().el('button', 'btn ' + cls, words);
    b.type = 'button';
    b.dataset.focus = focus;
    return b;
  }
  function plural(n: number, one: string, many?: string): string {
    return n + ' ' + (n === 1 ? one : many || one + 's');
  }
  // unknown is a value a truncated history does not know.
  function unknown(): HTMLElement {
    const u = S().el('span', 'stv-unknown', 'unknown');
    u.title = 'An older change the page did not read set it';
    return u;
  }
  function base(file: string | null | undefined): string {
    return String(file || '').replace(/^.*[\\/]/, '');
  }
  // codes puts names in into as code, as a, b and c.
  function codes(into: HTMLElement, names: string[]): HTMLElement {
    names.forEach((n, i) => {
      if (i) into.append(i === names.length - 1 ? ' and ' : ', ');
      into.append(S().code(n));
    });
    return into;
  }

  // ---- what the list shows ----

  // lines folds the tree of the runs into the lines of the list: the runs
  // of one looprail step, of one item, under the same line, oldest first,
  // each line before the lines of the runs under it.
  function lines(nodes: StateNode[], depth: number, out: Line[], up: string): Line[] {
    const byId = new Map<string, Line>();
    const here: Line[] = [];
    nodes.forEach((n) => {
      const id = (up ? up + '>' : '') + n.path + '|' + (S().given(n.item) ? n.item : '');
      let g = byId.get(id);
      if (!g) {
        g = { id: id, runs: [], depth: depth, changes: 0 };
        byId.set(id, g);
        here.push(g);
      }
      g.runs.push(n);
      g.changes += n.changes || 0;
    });
    here.forEach((g) => {
      out.push(g);
      lines(
        ([] as StateNode[]).concat(...g.runs.map((n) => n.children)),
        depth + 1,
        out,
        g.id,
      );
    });
    return out;
  }

  // find is the node of the run key in tree, or null.
  function find(tree: StateNode[], key: string): StateNode | null {
    for (const n of tree) {
      if (n.key === key) return n;
      const got = find(n.children, key);
      if (got) return got;
    }
    return null;
  }

  function lineOf(all: Line[], node: StateNode): Line | null {
    return all.filter((g) => g.runs.indexOf(node) >= 0)[0] || null;
  }

  // ---- the times a change shows ----

  // began is when the run's first step started, or null.
  function began(): number | null {
    let from = Infinity;
    (L ? L.all() : []).forEach((v) => {
      [v as LooprailStepView | LooprailAttemptView].concat(v.attempts || []).forEach((r) => {
        const t = Date.parse(r.started || '');
        if (t < from) from = t;
      });
    });
    return from === Infinity ? null : from;
  }
  function when(at: string | null | undefined, from: number | null): HTMLElement {
    const t = S().el('time', 'stv-when');
    t.dateTime = at || '';
    t.append(S().el('span', 'stv-clock', looprail.format.timeOfDay(at || '')));
    if (from !== null && S().given(at) && L) t.append(' ', S().el('span', 'stv-since', '+' + L.elapsed(from, at)));
    return t;
  }

  // itemOf names item i of a run of the step a change names, by its label.
  function itemOf(step: string, loop: number, i: number): string {
    const v = L ? L.step(step) : null;
    let raw: string | null = null;
    if (v) {
      const runs: (LooprailStepView | LooprailAttemptView)[] = (v.attempts || []).filter((a) => a.loop === loop);
      if (!v.loops || v.loops === loop) runs.unshift(v);
      for (const r of runs.concat([v])) {
        if (r.labels && S().given(r.labels[i])) raw = r.labels[i];
        else
          (r.items || []).forEach((it) => {
            if (it.index === i && it.label) raw = it.label;
          });
        if (raw !== null) break;
      }
    }
    // looprail.items is the live page's: a page looprail render wrote
    // carries none, so it is a check at run time.
    const M = (looprail as { items?: typeof looprail.items }).items;
    return M && M.label ? M.label(raw, i) : raw === null ? 'item ' + i : raw;
  }

  // who is the step a change names, with its run when it ran more than
  // once and its item.
  function who(c: Who): HTMLElement {
    const out = S().el('span', 'stv-who');
    out.append(S().code(S().local(c.step)));
    if (c.loop > 1) out.append(' ', S().el('span', 'stv-tag', 'run ' + c.loop));
    if (S().given(c.item)) {
      const t = S().el('span', 'stv-tag', itemOf(c.step, c.loop || 1, c.item));
      t.title = 'item ' + c.item;
      out.append(' ', t);
    }
    return out;
  }

  // ---- a value ----

  // said is a value as a line says it, with the value under each secret
  // key in it masked.
  function said(v: unknown): string {
    return !S().given(v) ? '' : typeof v === 'object' ? JSON.stringify(looprail.json.hide(v)) : String(v);
  }
  function oneLine(v: unknown): string {
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      const o = v as Record<string, unknown>;
      return Object.keys(o)
        .map((k) => said(looprail.json.hide(o[k], k)))
        .join(' · ');
    }
    return said(v);
  }

  // cell is the value under name in a table's cell: text as it is, and
  // anything else, or a secret's, as looprail.json draws it, by the tree
  // id.
  function cell(v: unknown, name: string, id: string): Node | string {
    if (!S().given(v)) return '';
    if (typeof v === 'object' || looprail.values.secret(name)) return looprail.json.view(v, { id, name });
    return String(v);
  }

  // listed is a list's entries: a table of the properties its items' schema
  // names, as the design carries it, or the list as looprail.json draws it
  // when it names none. id names the entry.
  function listed(v: unknown[], decl: LooprailDesignState | null, id: string): HTMLElement {
    const fields = decl ? K.schema.columns(decl.schema) : [];
    const keys = fields.map((f) => f.name);
    if (!keys.length) return looprail.json.view(v, { id: 'stv|' + id, name: decl ? decl.name : undefined });
    const t = S().el('table', 'stv-items');
    const hr = S().el('tr');
    fields.forEach((f) => {
      const th = S().el('th', '', f.name);
      th.scope = 'col';
      th.title = f.words + (f.description ? ': ' + f.description : '');
      hr.append(th);
    });
    const tb = S().el('tbody');
    v.forEach((it, i) => {
      const tr = S().el('tr');
      keys.forEach((k) => {
        const td = S().el('td');
        td.append(cell(it && typeof it === 'object' ? (it as Record<string, unknown>)[k] : k === keys[0] ? it : '', k, 'stv|' + id + '|' + i + '|' + k));
        tr.append(td);
      });
      tb.append(tr);
    });
    const th = S().el('thead');
    th.append(hr);
    t.append(th, tb);
    return t;
  }

  // looprailIcon is the looprail kind's line icon, the same markup as the
  // kit's icon('looprail'), built with DOM calls.
  function looprailIcon(): SVGSVGElement {
    const svg = document.createElementNS(NS, 'svg');
    const use = document.createElementNS(NS, 'use');
    svg.setAttribute('class', 'ic');
    svg.setAttribute('viewBox', '0 0 16 16');
    svg.setAttribute('aria-hidden', 'true');
    svg.setAttribute('focusable', 'false');
    use.setAttribute('href', '#icon-looprail');
    svg.append(use);
    return svg;
  }

  // spark is the step line of a number's values, oldest first.
  function spark(nums: number[]): SVGSVGElement | null {
    if (nums.length < 2) return null;
    const max = Math.max(...nums);
    const min = Math.min(...nums);
    const w = 64;
    const h = 18;
    const dx = w / (nums.length - 1);
    const y = (n: number): string => (max === min ? h / 2 : h - 2 - ((n - min) / (max - min)) * (h - 4)).toFixed(1);
    let d = 'M0 ' + y(nums[0]);
    nums.forEach((n, i) => {
      if (i) d += 'H' + (i * dx).toFixed(1) + 'V' + y(n);
    });
    const svg = document.createElementNS(NS, 'svg');
    const p = document.createElementNS(NS, 'path');
    svg.setAttribute('class', 'stv-spark');
    svg.setAttribute('viewBox', '0 0 ' + w + ' ' + h);
    svg.setAttribute('width', String(w));
    svg.setAttribute('height', String(h));
    svg.setAttribute('aria-hidden', 'true');
    p.setAttribute('d', d);
    svg.append(p);
    return svg;
  }

  function valueOf(id: string, v: unknown, decl: LooprailDesignState, got: Story | null): HTMLElement {
    const s = S();
    const box = S().el('div', 'stv-value');
    if (K.schema.only(decl.schema, 'array') && Array.isArray(v) && v.length && !looprail.values.secret(decl.name)) {
      const d = S().el('details', 'stv-list');
      const sum = S().el('summary', '');
      sum.dataset.focus = 'list|' + id;
      sum.append(s.value(v, decl));
      d.append(sum, listed(v, decl, id));
      d.open = lists.has(id);
      d.addEventListener('toggle', () => {
        if (d.open) lists.add(id);
        else lists.delete(id);
      });
      box.append(d);
      return box;
    }
    box.append(s.value(v, decl));
    const res = got && got.res;
    if (K.schema.numeric(decl.schema) && res && res.status === 200) {
      // A truncated history skips the values it does not know.
      const known = res.changes.filter((c) => c.known).map((c) => c.after);
      const nums = (res.truncated ? known : [res.start].concat(known)).filter((n): n is number => typeof n === 'number');
      const line = spark(nums);
      if (line) box.append(line);
    }
    return box;
  }

  // ---- an entry ----

  // story is the history of an entry of a run, read again once it changed
  // since: res is null while it is read.
  function story(key: string, name: string, n: number): Story {
    const id = key + '|' + name;
    const had = stories.get(id);
    if (had && had.n === n) return had;
    const got: Story = { n: n, res: null };
    stories.set(id, got);
    S()
      .history(key, name)
      .then((res) => {
        if (stories.get(id) !== got) return;
        got.res = res;
        later();
      });
    return got;
  }

  function touchList(t: looprail.state.Touches): looprail.state.Touches {
    const refs = t.refs.map((p) => S().local(p));
    const file = t.file.map((p) => S().local(p)).filter((n) => refs.indexOf(n) < 0);
    return { wrote: t.wrote.map((p) => S().local(p)), refs: refs, file: file, back: t.back, takes: t.takes.map((p) => S().local(p)) };
  }

  function touchRows(name: string, t: looprail.state.Touches): HTMLElement | null {
    const dl = S().el('dl', 'stv-touch');
    let any = false;
    function row(term: string, fill: (dd: HTMLElement) => void): void {
      const dd = S().el('dd');
      fill(dd);
      dl.append(S().el('dt', '', term), dd);
      any = true;
    }
    if (t.wrote.length)
      row('Written by', (dd) => {
        codes(dd, t.wrote);
      });
    if (t.refs.length || t.file.length) {
      row('Referenced by', (dd) => {
        codes(dd, t.refs);
        t.file.forEach((n, i) => {
          if (t.refs.length || i) dd.append(i === t.file.length - 1 ? ' and ' : ', ');
          const f = S().el('span', 'stv-file');
          f.title = 'Reads the whole state through $LOOPRAIL_STATE, ' + name + ' with it';
          f.append(S().code(n), ' (the whole state file)');
          dd.append(f);
        });
      });
    }
    if (t.back.length) {
      row('Handed back as', (dd) => {
        codes(
          dd,
          t.back.map((o) => 'outputs.' + o),
        );
        if (t.takes.length) {
          dd.append(', taken by ');
          codes(dd, t.takes);
        }
      });
    }
    return any ? dl : null;
  }

  // changeWords says what a change did: its value before and after, and a
  // list's items that came and went. A value a truncated history does not
  // know says unknown, and an append to one shows the items it added.
  function changeWords(c: looprail.state.Change, decl: LooprailDesignState): HTMLElement {
    const s = S();
    const out = S().el('div', 'stv-diff');
    if (!c.knew || !c.known) {
      const arrow = S().el('span', 'stv-arrow');
      arrow.append(c.knew ? S().code(s.words(c.before, decl)) : unknown(), ' → ', c.known ? S().code(s.words(c.after, decl)) : unknown());
      out.append(arrow);
      if (c.op === 'append' && Array.isArray(c.value)) c.value.forEach((x) => out.append(S().el('span', 'stv-add', '+ ' + oneLine(x))));
      return out;
    }
    if (Array.isArray(c.after)) {
      const was: unknown[] = Array.isArray(c.before) ? c.before : [];
      const now: unknown[] = c.after;
      const a = was.map((x) => JSON.stringify(x));
      const b = now.map((x) => JSON.stringify(x));
      out.append(S().el('span', 'stv-arrow', s.words(was, decl) + ' → ' + s.words(now, decl)));
      was.forEach((x, i) => {
        if (b.indexOf(a[i]) < 0) out.append(S().el('span', 'stv-del', '− ' + oneLine(x)));
      });
      now.forEach((x, i) => {
        if (a.indexOf(b[i]) < 0) out.append(S().el('span', 'stv-add', '+ ' + oneLine(x)));
      });
      return out;
    }
    const arrow = S().el('span', 'stv-arrow');
    arrow.append(S().code(s.words(c.before, decl)), ' → ', S().code(s.words(c.after, decl)));
    out.append(arrow);
    return out;
  }

  function history(id: string, decl: LooprailDesignState, got: Story, from: number | null): HTMLElement {
    const tr = S().el('tr', 'stv-hist');
    const td = S().el('td');
    tr.id = 'stv-h-' + id.replace(/[^A-Za-z0-9_-]/g, '_');
    td.colSpan = 3;
    tr.append(td);
    const res = got.res;
    if (!res) {
      td.append(S().el('p', 'stv-wait', 'Reading the history…'));
      return tr;
    }
    if (res.status !== 200) {
      td.append(S().el('p', 'stv-err', res.error || 'Could not read the history.'));
      return tr;
    }
    const t = S().el('table', 'stv-story');
    const hr = S().el('tr');
    const tb = S().el('tbody');
    t.setAttribute('aria-label', 'The history of ' + decl.name);
    ['When', 'Step', 'Did', 'Change'].forEach((h) => {
      const th = S().el('th', '', h);
      th.scope = 'col';
      hr.append(th);
    });
    if (res.truncated) {
      // The changes older than those read stand where the default would.
      const cut = S().el('tr', 'stv-cut');
      // With no count of the entry's changes, it cannot say how many.
      const say = S().el('td', '', res.missing === null ? 'Older changes may not be shown' : plural(res.missing, 'older change') + ' not shown');
      say.colSpan = 4;
      cut.title = 'The page reads at most the newest records of the run, so the values before the first set it read are unknown';
      cut.append(say);
      tb.append(cut);
    } else {
      const start = S().el('tr', 'stv-start');
      const sv = S().el('td');
      sv.append(S().code(S().words(res.start, decl)));
      start.append(S().el('td', '', 'start'), S().el('td'), S().el('td', '', 'default'), sv);
      tb.append(start);
    }
    res.changes.forEach((c) => {
      const r = S().el('tr', 'stv-change');
      const w = S().el('td');
      const st = S().el('td');
      const op = S().el('td');
      const ch = S().el('td');
      w.append(when(c.at, from));
      st.append(who(c));
      op.append(S().el('span', 'stv-op stv-op-' + c.op, c.op));
      ch.append(changeWords(c, decl));
      r.append(w, st, op, ch);
      tb.append(r);
    });
    const th = S().el('thead');
    th.append(hr);
    t.append(th, tb);
    td.append(t);
    if (!res.changes.length) td.append(S().el('p', 'stv-never', 'No step changed it.'));
    return tr;
  }

  // entryRows are the row of an entry of the run key, and its history
  // when it is open.
  function entryRows(node: StateNode, decl: LooprailDesignState, values: Record<string, unknown>, from: number | null): HTMLElement[] {
    const key = node.key;
    const name = decl.name;
    const id = key + '|' + name;
    const v = node.view;
    const e = v && v.entries ? v.entries[name] : null;
    const n = e ? e.changes || 0 : 0;
    const open = opened.has(id);
    const t = touchList(S().touches(key, name));
    const num = K.schema.numeric(decl.schema);
    const got = open || (num && n) ? story(key, name, n) : null;
    const sig = JSON.stringify([values[name], n, e && e.last, open, lists.has(id), got && got.res ? got.res.changes.length + ':' + got.res.status + ':' + got.res.missing : got ? 'wait' : '', t]);
    const had = rows.get(name);
    if (had && had.sig === sig) return had.els;

    const tr = S().el('tr', 'stv-row');
    tr.dataset.entry = name;
    tr.dataset.run = key;
    const who1 = S().el('td', 'stv-entry');
    const nm = S().el('p', 'stv-nm');
    nm.append(S().code(name), S().el('span', 'pill stv-type', K.schema.typeWord(decl.schema)));
    if (!n) {
      const tag = S().el('span', 'stv-default', 'default');
      tag.title = 'No step changed it: it holds the value the run started with';
      nm.append(tag);
    }
    who1.append(nm);
    if (decl.description) who1.append(S().el('p', 'stv-ds', decl.description));
    const touch = touchRows(name, t);
    if (touch) who1.append(touch);

    const val = S().el('td', 'stv-val');
    val.append(valueOf(id, values[name], decl, got));

    const chg = S().el('td', 'stv-chg');
    if (n && e) {
      chg.append(S().el('p', 'stv-count', plural(n, 'change')));
      if (e.last) {
        const last = S().el('p', 'stv-last');
        last.append('last by ', who(e.last), ' at ', when(e.last.at, null));
        chg.append(last);
      }
    } else chg.append(S().el('p', 'stv-never', 'Never changed'));
    const acts = S().el('p', 'stv-acts');
    const hb = button('stv-histbtn', open ? 'Hide history' : 'History', 'history|' + name);
    hb.dataset.act = 'history';
    hb.setAttribute('aria-expanded', String(open));
    hb.title = 'The default and every change of ' + name + ', oldest first';
    const lb = button('stv-trace', 'Show on the line', 'trace|' + name);
    lb.dataset.act = 'trace';
    lb.title = 'Trace ' + name + ' on the Line: the steps that write, read and hand it back';
    acts.append(hb, lb);
    chg.append(acts);
    tr.append(who1, val, chg);

    const els: HTMLElement[] = [tr];
    if (open && got) {
      const h = history(id, decl, got, from);
      hb.setAttribute('aria-controls', h.id);
      els.push(h);
    }
    rows.set(name, { sig: sig, els: els });
    return els;
  }

  // ---- the parts of the view ----

  function build(): Parts | null {
    const at = document.getElementById('requests') || document.querySelector('body > header.top');
    if (!at) return null;
    const view = S().el('section', 'stview');
    view.dataset.el = 'state-view';
    view.setAttribute('aria-label', 'The state of the run and of each looprail it runs');
    view.hidden = true;
    const side = S().el('nav', 'stv-side');
    side.setAttribute('aria-label', 'Runs with state');
    const list = S().el('ul', 'stv-lines');
    side.append(
      S().el('h2', 'stv-sub', 'Runs with state'),
      list,
      S().el('p', 'stv-foot', "Every looprail keeps a state of its own. A looprail a step runs reads none of its parent's, and hands values back only through its [outputs]."),
    );
    const main = S().el('div', 'stv-main');
    const head = S().el('div', 'stv-head');
    const t = S().el('table', 'stv-tab');
    const th = S().el('thead');
    const hr = S().el('tr');
    ['Entry', 'Value now', 'Changes'].forEach((h) => {
      const c = S().el('th', '', h);
      c.scope = 'col';
      hr.append(c);
    });
    th.append(hr);
    const body = S().el('tbody');
    t.append(th, body);
    main.append(head, t);
    view.append(side, main);
    at.after(view);
    view.addEventListener('click', clicked);
    return { view, list, head, body };
  }

  function clicked(e: MouseEvent): void {
    const b = (e.target as Element).closest<HTMLElement>('button');
    if (!b || !ui || !ui.view.contains(b)) return;
    const s = S();
    if (b.dataset.key !== undefined) {
      s.open(b.dataset.key);
      return;
    }
    const row = b.closest<HTMLElement>('.stv-row');
    if (!row) return;
    const at = row.dataset.run || '';
    const name = row.dataset.entry || '';
    const id = at + '|' + name;
    if (b.dataset.act === 'history') {
      if (opened.has(id)) opened.delete(id);
      else opened.add(id);
      paint();
    } else if (b.dataset.act === 'trace') {
      s.trace(at, name);
      location.hash = '#' + s.here() + '~line';
    }
  }

  // count puts how many changes the run made in the State link.
  function count(): void {
    let n = 0;
    S()
      .views()
      .forEach((v) => {
        n += v.changes || 0;
      });
    document.querySelectorAll('.modes .stmode').forEach((a) => {
      const c = a.querySelector('.stcount');
      if (c && c.textContent !== String(n)) c.textContent = String(n);
      a.setAttribute('aria-label', 'State, ' + plural(n, 'change'));
    });
  }

  // shown is the node of the run the view shows, null while it is shut.
  let shown: StateNode | null = null;

  // focusOf and refocus keep the focus on the same control across a paint
  // that draws it anew.
  function focusOf(view: HTMLElement): string | null {
    const a = document.activeElement;
    return a && view.contains(a) ? (a as HTMLElement).dataset.focus || null : null;
  }
  function refocus(view: HTMLElement, f: string | null): void {
    if (!f || (document.activeElement && view.contains(document.activeElement) && document.activeElement !== document.body)) return;
    const to = view.querySelector<HTMLElement>('[data-focus="' + f.replace(/["\\]/g, '\\$&') + '"]');
    if (to) to.focus({ preventScroll: true });
  }

  function paintLines(list: HTMLElement, all: Line[], node: StateNode): void {
    const cur = lineOf(all, node);
    const sig = JSON.stringify(
      all.map((g) => {
        const n = g.runs[g.runs.length - 1];
        return [g.id, g.depth, n.name, n.file, g.changes, g.runs.length, g === cur, n.key];
      }),
    );
    if (sig === lineSig) return;
    lineSig = sig;
    list.replaceChildren(
      ...all.map((g) => {
        const on = g === cur;
        const n = on ? node : g.runs[g.runs.length - 1];
        const li = S().el('li');
        const b = S().el('button', 'stv-line' + (on ? ' is-on' : ''));
        b.type = 'button';
        b.dataset.key = n.key;
        b.dataset.focus = 'line|' + g.id;
        b.style.setProperty('--depth', String(g.depth));
        if (on) b.setAttribute('aria-current', 'true');
        const nm = S().el('span', 'stv-line-n');
        const ic = S().el('span', 'stv-ic k-looprail');
        ic.append(looprailIcon());
        ic.setAttribute('aria-hidden', 'true');
        nm.append(ic, S().el('span', '', n.name));
        const says = [base(n.file), plural(g.changes, 'change')];
        if (g.runs.length > 1) says.push(plural(g.runs.length, 'run'));
        b.append(nm, S().el('span', 'stv-line-s', says.join(' · ')));
        b.title = n.file;
        li.append(b);
        return li;
      }),
    );
  }

  function chain(node: StateNode): StateNode[] {
    const out: StateNode[] = [];
    for (let n: StateNode | null = node; n; n = n.parent) out.unshift(n);
    return out;
  }

  function paintHead(head: HTMLElement, node: StateNode, line: Line | null): void {
    const s = S();
    const dc = s.declared(node.key) || { state: [], outputs: {}, path: '' };
    const outs = Object.keys(dc.outputs || {});
    const runs = line ? line.runs : [node];
    const sig = JSON.stringify([
      node.key,
      chain(node).map((n) => n.name),
      node.file,
      outs,
      runs.map((n) => n.key),
    ]);
    if (sig === headSig) return;
    headSig = sig;
    const crumb = S().el('p', 'stv-crumb');
    crumb.setAttribute('aria-label', 'Where this run is');
    chain(node).forEach((n, i) => {
      if (i) {
        const sep = S().el('span', 'stv-sep', '›');
        sep.setAttribute('aria-hidden', 'true');
        crumb.append(' ', sep, ' ');
      }
      crumb.append(S().el('span', '', n.name));
    });
    const h2 = S().el('h2', 'stv-title');
    h2.append('State of ', S().code(node.name));
    const lead = S().el('p', 'stv-lead');
    const file = S().code(base(node.file || dc.path));
    file.title = node.file || dc.path || '';
    lead.append('Declared by ', file);
    if (!node.key) lead.append(', it is kept for the whole run.');
    else {
      lead.append(': this run has its own copy, reads none of ' + (node.parent ? node.parent.name : 'the run') + "'s, and ");
      if (outs.length) {
        lead.append('hands back ');
        codes(lead, outs);
        lead.append(' through its [outputs].');
      } else lead.append('hands none of it back.');
    }
    const parts: HTMLElement[] = [crumb, h2, lead];
    if (runs.length > 1) {
      const pick = S().el('div', 'stv-pick');
      pick.setAttribute('role', 'group');
      pick.setAttribute('aria-label', 'The runs of ' + node.step);
      const say = S().el('p', 'stv-pick-s');
      say.append('The step ', S().code(node.step), ' ran ' + runs.length + ' times, and each run started from the defaults:');
      pick.append(say);
      runs.forEach((n, i) => {
        const b = button('stv-run' + (n === node ? ' primary' : ''), 'run ' + (i + 1), 'run|' + i);
        b.dataset.key = n.key;
        b.setAttribute('aria-pressed', String(n === node));
        b.title = plural(n.changes || 0, 'change') + ' in this run';
        pick.append(b);
      });
      parts.push(pick);
    }
    head.replaceChildren(...parts);
  }

  function paintRows(body: HTMLElement, node: StateNode): void {
    const s = S();
    const dc = s.declared(node.key);
    // A folder's page looprail render wrote shows the state of each of its
    // looprails, so a run is its key in the file that declares it.
    const of = node.file + '\n' + node.key;
    if (rowsOf !== of) {
      rows.clear();
      rowsOf = of;
    }
    const values = s.values(node.key);
    const from = began();
    let out: HTMLElement[] = [];
    (dc ? dc.state : []).forEach((decl) => {
      out = out.concat(entryRows(node, decl, values, from));
    });
    const same = out.length === body.children.length && out.every((e, i) => body.children[i] === e);
    if (!same) body.replaceChildren(...out);
  }

  // flash lights the rows of the run shown whose value changed, once.
  function flash(node: StateNode): void {
    lit.forEach((id) => {
      const i = id.lastIndexOf('|');
      if (id.slice(0, i) !== node.key) return;
      lit.delete(id);
      const had = rows.get(id.slice(i + 1));
      if (!had) return;
      const tr = had.els[0];
      tr.classList.remove('is-flash');
      void tr.offsetWidth;
      tr.classList.add('is-flash');
      setTimeout(() => {
        tr.classList.remove('is-flash');
      }, FLASH);
    });
  }

  function paint(): void {
    due = false;
    const s = S();
    if (!ui) return;
    const { view, list, head, body } = ui;
    if (!s.any()) {
      view.hidden = true;
      return;
    }
    count();
    view.hidden = false;
    if (document.body.dataset.mode !== 'state') {
      shown = null;
      return;
    }
    const tree = s.tree();
    const all = lines(tree, 0, [], '');
    if (!all.length) {
      shown = null;
      lineSig = headSig = '';
      list.replaceChildren();
      head.replaceChildren(S().el('p', 'stv-lead', 'No run that keeps a state has started yet.'));
      body.replaceChildren();
      rows.clear();
      return;
    }
    const t = s.target();
    const node = (t && find(tree, t.key)) || tree[0];
    const f = focusOf(view);
    if (!shown || shown.key !== node.key) lit.clear();
    shown = node;
    paintLines(list, all, node);
    paintHead(head, node, lineOf(all, node));
    paintRows(body, node);
    flash(node);
    refocus(view, f);
    if (aim && aim.key === node.key) {
      const row = aim.entry ? rows.get(aim.entry) : null;
      aim = null;
      if (row) {
        row.els[0].scrollIntoView({ block: 'center' });
        lit.add(node.key + '|' + row.els[0].dataset.entry);
        flash(node);
      }
    }
  }

  function later(): void {
    if (due) return;
    due = true;
    requestAnimationFrame(paint);
  }

  // heard notes which entries of a run changed, for their rows to flash.
  function heard(v: LooprailStateView): void {
    const was = seen.get(v.key);
    const now = v.values || {};
    seen.set(v.key, now);
    if (was) {
      Object.keys(now).forEach((name) => {
        if (JSON.stringify(was[name]) !== JSON.stringify(now[name])) lit.add(v.key + '|' + name);
      });
    }
    later();
  }

  // The run is read once the page started: on the live page it is
  // looprail.live, and on a page looprail render wrote looprail.stateFile,
  // which live-state.js, carried after this file, finds.
  K.ready(() => {
    const src = S().source();
    if (!src) return;
    L = src;
    ui = build();
    if (!ui) return;
    const s = S();
    s.views().forEach((v) => {
      seen.set(v.key, v.values || {});
    });
    s.onChange(heard);
    src.onPaint(() => {
      if (shown || document.body.dataset.mode === 'state') later();
      else count();
    });
    document.addEventListener('looprail-navigation', later);
    document.addEventListener('looprail-state-open', (e) => {
      const d = ((e as CustomEvent).detail || {}) as Partial<looprail.state.Target>;
      aim = { key: d.key || '', entry: d.entry || '' };
      later();
    });
    paint();
  });
}
