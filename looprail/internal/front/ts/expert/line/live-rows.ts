// live-rows opens each for_each stop of the Line view downward into one
// row per item, once the run reported the step's list; before that the
// stop only says it repeats per item. A plain step's row is the item's
// label, state, time and last line. A looprail step's row is the item's
// label and the small track of its own run (live-track), and the label
// opens the item's own line in place, its for_each steps with rows of
// their own, to any depth. No row opens details under it: the In and out
// button of each row and nested stop, and a stop on a track, open them in
// the modal of live-io. A long list folds what passed or waits
// and puts what asks, failed or runs first, with a filter; a stop that is
// done with nothing amiss folds its rows, by the folding rules of
// looprail.items. What the
// reader opened, filtered and chose lives in looprail.items, so a repaint
// keeps it, and the scroll of each stream. Each row, nested stop and fold
// carries the node key live-nodes finds it by: data-node and data-loop
// on what stands for a node, data-in-node and data-in-loop on what opens
// under it, and data-hides on a fold, the keys it folds away. A looprail
// step that ran more than once shows one group per loop, under the name
// the server gives it, with how it ended, its items and when it ran: the
// latest open, the ones before folded, each openable to its steps.
// An item whose run a gate inside sent back says only ↺ and how often on
// its row; the stop says once how many items looped back, with a toggle
// that opens every such item's timelines. A timeline, one per gate, has a
// line per round: the steps it ran from the one the gate went back to,
// each with its time and opening its run, when it ran, and what the gate's
// max_loops still allows. An item's value shows only in its In and out.
// A for_each stop in a lane of a split sums its items up on its own line
// instead, .rl-fe-line: a strip of one cell per item in its state, while
// the run reported a list of at most STRIP items, a count and the toggle
// of its rows, which open under the line, inside the lane's card. Its rows
// start folded unless an item asks or failed.
namespace looprail.liveRows {
  // A Rec is a run the rows draw; grouped marks one drawn inside the
  // group of its loop.
  type Rec = looprail.items.Run & { grouped?: boolean };

  // A Lane is what block hands back for a stop in a lane: the summary for
  // the stop's own line.
  interface Lane {
    line: string;
  }

  looprail.kit.ready(() => {
    const L = looprail.live;
    const D = looprail.detail;
    const M = looprail.items;
    const W = looprail.loopback;
    const T = looprail.track;
    const IO = looprail.io;
    const Kit = looprail.kit;
    const hasLine = looprail.line;
    const hasRoot = document.querySelector('.railhost .line');
    if (!hasLine || !D || !M || !W || !T || !IO || !Kit || !hasRoot) return;
    const line: LooprailLine = hasLine;
    const root: Element = hasRoot;
    const E = looprail.escape.esc;
    const F = looprail.format;
    const STRIP = 40;
    looprail.markup.add(root, 'afterbegin', '<svg class="rl-tdefs" width="0" height="0" aria-hidden="true">' + Kit.defs('rl-t') + '</svg>');

    function count(n: number, one: string, many?: string): string {
      return n + ' ' + (n === 1 ? one : many || one + 's');
    }
    function pill(kind: string): string {
      return '<span class="pill k-' + E(kind) + '">' + Kit.icon(kind) + E(kind) + '</span>';
    }
    function at(rec: Rec): string {
      return rec.cur && !rec.base ? '' : '@' + (rec.base || rec.sel);
    }
    // node marks what stands for the node key k in the run rec, and inside
    // what opens under it.
    function node(k: string, rec: Rec | null): string {
      const l = M.loop(rec);
      return ' data-node="' + E(k) + '"' + (l === null ? '' : ' data-loop="' + l + '"');
    }
    function inside(k: string, rec: Rec | null): string {
      const l = M.loop(rec);
      return ' data-in-node="' + E(k) + '"' + (l === null ? '' : ' data-in-loop="' + l + '"');
    }
    function more(k: string, rec: Rec, cls?: string): string {
      return '<div class="rl-r-more' + (cls || '') + '"' + inside(k, rec) + '>';
    }

    function chip(st: string, from?: string | null, to?: string | null, word?: string, on?: string): string {
      const t = from ? '<span class="rl-time"' + (to ? '>' + E(F.elapsed(from, to)) : ' data-started="' + E(from) + '">') + '</span>' : '';
      return '<span class="rl-st st-' + E(st) + '"><span class="rl-stw">' + E(word || L.says(st, on)) + '</span>' + t + '</span>';
    }
    function tog(key: string, open: boolean, cls: string, inner: string, extra?: string): string {
      return '<button type="button" class="' + cls + '" data-tog="' + E(key) + '" data-on="' + (open ? 1 : 0) + '" aria-expanded="' + open + '"' + (extra || '') + '>' + inner + '</button>';
    }

    function plainRow(s: LooprailDesignStep, rec: Rec, it: looprail.items.Item): string {
      const io = 'o|' + rec.v.name + '|' + it.index + at(rec);
      const fk = rec.v.name + '|item|' + it.index + at(rec);
      const word = it.notRun ? 'not run' : it.stopped ? 'stopped' : it.retries ? L.says(it.status, it.until) + ', try ' + (it.retries + 1) : L.says(it.status, it.until);
      const nk = rec.v.name + '[' + it.index + ']';
      return (
        '<div class="rl-r st-' +
        E(it.status) +
        '" data-item="' +
        it.index +
        '"' +
        node(nk, rec) +
        '>' +
        '<div class="rl-r-main"><span class="rl-r-name" title="' +
        E(it.title || it.label) +
        '">' +
        E(it.label) +
        '</span>' +
        chip(it.status, it.from, it.to, word) +
        '<span class="rl-r-last">' +
        E(it.last) +
        '</span></div>' +
        IO.button(io, () => IO.item(s, rec, it, false, fk)) +
        '</div>'
      );
    }

    // took is how long a run took, or a time that ticks while it runs.
    function took(from?: string | null, to?: string | null): string {
      if (!from) return '';
      return to ? E(F.elapsed(from, to)) : '<span class="rl-time" data-started="' + E(from) + '"></span>';
    }
    function goto(key: string, loop: number | null | undefined, cls: string, inner: string, tip: string): string {
      return (
        '<button type="button" class="' +
        cls +
        '" data-goto="' +
        E(key) +
        '"' +
        (loop === null || loop === undefined ? '' : ' data-goto-loop="' + E(loop) + '"') +
        ' title="' +
        E(tip) +
        '">' +
        inner +
        '</button>'
      );
    }

    // clock is the time of day t says, as 10:34.
    function clock(t: string): string {
      return F.timeOfDay(t, false);
    }

    // timeline is the rounds of the gate x of M.loops, below base, in the
    // run rec: the gate and the step it went back to, how often against its
    // cap and where it sits, then a line per round and what is left.
    function timeline(x: looprail.items.Gate, base: string, rec: Rec): string {
      // A gate of M.loops always has its on_fail.
      const to = x.to ? x.to.name : (x.step.onFail as { to: string }).to;
      const cap = W.cap(x.max, x.n);
      const ids = line.kids(x.step.parent as string).map((t) => t.id);
      const ahead = !!x.to && ids.indexOf(x.to.id) > ids.indexOf(x.step.id);
      const path = M.where(x.v.name, base, rec).map(
        (p) =>
          '<span class="rl-tl-cr"' + (p.full ? ' title="' + E(p.full) + '"' : '') + '><b>' + E(p.step) + '</b>' + (p.text ? ' <span class="rl-tl-crl">' + E(p.text) + '</span>' : '') + '</span>',
      );
      let h =
        '<div class="rl-tl" data-gate="' +
        E(x.v.name) +
        '"><div class="rl-tl-h"><span class="rl-tl-g"><span class="rl-tl-from">' +
        E(x.step.name) +
        '</span><span class="rl-tl-arrow">→</span><span class="rl-tl-to">' +
        E(to) +
        '</span></span>' +
        '<span class="rl-tl-n">sent ' +
        (ahead ? 'on' : 'back') +
        ' <b' +
        (x.more ? ' title="' + E(W.more(x.n)) + '"' : '') +
        '>' +
        E(W.times(x.n, x.more)) +
        '</b> · <span class="rl-tl-cap' +
        (cap.known ? '' : ' is-vague') +
        '"' +
        (cap.hint ? ' title="' + E(cap.hint) + '"' : '') +
        '>' +
        E(cap.text) +
        '</span></span>' +
        (path.length ? '<span class="rl-tl-where">in ' + path.join('<span class="rl-tl-sep">›</span>') + '</span>' : '') +
        '</div><ol class="rl-tl-rounds">';
      if (x.more) h += '<li class="rl-tl-round is-gone"><span class="rl-tl-k">Earlier</span><span>' + E(W.more(x.n)) + '</span></li>';
      M.timeline(x, rec).forEach((r) => {
        const when = r.started ? clock(r.started) + (r.finished ? '–' + clock(r.finished) + ' · ' + took(r.started, r.finished) : ' · ' + took(r.started) + ' so far') : '';
        const st = r.sent ? 'failed' : r.now ? 'running' : r.finished ? 'passed' : 'pending';
        h +=
          '<li class="rl-tl-round st-' +
          st +
          (r.now ? ' is-now' : '') +
          '"><span class="rl-tl-k">Round ' +
          r.n +
          (r.now ? ' · now' : '') +
          '</span><span class="rl-tl-steps">' +
          r.steps
            .map((c, i) => {
              const t = took(c.started, c.finished);
              const word = r.sent && c.key === x.v.name ? r.word : '';
              return (
                (i ? '<span class="rl-tl-seg" aria-hidden="true"></span>' : '') +
                goto(
                  c.key,
                  c.loop,
                  'rl-tl-s st-' + E(c.status),
                  E(c.name) + (t || word ? ' <small>' + (word ? E(word) + (t ? ' · ' : '') : '') + t + '</small>' : ''),
                  'Open this run of ' + c.name,
                )
              );
            })
            .join('') +
          (r.sent ? '<span class="rl-tl-back">' + (ahead ? '→ on to ' : '↩ back to ') + E(to) + '</span>' : '') +
          '</span>' +
          '<span class="rl-tl-when">' +
          when +
          '</span>' +
          goto(r.key, r.loop, 'rl-tl-open', 'Open round ' + r.n, 'Open the run of ' + r.key.split('/').pop() + ' in round ' + r.n) +
          '</li>';
      });
      const next = cap.known
        ? cap.left
          ? 'can be sent back ' + count(cap.left, 'more time') + ' (' + cap.text + ')'
          : cap.text + ' reached'
        : x.max === null
          ? 'no cap: it can be sent back again'
          : cap.text;
      h += '<li class="rl-tl-round is-ghost"><span class="rl-tl-k">Next</span><span' + (cap.hint ? ' title="' + E(cap.hint) + '"' : '') + '>' + E(next) + '</span></li>';
      return h + '</ol></div>';
    }

    // badge is the ↺ of a row whose run a gate inside sent back, which opens
    // its timelines under the row.
    function badge(l: looprail.items.Gate[], k: string, open: boolean): string {
      let n = 0;
      let more = false;
      l.forEach((x) => {
        n += x.n;
        more = more || x.more;
      });
      const tip = 'Sent back ' + count(n, 'time') + (more ? ' or more' : '') + ' by ' + count(l.length, 'gate') + ' inside. ' + (open ? 'Hide' : 'Show') + ' the rounds.';
      return tog(k, open, 'rl-r-loop', '↺ ' + E(W.times(n, more).slice(1)), ' title="' + E(tip) + '"');
    }

    function railRow(s: LooprailDesignStep, rec: Rec, it: looprail.items.Item, kids: LooprailDesignStep[], depth: number, l: looprail.items.Gate[], all: boolean): string {
      const prefix = M.kid(rec, it.index);
      const xk = 'x|' + prefix + at(rec);
      const open = M.on(xk, false);
      const tk = 't|' + prefix + at(rec);
      const tl = l.length > 0 && M.on(tk, all);
      const io = 'o|' + rec.v.name + '|' + it.index + at(rec);
      const where = T.at(kids, prefix, rec, it);
      const nk = rec.v.name + '[' + it.index + ']';
      let h =
        '<div class="rl-r is-rail st-' +
        E(it.status) +
        (open ? ' is-open' : '') +
        '" data-item="' +
        it.index +
        '"' +
        node(nk, rec) +
        '>' +
        tog(xk, open, 'rl-r-lab', '<span class="rl-caret" aria-hidden="true"></span><span class="rl-r-name" title="' + E(it.title || it.label) + '">' + E(it.label) + '</span>', ' title="Open its own line"') +
        '<span class="rl-r-trk">' +
        T.track(kids, prefix, rec) +
        '</span><span class="rl-r-side"><span class="rl-r-at">' +
        E(where.text) +
        '</span>' +
        (l.length ? badge(l, tk, tl) : '') +
        chip(it.status, it.from, it.to, it.notRun ? 'not run' : '') +
        IO.button(io, () => IO.item(s, rec, it, true, '')) +
        '</span></div>';
      if (tl) h += more(nk, rec, ' rl-tls') + l.map((x) => timeline(x, prefix, rec)).join('') + '</div>';
      if (open) h += more(nk, rec, ' rl-nest') + nested(kids, prefix, rec, depth + 1) + '</div>';
      return h;
    }

    // nested is the line of an item's own run, or of a looprail step's run
    // inside it: a stop per step, for_each steps with their rows.
    function nested(kids: LooprailDesignStep[], prefix: string, rec: Rec, depth: number): string {
      return (
        '<div class="rl-nl">' +
        kids
          .map((c) => {
            const name = prefix + c.name;
            const cr = M.pick(L.step(name), rec);
            const st = M.state(cr, name);
            const io = 'io|' + name + at(rec);
            const note: string[] = [];
            if (cr && cr.cur && (cr.v.loops || 0) > 1 && L.again(cr.v)) note.push('run ' + cr.v.loops);
            if (st === 'waiting' && cr && cr.v.wait) note.push(L.waitLine(cr.v.wait));
            let tip = '';
            if (c.onFail && cr) {
              const b = M.backs(cr.v, rec);
              if (b.n) note.push('sent back ' + W.times(b.n, b.more));
              if (b.more) tip = W.more(b.n);
            }
            let h =
              '<div class="rl-ns st-' +
              E(st) +
              '"' +
              node(name, cr) +
              '><div class="rl-ns-main">' +
              Kit.mini(c.kind, 26) +
              '<span class="rl-r-name">' +
              E(c.name) +
              '</span>' +
              pill(c.kind) +
              (c.forEach ? '<span class="rl-tag">for_each</span>' : '') +
              (cr && (cr.started || st !== 'pending') ? chip(st, cr.started, cr.finished, '', L.until(cr.v)) : '') +
              (note.length ? '<span class="rl-ns-note"' + (tip ? ' title="' + E(tip) + '"' : '') + '>' + E(note.join(' · ')) + '</span>' : '') +
              '</div>' +
              IO.button(io, () => IO.step(c, name, cr)) +
              '</div>';
            if (c.forEach) h += block(c, name, depth, rec);
            else if (c.kind === 'looprail') {
              const inner = line.kids(c.id);
              const sk = 'x|' + name + '/' + at(rec);
              const sub = M.on(sk, false);
              const rs = cr ? M.rounds(cr.v) : [];
              if (inner.length && cr && rs.length) h += '<div class="rl-ns-sub"' + inside(name, cr) + '>' + loops(cr.v, name, rs, (r) => nested(inner, M.kid(r), r, depth + 1)) + '</div>';
              else if (inner.length)
                h +=
                  '<div class="rl-ns-sub"' +
                  inside(name, cr) +
                  '>' +
                  tog(sk, sub, 'btn rl-fe-tog', sub ? 'Hide its steps' : 'Show its ' + count(inner.length, 'step')) +
                  (sub ? nested(inner, cr ? M.kid(cr) : name + '/', rec, depth + 1) : '') +
                  '</div>';
            }
            return h;
          })
          .join('') +
        '</div>'
      );
    }

    // fold is the line that folds the items of the group g away, and names
    // their keys.
    function fold(g: looprail.items.Fold, key: string, rec: Rec, open: boolean): string {
      const k = 'g|' + key + '|' + g.group;
      const l = M.loop(rec);
      const hides = g.items.map((it) => rec.v.name + '[' + it.index + ']').join(' ');
      return (
        '<div class="rl-fold st-' +
        E(g.group === 'notrun' ? 'pending' : g.group) +
        '" data-hides="' +
        E(hides) +
        '"' +
        (l === null ? '' : ' data-loop="' + l + '"') +
        '>' +
        '<span class="rl-fold-n">' +
        g.items.length +
        ' ' +
        E(g.words) +
        '</span>' +
        tog(k, open, 'btn rl-fe-tog', open ? 'hide' : 'show') +
        '</div>'
      );
    }

    function plainRows(rec: Rec, items: looprail.items.Item[], key: string, s: LooprailDesignStep): string {
      const f = M.filters.get(key) || '';
      let h = '';
      if (M.filtered(items))
        h +=
          '<input type="search" class="rl-fe-filter" data-filter="' +
          E(key) +
          '" data-k="f|' +
          E(key) +
          '" value="' +
          E(M.filters.get(key) || '') +
          '" placeholder="Filter ' +
          items.length +
          ' items" aria-label="Filter the items of ' +
          E(s.name) +
          '">';
      if (f) {
        const hit = items.filter((it) => M.matches(it, f));
        return h + (hit.length ? hit.map((it) => plainRow(s, rec, it)).join('') : '<p class="lv-more rl-fe-none">No item matches.</p>');
      }
      const lay = M.layout(items, false);
      lay.first.forEach((it) => {
        h += plainRow(s, rec, it);
      });
      lay.folds.forEach((g) => {
        const open = M.on('g|' + key + '|' + g.group, false);
        h += fold(g, key, rec, open);
        if (open) h += g.items.map((it) => plainRow(s, rec, it)).join('');
      });
      return h;
    }

    // railRows lists the rows of a looprail step's items, and under them the
    // fold of those that passed, which shows them in their places when open.
    // by holds the gates inside each item that sent its run back, and all
    // whether the stop opens their timelines.
    function railRows(rec: Rec, items: looprail.items.Item[], key: string, s: LooprailDesignStep, depth: number, by: Record<string, looprail.items.Gate[]>, all: boolean): string {
      const kids = line.kids(s.id);
      const lay = M.layout(items, true);
      let shown = lay.first;
      let h = '';
      lay.folds.forEach((g) => {
        const open = M.on('g|' + key + '|' + g.group, false);
        if (open) shown = items;
        h += fold(g, key, rec, open);
      });
      return shown.map((it) => railRow(s, rec, it, kids, depth, by[it.index] || [], all)).join('') + h;
    }

    // loops is one group per loop of the looprail step v, run as name, that
    // ran more than once: its name, how it ended, its for_each items, when it
    // ran, and folded open the latest, inside what draw(rec) gives for the
    // run rec of that loop.
    function loops(v: LooprailStepView, name: string, rs: looprail.items.Round[], draw: (rec: Rec) => string): string {
      let h = '<div class="rl-loops" data-el="loops">';
      rs.forEach((r) => {
        const k = 'l|' + name + '|' + r.n;
        const open = M.on(k, r.latest);
        const when = r.started ? clock(r.started) + (r.finished ? '–' + clock(r.finished) : '') : '';
        // The server sends every loop with its status.
        const st = r.status as string;
        h +=
          '<div class="rl-loop st-' +
          E(st) +
          (open ? ' is-open' : '') +
          '" data-loop-of="' +
          E(name) +
          '" data-n="' +
          r.n +
          '"><div class="rl-loop-head">' +
          tog(k, open, 'rl-loop-lab', '<span class="rl-caret" aria-hidden="true"></span><span class="rl-r-name">' + E(r.name) + '</span>', ' title="' + (open ? 'Fold' : 'Open') + ' its steps"') +
          chip(st, r.started, r.finished) +
          (r.items ? '<span class="rl-loop-n">' + E(count(r.items, 'item')) + '</span>' : '') +
          (when ? '<span class="rl-loop-when">' + E(when) + '</span>' : '') +
          '</div>';
        if (open) {
          const rec: Rec = M.round(v, r.n);
          rec.grouped = true;
          h += '<div class="rl-loop-body">' + draw(rec) + '</div>';
        }
        h += '</div>';
      });
      return h + '</div>';
    }

    // block is the rows of the for_each step s, run as name, within the run
    // of its parent prec: a line that sums them up and says the loops back
    // inside, then the rows, or nothing while the run has not reported its
    // list. A looprail step that ran more than once has them per loop. lane,
    // for a stop in a lane, gets the summary for the stop's own line.
    function block(s: LooprailDesignStep, name: string, depth: number, prec?: Rec | null, lane?: Lane | null): string {
      const v = L.step(name);
      if (!v) return '';
      const rail = s.kind === 'looprail';
      const chosen = depth ? null : M.sel.get(name);
      const rec: Rec | null = prec && !prec.cur && !prec.base ? M.pick(v, prec) : M.record(v, chosen);
      const rs = rail && rec && (chosen === null || chosen === undefined) ? M.rounds(v) : [];
      if (rs.length) return loops(v, name, rs, (r) => rows(s, v, name, depth, r) || '<p class="lv-more rl-fe-none">No items.</p>');
      return rows(s, v, name, depth, rec, lane);
    }

    // strip is one cell per item, in list order, each in its item's state.
    function strip(items: looprail.items.Item[], said: string): string {
      return (
        '<span class="rl-strip" role="img" aria-label="' +
        E(said) +
        '">' +
        items
          .map((it) => {
            const st = it.notRun ? 'pending' : it.status;
            const word = it.notRun ? 'not run' : it.stopped ? 'stopped' : L.says(it.status, it.until);
            return '<span class="rl-cell st-' + E(st) + '" title="' + E(it.label + ' · ' + word) + '"></span>';
          })
          .join('') +
        '</span>'
      );
    }

    function rows(s: LooprailDesignStep, v: LooprailStepView, name: string, depth: number, rec: Rec | null, lane?: Lane | null): string {
      const rail = s.kind === 'looprail';
      // A step sent back to wait runs its list again, so it shows none.
      if (!rec || (rec.cur && !rec.base && rec.status === 'pending')) return '';
      const key = name + at(rec);
      const idx = M.indices(rec, rail);
      if (!idx.length) {
        const entries = rec.outputs && rec.outputs.entries;
        const empty = rec.status === 'skipped' && Array.isArray(entries) && !entries.length;
        return empty ? '<div class="rl-fe is-empty"><p class="rl-fe-sum">No items: its list was empty.</p></div>' : '';
      }
      const items = idx.map((i) => M.item(rec, i, rail));
      const n = M.tally(items);
      const total = rec.labels ? rec.labels.length : null;
      const b = rec.base || name;
      const l = rail ? M.loops(b + '[', rec) : [];
      const by = M.byItem(l, b);
      const all = M.on('T|' + key, false);
      const head = (n.passed || 0) + (total !== null ? ' of ' + total : '') + ' passed';
      let more = '';
      (
        [
          ['running', 'running'],
          ['asking', 'need input'],
          ['waiting', 'waiting for their condition'],
          ['failed', 'failed'],
          ['stopped', 'stopped'],
          ['skipped', 'skipped'],
          ['notrun', 'did not run'],
        ] as const
      ).forEach((g) => {
        if (n[g[0]]) more += ' · ' + n[g[0]] + ' ' + g[1];
      });
      if (n.pending && total !== null) more += ' · ' + n.pending + ' waiting';
      // A lane's rows start folded, as its strip shows how its items stand,
      // unless an item asks or failed.
      const rk = 'r|' + key;
      const open = M.on(rk, lane ? !!(n.asking || n.failed) : (rec.grouped && !rec.cur) || !M.quiet(rec, items, l));
      const h = '<div class="rl-fe' + (depth ? ' is-nested' : '') + '" data-name="' + E(name) + '"' + inside(name, rec) + '>';
      let body = '';
      if (!rec.cur && !rec.grouped)
        body +=
          '<p class="rl-fe-was">' +
          E(
            M.runs(v)
              .filter((r) => r.sel === rec.sel)
              .map((r) => {
                const t = M.said(r);
                return t.charAt(0).toUpperCase() + t.slice(1);
              })[0],
          ) +
          ', an earlier run: its items as they ended.</p>';
      if (lane) {
        const words = head + more;
        const cnt = total !== null ? (n.passed || 0) + '/' + total : (n.passed || 0) + ' passed';
        lane.line =
          (rec.labels && rec.labels.length <= STRIP ? strip(items, words) : '') +
          '<span class="rl-fe-n" title="' +
          E(words) +
          '">' +
          E(cnt) +
          '</span>' +
          tog(rk, open, 'btn rl-fe-tog', open ? 'Hide rows' : 'Rows');
      } else
        body +=
          '<div class="rl-fe-head"><p class="rl-fe-sum"><b>' + head + '</b>' + more + '</p>' + tog(rk, open, 'btn rl-fe-tog', open ? 'Hide rows' : 'Show ' + count(items.length, 'row')) + '</div>';
      // The stop says how many items looped back, once: what and how is on
      // each item's row, in its timelines. A loop back in no item is
      // counted, and its timeline opens here.
      if (l.length) {
        const looped = Object.keys(by.items).length;
        const other = by.other.length;
        body +=
          '<div class="rl-fe-loop"><span class="rl-fe-loop-t"><span class="rl-fe-loop-i" aria-hidden="true">↺</span> ' +
          (looped ? '<b>' + count(looped, 'item') + '</b> looped back inside' : '') +
          (other ? (looped ? ' · ' : '') + count(other, 'gate') + ' sent the run back' : '') +
          '</span>' +
          (open || other ? tog('T|' + key, all, 'btn rl-fe-tog', (all ? 'Hide' : 'Show') + ' timelines', ' data-forget="' + E('t|' + b + '[') + '"') : '') +
          '</div>';
        if (all && other) body += '<div class="rl-tls">' + by.other.map((x) => timeline(x, b, rec)).join('') + '</div>';
      }
      if (open) body += '<div class="rl-fe-rows">' + (rail ? railRows(rec, items, key, s, depth, by.items, all) : plainRows(rec, items, key, s)) + '</div>';
      // A lane's stop with its rows folded and nothing to say has nothing
      // under its line.
      return body ? h + body + '</div>' : '';
    }

    function swap(host: HTMLElement, html: string): boolean {
      if (host.dataset.sig === html) return false;
      const a = document.activeElement as HTMLInputElement | null;
      let focus: string | null = null;
      let caret: number | null = null;
      if (a && host.contains(a)) {
        focus = a.dataset.tog ? '[data-tog="' + a.dataset.tog + '"]' : a.dataset.io ? '[data-io="' + a.dataset.io + '"]' : a.dataset.filter ? '[data-filter="' + a.dataset.filter + '"]' : null;
        caret = a.selectionStart;
      }
      looprail.markup.put(host, html);
      host.querySelectorAll<HTMLElement>('[data-started]').forEach((t) => {
        t.textContent = F.elapsed(t.dataset.started);
      });
      if (focus) {
        const sel = focus;
        const to = Array.from(host.querySelectorAll<HTMLInputElement>('[data-tog], [data-io], [data-filter]')).filter((e) => e.matches(sel))[0];
        if (to) {
          to.focus({ preventScroll: true });
          // A button has no setSelectionRange, and no caret to keep.
          if (caret !== null && to.setSelectionRange) to.setSelectionRange(caret, caret);
        }
      }
      host.dataset.sig = html;
      return true;
    }

    // summary puts the summary of a lane's for_each stop on its line, first
    // among its actions, so the two wrap together, or takes it away when
    // html is empty.
    function summary(it: HTMLElement, html: string): boolean {
      // Every stop line.ts draws has its row and its text.
      const tx = it.querySelector(':scope > .rl-row > .rl-tx') as HTMLElement;
      let acts = tx.querySelector(':scope > .rl-acts');
      let host = acts && acts.querySelector<HTMLElement>(':scope > .rl-fe-line');
      if (!html) {
        if (!host) return false;
        host.remove();
        return true;
      }
      if (!acts) {
        acts = document.createElement('div');
        acts.className = 'rl-acts';
        tx.append(acts);
      }
      if (!host) {
        host = document.createElement('span');
        host.className = 'rl-fe-line';
        acts.insertBefore(host, acts.querySelector(':scope > .btn'));
      }
      return swap(host, html);
    }

    // nameOf is the name the run gave an execution; the server names every
    // one.
    function nameOf(v: LooprailStepView): string {
      return v.name as string;
    }

    function paint(): void {
      let changed = false;
      root.querySelectorAll<HTMLElement>('.rl-item[data-foreach][data-path]').forEach((it) => {
        const s = line.step(it.dataset.id as string);
        const x = L.executions(it.dataset.path as string);
        let host = it.querySelector<HTMLElement>(':scope > .rl-fes');
        // A stop in a lane that ran once sums its items up on its line.
        const lane: Lane | null = x.length === 1 && (it.parentElement as HTMLElement).classList.contains('rl-lane') ? { line: '' } : null;
        const html = !s
          ? ''
          : x.length === 1
            ? block(s, nameOf(x[0]), 0, null, lane)
            : x
                .map((v) => {
                  const b = block(s, nameOf(v), 0);
                  return b && '<p class="rl-fe-of"><code>' + E(v.name) + '</code></p>' + b;
                })
                .join('');
        if (summary(it, lane ? lane.line : '')) changed = true;
        if (!html) {
          if (host) {
            host.remove();
            changed = true;
          }
          return;
        }
        if (!host) {
          host = document.createElement('div');
          host.className = 'rl-fes';
          host.setAttribute('data-el', 'rows');
          it.insertBefore(host, it.querySelector(':scope > .rl-sub'));
        }
        if (swap(host, html)) changed = true;
      });
      // A looprail step that runs once, not per item, has its steps on the
      // line below its stop: those of its latest loop. Its loops before are
      // groups above them.
      root.querySelectorAll<HTMLElement>('.rl-item[data-path]:not([data-foreach])').forEach((it) => {
        const s = line.step(it.dataset.id as string);
        const x = L.executions(it.dataset.path as string);
        let host = it.querySelector<HTMLElement>(':scope > .rl-lps');
        const v = s && s.kind === 'looprail' && x.length === 1 ? x[0] : null;
        const rs = v ? M.rounds(v) : [];
        const inner = s ? line.kids(s.id) : [];
        const html =
          v && rs.length && inner.length
            ? loops(v, nameOf(v), rs, (r) => (r.cur && !r.base ? '<p class="lv-more">Its steps are on the line below.</p>' : nested(inner, M.kid(r), r, 1)))
            : '';
        if (!html) {
          if (host) {
            host.remove();
            changed = true;
          }
          return;
        }
        if (!host) {
          host = document.createElement('div');
          host.className = 'rl-lps';
          host.setAttribute('data-el', 'loops');
          it.insertBefore(host, it.querySelector(':scope > .rl-sub'));
        }
        if (swap(host, html)) changed = true;
      });
      // looprail-rows-drawn tells the scripts that add to the rows they were
      // drawn anew, as a filter does with no event of its own.
      if (changed) {
        line.draw();
        document.dispatchEvent(new Event('looprail-rows-drawn'));
      }
    }

    L.onPaint(paint);
    document.addEventListener('looprail-line-drawn', paint);
    document.addEventListener('looprail-rows', paint);
    // A toggle anywhere on the line flips what it opens and paints the rows
    // again.
    document.addEventListener(
      'click',
      (e) => {
        const t = e.target as HTMLElement;
        const b = t.closest ? t.closest<HTMLElement>('.railhost .line [data-tog]') : null;
        if (!b) return;
        e.stopPropagation();
        // The stop's toggle of the timelines sets every row's.
        if (b.dataset.forget) M.forget(b.dataset.forget);
        M.flip(b.dataset.tog as string, b.dataset.on === '1');
        document.dispatchEvent(new Event('looprail-rows'));
      },
      true,
    );
    // A step or a round of a timeline opens that run of its step.
    root.addEventListener('click', (e) => {
      const t = e.target as HTMLElement;
      const b = t.closest ? t.closest<HTMLElement>('[data-goto]') : null;
      const N = looprail.nodes;
      if (!b || !N) return;
      const go = b.dataset.goto as string;
      const loop = b.dataset.gotoLoop === undefined ? null : +b.dataset.gotoLoop;
      if (!N.open(go, loop, 'detail') && loop !== null) N.open(go, null, 'detail');
    });
    document.addEventListener('input', (e) => {
      const f = e.target as HTMLInputElement;
      if (!f.dataset || !f.dataset.filter || !root.contains(f)) return;
      M.filters.set(f.dataset.filter, f.value);
      paint();
    });
    paint();
  });
}
