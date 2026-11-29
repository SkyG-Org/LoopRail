// live-outputs.js shows what the run produced on the live page, once the run
// is over: the looprail's own outputs, by name, as the run's done event
// carries them. An Outputs (n) button joins the run bar, beside the line
// that says the run is over, and opens the Outputs modal of the shell
// (live-modal.js): a row per output with its name, a Copy button and its
// value whole, a string as text and anything else as JSON, and a Copy all
// button that copies every output as one JSON object. A run that failed
// shows the outputs its passed steps set. The button stays for as long as
// the page is open, also after looprail stopped serving it, and is absent
// while the run goes on, and when the looprail declares none or none has a
// value. The modal opens by itself once, when the page sees the run end
// with outputs and no other modal is open; a page opened on a run that was
// over already shows the button and leaves the modal shut.
(function () {
  'use strict';
  var live = window.looprailLive;
  var btn = null, modal = null, list = null, copyAll = null, shown = '', wasOver = false, outputs = null;

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  // text is a value whole: a string as it is, anything else as JSON.
  function text(v) {
    if (typeof v === 'string') return v;
    try { return JSON.stringify(v, null, 2); } catch (e) { return String(v); }
  }

  // copier makes button copy what whole() answers and say so for a moment.
  function copier(button, label, whole) {
    button.addEventListener('click', function () {
      window.LooprailKit.copy(whole()).then(function (ok) {
        button.textContent = ok ? 'Copied' : 'Select and copy';
        setTimeout(function () { button.textContent = label; }, 1500);
      });
    });
  }

  function row(name, value) {
    var whole = text(value);
    var r = el('div', 'rout');
    r.dataset.output = name;
    var copy = el('button', 'btn rout-copy', 'Copy');
    copy.type = 'button';
    copy.title = 'Copy the value of ' + name;
    copy.setAttribute('aria-label', copy.title);
    copier(copy, 'Copy', function () { return whole; });
    r.append(el('code', 'rout-name', name), copy, el('pre', 'rout-value', whole));
    return r;
  }

  // everything is the outputs as one JSON object, by name.
  function everything() {
    var all = {};
    Object.keys(outputs).sort().forEach(function (n) { all[n] = outputs[n]; });
    return JSON.stringify(all, null, 2);
  }

  // otherModal is whether a modal other than this one is open: one of the
  // shell, or a dialog that is not the shell's.
  function otherModal() {
    if (window.looprailModal.busy() || document.body.classList.contains('lio-open')) return true;
    return Array.from(document.querySelectorAll('[aria-modal="true"]')).some(function (e) { return !e.closest('.lm-ov') && e.getClientRects().length > 0; });
  }

  function paint() {
    var run = live.run(), over = live.over();
    outputs = over && run.outputs ? run.outputs : null;
    var names = outputs ? Object.keys(outputs).sort() : [];
    var key = JSON.stringify(names.map(function (n) { return [n, outputs[n]]; }));
    var arrived = over && !wasOver;
    wasOver = over;
    if (key !== shown) {
      shown = key;
      btn.hidden = !names.length;
      btn.textContent = 'Outputs (' + names.length + ')';
      btn.title = 'Show what the run produced';
      list.replaceChildren.apply(list, names.map(function (n) { return row(n, outputs[n]); }));
      if (!names.length) modal.close(true);
    }
    // A run seen to end opens the modal once, unless another one is open.
    if (arrived && names.length && !otherModal()) modal.open(btn);
  }

  // The shell is read at ready time: its script loads after this one.
  window.LooprailKit.ready(function () {
    var bar = document.getElementById('runbar');
    if (!live || !bar || !window.looprailModal) return;
    btn = el('button', 'btn runouts-btn');
    btn.type = 'button';
    btn.hidden = true;
    btn.setAttribute('aria-haspopup', 'dialog');
    var words = bar.querySelector('.runtext');
    if (words) words.after(btn); else bar.append(btn);

    modal = window.looprailModal.make({
      kind: 'outputs', title: 'lout-title',
      cls: { ov: 'lout-ov', head: 'lout-head', body: 'lout-body', foot: 'lout-foot' },
      fallback: function () { return btn; }
    });
    modal.el.dataset.el = 'run-outputs';
    list = modal.body;
    copyAll = el('button', 'btn lout-all', 'Copy all');
    copyAll.type = 'button';
    copyAll.title = 'Copy every output as one JSON object';
    copier(copyAll, 'Copy all', everything);
    var title = el('h2', 'lout-title', 'Outputs');
    title.id = 'lout-title';
    modal.head.append(title, copyAll);
    var close = el('button', 'btn lout-close', 'Close');
    close.type = 'button';
    close.addEventListener('click', function () { modal.close(); });
    modal.foot.append(close);

    btn.addEventListener('click', function () { modal.open(btn); });
    // A page opened on a run that was over shows the button and no modal.
    wasOver = live.over();
    live.onPaint(paint);
  });
})();
