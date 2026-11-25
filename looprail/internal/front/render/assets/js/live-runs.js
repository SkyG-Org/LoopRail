// live-runs.js shows the runs of each stop of the Line view that ran more
// than once. Such a stop gets a switch of its runs, each with how it
// ended; choosing an earlier one shows that run's items, rows and log as
// they ended, where live-rows.js draws them for a for_each step and in a
// panel under the stop for any other. Each run has the engine's number for
// it. The server keeps a stop's first runs and its latest only, and the
// switch says how many it no longer keeps; a run a send-back cut short is
// not kept either, and the stop says so. A gate that sent its run back says so once, with what failed and
// where the run went back to, and how often against its max_loops; its
// on_fail path in the gutter is marked taken (data-taken, which line.js
// draws), apart from one never used. Each stop carries the node key of the
// step it stands for and the loop of the run it shows (data-node,
// data-loop), or, standing for several executions, every one of their
// keys (data-nodes), for live-nodes.js.
window.LooprailKit.ready(function () {
  'use strict';
  var L = window.looprailLive, line = window.looprailLine, D = window.looprailDetail, M = window.looprailItems, Kit = window.LooprailKit;
  var root = document.querySelector('.railhost .line');
  if (!L || !line || !D || !M || !Kit || !root) return;
  var E = Kit.esc, MARK = { passed: '✓', failed: '✗', skipped: '–' };

  function count(n, one) { return n + ' ' + one + (n === 1 ? '' : 's'); }
  function firstLine(t) { return String(t || '').split('\n')[0]; }
  function cap(t) { return t.charAt(0).toUpperCase() + t.slice(1); }
  function and(ns) { return ns.length === 1 ? String(ns[0]) : ns.slice(0, -1).join(', ') + ' and ' + ns[ns.length - 1]; }
  function clip(t, n) { var c = Array.from(t); return c.length > n ? c.slice(0, n - 1).join('') + '…' : t; }

  // reason is what failed in the run of a gate that sent its run back: its
  // failed items by name, else the first line of its error.
  function reason(run) {
    var bad = (run.items || []).filter(function (it) { return it.status === 'failed' && !/context canceled/.test(it.error || ''); });
    if (bad.length) {
      return count(bad.length, 'item') + ' failed: ' + bad.map(function (it) {
        return M.label(run.labels ? run.labels[it.index] : it.label, it.index) + (it.error ? ' (' + clip(firstLine(it.error).replace(/^run\[\d+\] \(.*?\) /, ''), 60) + ')' : '');
      }).join(', ');
    }
    if (run.outcome === 'rejected') return 'it was rejected';
    var e = firstLine(run.error).replace(/^item (\d+):/, function (m, i) { return M.label(run.labels && run.labels[+i], +i) + ':'; });
    return e ? 'it failed: ' + clip(e, 80) : 'it failed';
  }

  function why(it, x, s) {
    if (!s || !s.onFail || !x.length) return '';
    // A looprail drawn from the run's design does not say its max_loops.
    var to = line.step(s.onFail.to), where = to ? to.name : s.onFail.to, loops = s.onFail.loops;
    var max = loops === undefined ? '' : ' (' + (loops === null ? 'no cap' : 'max_loops ' + loops) + ')';
    if (x.length > 1) {
      var sent = x.filter(function (v) { return M.backs(v).n; });
      return sent.length ? count(sent.length, 'execution') + ' of ' + x.length + ' sent their run back to ' + where + '.' : '';
    }
    var b = M.backs(x[0]);
    if (!b.n) return '';
    var r = M.runs(x[0]).filter(function (r) { return r.sel === b.last.sel; })[0];
    return cap(M.said(r)) + ' sent the run back to ' + where + ': ' + reason(b.last.run) + '. Sent back ' + (b.more ? 'at least ' : '') + count(b.n, 'time') + max + '.';
  }

  // switcher is the switch of the runs of v, and a note of the runs the
  // server heard start that a send-back cut short, by their numbers.
  function switcher(v, chosen) {
    var r = M.runs(v), cut = v.cut || [];
    var note = cut.length ? '<p class="rl-run-note">' + (cut.length === 1 ? 'Run ' + cut[0] + ' is not kept: it was' : 'Runs ' + and(cut) + ' are not kept: they were') + ' cut short when the run went back.</p>' : '';
    if (!r.length) return note;
    var h = '<div class="rl-runs" role="group" aria-label="Runs of ' + E(v.name) + '">';
    r.forEach(function (x, i) {
      if (i === 1 && v.dropped) h += '<span class="rl-run-gap" title="The server keeps a step\'s first run and its latest only">' + v.dropped + ' not kept</span>';
      var on = x.sel === chosen, st = x.status;
      h += '<button type="button" class="rl-run st-' + st + (on ? ' is-on' : '') + '" data-run="' + (x.sel === null ? '' : x.sel) + '" aria-pressed="' + on + '" title="' + E(cap(M.said(x))) + ', ' + E(L.says(st)) + (x.sel === null ? ', the latest' : '') + '">' +
        E(M.said(x)) + (MARK[st] ? ' ' + MARK[st] : st === 'running' ? ' …' : '') + '</button>';
    });
    return h + '</div>' + note;
  }

  function was(it, v, chosen, s) {
    var p = it.querySelector(':scope > .rl-was');
    if (chosen === null || chosen === undefined || s.forEach || !v.attempts || !v.attempts[chosen]) { if (p) p.remove(); return; }
    var a = v.attempts[chosen], sig = v.name + '|' + chosen + '|' + JSON.stringify(a);
    if (p && p.dataset.sig === sig) return;
    if (!p) { p = document.createElement('div'); p.className = 'rl-was'; it.insertBefore(p, it.querySelector(':scope > .rl-fes, :scope > .rl-sub')); }
    p.dataset.sig = sig;
    var r = M.runs(v).filter(function (r) { return r.sel === chosen; })[0];
    p.innerHTML = '<p class="rl-fe-was">' + E(cap(M.said(r))) + ', an earlier run, as it ended.</p>';
    p.append(D.body(Object.assign({}, a, { name: v.name, path: v.path, kind: v.kind }), v.path));
  }

  // repeats is whether a looprail step above the step s runs per item, so
  // that the step has no one name before it ran.
  function repeats(s) {
    for (var p = s && s.parent && line.step(s.parent); p; p = p.parent && line.step(p.parent)) if (p.forEach) return true;
    return false;
  }

  function set(it, attr, value) {
    if (value === null || value === undefined) { if (it.hasAttribute(attr)) it.removeAttribute(attr); } else if (it.getAttribute(attr) !== String(value)) it.setAttribute(attr, value);
  }

  // mark gives the stop it its node key: the name of its one execution and
  // the loop of the run shown, the names of all its executions, or its path
  // before it ran, when that is the name it will run as.
  function mark(it, x, s, chosen) {
    var one = x.length === 1 ? x[0] : null;
    set(it, 'data-node', one ? one.name : !x.length && !repeats(s) ? it.dataset.path : null);
    set(it, 'data-loop', one ? M.loop(M.record(one, chosen)) : null);
    set(it, 'data-nodes', x.length > 1 ? x.map(function (v) { return v.name; }).join(' ') : null);
  }

  function paint() {
    var redraw = false;
    root.querySelectorAll('.rl-item[data-path]').forEach(function (/** @type {HTMLElement} */ it) {
      var x = L.executions(it.dataset.path), s = line.step(it.dataset.id), tx = it.querySelector(':scope > .rl-row .rl-tx');
      var taken = s && s.onFail ? x.reduce(function (n, v) { return n + M.backs(v).n; }, 0) : 0;
      if (String(taken || '') !== (it.dataset.taken || '')) {
        if (taken) it.dataset.taken = taken; else delete it.dataset.taken;
        redraw = true;
      }
      var v = x.length === 1 ? x[0] : null, chosen = v ? M.sel.get(v.name) : null;
      if (chosen !== undefined && chosen !== null && !(v.attempts && v.attempts[chosen])) { M.sel.delete(v.name); chosen = null; }
      var html = (v ? switcher(v, chosen === undefined ? null : chosen) : '') + (function (w) { return w ? '<p class="rl-why">' + E(w) + '</p>' : ''; })(why(it, x, s));
      var box = /** @type {HTMLElement} */ (tx.querySelector(':scope > .rl-runbox'));
      if (!html) { if (box) { box.remove(); redraw = true; } } else {
        if (!box) { box = document.createElement('div'); box.className = 'rl-runbox'; box.dataset.el = 'run-switcher'; tx.querySelector('.rl-l1').after(box); }
        if (box.dataset.sig !== html) { box.dataset.sig = html; box.innerHTML = html; redraw = true; }
      }
      if (v && s) was(it, v, chosen === undefined ? null : chosen, s);
      mark(it, x, s, chosen === undefined ? null : chosen);
    });
    if (redraw) line.draw();
  }

  L.onPaint(paint);
  document.addEventListener('looprail-line-drawn', paint);
  document.addEventListener('looprail-rows', paint);
  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = /** @type {HTMLElement} */ (t.closest && t.closest('.railhost .line .rl-run'));
    if (!b) return;
    e.stopPropagation();
    var it = /** @type {HTMLElement} */ (b.closest('.rl-item')), x = L.executions(it.dataset.path);
    if (x.length !== 1) return;
    if (b.dataset.run === '') M.sel.delete(x[0].name); else M.sel.set(x[0].name, +b.dataset.run);
    document.dispatchEvent(new Event('looprail-rows'));
  }, true);
  paint();
});
