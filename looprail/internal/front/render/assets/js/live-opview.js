// live-opview.js draws the Ask Operator view of the live page, which
// the Ask Operator button of the header's switch opens (page.js routes
// #<view>~operator to it). The button shows only for a run with an
// operator: a dot pulses on it while the operator takes a turn, and it
// says in a few words what the turn is for. The view (.opview) holds, top
// to bottom, the operator's state and its note on the run; Now, every
// turn it takes at once, oldest first, each with its live trail, its Stop
// and, for a note turn on several steps, those steps, or that it is idle;
// Queued, the turns waiting behind them, each with Stop; the box to ask it
// a question, with a status line under it for each question it has not
// answered yet, and once the run ended a Self-reflect, with its status
// line and then the reflection; Past questions, newest first, each
// opening to its answer; and History, its other turns, each opening to
// what it gave.
// Every finished turn folds its transcript under How the operator got
// there. A question waiting shows under the ask box and never in Queued.
// Once the run ended no event names the operator's turns, so the page
// shows a question or a reflection it posted as waiting until the reply
// comes, and keeps the turn the reply names; its Stop aborts the page's
// post, which ends the turn on the server, and the turn shows as stopped.
// Once looprail stopped serving the page, the ask box and Self-reflect are
// greyed out, with a note that names looprail reflect and looprail ask.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var view = null, state = null, runNote = null, nowBody = null, queueBox = null, queueList = null;
  var form = null, box = null, send = null, said = null, pending = null;
  var reflectBox = null, reflectBtn = null, reflectSaid = null, reflectWait = null, reflection = null;
  var pastBox = null, pastList = null, histBox = null, histList = null, goneNote = null, goneSig = '';
  var REFLECT_TIP = 'Have the operator look back at the run and say how the looprail could be faster or more reliable';
  var asking = false, reflecting = false, nowSig = '', reflectSig = '';
  // posted are the turns this page asked for whose reply has not come,
  // shown as waiting once the run's events ended, by kind.
  var posted = { answer: null, reflection: null }, seq = 0;
  var STATES = { running: 'watches the run', stopped: 'stopped with the run', failed: 'failed', reflected: 'reflected on the run' };
  // ASKED are the turns a person asked for, shown under the ask box and
  // Self-reflect while they wait or run, never in Queued.
  var ASKED = { answer: true, reflection: true };

  function op() { return window.looprailOp; }

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function markdown(text) {
    var md = window.looprailMarkdown;
    if (typeof md === 'function') return md(String(text || ''));
    return el('pre', 'lrq-pre', text);
  }

  function clock(from) {
    var c = el('span', 'lop-clock', live.elapsed(from));
    c.dataset.since = from || '';
    return c;
  }

  function stopButton(t) {
    var b = el('button', 'btn lop-stop', '✕ stop');
    b.type = 'button';
    b.dataset.opStop = t.id;
    b.title = 'Stop this turn of the operator: it ends without an answer, and the operator goes on';
    return b;
  }

  function at(t) {
    var d = new Date(t.ended || t.started || t.queued);
    return isNaN(d.getTime()) ? '' : d.toLocaleTimeString();
  }

  function section(cls, title) {
    var s = el('section', 'lop-part ' + cls);
    s.append(el('h3', 'lop-sub', title));
    return s;
  }

  // post marks a turn of kind the page asked for as waiting, and returns
  // the signal that stops it. Its stop aborts the page's own post, which
  // ends the turn on the server: once the run ended the page hears no
  // events, so it never learns the turn's id to stop it by.
  function post(kind, q) {
    var now = new Date().toISOString(), halt = new AbortController();
    var t = posted[kind] = { id: 'page-' + (++seq), kind: kind, ask: q, queued: now, started: now, lines: [], page: true };
    op().onStop(t.id, function () { halt.abort(); });
    return halt.signal;
  }

  // replied keeps the turn a reply of kind names. With none, once the
  // run's events ended, it keeps what the reply holds as the turn, or a
  // stopped turn when a person stopped it.
  function replied(kind, res, text) {
    var asked = posted[kind], b = res.body || {};
    posted[kind] = null;
    if (asked) op().onStop(asked.id, null);
    var t = b.turn;
    if (!t && live.over() && asked && (res.status === 200 || b.aborted)) {
      t = { kind: kind, ask: asked.ask, queued: asked.queued, started: asked.started, ended: new Date().toISOString(), outcome: b.aborted ? 'stopped' : 'done', result: b.aborted ? '' : text };
    }
    if (t) live.keepTurn(t);
  }

  // gone says looprail stopped serving the page, so nothing here posts.
  function gone() { return !!(live.gone && live.gone()); }

  // folder is the run folder the commands of the gone note name.
  function folder() { return live.run().dir || '<run folder>'; }

  function goneTip(cmd) { return 'looprail stopped serving this page: run looprail ' + cmd + ' ' + folder() + ' instead'; }

  function ask() {
    var q = box.value;
    if (asking || gone() || !q.trim()) return;
    asking = true;
    said.textContent = '';
    var signal = post('answer', q);
    paint();
    live.ask(q, signal).then(function (res) {
      asking = false;
      var b = res.body || {};
      replied('answer', res, b.answer);
      if (res.status === 200) box.value = '';
      else if (!b.gone && !/stopped by you/.test(b.error || '')) said.textContent = b.error || 'The operator did not answer (' + res.status + ').';
      paint();
    });
  }

  function reflect() {
    if (reflecting || reflectBtn.disabled) return;
    reflecting = true;
    reflectSaid.textContent = '';
    var signal = post('reflection', '');
    paint();
    live.reflect(signal).then(function (res) {
      var b = res.body || {};
      reflecting = false;
      replied('reflection', res, b.reflection);
      if (res.status !== 200 && !b.gone && !/stopped by you/.test(b.error || '')) reflectSaid.textContent = b.error || 'The operator did not reflect (' + res.status + ').';
      paint();
    });
  }

  function build() {
    var requests = document.getElementById('requests');
    if (!requests) return;
    view = el('section', 'opview');
    view.dataset.el = 'operator';
    view.setAttribute('aria-label', 'The run\'s operator');
    view.hidden = true;
    var head = el('h2', 'lop-head');
    state = el('span', 'lop-state');
    head.append(op().mark(), ' ', state);
    runNote = el('p', 'lop-note');
    var now = section('lop-nowpart', 'Now');
    nowBody = el('div', 'lop-nowbody');
    now.append(nowBody);
    queueBox = section('lop-queue', 'Queued');
    queueList = el('ul', 'lop-queued');
    queueBox.append(queueList);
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
    pending = el('div', 'lop-pending');
    form.append(lab, box, send, said, pending);
    reflectBox = el('div', 'lop-reflect');
    reflectBtn = el('button', 'btn', 'Self-reflect');
    reflectBtn.type = 'button';
    reflectBtn.title = REFLECT_TIP;
    reflectSaid = el('p', 'lrq-msg');
    reflectSaid.setAttribute('role', 'alert');
    reflectWait = el('div', 'lop-pending');
    reflection = el('div', 'lop-reflection');
    reflection.hidden = true;
    reflectBox.append(reflectBtn, reflectSaid, reflectWait, reflection);
    pastBox = section('lop-past', 'Past questions');
    pastList = el('div', 'lop-list');
    pastBox.append(pastList);
    histBox = section('lop-hist', 'History');
    histList = el('div', 'lop-list');
    histBox.append(histList);
    goneNote = el('p', 'lop-gone');
    goneNote.setAttribute('role', 'status');
    goneNote.hidden = true;
    view.append(head, runNote, now, queueBox, goneNote, form, reflectBox, pastBox, histBox);
    requests.after(view);
    form.addEventListener('submit', function (e) { e.preventDefault(); ask(); });
    box.addEventListener('keydown', function (e) { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); ask(); } });
    reflectBtn.addEventListener('click', reflect);
  }

  function paintButtons(o, running) {
    document.querySelectorAll('.modes .opmode').forEach(function (/** @type {HTMLElement} */ a) {
      a.hidden = !o;
      var doing = /** @type {HTMLElement} */ (a.querySelector('.opdoing')), dot = a.querySelector('.opdot');
      var cur = running[0], words = cur ? op().purpose(cur) + (running.length > 1 ? ' and ' + (running.length - 1) + ' more' : '') : '';
      if (doing.textContent !== words) doing.textContent = words;
      dot.classList.toggle('is-on', !!cur);
      a.title = cur ? 'The operator is ' + words + ': watch it, ask it a question' : 'Ask the operator a question, and see what it did';
    });
  }

  // turnSig is what paintNow redraws a running turn on: a tool line ends
  // in place, as done: or failed: in place of call:.
  function turnSig(t) {
    var last = t.lines.length ? t.lines[t.lines.length - 1] : null;
    return t.id + '|' + (t.started ? 's' : '') + '|' + t.lines.length + '|' + (last ? last.n + ':' + String(last.text).slice(0, 6) + String(last.text).length : '');
  }

  // paintNow draws every running turn, oldest first, each with its live
  // trail and its own Stop. A turn whose signature did not change keeps
  // its block, and its feed where it was scrolled.
  function paintNow(o, running) {
    var stops = !!o.stop;
    var sig = running.length ? running.map(turnSig).join('/') + '|' + stops : 'idle|' + o.state;
    if (sig === nowSig) return;
    nowSig = sig;
    if (!running.length) {
      nowBody.replaceChildren(el('p', 'lop-idle', o.state === 'running' ? 'The operator is idle: it waits for the run\'s next event.' : 'The operator ' + (STATES[o.state] || o.state) + '.'));
      return;
    }
    var had = new Map();
    nowBody.querySelectorAll(':scope > .lop-run').forEach(function (/** @type {HTMLElement} */ e) { had.set(e.dataset.turn, e); });
    var scroll = [];
    var out = running.map(function (cur) {
      var s = turnSig(cur) + '|' + stops, e = had.get(cur.id);
      if (e && e.dataset.sig === s) return e;
      var old = e && e.querySelector('.lv-feed'), stuck = !old || old.scrollTop + old.clientHeight >= old.scrollHeight - 4;
      e = el('div', 'lop-run');
      e.dataset.turn = cur.id;
      e.dataset.sig = s;
      var line = el('p', 'lop-turn');
      line.append(el('strong', '', op().purpose(cur)), ' · ', clock(cur.started || cur.queued));
      if (stops) line.append(' ', stopButton(cur));
      e.append(line);
      if (cur.kind === 'answer' && cur.ask) e.append(el('p', 'lop-q', cur.ask));
      if (cur.steps && cur.steps.length > 1) {
        var on = el('ul', 'lop-steps');
        on.setAttribute('aria-label', 'The steps it writes a note on');
        cur.steps.forEach(function (s) { on.append(el('li', '', s)); });
        e.append(on);
      }
      var feed = op().trail(cur.lines, 'op|' + cur.id);
      feed.classList.add('lop-feed');
      feed.setAttribute('aria-label', 'What the operator does');
      e.append(cur.lines.length ? feed : el('p', 'lv-more', 'It is starting the turn.'));
      if (stuck && cur.lines.length) scroll.push(feed);
      return e;
    });
    nowBody.replaceChildren.apply(nowBody, out);
    scroll.forEach(function (f) { f.scrollTop = f.scrollHeight; });
  }

  function paintQueue(o, queued) {
    queueBox.hidden = !queued.length;
    queueList.replaceChildren.apply(queueList, queued.map(function (t) {
      var li = el('li', 'lop-qd');
      li.append(el('span', '', op().purpose(t)), ' · queued ', clock(t.queued));
      if (o.stop) li.append(' ', stopButton(t));
      return li;
    }));
  }

  // keepStatus fills into with a status line per turn of list, kept by its
  // id, so a line that changes crossfades in place.
  function keepStatus(into, list, o, words) {
    var had = new Map();
    into.querySelectorAll(':scope > .lop-wait').forEach(function (/** @type {HTMLElement} */ e) { had.set(e.dataset.turn, e); });
    var out = list.map(function (t) {
      var e = had.get(t.id), stops = !!o.stop || !!t.page;
      if (e && !!e.querySelector('.lop-stop') === stops) { op().paint(/** @type {HTMLElement} */ (e.querySelector('.lop-status')), t); return e; }
      e = el('div', 'lop-wait');
      e.dataset.turn = t.id;
      if (words(t)) e.append(el('p', 'lop-q', words(t)));
      e.append(op().status(t, { stop: stops }));
      return e;
    });
    into.replaceChildren.apply(into, out);
  }

  // fold is the fold of a finished turn t, made once and kept by key: its
  // line says what it was, and it opens to what it gave and its transcript.
  function fold(list, key, t, title) {
    var sig = t.outcome + '|' + t.verdict + '|' + (t.result || '').length + '|' + (t.error || '');
    var d = /** @type {HTMLDetailsElement} */ (list.querySelector(':scope > [data-key="' + key + '"]'));
    if (d && d.dataset.sig === sig) return d;
    var open = !!(d && d.open);
    d = /** @type {HTMLDetailsElement} */ (el('details', 'lop-done is-' + (t.outcome || 'ended')));
    d.dataset.key = key;
    d.dataset.sig = sig;
    d.open = open;
    var sum = el('summary');
    sum.append(el('span', 'lop-what', title), el('span', 'lop-out', op().outcome(t)), el('span', 'lop-at', at(t)));
    var body = el('div', 'lop-donebody');
    if (t.result) { var a = el('div', 'lop-a'); a.append(op().mark(), markdown(t.result)); body.append(a); }
    else if (t.outcome === 'stopped') body.append(el('p', 'lv-more', 'Stopped by you before it answered.'));
    else if (t.error) body.append(el('p', 'lrq-msg', t.error));
    else body.append(el('p', 'lv-more', 'It left nothing to show.'));
    if (t.n) body.append(op().howFold(t.n));
    d.append(sum, body);
    return d;
  }

  function title(t) {
    var on = op().nameOf(t);
    switch (t.kind) {
      case 'note': return on ? 'note on ' + on : 'note on the run';
      case 'investigation': return 'investigation of ' + (on || 'a failure');
      case 'stuck_check': return 'stuck check on ' + (on || 'a step');
      case 'reflection': return 'reflection on the run';
    }
    return t.kind;
  }

  function paintFolds(list, turns, keyOf, titleOf) {
    var out = turns.slice().reverse().map(function (t) { return fold(list, keyOf(t), t, titleOf(t)); });
    if (out.length !== list.children.length || out.some(function (e, i) { return list.children[i] !== e; })) list.replaceChildren.apply(list, out);
  }

  function paintReflection(o, waiting, done) {
    keepStatus(reflectWait, waiting, o, function () { return ''; });
    var last = done.length ? done[done.length - 1] : null;
    var sig = last ? (last.n || last.id) + '|' + (last.result || '').length : '';
    if (sig !== reflectSig) {
      reflectSig = sig;
      if (last && last.result) {
        reflection.replaceChildren(op().mark(), markdown(last.result));
        if (last.n) reflection.append(op().howFold(last.n));
      }
      reflection.hidden = !(last && last.result);
    }
    var ended = live.over() && live.run().exit !== undefined && live.run().exit !== null, off = gone();
    reflectBtn.hidden = !(o.ask && ended);
    reflectBtn.disabled = off || reflecting || waiting.length > 0 || !!o.reflecting;
    reflectBtn.title = off ? goneTip('reflect') : REFLECT_TIP;
    reflectBox.hidden = reflectBtn.hidden && reflection.hidden && !waiting.length;
  }

  // paintGone greys out the ask box once looprail stopped serving the
  // page, and says what to run instead in a note above it.
  function paintGone(o) {
    var off = gone() && !!o.ask;
    box.disabled = off;
    send.title = off ? goneTip('ask') : '';
    form.classList.toggle('is-gone', off);
    goneNote.hidden = !off;
    var sig = off ? folder() : '';
    if (sig === goneSig) return;
    goneSig = sig;
    goneNote.replaceChildren();
    if (off) goneNote.append('looprail stopped serving this page. Run ', el('code', '', 'looprail reflect ' + folder()), ' (or ', el('code', '', 'looprail ask'), ') instead.');
  }

  function paint() {
    if (!view || !op()) return;
    var run = live.run(), o = run.operator, w = live.work() || { current: null, running: [], queue: [] }, running = w.running || [];
    paintButtons(o, running);
    view.hidden = !o;
    if (!o) return;
    var words = STATES[o.state] || o.state || '';
    if (o.reflecting) words = 'reflects on the run';
    state.textContent = words + (o.state === 'failed' && o.error ? ': ' + o.error : '');
    view.classList.toggle('is-failed', o.state === 'failed');
    runNote.textContent = o.note || '';
    runNote.hidden = !o.note;
    paintNow(o, running);
    var all = running.concat(w.queue || []);
    // With the run's events ended, the page's own posts are all it knows
    // of what waits.
    if (live.over()) all = all.concat([posted.answer, posted.reflection].filter(Boolean));
    paintQueue(o, (w.queue || []).filter(function (t) { return !ASKED[t.kind]; }));
    form.hidden = !o.ask;
    send.disabled = asking || gone();
    paintGone(o);
    keepStatus(pending, all.filter(function (t) { return t.kind === 'answer'; }), o, function (t) { return t.ask || ''; });
    var turns = live.turns();
    paintReflection(o, all.filter(function (t) { return t.kind === 'reflection'; }), turns.filter(function (t) { return t.kind === 'reflection'; }));
    var asked = turns.filter(function (t) { return t.kind === 'answer'; }), rest = turns.filter(function (t) { return t.kind !== 'answer'; });
    pastBox.hidden = !asked.length;
    paintFolds(pastList, asked, function (t) { return 'a' + (t.n || t.id); }, function (t) { return t.ask || 'A question'; });
    histBox.hidden = !rest.length;
    paintFolds(histList, rest, function (t) { return 'h' + (t.n || t.id); }, title);
  }

  window.LooprailKit.ready(function () {
    build();
    live.onOperator(paint);
    live.onPaint(function (paths, all) { if (all) paint(); });
  });
})();
