// live-line.js paints the run on the Line view of the live page. Each
// stop gets its state, st-*, in its small shape and in a chip with the time
// it ran; the stop the run is at is marked, and kept in view while Follow
// live is on; a stop says the loop or retry it is on, how a looprail step's
// steps stand (a for_each step's rows, from live-rows.js, show its items),
// or how many executions it stands for; and a stop the run asks about, a question or a failure, has an Answer
// button, or Show the question for one answered where the run was started. A gate that sent the run back gets is-back. line.js draws the
// track from these classes.
window.LooprailKit.ready(function () {
  'use strict';
  var L = window.looprailLive, line = window.looprailLine, root = document.querySelector('.railhost .line');
  if (!L || !line || !root) return;
  var reduced = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : { matches: false };
  var followed = null, wasFollowing = false, revealed = null;

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }
  function count(n, one) { return n + ' ' + one + (n === 1 ? '' : 's'); }
  function latest(path) { var x = L.executions(path); return x[x.length - 1] || null; }
  function request(path) { return L.requests().filter(function (r) { return r.path === path; })[0] || null; }
  function tally(states) { var n = {}; states.forEach(function (s) { n[s] = (n[s] || 0) + 1; }); return n; }

  // sentBack is whether a gate sent the run back and has not run again: the
  // run reset it to waiting, and its last attempt failed.
  function sentBack(v) {
    var a = (v && v.attempts) || [];
    return !!v && v.status === 'pending' && v.loops > 0 && a.length > 0 && a[a.length - 1].status === 'failed';
  }

  // notes are what a stop says of its run beyond its state: the loop or
  // retry it is on, unless its switch of runs (live-runs.js) says it, then its items or its executions. A for_each step's
  // rows (live-rows.js) count its items instead; elsewhere a count of
  // items has a total only when the run reported its list.
  function notes(path, rows) {
    var x = L.executions(path), v = x[x.length - 1], out = [];
    if (!v) return out;
    if (v.retry) out.push('retry ' + v.retry);
    else if (v.loops > 1 && L.again(v) && !(x.length === 1 && v.attempts && v.attempts.length)) out.push('run ' + v.loops);
    var items = v.items || [];
    if (x.length > 1) out.push(x.length + ' executions');
    else if (items.length && !rows) {
      var n = tally(items.map(function (it) { return it.status; })), total = v.labels ? ' of ' + count(v.labels.length, 'item') : ' ' + (n.passed === 1 ? 'item' : 'items');
      out.push((n.passed || 0) + total + ' passed' + (n.running ? ', ' + n.running + ' running' : '') + (n.failed ? ', ' + n.failed + ' failed' : ''));
    }
    return out;
  }

  // inside sums up the steps inside a looprail step: how many finished,
  // and whether one asks, runs or failed.
  function inside(path) {
    var ps = line.inside(path);
    if (!ps.length || !L.status(path) && !ps.some(L.status)) return '';
    var n = tally(ps.map(function (p) { return L.status(p) || 'pending'; }));
    var parts = [((n.passed || 0) + (n.skipped || 0)) + ' of ' + count(ps.length, 'step') + ' done'];
    if (n.asking) parts.push(n.asking + (n.asking === 1 ? ' needs' : ' need') + ' input');
    if (n.running) parts.push(n.running + ' running');
    if (n.failed) parts.push(n.failed + ' failed');
    return parts.join(', ');
  }

  // answerable is whether a stop has an Answer button: an open request, a
  // question or a failure, names it. A step that failed while the run goes
  // on by itself, as a gate that loops back, has none. A request marked
  // elsewhere, as status --web shows one, is answered where the run was
  // started, so its button only shows the question.
  function answerable(path) { return !L.over() && !!request(path); }
  function answerLabel(path) { var r = request(path); return r && r.elsewhere ? 'Show the question' : 'Answer'; }

  // paintItem draws a stop's state. A step the run has not reached yet, as
  // while it waits for its confirmation, waits, as the TUI says, until the
  // run is over.
  function paintItem(it) {
    var path = it.dataset.path, st = L.status(path) || (L.over() ? null : 'pending'), v = latest(path);
    var back = !!it.dataset.fail && sentBack(v);
    var cls = it.className.replace(/\s*\b(st-[a-z]+|is-active|is-back)\b/g, '') + (st ? ' st-' + st : '') +
      (st === 'running' || st === 'asking' ? ' is-active' : '') + (back ? ' is-back' : '');
    var time = v && v.started ? L.elapsed(v.started, v.finished) : '';
    var rows = it.hasAttribute('data-foreach');
    var note = (back ? ['sent the run back'] : []).concat(notes(path, rows), rows ? [] : inside(path) || []).join(' · ');
    var can = answerable(path), label = can ? answerLabel(path) : '', sig = cls + '|' + (st ? L.says(st) : '') + '|' + time + '|' + note + '|' + label;
    if (it.dataset.live === sig) return false;
    it.dataset.live = sig;
    it.className = cls;
    var row = it.querySelector(':scope > .rl-row'), l1 = row.querySelector('.rl-l1'), tx = row.querySelector('.rl-tx');
    var chip = l1.querySelector(':scope > .rl-st');
    if (chip) chip.remove();
    if (st) {
      chip = el('span', 'rl-st');
      var t = el('span', 'rl-time', time);
      if (v && v.started && !v.finished) t.dataset.started = v.started;
      t.hidden = !time;
      chip.append(el('span', 'rl-stw', L.says(st)), t);
      l1.querySelector('.rl-name').after(chip);
    }
    var p = tx.querySelector(':scope > .rl-live');
    if (note && !p) { p = el('p', 'rl-live'); l1.after(p); }
    if (p) { p.textContent = note; p.hidden = !note; }
    var acts = tx.querySelector(':scope > .rl-acts'), b = acts && acts.querySelector('.rl-answer');
    if (can && !b) {
      if (!acts) { acts = el('div', 'rl-acts'); tx.append(acts); }
      b = el('button', 'btn rl-act rl-answer', label);
      b.type = 'button';
      b.dataset.act = 'answer';
      // After a lane stop's summary of its items (live-rows.js), before
      // the other actions.
      acts.insertBefore(b, acts.querySelector(':scope > .btn'));
    } else if (can) {
      b.textContent = label;
    } else if (!can && b) {
      b.remove();
      if (!acts.firstChild) acts.remove();
    }
    return true;
  }

  // paintCrumb marks a level of the crumbs with the state of its looprail
  // step: a dot, and the state in words for a screen reader.
  function paintCrumb(c) {
    var st = L.status(c.dataset.path);
    c.className = c.className.replace(/\s*\bst-[a-z]+\b/g, '') + (st ? ' st-' + st : '');
    var w = c.querySelector('.rl-cst');
    if (!st) { if (w) w.remove(); return; }
    if (!w) { w = el('span', 'rl-cst'); c.append(w); }
    w.textContent = ', ' + L.says(st);
  }

  // follow keeps the stop the run is at in view: the lowest that asks, else
  // the lowest that runs. It scrolls only when that stop changes, never
  // while the person reads a detail or a brief.
  function follow() {
    var on = L.following();
    if (on && !wasFollowing) followed = null;
    wasFollowing = on;
    if (!on || line.busy()) return;
    var shown = Array.prototype.filter.call(root.querySelectorAll('.rl-item.is-active[data-path]'), function (it) { return it.getClientRects().length > 0; });
    var asking = shown.filter(function (it) { return it.classList.contains('st-asking'); });
    var at = (asking.length ? asking : shown).pop();
    if (!at || at.dataset.path === followed) return;
    followed = at.dataset.path;
    revealed = { it: at, until: Date.now() + 1000 };
    line.reveal(at, reduced.matches);
  }

  // refollow brings the stop just followed into view once more when margin
  // notes (live-notes.js) put in above it moved it while it glided there.
  function refollow() {
    if (!revealed || Date.now() > revealed.until || !revealed.it.isConnected || !L.following() || line.busy()) return;
    line.reveal(revealed.it, true);
  }

  function paint() {
    var changed = false;
    root.querySelectorAll('.rl-item[data-path]').forEach(function (it) { if (paintItem(it)) changed = true; });
    root.querySelectorAll('.rl-crumb[data-path]').forEach(paintCrumb);
    if (changed) line.draw();
    follow();
  }

  L.onPaint(paint);
  document.addEventListener('looprail-line-drawn', paint);
  document.addEventListener('looprail-notes', refollow);
  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = t.closest && t.closest('.rl-answer'), it = /** @type {HTMLElement} */ (b && b.closest('[data-path]'));
    if (!it) return;
    var path = it.dataset.path, r = request(path);
    L.answerAt(path, r && r.item != null ? r.item : null);
  });
  setInterval(function () {
    root.querySelectorAll('.rl-time[data-started]').forEach(function (/** @type {HTMLElement} */ t) { t.textContent = L.elapsed(t.dataset.started); });
  }, 1000);
  paint();
});
