// live-track.js draws the small track of an item's own run on a row of a
// for_each looprail step on the Line view: the steps of the looprail left
// to right, each the small shape of its kind ringed in its state, the way
// travelled, an arc back from each gate that sent the item's run back with
// how often, a nested for_each step's count of items passed, and a mark on
// a step a loop back happened inside. Each stop is a button that opens the
// modal of the step in the item's run (live-io.js), and carries the
// step's node key and loop (data-node, data-loop) for live-nodes.js.
// window.looprailTrack.track(kids, prefix, rec) is the track's HTML.
window.looprailTrack = (function () {
  'use strict';
  var SLOT = 64, TOP = 20, MINI = 24;

  function track(kids, prefix, rec) {
    var M = window.looprailItems, L = window.looprailLive, Kit = window.LooprailKit, E = Kit.esc;
    var w = kids.length * SLOT, cy = TOP + MINI / 2, at = {};
    var stops = kids.map(function (c, i) {
      var name = prefix + c.name, cr = M.pick(L.step(name), rec);
      at[c.id] = i;
      return { c: c, name: name, cr: cr, st: M.state(cr, name), x: i * SLOT + SLOT / 2 };
    });
    var svg = '';
    stops.forEach(function (s, i) {
      if (!i) return;
      var p = stops[i - 1], gone = M.settled(p.st) && s.st !== 'pending';
      svg += '<path class="rl-tseg' + (gone ? ' is-gone' : '') + '" d="M' + (p.x + MINI / 2 + 2) + ' ' + cy + 'H' + (s.x - MINI / 2 - 2) + '"/>';
    });
    stops.forEach(function (s, i) {
      if (!s.c.onFail || !(s.c.onFail.to in at) || !s.cr) return;
      var b = M.backs(s.cr.v, rec);
      if (!b.n) return;
      var t = stops[at[s.c.onFail.to]], x0 = s.x - 3, x1 = t.x + 3, mid = (x0 + x1) / 2;
      svg += '<path class="rl-tarc" marker-end="url(#rl-t-arrow-fail)" d="M' + x0 + ' ' + (TOP - 1) + 'C' + x0 + ' 3 ' + x1 + ' 3 ' + x1 + ' ' + (TOP - 2) + '"/>' +
        '<text class="rl-tarc-n" x="' + mid + '" y="9" text-anchor="middle">×' + b.n + (b.more ? '+' : '') + '</text>';
    });
    var h = '<span class="rl-track" style="width:' + w + 'px"><svg class="rl-tsvg" width="' + w + '" height="' + (TOP + MINI + 2) + '" aria-hidden="true">' + svg + '</svg>';
    stops.forEach(function (s) {
      var count = '', inside = '', said = s.c.name + ', ' + L.says(s.st);
      if (s.c.forEach && s.cr) {
        var n = M.indices(s.cr, s.c.kind === 'looprail'), p = n.filter(function (i) { return M.item(s.cr, i, s.c.kind === 'looprail').status === 'passed'; }).length;
        if (n.length) {
          count = '<span class="rl-ms-c">' + p + (s.cr.labels ? '/' + s.cr.labels.length : '') + '</span>';
          said += ', ' + p + ' passed' + (s.cr.labels ? ' of ' + s.cr.labels.length : '');
        }
      }
      if (s.c.kind === 'looprail' && s.cr) {
        var l = M.loops(s.name + (s.c.forEach ? '[' : '/'), rec);
        if (l.length) {
          inside = '<span class="rl-ms-loop" aria-hidden="true">↺</span>';
          said += ', looped back inside';
        }
      }
      var key = 'm|' + s.name + (rec.cur ? '' : '@' + rec.sel), loop = M.loop(s.cr);
      window.looprailIO.offer(key, function () { return window.looprailIO.step(s.c, s.name, s.cr); });
      h += '<button type="button" class="rl-ms st-' + s.st + (s.st === 'running' || s.st === 'asking' ? ' is-active' : '') + '" style="left:' + (s.x - SLOT / 2) + 'px;width:' + SLOT + 'px"' +
        ' data-io="' + E(key) + '" aria-haspopup="dialog" data-node="' + E(s.name) + '"' + (loop === null ? '' : ' data-loop="' + loop + '"') + ' title="' + E(said) + '" aria-label="' + E(said) + '">' +
        '<span class="rl-ms-at">' + Kit.mini(s.c.kind, MINI) + count + inside + '</span><span class="rl-ms-n">' + E(s.c.name) + '</span></button>';
    });
    return h + '</span>';
  }

  // at says where an item's run stands: the step that asks, runs or
  // failed, by name, else done or waiting.
  function at(kids, prefix, rec, item) {
    var M = window.looprailItems, L = window.looprailLive;
    var sts = kids.map(function (c) { return { c: c, st: M.state(M.pick(L.step(prefix + c.name), rec), prefix + c.name) }; });
    var pick = function (st) { return sts.filter(function (s) { return s.st === st; })[0]; };
    var x = pick('asking') || pick('running') || pick('failed');
    if (x) return { st: x.st, text: (x.st === 'asking' ? 'needs input at ' : x.st === 'running' ? 'running ' : 'failed at ') + x.c.name };
    return { st: item.status, text: item.status === 'passed' ? 'done' : item.status === 'skipped' ? 'skipped' : item.notRun ? 'did not run' : item.status === 'pending' ? 'waiting' : '' };
  }

  return { track: track, at: at };
})();
