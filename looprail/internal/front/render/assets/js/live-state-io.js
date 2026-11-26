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
// It hangs on live-io.js's window.looprailIO as state: stop(s, path),
// step(s, name, rec) and item(s, rec, it, rail), the same views live-io.js
// makes, each answering null for no part, or { sig, make }: make gives the
// part again when sig changed. What a run saw and the records of its
// changes are read once and kept, the changes again when the run's state
// view changed. It reads window.looprailState only when it draws, as
// live-state.js comes after it.
(function () {
  'use strict';
  var IO = window.looprailIO;
  if (!IO) return;

  // seen keeps what each start_state held, read once, and told the
  // history of each entry of a run, by key and entry, with the number of
  // changes of the run it was read at.
  var seen = new Map(), told = new Map();

  function St() { var S = window.looprailState; return S && S.any() ? S : null; }
  function given(x) { return x !== undefined && x !== null; }
  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (given(words)) e.textContent = words;
    return e;
  }
  function code(words) { return el('code', '', words); }
  function noLoops(name) { return String(name || '').replace(/@\d+/g, ''); }
  function pathOf(name) { return noLoops(name).replace(/\[\d+\]/g, '').replace(/\/$/, ''); }
  function parentPath(path) { var i = path.lastIndexOf('/'); return i < 0 ? '' : path.slice(0, i); }
  function local(name) { var p = pathOf(name); return p.slice(p.lastIndexOf('/') + 1); }
  function time(t) { return t ? new Date(t).getTime() : NaN; }
  function file(path) { return String(path || '').split('/').pop(); }

  // one is an item of a list in a few words: an object by its values.
  function one(v) {
    if (v && typeof v === 'object' && !Array.isArray(v)) return Object.keys(v).map(function (k) { return typeof v[k] === 'string' ? v[k] : JSON.stringify(v[k]); }).join(' · ');
    return typeof v === 'string' ? v : JSON.stringify(v);
  }

  // value draws a value by its type, and a list's items under it.
  function value(S, v, decl) {
    var dd = el('dd');
    dd.append(S.value(v, decl));
    if (Array.isArray(v) && v.length) {
      var ul = el('ul', 'lio-st-items');
      v.forEach(function (x) { ul.append(el('li', '', one(x))); });
      dd.append(ul);
    }
    return dd;
  }

  // values lists entries of the run of a key, prefix or page path, in file
  // order, with their values in vals.
  function values(S, run, names, vals) {
    var dl = el('dl', 'lv-vals lio-st-vals');
    names.forEach(function (n) {
      var dt = el('dt', '', n), dd = value(S, vals[n], S.entry(run, n));
      dt.dataset.entry = n;
      dd.dataset.entry = n;
      dl.append(dt, dd);
    });
    return dl;
  }

  function order(S, run, names) {
    var dc = S.declared(run), all = dc ? dc.state.map(function (e) { return e.name; }) : [];
    return all.filter(function (n) { return names.indexOf(n) >= 0; });
  }

  // ---- what a run of a step saw and changed

  function sawOf(S, src) {
    var at = src && src.start_state;
    if (!at) return S.saw(src);
    var p = seen.get(at);
    if (!p) {
      p = S.saw(src).then(function (r) { if (r.status !== 200) seen.delete(at); return r; });
      seen.set(at, p);
    }
    return p;
  }

  function historyOf(S, key, entry) {
    var v = S.view(key), n = v ? v.changes : 0, k = key + '|' + entry, h = told.get(k);
    if (!h || h.n !== n) {
      h = { n: n, p: S.history(key, entry).then(function (r) { if (r.status !== 200) told.delete(k); return r; }) };
      told.set(k, h);
    }
    return h.p;
  }

  // runsOf are the runs of the step view v the page keeps, oldest first:
  // { src, loop, item, retry, label, from, to }; one per item for the
  // for_each step each, or only item only; only the run rec names when it
  // is an earlier run of its parent.
  function runsOf(v, rec, each, only) {
    var all = (v.attempts || []).slice(), out = [];
    if (v.started || v.status !== 'pending') all.push(v);
    if (rec && !rec.cur && rec.src) all = all.filter(function (a) { return a === rec.src; });
    // An item's row is of one run of its step.
    else if (given(only) && rec) all = all.filter(function (a) { return a === v; });
    all.forEach(function (a) {
      var loop = a === v ? v.loops : a.loop, retry = a.retry || 0;
      if (!each) { out.push({ src: a, loop: loop, item: null, retry: retry, from: a.started, to: a.finished, label: '' }); return; }
      (a.items || []).forEach(function (it) {
        if (given(only) && it.index !== only) return;
        out.push({ src: it, loop: loop, item: it.index, retry: retry, from: it.started || (a.begun || {})[it.index] || a.started, to: it.ended || null, label: labelOf(a, it) });
      });
    });
    return out;
  }

  function labelOf(a, it) {
    var M = window.looprailItems, raw = a.labels && given(a.labels[it.index]) ? a.labels[it.index] : it.label;
    return M && M.label ? M.label(raw, it.index) : 'item ' + it.index;
  }

  function runName(r) {
    return 'Run ' + (r.loop || 1) + (r.retry ? ', retry ' + r.retry : '') + (r.label ? ' · ' + r.label : '');
  }

  // mine are the changes of the run r of the step name, each { entry, c },
  // from the histories of its entries; by its time too when another run
  // shares its loop.
  function mine(hs, name, r, shared) {
    var me = local(name), from = time(r.from) - 1000, to = r.to ? time(r.to) + 1000 : Infinity, out = [];
    hs.forEach(function (h) {
      (h.changes || []).forEach(function (c) {
        if (local(c.step) !== me || (c.loop || 0) !== (r.loop || 0) || (given(c.item) ? c.item : null) !== r.item) return;
        if (shared && !(time(c.at) >= from && time(c.at) <= to)) return;
        out.push({ entry: h.entry, c: c });
      });
    });
    return out.sort(function (a, b) { return time(a.c.at) - time(b.c.at); });
  }

  function diff(S, c, before, decl) {
    var d = el('span', 'lio-st-diff'), arrow = el('span', 'lio-st-arrow');
    arrow.append(el('span', 'lio-st-was', S.words(before, decl)), ' → ', el('span', 'lio-st-now', S.words(c.after, decl)));
    d.append(arrow);
    if (Array.isArray(c.after)) {
      var was = Array.isArray(before) ? before : [], key = function (x) { return JSON.stringify(x); };
      var now = c.after.map(key), then = was.map(key);
      was.forEach(function (x) { if (now.indexOf(key(x)) < 0) d.append(el('span', 'lio-st-del', '− ' + one(x))); });
      c.after.forEach(function (x) { if (then.indexOf(key(x)) < 0) d.append(el('span', 'lio-st-add', '+ ' + one(x))); });
    }
    return d;
  }

  // histories read the history of each of entries of the run key, each
  // with its entry.
  function histories(S, key, entries) {
    return Promise.all(entries.map(function (e) { return historyOf(S, key, e).then(function (h) { return Object.assign({ entry: e }, h); }); }));
  }

  // run fills box with what the run r of the step view v, in the run key,
  // saw at its start and changed; info is what the step does with state.
  function run(S, box, v, key, r, info, shared) {
    var at = pathOf(key), made = S.made(v.name, r.loop, r.item, key) || {}, entries = order(S, at, Object.keys(made));
    var sawBox = el('div', 'lio-st-saw'), chgBox = el('div', 'lio-st-did'), head = el('p', 'lio-st-h', 'Saw at its start');
    if (info.file) head.append(' (the whole state, through ', code('$LOOPRAIL_STATE'), ')');
    sawBox.append(el('p', 'lv-more', 'Reading what it saw…'));
    chgBox.append(el('p', 'lv-more', entries.length ? 'Reading its changes…' : 'Nothing.'));
    box.append(head, sawBox, el('p', 'lio-st-h', 'Changed'), chgBox);
    Promise.all([sawOf(S, r.src), histories(S, key, entries)]).then(function (got) {
      var saw = got[0], hs = got[1], bad = hs.filter(function (h) { return h.status !== 200; })[0], did = mine(hs, v.name, r, shared);
      var all = (S.declared(at) || { state: [] }).state.map(function (e) { return e.name; });
      var names = info.file ? all : order(S, at, info.refs.concat(entries));
      var state = saw.status === 200 ? saw.state || {} : null;
      sawBox.replaceChildren();
      if (!state) sawBox.append(el('p', 'lv-more lio-st-gone', saw.status === 0 ? 'The page has no state of its start.' : 'The state it saw at its start is gone: ' + saw.error + '.'));
      else if (names.length) sawBox.append(values(S, at, names, state));
      else sawBox.append(el('p', 'lv-more', 'It reads none of the state.'));
      chgBox.replaceChildren();
      if (bad) chgBox.append(el('p', 'lv-more lio-st-gone', 'Could not read its changes: ' + bad.error + '.'));
      if (!did.length) {
        if (!bad) chgBox.append(el('p', 'lv-more', 'Nothing.'));
        return;
      }
      var ul = el('ul', 'lio-st-chg'), first = {};
      did.forEach(function (x) {
        var n = x.entry, c = x.c, before = c.before;
        // The first change of an entry starts from what the run saw.
        if (!first[n] && state && Object.prototype.hasOwnProperty.call(state, n)) before = state[n];
        first[n] = true;
        var li = el('li');
        li.dataset.entry = n;
        li.append(el('span', 'lio-st-op lio-st-op-' + (c.op === 'append' ? 'append' : 'set'), c.op), code(n), diff(S, c, before, S.entry(at, n)));
        ul.append(li);
      });
      chgBox.append(ul);
    });
  }

  // ---- the parts

  function section() {
    var s = el('section', 'lio-sec lio-state');
    s.append(el('h3', '', 'State'));
    return s;
  }

  // stepInfo is what the step at the page path does with the state of its
  // run, or null when its run keeps none.
  function stepInfo(S, path) {
    if (!S.declared(parentPath(path))) return null;
    var st = S.step(path);
    return st ? { refs: st.refs, file: st.file, wrote: st.wrote } : { refs: [], file: false, wrote: [] };
  }

  // stepRuns draws the runs of the step views vs in box.
  function stepRuns(S, box, vs, rec, info, each, only) {
    vs.forEach(function (v) {
      var key = S.keyOf(v.name), rs = runsOf(v, rec, each, only);
      if (vs.length > 1) box.append(el('p', 'lio-st-inst', v.name));
      if (!rs.length) { box.append(el('p', 'lv-more', 'It has not run yet.')); return; }
      if (key === null) { box.append(el('p', 'lv-more', 'The page holds no state of its run yet.')); return; }
      rs.forEach(function (r) {
        var shared = rs.some(function (o) { return o !== r && o.loop === r.loop && o.item === r.item; });
        var div = el('div', 'lio-st-run');
        if (rs.length > 1 || r.label) div.append(el('p', 'lv-sub', runName(r)));
        run(S, div, v, key, r, info, shared);
        box.append(div);
      });
    });
  }

  function stepSig(S, vs) {
    return JSON.stringify(vs.map(function (v) {
      var key = S.keyOf(v.name), sv = key !== null ? S.view(key) : null;
      return [v.name, v.status, v.loops, v.start_state, (v.attempts || []).map(function (a) { return [a.loop, a.status, a.start_state, (a.items || []).length]; }),
        (v.items || []).map(function (it) { return [it.index, it.status, it.start_state]; }), key, sv ? sv.changes : -1];
    }));
  }

  // plain is the part of a step that is no looprail step, run as the step
  // views vs at the page path; each for a for_each step, of whose items
  // it shows only only when given.
  function plain(S, path, vs, rec, each, only) {
    var info = stepInfo(S, path);
    if (!info) return null;
    var sig = 'p|' + stepSig(S, vs) + '|' + (rec && !rec.cur ? rec.sel : '') + '|' + (given(only) ? only : '');
    return {
      sig: sig,
      make: function () {
        var s = section();
        // A step that runs may change the state yet.
        var running = vs.some(function (v) { return v.status === 'running'; });
        if (!info.refs.length && !info.file && !info.wrote.length && !running) {
          s.append(el('p', 'lv-more', 'It neither reads nor changes the state.'));
          return s;
        }
        if (!vs.length) { s.append(el('p', 'lv-more', 'It has not run yet.')); return s; }
        stepRuns(S, s, vs, rec, info, each, only);
        return s;
      }
    };
  }

  // child is the state of the run of a looprail step at key: its values as
  // it ended, or now while it runs, and Open in State.
  function child(S, box, key, title, ended) {
    var div = el('div', 'lio-st-run lio-st-child'), dc = S.declared(key), v = S.view(key);
    div.dataset.key = key;
    if (title) div.append(el('p', 'lv-sub', title));
    div.append(el('p', 'lio-st-h', v ? (ended ? 'Its state when it ended' : 'Its state now') : 'It has not started'));
    if (v && dc) div.append(values(S, key, dc.state.map(function (e) { return e.name; }), S.values(key)));
    if (v) {
      var b = el('button', 'btn lio-st-open', 'Open in State');
      b.type = 'button';
      b.dataset.key = key;
      b.title = 'Open the State view at this run';
      b.addEventListener('click', function () { IO.close(false); S.open(key, ''); });
      var p = el('p', 'lio-st-acts');
      p.append(b);
      div.append(p);
    }
    box.append(div);
  }

  // hands says which outputs of the looprail at the page path come from
  // its state.
  function hands(dc) {
    var p = el('p', 'lio-st-lead'), outs = Object.keys(dc.outputs || {}).sort();
    p.append('It runs ', code(file(dc.path) || dc.looprail), ', which keeps its own state');
    if (outs.length) {
      p.append(', and hands back ');
      outs.forEach(function (o, i) {
        if (i) p.append(i === outs.length - 1 ? ' and ' : ', ');
        p.append(code(o), ' from ', code('state.' + dc.outputs[o]));
      });
    } else p.append(', and hands back none of it');
    p.append('.');
    return p;
  }

  function settled(st) { return st === 'passed' || st === 'failed' || st === 'skipped' || st === 'stopped'; }

  // childKeys are the runs of the looprail step view v, in the run rec of
  // it, else its latest loop: { key, title, ended }, one per item of a
  // for_each step.
  function childKeys(S, v, rec) {
    var src = rec && !rec.cur ? rec.src : v, base = rec && rec.base, n = src === v ? v.loops : src.loop;
    var rounds = v.rounds || [], latest = rounds.length ? Math.max(v.loops || 0, rounds[rounds.length - 1].n) : v.loops || 1;
    if (!base) { n = src === v ? latest : n; base = (v.loop_path || v.name) + '@' + (n || 1); }
    var at = /@(\d+)$/.exec(base), loop = at ? +at[1] : n || 1, loopSaid = latest > 1 ? 'run ' + loop + ' of ' + latest : '';
    var idx = (src.labels || []).map(function (_, i) { return i; });
    (src.items || []).forEach(function (it) { if (idx.indexOf(it.index) < 0) idx.push(it.index); });
    // An earlier loop the page keeps no items of shows the runs it held.
    if (!idx.length && rec && rec.base) S.views().forEach(function (x) { var m = x.key.slice(base.length).match(/^\[(\d+)\]\/$/); if (x.key.indexOf(base) === 0 && m) idx.push(+m[1]); });
    if (!idx.length && !(src.labels || v.labels)) return [{ key: base + '/', title: loopSaid ? loopSaid.charAt(0).toUpperCase() + loopSaid.slice(1) : '', ended: settled(src.status) }];
    return idx.sort(function (a, b) { return a - b; }).map(function (i) {
      var it = (src.items || []).filter(function (x) { return x.index === i; })[0], node = S.node(base + '[' + i + ']/');
      var label = node && node.label !== null ? node.label : 'item ' + i;
      return { key: base + '[' + i + ']/', title: label + (loopSaid ? ' · ' + loopSaid : ''), ended: it ? settled(it.status) : settled(src.status) };
    });
  }

  function railSig(S, keys) {
    return JSON.stringify(keys.map(function (k) { var v = S.view(k.key); return [k.key, k.title, k.ended, v ? v.changes : -1, v ? v.values : null]; }));
  }

  // rail is the part of a looprail step at the page path, run as the step
  // views vs.
  function rail(S, path, vs, rec) {
    var dc = S.declared(path);
    if (!dc) return null;
    var sets = vs.map(function (v) { return { v: v, keys: childKeys(S, v, rec) }; });
    return {
      sig: 'r|' + JSON.stringify(sets.map(function (x) { return [x.v.name, railSig(S, x.keys)]; })),
      make: function () {
        var s = section();
        s.append(hands(dc));
        if (!sets.length) s.append(el('p', 'lv-more', 'It has not run yet.'));
        sets.forEach(function (x) {
          if (sets.length > 1) s.append(el('p', 'lio-st-inst', x.v.name));
          x.keys.forEach(function (k) { child(S, s, k.key, x.keys.length > 1 || k.title ? k.title : '', k.ended); });
        });
        return s;
      }
    };
  }

  // ---- what live-io.js asks

  // stop is the part of the stop of the step s at the page path path: of
  // every execution of it.
  function stop(s, path) {
    var S = St(), L = window.looprailLive;
    if (!S || !path) return null;
    var vs = L.executions(path);
    return s.kind === 'looprail' ? rail(S, path, vs, null) : plain(S, path, vs, null, !!s.forEach);
  }

  // step is the part of the step s, run as name, in the run rec of it.
  function step(s, name, rec) {
    var S = St();
    if (!S) return null;
    var path = pathOf(name), v = rec ? rec.v : window.looprailLive.step(name);
    return s.kind === 'looprail' ? rail(S, path, v ? [v] : [], rec) : plain(S, path, v ? [v] : [], rec, !!s.forEach);
  }

  // item is the part of item it of the run rec of the for_each step s:
  // the state of its own run for a looprail step, else what it saw and
  // changed.
  function item(s, rec, it, isRail) {
    var S = St();
    if (!S || !rec) return null;
    var v = rec.v, path = pathOf(v.name);
    if (!isRail) return plain(S, path, [v], rec, true, it.index);
    var dc = S.declared(path);
    if (!dc) return null;
    var keys = childKeys(S, v, rec).filter(function (k) { return k.key.slice(-('[' + it.index + ']/').length) === '[' + it.index + ']/'; });
    var src = rec.cur ? v : rec.src, raw = (src.items || []).filter(function (x) { return x.index === it.index; })[0];
    var key = keys.length ? keys[0].key : (rec.base || (v.loop_path || v.name) + '@' + (v.loops || 1)) + '[' + it.index + ']/';
    var ended = raw ? settled(raw.status) : settled(it.status);
    return {
      sig: 'i|' + railSig(S, [{ key: key, title: '', ended: ended }]),
      make: function () {
        var s = section();
        s.append(hands(dc));
        child(S, s, key, '', ended);
        return s;
      }
    };
  }

  IO.state = { stop: stop, step: step, item: item };
})();
