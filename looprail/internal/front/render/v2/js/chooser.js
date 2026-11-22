// The looprail chooser: in a folder's page, the looprail's name in the
// header opens a sheet that lists every looprail, with a search box. While
// searching, names that match come first, then descriptions that match,
// then looprails whose steps or briefs match.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var sheet = document.getElementById('lrpick');
  if (!sheet || !window.LooprailKit) return;
  var E = window.LooprailKit.esc, list = sheet.querySelector('.lrpick-list'), q = /** @type {HTMLInputElement} */ (sheet.querySelector('.lrpick-q')), opener = null;
  function txt(el) { return el ? el.textContent.replace(/\s+/g, ' ').trim() : ''; }

  // stepsText is what a looprail's steps say: their names, descriptions
  // and briefs, as the outline filter searches them.
  function stepsText(id) {
    var view = Array.prototype.filter.call(document.querySelectorAll('.view[data-view]'), function (v) { return v.dataset.view === id; })[0];
    if (!view) return '';
    var parts = Array.prototype.map.call(view.querySelectorAll('.tree li[data-text]'), function (li) { return li.dataset.text; });
    Array.prototype.forEach.call(view.querySelectorAll('.cards .brieftext'), function (b) { parts.push(b.textContent.toLowerCase()); });
    return parts.join('\n');
  }

  var items = Array.prototype.map.call(document.querySelectorAll('#index a.wf'), function (a) {
    var by = [], id = a.getAttribute('href').slice(1).split('~')[0];
    Array.prototype.forEach.call(a.querySelectorAll('.wfrunby code'), function (c) { var t = txt(c); if (by.indexOf(t) < 0) by.push(t); });
    return { id: id, name: txt(a.querySelector('.wfname')), sum: txt(a.querySelector('.wfdesc')), steps: txt(a.querySelector('.counts .total')), by: by, text: null };
  });

  function rank(it, f) {
    var n = it.name.toLowerCase();
    if (n.indexOf(f) === 0) return 0;
    if (n.indexOf(f) > 0) return 1;
    if (it.sum.toLowerCase().indexOf(f) >= 0) return 2;
    if (it.text === null) it.text = stepsText(it.id);
    return it.text.indexOf(f) >= 0 ? 3 : -1;
  }

  function row(it, here) {
    return '<a class="lrpick-row' + (here ? ' is-here' : '') + '" href="#' + encodeURIComponent(it.id) + '~line"' + (here ? ' aria-current="page"' : '') + '>' +
      '<span class="lrpick-l1"><span class="lrpick-name">' + E(it.name) + '</span>' + (here ? '<span class="lrpick-here">showing</span>' : '') + '<span class="lrpick-n">' + E(it.steps) + '</span></span>' +
      (it.sum ? '<span class="lrpick-sum">' + E(it.sum) + '</span>' : '') +
      (it.by.length ? '<span class="lrpick-by">Used by ' + it.by.map(function (b) { return '<b>' + E(b) + '</b>'; }).join(', ') + '</span>' : '') + '</a>';
  }

  function show() {
    var f = q.value.trim().toLowerCase(), here = document.body.dataset.lr, h;
    var rows = function (a) { return a.map(function (it) { return row(it, it.id === here); }).join(''); };
    if (f) {
      var hits = items.map(function (it) { return { it: it, r: rank(it, f) }; }).filter(function (x) { return x.r >= 0; })
        .sort(function (x, y) { return x.r - y.r || x.it.name.localeCompare(y.it.name); }).map(function (x) { return x.it; });
      h = hits.length ? rows(hits) : '<p class="lrpick-none">No looprail matches.</p>';
    } else {
      var top = items.filter(function (it) { return !it.by.length; }), used = items.filter(function (it) { return it.by.length; });
      h = '<a class="lrpick-row lrpick-home" href="#index">‹ All looprails, as cards</a>';
      if (top.length) h += '<h3>Top level</h3>' + rows(top);
      if (used.length) h += '<h3>Used inside other looprails</h3>' + rows(used);
    }
    list.innerHTML = h;
  }

  function open(from) {
    opener = from || null;
    q.value = '';
    show();
    sheet.hidden = false;
    list.scrollTop = 0;
    var here = list.querySelector('.is-here');
    if (here) here.scrollIntoView({ block: 'nearest' });
    if (window.matchMedia('(hover: hover) and (pointer: fine)').matches) q.focus();
    else /** @type {HTMLElement} */ (sheet.querySelector('.lrpick-x')).focus({ preventScroll: true });
  }
  function close(back) {
    if (sheet.hidden) return;
    sheet.hidden = true;
    if (back && opener) opener.focus({ preventScroll: true });
    opener = null;
  }

  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), o = t.closest('.lrpick-open');
    if (o) { e.preventDefault(); open(o); return; }
    if (sheet.hidden) return;
    if (t.closest('.lrpick-x') || t.classList.contains('lrpick-scrim')) close(true);
    else if (t.closest('.lrpick-row')) close(false);
  });
  q.addEventListener('input', show);
  q.addEventListener('keydown', function (e) {
    if (e.key !== 'Enter') return;
    var r = /** @type {HTMLElement} */ (list.querySelector('.lrpick-row:not(.lrpick-home)'));
    if (r) r.click();
  });
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && !sheet.hidden) { e.preventDefault(); e.stopPropagation(); close(true); }
  }, true);
  window.addEventListener('hashchange', function () { close(false); });
});
