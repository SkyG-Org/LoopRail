// live-io.js shows, on demand, what a node of the Line view took and gave
// in the run: an In and out button on each stop opens, under it, the
// inputs it reads with the values the run was given, what it wrote and the
// files it touched; on an item's row, the each value it ran with and what
// it wrote; on a looprail step's item, the inputs its run got and what it
// gave back. live-rows.js draws the item's and the node's panels with
// window.looprailIO.
window.looprailIO = (function () {
  'use strict';
  var L = window.looprailLive;

  function E(s) { return window.LooprailKit.esc(s); }

  // values lists names and values; a long or many-line value, or one that
  // is not text, shows whole in a block, as the detail's list does.
  function values(obj) {
    var keys = Object.keys(obj || {}).sort();
    if (!keys.length) return '';
    return '<dl class="lv-vals">' + keys.map(function (k) {
      var v = obj[k], text = typeof v === 'string' ? v : JSON.stringify(v, null, 2);
      var block = text.length > 80 || text.indexOf('\n') >= 0 || typeof v === 'object' && v !== null;
      return '<dt>' + E(k) + '</dt><dd>' + (block ? '<pre class="lv-block">' + E(text) + '</pre>' : '<code>' + E(text) + '</code>') + '</dd>';
    }).join('') + '</dl>';
  }

  function part(title, body, none) { return '<div class="rl-io-part"><h4>' + E(title) + '</h4>' + (body || '<p class="lv-more">' + E(none) + '</p>') + '</div>'; }

  function pretty(raw) {
    try { return JSON.stringify(JSON.parse(raw), null, 2); } catch (e) { return String(raw); }
  }

  // prefixOf is the run a step's event name sits in, as run().inputs names
  // it: rollout[0]/ for rollout[0]/zones, empty for a step of the run.
  function prefixOf(name) { var i = name.lastIndexOf('/'); return i < 0 ? '' : name.slice(0, i + 1); }

  // given is the values of the inputs of its run that a step reads.
  function given(s, name) {
    var all = (L.run().inputs || {})[prefixOf(name)] || {}, out = {};
    (s.reads || []).forEach(function (r) {
      var m = /^inputs\.([\w-]+)/.exec(r);
      if (m && Object.prototype.hasOwnProperty.call(all, m[1])) out[m[1]] = all[m[1]];
    });
    return out;
  }

  function files(rec) {
    var f = rec && rec.src && rec.src.files;
    if (!f) return '';
    var list = function (t, a) { return a && a.length ? '<p class="lv-sub">' + E(t) + ' · ' + a.length + '</p><ul class="lv-files">' + a.slice(0, 50).map(function (p) { return '<li>' + E(p) + '</li>'; }).join('') + '</ul>' : ''; };
    return list('Read', f.read) + list('Edited', f.edited) + list('Ran', f.commands);
  }

  // step is the panel of a step s, run as name, in the run rec.
  function step(s, name, rec) {
    var reads = (s.reads || []).length ? '<div class="rl-chips">' + s.reads.map(function (r) { return '<span class="rl-chip">' + E(r) + '</span>'; }).join('') + '</div>' : '';
    var h = part('Takes', reads + values(given(s, name)), 'It reads nothing named.');
    var out = rec ? values(rec.outputs) + (rec.output ? '<pre class="lv-block">' + E(rec.output) + '</pre>' : '') : '';
    h += part('Gave', out + files(rec), rec && window.looprailItems.settled(rec.status) ? 'It wrote nothing.' : 'Nothing yet.');
    return '<div class="rl-io">' + h + '</div>';
  }

  // item is the panel of item it of the run rec of a for_each step; rail
  // when the step runs a looprail.
  function item(rec, it, rail) {
    var h = part('Ran with each', it.raw !== undefined && it.raw !== null ? '<pre class="lv-block">' + E(pretty(it.raw)) + '</pre>' : '', 'The run did not report its value.');
    if (rail) h += part('Its run got', values((L.run().inputs || {})[rec.v.name + '[' + it.index + ']/']), 'Its run has not started.');
    h += part(rail ? 'Gave back' : 'Wrote', values(it.outputs), window.looprailItems.settled(it.status) ? 'Nothing.' : 'Nothing yet.');
    return '<div class="rl-io">' + h + '</div>';
  }

  function button(key, open) {
    return '<button type="button" class="btn rl-iob" data-tog="' + E(key) + '" data-on="' + (open ? 1 : 0) + '" aria-expanded="' + open + '" title="Inputs and outputs">In and out</button>';
  }

  // The stops: an In and out button among each run stop's actions, and its
  // panel under it while open.
  document.addEventListener('DOMContentLoaded', function () {
    var root = document.querySelector('.railhost .line'), line = window.looprailLine, M = window.looprailItems;
    if (!root || !line || !M) return;
    function paint() {
      root.querySelectorAll('.rl-item[data-path]').forEach(function (/** @type {HTMLElement} */ it) {
        var path = it.dataset.path, x = L.executions(path), row = it.querySelector(':scope > .rl-row'), tx = row.querySelector('.rl-tx');
        var key = 'io|' + path, open = M.on(key, false), s = line.step(it.dataset.id), b = /** @type {HTMLElement} */ (tx.querySelector('.rl-iob'));
        if (!x.length || !s) { if (b) b.remove(); return; }
        if (!b) {
          var acts = tx.querySelector(':scope > .rl-acts');
          if (!acts) { acts = document.createElement('div'); acts.className = 'rl-acts'; tx.append(acts); }
          acts.insertAdjacentHTML('beforeend', button(key, open));
          b = /** @type {HTMLElement} */ (acts.lastChild);
        }
        b.dataset.on = open ? '1' : '0';
        b.setAttribute('aria-expanded', open);
        var p = /** @type {HTMLElement} */ (it.querySelector(':scope > .rl-iop'));
        if (!open) { if (p) p.remove(); return; }
        var v = x[x.length - 1], html = step(s, v.name, M.record(v, M.sel.get(v.name)));
        if (x.length > 1) html = '<p class="lv-more">The last of ' + x.length + ' executions, ' + E(v.name) + '.</p>' + html;
        if (p && p.dataset.sig === html) return;
        if (!p) {
          p = document.createElement('div');
          p.className = 'rl-iop';
          var before = it.querySelector(':scope > .rl-fes, :scope > .rl-sub');
          it.insertBefore(p, before);
        }
        p.dataset.sig = html;
        p.innerHTML = html;
      });
    }
    L.onPaint(paint);
    document.addEventListener('looprail-line-drawn', paint);
    document.addEventListener('looprail-rows', paint);
  });

  return { step: step, item: item, button: button, values: values };
})();
