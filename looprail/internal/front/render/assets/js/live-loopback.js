// live-loopback.js is how the Line view words an item and a loop back,
// with no page under it, so Node tests it (nodetest/live-loopback.test.js).
// live-model.js names items with it and live-rows.js draws the round
// timelines of the gates that sent an item's run back.
//
//   named(raw, i)       { text, full, title }: an item's name from its value
//                       as JSON, which the run may have cut short so that it
//                       does not parse. An object with a short id (id,
//                       number, issue or ticket) is named by it, as 412;
//                       else one with a title (title, name, summary,
//                       merge_main or the first line of task) by it,
//                       shortened, as #863 follow-ups; title is set for
//                       either. Any other object or list is named by its
//                       short words, as eu/b; one with none, or one cut
//                       too short to read, as item i, with bare set, so
//                       its JSON never shows; any other value by itself,
//                       cut at WIDE, as is a plain name in brackets, such
//                       as [auth] fix login. full is the name whole, or the JSON,
//                       for a hover.
//   short(title)        A title shortened: its issue and the words before
//                       it, as #863 follow-ups, cut at SHORT, else the
//                       title cut at WIDE.
//   cap(max, n)         { text, known, left, hint }: a gate's max_loops in
//                       words: max N, no cap for null, or cap not reported
//                       for undefined, as a looprail drawn from the run's
//                       design has; left is how often it can still send the
//                       run back after n, for a known cap.
//   times(n, more)      ×n, and + when earlier runs are no longer kept.
//   more(n)             What the + of times says.
//   path(parts)         The parts { step, text, full } of where a gate
//                       sits, with a text equal to the one before left out.
//
// The page loads it as window.looprailLoopback, Node as a module.
(function (host) {
  'use strict';
  var WIDE = 48, SHORT = 32, IDS = ['id', 'number', 'issue', 'ticket'], TITLES = ['title', 'name', 'summary', 'merge_main', 'task'];

  function given(x) { return x !== undefined && x !== null; }
  function clip(s, n) { s = String(s); return s.length > n ? s.slice(0, n - 1).replace(/\s+$/, '') + '…' : s; }

  // line is the first line of a text, with no heading marks and no
  // ellipsis where the run cut it short.
  function line(t) { return String(t).split('\n')[0].replace(/^\s*#+\s*/, '').replace(/(?:\s|…|\.\.\.)+$/, '').trim(); }

  function short(t) {
    var r = /#\d+/.exec(t);
    if (!r) return clip(t, WIDE);
    var head = t.split(':')[0].replace(/\s*(?:\b(?:for|of|on|in)\s+)?#\d+\s*/i, ' ').replace(/\s+/g, ' ').trim();
    return clip(r[0] + (head ? ' ' + head.toLowerCase() : ''), SHORT);
  }

  // unquote reads a JSON string's body, which may be cut in an escape.
  function unquote(s) {
    try { return JSON.parse('"' + s + '"'); } catch (e) { return s.replace(/\\n/g, '\n').replace(/\\(.)/g, '$1').replace(/\\$/, ''); }
  }

  // fields reads the strings and numbers of an object's JSON field by
  // field, for a value cut short; the last may be cut too.
  function fields(s) {
    var out = {}, re = /"((?:[^"\\]|\\.)*)"\s*:\s*(?:"((?:[^"\\]|\\.)*)"?|(-?\d+(?:\.\d+)?))/g, m;
    while ((m = re.exec(s))) out[unquote(m[1])] = given(m[2]) ? unquote(m[2]) : +m[3];
    return out;
  }

  function titled(o) {
    for (var i = 0; i < TITLES.length; i++) {
      var t = o[TITLES[i]];
      if (typeof t === 'string' && line(t)) return line(t);
    }
    return '';
  }

  function id(o) {
    for (var i = 0; i < IDS.length; i++) {
      var x = o[IDS[i]];
      if ((typeof x === 'string' && x !== '' || typeof x === 'number') && String(x).length <= 20) return String(x);
    }
    return '';
  }

  // words names an object by its short words, as eu-west/b for a region
  // and a zone, leaving out a long one such as an image's name.
  function words(o) {
    var w = Object.keys(o).map(function (k) { return o[k]; }).filter(function (x) { return typeof x === 'string' && x !== '' || typeof x === 'number'; }).map(String);
    var s = w.filter(function (x) { return x.length <= 20; });
    return s.length ? s.slice(0, 3).join('/') : w.length ? w[0] : '';
  }

  // cut says whether a text that does not parse is an object or a list
  // the run cut short. Its start must be one, as {" or [1, so that a
  // plain name in brackets, as [auth] fix login, [[notes]] or {{tmpl}},
  // stays a name. An ellipsis the run put at the cut is left out.
  var OBJ = /^\{\s*(?:$|"(?:[^"\\]|\\.)*(?:\\?$|"\s*(?::|$)))/;
  var FIRST = /^(?:$|"(?:[^"\\]|\\.)*(?:\\?$|"\s*(?:,|$))|-$|-?\d+(?:\.\d*)?(?:[eE][+-]?\d*)?\s*(?:,|$)|(?:true|false|null)\s*(?:,|$)|(?:t(?:r(?:u)?)?|f(?:a(?:l(?:s)?)?)?|n(?:u(?:l)?)?)$)/;
  function cut(s) {
    s = s.replace(/^\s+/, '').replace(/\s*(?:…|\.\.\.)$/, '');
    if (s.charAt(0) === '{') return OBJ.test(s);
    if (s.charAt(0) !== '[') return false;
    var rest = s.slice(1).replace(/^\s+/, '');
    return /^[[{]/.test(rest) ? cut(rest) : FIRST.test(rest);
  }

  function named(raw, i) {
    if (!given(raw)) return { text: 'item ' + i, full: 'item ' + i, title: false };
    var s = String(raw), v, ok = true;
    try { v = JSON.parse(s); } catch (e) { ok = false; }
    var obj = ok ? v && typeof v === 'object' && !Array.isArray(v) ? v : null : /^\s*\{/.test(s) && cut(s) ? fields(s) : null;
    if (obj) {
      var k = id(obj), t = titled(obj);
      if (k) return { text: k, full: t ? k + ' · ' + t : k, title: true };
      if (t) return { text: short(t), full: t, title: true };
    }
    var w = obj ? words(obj) : ok && Array.isArray(v) ? words(v) : '';
    if (w) return { text: clip(w, WIDE), full: w, title: false };
    // A list or an object with no words of its own, whole or cut short,
    // shows as item i, its JSON kept for the hover only.
    if (ok ? v && typeof v === 'object' : cut(s)) return { text: 'item ' + i, full: s, title: false, bare: true };
    var plain = ok && typeof v === 'string' ? v : s;
    return { text: clip(plain, WIDE), full: plain, title: false };
  }

  function cap(max, n) {
    if (max === undefined) return { text: 'cap not reported', known: false, left: null, hint: 'The run did not report the max_loops of this gate.' };
    if (max === null) return { text: 'no cap', known: false, left: null, hint: 'The gate has no max_loops: it can send the run back again.' };
    return { text: 'max ' + max, known: true, left: Math.max(0, max - (n || 0)), hint: '' };
  }

  function times(n, more) { return '×' + n + (more ? '+' : ''); }
  function more(n) { return 'At least ' + n + ': the earlier runs are no longer kept.'; }

  function path(parts) {
    var prev = '';
    return parts.map(function (p) {
      var same = p.text && p.text === prev;
      if (p.text) prev = p.text;
      return same ? { step: p.step, text: '', full: p.full } : p;
    });
  }

  var api = { named: named, short: short, cap: cap, times: times, more: more, path: path, WIDE: WIDE, SHORT: SHORT };
  host.looprailLoopback = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
