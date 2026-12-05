// live-nodes.js makes every node of the Line view addressable. A node key
// names a node the way a log record does: the record's step, as
// rollout[0]/zone[1]/probe, with [<item>] added when it has an item, as
// preflight[7]; a node's subtree is the keys that start with its key and
// then / or [. A run of a node is its key and the record's loop. The
// stops (live-runs.js), rows, nested stops and folds (live-rows.js) and
// mini-stops (live-track.js) carry the keys; this finds them, and opens a
// node the way a reader would.
//
//   key(step, item)       The node key of a record's step and item.
//   within(key, other)    Whether other is key or in its subtree.
//   of(el)                { el, key, keys, loop } of the node element el is
//                         or lies in; keys are all a stop stands for, and
//                         key is null when there are several.
//   all(key, loop)        Every element drawn for the run of the node, a
//                         mini-stop too; any run without loop.
//   find(key, loop)       The element drawn for it, else the nearest drawn:
//                         the fold that hides it, the row above it, its
//                         stop; null when none is.
//   open(key, loop, what, file, quiet)  Shows the run of the node: flips
//                         the run switch, opens the rows, folds and lines
//                         down to it and scrolls to it. Unless quiet, it
//                         then opens its modal (live-io.js) at what:
//                         'stream' (calls, thinking and messages),
//                         'failure' (the failed output), 'files' (the fold
//                         of file, else the last file), or 'detail', the
//                         default. A step with no switch shows an earlier
//                         run in the attempts of its detail, which it opens. It answers the
//                         element, or null, changing nothing, when the page
//                         cannot show that run. When margin notes drawn
//                         in the second after move it, it comes back into
//                         view.
//
// It dispatches looprail-nodes on document each time nodes were drawn
// again, by any repaint, so a script that hangs something on a node can
// hang it again.
window.looprailNodes = (function () {
  'use strict';
  var MARKED = '[data-node], [data-nodes]';

  function given(x) { return x !== undefined && x !== null; }
  function host() { return document.querySelector('.railhost .line'); }
  function key(step, item) { return given(item) ? step + '[' + item + ']' : step; }
  function within(k, other) { return other === k || other.indexOf(k + '/') === 0 || other.indexOf(k + '[') === 0; }

  // above is the keys k lies in, the nearest first.
  function above(k) {
    var out = [];
    for (var i = k.length - 1; i > 0; i--) if (k[i] === '/' || k[i] === '[') out.push(k.slice(0, i));
    return out;
  }

  function keysOf(e) { return given(e.dataset.node) ? [e.dataset.node] : (e.dataset.nodes || '').split(' ').filter(Boolean); }
  function loopOf(e, attr) { var l = e.dataset[attr]; return given(l) && l !== '' ? +l : null; }
  function runs(e, loop) { return !given(loop) || !given(e.dataset.loop) || +e.dataset.loop === +loop; }
  function shown(e) { return !e.closest('[hidden]'); }
  function mini(e) { return e.classList.contains('rl-ms'); }
  function marked(sel) { var r = host(); return r ? Array.prototype.filter.call(r.querySelectorAll(sel), shown) : []; }

  function all(k, loop) {
    return marked(MARKED).filter(function (e) { return keysOf(e).indexOf(k) >= 0 && runs(e, loop); });
  }

  // main is the element that stands for the run of the node: a stop, a row
  // or a nested stop, else an open mini-stop.
  function main(k, loop) {
    var es = all(k, loop);
    return es.filter(function (e) { return !mini(e); })[0] || es.filter(function (e) { return e.classList.contains('is-open'); })[0] || null;
  }

  function hider(k, loop) {
    return marked('.rl-fold[data-hides]').filter(function (e) { return e.dataset.hides.split(' ').indexOf(k) >= 0 && runs(e, loop); })[0] || null;
  }

  function find(k, loop) {
    var e = main(k, loop) || hider(k, loop);
    for (var up = above(k), i = 0; !e && i < up.length; i++) e = main(up[i], null) || hider(up[i], null);
    return e || null;
  }

  function of(el) {
    var r = host();
    for (var e = el && el.nodeType !== 1 ? el.parentElement : el; e && e !== r && e.dataset; e = e.parentElement) {
      if (e.matches(MARKED)) { var ks = keysOf(e); return { el: e, key: ks.length === 1 ? ks[0] : null, keys: ks, loop: loopOf(e, 'loop') }; }
      if (given(e.dataset.inNode)) {
        var l = loopOf(e, 'inLoop');
        return { el: main(e.dataset.inNode, l) || e, key: e.dataset.inNode, keys: [e.dataset.inNode], loop: l };
      }
    }
    return null;
  }

  // ---- open

  function at(rec) { return rec.cur ? '' : '@' + rec.sel; }
  function same(rec, loop) { return !given(loop) || window.looprailItems.loop(rec) === +loop; }

  // reach is how the detail of the step run rec shows the run loop: as
  // itself, or as one of its attempts, by the fold live-detail.js keys it
  // by.
  function reach(rec, loop) {
    if (!rec) return null;
    if (same(rec, loop)) return { toggles: [], filters: [] };
    var a = rec.cur ? rec.v.attempts || [] : [], i = a.length - 1;
    while (i >= 0 && a[i].loop !== +loop) i--;
    return i < 0 ? null : { toggles: [], filters: [], attempt: rec.v.name + '|attempt|' + (i === 0 ? 1 : i + 1 + (rec.v.dropped || 0)) };
  }

  // kept is whether the server keeps the run loop of the step view v.
  function kept(v, loop) {
    var M = window.looprailItems;
    if (!v) return false;
    if (!given(loop)) return true;
    return same(M.record(v, null), loop) || (v.attempts || []).some(function (a) { return a.loop === +loop; });
  }

  // rows is the way down from the rows of the for_each step s, run as name
  // in rec, to the node rest names below it, as [i]/…: the toggles to open
  // and the filters to clear, or null when the rows do not show that run.
  function rows(s, name, rec, rest, loop) {
    var M = window.looprailItems, m = /^\[(\d+)\](.*)$/.exec(rest);
    if (!m || !rec || rec.cur && rec.status === 'pending') return null;
    var rail = s.kind === 'looprail', i = +m[1], tail = m[2], bk = name + at(rec), idx = M.indices(rec, rail);
    if (idx.indexOf(i) < 0) return null;
    var items = idx.map(function (j) { return M.item(rec, j, rail); }), it = items[idx.indexOf(i)];
    var way = { toggles: ['r|' + bk], filters: [] }, typed = !rail && M.filters.get(bk);
    if (typed && !M.matches(it, typed)) way.filters.push(bk);
    if (!typed || way.filters.length) {
      M.layout(items, rail).folds.forEach(function (g) { if (g.items.indexOf(it) >= 0) way.toggles.push('g|' + bk + '|' + g.group); });
    }
    if (!tail) {
      if (!same(rec, loop)) return null;
      way.toggles.push(rail ? 'x|' + name + '[' + i + ']/' + at(rec) : 'i|' + name + '|' + i + at(rec));
      return way;
    }
    if (!rail || tail[0] !== '/') return null;
    way.toggles.push('x|' + name + '[' + i + ']/' + at(rec));
    return join(way, steps(window.looprailLine.kids(s.id), name + '[' + i + ']/', rec, tail.slice(1), loop));
  }

  // steps is the way down from the line of a run (prec) that shows kids,
  // named under prefix, to the node rest names.
  function steps(kids, prefix, prec, rest, loop) {
    var M = window.looprailItems, L = window.looprailLive, m = /^([^\/\[]+)(.*)$/.exec(rest);
    var c = m && kids.filter(function (k) { return k.name === m[1]; })[0];
    if (!c) return null;
    var name = prefix + c.name, tail = m[2];
    if (!tail) return join({ toggles: ['n|' + name + at(prec)], filters: [] }, reach(M.pick(L.step(name), prec), loop));
    if (tail[0] === '[' && c.forEach) return rows(c, name, prec && !prec.cur ? M.pick(L.step(name), prec) : M.record(L.step(name), null), tail, loop);
    if (tail[0] !== '/' || c.kind !== 'looprail' || c.forEach) return null;
    return join({ toggles: ['x|' + name + '/' + at(prec)], filters: [] }, steps(window.looprailLine.kids(c.id), name + '/', prec, tail.slice(1), loop));
  }

  function join(a, b) { return b ? { toggles: a.toggles.concat(b.toggles), filters: a.filters.concat(b.filters), attempt: b.attempt } : null; }

  // stopOf is the drawn stop nearest the node k, and the key of the step
  // it stands for.
  function stopOf(k) {
    var names = [k].concat(above(k)).filter(function (p) { return p[p.length - 1] !== ']'; });
    for (var i = 0; i < names.length; i++) {
      var it = marked('.rl-item[data-path]').filter(function (e) { return keysOf(e).indexOf(names[i]) >= 0; })[0];
      if (it) return { it: it, name: names[i] };
    }
    return null;
  }

  // route is how the page shows the run loop of the node k: the run of
  // its stop to choose, the toggles and filters, or null.
  function route(k, loop) {
    var M = window.looprailItems, L = window.looprailLive, line = window.looprailLine, at0 = stopOf(k);
    if (!at0) return null;
    var it = at0.it, v = L.step(at0.name), s = line.step(it.dataset.id), rest = k.slice(at0.name.length);
    if (!v || !s) return null;
    // Only a stop with one execution has a switch of its runs.
    var sels = [null].concat(it.dataset.node === at0.name ? (v.attempts || []).map(function (a, i) { return i; }) : []);
    var way = null, sel = null;
    for (var j = 0; !way && j < sels.length; j++) {
      var rec = M.record(v, sels[j]);
      sel = sels[j];
      way = !rest ? (same(rec, loop) ? { toggles: [], filters: [] } : null) : s.forEach ? rows(s, at0.name, rec, rest, loop) : null;
    }
    if (!way && !rest) { sel = null; way = reach(M.record(v, null), loop); }
    return way && { it: it, name: at0.name, sel: sel, toggles: way.toggles, filters: way.filters, attempt: way.attempt, stop: !rest };
  }

  // door is the Go inside button of the looprail step whose stop is
  // nearest k, a node inside it.
  function door(k) {
    var at0 = stopOf(k);
    return at0 && at0.name !== k && !at0.it.hasAttribute('data-foreach') ? /** @type {HTMLElement} */ (at0.it.querySelector(':scope > .rl-row .rl-act[data-act="in"]')) : null;
  }

  // part is what to bring into view in the box of the node, for what.
  function part(box, what, file) {
    if (what === 'failure') return box.querySelector('.lv-err');
    if (what === 'stream') return box.querySelector('.lv-output') || box.querySelector('.lv-feed');
    if (what === 'files') {
      var fs = Array.prototype.slice.call(box.querySelectorAll('details.lv-file'));
      var f = fs.filter(function (d) { var t = d.querySelector('summary'); return given(file) && t && t.textContent.indexOf(file) >= 0; })[0] || fs[fs.length - 1];
      if (f) { window.looprailDetail.fold(f); return f; }
      return box.querySelector('.lv-touched');
    }
    return null;
  }

  function cssq(t) { return t.replace(/["\\]/g, '\\$&'); }

  // shownIn opens, in the modal's body, the fold of the node's execution
  // and of its attempt, and answers what to bring into view there.
  function shownIn(body, k, attempt, what, file) {
    var at = body;
    [k + '|exec', attempt].forEach(function (fk) {
      var d = fk && body.querySelector('details[data-k="' + cssq(fk) + '"]');
      if (d) { window.looprailDetail.fold(d); at = d; }
    });
    return part(at, what, file) || (at === body ? null : at);
  }

  function open(k, loop, what, file, quiet) {
    var M = window.looprailItems, line = window.looprailLine, L = window.looprailLive;
    if (!M || !line || !L || !host()) return null;
    var v = L.step(k.replace(/\[\d+\]$/, ''));
    if (!kept(v, loop)) return null;
    // A node inside a looprail step shows once the line went inside it,
    // and the line comes back out when the node is not there either.
    var r = route(k, loop);
    for (var ins = 0, d = !r && door(k); d; d = !r && door(k)) { d.click(); ins++; r = route(k, loop); }
    if (!r) while (ins-- > 0) { var back = /** @type {HTMLElement} */ (host().querySelector('.rl-back')); if (back) back.click(); }
    if (!r) return null;
    if (r.it.dataset.node === r.name && r.sel !== (M.sel.has(r.name) ? M.sel.get(r.name) : null)) {
      if (r.sel === null) M.sel.delete(r.name); else M.sel.set(r.name, r.sel);
    }
    r.filters.forEach(function (f) { M.filters.delete(f); });
    r.toggles.forEach(function (t) { if (!M.on(t, false)) M.flip(t, false); });
    document.dispatchEvent(new Event('looprail-rows'));
    var el = r.stop ? r.it : main(k, r.attempt ? null : loop);
    if (!el) return null;
    var reduced = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    opened = { to: el, until: Date.now() + 1000 };
    line.reveal(el, reduced);
    if (quiet) return el;
    var b = /** @type {HTMLElement} */ (el.matches('[data-io]') ? el : el.querySelector(el.classList.contains('rl-item') ? ':scope > .rl-row .rl-iob' : '.rl-iob'));
    var body = b && window.looprailIO.open(b.dataset.io), to = body && shownIn(body, k, r.attempt, what, file);
    if (to) to.scrollIntoView({ block: 'nearest' });
    return el;
  }

  // reopened brings what open showed into view once more when margin notes
  // (live-notes.js) put in above it moved it, and stopped its glide.
  var opened = null;
  function reopened() {
    if (!opened || Date.now() > opened.until || !opened.to.isConnected || !window.looprailLine) return;
    window.looprailLine.reveal(opened.to, true);
  }

  // ---- drawn again

  function touches(n) { return n.nodeType === 1 && (n.matches(MARKED + ', [data-hides]') || !!n.querySelector(MARKED + ', [data-hides]')); }

  document.addEventListener('looprail-notes', reopened);
  window.LooprailKit.ready(function () {
    var r = host();
    if (!r || !window.MutationObserver) return;
    new MutationObserver(function (list) {
      var again = list.some(function (m) {
        if (m.type === 'attributes') return true;
        return Array.prototype.some.call(m.addedNodes, touches) || Array.prototype.some.call(m.removedNodes, touches);
      });
      if (again) document.dispatchEvent(new Event('looprail-nodes'));
    }).observe(r, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-node', 'data-nodes', 'data-loop', 'data-hides'] });
  });

  // ?node=<loop path>, as the simple page's "See X on the Line" links here,
  // opens that node once the Line first draws it. Its key is the loop path
  // without the loop of each looprail step above it.
  var wanted = new URLSearchParams(location.search).get('node');
  function openWanted() {
    if (!wanted || !open(wanted.replace(/@\d+/g, ''), null)) return;
    wanted = null;
    document.removeEventListener('looprail-nodes', openWanted);
  }
  if (wanted) {
    document.addEventListener('looprail-nodes', openWanted);
    window.LooprailKit.ready(function () { setTimeout(openWanted); });
  }

  return { key: key, within: within, of: of, all: all, find: find, open: open };
})();
