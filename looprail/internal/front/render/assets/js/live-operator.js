// live-operator.js shows the run's operator's notes on the live page.
// Under each stop of the Line view whose step the operator wrote a note
// on, a line (.rl-op) holds the note as the run sent it, cut to 300
// characters; a tap opens the whole note and the issues it saw, read from
// the run folder through looprailLive.note. Everything the operator wrote
// is marked as its. live-opview.js shows the rest of what it does.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var opened = new Map(), full = new Map();

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function mark() { return el('span', 'op-mark', 'operator'); }

  // noted is the step view at path whose note shows: the newest execution
  // with one.
  function noted(path) {
    var x = live.executions(path).filter(function (v) { return v.note; });
    return x.length ? x[x.length - 1] : null;
  }

  // whole draws the whole note of v in into, read once per note.
  function whole(v, into) {
    var key = v.name + '\n' + v.note, got = full.get(key);
    if (got) { fillWhole(into, got); return; }
    into.replaceChildren(el('p', 'lv-more', 'Reading the note.'));
    live.note(v.name).then(function (res) {
      var b = res.body || {};
      got = res.status === 200 ? { note: b.note || v.note, issues: b.issues || [] } : { note: v.note, issues: [], error: b.error };
      if (res.status === 200) full.set(key, got);
      if (into.isConnected) fillWhole(into, got);
    });
  }

  function fillWhole(into, got) {
    into.replaceChildren(window.looprailMarkdown(got.note, { cls: 'rl-opall' }));
    if (got.issues.length) {
      var ul = el('ul', 'rl-opissues');
      got.issues.forEach(function (t) { ul.append(el('li', '', t)); });
      into.append(el('p', 'rl-opsub', 'Issues seen'), ul);
    } else if (!got.error) into.append(el('p', 'rl-opsub', 'Issues seen: none.'));
    if (got.error) into.append(el('p', 'lv-more', 'The page has only this much of it: ' + got.error));
  }

  function paintNotes() {
    var root = document.querySelector('.railhost .line');
    if (!root) return;
    root.querySelectorAll('.rl-item[data-path]').forEach(function (/** @type {HTMLElement} */ it) {
      var path = it.dataset.path, v = noted(path), line = /** @type {HTMLElement} */ (it.querySelector(':scope > .rl-op'));
      if (!v) { if (line) line.remove(); return; }
      if (!line) {
        line = el('div', 'rl-op');
        line.dataset.el = 'notes';
        var b = el('button', 'rl-opnote');
        b.type = 'button';
        b.title = 'The operator\'s note on this step: open it whole';
        b.append(mark(), el('span', 'rl-optext'));
        line.append(b);
        it.querySelector(':scope > .rl-row').after(line);
      }
      var btn = /** @type {HTMLElement} */ (line.querySelector('.rl-opnote')), open = !!opened.get(path);
      line.querySelector('.rl-optext').textContent = v.note;
      btn.setAttribute('aria-expanded', String(open));
      var body = /** @type {HTMLElement} */ (line.querySelector('.rl-opbody'));
      if (!open) { if (body) body.remove(); return; }
      if (body && body.dataset.sig === v.name + '\n' + v.note) return;
      if (!body) { body = el('div', 'rl-opbody'); line.append(body); }
      body.dataset.sig = v.name + '\n' + v.note;
      whole(v, body);
    });
  }

  document.addEventListener('click', function (e) {
    var b = e.target instanceof Element && e.target.closest('.rl-opnote');
    if (!b) return;
    var it = /** @type {HTMLElement} */ (b.closest('.rl-item[data-path]'));
    if (!it) return;
    e.preventDefault();
    opened.set(it.dataset.path, !opened.get(it.dataset.path));
    paintNotes();
  });

  window.LooprailKit.ready(function () {
    live.onPaint(paintNotes);
    document.addEventListener('looprail-line-drawn', paintNotes);
    document.addEventListener('looprail-rows', paintNotes);
  });
})();
