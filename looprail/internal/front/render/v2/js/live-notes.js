// live-notes.js hangs a margin note on each node drawn on the Line view of
// the live V2 page: a stop, an item row, a looprail item row, a nested stop,
// an open mini-stop (beside the detail it opened) and a fold. A note is the
// node's newest rows from looprailRecords: a call and its result on one
// line, a thought or a message as its growing last line, a failure's output
// as its first line. A parent rolls up the newest row from inside it, with
// its short path, and a fold the newest row of what it hides. A settled
// node shows the one summary line looprailRecords gives for its latest run.
// A drawn node with no rows on the page asks for its newest once it comes
// into view, so only drawn nodes cost anything.
//
// The notes sit in the margin right of the Line column, which narrows to
// 600-720 px for them, while the Line pane is 900 px wide or more, by its
// measured width, and under their nodes otherwise. A toggle in the Line's
// head turns them off and on, kept in localStorage; while they are on, the
// item rows hide their own last line. A note line opens its node with
// looprailNodes.open. Whether the notes are on or not, a node's shape
// pulses once per new record in it.
//
// A note (.ln-note) carries its node key and loop (data-note-key,
// data-note-loop), and each line (.ln-l) its row's first record id
// (data-record), its node key and loop (data-row-key, data-row-loop). Each
// note, an empty one (.is-empty) for a node with no rows, holds a ⟩
// (.ln-sc) with the key of the node's subtree (data-scope), which
// live-link.js gives its meaning. It dispatches looprail-notes on
// document, with { mode }, each time it drew the notes again, and
// looprail-note, with { key, loop, record, note, line }, after a click on
// a note line opened its node.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var L = window.looprailLive, R = window.looprailRecords, N = window.looprailNodes, M = window.looprailItems, line = window.looprailLine;
  var Kit = window.LooprailKit, root = /** @type {HTMLElement} */ (document.querySelector('.railhost .line'));
  if (!L || !R || !N || !M || !line || !Kit || !root) return;
  var E = Kit.esc, scroller = root.querySelector('.rl-scroll'), head = root.querySelector('.rl-hin'), body = root.querySelector('.rl-body');
  // The column runs CMIN to CMAX wide beside a note NMIN to NMAX wide,
  // NPREF if it can, GAP right of it, in a pane PAD in from each side.
  var CMIN = 600, CMAX = 720, NMIN = 240, NPREF = 300, NMAX = 440, GAP = 22, PAD = 16, WIDE = 900, KEY = 'looprail-notes';
  // A settled node's note is its summary; a node that runs, asks or failed
  // asks for its newest rows when it has none.
  var SETTLED = { passed: 1, skipped: 1 }, BUSY = { running: 1, asking: 1, failed: 1 };
  var on = stored() !== '0', mode = '', width = '', chars = 40, queued = false, keep = null, focused = null, observed = new Set();
  var reduced = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : { matches: false };

  function stored() { try { return localStorage.getItem(KEY); } catch (e) { return null; } }
  function store() { try { localStorage.setItem(KEY, on ? '1' : '0'); } catch (e) { /* the choice lasts until the page reloads */ } }
  function time(t) { var n = t ? Date.parse(t) : NaN; return isNaN(n) ? 0 : n; }
  function when(w) { return time(w.ended || w.began); }
  function shown(e) { return !e.closest('[hidden]'); }
  function keysOf(e) { return e.dataset.node !== undefined ? [e.dataset.node] : (e.dataset.nodes || e.dataset.hides || '').split(' ').filter(Boolean); }
  function stateOf(e) { var m = /(?:^|\s)st-([a-z]+)/.exec(e.className); return m ? m[1] : ''; }
  function short(parts) { return parts.length > 2 ? '…/' + parts.slice(-2).join('/') : parts.join('/'); }

  // ---- what a note says

  // loopOf is the run of the node a note stands for: the one its element
  // shows, else the latest of its step view.
  function loopOf(el, k) {
    if (el.dataset.loop) return +el.dataset.loop;
    var v = k && L.step(k.replace(/\[\d+\]$/, ''));
    return v ? M.loop(M.record(v, null)) || v.loops || 1 : 1;
  }

  function lastLine(t) { var ls = String(t || '').replace(/\s+$/, '').split('\n'); return ls[ls.length - 1]; }
  function firstLine(t) { return String(t || '').replace(/^\s+/, '').split('\n')[0]; }
  // tail keeps the end of a line that grows: the newest words show.
  function tail(t, n) { var c = Array.from(t); return c.length > n ? '…' + c.slice(c.length - n + 1).join('') : t; }
  function took(w) {
    var ms = time(w.ended) - time(w.began);
    if (!(ms >= 100)) return '';
    return ms < 10000 ? (ms / 1000).toFixed(1) + 's' : L.elapsed(w.began, w.ended);
  }

  var TAGS = { shell: '$', agent: 'tool', api: 'api', mcp: 'mcp' };

  // said is how a row reads on a note: a tag, its text, how it ended, and
  // what opens it.
  function said(w) {
    if (w.kind === 'thought' || w.kind === 'message') {
      var t = tail(lastLine(w.text), chars);
      return { tag: w.kind === 'thought' ? 'think' : 'says', text: w.kind === 'thought' ? '“' + t : t, cls: w.kind === 'thought' ? 'is-think' : '', what: 'stream' };
    }
    if (w.kind === 'output') return { tag: 'out', text: firstLine((w.lines || [w.text]).filter(function (l) { return l.trim(); })[0] || ''), cls: 'is-bad', what: 'failure' };
    if (w.kind === 'file') return { tag: 'file', text: firstLine(w.text), what: 'files', file: firstLine(w.text) };
    if (w.kind === 'call') {
      var end = w.end ? (w.failed ? '✗ ' + tail(firstLine(w.end.text), 24) : '✓' + (took(w) ? ' ' + took(w) : '')) : '⋯';
      return { tag: TAGS[w.source] || w.source, text: firstLine(w.text), end: end, endCls: w.end ? (w.failed ? 'bad' : 'ok') : '', cls: w.failed ? 'is-failed' : '', what: w.failed ? 'failure' : 'stream' };
    }
    if (w.kind === 'result') return { tag: TAGS[w.source] || w.source, text: firstLine(w.text), cls: w.failed ? 'is-bad' : '', what: w.failed ? 'failure' : 'stream' };
    return { tag: w.kind || w.source, text: firstLine(w.text), what: 'stream' };
  }

  // newest is the rows of the node keys ks to show, oldest first, at most
  // max: their own, and the newest row from inside each, with its path
  // below base.
  function newest(ks, base, max) {
    var out = [];
    ks.forEach(function (k) {
      R.rows(k).forEach(function (w) { out.push({ w: w, path: base !== k ? short(R.crumbs(w.key, base)) : '' }); });
      var up = R.latest(k);
      if (up) out.push({ w: up.row, path: short(R.crumbs(up.row.key, base)) });
    });
    var seen = new Set();
    out = out.filter(function (x) { if (seen.has(x.w)) return false; seen.add(x.w); return true; });
    out.sort(function (a, b) { return when(a.w) - when(b.w); });
    return out.slice(-max);
  }

  // content is what the note of the node n shows: the summary line of a
  // settled node, else its newest rows.
  function content(n) {
    if (n.key && !n.fold && SETTLED[stateOf(n.el)]) {
      var s = R.summary(n.key, n.loop);
      if (s) return [{ sum: s }];
    }
    // A fold's paths start below its step, a stop's for several
    // executions at the top.
    return newest(n.keys, n.fold ? R.parent(n.keys[0]) || '' : n.key || '', n.max);
  }

  function lineHTML(x, age) {
    if (x.sum) {
      return '<button type="button" class="ln-l is-sum" data-row-key="' + E(x.key) + '" data-row-loop="' + x.loop + '" title="' + E(x.sum) + '">' +
        '<span class="ln-tg">∑</span><span class="ln-tx">' + E(x.sum) + '</span></button>';
    }
    var w = x.w, s = said(w);
    return '<button type="button" class="ln-l o' + age + (s.cls ? ' ' + s.cls : '') + '" data-record="' + E(w.id) + '" data-row-key="' + E(w.key) + '" data-row-loop="' + w.loop + '"' +
      ' data-what="' + s.what + '"' + (s.file ? ' data-file="' + E(s.file) + '"' : '') + ' title="' + E((x.path ? x.path + ': ' : '') + String(w.text).slice(0, 300)) + '">' +
      '<span class="ln-tg">' + E(s.tag) + '</span><span class="ln-tx">' + (x.path ? '<span class="ln-path">' + E(x.path) + '</span>' : '') + E(s.text) + '</span>' +
      (s.end ? '<span class="ln-end' + (s.endCls ? ' is-' + s.endCls : '') + '">' + E(s.end) + '</span>' : '') + '</button>';
  }

  // scopeHTML is the ⟩ of the note of the node keys ks: the nearest key
  // whose subtree holds them all.
  function scopeHTML(ks) {
    var k = ks[0];
    while (k && !ks.every(function (x) { return N.within(k, x); })) k = R.parent(k);
    if (!k) return '';
    return '<button type="button" class="ln-sc" data-scope="' + E(k) + '" title="Show only this in the trail" aria-label="Show only ' + E(k) + ' in the trail">⟩</button>';
  }

  // ---- the nodes and their notes

  function node(el, host, max, at, fold) {
    var ks = keysOf(el);
    if (!ks.length || !host) return null;
    var k = ks.length === 1 && !fold ? ks[0] : null;
    return { el: el, host: host, keys: ks, key: k, loop: loopOf(el, k || ks[0]), max: max, at: at, fold: !!fold };
  }

  // nodes is every node drawn, with where its note goes.
  function nodes() {
    var out = [];
    function each(sel, fn) { Array.prototype.forEach.call(root.querySelectorAll(sel), function (e) { if (shown(e)) { var n = fn(e); if (n) out.push(n); } }); }
    each('.rl-item[data-node], .rl-item[data-nodes]', function (e) { var tx = e.querySelector(':scope > .rl-row > .rl-tx'); return node(e, tx, 3, tx && tx.querySelector(':scope > .rl-acts')); });
    each('.rl-r[data-node]', function (e) { return node(e, e, e.classList.contains('is-rail') ? 2 : 1, null); });
    each('.rl-ns[data-node]', function (e) { return node(e, e, 1, null); });
    each('.rl-fold[data-hides]', function (e) { return node(e, e, 1, null, true); });
    var panels = Array.prototype.filter.call(root.querySelectorAll('.rl-r-more[data-in-node]'), function (p) { return p.querySelector(':scope > .rl-r-of'); });
    each('.rl-ms.is-open[data-node]', function (e) {
      var row = e.closest('.rl-r'), p = panels.filter(function (p) { return p.dataset.inNode === e.dataset.node && row && row.parentNode === p.parentNode; })[0];
      return p ? node(e, p, 2, p.querySelector(':scope > .rl-r-of').nextSibling) : null;
    });
    return out;
  }

  // hang puts each node's note in place, changing only those that changed,
  // and keeps the reader's place and focus.
  function hang() {
    queued = false;
    var drawn = new Set(), changed = false, list = on ? nodes() : [], anchor = mode === 'under' ? anchorOf() : null;
    list.forEach(function (n) {
      var c = content(n);
      watch(n);
      c.forEach(function (x) { if (x.sum) { x.key = n.key; x.loop = n.loop; } });
      var html = scopeHTML(n.keys) + c.map(function (x, i) { return lineHTML(x, c.length - 1 - i); }).join(''), sig = mode + '|' + html;
      var note = n.host.querySelector(':scope > .ln-note');
      if (!note) {
        note = document.createElement('div');
        note.className = 'ln-note';
        n.host.insertBefore(note, n.at && n.at.parentNode === n.host ? n.at : null);
        changed = true;
      }
      note.classList.toggle('is-empty', !c.length);
      note.dataset.noteKey = n.key || n.keys.join(' ');
      note.dataset.noteLoop = n.loop;
      if (note.dataset.sig !== sig) { note.innerHTML = html; note.dataset.sig = sig; changed = true; }
      drawn.add(note);
    });
    Array.prototype.forEach.call(root.querySelectorAll('.ln-note'), function (e) { if (!drawn.has(e)) { e.remove(); changed = true; } });
    forget();
    if (!changed) return;
    place();
    if (mode === 'under') { line.draw(); if (anchor) settle(anchor); }
    refocus();
    document.dispatchEvent(new CustomEvent('looprail-notes', { detail: { mode: mode } }));
  }

  function queue() {
    if (queued) return;
    queued = true;
    requestAnimationFrame(hang);
  }

  // anchorOf is the first node at the top of the Line and where it is, so
  // notes put in above it leave it in its place.
  function anchorOf() {
    var top = scroller.getBoundingClientRect().top;
    var e = Array.prototype.filter.call(root.querySelectorAll('.rl-item[data-node] > .rl-row, .rl-r[data-node], .rl-ns[data-node]'), function (x) { var r = x.getBoundingClientRect(); return r.height && r.bottom > top; })[0];
    return e ? { el: e, y: e.getBoundingClientRect().top } : null;
  }
  function settle(a) {
    if (!a.el.isConnected || !scroller.scrollTop) return;
    var dy = a.el.getBoundingClientRect().top - a.y;
    if (Math.abs(dy) >= 1) scroller.scrollTop += dy;
  }

  // focus: a note line the reader focused gets the focus back once a
  // repaint drew it again.
  function refocus() {
    if (!focused || (document.activeElement && document.activeElement !== document.body)) return;
    var to = Array.prototype.filter.call(root.querySelectorAll('.ln-l'), function (b) {
      return b.closest('.ln-note').dataset.noteKey === focused.note && (b.dataset.record || '') === focused.record;
    })[0];
    if (to) to.focus({ preventScroll: true });
  }
  root.addEventListener('focusin', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = /** @type {HTMLElement} */ (t.closest && t.closest('.ln-l'));
    focused = b ? { note: /** @type {HTMLElement} */ (b.closest('.ln-note')).dataset.noteKey, record: b.dataset.record || '' } : null;
  });

  // ---- asking for what a node in view lacks

  var seeing = window.IntersectionObserver ? new IntersectionObserver(function (es) {
    es.forEach(function (x) {
      if (!x.isIntersecting) return;
      var e = x.target, ks = keysOf(e);
      seeing.unobserve(e);
      observed.delete(e);
      if (!BUSY[stateOf(e)]) return;
      ks.forEach(function (k) { if (!R.rows(k).length && !R.latest(k)) R.ask(k); });
    });
  }, { root: scroller }) : null;

  function watch(n) {
    if (!seeing || n.fold || observed.has(n.el) || !BUSY[stateOf(n.el)]) return;
    if (n.keys.every(function (k) { return R.rows(k).length || R.latest(k); })) return;
    observed.add(n.el);
    seeing.observe(n.el);
  }
  function forget() {
    observed.forEach(function (e) { if (!e.isConnected) { seeing.unobserve(e); observed.delete(e); } });
  }

  // ---- where the notes go

  function layout() {
    var w = root.clientWidth, room = w - 2 * PAD - GAP, margin = on && w >= WIDE && window.innerWidth >= WIDE && room - CMIN >= NMIN;
    var next = on ? (margin ? 'margin' : 'under') : 'off', cw = 0, nw = 0, cl = 0;
    if (margin) {
      cw = Math.max(CMIN, Math.min(CMAX, room - NPREF));
      nw = Math.min(NMAX, room - cw);
      cl = PAD + Math.max(0, Math.floor((room - cw - nw) / 2));
      chars = Math.max(20, Math.floor((nw - 64) / 7));
    } else chars = Math.max(24, Math.floor((Math.min(w, CMAX) - 150) / 7));
    root.classList.toggle('ln-on', on);
    root.classList.toggle('ln-margin', next === 'margin');
    root.classList.toggle('ln-under', next === 'under');
    var size = next + ' ' + cw + ' ' + nw + ' ' + cl;
    if (size !== width) {
      // A new column width draws the Line's rows anew, which scrolls it to
      // the top: the reader's place comes back once it is drawn.
      if (scroller.scrollTop) keep = { top: scroller.scrollTop, until: Date.now() + 1000 };
      root.style.setProperty('--ln-cw', cw + 'px');
      root.style.setProperty('--ln-nw', nw + 'px');
      root.style.setProperty('--ln-cl', cl + 'px');
      width = size;
    }
    if (next !== mode) { mode = next; Array.prototype.forEach.call(root.querySelectorAll('.ln-note'), function (e) { delete e.dataset.sig; }); }
    hang();
    place();
  }

  // place sets each note in the margin right of the column.
  function place() {
    var ns = Array.prototype.slice.call(root.querySelectorAll('.ln-note'));
    if (mode !== 'margin') { ns.forEach(function (n) { n.style.left = ''; }); return; }
    var right = body.getBoundingClientRect().right;
    ns.map(function (n) { var p = n.offsetParent; return p ? p.getBoundingClientRect().left : null; })
      .forEach(function (x, i) { if (x !== null) ns[i].style.left = Math.round(right - x + GAP) + 'px'; });
  }

  // ---- the toggle

  var toggle = document.createElement('button');
  toggle.type = 'button';
  toggle.className = 'btn ln-toggle';
  toggle.title = 'Each node\'s newest records beside it';
  function paintToggle() {
    toggle.setAttribute('aria-pressed', String(on));
    toggle.textContent = on ? 'Notes on' : 'Notes off';
  }
  paintToggle();
  if (head) { head.prepend(toggle); root.classList.add('ln-has'); }
  toggle.addEventListener('click', function () {
    on = !on;
    store();
    paintToggle();
    layout();
    line.draw();
  });

  // ---- a click on a note line opens its node

  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = /** @type {HTMLElement} */ (t.closest && t.closest('.railhost .line .ln-l'));
    if (!b) return;
    e.stopPropagation();
    e.preventDefault();
    var note = /** @type {HTMLElement} */ (b.closest('.ln-note')), k = b.dataset.rowKey, loop = +b.dataset.rowLoop || null, what = b.dataset.what || 'detail';
    if (!N.open(k, loop, what, b.dataset.file) && note.dataset.noteKey !== k) N.open(note.dataset.noteKey, +note.dataset.noteLoop || null, 'detail');
    document.dispatchEvent(new CustomEvent('looprail-note', { detail: { key: k, loop: loop, record: b.dataset.record || '', note: note, line: b } }));
  }, true);

  // ---- the pulse

  var pings = new Set(), pinging = false;
  function ping() {
    pinging = false;
    var ks = Array.from(pings);
    pings.clear();
    if (!ks.length) return;
    var hit = new Set();
    Array.prototype.forEach.call(root.querySelectorAll('[data-node], [data-nodes], .rl-fold[data-hides]'), function (e) {
      if (!shown(e)) return;
      var mine = keysOf(e);
      if (ks.some(function (k) { return mine.some(function (m) { return m === k || R.inside(k, m); }); })) hit.add(e);
    });
    hit.forEach(function (e) {
      e.dataset.ping = (+e.dataset.ping || 0) + 1;
      if (reduced.matches) return;
      e.classList.remove('ln-ping');
      void e.offsetWidth;
      e.classList.add('ln-ping');
    });
  }
  root.addEventListener('animationend', function (e) {
    if (/^ln-ping/.test(e.animationName)) { var n = /** @type {HTMLElement} */ (e.target).closest('.ln-ping'); if (n) n.classList.remove('ln-ping'); }
  });
  L.onRecord(function (r) {
    if (r.source === 'looprail' && r.kind === 'step') return;
    pings.add(R.key(r));
    if (!pinging) { pinging = true; requestAnimationFrame(ping); }
  });

  // ---- when to draw them again

  R.onChange(queue);
  document.addEventListener('looprail-nodes', function () { hang(); });
  document.addEventListener('looprail-update', queue);
  document.addEventListener('looprail-line-drawn', function () {
    queue();
    if (keep && Date.now() < keep.until) {
      var k = keep;
      keep = null;
      setTimeout(function () { scroller.scrollTop = k.top; }, 0);
    }
  });
  document.addEventListener('looprail-panel', layout);
  window.addEventListener('resize', layout);
  if (window.ResizeObserver) new ResizeObserver(function () { requestAnimationFrame(layout); }).observe(root);
  layout();
});
