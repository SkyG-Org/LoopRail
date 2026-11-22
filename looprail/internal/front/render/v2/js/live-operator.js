// live-operator.js shows the run's operator on the live V2 page. Under each
// stop of the Line view whose step the operator wrote a note on, a line
// (.rl-op) holds the note as the run sent it, cut to 300 characters; a tap
// opens the whole note and the issues it saw, read from the run folder
// through looprailLive.note. Under #requests, a panel (.lop) says what the
// operator is doing, why it failed when it did, and its note on the run.
// When the page may ask it, the panel has a box to put a question to it,
// whose answers it lists, and once the run ended a Self-reflect, which
// shows the reflection. Everything the operator wrote is marked as its.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var opened = new Map(), full = new Map();
  var panel = null, state = null, runNote = null, form = null, box = null, send = null, said = null, answers = null;
  var reflectBox = null, reflectBtn = null, reflectSaid = null, reflection = null, asking = false;
  var STATES = { running: 'watches the run', stopped: 'stopped with the run', failed: 'failed', reflected: 'reflected on the run' };

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function mark() { return el('span', 'op-mark', 'operator'); }

  function markdown(text) {
    var md = window.looprailMarkdown;
    if (typeof md === 'function') return md(String(text || ''));
    return el('pre', 'lrq-pre', text);
  }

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
    into.replaceChildren(el('p', 'rl-opall', got.note));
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

  function ask() {
    var q = box.value;
    if (asking || !q.trim()) return;
    asking = true;
    said.textContent = '';
    paintPanel();
    var item = el('div', 'lop-qa');
    item.append(el('p', 'lop-q', q), el('p', 'lv-more', 'The operator is looking into it.'));
    answers.prepend(item);
    live.ask(q).then(function (res) {
      asking = false;
      var b = res.body || {};
      if (res.status === 200) {
        var a = el('div', 'lop-a');
        a.append(mark(), markdown(b.answer));
        if (b.path) { var p = el('p', 'lrq-meta', 'Written to '); p.append(el('code', '', b.path)); a.append(p); }
        item.lastChild.replaceWith(a);
        box.value = '';
      } else {
        item.remove();
        said.textContent = b.error || 'The operator did not answer (' + res.status + ').';
      }
      paintPanel();
    });
  }

  function reflect() {
    if (reflectBtn.disabled) return;
    reflectBtn.disabled = true;
    reflectSaid.textContent = 'The operator is looking back at the run.';
    live.reflect().then(function (res) {
      var b = res.body || {};
      if (res.status === 200) {
        reflectSaid.textContent = '';
        reflection.replaceChildren(mark(), markdown(b.reflection));
        if (b.path) { var p = el('p', 'lrq-meta', 'Written to '); p.append(el('code', '', b.path)); reflection.append(p); }
        reflection.hidden = false;
      } else {
        reflectBtn.disabled = false;
        reflectSaid.textContent = b.error || 'The operator did not reflect (' + res.status + ').';
      }
    });
  }

  function build() {
    var requests = document.getElementById('requests');
    if (!requests) return;
    panel = el('section', 'lop');
    panel.setAttribute('aria-label', 'The run\'s operator');
    panel.hidden = true;
    var head = el('h2', 'lop-head');
    state = el('span', 'lop-state');
    head.append(mark(), ' ', state);
    runNote = el('p', 'lop-note');
    form = el('form', 'lop-ask');
    form.noValidate = true;
    var lab = el('label', 'lrq-label', 'Ask the operator about the run');
    box = el('textarea', 'lrq-box lop-box');
    box.id = 'lop-box';
    box.rows = 2;
    lab.htmlFor = box.id;
    send = el('button', 'btn primary', 'Ask');
    send.type = 'submit';
    said = el('p', 'lrq-msg');
    said.setAttribute('role', 'alert');
    answers = el('div', 'lop-answers');
    form.append(lab, box, send, said);
    reflectBox = el('div', 'lop-reflect');
    reflectBtn = el('button', 'btn', 'Self-reflect');
    reflectBtn.type = 'button';
    reflectBtn.title = 'Have the operator look back at the run and say how the looprail could be faster or more reliable';
    reflectSaid = el('p', 'lrq-msg');
    reflectSaid.setAttribute('role', 'status');
    reflection = el('div', 'lop-reflection');
    reflection.hidden = true;
    reflectBox.append(reflectBtn, reflectSaid, reflection);
    panel.append(head, runNote, form, answers, reflectBox);
    requests.after(panel);
    form.addEventListener('submit', function (e) { e.preventDefault(); ask(); });
    box.addEventListener('keydown', function (e) { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); ask(); } });
    reflectBtn.addEventListener('click', reflect);
  }

  function paintPanel() {
    if (!panel) return;
    var run = live.run(), op = run.operator;
    panel.hidden = !op;
    if (!op) return;
    var words = STATES[op.state] || op.state || '';
    if (op.reflecting) words = 'reflects on the run';
    state.textContent = words + (op.state === 'failed' && op.error ? ': ' + op.error : '');
    panel.classList.toggle('is-failed', op.state === 'failed');
    runNote.textContent = op.note || '';
    runNote.hidden = !op.note;
    form.hidden = !op.ask;
    send.disabled = asking;
    var ended = live.over() && run.exit !== undefined && run.exit !== null;
    reflectBox.hidden = !(op.ask && ended) && reflection.hidden;
    reflectBtn.hidden = !(op.ask && ended);
  }

  document.addEventListener('DOMContentLoaded', function () {
    build();
    live.onPaint(function () { paintNotes(); paintPanel(); });
    document.addEventListener('looprail-line-drawn', paintNotes);
    document.addEventListener('looprail-rows', paintNotes);
  });
})();
