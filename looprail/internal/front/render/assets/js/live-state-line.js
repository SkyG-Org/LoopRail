// live-state-line.js shows on the Line view what each step does with the
// run's [state], from what window.looprailState answers:
//
//   chips      A row of chips after the description of each stop, on the
//              main line and on a line opened with Go inside: a pencil
//              per entry it was seen to write, an eye per entry it
//              references, a dashed eye when it reads $LOOPRAIL_STATE, on
//              a looprail step a return arrow per output it hands back
//              from its child's state, and on a step that takes such an
//              output a return arrow naming it. A step that has not run
//              shows only what it references; its write chips come as
//              its changes do.
//   pips       A pip on each small node of an item row: filled with the
//              number of changes when that run of the step changed the
//              state, a ring when the step only reads it.
//   Its state  A button on a looprail stop whose looprail keeps a state,
//              and on each item row of one, that opens the State view at
//              that run.
//   trace      A chip, or the store's looprail-state-trace, traces one
//              entry: the stops and small nodes that write it, reference
//              it, read the whole state file of its looprail, take it,
//              hand it back or hold the looprail that keeps it stay lit
//              and the rest fade, and a bar says so in one sentence, with
//              Open in State and Clear. The same chip, Clear or Esc ends
//              it, but not while In and out or a modal of
//              window.looprailModal is open. A trace asked for from
//              another view shows the Line.
//
// A looprail whose run, and every looprail it runs, declares no state
// shows none of it. A page looprail render wrote shows the same for a
// looprail that keeps state, as for a run that changed none of it: no
// write chip and no pip. live-state.js is carried after this script, so
// looprailState is read inside the functions, never as the script loads,
// and so is looprailModal.
window.LooprailKit.ready(function () {
  'use strict';
  var L = window.looprailLive || window.looprailStateFile, line = window.looprailLine, root = document.querySelector('.railhost .line');
  if (!L || !line || !root) return;
  var bar = null;

  function S() { return window.looprailState || null; }
  function on() { var s = S(); return !!(s && s.any()); }
  function given(x) { return x !== undefined && x !== null; }
  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (given(words)) e.textContent = words;
    return e;
  }
  function local(path) { return path.slice(path.lastIndexOf('/') + 1); }
  function parentPath(path) { var i = path.lastIndexOf('/'); return i < 0 ? '' : path.slice(0, i); }
  // pathOf is the page path of a node key or prefix, as ticket/checks for
  // ticket@1[1]/checks.
  function pathOf(name) { return String(name || '').replace(/@\d+/g, '').replace(/\[\d+\]/g, '').replace(/\/$/, ''); }
  function noLoops(name) { return String(name || '').replace(/@\d+/g, ''); }
  // list names a few things in words: a, b and c.
  function list(names) {
    return names.length < 2 ? names.join('') : names.slice(0, -1).join(', ') + ' and ' + names[names.length - 1];
  }
  function looprailOf(run) { var d = S().declared(run); return d ? d.looprail || 'the run' : 'the run'; }

  // ---- what each stop shows ----

  // chipsOf are the chips of the stop of the step at a page path, as
  // looprailState.chip takes them.
  function chipsOf(path) {
    var st = S().step(path), out = [];
    if (!st) return out;
    var mine = looprailOf(st.run);
    st.wrote.forEach(function (e) { out.push({ kind: 'write', entry: e, key: st.run, title: 'Wrote ' + e + ' of ' + mine + '’s state. Show it on the line' }); });
    st.refs.forEach(function (e) { out.push({ kind: 'read', entry: e, key: st.run, title: 'References ' + e + ' of ' + mine + '’s state. Show it on the line' }); });
    if (st.file) out.push({ kind: 'file', key: st.run, title: 'Reads the whole state of ' + mine + ' through $LOOPRAIL_STATE' });
    var child = S().declared(path);
    st.back.forEach(function (b) {
      out.push({ kind: 'back', entry: b.entry, key: path, label: b.output, title: 'Hands back outputs.' + b.output + ', from ' + (child ? child.looprail : path) + '’s state entry ' + b.entry + '. Show it on the line' });
    });
    st.takes.forEach(function (t) {
      out.push({ kind: 'back', entry: t.entry, key: t.run, label: local(t.step) + '.' + t.output, title: 'Takes steps.' + local(t.step) + '.outputs.' + t.output + ', from ' + t.looprail + '’s state entry ' + t.entry + '. Show it on the line' });
    });
    return out;
  }

  // runFor is the key the State view opens at for the looprail step at a
  // page path: its first run in the tree, the first item's, or the latest
  // run of it when it ran more than once there; else its prefix while none
  // ran.
  function runFor(path) {
    var found = null;
    (function walk(nodes) {
      nodes.forEach(function (n) {
        if (found) return;
        if (n.key && n.path === path) found = n.runs.length ? n.runs[n.runs.length - 1] : n;
        else walk(n.children);
      });
    })(S().tree());
    return found ? found.key : path + '/';
  }

  // rowKey is the key of the run an item row of a looprail step stands
  // for, by its node and loop, or null while its run keeps no state.
  function rowKey(node, loop) {
    var prefix = noLoops(node) + '/', found = null;
    S().views().forEach(function (v) {
      if (v.key !== node + '/' && v.prefix !== prefix) return;
      var segs = v.key.split('/').filter(Boolean), m = /@(\d+)/.exec(segs[segs.length - 1] || ''), at = m ? +m[1] : 0;
      if (given(loop) && at !== loop && v.key !== node + '/') return;
      if (!found || at > found.at) found = { key: v.key, at: at };
    });
    return found ? found.key : null;
  }

  function openButton(key, title) {
    var b = el('button', 'btn lsl-open', 'Its state');
    b.type = 'button';
    b.dataset.key = key;
    b.title = title;
    return b;
  }

  // paintStop draws the chips and the Its state button of one stop.
  function paintStop(it) {
    var path = it.dataset.path, tx = it.querySelector(':scope > .rl-row .rl-tx'), changed = false;
    if (!tx) return false;
    var cs = chipsOf(path), sig = JSON.stringify(cs), row = /** @type {HTMLElement} */ (tx.querySelector(':scope > .lsl-chips'));
    if (!cs.length && row) { row.remove(); changed = true; }
    if (cs.length && (!row || row.dataset.sig !== sig)) {
      if (!row) {
        row = el('div', 'lsl-chips');
        row.setAttribute('role', 'group');
        row.setAttribute('aria-label', 'What it does with the state');
        var after = tx.querySelector(':scope > .rl-ds') || tx.querySelector(':scope > .rl-l1');
        if (after) after.after(row); else tx.prepend(row);
      }
      row.dataset.sig = sig;
      row.replaceChildren(el('span', 'lsl-lab', 'state'));
      cs.forEach(function (c) { row.append(S().chip(c)); });
      changed = true;
    }
    var own = S().declared(path), acts = tx.querySelector(':scope > .rl-acts'), btn = /** @type {HTMLElement} */ (tx.querySelector('.lsl-open'));
    var key = own && path ? runFor(path) : null;
    if (!key) { if (btn) { btn.remove(); changed = true; } return changed; }
    if (!acts) { acts = el('div', 'rl-acts'); tx.append(acts); changed = true; }
    if (!btn) { btn = openButton(key, 'The state ' + own.looprail + ' keeps, in the State view'); acts.append(btn); changed = true; }
    btn.dataset.key = key;
    return changed;
  }

  // changesOf are the changes one run of a step, by its node and loop,
  // made, by entry: of every item, for a for_each step.
  function changesOf(name, loop) {
    var key = S().keyOf(name), v = given(key) ? S().view(key) : null, me = noLoops(name), out = {};
    if (!v || !given(loop)) return out;
    (v.units || []).forEach(function (u) {
      if (noLoops(u.step) !== me || (u.loop || 0) !== loop) return;
      Object.keys(u.changes || {}).forEach(function (e) { out[e] = (out[e] || 0) + u.changes[e]; });
    });
    return out;
  }

  // paintPip draws the pip of one small node of an item row.
  function paintPip(b) {
    var at = b.querySelector('.rl-ms-at');
    if (!at) return;
    var name = b.dataset.node, loop = b.dataset.loop ? +b.dataset.loop : null, st = S().step(pathOf(name));
    var made = changesOf(name, loop), names = Object.keys(made), n = names.reduce(function (a, e) { return a + made[e]; }, 0);
    var reads = st ? st.refs.concat(st.takes.map(function (t) { return local(t.step) + '.' + t.output; })) : [];
    var title = n ? 'Changed the state ' + n + (n === 1 ? ' time: ' : ' times: ') + names.join(', ') :
      st && (reads.length || st.file) ? 'Reads the state: ' + (st.file ? reads.concat(['the whole state file']) : reads).join(', ') : '';
    var pip = /** @type {HTMLElement} */ (at.querySelector('.lsl-pip'));
    if (!b.dataset.lslSaid) b.dataset.lslSaid = b.getAttribute('aria-label') || '';
    if (!title) {
      if (pip) pip.remove();
      b.setAttribute('aria-label', b.dataset.lslSaid);
      return;
    }
    if (!pip) { pip = el('span', 'lsl-pip'); pip.setAttribute('aria-hidden', 'true'); at.append(pip); }
    pip.classList.toggle('is-w', !!n);
    pip.textContent = n ? String(n) : '';
    pip.title = title;
    b.setAttribute('aria-label', b.dataset.lslSaid + ', ' + title.charAt(0).toLowerCase() + title.slice(1));
  }

  // paintRow draws the Its state button of an item row of a looprail step.
  function paintRow(r) {
    var side = r.querySelector(':scope > .rl-r-side'), key = rowKey(r.dataset.node, r.dataset.loop ? +r.dataset.loop : null);
    var btn = side && /** @type {HTMLElement} */ (side.querySelector(':scope > .lsl-open'));
    if (!side) return;
    if (!key) { if (btn) btn.remove(); return; }
    if (!btn) { btn = openButton(key, 'The state this run keeps, in the State view'); side.append(btn); }
    btn.dataset.key = key;
  }

  // ---- the trace ----

  // lit are the page paths that stay lit in the trace t: the steps that
  // write the entry, reference it, read the whole state, take it, and the
  // looprail step that keeps it with those above it.
  function lit(t) {
    var x = S().touches(t.key, t.entry), out = new Set();
    [x.wrote, x.refs, x.file, x.takes].forEach(function (a) { a.forEach(function (p) { out.add(p); }); });
    for (var p = t.path; p; p = parentPath(p)) out.add(p);
    return out;
  }

  function code(words) { var c = el('code', '', words); return c; }
  // names puts a list of steps, by their own names, in a sentence.
  function names(into, paths) {
    paths.forEach(function (p, i) {
      if (i) into.append(i === paths.length - 1 ? ' and ' : ', ');
      into.append(code(local(p)));
    });
  }

  // say is the one sentence of the bar.
  function say(p, t) {
    var x = S().touches(t.key, t.entry);
    p.replaceChildren(el('b', '', 'Tracing '));
    p.firstChild.append(code(t.entry));
    p.append(' of ' + looprailOf(t.path) + '’s state: ');
    if (x.wrote.length) { p.append('written by '); names(p, x.wrote); } else p.append('written by no step yet');
    p.append(', ');
    if (x.refs.length) { p.append('referenced by '); names(p, x.refs); } else p.append('referenced by no step');
    if (x.file.length) {
      p.append(', ');
      names(p, x.file);
      p.append((x.file.length === 1 ? ' reads' : ' read') + ' the whole state through ');
      p.append(code('$LOOPRAIL_STATE'));
    }
    if (x.back.length) {
      p.append(', and it is handed back as ');
      x.back.forEach(function (o, i) { if (i) p.append(i === x.back.length - 1 ? ' and ' : ', '); p.append(code('outputs.' + o)); });
      if (x.takes.length) { p.append(' to '); names(p, x.takes); }
    }
    p.append('.');
  }

  function makeBar() {
    bar = el('div', 'lsl-bar');
    bar.setAttribute('role', 'region');
    bar.setAttribute('aria-label', 'The trace of a state entry');
    bar.hidden = true;
    var p = el('p', 'lsl-say');
    p.setAttribute('aria-live', 'polite');
    var acts = el('span', 'lsl-bar-acts'), open = el('button', 'btn lsl-bar-open', 'Open in State'), clear = el('button', 'btn primary lsl-bar-clear', 'Clear');
    open.type = clear.type = 'button';
    acts.append(open, clear);
    bar.append(p, acts);
    root.append(bar);
  }

  function paintTrace() {
    var t = S().tracing();
    root.classList.toggle('lsl-tracing', !!t);
    if (!t) { if (bar) bar.hidden = true; }
    var keep = t ? lit(t) : null;
    root.querySelectorAll('.rl-item[data-path]').forEach(function (/** @type {HTMLElement} */ it) {
      it.classList.toggle('lsl-hit', !!keep && keep.has(it.dataset.path));
    });
    root.querySelectorAll('.rl-ms[data-node], .rl-ns[data-node]').forEach(function (/** @type {HTMLElement} */ n) {
      n.classList.toggle('lsl-hit', !!keep && keep.has(pathOf(n.dataset.node)));
    });
    if (!t) return;
    if (!bar) makeBar();
    say(/** @type {HTMLElement} */ (bar.querySelector('.lsl-say')), t);
    bar.hidden = false;
  }

  // ---- painting ----

  function clean() {
    root.querySelectorAll('.lsl-chips, .lsl-pip, .lsl-open').forEach(function (e) { e.remove(); });
    root.querySelectorAll('.lsl-hit').forEach(function (e) { e.classList.remove('lsl-hit'); });
    root.classList.remove('lsl-tracing');
    if (bar) bar.hidden = true;
  }

  var painting = false;
  function paint() {
    if (painting) return;
    if (!on()) { clean(); return; }
    painting = true;
    try {
      var moved = false;
      root.querySelectorAll('.rl-item[data-path]').forEach(function (/** @type {HTMLElement} */ it) { if (paintStop(it)) moved = true; });
      root.querySelectorAll('.rl-ms[data-node]').forEach(paintPip);
      root.querySelectorAll('.rl-r.is-rail[data-node]').forEach(paintRow);
      paintTrace();
      if (moved) line.draw();
    } finally { painting = false; }
  }

  // showLine leaves another view for the Line, when a trace asks for it.
  function showLine() {
    var h = window.looprailHash ? window.looprailHash() : null;
    if (document.body.dataset.mode === 'line' && (!h || h.mode !== 'state')) return;
    location.hash = '#' + S().here() + '~line';
  }

  function onTrace(e) {
    if (!on()) return;
    if (e.detail) showLine();
    paint();
    if (!e.detail) return;
    var first = /** @type {HTMLElement} */ (root.querySelector('.rl-item.lsl-hit > .rl-row, .rl-ms.lsl-hit'));
    if (first && line.reveal) line.reveal(first.closest('.rl-item') || first, false);
  }

  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = /** @type {HTMLElement} */ (t && t.closest ? t.closest('.lsl-open, .lsl-bar-open, .lsl-bar-clear') : null);
    if (!b || !S()) return;
    e.preventDefault();
    if (b.classList.contains('lsl-bar-clear')) { S().trace(null, ''); return; }
    if (b.classList.contains('lsl-bar-open')) {
      var tr = S().tracing();
      if (tr) S().open(tr.key === '' || /@/.test(tr.key) ? tr.key : runFor(tr.path), tr.entry);
      return;
    }
    S().open(b.dataset.key || '', '');
  });
  // Esc ends the trace, unless a modal or a brief took it: In and out, or a
  // modal of window.looprailModal, read as the key comes.
  window.addEventListener('keydown', function (e) {
    if (e.key !== 'Escape' || e.defaultPrevented || !S() || !S().tracing()) return;
    if ((window.looprailIO && window.looprailIO.isOpen()) || document.body.classList.contains('lio-open')) return;
    if (window.looprailModal && window.looprailModal.openName()) return;
    e.preventDefault();
    S().trace(null, '');
  });
  document.addEventListener('looprail-state-trace', onTrace);
  document.addEventListener('looprail-line-drawn', paint);
  document.addEventListener('looprail-rows', paint);
  document.addEventListener('looprail-rows-drawn', paint);
  L.onPaint(paint);
  if (S()) S().onChange(paint);
  paint();
});
