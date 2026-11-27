// LooprailKit draws the step kinds, so the Line view, lists and chips all
// draw a kind the same way. It also starts the page's scripts: each waits
// with ready(fn) for the page's looprail to be drawn, which on a page
// looprail render wrote is as the document loads, and on the live page once
// live.js drew the run's design and called start().
window.LooprailKit = (function () {
  'use strict';
  var waiting = [], started = false;
  function ready(fn) { if (started) fn(); else waiting.push(fn); }
  function start() {
    if (started) return;
    started = true;
    waiting.splice(0).forEach(function (fn) {
      try { fn(); } catch (e) { setTimeout(function () { throw e; }); }
    });
  }
  document.addEventListener('DOMContentLoaded', function () { if (!window.looprailLive) start(); });
  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; });
  }

  // mini(kind, px) -> a small square picture of the kind, for lists, stops
  // and chips, in HTML or SVG.
  function mini(kind, px) {
    var g, f = 'var(--f-' + kind + ')';
    if (kind === 'agent') g = '<rect x="3" y="3" width="26" height="26" rx="4" fill="' + f + '"/><path d="M5 3H27Q29 3 29 5V10L3 7V5Q3 3 5 3z" fill="var(--f-cap)"/><circle cx="20" cy="20" r="5" fill="var(--f-eye)"/><circle cx="19.2" cy="20.8" r="2.1" fill="var(--f-pupil)"/>';
    else if (kind === 'shell-gate') g = '<path d="M6 3H26Q29 3 29 6V16C29 23 21 26 16 29C11 26 3 23 3 16V6Q3 3 6 3z" fill="' + f + '" stroke="color-mix(in srgb, ' + f + ' 55%, var(--ink))" stroke-width="1.5" stroke-linejoin="round"/><path d="M11 14.5l3.5 3.5 6.5-7" fill="none" stroke="var(--ink)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>';
    else if (kind === 'inputs') g = '<rect x="8" y="2" width="16" height="26" rx="3" fill="' + f + '"/><rect x="11" y="6" width="10" height="7" rx="1.5" fill="var(--ink)" opacity=".16"/><rect x="11" y="17" width="10" height="8" rx="1.5" fill="var(--ink)" opacity=".16"/><circle cx="21" cy="15" r="1.7" fill="var(--f-knob)" stroke="var(--ink)" stroke-width=".8"/><rect x="5" y="28" width="22" height="2.5" rx="1.25" fill="var(--wheel)"/>';
    else if (kind === 'looprail') g = '<rect x="3" y="6" width="26" height="20" rx="9" fill="color-mix(in srgb, ' + f + ' 16%, var(--panel))" stroke="' + f + '" stroke-width="2" stroke-dasharray="2.5 4.5" stroke-linecap="round"/><use class="ic" href="#icon-looprail" x="9" y="9" width="14" height="14"/>';
    else g = '<rect x="2" y="7" width="28" height="18" rx="9" fill="' + f + '"/><use class="ic" href="#icon-' + esc(kind) + '" x="9" y="9" width="14" height="14"/>';
    return '<svg class="mini k-' + esc(kind) + '" width="' + (px || 28) + '" height="' + (px || 28) + '" viewBox="0 0 32 32" aria-hidden="true">' + g + '</svg>';
  }

  // icon(kind) -> the kind's line icon as inline HTML, in its colour.
  function icon(kind) { return '<svg class="ic" viewBox="0 0 16 16" aria-hidden="true" focusable="false"><use href="#icon-' + esc(kind) + '"/></svg>'; }

  // defs(prefix) -> arrowheads for one <svg>: url(#PREFIX-arrow),
  // url(#PREFIX-arrow-fail) and url(#PREFIX-arrow-hot).
  function defs(prefix) {
    function m(id, cls) { return '<marker id="' + prefix + id + '" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" markerUnits="userSpaceOnUse" orient="auto"><path class="arrow' + cls + '" d="M0 0L8 4L0 8z"/></marker>'; }
    return '<defs>' + m('-arrow', '') + m('-arrow-fail', ' fail') + m('-arrow-hot', ' hot') + '</defs>';
  }

  // short(path) -> a path as the page shows it short: its last two parts
  // after …/ when it has more. path is a string, kept as it is with two
  // parts or fewer, or its parts.
  function short(path) {
    var parts = typeof path === 'string' ? path.split(/[\\/]/).filter(Boolean) : path;
    if (parts.length > 2) return '…/' + parts.slice(-2).join('/');
    return typeof path === 'string' ? path : parts.join('/');
  }

  // count(n) -> a count of tokens as the page shows it: as it is under
  // 1000, then in k, M and B.
  function count(n) {
    if (n < 1000) return String(n);
    if (n < 1e6) return (n / 1000).toFixed(1) + 'k';
    if (n < 1e9) return (n / 1e6).toFixed(2) + 'M';
    return (n / 1e9).toFixed(2) + 'B';
  }

  // copy(text) -> a promise of whether text reached the clipboard: through
  // the clipboard API, else, on a page it refuses, through a selected field.
  // The field goes beside what has the focus, so a dialog that keeps the
  // focus in it keeps the field's too.
  function copy(text) {
    var field = function () {
      var ta = document.createElement('textarea'), had = document.activeElement, ok = false;
      ta.value = text;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      (had instanceof HTMLElement && had !== document.body && had.parentElement || document.body).append(ta);
      ta.select();
      try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
      ta.remove();
      if (had instanceof HTMLElement) had.focus();
      return ok;
    };
    try { return navigator.clipboard.writeText(text).then(function () { return true; }, field); } catch (e) { return Promise.resolve(field()); }
  }

  return { mini: mini, icon: icon, defs: defs, esc: esc, short: short, count: count, copy: copy, ready: ready, start: start };
})();
