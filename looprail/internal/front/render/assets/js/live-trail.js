// live-trail.js is the trail beside the Line view, in the frame of
// live-trail-panel.js: the run's log records grouped as episodes, one per
// step run, nested the way the Line nests, and drawn by a view. It builds
// the episodes from the step views, so the whole run is listed before any
// record of it; holds the rows of the episodes the reader can see, live and
// fetched a page at a time through search, and drops them again once they
// are folded away; folds an episode by the rules of looprailItems; orders
// them, follows the run live, scopes them to a node and keeps a selection;
// and draws the head: the scope, the jump bar that counts the failures and
// send-backs and opens their index, grouped by step, which jumps to one and
// flashes it, the follow button and the view toggle. A click on a row or a
// header opens its node on the Line with looprailNodes. As
// window.looprailTrail:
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
//   repaint()
//
// A view marks every header and row with data-key, data-loop and data-id
// (its record's id), a header with data-ep, and its controls with data-act:
// fold, quiet, more, scope, earlier, later, show, expand, all. The trail
// handles them. After every draw it dispatches looprail-trail on document.
window.looprailTrail = (function () {
  'use strict';
  var L = window.looprailLive, M = window.looprailItems, R = window.looprailRecords, P = window.looprailPanel, TN = window.looprailTrailNames;
  // PER rows of an episode are drawn at first, STEP more each time; BUDGET
  // rows are drawn in all and KIDS episodes of one for_each. PAGE records
  // are fetched at a time, HOLD are held per episode and CAP in all, by at
  // most FETCHES requests at once. LINES lines of a failed output show.
  // What a jump in the jump index reaches flashes for FLASH ms.
  var PER = 30, STEP = 30, BUDGET = 300, KIDS = 100, PAGE = 50, HOLD = 400, CAP = 3000, FETCHES = 4, LINES = 12, FLASH = 1500;
  var views = [], current = null, held = new Map(), dropped = new Set(), calls = new Map(), activity = new Map();
  var S = {
    follow: true, scope: '', sel: null, focus: null, opened: new Map(), quiet: new Set(), more: new Set(), windows: new Map(),
    expanded: new Set(), all: new Set(), frozen: null, fresh: 0, lastBlock: new Map(),
    index: false, shut: new Set(), raw: new Set(), flash: null
  };
  var head = null, body = null, host = null, pill = null, scopeBar = null, jumps = null, followBtn = null, toggle = null, slotEl = null;
  var model = { roots: [], list: [], byId: new Map() }, queued = false, mine = -1, told = '', running = 0, waiting = [];

  function given(x) { return x !== undefined && x !== null; }
  function time(t) { return t ? Date.parse(t) : NaN; }
  function esc(s) { return window.LooprailKit.esc(s); }
  function lineApi() { return window.looprailLine && window.looprailLine.stepAt ? window.looprailLine : null; }
  function designOf(name) { var l = lineApi(), v = L.step(name); return l ? l.stepAt(v ? v.path : name.replace(/\[\d+\]/g, '')) : null; }
  function kidsOf(d) { var l = lineApi(); return l && d ? l.kids(d.id) : []; }
  function idOf(key, loop) { return key + '~' + loop; }

  // ---- the rows held ----

  function hold(id) {
    var h = held.get(id);
    if (!h) { h = { recs: [], ids: new Set(), older: null, later: '', loading: false, asked: false, rows: null }; held.set(id, h); }
    return h;
  }

  function order(a, b) { return time(a.at) - time(b.at) || (a.seq || 0) - (b.seq || 0); }

  // add puts records into what an episode holds, oldest first, keeping its
  // newest HOLD.
  function add(h, recs) {
    var grew = false;
    recs.forEach(function (r) {
      var id = R.id(r);
      if (h.ids.has(id)) return;
      h.ids.add(id);
      h.recs.push(r);
      grew = true;
    });
    if (!grew) return;
    h.recs.sort(order);
    if (h.recs.length > HOLD) {
      h.recs.splice(0, h.recs.length - HOLD).forEach(function (r) { h.ids.delete(R.id(r)); });
      h.older = true;
    }
    h.rows = null;
  }

  function rowsOf(id) {
    var h = held.get(id);
    if (!h) return [];
    if (!h.rows) h.rows = R.fold(h.recs);
    return h.rows;
  }

  function total() { var n = 0; held.forEach(function (h) { n += h.recs.length; }); return n; }

  // prune drops what the episodes the reader cannot see hold, the longest
  // quiet first, once the trail holds more than CAP records.
  function prune(drawn) {
    if (total() <= CAP) return;
    var gone = Array.from(held.keys()).filter(function (id) { return !drawn.has(id) && !held.get(id).loading; });
    gone.sort(function (a, b) { return (activity.get(a) || 0) - (activity.get(b) || 0); });
    for (var i = 0; i < gone.length && total() > CAP * 0.8; i++) { held.delete(gone[i]); dropped.add(gone[i]); }
  }

  // fresh is whether a live record starts a row of its own.
  function fresh(r, run) {
    if (r.kind === 'result') return false;
    if (r.block && (r.kind === 'thought' || r.kind === 'message' || r.kind === 'output')) {
      var was = S.lastBlock.get(run);
      S.lastBlock.set(run, r.block);
      if (S.lastBlock.size > 2000) S.lastBlock.delete(S.lastBlock.keys().next().value);
      return was !== r.block;
    }
    return true;
  }

  function heard(r) {
    var run = R.runOf(r), t = time(r.at) || Date.now();
    activity.set(run, t);
    if (r.source === 'looprail' && r.kind === 'step') { queue(); return; }
    if (r.kind === 'call') calls.set(run, (calls.get(run) || 0) + 1);
    if (!S.follow && fresh(r, run)) S.fresh++;
    var h = hold(run);
    // An episode shown from the middle of its records takes no live record
    // until the pages after it reach the newest.
    if (!h.later) add(h, [r]);
    queue();
  }

  // ---- fetching ----

  function limit(job) {
    if (running >= FETCHES) { waiting.push(job); return; }
    running++;
    job().then(function () {
      running--;
      if (waiting.length) limit(waiting.shift());
    });
  }

  function filterOf(e) { return Object.assign(R.search.filter(e.key, e.loop), { kind: '!step' }); }

  // own keeps the records of a page that are the episode's own: a step's
  // filter matches what runs inside it too.
  function own(e, recs) {
    var f = R.search.filter(e.key, e.loop);
    return recs.filter(function (r) { return R.key(r) === e.key && (!given(f.loop) || (r.loop || 0) === e.loop); });
  }

  // fetch asks for a page of an episode's records: its newest, those
  // before or after an id, or around one. A page asked for while another
  // loads waits for it; its newest again is not asked for.
  function fetch(e, at) {
    var h = hold(e.id);
    if (h.loading) return at ? h.pending.then(function () { return fetch(e, at); }) : Promise.resolve(false);
    h.loading = true;
    h.pending = new Promise(function (done) {
      limit(function () {
        return R.search.page(filterOf(e), Object.assign({ limit: PAGE }, at || {})).then(function (p) {
          h.loading = false;
          if (p.error) { h.error = p.error; queue(); done(false); return; }
          h.error = '';
          var recs = own(e, p.records);
          if (at && at.around && !recs.some(function (r) { return h.ids.has(R.id(r)); })) { h.recs = []; h.ids = new Set(); h.later = p.after; }
          if (at && at.after) h.later = p.after;
          add(h, recs);
          if (!at || at.before || at.around) h.older = !!p.before;
          dropped.delete(e.id);
          queue();
          done(true);
        });
      });
    });
    return h.pending;
  }

  // whole is whether the page saw every record of the episode live.
  function whole(e) {
    if (dropped.has(e.id)) return false;
    var since = L.since(), h = held.get(e.id);
    if (h && h.older) return false;
    return !since || time(e.started) >= since;
  }

  // leaf is whether an episode has rows of its own to fetch: a for_each
  // step and a looprail step or item hold only what runs inside them.
  function leaf(e) { return !e.forEach && e.kind !== 'looprail'; }

  function need(e) {
    var h = hold(e.id);
    if (h.asked || h.loading || !leaf(e) || whole(e)) return;
    h.asked = true;
    fetch(e, null);
  }

  // ---- the episodes ----

  // runsIn is the runs of the step view v that started within the run prec
  // of its parent, or every run that started for a top step.
  function runsIn(v, prec) {
    if (!v) return [];
    var rs = M.runs(v);
    if (!rs.length) rs = [{ sel: null, n: v.loops || 1, retry: v.retry || 0, status: v.status }];
    var from = prec ? time(prec.started) : NaN, to = prec && !prec.cur ? time(prec.finished) : NaN;
    return rs.map(function (r) { return { r: r, rec: M.record(v, r.sel) }; }).filter(function (x) {
      var s = time(x.rec.started);
      if (isNaN(s)) return false;
      if (!prec) return true;
      return (isNaN(from) || s >= from - 1000) && (prec.cur || isNaN(to) || s <= to + 1000);
    });
  }

  function make(key, loop, parent, kind) {
    var id = idOf(key, loop);
    return {
      id: id, key: key, loop: loop, parent: parent, depth: 0, kind: kind, kids: [], items: null, loops: [], forEach: false,
      many: false, old: false, back: null, rows: [], earlier: 0, later: false, starved: 0, folds: [], more: 0, shown: []
    };
  }

  function stepEp(v, x, parent) {
    var rec = x.rec, name = v.name, d = designOf(name), kind = d ? d.kind : v.kind, rail = kind === 'looprail', e = make(name, x.r.n, parent, kind);
    e.v = v; e.rec = rec; e.design = d; e.run = x.r; e.state = M.state(rec, name); e.started = rec.started; e.finished = rec.finished;
    e.title = d ? d.name : name.slice(name.lastIndexOf('/') + 1);
    e.forEach = d ? d.forEach : !!(rec.labels || rec.items.length);
    if (e.forEach) {
      if (!(rec.cur && rec.status === 'pending')) {
        e.items = M.indices(rec, rail).map(function (i) { return M.item(rec, i, rail); });
        e.loops = rail ? M.loops((rec.base || name) + '[', rec) : [];
        e.items.forEach(function (it) { if (!it.notRun && (it.status !== 'pending' || it.from)) e.kids.push(itemEp(e, it, rail)); });
      }
    } else if (rail) nest(e, M.kid(rec), rec);
    return e;
  }

  function itemEp(p, it, rail) {
    var e = make(p.key + '[' + it.index + ']', p.loop, p, p.kind);
    e.item = it; e.v = p.v; e.design = p.design; e.rec = p.rec; e.state = it.status; e.started = it.from; e.finished = it.to;
    e.title = it.label;
    // A loop of a looprail step before its latest has its steps under its
    // loop path.
    if (rail) nest(e, p.rec.base ? M.kid(p.rec, it.index) : e.key + '/', p.rec);
    return e;
  }

  // runs makes an episode of each run x of the step view v, numbers its
  // send-backs and greys every run but the last.
  function runs(v, xs, parent) {
    var d = designOf(v.name), l = lineApi(), backs = 0;
    return xs.map(function (x, i) {
      var e = stepEp(v, x, parent);
      e.many = xs.length > 1 || v.loops > 1 && L.again(v);
      e.old = i < xs.length - 1;
      if (d && d.onFail && !x.rec.cur) {
        var b = M.backs(v, x.rec);
        if (b.n && b.last && b.last.sel === x.rec.sel) {
          var to = l && l.step(d.onFail.to);
          e.back = { to: to ? to.name : d.onFail.to, n: ++backs, max: d.onFail.loops };
        }
      }
      return e;
    });
  }

  function nest(e, prefix, rec) {
    kidsOf(e.design).forEach(function (c) {
      var cv = L.step(prefix + c.name);
      if (cv) e.kids = e.kids.concat(runs(cv, runsIn(cv, rec), e));
    });
    e.loops = M.loops(prefix, rec);
  }

  // quiet is whether an episode folds: the rule a stop folds its rows by,
  // with the episode and its children as the items.
  function quiet(e) {
    var items = e.kids.map(function (k) { return { status: k.bad ? 'failed' : k.state, stopped: !!(k.item && k.item.stopped) }; });
    items.push({ status: e.state, stopped: !!(e.item && e.item.stopped) });
    return M.quiet({ status: e.state }, items, e.loops);
  }

  function settle(e) {
    e.kids.forEach(settle);
    e.bad = e.state === 'failed' && !(e.item && e.item.stopped) || e.kids.some(function (k) { return k.bad; });
    e.quiet = quiet(e);
    var t = Math.max(time(e.started) || 0, time(e.finished) || 0, activity.get(e.id) || 0);
    e.kids.forEach(function (k) { t = Math.max(t, k.last); });
    e.last = t;
    e.live = e.state === 'running' || e.state === 'asking';
  }

  function top() {
    return L.all().filter(function (v) { return v.name.indexOf('/') < 0 && v.name.indexOf('[') < 0; });
  }

  function build() {
    var roots = [];
    top().forEach(function (v) { roots = roots.concat(runs(v, runsIn(v, null), null)); });
    roots.forEach(settle);
    var byId = new Map(), all = [];
    (function walk(list) { list.forEach(function (e) { byId.set(e.id, e); all.push(e); walk(e.kids); }); })(roots);
    return { roots: roots, all: all, byId: byId };
  }

  // ---- what is drawn ----

  function inside(e, id) { for (var x = e; x; x = x.parent) if (x.id === id) return true; return false; }
  function holds(e) { return !!S.sel && !!S.sel.ep && inside(S.sel.ep, e.id); }

  function isOpen(e) {
    if (S.opened.has(e.id)) return S.opened.get(e.id);
    return e.key === S.scope || !e.quiet || holds(e);
  }

  // rank orders siblings: while following by their latest activity, the
  // live ones last; while paused as they were when the trail paused, and
  // the new ones after them by their start.
  function sorted(list) {
    var a = list.slice();
    if (S.follow || !S.frozen) {
      a.sort(function (x, y) {
        return (x.live ? 1 : 0) - (y.live ? 1 : 0) || (x.live ? (time(x.started) || 0) - (time(y.started) || 0) : x.last - y.last) || x.loop - y.loop;
      });
    } else {
      a.sort(function (x, y) {
        var fx = S.frozen.get(x.id), fy = S.frozen.get(y.id);
        return (given(fx) ? fx : 1e9 + (time(x.started) || 0)) - (given(fy) ? fy : 1e9 + (time(y.started) || 0));
      });
    }
    return a;
  }

  // lay is the children an open episode shows: a for_each's items that
  // the rows of the Line fold away are folded into a line per group, unless
  // the reader showed them, and at most KIDS more.
  function lay(e) {
    var kids = e.kids;
    e.folds = [];
    e.refold = 0;
    if (e.forEach && e.items) {
      var layout = M.layout(e.items, e.kind === 'looprail'), away = new Set(), seen = !L.since() || time(e.started) >= L.since();
      layout.folds.forEach(function (g) {
        var eps = kids.filter(function (k) { return g.items.indexOf(k.item) >= 0; }), n = 0;
        eps.forEach(function (k) { away.add(k); (function walk(x) { n += calls.get(x.id) || 0; x.kids.forEach(walk); })(k); });
        e.folds.push({ group: g.group, words: g.words, n: g.items.length, eps: eps.length, calls: seen ? n : null });
      });
      if (S.quiet.has(e.id)) { e.refold = away.size; e.folds = []; }
      else kids = kids.filter(function (k) { return !away.has(k); });
    }
    kids = sorted(kids);
    // Past KIDS, the newest are drawn: the order puts them last.
    e.more = S.more.has(e.id) ? 0 : Math.max(0, kids.length - KIDS);
    e.shown = e.more ? kids.slice(e.more) : kids;
  }

  function roots0(m) {
    if (!S.scope) return m.roots;
    var r = m.all.filter(function (e) { return e.key === S.scope; });
    return r.length ? r : m.roots;
  }

  // window chooses what is drawn: the open episodes in order, and their
  // newest rows, at most BUDGET in all, given out from the selection, else
  // the bottom while following, else the top of what the reader sees.
  function frame(m, anchor) {
    var list = [], open = [];
    (function walk(eps, depth) {
      sorted(eps).forEach(function (e) {
        e.depth = depth;
        e.open = isOpen(e);
        e.rows = []; e.earlier = 0; e.starved = 0; e.later = false;
        e.input = '';
        list.push(e);
        if (!e.open) return;
        lay(e);
        if (leaf(e) || rowsOf(e.id).length) open.push(e);
        walk(e.shown, depth + 1);
      });
    })(roots0(m), 0);
    var want = open.map(function (e) { var r = rowsOf(e.id); return Math.min(r.length, S.windows.get(e.id) || PER); });
    var focus = S.focus ? open.findIndex(function (e) { return e.id === S.focus; }) : -1;
    if (focus < 0) focus = S.follow ? open.length - 1 : Math.max(0, open.findIndex(function (e) { return e.id === anchor; }));
    var left = BUDGET, got = open.map(function () { return 0; });
    for (var step = 0; step < 2 * open.length && left > 0; step++) {
      var i = focus + (step % 2 ? -(step + 1) / 2 : step / 2);
      if (i < 0 || i >= open.length) continue;
      got[i] = Math.min(want[i], left);
      left -= got[i];
    }
    open.forEach(function (e, i) {
      var r = rowsOf(e.id), h = held.get(e.id);
      e.rows = got[i] ? r.slice(r.length - got[i]) : [];
      e.starved = want[i] - got[i];
      e.earlier = Math.max(0, r.length - want[i]);
      e.older = leaf(e) && !whole(e) && !(h && h.older === false && h.asked);
      e.later = !!(h && h.later);
      e.loading = !!(h && h.loading);
      e.error = h && h.error || '';
    });
    list.forEach(function (e) {
      var j = R.join(e.key, e.loop);
      e.input = j.input;
      e.crumbs = chain(e);
      e.summary = M.settled(e.state) && !e.live ? R.summary(e.key, e.loop) : '';
      var st = R.status(e.key, e.loop);
      e.record = st ? st.id : '';
    });
    return { list: list, open: open };
  }

  // crumbs is the steps and items of a key, each with its own key: region,
  // eu, zone, eu/b for region[0]/zone[1].
  function crumbs(k) {
    var out = [], re = /(?:^|\/)([^/[]+)|\[(\d+)\]/g, m, at = '';
    while ((m = re.exec(k))) {
      if (m[1] !== undefined) { at = at ? at + '/' + m[1] : m[1]; out.push({ key: at, label: m[1] }); continue; }
      var v = L.step(at), i = +m[2], raw = v && v.labels ? v.labels[i] : null;
      if (!given(raw) && v) { var it = (v.items || []).filter(function (x) { return x.index === i; })[0]; raw = it ? it.label : null; }
      at += '[' + m[2] + ']';
      out.push({ key: at, label: M.label(raw, i) });
    }
    return out;
  }

  // chain is the crumbs of an episode from the episodes above it, each
  // item named as it was in its own run.
  function chain(e) {
    var out = [];
    for (var x = e; x; x = x.parent) out.unshift({ key: x.key, label: x.title });
    return out;
  }

  // ---- how a row says itself ----

  function pad(n) { return (n < 10 ? '0' : '') + n; }
  function clock(at) { var d = new Date(at); return isNaN(d.getTime()) ? '' : pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds()); }
  var TAGS = { thought: 'think', message: 'msg', output: 'out', file: 'file', result: 'result', stderr: 'err', question: 'ask', answer: 'answer', task: 'task' };
  function tag(w) {
    if (w.kind === 'call') return w.source === 'shell' ? '$' : w.source === 'agent' ? 'tool' : w.source;
    return TAGS[w.kind] || w.kind;
  }
  function tail(w) {
    if (w.kind === 'call') {
      if (!w.end) return { text: '⋯', cls: '' };
      var t = w.source === 'shell' && /^exit 0$/.test(w.end.text) ? '' : w.end.text;
      return { text: (w.failed ? '✗ ' : '✓ ') + t + (w.began && w.ended !== w.began ? ' · ' + L.elapsed(w.began, w.ended) : ''), cls: w.failed ? 'bad' : 'ok' };
    }
    if (w.kind === 'result') return { text: w.failed ? '✗' : '', cls: w.failed ? 'bad' : '' };
    if (w.kind === 'thought' || w.kind === 'message') return { text: L.elapsed(w.began, w.ended), cls: '' };
    if (w.kind === 'output') return { text: '✗', cls: 'bad' };
    return { text: '', cls: '' };
  }
  function text(w) { return w.kind === 'output' ? 'failed output, ' + w.lines.length + (w.lines.length === 1 ? ' line' : ' lines') : w.text; }
  function shape(kind, px) { return window.LooprailKit.mini(kind || 'shell', px || 20); }

  // ---- the head ----

  function scopeHTML() {
    var h = '<button type="button" class="tr-cr' + (S.scope ? '' : ' is-here') + '" data-act="scope" data-scope="">run</button>';
    if (S.scope) {
      crumbs(S.scope).forEach(function (c) {
        h += '<span class="tr-sep">▸</span><button type="button" class="tr-cr' + (c.key === S.scope ? ' is-here' : '') + '" data-act="scope" data-scope="' + esc(c.key) + '">' + esc(c.label) + '</button>';
      });
      h += '<button type="button" class="tr-cr tr-x" data-act="scope" data-scope="" title="Show the whole run" aria-label="Show the whole run">✕</button>';
    }
    return h;
  }

  // ---- the jump index ----

  function path(e) { return chain(e).map(function (c) { return c.label; }).join(' ▸ '); }

  // said is what the index names an item episode e by: its value when the
  // run cut it short, which looprailTrailNames reads field by field, else
  // its title.
  function said(e) {
    var r = e.item && e.item.raw;
    if (typeof r !== 'string') return e.title;
    try { JSON.parse(r); return e.title; } catch (x) { return r; }
  }

  // index is the failures and send-backs of the run grouped as the jump
  // index lists them: a failure under the step that failed, a send-back
  // under the step it sent the run back to, the groups by their first
  // entry and each group's entries oldest first. An entry names the item it
  // ran for and its run when its step ran more than once.
  function index(m) {
    var marks = [];
    m.all.forEach(function (e) {
      var t = time(e.finished) || e.last;
      if (e.bad && !e.kids.some(function (k) { return k.bad; })) marks.push({ e: e, back: false, t: t, n: marks.length });
      if (e.back) marks.push({ e: e, back: true, t: t, n: marks.length });
    });
    marks.sort(function (a, b) { return a.t - b.t || (a.back ? 1 : 0) - (b.back ? 1 : 0) || a.n - b.n; });
    var groups = [], by = new Map();
    marks.forEach(function (x) {
      var e = x.e, s = e.item ? e.parent : e, at = null, key = s.key.replace(/\[\d+\]/g, '');
      for (var y = e; y && !at; y = y.parent) if (y.item) at = y;
      var id = x.back ? 'b:' + e.back.to : 'f:' + key, g = by.get(id);
      if (!g) {
        g = { id: id, back: x.back, title: x.back ? e.back.to : s.title, tip: x.back ? 'sent back to ' + e.back.to : key + ' failed', rows: [] };
        by.set(id, g);
        groups.push(g);
      }
      var item = TN.named(at ? said(at) : '');
      g.rows.push({
        id: x.back ? e.id + '~back' : e.id, ep: e.id, back: x.back, t: x.t, lead: x.back ? s.title : '', item: item, run: s.many ? 'r' + s.loop : '',
        tip: x.back ? path(e) + ' sent the run back to ' + e.back.to : path(e) + ' failed'
      });
    });
    // A group leaves out the path all its items end in.
    groups.forEach(function (g) {
      var tail = TN.tail(g.rows.filter(function (r) { return r.item.text && !r.item.raw; }).map(function (r) { return r.item.text; }));
      g.rows.forEach(function (r) {
        var it = !r.item.raw && tail ? r.item.text.slice(0, r.item.text.length - tail.length) : r.item.text;
        r.name = [r.lead, it].filter(Boolean).join(' · ') + (r.run ? ' ' + r.run : '');
        if (!r.name) r.name = 'run ' + r.ep.slice(r.ep.lastIndexOf('~') + 1);
      });
    });
    return groups;
  }

  // jumpHTML is the jump bar: one line counting the failures and
  // send-backs, and below it, once opened, the index of them, which
  // scrolls within itself.
  function jumpHTML(m) {
    var groups = index(m), fails = 0, backs = 0;
    if (!groups.length) return '';
    groups.forEach(function (g) { if (g.back) backs += g.rows.length; else fails += g.rows.length; });
    var h = '<div class="tr-jbar"><span class="tr-jl">jump:</span>' +
      (fails ? '<span class="tr-jc" title="' + fails + (fails === 1 ? ' failure' : ' failures') + '"><span class="tr-jx">✗</span> ' + fails + '</span>' : '') +
      (backs ? '<span class="tr-jc" title="' + backs + (backs === 1 ? ' send-back' : ' send-backs') + '"><span class="tr-jb">↩</span> ' + backs + '</span>' : '') +
      '<button type="button" class="tr-jo" data-act="jindex" aria-expanded="' + S.index + '">' + (S.index ? '▾ hide index' : '▸ show index') + '</button></div>';
    if (!S.index) return h;
    h += '<div class="tr-jidx" role="group" aria-label="Failures and send-backs">';
    groups.forEach(function (g) {
      var shut = S.shut.has(g.id);
      h += '<button type="button" class="tr-jg" data-act="jgroup" data-group="' + esc(g.id) + '" aria-expanded="' + !shut + '" title="' + esc(g.tip) + '">' +
        '<span class="tr-jt">' + (shut ? '▸' : '▾') + '</span>' + (g.back ? '<span class="tr-jb">↩</span>' : '<span class="tr-jx">✗</span>') +
        '<span class="tr-jw">' + esc(TN.cut(g.title)) + '</span><span class="tr-jn">(' + g.rows.length + ')</span></button>';
      if (shut) return;
      g.rows.forEach(function (r) {
        var here = !!S.sel && S.sel.id === r.id, raw = !!r.item.raw && S.raw.has(r.id);
        h += '<div class="tr-ji' + (here ? ' is-cur' : '') + '"><button type="button" class="tr-jump" data-act="jump" data-' + (r.back ? 'back' : 'ep') + '="' + esc(r.ep) + '" title="' + esc(r.tip) + '"' + (here ? ' aria-current="true"' : '') + '>' +
          '<span class="tr-jw" title="' + esc(r.name) + '">' + esc(TN.cut(r.name)) + '</span><span class="tr-jtime">' + (r.t ? clock(r.t) : '') + '</span></button>' +
          (r.item.raw ? '<button type="button" class="tr-jraw" data-act="jraw" data-raw="' + esc(r.id) + '" aria-expanded="' + raw + '" title="Show the raw value">{…}</button>' : '') + '</div>';
        if (raw) h += '<pre class="tr-jrv">' + esc(r.item.raw) + '</pre>';
      });
    });
    return h + '</div>';
  }

  function set(el, h) { if (el.dataset.h !== h) { el.innerHTML = h; el.dataset.h = h; } }

  // keyOf is a selector for a control of the jump bar, to find it again
  // once the bar is drawn anew.
  function keyOf(el) {
    var d = el.dataset, sel = '[data-act="' + d.act + '"]';
    if (!d.act) return '';
    ['ep', 'back', 'group', 'raw'].forEach(function (k) { if (given(d[k])) sel += '[data-' + k + '="' + d[k].replace(/["\\]/g, '\\$&') + '"]'; });
    return sel;
  }

  // paintJumps draws the jump bar, keeping where its index was scrolled to
  // and which of its controls had the focus.
  function paintJumps(m) {
    var ix = jumps.querySelector('.tr-jidx'), top = ix ? ix.scrollTop : 0, a = /** @type {HTMLElement} */ (document.activeElement);
    var focus = a && a !== document.body && jumps.contains(a) ? keyOf(a) : '';
    set(jumps, jumpHTML(m));
    ix = jumps.querySelector('.tr-jidx');
    if (ix) ix.scrollTop = top;
    var f = focus ? /** @type {HTMLElement} */ (jumps.querySelector(focus)) : null;
    if (f && f !== document.activeElement) f.focus({ preventScroll: true });
  }

  function paintHead(m) {
    set(scopeBar, scopeHTML());
    paintJumps(m);
    followBtn.textContent = S.follow ? 'following' : 'paused';
    followBtn.classList.toggle('is-on', S.follow);
    followBtn.setAttribute('aria-pressed', S.follow);
    toggle.hidden = views.length < 2;
    set(toggle, views.map(function (v) {
      return '<button type="button" class="tr-b' + (v === current ? ' is-on' : '') + '" data-act="view" data-view="' + esc(v.name) + '" aria-pressed="' + (v === current) + '">' + esc(v.label || v.name) + '</button>';
    }).join(''));
    pill.hidden = S.follow || S.fresh <= 0;
    pill.textContent = '↓ ' + S.fresh + ' new';
  }

  // peek names the episode that runs, for the phone's peek bar.
  function peek(m) {
    var run = m.all.filter(function (e) { return e.live && !e.kids.some(function (k) { return k.live; }); })
      .sort(function (a, b) { return (activity.get(b.id) || time(b.started) || 0) - (activity.get(a.id) || time(a.started) || 0); })[0];
    var words, kind = null;
    if (run) {
      var r = rowsOf(run.id), w = r[r.length - 1];
      words = chain(run).map(function (c) { return c.label; }).join(' ▸ ') + ' · ' +
        (run.state === 'asking' ? L.says('asking') : !w ? L.says(run.state) : w.kind === 'thought' ? 'thinking…' : w.kind === 'message' ? 'writing…' : text(w).split('\n')[0].slice(0, 60));
      kind = run.kind;
    } else words = 'Trail · ' + (L.over() ? 'the run is over' : m.all.length ? 'nothing runs' : 'the run is starting');
    var now = (kind || '') + '|' + words;
    if (now === told) return;
    told = now;
    var span = document.createElement('span');
    span.className = 'tr-peek' + (run ? ' st-' + run.state : '');
    span.innerHTML = (kind ? shape(kind, 22) : '') + '<span class="tr-peek-t">' + esc(words) + '</span>';
    P.peek(span);
  }

  // ---- drawing ----

  // anchorOf is the first header or row below the stuck headers, which a
  // paused trail keeps where it is.
  function anchorOf() {
    if (!body) return null;
    var top = body.getBoundingClientRect().top, els = host.querySelectorAll('[data-key]');
    for (var i = 0; i < els.length; i++) {
      var d = els[i].dataset, r = els[i].getBoundingClientRect();
      if (r.bottom > top + 96) return { id: d.ep || d.back || d.id, ep: d.ep || idOf(d.key, d.loop), off: r.top - top };
    }
    return null;
  }

  function find(id) {
    if (!id) return null;
    var esc0 = id.replace(/["\\]/g, '\\$&');
    return host.querySelector('[data-ep="' + esc0 + '"], [data-back="' + esc0 + '"]') || host.querySelector('[data-id="' + esc0 + '"]');
  }

  function scrollTo(y) { body.scrollTop = y; mine = body.scrollTop; }

  function draw() {
    queued = false;
    // A collapsed trail does no work until it opens again.
    if (!host || !current || P.collapsed()) return;
    // A reader who scrolled up since the last draw pauses it, before the
    // scroll event says so.
    if (S.follow && body.scrollTop < mine - 2 && !bottom()) setFollow(false);
    var a = S.follow ? null : anchorOf(), m = build();
    var f = frame(m, a ? a.ep : null);
    model = { roots: roots0(m).filter(function (e) { return f.list.indexOf(e) >= 0; }), list: f.list, byId: m.byId, all: m.all };
    if (S.sel && S.sel.ep) S.sel.ep = m.byId.get(S.sel.ep.id) || S.sel.ep;
    f.open.forEach(need);
    prune(new Set(f.open.map(function (e) { return e.id; })));
    current.draw(host, model, api);
    host.querySelectorAll('.is-sel').forEach(function (el) { el.classList.remove('is-sel'); });
    var sel = S.sel && find(S.sel.id);
    if (sel) sel.classList.add('is-sel');
    // What a jump reached flashes, for as long as FLASH lasts.
    if (S.flash && Date.now() >= S.flash.until) S.flash = null;
    var lit = S.flash && find(S.flash.id);
    host.querySelectorAll('.is-flash').forEach(function (el) { if (el !== lit) el.classList.remove('is-flash'); });
    if (lit) lit.classList.add('is-flash');
    host.querySelectorAll('[data-started]').forEach(function (t) { t.textContent = L.elapsed(t.dataset.started); });
    if (S.follow) scrollTo(body.scrollHeight);
    else if (a) {
      var back = find(a.id);
      if (back) scrollTo(body.scrollTop + back.getBoundingClientRect().top - body.getBoundingClientRect().top - a.off);
    }
    paintHead(m);
    peek(m);
    document.dispatchEvent(new CustomEvent('looprail-trail', { detail: { view: current.name } }));
  }

  function queue() {
    if (queued || !host) return;
    queued = true;
    requestAnimationFrame(draw);
  }

  // ---- what the reader does ----

  function setFollow(on) {
    on = !!on;
    if (on === S.follow) { if (on) queue(); return; }
    S.follow = on;
    if (on) { S.fresh = 0; S.frozen = null; S.focus = null; }
    else {
      S.frozen = new Map();
      model.list.forEach(function (e, i) { S.frozen.set(e.id, i); });
    }
    queue();
  }

  function setScope(k) {
    S.scope = k || '';
    S.focus = null;
    queue();
  }

  // show opens what hides an episode: its scope, the folds of the
  // episodes above it, the quiet fold and the cap of its for_each.
  function show(e) {
    if (S.scope && !model.all.some(function (x) { return x.key === S.scope && inside(e, x.id); })) S.scope = '';
    for (var c = e, x = e.parent; x; c = x, x = x.parent) {
      S.opened.set(x.id, true);
      lay(x);
      if (x.shown.indexOf(c) >= 0) continue;
      if (x.folds.length) S.quiet.add(x.id);
      S.more.add(x.id);
    }
  }

  function selectEp(e) {
    S.sel = { id: e.id, ep: e, header: true };
    S.focus = e.id;
    setFollow(false);
  }

  function into(id) {
    draw();
    var el = find(id);
    if (!el) return false;
    var r = el.getBoundingClientRect(), b = body.getBoundingClientRect();
    scrollTo(body.scrollTop + r.top - b.top - Math.max(0, (b.height - r.height) / 3));
    return true;
  }

  // reveal selects an episode's header, or with back the divider of its
  // send-back, and scrolls to it.
  function reveal(epId, back) {
    var e = model.byId && model.byId.get(epId);
    if (!e) return false;
    show(e);
    S.opened.delete(e.id);
    selectEp(e);
    if (back) S.sel.id = e.id + '~back';
    return into(S.sel.id);
  }

  function heldRow(id) {
    var out = null;
    held.forEach(function (h, run) {
      if (out || !h.ids.has(id)) return;
      var w = rowsOf(run).filter(function (x) { return x.ids.indexOf(id) >= 0; })[0];
      if (w) out = { run: run, row: w };
    });
    return out;
  }

  function selectRow(run, w) {
    var e = model.byId.get(run);
    if (!e) return false;
    show(e);
    S.opened.set(e.id, true);
    var r = rowsOf(run), back = r.length - r.indexOf(w);
    if (back > (S.windows.get(run) || PER)) S.windows.set(run, back + 5);
    S.sel = { id: w.id, ep: e, header: false };
    S.focus = e.id;
    setFollow(false);
    return into(w.id);
  }

  function select(id) {
    var got = heldRow(id);
    if (got && model.byId.get(got.run)) return Promise.resolve(selectRow(got.run, got.row));
    return R.search.page({}, { around: id, limit: 3 }).then(function (p) {
      var rec = p.records.filter(function (r) { return R.id(r) === id; })[0], e = rec && model.byId.get(R.runOf(rec));
      if (!e) return false;
      return fetch(e, { around: id }).then(function () {
        var again = heldRow(id);
        return again ? selectRow(again.run, again.row) : reveal(e.id);
      });
    });
  }

  function what(w) {
    if (!w) return { what: 'detail' };
    if (w.kind === 'output') return { what: 'failure' };
    if (w.kind === 'file') return { what: 'files', file: w.text };
    return { what: 'stream' };
  }

  // openNode shows the node of an episode on the Line; quiet when a click
  // only selected it, so the modal of its details stays shut.
  function openNode(e, w, quiet) {
    var N = window.looprailNodes;
    if (!N || !e) return null;
    var how = w ? what(w) : { what: e.bad ? 'failure' : 'detail' };
    return N.open(e.key, e.loop, how.what, how.file, quiet);
  }

  function rowAt(el) {
    var d = el.dataset, e = model.byId.get(d.ep || idOf(d.key, d.loop));
    if (!e) return null;
    var w = d.ep || d.back ? null : rowsOf(e.id).filter(function (x) { return x.id === el.dataset.id; })[0] || null;
    return { e: e, w: w };
  }

  function more(e, later) {
    var r = rowsOf(e.id), win = S.windows.get(e.id) || PER;
    if (later) { var h = held.get(e.id), last = h && h.recs[h.recs.length - 1]; if (last) fetch(e, { after: R.id(last) }); return; }
    if (r.length > win) { S.windows.set(e.id, win + STEP); queue(); return; }
    var h0 = held.get(e.id), first = h0 && h0.recs[0];
    S.windows.set(e.id, win + STEP);
    fetch(e, first ? { before: R.id(first) } : null);
  }

  function flip(set0, id) { if (set0.has(id)) set0.delete(id); else set0.add(id); }

  function act(b, e) {
    var x = b.closest('[data-key]'), at = x ? rowAt(x) : null, ep = b.dataset.ep && model.byId.get(b.dataset.ep);
    switch (b.dataset.act) {
      case 'fold': if (at) { S.opened.set(at.e.id, !at.e.open); queue(); } break;
      case 'quiet': if (ep) { if (S.quiet.has(ep.id)) S.quiet.delete(ep.id); else S.quiet.add(ep.id); queue(); } break;
      case 'more': if (ep) { S.more.add(ep.id); queue(); } break;
      case 'scope': setScope(b.dataset.scope); break;
      case 'earlier': case 'later': if (ep) more(ep, b.dataset.act === 'later'); break;
      case 'show': if (ep) { S.focus = ep.id; setFollow(false); queue(); } break;
      case 'expand': case 'all':
        var set0 = b.dataset.act === 'all' ? S.all : S.expanded, id = b.dataset.row;
        if (set0.has(id)) set0.delete(id); else set0.add(id);
        queue();
        break;
      case 'jump':
        var to = b.dataset.back || b.dataset.ep;
        // A flash already lit starts again: the reflow ends its animation.
        host.querySelectorAll('.is-flash').forEach(function (el) { el.classList.remove('is-flash'); void (/** @type {HTMLElement} */ (el)).offsetWidth; });
        S.flash = { id: b.dataset.back ? to + '~back' : to, until: Date.now() + FLASH };
        reveal(to, !!b.dataset.back);
        break;
      case 'jindex': S.index = !S.index; queue(); break;
      case 'jgroup': flip(S.shut, b.dataset.group); queue(); break;
      case 'jraw': flip(S.raw, b.dataset.raw); queue(); break;
      case 'view': api.show(b.dataset.view); break;
      case 'follow': setFollow(!S.follow); break;
      case 'pill': api.bottom(); break;
    }
    e.stopPropagation();
  }

  // selOf selects the header, divider or row el, of the episode and row at:
  // a row whose record no episode holds, such as a step record a view
  // draws, by its id.
  function selOf(el, at) {
    var d = el.dataset;
    if (at.w) { S.sel = { id: at.w.id, ep: at.e, header: false }; S.focus = at.e.id; }
    else if (!d.ep && !d.back && d.id) { S.sel = { id: d.id, ep: at.e, header: false }; S.focus = at.e.id; }
    else S.sel = { id: d.back || at.e.id, ep: at.e, header: true };
  }

  function click(e) {
    var b = e.target.closest('[data-act]');
    if (b && (head.contains(b) || body.contains(b))) { act(b, e); return; }
    var x = e.target.closest('[data-key]');
    if (!x || !body.contains(x)) return;
    var at = rowAt(x);
    if (!at) return;
    selOf(x, at);
    setFollow(false);
    draw();
    openNode(at.e, at.w, true);
  }

  // ---- the selection, by what is drawn ----

  // STUCK is the room the stuck headers take at the top of the body.
  var STUCK = 96;

  function marks() { return host ? Array.prototype.slice.call(host.querySelectorAll('[data-key]')) : []; }
  function epOf(el) { return el.dataset.ep || idOf(el.dataset.key, el.dataset.loop); }

  // near scrolls the selection into sight when it is out of it.
  function near() {
    var el = S.sel && find(S.sel.id);
    if (!el) return;
    var r = el.getBoundingClientRect(), b = body.getBoundingClientRect(), stuck = el.dataset.ep ? 0 : Math.min(STUCK, b.height / 3);
    if (r.top < b.top + stuck) scrollTo(body.scrollTop + r.top - b.top - stuck);
    else if (r.bottom > b.bottom) scrollTo(body.scrollTop + Math.min(r.bottom - b.bottom + 8, r.top - b.top - stuck));
  }

  // pick selects a header, divider or row that is drawn.
  function pick(el) {
    var at = el && rowAt(el);
    if (!at) return false;
    selOf(el, at);
    setFollow(false);
    draw();
    near();
    return true;
  }

  // inSight is the index of the first of els below the stuck headers.
  function inSight(els) {
    var top = body.getBoundingClientRect().top + STUCK;
    for (var i = 0; i < els.length; i++) if (els[i].getBoundingClientRect().bottom > top) return i;
    return els.length - 1;
  }

  function step(n) {
    var els = marks();
    if (!els.length) return false;
    var i = els.indexOf(S.sel ? find(S.sel.id) : null), to;
    if (!isFinite(n)) to = n > 0 ? els.length - 1 : 0;
    else if (i < 0) to = inSight(els);
    else to = Math.max(0, Math.min(els.length - 1, i + n));
    return pick(els[to]);
  }

  // move selects the next or previous start of an episode: a header, or
  // in a view with none, a row whose episode is not the one before it.
  function move(dir) {
    var els = marks(), heads = els.some(function (el) { return el.dataset.ep; }), starts = [];
    els.forEach(function (el, j) {
      if (heads ? el.dataset.ep : !el.dataset.back && (!j || epOf(els[j - 1]) !== epOf(el))) starts.push(j);
    });
    if (!starts.length) return false;
    var i = els.indexOf(S.sel ? find(S.sel.id) : null), to;
    if (i < 0) to = dir > 0 ? starts[0] : starts[starts.length - 1];
    else if (dir > 0) to = starts.filter(function (j) { return j > i; })[0];
    else to = starts.filter(function (j) { return j < i; }).pop();
    return to === undefined ? false : pick(els[to]);
  }

  function toggle0() {
    if (!S.sel) return false;
    var e = model.byId.get(S.sel.ep.id) || S.sel.ep;
    S.opened.set(e.id, !e.open);
    S.sel = { id: e.id, ep: e, header: true };
    setFollow(false);
    draw();
    near();
    return true;
  }

  function bottom() { return body.scrollHeight - body.scrollTop - body.clientHeight < 24; }

  function scrolled() {
    if (Math.abs(body.scrollTop - mine) < 2) return;
    var end = bottom();
    if (end && !S.follow) setFollow(true);
    else if (!end && S.follow && body.scrollTop < mine) setFollow(false);
    mine = body.scrollTop;
  }

  // ---- mounting ----

  function mount() {
    if (host || !P || !L.all().length && !L.records().length) return;
    var m = P.mount();
    if (!m) return;
    head = m.head; body = m.body;
    head.innerHTML = '<div class="tr-l1"><span class="tr-title">Trail</span><nav class="tr-scope" aria-label="What the trail shows"></nav>' +
      '<span class="tr-views" role="group" aria-label="Views" hidden></span><button type="button" class="tr-b tr-follow" data-act="follow">following</button></div>' +
      '<div class="tr-slot"></div><div class="tr-jumps"></div>';
    body.innerHTML = '<div class="tr-host"></div><button type="button" class="tr-pill" data-act="pill" hidden></button>';
    scopeBar = head.querySelector('.tr-scope'); jumps = head.querySelector('.tr-jumps'); followBtn = head.querySelector('.tr-follow');
    toggle = head.querySelector('.tr-views'); slotEl = head.querySelector('.tr-slot'); host = body.querySelector('.tr-host'); pill = body.querySelector('.tr-pill');
    head.addEventListener('click', click);
    body.addEventListener('click', click);
    body.addEventListener('scroll', scrolled, { passive: true });
    document.body.classList.add('has-trail');
    queue();
  }

  var api = {
    view: function (name, def) {
      var v = Object.assign({ name: name }, def);
      views = views.filter(function (x) { return x.name !== name; }).concat([v]);
      if (!current || current.name === name) current = v;
      queue();
      return api;
    },
    views: function () { return views.map(function (v) { return v.name; }); },
    show: function (name) {
      var v = views.filter(function (x) { return x.name === name; })[0];
      if (v && v !== current) {
        current = v;
        // Each view draws into a host of its own making.
        if (host) { var fresh = document.createElement('div'); fresh.className = 'tr-host'; host.replaceWith(fresh); host = fresh; }
        queue();
      }
      return !!v;
    },
    current: function () { return current ? current.name : null; },
    model: function () { return model; },
    rows: function () {
      if (!host) return [];
      var by = new Map();
      return Array.prototype.map.call(host.querySelectorAll('[data-key][data-id]:not([data-ep])'), function (el) {
        var run = idOf(el.dataset.key, el.dataset.loop);
        if (!by.has(run)) { var m = new Map(); rowsOf(run).forEach(function (w) { m.set(w.id, w); }); by.set(run, m); }
        var w = by.get(run).get(el.dataset.id);
        return { id: el.dataset.id, ids: w ? w.ids.slice() : [el.dataset.id], key: el.dataset.key, loop: +el.dataset.loop, el: el };
      });
    },
    held: function (id) { return rowsOf(id); },
    selected: function () {
      if (!S.sel) return null;
      return { id: S.sel.id, key: S.sel.ep.key, loop: S.sel.ep.loop, header: S.sel.header, el: find(S.sel.id) };
    },
    select: select,
    step: step,
    unselect: function () { S.sel = null; S.focus = null; queue(); },
    reveal: reveal,
    open: function () {
      if (!S.sel) return null;
      var w = S.sel.header ? null : rowsOf(S.sel.ep.id).filter(function (x) { return x.id === S.sel.id; })[0];
      return openNode(S.sel.ep, w);
    },
    move: move,
    fold: function (key, loop, open) { S.opened.set(idOf(key, loop), !!open); queue(); },
    toggle: toggle0,
    scope: function (k) { if (k !== undefined) setScope(k); return S.scope; },
    follow: function (on) { if (on !== undefined) setFollow(on); return S.follow; },
    top: function () { setFollow(false); draw(); scrollTo(0); },
    bottom: function () { setFollow(true); draw(); },
    slot: function () { return slotEl; },
    steps: function () { return !!(current && current.steps); },
    expanded: function (id) { return S.expanded.has(id); },
    whole: function (id) { return S.all.has(id); },
    lines: LINES,
    text: text, tag: tag, tail: tail, clock: clock, shape: shape, crumbs: crumbs, esc: esc,
    repaint: queue
  };

  if (L && M && R && P && TN) {
    L.onRecord(heard);
    // The rows of a step that moved to an earlier loop are that loop's:
    // its episode under the old name starts again.
    document.addEventListener('looprail-moved', function (/** @type {CustomEvent} */ e) {
      var k = e.detail.from;
      Array.from(held.keys()).forEach(function (id) { if (id.indexOf(k + '~') === 0 || id.indexOf(k + '[') === 0) held.delete(id); });
      queue();
    });
    R.onChange(function () { queue(); });
    L.onPaint(function () { if (!host) mount(); else queue(); });
    document.addEventListener('looprail-panel', function () { if (host) queue(); });
    setInterval(function () { if (host) host.querySelectorAll('[data-started]').forEach(function (t) { t.textContent = L.elapsed(t.dataset.started); }); }, 1000);
  }
  return api;
})();
