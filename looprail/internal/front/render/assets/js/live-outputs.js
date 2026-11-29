// live-outputs.js shows what the run produced on the live page, once the run
// is over: the looprail's own outputs, by name, as the run's done event
// carries them, each with its value whole and a button that copies it. A
// run that failed shows the outputs its passed steps set. The section
// stays hidden while the run goes on, and when the looprail declares none
// or none has a value.
(function () {
  'use strict';
  var live = window.looprailLive;
  var box = null, shown = '';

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

  function row(name, value) {
    var whole = text(value);
    var r = el('div', 'rout');
    r.dataset.output = name;
    var copy = el('button', 'btn rout-copy', 'Copy');
    copy.type = 'button';
    copy.title = 'Copy the value of ' + name;
    copy.setAttribute('aria-label', copy.title);
    copy.addEventListener('click', function () {
      window.LooprailKit.copy(whole).then(function (ok) {
        copy.textContent = ok ? 'Copied' : 'Select and copy';
        setTimeout(function () { copy.textContent = 'Copy'; }, 1500);
      });
    });
    var pre = el('pre', 'rout-value', whole);
    r.append(el('code', 'rout-name', name), copy, pre);
    return r;
  }

  function paint() {
    var run = live.run(), outputs = live.over() ? run.outputs : null;
    var names = outputs ? Object.keys(outputs).sort() : [];
    var key = JSON.stringify(names.map(function (n) { return [n, outputs[n]]; }));
    if (key === shown) return;
    shown = key;
    box.hidden = !names.length;
    var rows = names.map(function (n) { return row(n, outputs[n]); });
    box.replaceChildren.apply(box, [el('h2', 'rout-title', 'Outputs')].concat(rows));
  }

  window.LooprailKit.ready(function () {
    box = document.getElementById('runouts');
    if (!live || !box) return;
    live.onPaint(paint);
  });
})();
