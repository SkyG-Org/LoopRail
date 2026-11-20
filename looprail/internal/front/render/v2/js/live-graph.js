// live-graph.js shows the run on the Graph view of the live V2 page: each
// step's state on its shape and its entry in the step list, the steps that
// run with the edges into them hot, the run a loop is on, how many
// executions a box stands for, and a box for each item of a for_each step.
// A pick of a step that asks or failed opens what the run asks about it.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var svgNS = 'http://www.w3.org/2000/svg', itemW = 172, itemH = 48, pillH = 16, followed = null;
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };

  function byPath(path, attr) { return '[' + (attr || 'data-path') + '="' + CSS.escape(path) + '"]'; }

  function svgEl(tag, attrs, words) {
    var e = document.createElementNS(svgNS, tag);
    Object.keys(attrs || {}).forEach(function (k) { e.setAttribute(k, attrs[k]); });
    if (words !== undefined) e.textContent = words;
    return e;
  }

  function latest(path) { var all = live.executions(path); return all[all.length - 1] || null; }

  function asks(match) { return live.requests().some(match); }

  // state is the state of one execution: asking while a request names it.
  function state(v) { return asks(function (r) { return r.step === v.name; }) ? 'asking' : v.status; }

  function itemState(path, it) {
    return asks(function (r) { return r.path === path && r.item === it.index; }) ? 'asking' : it.status;
  }

  function alive(st) { return st === 'running' || st === 'asking'; }

  // The mark beside a state's words, so a state never rests on its colour.
  var marks = {
    failed: 'M-3 -3L3 3M3 -3L-3 3', passed: 'M-3.2 0.2L-1 2.6L3.4 -2.6', skipped: 'M-3 0H3',
    pending: 'M-2.6 0a2.6 2.6 0 1 0 5.2 0a2.6 2.6 0 1 0 -5.2 0', asking: 'M-1.8 -1.6a1.9 1.9 0 1 1 2.4 1.8c-.6 .2 -.6 .6 -.6 1.2M0 3.2v.1'
  };

  function pillW(words) { return Math.ceil(Array.from(words).length * 6.4) + 12; }

  // pill draws one tag of words on a solid plate, with the state's mark
  // when st is given.
  function pill(cls, words, st) {
    var w = pillW(words) + (st ? 12 : 0), g = svgEl('g', { class: 'pill ' + cls }, undefined);
    g.append(svgEl('rect', { class: 'pbg', width: w, height: pillH, rx: pillH / 2 }));
    if (st === 'running') g.append(svgEl('circle', { class: 'pmark dot', cx: 9, cy: pillH / 2, r: 3 }));
    else if (st) g.append(svgEl('path', { class: 'pmark', d: marks[st] || marks.pending, transform: 'translate(9,' + pillH / 2 + ')' }));
    g.append(svgEl('text', { class: 'ptext', x: st ? 17 : 6, y: 11.5 }, words));
    return { el: g, w: w };
  }

  // tags lays the pills out in a row in the group holder, starting at its
  // left, and leaves the group as it is when nothing changed.
  function tags(holder, list) {
    var key = list.map(function (t) { return t.cls + ':' + t.words + ':' + (t.st || ''); }).join('|');
    if (holder.dataset.key === key) return;
    holder.dataset.key = key;
    var x = 0;
    holder.replaceChildren();
    list.forEach(function (t) {
      var p = pill(t.cls, t.words, t.st);
      p.el.setAttribute('transform', 'translate(' + x + ',0)');
      holder.append(p.el);
      x += p.w + 4;
    });
  }

  function setState(el, st) {
    var cls = (el.getAttribute('class') || '').replace(/\s*\bst-[a-z]+\b/g, '').replace(/\s*\bactive\b/g, '');
    el.setAttribute('class', cls + (st ? ' st-' + st : '') + (alive(st) ? ' active' : ''));
  }

  // many is what a box that stands for several executions says of them, as
  // the classic page does.
  function many(path) {
    var all = live.executions(path), counts = {};
    if (all.length < 2) return '';
    all.forEach(function (v) { var s = state(v); counts[s] = (counts[s] || 0) + 1; });
    if (counts.asking) return counts.asking + ' of ' + all.length + ' need input';
    if (counts.running) return counts.running + ' of ' + all.length + ' running';
    return all.length + ' executions';
  }

  function paintNode(n, path) {
    var st = live.status(path), v = latest(path), holder = n.querySelector(':scope > .nlive');
    setState(n, st);
    if (!st) { if (holder) holder.remove(); n.classList.remove('many'); return; }
    if (!holder) {
      holder = svgEl('g', { class: 'nlive', transform: 'translate(6,' + -pillH / 2 + ')', 'aria-hidden': 'true' });
      n.insertBefore(holder, n.querySelector(':scope > .toggle, :scope > .sub'));
    }
    var list = [{ cls: 'pstate st-' + st, words: live.says(st), st: st }], m = many(path);
    if (m) list.push({ cls: 'pmany', words: m });
    var again = v && v.loops > 1 && live.again(v);
    if (again) list.push({ cls: 'ploop', words: 'run ' + v.loops });
    if (v && v.retry > 0) list.push({ cls: 'pretry', words: 'retry ' + v.retry });
    tags(holder, list);
    n.classList.toggle('many', !!m);
    var words = live.says(st) + (m ? ', ' + m : '') + (again ? ', run ' + v.loops : '') + (v && v.retry > 0 ? ', retry ' + v.retry : '');
    n.setAttribute('aria-label', n.getAttribute('aria-label').replace(/ — .*$/, '') + ' — ' + words);
    paintItems(n, path);
  }

  // paintItems keeps a box in the nested group of a for_each step for each
  // item its latest execution reached, with the item's state, and lays the
  // graph out again when the boxes change.
  function paintItems(n, path) {
    if (!n.hasAttribute('data-foreach') || n.classList.contains('k-looprail')) return;
    var sub = n.querySelector(':scope > .sub'), fl = sub && sub.querySelector(':scope > .fl');
    if (!fl) return;
    var v = latest(path), items = v && v.items ? v.items : [], have = new Map(), changed = false;
    $$(':scope > .node.item', fl).forEach(function (g) { have.set(g.dataset.item, g); });
    items.forEach(function (it) {
      var g = have.get(String(it.index));
      if (!g) {
        g = svgEl('g', { class: 'node item', 'data-id': n.dataset.id + '~' + it.index, 'data-item': it.index, 'data-parent': n.dataset.id, 'data-of': path,
          'data-layer': 0, 'data-w': itemW, 'data-h': itemH, tabindex: 0, role: 'button' });
        g.append(svgEl('title'), svgEl('rect', { class: 'box', width: itemW, height: itemH, rx: 3 }), svgEl('text', { class: 'nname', x: 12, y: 20 }),
          svgEl('g', { class: 'nlive', transform: 'translate(12,26)', 'aria-hidden': 'true' }));
        fl.append(g);
        changed = true;
      }
      var st = itemState(path, it), name = it.label || 'item ' + it.index, chars = Array.from(name.replace(/\s+/g, ' '));
      g.setAttribute('class', 'node item k-' + (n.dataset.kind || 'shell'));
      setState(g, st);
      tags(g.querySelector('.nlive'), [{ cls: 'pstate st-' + st, words: live.says(st), st: st }]);
      if (g.querySelector('title').textContent !== name) {
        g.querySelector('title').textContent = name;
        g.querySelector('.nname').textContent = chars.length > 20 ? chars.slice(0, 19).join('') + '…' : chars.join('');
      }
      g.setAttribute('aria-label', name + ', ' + live.says(st));
      have.delete(String(it.index));
    });
    have.forEach(function (g) { g.remove(); changed = true; });
    // A shape that does not grow around its picture gets a frame to hold
    // the items; relayout in page.js sizes it.
    var frame = sub.querySelector(':scope > .frame');
    if (!frame && n.querySelector(':scope > .box').tagName !== 'rect') { frame = svgEl('rect', { class: 'frame', rx: 6 }); sub.insertBefore(frame, fl); }
    if (frame) frame.style.display = items.length ? '' : 'none';
    if (changed && window.looprailGraph) window.looprailGraph.resized();
  }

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

  // paintEdges draws hot the edges into a step that runs or asks, and the
  // on_fail edge of a gate that sent the run back, until it runs again.
  function paintEdges() {
    var nodes = new Map();
    $$('.flow .node[data-path]').forEach(function (n) { nodes.set(n.dataset.id, n); });
    $$('.flow .e').forEach(function (e) {
      var to = nodes.get(e.dataset.to), from = nodes.get(e.dataset.from), on = false;
      if (e.classList.contains('fail')) on = !!to && !!from && sentBack(from.dataset.path, to.dataset.path);
      else on = !!to && alive(live.status(to.dataset.path));
      if (e.classList.contains('alive') === on) return;
      e.classList.toggle('alive', on);
      var fail = e.classList.contains('fail');
      e.setAttribute('marker-end', 'url(#arrow' + (fail ? '-fail' : on || e.classList.contains('hot') ? '-hot' : '') + ')');
    });
  }

  function sentBack(gatePath, targetPath) {
    var gate = latest(gatePath), target = latest(targetPath);
    if (!gate || !target || live.over() || gate.status === 'running' || gate.status === 'passed') return false;
    return (target.loops || 0) > (gate.loops || 0) && target.status !== 'skipped';
  }

  function inGraph() { return document.body.dataset.mode === 'graph'; }

  // follow reveals the steps that run now, opening the looprail steps that
  // hold them, whenever that set changes or Follow live came back on.
  function follow(force) {
    if (!live.following()) { followed = null; return; }
    if (!inGraph() || !window.looprailGraph) return;
    var ids = [];
    $$('.flow .node.active[data-path]').forEach(function (n) { if (!n.classList.contains('k-looprail')) ids.push(n.dataset.id); });
    var key = ids.join(' ');
    if (!force && key === followed) return;
    followed = key;
    if (ids.length) window.looprailGraph.reveal(ids, true);
  }

  function paint(paths, all) {
    var nodes = all ? $$('.flow .node[data-path]') : [], entries = all ? $$('.tree li[data-path]') : [];
    if (!all) paths.forEach(function (p) {
      nodes = nodes.concat($$('.flow .node' + byPath(p)));
      entries = entries.concat($$('.tree li' + byPath(p)));
    });
    nodes.forEach(function (n) { paintNode(n, n.dataset.path); });
    entries.forEach(function (li) { paintEntry(li, li.dataset.path); });
    paintEdges();
    follow(all && followed === null);
  }

  live.onPaint(paint);
  document.addEventListener('looprail-navigation', function () { follow(false); });

  // A pick of a step or an item that asks or failed opens what the run asks
  // about it, when a script takes it; otherwise the page shows the card.
  document.addEventListener('looprail-pick', function (e) {
    var d = e.detail;
    if (!d || !d.path) return;
    var st = live.status(d.path);
    if (d.item !== null && d.item !== undefined) {
      var v = latest(d.path), it = v && (v.items || []).filter(function (x) { return x.index === d.item; })[0];
      st = it ? itemState(d.path, it) : null;
    }
    if (st !== 'asking' && st !== 'failed') return;
    if (live.answerAt(d.path, d.item === undefined ? null : d.item)) e.preventDefault();
  });
})();
