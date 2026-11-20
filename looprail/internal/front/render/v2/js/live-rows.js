// live-rows.js opens each for_each stop of the Line view downward into one
// row per item, once the run reported the step's list; before that the
// stop only says it repeats per item. A plain step's row is the item's
// label, state, time and last line, and opens the item's stream under it.
// A looprail step's row is the item's label and the small track of its own
// run (live-track.js); a stop on the track opens that step's detail, and
// the label opens the item's own line in place, its for_each steps with
// rows of their own, to any depth. A long list folds what passed or waits
// and puts what asks, failed or runs first, with a filter; a stop that is
// done with nothing amiss folds its rows. Every row has an In and out
// button (live-io.js). What the reader opened, filtered and chose lives in
// looprailItems, so a repaint keeps it, and the scroll of each stream.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var L = window.looprailLive, line = window.looprailLine, D = window.looprailDetail, M = window.looprailItems;
  var T = window.looprailTrack, IO = window.looprailIO, Kit = window.LooprailKit, root = document.querySelector('.railhost .line');
  if (!L || !line || !D || !M || !T || !IO || !Kit || !root) return;
  var E = Kit.esc, FOLD = 8, FILTER = 12, FIRST = { asking: 0, failed: 1, stopped: 2, running: 3 };
  root.insertAdjacentHTML('afterbegin', '<svg class="rl-tdefs" width="0" height="0" aria-hidden="true">' + Kit.defs('rl-t') + '</svg>');

  function count(n, one, many) { return n + ' ' + (n === 1 ? one : many || one + 's'); }
  function pill(kind) { return '<span class="pill k-' + E(kind) + '">' + Kit.icon(kind) + E(kind) + '</span>'; }
  function at(rec) { return rec.cur ? '' : '@' + rec.sel; }
  function group(it) { return it.notRun ? 'notrun' : it.stopped ? 'stopped' : it.status; }
  function tally(items) { var n = {}; items.forEach(function (it) { n[group(it)] = (n[group(it)] || 0) + 1; }); return n; }

  function chip(st, from, to, word) {
    var t = from ? '<span class="rl-time"' + (to ? '>' + E(L.elapsed(from, to)) : ' data-started="' + E(from) + '">') + '</span>' : '';
    return '<span class="rl-st st-' + st + '"><span class="rl-stw">' + E(word || L.says(st)) + '</span>' + t + '</span>';
  }
  function tog(key, open, cls, inner, more) {
    return '<button type="button" class="' + cls + '" data-tog="' + E(key) + '" data-on="' + (open ? 1 : 0) + '" aria-expanded="' + open + '"' + (more || '') + '>' + inner + '</button>';
  }

  // Parts are the DOM a row borrows from live-detail.js, put in place of
  // their placeholders once the HTML is in.
  var parts;
  function part(make, sig) {
    var id = 'p' + parts.length;
    parts.push({ id: id, make: make, sig: sig });
    return '<div data-part="' + id + '"></div>';
  }
  function feedSig(lines) { var l = lines[lines.length - 1]; return lines.length + ':' + (l ? l.kind + l.text.length : ''); }

  function stream(rec, it) {
    var h = it.error ? '<pre class="lv-err">' + E(it.error) + '</pre>' : '';
    if (it.retries) h += '<p class="lv-more">' + count(it.retries, 'earlier try', 'earlier tries') + ' of this item; its card lists them.</p>';
    if (!it.lines.length) return h + '<p class="lv-more">' + (it.status === 'pending' ? 'It has not started.' : 'The page has no lines of it.') + '</p>';
    var key = rec.v.name + '|item|' + it.index + at(rec);
    return h + part(function () { return D.feed(it.lines, key); }, feedSig(it.lines));
  }

  function plainRow(s, rec, it) {
    var k = 'i|' + rec.v.name + '|' + it.index + at(rec), open = M.on(k, false), io = 'o|' + rec.v.name + '|' + it.index + at(rec), iop = M.on(io, false);
    var word = it.notRun ? 'not run' : it.stopped ? 'stopped' : it.retries ? L.says(it.status) + ', try ' + (it.retries + 1) : '';
    var h = '<div class="rl-r st-' + it.status + (open ? ' is-open' : '') + '" data-item="' + it.index + '">' +
      tog(k, open, 'rl-r-main', '<span class="rl-r-name" title="' + E(it.raw || it.label) + '">' + E(it.label) + '</span>' + chip(it.status, it.from, it.to, word) +
        '<span class="rl-r-last">' + E(it.last) + '</span>') + IO.button(io, iop) + '</div>';
    if (open) h += '<div class="rl-r-more">' + stream(rec, it) + '</div>';
    if (iop) h += '<div class="rl-r-more">' + IO.item(rec, it, false) + '</div>';
    return h;
  }

  function node(c, name, cr) {
    if (!cr) return '<p class="lv-more">' + E(c.name) + ' has not run in this run.</p>';
    var v = cr.cur ? cr.v : Object.assign({}, cr.src, { name: cr.v.name, path: cr.v.path, kind: cr.v.kind });
    return part(function () { return D.body(v, cr.v.path); }, JSON.stringify(v) + M.state(cr, name));
  }

  // loopsSaid says the loops back under prefix, below base, in words.
  function loopsSaid(l, base) {
    return l.map(function (x) {
      var to = x.to ? x.to.name : x.step.onFail.to;
      return M.human(x.v.name, base) + ' → ' + to + ' ×' + x.n + (x.more ? '+' : '') + (x.max !== null ? ' (max ' + x.max + ')' : '');
    }).join('; ');
  }

  function railRow(s, rec, it, kids, depth) {
    var prefix = rec.v.name + '[' + it.index + ']/', xk = 'x|' + prefix + at(rec), open = M.on(xk, false);
    var io = 'o|' + rec.v.name + '|' + it.index + at(rec), iop = M.on(io, false), where = T.at(kids, prefix, rec, it), l = M.loops(prefix, rec);
    var h = '<div class="rl-r is-rail st-' + it.status + (open ? ' is-open' : '') + '" data-item="' + it.index + '">' +
      tog(xk, open, 'rl-r-lab', '<span class="rl-caret" aria-hidden="true"></span><span class="rl-r-name" title="' + E(it.raw || it.label) + '">' + E(it.label) + '</span>', ' title="Open its own line"') +
      '<span class="rl-r-trk">' + T.track(kids, prefix, rec) + '</span><span class="rl-r-side"><span class="rl-r-at">' + E(where.text) + '</span>' +
      (l.length ? '<span class="rl-r-loop" title="' + E(loopsSaid(l, prefix)) + '">↺ ' + E(loopsSaid(l, prefix)) + '</span>' : '') +
      chip(it.status, it.from, it.to, it.notRun ? 'not run' : '') + IO.button(io, iop) + '</span></div>';
    kids.forEach(function (c) {
      var name = prefix + c.name;
      if (M.on('m|' + name + at(rec), false)) h += '<div class="rl-r-more"><p class="rl-r-of">' + E(c.name) + ' of ' + E(it.label) + '</p>' + node(c, name, M.pick(L.step(name), rec)) + '</div>';
    });
    if (open) h += '<div class="rl-r-more rl-nest">' + nested(kids, prefix, rec, depth + 1) + '</div>';
    if (iop) h += '<div class="rl-r-more">' + IO.item(rec, it, true) + '</div>';
    return h;
  }

  // nested is the line of an item's own run, or of a looprail step's run
  // inside it: a stop per step, for_each steps with their rows.
  function nested(kids, prefix, rec, depth) {
    return '<div class="rl-nl">' + kids.map(function (c) {
      var name = prefix + c.name, cr = M.pick(L.step(name), rec), st = M.state(cr, name), nk = 'n|' + name + at(rec), open = M.on(nk, false);
      var io = 'io|' + name + at(rec), iop = M.on(io, false), note = [];
      if (cr && cr.cur && cr.v.loops > 1 && L.again(cr.v)) note.push('run ' + cr.v.loops);
      if (c.onFail && cr) { var b = M.backs(cr.v, rec); if (b.n) note.push('sent back ×' + b.n + (b.more ? '+' : '')); }
      var h = '<div class="rl-ns st-' + st + (open ? ' is-open' : '') + '">' + tog(nk, open, 'rl-ns-main', Kit.mini(c.kind, 26) + '<span class="rl-r-name">' + E(c.name) + '</span>' + pill(c.kind) +
        (c.forEach ? '<span class="rl-tag">for_each</span>' : '') + (cr && (cr.started || st !== 'pending') ? chip(st, cr.started, cr.finished) : '') +
        (note.length ? '<span class="rl-ns-note">' + E(note.join(' · ')) + '</span>' : '')) + IO.button(io, iop) + '</div>';
      if (open) h += '<div class="rl-r-more">' + node(c, name, cr) + '</div>';
      if (iop) h += '<div class="rl-r-more">' + IO.step(c, name, cr) + '</div>';
      if (c.forEach) h += block(c, name, depth, rec);
      else if (c.kind === 'looprail') {
        var inner = line.kids(c.id), sk = 'x|' + name + '/' + at(rec), sub = M.on(sk, false);
        if (inner.length) h += '<div class="rl-ns-sub">' + tog(sk, sub, 'btn rl-fe-tog', sub ? 'Hide its steps' : 'Show its ' + count(inner.length, 'step')) + (sub ? nested(inner, name + '/', rec, depth + 1) : '') + '</div>';
      }
      return h;
    }).join('') + '</div>';
  }

  function plainRows(rec, items, key, s) {
    var f = (M.filters.get(key) || '').toLowerCase(), h = '';
    if (items.length > FILTER) h += '<input type="search" class="rl-fe-filter" data-filter="' + E(key) + '" data-k="f|' + E(key) + '" value="' + E(M.filters.get(key) || '') + '" placeholder="Filter ' + items.length + ' items" aria-label="Filter the items of ' + E(s.name) + '">';
    if (f) {
      var hit = items.filter(function (it) { return it.label.toLowerCase().indexOf(f) >= 0; });
      return h + (hit.length ? hit.map(function (it) { return plainRow(s, rec, it); }).join('') : '<p class="lv-more rl-fe-none">No item matches.</p>');
    }
    if (items.length <= FOLD) return h + items.map(function (it) { return plainRow(s, rec, it); }).join('');
    items.filter(function (it) { return group(it) in FIRST; }).sort(function (a, b) { return FIRST[group(a)] - FIRST[group(b)] || a.index - b.index; })
      .forEach(function (it) { h += plainRow(s, rec, it); });
    [['notrun', 'did not run'], ['pending', 'waiting'], ['passed', 'passed'], ['skipped', 'skipped']].forEach(function (g) {
      var them = items.filter(function (it) { return group(it) === g[0]; });
      if (!them.length) return;
      var k = 'g|' + key + '|' + g[0], open = M.on(k, false);
      h += '<div class="rl-fold st-' + (g[0] === 'notrun' ? 'pending' : g[0]) + '"><span class="rl-fold-n">' + them.length + ' ' + g[1] + '</span>' + tog(k, open, 'btn rl-fe-tog', open ? 'hide' : 'show') + '</div>';
      if (open) h += them.map(function (it) { return plainRow(s, rec, it); }).join('');
    });
    return h;
  }

  function railRows(rec, items, key, s, depth) {
    var kids = line.kids(s.id), shown = items, h = '';
    if (items.length > FOLD) {
      var k = 'g|' + key + '|passed', open = M.on(k, false), passed = items.filter(function (it) { return it.status === 'passed'; });
      if (passed.length && !open) shown = items.filter(function (it) { return it.status !== 'passed'; });
      if (passed.length) h += '<div class="rl-fold st-passed"><span class="rl-fold-n">' + passed.length + ' passed</span>' + tog(k, open, 'btn rl-fe-tog', open ? 'hide' : 'show') + '</div>';
    }
    return shown.map(function (it) { return railRow(s, rec, it, kids, depth); }).join('') + h;
  }

  // block is the rows of the for_each step s, run as name, within the run
  // of its parent prec: a line that sums them up and says the loops back
  // inside, then the rows, or nothing while the run has not reported its
  // list.
  function block(s, name, depth, prec) {
    var v = L.step(name);
    if (!v) return '';
    var rail = s.kind === 'looprail', rec = prec && !prec.cur ? M.pick(v, prec) : M.record(v, depth ? null : M.sel.get(name));
    // A step sent back to wait runs its list again, so it shows none.
    if (!rec || rec.cur && rec.status === 'pending') return '';
    var key = name + at(rec), idx = M.indices(rec, rail);
    if (!idx.length) {
      var empty = rec.status === 'skipped' && rec.outputs && Array.isArray(rec.outputs.entries) && !rec.outputs.entries.length;
      return empty ? '<div class="rl-fe is-empty"><p class="rl-fe-sum">No items: its list was empty.</p></div>' : '';
    }
    var items = idx.map(function (i) { return M.item(rec, i, rail); }), n = tally(items), total = rec.labels ? rec.labels.length : null;
    var l = rail ? M.loops(name + '[', rec) : [], bad = n.failed || n.asking || l.length;
    var sum = '<b>' + (n.passed || 0) + (total !== null ? ' of ' + total : '') + ' passed</b>';
    [['running', 'running'], ['asking', 'need input'], ['failed', 'failed'], ['stopped', 'stopped'], ['skipped', 'skipped'], ['notrun', 'did not run']].forEach(function (g) { if (n[g[0]]) sum += ' · ' + n[g[0]] + ' ' + g[1]; });
    if (n.pending && total !== null) sum += ' · ' + n.pending + ' waiting';
    var rk = 'r|' + key, open = M.on(rk, !(M.settled(rec.status) && !bad));
    var h = '<div class="rl-fe' + (depth ? ' is-nested' : '') + '" data-name="' + E(name) + '">';
    if (!rec.cur) h += '<p class="rl-fe-was">' + E(M.runs(v).filter(function (r) { return r.sel === rec.sel; }).map(function (r) { var t = M.said(r); return t.charAt(0).toUpperCase() + t.slice(1); })[0]) + ', an earlier run: its items as they ended.</p>';
    h += '<div class="rl-fe-head"><p class="rl-fe-sum">' + sum + '</p>' + tog(rk, open, 'btn rl-fe-tog', open ? 'Hide rows' : 'Show ' + count(items.length, 'row')) + '</div>';
    if (l.length) {
      var by = {};
      l.forEach(function (x) { var m = /^(\d+)\]\//.exec(x.v.name.slice(name.length + 1)); if (m) (by[m[1]] = by[m[1]] || []).push(x); });
      var said = Object.keys(by).map(function (i) { return '<b>' + E(M.item(rec, +i, rail).label) + '</b> (' + E(loopsSaid(by[i], name + '[' + i + ']/')) + ')'; });
      h += '<p class="rl-fe-loop">↺ ' + count(said.length, 'item') + ' looped back inside: ' + said.join(', ') + '</p>';
    }
    if (open) h += '<div class="rl-fe-rows">' + (rail ? railRows(rec, items, key, s, depth) : plainRows(rec, items, key, s)) + '</div>';
    return h + '</div>';
  }

  function swap(host, html) {
    var sig = html + '\u0001' + parts.map(function (p) { return p.sig; }).join('\u0001');
    if (host.dataset.sig === sig) return false;
    var feeds = {}, a = document.activeElement, focus = null, caret = null;
    host.querySelectorAll('.lv-feed').forEach(function (f) { if (f.clientHeight) feeds[f.dataset.k] = f.scrollHeight - f.scrollTop - f.clientHeight < 8 ? -1 : f.scrollTop; });
    if (a && host.contains(a)) { focus = a.dataset.tog ? '[data-tog="' + a.dataset.tog + '"]' : a.dataset.filter ? '[data-filter="' + a.dataset.filter + '"]' : null; caret = a.selectionStart; }
    host.innerHTML = html;
    parts.forEach(function (p) { var ph = host.querySelector('[data-part="' + p.id + '"]'); if (ph) ph.replaceWith(p.make()); });
    host.querySelectorAll('.lv-feed').forEach(function (f) { var y = f.dataset.k in feeds ? feeds[f.dataset.k] : -1; f.scrollTop = y < 0 ? f.scrollHeight : y; });
    host.querySelectorAll('[data-started]').forEach(function (t) { t.textContent = L.elapsed(t.dataset.started); });
    if (focus) {
      var to = Array.prototype.filter.call(host.querySelectorAll('[data-tog], [data-filter]'), function (e) { return e.matches(focus); })[0];
      if (to) { to.focus({ preventScroll: true }); if (caret !== null && to.setSelectionRange) to.setSelectionRange(caret, caret); }
    }
    host.dataset.sig = sig;
    return true;
  }

  function paint() {
    var changed = false;
    root.querySelectorAll('.rl-item[data-foreach][data-path]').forEach(function (it) {
      var s = line.step(it.dataset.id), x = L.executions(it.dataset.path), host = it.querySelector(':scope > .rl-fes');
      parts = [];
      var html = !s ? '' : x.length === 1 ? block(s, x[0].name, 0) : x.map(function (v) {
        var b = block(s, v.name, 0);
        return b && '<p class="rl-fe-of"><code>' + E(v.name) + '</code></p>' + b;
      }).join('');
      if (!html) { if (host) { host.remove(); changed = true; } return; }
      if (!host) {
        host = document.createElement('div');
        host.className = 'rl-fes';
        it.insertBefore(host, it.querySelector(':scope > .rl-sub'));
      }
      if (swap(host, html)) changed = true;
    });
    if (changed) line.draw();
  }

  L.onPaint(paint);
  document.addEventListener('looprail-line-drawn', paint);
  document.addEventListener('looprail-rows', paint);
  // A toggle anywhere on the line flips what it opens and paints the rows
  // and panels again, before the line's own click can open a stop.
  document.addEventListener('click', function (e) {
    var b = e.target.closest && e.target.closest('.railhost .line [data-tog]');
    if (!b) return;
    e.stopPropagation();
    M.flip(b.dataset.tog, b.dataset.on === '1');
    document.dispatchEvent(new Event('looprail-rows'));
  }, true);
  document.addEventListener('input', function (e) {
    var f = e.target;
    if (!f.dataset || !f.dataset.filter || !root.contains(f)) return;
    M.filters.set(f.dataset.filter, f.value);
    paint();
  });
  paint();
});
