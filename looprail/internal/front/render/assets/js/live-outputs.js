// live-outputs.js shows what the run produced on the live page, once the run
// is over: the looprail's own outputs, by name, as the run's done event
// carries them. A run that did not pass shows the outputs its passed steps set.
// While the run goes, and when the looprail declares none or none has a
// value, it shows nothing. Otherwise the run bar gets an Outputs (n)
// button, beside the words that say the run is over, which stays for as
// long as the page is open, also once looprail stopped serving it. The
// button opens the Outputs modal: a row per output, its name, a Copy
// button and its value whole, which scrolls, prose that is mostly text
// agent steps gave as Markdown, any other string as it is and anything else as pretty
// JSON; Copy all, which copies every output as
// one pretty JSON object keyed by name; and Close, where focus lands.
// Focus goes back to the button once it closes. When the page sees the run
// end with outputs, the modal goes into the shell's queue, and opens by
// itself at most once per page: at once when no modal or dialog is open,
// else once the page is free and its turn comes. A page opened on a run
// that was already over shows the button only. The modal is a small,
// green one of the shell window.looprailModal, made at ready time with the
// data-el run-outputs: the shell gives the overlay, the dialog, the focus
// trap, Esc and the scrim's click, and this script draws inside its head,
// body and foot.
(function () {
  'use strict';
  var live = window.looprailLive;
  var KEY = 'run-outputs';
  var open = null, modal = null, outputs = {}, names = [], shown = '', going = false, queued = false;

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  function button(words, cls) {
    var b = el('button', cls, words);
    b.type = 'button';
    return b;
  }

  // text is a value whole: a string as it is, anything else as JSON.
  function text(v) {
    if (typeof v === 'string') return v;
    try { return JSON.stringify(v, null, 2); } catch (e) { return String(v); }
  }

  // all is every output as one pretty JSON object keyed by name.
  function all() {
    var o = {};
    names.forEach(function (n) { o[n] = outputs[n]; });
    try { return JSON.stringify(o, null, 2); } catch (e) { return String(o); }
  }

  // copier makes b copy what() on a click, and say whether it did.
  function copier(b, what) {
    var words = b.textContent;
    b.addEventListener('click', function () {
      window.LooprailKit.copy(what()).then(function (ok) {
        b.textContent = ok ? 'Copied' : 'Select and copy';
        setTimeout(function () { b.textContent = words; }, 1500);
      });
    });
    return b;
  }

  // agentTexts are the prose texts the agent steps of the run gave, each
  // once and the longest first: the output and the outputs of a step, of
  // each of its earlier attempts and of each of their items.
  function agentTexts() {
    var seen = {}, out = [], prose = window.looprailMarkdown.prose;
    function add(s) {
      if (!prose(s)) return;
      var t = s.trim();
      if (!seen[t]) { seen[t] = true; out.push(t); }
    }
    function gave(src) {
      if (!src) return;
      add(src.output);
      var o = src.outputs || {};
      Object.keys(o).forEach(function (k) { add(o[k]); });
    }
    live.all().forEach(function (v) {
      if (!/^agent/.test(v.kind || '')) return;
      [v].concat(v.attempts || []).forEach(function (a) {
        gave(a);
        (a.items || []).forEach(gave);
      });
    });
    return out.sort(function (a, b) { return b.length - a.length; });
  }

  // agentSaid says whether value is prose that agent steps of the run gave:
  // at least half of it is their texts, so an output a template makes of
  // one or more of them, with a few words around, renders too. An output
  // carries no step, so a log or a shell step's words, which Markdown
  // would mangle, show as they are, also when they quote an agent's line.
  // texts are agentTexts(), made once for every output of a draw.
  function agentSaid(value, texts) {
    if (!window.looprailMarkdown.prose(value)) return false;
    var rest = value.trim(), whole = rest.length, said = 0;
    texts.forEach(function (t) {
      var at = rest.indexOf(t);
      if (at < 0) return;
      said += t.length;
      rest = rest.slice(0, at) + rest.slice(at + t.length);
    });
    return said * 2 >= whole;
  }

  function row(name, texts) {
    var whole = text(outputs[name]);
    var r = el('div', 'rout');
    r.dataset.output = name;
    var copy = copier(button('Copy', 'btn rout-copy'), function () { return whole; });
    copy.title = 'Copy the value of ' + name;
    copy.setAttribute('aria-label', copy.title);
    var value = agentSaid(outputs[name], texts) ? window.looprailMarkdown(whole, { cls: 'rout-value' }) : el('pre', 'rout-value', whole);
    value.tabIndex = 0;
    value.setAttribute('aria-label', 'The value of ' + name);
    r.append(el('code', 'rout-name', name), copy, value);
    return r;
  }

  function draw() {
    var n = names.length, end = live.end();
    var how = end === 'failed' ? 'failed' : end === 'cancelled' || end === 'interrupted' ? 'was ' + end : '';
    var sub = (n === 1 ? '1 output' : n + ' outputs') + (how ? ', set by the steps that passed before the run ' + how : ' of the run');
    var title = el('h2', 'rout-title', 'Outputs');
    title.id = 'rout-title';
    modal.head.replaceChildren(title, el('p', 'rout-sub', sub));
    var texts = names.length ? agentTexts() : [];
    modal.body.replaceChildren.apply(modal.body, names.map(function (n) { return row(n, texts); }));
  }

  function paint() {
    var run = live.run(), over = live.over();
    // The run view is a placeholder in the state starting until the first
    // snapshot: a page that sees running saw the run go.
    if (!over && run.state === 'running') going = true;
    var o = over && run.outputs && typeof run.outputs === 'object' ? run.outputs : {};
    var ns = Object.keys(o).sort();
    var key = JSON.stringify([run.exit, live.end(), ns.map(function (n) { return [n, o[n]]; })]);
    if (key !== shown) {
      shown = key;
      outputs = o;
      names = ns;
      open.hidden = !names.length;
      open.textContent = 'Outputs (' + names.length + ')';
      draw();
      if (!names.length) {
        window.looprailModal.queue.remove(KEY);
        modal.close(true);
      }
    }
    // The page saw the run end with outputs: the modal opens by itself, once.
    if (names.length && going && !queued) {
      queued = true;
      window.looprailModal.queue.add(KEY, function () { if (names.length) modal.open(null); });
    }
  }

  // This script loads before live-modal.js, so it makes its modal at ready
  // time, never as it loads.
  window.LooprailKit.ready(function () {
    var bar = document.getElementById('runbar'), words = bar && bar.querySelector('.runtext');
    if (!live || !words || !window.looprailModal) return;
    modal = window.looprailModal.make({
      el: 'run-outputs', tint: 'out', label: 'rout-title', close: '.rout-close',
      cls: { head: 'rout-head', body: 'rout-body', foot: 'rout-foot' },
      fallback: function () { return open; }
    });
    var close = button('Close', 'btn primary rout-close');
    close.addEventListener('click', function () { modal.close(); });
    var copyAll = copier(button('Copy all', 'btn rout-all'), all);
    copyAll.title = 'Copy every output as one JSON object keyed by name';
    modal.foot.append(copyAll, close);
    open = button('Outputs (0)', 'btn runouts-open');
    open.title = 'Show what the run produced';
    open.setAttribute('aria-haspopup', 'dialog');
    open.hidden = true;
    open.addEventListener('click', function () { modal.open(open); });
    words.after(open);
    live.onPaint(paint);
  });
})();
