// live-notes.js hangs a margin note on each node drawn on the Line view of
// the live page: a stop, an item row, a looprail item row, a nested stop
// and a fold. A note is the
// node's newest rows from looprailRecords: a call and its result on one
// line, a thought or a message as its growing last line, a failure's output
// as its first line. A parent rolls up the newest row from inside it, with
// its short path, and a fold the newest row of what it hides. A settled
// node shows the one summary line looprailRecords gives for its latest run.
// A drawn node with no rows on the page asks for its newest once it comes
// into view, so only drawn nodes cost anything.
//
// A stop has a note of up to 3 lines, and a stop in a lane of a split, a
// line of its own, up to 2, so it never reaches the note of the lane
// below. The notes sit in the margin right of the Line column, which narrows to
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
window.LooprailKit.ready(function () {
  'use strict';
  var L = window.looprailLive, R = window.looprailRecords, N = window.looprailNodes, M = window.looprailItems, line = window.looprailLine, X = window.looprailNotesModel;
  var Kit = window.LooprailKit, root = /** @type {HTMLElement} */ (document.querySelector('.railhost .line'));
  if (!L || !R || !N || !M || !line || !X || !Kit || !root) return;
  var scroller = root.querySelector('.rl-scroll'), head = root.querySelector('.rl-hin'), body = root.querySelector('.rl-body');
  // A node that runs, asks or failed asks for its newest rows when it has
  // none.
  var BUSY = { running: 1, asking: 1, failed: 1 };
  var on = X.readToggle(storageOf()), mode = '', width = '', chars = 40, queued = false, keep = null, focused = null, observed = new Set();
  var reduced = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : { matches: false };

  // A page that refuses its storage keeps the choice until it reloads.
  function storageOf() { try { return localStorage; } catch (e) { return { getItem: function () { return null; }, setItem: function () { /* refused */ } }; } }
  function store() { X.writeToggle(storageOf(), on); }
  function shown(e) { return !e.closest('[hidden]'); }
  function keysOf(e) { return e.dataset.node !== undefined ? [e.dataset.node] : (e.dataset.nodes || e.dataset.hides || '').split(' ').filter(Boolean); }
  function stateOf(e) { var m = /(?:^|\s)st-([a-z]+)/.exec(e.className); return m ? m[1] : ''; }

  // ---- what a note says

  // loopOf is the run of the node a note stands for: the one its element
  // shows, else the latest of its step view.
  function loopOf(el, k) {
    if (el.dataset.loop) return +el.dataset.loop;
    var v = k && L.step(k.replace(/\[\d+\]$/, ''));
    return v ? M.loop(M.record(v, null)) || v.loops || 1 : 1;
  }

  // T is how a note reads, from the data layer.
  var T = X.forData({
    rows: function (k) { return R.rows(k); }, latest: function (k) { return R.latest(k); }, crumbs: function (k, base) { return R.crumbs(k, base); },
    parent: function (k) { return R.parent(k); }, summary: function (k, loop) { return R.summary(k, loop); }, within: function (k, o) { return N.within(k, o); },
    short: Kit.short, esc: Kit.esc, elapsed: function (a, b) { return L.elapsed(a, b); }
  });

  // ---- the nodes and their notes

  function node(el, host, max, at, fold) {
    var ks = keysOf(el);
    if (!ks.length || !host) return null;
    var k = ks.length === 1 && !fold ? ks[0] : null;
    return { el: el, host: host, keys: ks, key: k, loop: loopOf(el, k || ks[0]), max: max, at: at, fold: !!fold, state: stateOf(el) };
  }

  // nodes is every node drawn, with where its note goes.
  function nodes() {
    var out = [];
    function each(sel, fn) { Array.prototype.forEach.call(root.querySelectorAll(sel), function (e) { if (shown(e)) { var n = fn(e); if (n) out.push(n); } }); }
    each('.rl-item[data-node], .rl-item[data-nodes]', function (e) {
      var tx = e.querySelector(':scope > .rl-row > .rl-tx');
      return node(e, tx, e.parentElement.classList.contains('rl-lane') ? 2 : 3, tx && tx.querySelector(':scope > .rl-acts'));
    });
    each('.rl-r[data-node]', function (e) { return node(e, e, e.classList.contains('is-rail') ? 2 : 1, null); });
    each('.rl-ns[data-node]', function (e) { return node(e, e, 1, null); });
    each('.rl-fold[data-hides]', function (e) { return node(e, e, 1, null, true); });
    return out;
  }

  // hang puts each node's note in place, changing only those that changed,
  // and keeps the reader's place and focus.
  function hang() {
    queued = false;
    var drawn = new Set(), changed = false, list = on ? nodes() : [], anchor = mode === 'under' ? anchorOf() : null;
    list.forEach(function (n) {
      var c = T.content(n);
      watch(n);
      c.forEach(function (x) { if (x.sum) { x.key = n.key; x.loop = n.loop; } });
      var html = T.scopeHTML(n.keys) + c.map(function (x, i) { return T.lineHTML(x, c.length - 1 - i, chars); }).join(''), sig = mode + '|' + html;
      var note = n.host.querySelector(':scope > .ln-note');
      if (!note) {
        note = document.createElement('div');
        note.className = 'ln-note';
        note.dataset.el = 'margin-notes';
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
    var lay = X.layoutFor(root.clientWidth, window.innerWidth, on), next = lay.mode, cw = lay.cw, nw = lay.nw, cl = lay.cl;
    chars = lay.chars;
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
      .forEach(function (x, i) { if (x !== null) ns[i].style.left = Math.round(right - x + X.GAP) + 'px'; });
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
