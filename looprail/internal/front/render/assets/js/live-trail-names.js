// live-trail-names.js is how the jump index of live-trail.js says the
// items of its entries, with no page under it, so Node tests it
// (nodetest/live-trail-names.test.js).
//
//   named(label)        { text, raw }: a label that is a JSON value says its
//                       step, else its branch, else its first words, and
//                       keeps the value as raw; any other says itself, raw ''.
//                       A value cut short, which does not parse, is read
//                       field by field.
//   tail(labels)        The path that every one of two or more labels ends
//                       in and none is only, such as /.worktrees, which the
//                       index leaves out; else ''.
//   cut(text)           text past WIDE characters, cut in its middle.
//
// The page loads it as window.looprailTrailNames, Node as a module.
(function (host) {
  'use strict';
  var WIDE = 60;

  function named(label) {
    var s = String(label === undefined || label === null ? '' : label), v = null, text = '';
    if (!/^\s*[{[]/.test(s)) return { text: s, raw: '' };
    try { v = JSON.parse(s); } catch (e) { v = null; }
    if (v && typeof v === 'object') {
      var vals = Array.isArray(v) ? v : [v.step, v.branch].concat(Object.keys(v).map(function (k) { return v[k]; }));
      text = vals.filter(function (x) { return typeof x === 'string' && x !== '' || typeof x === 'number'; }).map(String)[0] || '';
    } else {
      var field = function (k) { var f = new RegExp('"' + k + '"\\s*:\\s*"([^"]+)').exec(s); return f ? f[1] : ''; };
      text = field('step') || field('branch') || field('[^"]+');
    }
    return { text: text || '{…}', raw: s };
  }

  function tail(labels) {
    if (labels.length < 2) return '';
    var s = labels[0];
    labels.forEach(function (l) {
      var n = 0;
      while (n < s.length && n < l.length && s.charAt(s.length - 1 - n) === l.charAt(l.length - 1 - n)) n++;
      s = s.slice(s.length - n);
    });
    var at = s.indexOf('/');
    s = at < 0 ? '' : s.slice(at);
    return s && labels.every(function (l) { return l.length > s.length; }) ? s : '';
  }

  function cut(text) {
    if (text.length <= WIDE) return text;
    var back = Math.floor((WIDE - 1) / 2);
    return text.slice(0, WIDE - 1 - back) + '…' + text.slice(text.length - back);
  }

  var names = { named: named, tail: tail, cut: cut, WIDE: WIDE };
  host.looprailTrailNames = names;
  if (typeof module !== 'undefined' && module.exports) module.exports = names;
})(typeof window !== 'undefined' ? window : globalThis);
