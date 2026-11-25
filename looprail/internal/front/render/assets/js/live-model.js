// live-model.js reads, for the rows of the Line view, what the run reports
// of each for_each step's items and of every step's runs: an item's label,
// state, time, last line and outputs; the runs a step kept; how often a
// gate sent its run back; and the loops back inside an item's own run. It
// invents nothing: an item exists once the run reported its step's list,
// and a total is only a total the run produced. It also holds what the
// reader opened, closed, filtered and chose on the rows, as
// window.looprailItems.
//
//   record(v, sel)      The run of step view v shown: the current one, or
//                       the earlier one kept at v.attempts[sel].
//   rounds(v)           The loops of a looprail step v that ran more than
//                       once, oldest first, each { n, status, started,
//                       finished, items, latest }; none for one that ran
//                       once, which shows no loops.
//   round(v, n)         The run of loop n of v, as record gives one.
//   loopName(v, n)      What the page calls loop n of v.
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
//   backs(v, rec)       How often the gate of v sent its run back.
//   loops(prefix, rec)  The gates under prefix that sent their run back.
//   human(name, base)   The steps and items of name below base, in words.
//   label(raw, i)       An item's name from its value as JSON.
//   loop(rec)           The engine's loop of the run rec, as records name
//                       it, or null for a step that never ran.
//   on(key, dflt), flip(key, now), sel, filters   What the reader chose.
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
window.looprailItems = (function () {
  'use strict';
  var L = window.looprailLive;
  var SETTLED = { passed: 1, failed: 1, skipped: 1 };
  // A list longer than FOLD folds what passed or waits, and puts what
  // asks, failed, was stopped or runs FIRST, in that order; a list longer
  // than FILTER has a filter. A looprail step's list folds only what
  // passed.
  var FOLD = 8, FILTER = 12, FIRST = { asking: 0, failed: 1, stopped: 2, running: 3 };
  var GROUPS = [['notrun', 'did not run'], ['pending', 'waiting'], ['passed', 'passed'], ['skipped', 'skipped']];
  var toggles = new Map(), sel = new Map(), filters = new Map();

  function given(x) { return x !== undefined && x !== null; }
  function time(t) { return t ? Date.parse(t) : NaN; }

  function record(v, at) {
    if (!v) return null;
    var a = given(at) && v.attempts && v.attempts[at], src = a || v;
    var r = {
      v: v, cur: !a, sel: a ? at : null, status: src.status, labels: src.labels || null, items: src.items || [], lines: src.lines || {},
      begun: src.begun || {}, recent: src.recent || [], started: src.started, finished: src.finished, outputs: src.outputs,
      error: src.error, output: src.output, outcome: src.outcome, retry: src.retry || 0, feedback: src.feedback, src: src
    };
    var n = a ? a.loop : v.loops;
    if (v.kind === 'looprail' && given(n) && (v.earlier || n !== latest(v))) r.base = base(v, n);
    return r;
  }

  // latest is the loop of the looprail step v its run's latest steps are
  // of, and base the prefix the steps of its loop n are named under once
  // a loop after it ran, its loop path with the loop, as wave@1[0]/w@2.
  function latest(v) { var r = v.rounds || []; return r.length ? Math.max(v.loops || 0, r[r.length - 1].n) : v.loops; }
  function base(v, n) { return (v.loop_path || v.name) + '@' + n; }

  function rounds(v) {
    var r = (v && v.rounds) || [];
    if (r.length < 2) return [];
    var last = latest(v);
    return r.map(function (x) { return { n: x.n, status: x.n === last ? v.status : x.status, started: x.started, finished: x.finished, items: x.items || 0, latest: x.n === last }; });
  }

  // round is the run of loop n of v: the latest try of it v kept, else
  // what its round says, with no items, which its steps then tell.
  function round(v, n) {
    if (n === latest(v)) return record(v, null);
    var a = v.attempts || [];
    for (var i = a.length - 1; i >= 0; i--) if (a[i].loop === n) return record(v, i);
    var x = (v.rounds || []).filter(function (r) { return r.n === n; })[0] || {};
    var src = { loop: n, status: x.status, started: x.started, finished: x.finished };
    return {
      v: v, cur: false, sel: null, status: x.status || 'pending', labels: null, items: [], lines: {}, begun: {}, recent: [],
      started: x.started, finished: x.finished, retry: 0, src: src, base: base(v, n), count: x.items || 0
    };
  }

  function loopName(v, n) { return 'loop ' + n; }

  function kid(rec, i) { var b = rec.base || rec.v.name; return given(i) ? b + '[' + i + ']/' : b + '/'; }

  // runs lists { sel, n, retry, status } for each run of v kept, and the
  // current one last. n is the engine's run of the step, which the server
  // gives each kept run, and retry the person's retry within it. A step
  // sent back and not yet started again waits for its next run, which the
  // engine counts on when it starts it; a person's retry stays in its run.
  function runs(v) {
    var a = (v && v.attempts) || [];
    if (!a.length) return [];
    var last = a[a.length - 1], next = v.status === 'pending' && !v.started && !((v.retry || 0) > (last.retry || 0));
    return a.map(function (x, i) { return { sel: i, n: x.loop, retry: x.retry || 0, status: x.status }; })
      .concat([{ sel: null, n: next ? v.loops + 1 : v.loops, retry: next ? 0 : v.retry || 0, status: v.status }]);
  }

  function said(r) { return 'run ' + r.n + (r.retry ? ', retry ' + r.retry : ''); }

  // pick is the current run of a child's view for the current run of its
  // parent, else the latest kept run that started within the parent's.
  function pick(cv, rec) {
    if (!cv) return null;
    if (!rec || rec.cur || rec.base || cv.earlier) return record(cv, null);
    var from = time(rec.started), to = time(rec.finished), all = (cv.attempts || []).concat([cv]);
    if (isNaN(from)) return null;
    for (var i = all.length - 1; i >= 0; i--) {
      var s = time(all[i].started);
      if (s >= from - 1000 && (isNaN(to) || s <= to + 1000)) return record(cv, i < all.length - 1 ? i : null);
    }
    return null;
  }

  function label(raw, i) {
    if (!given(raw)) return 'item ' + i;
    var v;
    try { v = JSON.parse(raw); } catch (e) { return raw; }
    // An object is named by its short words, as eu-west/b for a region
    // and a zone, leaving out a long one such as an image's name.
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      var words = Object.keys(v).map(function (k) { return v[k]; }).filter(function (x) { return typeof x === 'string' || typeof x === 'number'; }).map(String);
      var short = words.filter(function (x) { return x.length <= 20; });
      return short.length ? short.slice(0, 3).join('/') : words.length ? words[0] : raw;
    }
    return typeof v === 'string' ? v : raw;
  }

  function under(prefix) { return L.all().filter(function (v) { return v.name.indexOf(prefix) === 0; }); }

  // asks is whether an open request names the step name, an item i of it,
  // or a step of that item's run.
  function asks(name, i) {
    return L.requests().some(function (r) {
      if (!r.step) return false;
      if (!given(i)) return r.step === name || r.step.indexOf(name + '[') === 0 || r.step.indexOf(name + '/') === 0;
      return r.step === name && r.item === i || r.step.indexOf(name + '[' + i + ']/') === 0;
    });
  }

  function indices(rec, rail) {
    if (rec.labels) return rec.labels.map(function (x, i) { return i; });
    var seen = {};
    rec.items.forEach(function (it) { seen[it.index] = 1; });
    Object.keys(rec.lines).forEach(function (k) { seen[k] = 1; });
    for (var c = 0; c < (rec.count || 0); c++) seen[c] = 1;
    if (rail && (rec.cur || rec.base)) {
      var at = (rec.base || rec.v.name) + '[';
      under(at).forEach(function (v) { var m = /^(\d+)\]\//.exec(v.name.slice(at.length)); if (m) seen[m[1]] = 1; });
    }
    return Object.keys(seen).map(Number).sort(function (a, b) { return a - b; });
  }

  function firstLine(t) { return String(t || '').split('\n')[0]; }

  function item(rec, i, rail) {
    var it = rec.items.filter(function (x) { return x.index === i; })[0] || null, name = rec.v.name;
    var kids = rail ? under(kid(rec, i)).map(function (cv) { return pick(cv, rec); }).filter(Boolean) : [];
    var st = it ? it.status : rec.base && kids.length ? told(kids) : 'pending', from = rec.begun[i] || null, to = it && it.ended || null, lines = rec.lines[i] || [];
    kids.forEach(function (k) { if (k.started && (!from || time(k.started) < time(from))) from = k.started; });
    var ran = rail ? kids.some(function (k) { return k.started; }) : lines.length > 0;
    if (!SETTLED[st]) st = ran && rec.cur && rec.status === 'running' ? 'running' : 'pending';
    if (SETTLED[st] && !to) kids.forEach(function (k) { if (k.finished && (!to || time(k.finished) > time(to))) to = k.finished; });
    if (rec.cur && asks(name, i)) st = 'asking';
    var said = lines.filter(function (l) { return l.kind !== 'decision'; }).pop();
    // An item the engine cancelled when another failed fails with the
    // context's error: it was stopped, not wrong.
    var stopped = st === 'failed' && /context canceled/.test(it && it.error || '');
    return {
      index: i, raw: rec.labels ? rec.labels[i] : it && it.label, label: label(rec.labels ? rec.labels[i] : it && it.label, i), status: st,
      notRun: st === 'pending' && !!SETTLED[rec.status], from: from, to: SETTLED[st] ? to : null,
      stopped: stopped, last: stopped ? 'stopped when another item failed' : it && it.error ? firstLine(it.error).replace(/^run\[\d+\] \(.*?\):? /, '') : said ? firstLine(said.text) : '', error: it && it.error, outcome: it && it.outcome,
      outputs: it && it.outputs, lines: lines, retries: it && it.attempts ? it.attempts.length + (it.dropped || 0) : 0
    };
  }

  // told is how the run of an item of a loop before ended, as its steps
  // tell it when the run kept no try of the loop.
  function told(kids) {
    if (kids.some(function (k) { return k.status === 'failed'; })) return 'failed';
    if (kids.some(function (k) { return k.status === 'running'; })) return 'running';
    return kids.some(function (k) { return k.status === 'passed'; }) ? 'passed' : 'pending';
  }

  function state(rec, name) {
    if (!rec) return 'pending';
    if (rec.cur && asks(name)) return 'asking';
    return rec.status || 'pending';
  }

  // backs counts the runs of the gate of v that sent its run back: each
  // kept run that failed, or was rejected by a gate whose on_fail goes
  // ahead, and was not followed by a person's retry; within the run rec of
  // a parent, when rec is an earlier one. more is set when runs are no
  // longer kept, so the count is at least n.
  function backs(v, rec) {
    var a = (v && v.attempts) || [], n = 0, last = null, from = rec && !rec.cur ? time(rec.started) : NaN, to = rec && !rec.cur ? time(rec.finished) : NaN;
    a.forEach(function (x, i) {
      var next = a[i + 1] || v, s = time(x.started);
      if (!isNaN(from) && !(s >= from - 1000 && (isNaN(to) || s <= to + 1000))) return;
      if ((x.status === 'failed' || x.outcome === 'rejected') && !((next.retry || 0) > (x.retry || 0))) { n++; last = { sel: i, run: x }; }
    });
    return { n: n, more: !!(v && v.dropped), last: last };
  }

  function loops(prefix, rec) {
    var line = window.looprailLine, out = [];
    under(prefix).forEach(function (v) {
      var s = line.stepAt(v.path);
      if (!s || !s.onFail) return;
      var b = backs(v, rec);
      if (b.n) out.push({ v: v, step: s, to: line.step(s.onFail.to), n: b.n, more: b.more, max: s.onFail.loops });
    });
    return out;
  }

  function human(name, base) {
    var parts = name.slice(base.length).split('/'), at = base, out = [];
    parts.forEach(function (p) {
      var m = /^(.*)\[(\d+)\]$/.exec(p);
      if (!m) { out.push(p); at += p + '/'; return; }
      var v = L.step(at + m[1]), i = +m[2];
      out.push(m[1] + ' ' + label(v && v.labels ? v.labels[i] : null, i));
      at += p + '/';
    });
    return out.join(' › ');
  }

  // loop is the run of runs(v) that rec is, by the engine's number for it.
  function loop(rec) {
    if (!rec) return null;
    if (!rec.cur) return given(rec.src.loop) ? rec.src.loop : null;
    var r = runs(rec.v);
    return r.length ? r[r.length - 1].n : rec.v.loops || null;
  }

  function group(it) { return it.notRun ? 'notrun' : it.stopped ? 'stopped' : it.status; }
  function tally(items) { var n = {}; items.forEach(function (it) { n[group(it)] = (n[group(it)] || 0) + 1; }); return n; }
  function filtered(items) { return items.length > FILTER; }
  function matches(it, typed) { return it.label.toLowerCase().indexOf(String(typed).toLowerCase()) >= 0; }

  function layout(items, rail) {
    if (items.length <= FOLD) return { first: items, folds: [] };
    var folds = (rail ? [['passed', 'passed']] : GROUPS).map(function (g) {
      return { group: g[0], words: g[1], items: items.filter(function (it) { return group(it) === g[0]; }) };
    }).filter(function (g) { return g.items.length; });
    var first = rail ? items.filter(function (it) { return group(it) !== 'passed'; })
      : items.filter(function (it) { return group(it) in FIRST; }).sort(function (a, b) { return FIRST[group(a)] - FIRST[group(b)] || a.index - b.index; });
    return { first: first, folds: folds };
  }

  function quiet(rec, items, loops) {
    var n = tally(items);
    return !!SETTLED[rec.status] && !(n.failed || n.asking || loops && loops.length);
  }

  function on(key, dflt) { return toggles.has(key) ? toggles.get(key) : !!dflt; }
  function flip(key, now) { toggles.set(key, !now); }

  return {
    record: record, rounds: rounds, round: round, loopName: loopName, kid: kid, runs: runs, said: said, pick: pick, indices: indices, item: item, state: state, backs: backs, loops: loops,
    human: human, label: label, loop: loop, settled: function (st) { return !!SETTLED[st]; }, on: on, flip: flip, sel: sel, filters: filters,
    group: group, tally: tally, layout: layout, filtered: filtered, matches: matches, quiet: quiet
  };
})();
