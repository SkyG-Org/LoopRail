// live-opstatus.js shows the run's operator at work on a failure's card in
// #requests and in its modal. While the operator investigates the failure,
// or has the investigation queued, a one-line status (.lop-status) sits
// above the choices: what it does now, how long it has gone, watch, which
// opens the Ask Operator view, and stop, with its last lines on hover,
// focus or tap. Once its response is on the question the status goes, and
// under the response a closed fold, How the operator got there, holds the
// investigation's transcript. It paints after live-requests.js drew the
// cards, on looprail-update.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;

  function op() { return window.looprailOp; }

  function isFailure(r) { return r.kind === 'question' && (!!r.failure || Array.isArray(r.choices)); }

  function sameItem(a, b) { return (a === undefined || a === null) ? (b === undefined || b === null) : a === b; }

  // working is the investigation of r the operator takes now or has
  // queued, null when it has none.
  function working(r) {
    var w = live.work();
    if (!w) return null;
    var all = (w.current ? [w.current] : []).concat(w.queue || []);
    for (var i = 0; i < all.length; i++) {
      var t = all[i];
      if (t.kind === 'investigation' && t.step === r.step && sameItem(t.item, r.item)) return t;
    }
    return null;
  }

  // investigated is the newest investigation of r's step that ended with a
  // transcript, null when there is none.
  function investigated(r) {
    var ts = live.turns();
    for (var i = ts.length - 1; i >= 0; i--) {
      var t = ts[i];
      if (t.kind === 'investigation' && t.n && t.step === r.step && sameItem(t.item, r.item)) return t;
    }
    return null;
  }

  function paintHolder(h, r) {
    var line = /** @type {HTMLElement} */ (h.querySelector('.lop-status')), fold = h.querySelector('.lop-how');
    var answered = !!(r.failure && r.failure.operator), t = answered ? null : working(r);
    if (!t) { if (line) line.remove(); }
    else {
      var acts = h.querySelector('.lrq-acts'), stops = !!(live.run().operator && live.run().operator.stop);
      if (!line || !!line.querySelector('.lop-stop') !== stops) {
        if (line) line.remove();
        line = op().status(t, { watch: true, stop: stops });
        if (acts) acts.before(line); else h.append(line);
      } else op().paint(line, t);
    }
    var panel = h.querySelector('.lrq-op'), done = answered && r.failure.operator.verdict !== 'stopped' && investigated(r);
    if (!done || !panel) { if (fold) fold.remove(); return; }
    if (fold && fold.dataset.n === String(done.n)) return;
    if (fold) fold.remove();
    var f = op().howFold(done.n);
    f.dataset.n = String(done.n);
    panel.append(f);
  }

  function paint() {
    if (!op()) return;
    var byId = new Map();
    live.requests().forEach(function (r) { if (isFailure(r)) byId.set(r.id, r); });
    document.querySelectorAll('#requests [data-lrq-id], .lrq-sheet[data-lrq-id]').forEach(function (/** @type {HTMLElement} */ h) {
      var r = byId.get(h.dataset.lrqId);
      if (r) paintHolder(h, r);
    });
  }

  document.addEventListener('looprail-update', paint);
  // The modal is drawn when it opens, between updates.
  document.addEventListener('click', function (e) {
    if (e.target instanceof Element && e.target.closest('[data-lrq="open"]')) setTimeout(paint);
  });
  document.addEventListener('looprail-answer', function () { setTimeout(paint); });
})();
