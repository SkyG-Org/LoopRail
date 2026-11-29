// live-notes-model.js is what live-notes.js decides with no page under it,
// so Node tests it (nodetest/live-notes-model.test.js): what a note says,
// where the notes go for a width, and the toggle's stored choice.
//
//   tail, lastLine, firstLine   The text rules: the end of a growing line
//                               kept behind an ellipsis, a text's last and
//                               first line.
//   layoutFor(pane, win, on)    { mode, cw, nw, cl, chars }: where the notes
//                               go in a Line pane pane px wide in a window
//                               win px wide, with the notes on or off. mode
//                               is margin, under or off; cw, nw and cl the
//                               column's and a note's width and the
//                               column's left, all 0 unless margin; chars
//                               how many characters a note line holds.
//   readToggle(storage)         Whether the notes are on: they are unless
//                               the stored choice is '0'.
//   writeToggle(storage, on)    Stores the choice, leaving it to the page
//                               when the storage refuses.
//   forData(env)                { said, newest, content, lineHTML,
//                               scopeHTML, took } over the data layer env
//                               gives: rows(key), latest(key),
//                               crumbs(key, base), parent(key),
//                               summary(key, loop), within(key, other),
//                               short(path), esc(text) and elapsed(from,
//                               to). It reads no document.
//
// The page loads it as window.looprailNotesModel, Node as a module.
(function (host) {
  'use strict';
  // The column runs CMIN to CMAX wide beside a note NMIN to NMAX wide,
  // NPREF if it can, GAP right of it, in a pane PAD in from each side.
  var CMIN = 600, CMAX = 720, NMIN = 240, NPREF = 300, NMAX = 440, GAP = 22, PAD = 16, WIDE = 900, KEY = 'looprail-notes';
  // A settled node's note is its summary.
  var SETTLED = { passed: 1, skipped: 1 };
  var TAGS = { shell: '$', agent: 'tool', api: 'api', mcp: 'mcp' };

  function lastLine(t) { var ls = String(t || '').replace(/\s+$/, '').split('\n'); return ls[ls.length - 1]; }
  function firstLine(t) { return String(t || '').replace(/^\s+/, '').split('\n')[0]; }
  // tail keeps the end of a line that grows: the newest words show.
  function tail(t, n) { var c = Array.from(t); return c.length > n ? '…' + c.slice(c.length - n + 1).join('') : t; }
  function time(t) { var n = t ? Date.parse(t) : NaN; return isNaN(n) ? 0 : n; }
  function when(w) { return time(w.ended || w.began); }

  // layoutFor is where the notes go: in the margin right of a column that
  // narrows to 600-720 px while the pane and the window are 900 px wide or
  // more and the margin holds a note, under their nodes otherwise.
  function layoutFor(pane, win, on) {
    var room = pane - 2 * PAD - GAP, margin = !!on && pane >= WIDE && win >= WIDE && room - CMIN >= NMIN;
    var mode = on ? (margin ? 'margin' : 'under') : 'off', cw = 0, nw = 0, cl = 0, chars;
    if (margin) {
      cw = Math.max(CMIN, Math.min(CMAX, room - NPREF));
      nw = Math.min(NMAX, room - cw);
      cl = PAD + Math.max(0, Math.floor((room - cw - nw) / 2));
      chars = Math.max(20, Math.floor((nw - 64) / 7));
    } else chars = Math.max(24, Math.floor((Math.min(pane, CMAX) - 150) / 7));
    return { mode: mode, cw: cw, nw: nw, cl: cl, chars: chars };
  }

  function readToggle(storage) {
    try { return storage.getItem(KEY) !== '0'; } catch (e) { return true; }
  }
  function writeToggle(storage, on) {
    try { storage.setItem(KEY, on ? '1' : '0'); } catch (e) { /* the choice lasts until the page reloads */ }
  }

  function forData(env) {
    function took(w) {
      var ms = time(w.ended) - time(w.began);
      if (!(ms >= 100)) return '';
      return ms < 10000 ? (ms / 1000).toFixed(1) + 's' : env.elapsed(w.began, w.ended);
    }

    // said is how a row reads on a note, its text cut to chars: a tag, its
    // text, how it ended, and what opens it.
    function said(w, chars) {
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
        env.rows(k).forEach(function (w) { out.push({ w: w, path: base !== k ? env.short(env.crumbs(w.key, base)) : '' }); });
        var up = env.latest(k);
        if (up) out.push({ w: up.row, path: env.short(env.crumbs(up.row.key, base)) });
      });
      var seen = new Set();
      out = out.filter(function (x) { if (seen.has(x.w)) return false; seen.add(x.w); return true; });
      out.sort(function (a, b) { return when(a.w) - when(b.w); });
      return out.slice(-max);
    }

    // content is what the note of the node n shows: the summary line of a
    // settled node, else its newest rows. n is { key, loop, keys, fold,
    // max, state }, key null for a node of several keys.
    function content(n) {
      if (n.key && !n.fold && SETTLED[n.state]) {
        var s = env.summary(n.key, n.loop);
        if (s) return [{ sum: s }];
      }
      // A fold's paths start below its step, a stop's for several
      // executions at the top.
      return newest(n.keys, n.fold ? env.parent(n.keys[0]) || '' : n.key || '', n.max);
    }

    function lineHTML(x, age, chars) {
      var E = env.esc;
      if (x.sum) {
        return '<button type="button" class="ln-l is-sum" data-row-key="' + E(x.key) + '" data-row-loop="' + x.loop + '" title="' + E(x.sum) + '">' +
          '<span class="ln-tg">∑</span><span class="ln-tx">' + E(x.sum) + '</span></button>';
      }
      var w = x.w, s = said(w, chars);
      return '<button type="button" class="ln-l o' + age + (s.cls ? ' ' + s.cls : '') + '" data-record="' + E(w.id) + '" data-row-key="' + E(w.key) + '" data-row-loop="' + w.loop + '"' +
        ' data-what="' + s.what + '"' + (s.file ? ' data-file="' + E(s.file) + '"' : '') + ' title="' + E((x.path ? x.path + ': ' : '') + String(w.text).slice(0, 300)) + '">' +
        '<span class="ln-tg">' + E(s.tag) + '</span><span class="ln-tx">' + (x.path ? '<span class="ln-path">' + E(x.path) + '</span>' : '') + E(s.text) + '</span>' +
        (s.end ? '<span class="ln-end' + (s.endCls ? ' is-' + s.endCls : '') + '">' + E(s.end) + '</span>' : '') + '</button>';
    }

    // scopeHTML is the ⟩ of the note of the node keys ks: the nearest key
    // whose subtree holds them all.
    function scopeHTML(ks) {
      var E = env.esc, k = ks[0];
      while (k && !ks.every(function (x) { return env.within(k, x); })) k = env.parent(k);
      if (!k) return '';
      return '<button type="button" class="ln-sc" data-scope="' + E(k) + '" title="Show only this in the trail" aria-label="Show only ' + E(k) + ' in the trail">⟩</button>';
    }

    return { said: said, newest: newest, content: content, lineHTML: lineHTML, scopeHTML: scopeHTML, took: took };
  }

  var model = { tail: tail, lastLine: lastLine, firstLine: firstLine, layoutFor: layoutFor, readToggle: readToggle, writeToggle: writeToggle, forData: forData, GAP: GAP };
  host.looprailNotesModel = model;
  if (typeof module !== 'undefined' && module.exports) module.exports = model;
})(typeof window !== 'undefined' ? window : globalThis);
