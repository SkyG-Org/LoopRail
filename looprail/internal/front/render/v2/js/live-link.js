// live-link.js links the two views of a run's log records on the live V2
// page: the margin notes beside the nodes of the Line (live-notes.js) and
// the trail in the panel (live-trail.js), in whichever view draws it.
//
// - A click on a note line opens its node on the Line, as live-notes.js
//   does, and selects its record in the trail, which fetches and opens the
//   episode that holds it; a summary line selects its episode's header.
//   The note lines of the trail's selection stay marked (lk-sel). On a
//   phone the tap leaves the sheet as it was and sets its peek bar to the
//   episode, until the sheet moves, when the trail scrolls to the
//   selection again.
// - The ⟩ of a note scopes the trail to its node's subtree.
// - A mouse over an episode's header or row rings its node on the Line, or
//   the nearest drawn node that holds it, and lights its note, and a row
//   its note lines; one over a node or a note lights its note and its
//   episode, and one over a note line its record's row too (lk-ring,
//   lk-on). A touch lights nothing. The lights go on again after each
//   repaint of either side.
//
// It reaches the trail only through looprailTrail and the marks every view
// puts on its headers and rows: data-key, data-loop, data-id, data-ep.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var T = window.looprailTrail, N = window.looprailNodes, P = window.looprailPanel;
  var root = document.querySelector('.railhost .line');
  if (!T || !N || !P || !root) return;
  var phone = window.matchMedia('(max-width: 899px)');
  // hover is what the mouse is over, sel the selection the note lines
  // mark, seen the trail's selection last told, pin what the peek bar says.
  var hover = null, told = '', sel = null, seen = '', pin = null, lit = false;

  function each(list, fn) { Array.prototype.forEach.call(list, fn); }
  function num(v) { return v === undefined || v === '' ? null : +v; }
  function body() { return document.querySelector('.railhost .lp-body'); }
  function above(k) {
    var out = [];
    for (var i = k.length - 1; i > 0; i--) if (k[i] === '/' || k[i] === '[') out.push(k.slice(0, i));
    return out;
  }
  function runs(e, loop) { return loop === null || !e.dataset.loop || +e.dataset.loop === loop; }
  function on(e, cls) { e.classList.add(cls); lit = true; }

  // ---- what the mouse is over

  // at is what the element t stands for: the node keys, the loop and the
  // record of a trail header or row, a note line, a note or a node.
  function at(t) {
    if (!t || !t.closest) return null;
    var b = body(), x;
    if (b && b.contains(t)) {
      x = t.closest('[data-key]');
      if (!x || !b.contains(x)) return null;
      return { trail: true, keys: [x.dataset.key], loop: num(x.dataset.loop), record: x.dataset.ep || x.dataset.back ? '' : x.dataset.id || '' };
    }
    if (!root.contains(t)) return null;
    if ((x = t.closest('.ln-l'))) return { keys: [x.dataset.rowKey], loop: num(x.dataset.rowLoop), record: x.dataset.record || '', note: x.closest('.ln-note') };
    if ((x = t.closest('.ln-note'))) return { keys: x.dataset.noteKey.split(' '), loop: num(x.dataset.noteLoop), record: '', note: x };
    var n = N.of(t), f = t.closest('.rl-fold[data-hides]');
    if (f && (!n || n.el.contains(f))) return { keys: f.dataset.hides.split(' '), loop: num(f.dataset.loop), record: '' };
    return n ? { keys: n.keys, loop: n.loop, record: '' } : null;
  }

  function point(h) {
    var now = h ? [h.trail ? 't' : 'l', h.keys.join(' '), h.loop, h.record].join('|') : '';
    if (now === told) return;
    told = now;
    hover = h;
    paint();
  }

  // ---- the lights

  // notes are the notes of the node k, else of the nearest node above it
  // that has one.
  function notes(k) {
    var all = root.querySelectorAll('.ln-note[data-note-key]');
    var ks = [k].concat(above(k));
    for (var i = 0; i < ks.length; i++) {
      var hit = Array.prototype.filter.call(all, function (n) { return n.dataset.noteKey.split(' ').indexOf(ks[i]) >= 0; });
      if (hit.length) return hit;
    }
    return [];
  }

  function lines(match) { each(root.querySelectorAll('.ln-l'), function (l) { if (match(l)) on(l, 'lk-on'); }); }

  // onLine rings the node of a trail header or row, lights its note, and
  // a row's note lines.
  function onLine(h) {
    var k = h.keys[0], el = N.find(k, h.loop) || N.find(k, null);
    if (el) on(el, 'lk-ring');
    notes(k).forEach(function (n) { on(n, 'lk-on'); });
    if (h.record) lines(function (l) { return l.dataset.record === h.record; });
  }

  // onTrail lights the episodes of a node, a note or a note line, and a
  // note line's row; a view without headers lights the node's rows.
  function onTrail(h) {
    var b = body();
    var ks = h.keys.join(' ');
    each(root.querySelectorAll('.ln-note[data-note-key]'), function (n) { if (n === h.note || !h.note && n.dataset.noteKey === ks) on(n, 'lk-on'); });
    if (!b) return;
    var heads = b.querySelectorAll('[data-ep]');
    each(heads.length ? heads : b.querySelectorAll('[data-key][data-id]'), function (e) {
      if (h.keys.indexOf(e.dataset.key) >= 0 && runs(e, h.loop)) on(e, 'lk-on');
    });
    if (h.record) each(b.querySelectorAll('[data-id]'), function (e) { if (e.dataset.id === h.record) on(e, 'lk-on'); });
  }

  // paint puts the lights and the marks on again, after a repaint of
  // either side dropped them.
  function paint() {
    if (lit) {
      lit = false;
      each(document.querySelectorAll('.lk-on, .lk-ring, .lk-sel'), function (e) { e.classList.remove('lk-on', 'lk-ring', 'lk-sel'); });
    }
    if (hover) { if (hover.trail) onLine(hover); else onTrail(hover); }
    if (sel) mark();
  }

  // mark marks the note line of the selection: its record's, else, once
  // the node settled into a summary line, that line.
  function mark() {
    var ls = root.querySelectorAll('.ln-l'), hit = false;
    if (sel.record) each(ls, function (l) { if (l.dataset.record === sel.record) { on(l, 'lk-sel'); hit = true; } });
    if (hit) return;
    each(ls, function (l) {
      var d = l.dataset;
      if (l.classList.contains('is-sum') && d.rowKey === sel.key && +d.rowLoop === sel.loop) on(l, 'lk-sel');
    });
  }

  // ---- the selection

  // heard takes the trail's selection, once it changed, as the one the
  // note lines mark.
  function heard() {
    var s = T.selected(), id = s ? s.id : '';
    if (id === seen) return;
    seen = id;
    if (!s) return;
    sel = { record: s.header ? '' : s.id, key: s.key, loop: s.loop };
    if (pin && id !== pin.record && id !== pin.ep) pin = null;
  }

  function find(d) {
    var ep = d.key + '~' + d.loop;
    var got = d.record ? T.select(d.record).then(function (ok) { return ok || T.reveal(ep); }) : Promise.resolve(T.reveal(ep));
    return got.catch(function () { return false; });
  }

  // peek sets the phone's peek bar to the episode pinned, as the trail
  // says the one that runs.
  function peek() {
    var m = pin && T.model(), e = m && m.byId && m.byId.get(pin.ep), bar = document.querySelector('.railhost .lp-peek-t');
    if (!e || !bar || (pin.el && bar.contains(pin.el))) return;
    var names = [];
    for (var x = e; x; x = x.parent) names.unshift(x.title);
    var span = document.createElement('span');
    span.className = 'tr-peek st-' + e.state;
    span.innerHTML = T.shape(e.kind, 22) + '<span class="tr-peek-t">' + T.esc(names.join(' ▸ ') + (pin.text ? ' · ' + pin.text : '')) + '</span>';
    pin.el = span;
    P.peek(span);
  }

  document.addEventListener('looprail-note', function (ev) {
    var d = ev.detail, tx = d.line && d.line.querySelector('.ln-tx');
    sel = { record: d.record, key: d.key, loop: d.loop };
    paint();
    pin = phone.matches ? { ep: d.key + '~' + d.loop, record: d.record, text: tx ? tx.textContent.slice(0, 60) : '', sheet: P.sheet() } : null;
    find(d).then(function () { heard(); paint(); peek(); });
  });

  // The sheet moved: the trail shows the selection a tap pinned.
  document.addEventListener('looprail-panel', function (ev) {
    if (!pin || !ev.detail || ev.detail.sheet === pin.sheet) return;
    var d = { key: pin.ep.replace(/~\d+$/, ''), loop: +pin.ep.replace(/^.*~/, ''), record: pin.record };
    pin = null;
    if (ev.detail.sheet !== 'peek') find(d);
  });

  // ---- the ⟩

  document.addEventListener('click', function (ev) {
    var t = /** @type {HTMLElement} */ (ev.target), b = /** @type {HTMLElement} */ (t.closest && t.closest('.railhost .line .ln-sc'));
    if (!b) return;
    ev.stopPropagation();
    ev.preventDefault();
    if (P.collapsed()) P.open();
    T.scope(b.dataset.scope);
  }, true);

  // ---- when

  document.addEventListener('pointerover', function (ev) { if (ev.pointerType !== 'touch') point(at(ev.target)); });
  document.addEventListener('pointerout', function (ev) { if (!ev.relatedTarget && ev.pointerType !== 'touch') point(null); });
  document.addEventListener('looprail-trail', function () { heard(); paint(); peek(); });
  ['looprail-notes', 'looprail-nodes', 'looprail-line-drawn', 'looprail-update'].forEach(function (name) { document.addEventListener(name, paint); });
});
