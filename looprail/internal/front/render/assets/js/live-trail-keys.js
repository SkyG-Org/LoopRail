// live-trail-keys.js gives the trail of live-trail.js its keys and its
// search, on the Line view, through what looprailTrail gives every view.
// The keys are vim-like: / searches, n and N walk the matches, Esc clears
// the search and then the selection, j and k move the selection, gg and G
// go to the top and the bottom, o or Enter open the selected row's node,
// [ and ] move between episodes, za folds or opens one and t collapses or
// opens the panel. None acts while the focus is in a field or a dialog is
// open, a modal of window.looprailModal among them. The search box sits in the trail's head; a search asks the
// server's search for any record of the run, within the trail's scope,
// counts the matches, selects each hit in its episode, fetched around it
// when it is not on the page, and marks the matching text of every hit
// drawn. A line of the keys sits at the panel's foot on a desktop.
window.LooprailKit.ready(function () {
  'use strict';
  var T = window.looprailTrail, R = window.looprailRecords, P = window.looprailPanel, L = window.looprailLive;
  if (!T || !R || !P || !L) return;
  // PAGE matches are fetched at a time; a second key of gg or za counts
  // within TWICE ms of the first.
  var PAGE = 50, TWICE = 800;
  var box = null, input = null, said = null, foot = null, chord = { key: '', at: 0 };
  var Q = blank(), asked = 0;

  function blank() { return { q: '', sig: '', f: null, list: [], ids: new Set(), before: '', count: 0, capped: false, i: -1, busy: false, error: '' }; }
  function esc(s) { return window.LooprailKit.esc(s); }
  function phone() { return window.matchMedia('(max-width: 899px)').matches; }

  // ---- the box and the foot ----

  function build() {
    var slot = T.slot();
    if (box || !slot) return;
    box = document.createElement('div');
    box.className = 'tk-search';
    box.innerHTML = '<input type="search" class="tk-q" placeholder="/  search the records" aria-label="Search the records of the run" autocomplete="off" spellcheck="false">' +
      '<span class="tk-n" aria-live="polite"></span>';
    slot.appendChild(box);
    input = box.querySelector('.tk-q');
    said = box.querySelector('.tk-n');
    input.addEventListener('keydown', function (e) {
      if (e.key === 'Enter') { e.preventDefault(); confirm(); }
      else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); clear(); }
    });
    var lp = slot.closest('.lp'), body = lp && lp.querySelector('.lp-body');
    if (body) {
      body.tabIndex = -1;
      foot = document.createElement('div');
      foot.className = 'tk-keys';
      foot.textContent = '/ search · n N · Esc · j k · gg G · o open · [ ] episode · za fold · t';
      body.insertAdjacentElement('afterend', foot);
    }
  }

  function trailBody() { return box && box.closest('.lp').querySelector('.lp-body'); }
  function toTrail() { var b = trailBody(); if (b) b.focus({ preventScroll: true }); }

  function paint() {
    if (!said) return;
    var n = Q.capped ? 'at least ' + Q.count : String(Q.count), t = '';
    if (!Q.q) t = '';
    else if (Q.error) t = Q.error;
    else if (!Q.f || Q.busy && Q.i < 0) t = '…';
    else if (!Q.count) t = 'no match';
    else t = (Q.i < 0 ? '–' : Q.i + 1) + '/' + n;
    said.textContent = t;
    said.classList.toggle('is-bad', !!Q.error);
    said.title = Q.q && Q.count ? 'Match ' + (Q.i + 1) + ' of ' + n + ' in the run' : '';
  }

  // ---- the search ----

  // filter is what the search asks: the text, the trail's scope, and no
  // step records unless the view draws them.
  function filter(q) {
    var s = T.scope(), f = s ? R.search.filter(s, null) : {};
    f.q = q;
    if (!T.steps()) f.kind = '!step';
    return f;
  }
  function sig() { return T.scope() + '|' + T.steps(); }

  function confirm() {
    var q = input.value.trim();
    toTrail();
    if (!q) { clear(); return; }
    run(q);
  }

  // run searches anew for q, from the newest match.
  function run(q) {
    var mine = ++asked;
    unmark();
    Q = blank();
    Q.q = q; Q.sig = sig(); Q.f = filter(q); Q.busy = true;
    if (input.value.trim() !== q) input.value = q;
    paint();
    T.follow(false);
    R.search.page(Q.f, { limit: PAGE, count: 1 }).then(function (p) {
      if (mine !== asked) return;
      Q.busy = false;
      if (p.error) { Q.error = p.error; paint(); return; }
      take(p.records, false);
      Q.before = p.before; Q.count = p.count || 0; Q.capped = !!p.capped;
      if (Q.list.length) go(0); else paint();
    });
  }

  // take adds a page, newest first, after the matches held, or before
  // them for newer ones.
  function take(recs, newer) {
    recs.forEach(function (r) { Q.ids.add(R.id(r)); });
    Q.list = newer ? recs.concat(Q.list) : Q.list.concat(recs);
  }

  function go(i) {
    var mine = asked;
    Q.i = i;
    paint();
    var id = R.id(Q.list[i]);
    T.select(id).then(function () { if (mine === asked) { mark(); paint(); } });
  }

  // next walks the matches: n to older ones, fetched before the oldest
  // held, N to newer ones, fetched after the newest held, and around at
  // either end once every match is held.
  function next(dir) {
    if (!Q.q || Q.busy || !Q.list.length) return;
    var mine = asked;
    if (dir > 0) {
      if (Q.i + 1 < Q.list.length) { go(Q.i + 1); return; }
      if (!Q.before) { go(0); return; }
      Q.busy = true;
      R.search.page(Q.f, { limit: PAGE, before: Q.before }).then(function (p) {
        if (mine !== asked) return;
        Q.busy = false;
        if (p.error) { Q.error = p.error; paint(); return; }
        Q.before = p.before;
        take(p.records, false);
        if (Q.i + 1 < Q.list.length) go(Q.i + 1);
      });
      return;
    }
    if (Q.i > 0) { go(Q.i - 1); return; }
    Q.busy = true;
    R.search.page(Q.f, { limit: PAGE, after: R.id(Q.list[0]), count: 1 }).then(function (p) {
      if (mine !== asked) return;
      Q.busy = false;
      if (p.error) { Q.error = p.error; paint(); return; }
      if (p.count !== undefined) { Q.count = p.count; Q.capped = !!p.capped; }
      if (p.records.length) { take(p.records, true); go(p.records.length - 1); }
      else if (!Q.before) go(Q.list.length - 1);
      else paint();
    });
  }

  function clear() {
    asked++;
    unmark();
    Q = blank();
    if (input) input.value = '';
    paint();
    toTrail();
    T.bottom();
  }

  // ---- the marks ----

  function unmark() {
    var b = trailBody();
    if (!b) return;
    b.querySelectorAll('.tk-hits').forEach(function (x) { x.remove(); });
    b.querySelectorAll('mark.tk-m').forEach(function (m) { var p = m.parentNode; m.replaceWith(document.createTextNode(m.textContent)); p.normalize(); });
    b.querySelectorAll('.is-hit').forEach(function (x) { x.classList.remove('is-hit'); delete x.dataset.marked; });
  }

  // words marks every match of the text in the text nodes under el.
  function words(el, q) {
    var low = q.toLowerCase(), walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT), nodes = [], n;
    while ((n = walk.nextNode())) if (!n.parentNode.closest('mark, button, .tr-t') && n.nodeValue.toLowerCase().indexOf(low) >= 0) nodes.push(n);
    nodes.forEach(function (t) {
      var s = t.nodeValue, lo = s.toLowerCase(), frag = document.createDocumentFragment(), i = 0, j;
      while ((j = lo.indexOf(low, i)) >= 0) {
        frag.appendChild(document.createTextNode(s.slice(i, j)));
        var m = document.createElement('mark');
        m.className = 'tk-m';
        m.textContent = s.slice(j, j + q.length);
        frag.appendChild(m);
        i = j + q.length;
      }
      frag.appendChild(document.createTextNode(s.slice(i)));
      t.replaceWith(frag);
    });
  }

  // under is whether a hit of the step run key~loop lies in the episode
  // of the header h: its own, or that of a step inside it.
  function under(h, key, loop) {
    var k = h.dataset.key;
    if (key === k) return loop === +h.dataset.loop;
    return R.inside(key, k) && (key.slice(k.length).indexOf('/') >= 0 || loop === +h.dataset.loop);
  }

  // mark marks the hits drawn, and counts on each header the hits held
  // in its episode.
  function mark() {
    if (!Q.q || !Q.ids.size) return;
    var q = Q.q;
    T.rows().forEach(function (r) {
      if (!r.ids.some(function (id) { return Q.ids.has(id); })) return;
      if (r.el.dataset.marked === q) return;
      r.el.classList.add('is-hit');
      r.el.dataset.marked = q;
      words(r.el, q);
    });
    var b = trailBody(), runs = Q.list.map(function (r) { return { key: R.key(r), loop: r.loop || 0 }; });
    if (!b) return;
    b.querySelectorAll('[data-ep][data-key]').forEach(function (h) {
      var n = runs.filter(function (x) { return under(h, x.key, x.loop); }).length, tag = h.querySelector(':scope > .tk-hits');
      var text = n ? n + (n === 1 ? ' hit' : ' hits') : '';
      if (tag && tag.textContent === text) return;
      if (tag) tag.remove();
      if (!n) return;
      tag = document.createElement('span');
      tag.className = 'tk-hits';
      tag.textContent = text;
      h.insertBefore(tag, h.querySelector(':scope > .rl-st'));
    });
  }

  // ---- the keys ----

  // field is whether a key belongs where it was pressed: in a field, or in
  // an open dialog, a modal of window.looprailModal among them, which it
  // reads as each key comes, never as the script loads.
  function field(t) {
    if (window.looprailModal && window.looprailModal.openName()) return true;
    if (document.querySelector('.rl-ov:not([hidden]), #lrpick:not([hidden])')) return true;
    return t instanceof Element && !!t.closest('input, textarea, select, [contenteditable]:not([contenteditable="false"]), [aria-modal="true"]');
  }

  // control is whether Enter belongs to the element: a button, a link or
  // anything else focusable, but the trail's body.
  function control(t) {
    return t instanceof Element && !!t.closest('button, a[href], summary, [role="button"], [role="separator"], [tabindex]:not(.lp-body)');
  }

  function twice(k) {
    var now = Date.now(), was = chord.key === k && now - chord.at < TWICE;
    chord = was ? { key: '', at: 0 } : { key: k, at: now };
    return was;
  }

  function openPanel() {
    if (P.collapsed()) P.open();
    if (phone() && P.sheet() === 'peek') P.sheet('half');
  }

  function key(e) {
    if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || document.body.dataset.mode !== 'line' || !box || field(e.target)) return;
    var k = e.key, z = chord.key === 'z' && Date.now() - chord.at < TWICE;
    if (k === 't') { if (P.collapsed()) openPanel(); else P.collapse(); }
    else if (k === '/') { openPanel(); input.focus(); input.select(); }
    else if (P.collapsed()) return;
    else if (z && k === 'a') { chord = { key: '', at: 0 }; T.toggle(); }
    else if (k === 'z') { chord = { key: 'z', at: Date.now() }; }
    else if (k === 'n') next(1);
    else if (k === 'N') next(-1);
    else if (k === 'Escape') { if (Q.q || input.value) clear(); else if (T.selected()) T.unselect(); else return; }
    else if (k === 'j') T.step(1);
    else if (k === 'k') T.step(-1);
    else if (k === 'g') { if (twice('g')) { T.step(-Infinity); T.top(); } }
    else if (k === 'G') { T.step(Infinity); T.bottom(); }
    else if (k === 'o' || k === 'Enter' && !control(e.target)) T.open();
    else if (k === '[') T.move(-1);
    else if (k === ']') T.move(1);
    else return;
    e.preventDefault();
  }

  document.addEventListener('keydown', key);
  document.addEventListener('looprail-trail', function () {
    build();
    if (!Q.q) return;
    if (sig() !== Q.sig) { run(Q.q); return; }
    mark();
  });
});
