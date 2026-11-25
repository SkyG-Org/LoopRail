// live-records.js turns the run's log records, which live.js hands on, into
// what the live trail draws: rows, each node's newest rows, the joins a
// record lacks, a node's summary and a client for search. It draws nothing,
// and holds only what is bounded by the nodes of the run, never the run.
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
window.looprailRecords = (function () {
  'use strict';
  var L = window.looprailLive, M = window.looprailItems;
  // NEWEST is the rows kept per node, OPEN the calls and blocks a record may
  // still join, TEXT the characters of a row's text, IDS the ids of a row.
  var NEWEST = 3, OPEN = 200, TEXT = 16000, IDS = 64;
  var newest = new Map(), up = new Map(), steps = new Map(), calls = new Map(), counts = new Map(), asked = new Set();
  var changed = new Set(), hearers = [], queued = false, live = folder();

  function given(x) { return x !== undefined && x !== null; }
  function time(t) { return t ? Date.parse(t) : NaN; }
  function idOf(r) { return r.id ? String(r.id) : r.step + '#' + r.seq; }
  function key(r) { return (r.step || '') + (given(r.item) ? '[' + r.item + ']' : ''); }
  function runOf(r) { return key(r) + '~' + (r.loop || 0); }

  function parent(k) {
    if (!k) return null;
    if (/\]$/.test(k)) return k.replace(/\[\d+\]$/, '');
    var i = k.lastIndexOf('/');
    return i < 0 ? '' : k.slice(0, i);
  }

  function inside(k, base) {
    if (base === '') return k !== '';
    return k.length > base.length && k.indexOf(base) === 0 && (k.charAt(base.length) === '/' || k.charAt(base.length) === '[');
  }

  // parse is the step view a key names and its item: rollout and 0 for
  // rollout[0], the key itself for a step.
  function parse(k) {
    var m = /^(.*)\[(\d+)\]$/.exec(k);
    return m ? { name: m[1], item: +m[2] } : { name: k, item: null };
  }

  // ---- rows ----

  function ending(r) {
    var d = r.data || {}, text = r.text || '', bad;
    if (r.source === 'shell') bad = given(d.exit) ? d.exit !== 0 : !/^exit 0$/.test(text);
    else if (r.source === 'api') bad = !d.status || d.status >= 400;
    else if (r.source === 'mcp') bad = !!d.is_error;
    else bad = /^failed\b/.test(text);
    return { text: text, failed: bad };
  }

  function lines(t) { return t.replace(/\n$/, '').split('\n'); }

  function make(r) {
    var w = {
      id: idOf(r), ids: [idOf(r)], key: key(r), step: r.step || '', item: given(r.item) ? r.item : null, loop: r.loop || 0,
      source: r.source, kind: r.kind, type: r.source + ' ' + r.kind, began: r.at, ended: r.at, text: r.text || '',
      end: null, failed: false, open: r.kind === 'call', lines: null
    };
    if (r.kind === 'result') { w.end = ending(r); w.failed = w.end.failed; }
    if (r.kind === 'output') { w.failed = true; w.lines = lines(w.text); }
    return w;
  }

  function also(w, r) {
    w.ids.push(idOf(r));
    if (w.ids.length > IDS) w.ids.splice(1, 1);
    w.ended = r.at;
  }

  function grow(w, r) {
    also(w, r);
    w.text += r.text || '';
    if (w.text.length > TEXT) { w.text = w.text.slice(-TEXT); w.cut = true; }
    if (w.lines) w.lines = lines(w.text);
  }

  function close(w, r) {
    also(w, r);
    w.end = ending(r);
    w.failed = w.end.failed;
    w.open = false;
  }

  // folder folds records, in the order written, into rows. add answers
  // { row, fresh } for a row made or grown, fresh when it is new, or null
  // for a step record. It keeps at most OPEN calls and blocks open.
  function folder() {
    var open = new Map();
    function hold(k, w) { open.delete(k); open.set(k, w); if (open.size > OPEN) open.delete(open.keys().next().value); }
    function pairOf(r, run) {
      var d = r.data || {};
      if (r.source === 'shell' && given(d.index)) return run + '|shell|' + d.index;
      if (r.source === 'agent' && d.id) return run + '|agent|' + d.id;
      return null;
    }
    function add(r) {
      if (r.source === 'looprail' && r.kind === 'step') return null;
      var run = runOf(r), last = open.get(run + '|last'), w = null, pk;
      if (r.kind === 'result') {
        pk = pairOf(r, run);
        // An API or MCP call pairs with the result that comes next in its
        // step run.
        var mate = pk ? open.get(pk) : last && last.kind === 'call' && last.source === r.source && (r.source === 'api' || r.source === 'mcp') ? last : null;
        if (mate && mate.open) { close(mate, r); if (pk) open.delete(pk); hold(run + '|last', mate); return { row: mate, fresh: false }; }
      } else if ((r.kind === 'thought' || r.kind === 'message' || r.kind === 'output') && r.block) {
        pk = run + '|block|' + r.block;
        w = open.get(pk);
        if (w && w.kind === r.kind) { grow(w, r); hold(run + '|last', w); return { row: w, fresh: false }; }
      } else if (r.kind === 'call') pk = pairOf(r, run);
      w = make(r);
      if (pk && r.kind !== 'result') hold(pk, w);
      hold(run + '|last', w);
      return { row: w, fresh: true };
    }
    return { add: add, size: function () { return open.size; } };
  }

  function fold(records) {
    var f = folder(), out = [];
    (records || []).forEach(function (r) { var got = f.add(r); if (got && got.fresh) out.push(got.row); });
    return out;
  }

  // ---- each node's newest ----

  function mark(k) {
    changed.add(k);
    if (queued) return;
    queued = true;
    requestAnimationFrame(function () {
      queued = false;
      var keys = new Set(changed);
      changed.clear();
      hearers.forEach(function (fn) {
        try { fn(keys); } catch (e) { setTimeout(function () { throw e; }); }
      });
    });
  }

  function same(a, b) { return a.id === b.id || a.ids.indexOf(b.id) >= 0 || b.ids.indexOf(a.id) >= 0; }

  // place puts a row among its node's newest and rolls it up to each
  // parent: a live row as the newest, a fetched one where its time puts it.
  function place(w, isLive) {
    var list = newest.get(w.key) || [];
    if (list.some(function (x) { return same(x, w); })) return;
    if (isLive) list.push(w);
    else {
      var i = list.length;
      while (i > 0 && time(list[i - 1].began) > time(w.began)) i--;
      list.splice(i, 0, w);
    }
    if (list.length > NEWEST) list.splice(0, list.length - NEWEST);
    newest.set(w.key, list);
    mark(w.key);
    for (var a = parent(w.key); a !== null; a = parent(a)) {
      var was = up.get(a);
      if (isLive || !was || !(time(was.began) > time(w.began))) { up.set(a, w); mark(a); }
    }
  }

  function touched(w) {
    mark(w.key);
    for (var a = parent(w.key); a !== null; a = parent(a)) if (up.get(a) === w) mark(a);
  }

  function take(r) {
    if (r.source === 'looprail' && r.kind === 'step') {
      var d = r.data || {};
      steps.set(runOf(r), { status: d.status, input: d.input || '', error: d.error || '', outcome: d.outcome || '', at: r.at, id: idOf(r) });
      mark(key(r));
      return;
    }
    var got = live.add(r);
    if (!got) return;
    if (r.kind === 'call') {
      var k = key(r), by = calls.get(k) || new Map();
      by.set(r.loop || 0, (by.get(r.loop || 0) || 0) + 1);
      calls.set(k, by);
    }
    if (got.fresh) place(got.row, true);
    else touched(got.row);
  }

  function rows(k) { return (newest.get(k) || []).slice(); }

  function latest(k) {
    var w = up.get(k);
    return w ? { row: w, path: short(crumbs(w.key, k)) } : null;
  }

  // ask fetches the newest rows of a node the page has none of, once.
  function ask(k) {
    if (rows(k).length || asked.has(k)) return Promise.resolve(rows(k));
    asked.add(k);
    return page(Object.assign(filter(k, null), { kind: '!step' }), { limit: 12 }).then(function (p) {
      if (p.error) asked.delete(k);
      p.rows.forEach(function (w) { place(w, false); });
      return rows(k);
    });
  }

  // ---- joins ----

  function lineApi() { return window.looprailLine && window.looprailLine.stepAt ? window.looprailLine : null; }

  function design(name) {
    var v = L.step(name), line = lineApi();
    return line ? line.stepAt(v ? v.path : name.replace(/\[\d+\]/g, '')) : null;
  }

  function kindOf(name) {
    var s = design(name), v = L.step(name);
    return s ? s.kind : v ? v.kind : null;
  }

  // raw is the value of item i of the step view name, as JSON: in the run
  // loop of the step when it keeps it, else in its current run.
  function raw(name, i, loop) {
    var v = L.step(name), r = given(loop) ? M.runs(v).filter(function (x) { return x.n === loop; })[0] : null, src = r ? M.record(v, r.sel) : v;
    if (!src) return null;
    if (src.labels && given(src.labels[i])) return src.labels[i];
    var it = (src.items || []).filter(function (x) { return x.index === i; })[0];
    return it && given(it.label) ? it.label : null;
  }

  function crumbs(k, base) {
    var at = base || '', rest = k.slice(at.length), parts = [], re = /(?:^|\/)([^/[]+)|\[(\d+)\]/g, m, mine = false;
    while ((m = re.exec(rest))) {
      if (m[1] !== undefined) { at = at ? at + '/' + m[1] : m[1]; parts.push(m[1]); mine = true; continue; }
      var label = M.label(raw(at, +m[2]), +m[2]);
      if (mine) parts[parts.length - 1] += ' ' + label;
      else parts.push(label);
      at += '[' + m[2] + ']';
    }
    return parts;
  }

  function short(parts) { return parts.length > 2 ? '…/' + parts.slice(-2).join('/') : parts.join('/'); }

  function prefixOf(name) { var i = name.lastIndexOf('/'); return i < 0 ? '' : name.slice(0, i + 1); }

  function oneLine(obj) {
    return Object.keys(obj).sort().map(function (k) {
      var v = JSON.stringify(obj[k]);
      return k + '=' + (v && v.length > 40 ? v.slice(0, 39) + '…' : v);
    }).join(', ');
  }

  function join(k, loop) {
    var p = parse(k), v = L.step(p.name), s = design(p.name), kind = kindOf(p.name), all = L.run().inputs || {}, inputs = {};
    if (given(p.item) && kind === 'looprail') inputs = Object.assign({}, all[k + '/'] || {});
    else {
      var run = all[prefixOf(p.name)] || {};
      // A step whose reads the design does not say shows its run's inputs.
      if (!s || !s.reads) inputs = Object.assign({}, run);
      else (s.reads || []).forEach(function (r) {
        var m = /^inputs\.([\w-]+)/.exec(r);
        if (m && Object.prototype.hasOwnProperty.call(run, m[1])) inputs[m[1]] = run[m[1]];
      });
    }
    var each = given(p.item) ? raw(p.name, p.item, loop) : null;
    if (given(each)) { try { inputs.each = JSON.parse(each); } catch (e) { inputs.each = each; } }
    var st = steps.get(k + '~' + loop), parts = crumbs(k, '');
    return {
      key: k, loop: loop, name: p.name, item: p.item, kind: kind, title: s ? s.name : p.name.slice(p.name.lastIndexOf('/') + 1),
      step: s, view: v, label: given(p.item) ? M.label(each, p.item) : null, inputs: inputs,
      input: st && st.input ? st.input : oneLine(inputs), crumbs: short(parts), path: parts.join('/')
    };
  }

  // ---- the summary ----

  // tries is how each run of the node up to loop went: its state, how many
  // failed in it, and when it began and ended.
  function tries(p, v, loop, rail) {
    var rs = M.runs(v);
    if (!rs.length) rs = [{ sel: null, n: v.loops, status: v.status }];
    return rs.filter(function (r) { return r.n <= loop; }).map(function (r) {
      var rec = M.record(v, r.sel);
      if (given(p.item)) {
        var it = M.item(rec, p.item, rail);
        return it.status === 'pending' && !it.from ? null : { st: it.status, bad: 1, from: it.from, to: it.to, rec: rec };
      }
      var bad = rec.items.filter(function (x) { return x.status === 'failed'; }).length;
      return { st: rec.status, bad: bad || 1, from: rec.started, to: rec.finished, rec: rec };
    }).filter(Boolean);
  }

  function said(ts) {
    var fails = [], last = ts[ts.length - 1];
    ts.forEach(function (t, i) { if (t.st === 'failed') fails.push('✗' + t.bad + (ts.length > 1 ? ' on try ' + (i + 1) : '')); });
    if (last.st === 'failed') return fails.join(', ');
    var end = last.st === 'passed' ? '✓' : L.says(last.st);
    if (fails.length) return fails.join(', ') + ', then ' + end;
    return ts.length > 1 ? ts.length + ' runs, ' + end : end;
  }

  // seen counts the calls of node k up to loop from the records the page
  // saw: the node's own records by their loop, those of a nested run all.
  function seen(k, name, loop) {
    var n = 0;
    calls.forEach(function (by, at) {
      if (at !== k && !inside(at, k)) return;
      var level = parse(at).name === name;
      by.forEach(function (c, l) { if (!level || l <= loop) n += c; });
    });
    return n;
  }

  // counted counts the calls of node k up to loop through search, once, and
  // tells the listeners when the count arrives: null until then.
  function counted(k, loop, latestLoop, rail) {
    var ck = k + '|' + loop, c = counts.get(ck);
    if (c) return c.n === undefined ? null : c;
    counts.set(ck, {});
    var f = Object.assign(filter(k, null), { kind: 'call' }), loops = [];
    if (rail || loop >= latestLoop) loops.push(null);
    else for (var l = 1; l <= loop; l++) loops.push(l);
    Promise.all(loops.map(function (l) { return count(given(l) ? Object.assign({}, f, { loop: l }) : f); })).then(function (all) {
      if (all.some(function (a) { return a.error; })) { counts.delete(ck); return; }
      counts.set(ck, { n: all.reduce(function (s, a) { return s + a.count; }, 0), capped: all.some(function (a) { return a.capped; }) });
      mark(k);
    });
    return null;
  }

  function summary(k, loop) {
    var p = parse(k), v = L.step(p.name);
    if (!v) return '';
    var rail = kindOf(p.name) === 'looprail', ts = tries(p, v, loop, rail), out = [];
    if (!ts.length) return '';
    var lastRec = ts[ts.length - 1].rec, s = design(p.name);
    if (!given(p.item) && (s && s.forEach || lastRec.labels || lastRec.items.length)) {
      var n = lastRec.labels ? lastRec.labels.length : M.indices(lastRec, rail).length;
      out.push(n + (n === 1 ? ' item' : ' items'));
    }
    var from = ts[0].from, since = L.since(), c;
    if (!since || from && time(from) >= since) c = { n: seen(k, p.name, loop), capped: false };
    else c = counted(k, loop, v.loops, rail);
    if (c) out.push(c.n + (c.capped ? '+' : '') + (c.n === 1 && !c.capped ? ' call' : ' calls'));
    out.push(said(ts));
    if (from) out.push(L.elapsed(from, ts[ts.length - 1].to));
    return out.join(' · ');
  }

  // ---- search ----

  // filter is what search asks for the records of node k in a loop: a
  // plain item by its step and item, a step or a looprail item's own run by
  // its step, and the loop only where the records carry the node's own.
  function filter(k, loop) {
    var p = parse(k), rail = kindOf(p.name) === 'looprail', f = {};
    if (given(p.item) && !rail) { f.step = p.name; f.item = p.item; }
    else if (k) f.step = k;
    if (given(loop) && !rail) f.loop = loop;
    return f;
  }

  var PARAMS = ['q', 'step', 'item', 'loop', 'source', 'kind', 'limit', 'before', 'after', 'around', 'count'];

  function query(f, extra) {
    var q = new URLSearchParams({ of: 'search' }), all = Object.assign({}, f, extra || {});
    PARAMS.forEach(function (k) {
      var v = all[k];
      if (given(v) && v !== '') q.set(k, Array.isArray(v) ? v.join(',') : String(v));
    });
    return Promise.resolve()
      .then(function () { return fetch('content?' + q.toString()); })
      .then(function (res) {
        return res.json().then(function (j) { return res.ok ? j : { error: j.error || 'status ' + res.status }; }, function () { return { error: 'status ' + res.status }; });
      })
      .catch(function (e) { return { error: 'Could not search: ' + e }; });
  }

  // page asks for a page of the records f matches, newest first: the newest,
  // or with at { before | after | around: id, limit }, and with count: 1
  // how many match in the whole run. It answers the records, the before
  // and after cursors, the rows, oldest first, and count and capped when
  // asked. Who asks owns the page.
  function page(f, at) {
    return query(f, at).then(function (j) {
      if (j.error) return { error: j.error, records: [], rows: [], before: '', after: '', count: 0, capped: false };
      var recs = j.records || [], p = { records: recs, rows: fold(recs.slice().reverse()), before: j.before || '', after: j.after || '' };
      if (given(j.count)) { p.count = j.count; p.capped = !!j.capped; }
      return p;
    });
  }

  function count(f) {
    return query(f, { count: 1, limit: 1 }).then(function (j) {
      return j.error ? { error: j.error, count: 0, capped: false } : { count: j.count || 0, capped: !!j.capped };
    });
  }

  function held() {
    var n = 0;
    newest.forEach(function (l) { n += l.length; });
    return { records: L.records().length, nodes: newest.size, rows: n, latest: up.size, open: live.size(), steps: steps.size, calls: calls.size, counts: counts.size };
  }

  L.onRecord(take);
  // A step that moved to an earlier loop of its looprail step starts again
  // under its old name: what was held of it is that loop's.
  document.addEventListener('looprail-moved', function (/** @type {CustomEvent} */ e) {
    var k = e.detail.from;
    function mine(x) { return x === k || x.indexOf(k + '~') === 0 || x.indexOf(k + '[') === 0; }
    [newest, up, steps, calls, counts].forEach(function (m) { Array.from(m.keys()).forEach(function (x) { if (mine(x)) m.delete(x); }); });
    Array.from(asked).forEach(function (x) { if (mine(x)) asked.delete(x); });
    mark(k);
  });

  return {
    id: idOf, key: key, runOf: runOf, parent: parent, inside: inside, fold: fold,
    rows: rows, latest: latest, status: function (k, loop) { return steps.get(k + '~' + loop) || null; }, ask: ask,
    onChange: function (fn) { hearers.push(fn); },
    join: join, crumbs: crumbs, summary: summary,
    search: { filter: filter, page: page, count: count }, held: held
  };
})();
