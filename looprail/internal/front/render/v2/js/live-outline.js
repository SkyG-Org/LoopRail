// live-outline.js shows each step's state on its entry in the step list
// beside a step's details on the live V2 page, so the filter finds a step by
// its state too.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };

  function byPath(path) { return '[data-path="' + CSS.escape(path) + '"]'; }

  function paintEntry(li, path) {
    var st = live.status(path), a = li.querySelector(':scope > a.entry, :scope > details > summary > a.entry'), b = a && a.querySelector(':scope > .st');
    if (!a) return;
    if (!st) { if (b) b.remove(); delete li.dataset.status; delete li.dataset.state; return; }
    if (!b) { b = document.createElement('span'); a.insertBefore(b, a.querySelector(':scope > .kd')); }
    b.className = 'st st-' + st;
    b.textContent = live.says(st);
    li.dataset.status = st;
    li.dataset.state = live.says(st);
  }

  live.onPaint(function (paths, all) {
    var entries = all ? $$('.tree li[data-path]') : [];
    if (!all) paths.forEach(function (p) { entries = entries.concat($$('.tree li' + byPath(p))); });
    entries.forEach(function (li) { paintEntry(li, li.dataset.path); });
  });
})();
