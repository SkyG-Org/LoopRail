// live.js is the core of the live page: it follows the run's events from
// events, beside the page, holds the run's state, paints the run bar, the
// tab's icon, the run's title and the run folder, and posts what a person does to reply:
// each answer, input and continue, a pause, resume or kill, and a question,
// a Self-reflect or a stop to the run's operator. It reads what the events
// point to from content: a page of the run's records, the operator's whole
// note on a step, a turn's transcript, a shell step's output and a brief.
// It draws the looprail from the run's design event through the drawers
// registered with onDesign, then starts the page's other scripts, so no
// script waits on the looprail file. It paints no node, row, request or
// card: the other live scripts do, through window.looprailLive, which is
// defined as this file is read, so they can register at once.
//
//   design()              The run's design event, as the runner sent it,
//                         null until it came: looprail, description, path,
//                         state (the entries of its [state]: name, type,
//                         description, default, values, items), steps
//                         (step, kind, description, needs, on_fail,
//                         for_each, brief, agents, state, state_file,
//                         takes: [{ step, output }], runs: { looprail,
//                         description, path, state, state_outputs }),
//                         agents (name, lifetime, llm: [{ provider, model,
//                         command }], files) and limits.
//   kinds()               The home's kind limits, by kind.
//   onDesign(fn)          Registers fn(design), called once, when the
//                         design came, before the page's scripts start. A
//                         promise fn returns holds them back until it
//                         settles. A run that ended with no design starts
//                         them with nothing drawn.
//   run()                 The run view: state, loop, title (the run's title
//                         its operator set), dir, checkpoint, exit,
//                         verdict, resume, changes, inputs, pause (pausing
//                         or paused while a person has the run paused),
//                         controls (whether the page may pause, resume and
//                         kill the run), control_note and operator: the
//                         run's operator, with its state, error, note on
//                         the run, ask (whether the page may ask it and,
//                         once the run ended, have it reflect) and
//                         reflecting.
//   step(name)            The step view an event named, as checks[1]/probe,
//                         or of an earlier loop of a looprail step above
//                         it, by its loop path, as checks@1[1]/probe.
//   all()                 Every step view, in the order they arrived.
//   executions(path)      The step views drawn at a page path, as
//                         checks/probe, in the order they arrived: those of
//                         the latest loop of each looprail step above them.
//                         The server moves a view of a loop before under
//                         its loop path and dispatches looprail-moved on
//                         document, with detail { from, to }.
//   status(path)          asking when a request names the path, else the
//                         first of running, failed, pending, passed, skipped
//                         any execution is in, else null.
//   requests()            The open requests, in the order they arrived.
//   limits()              The limits in use.
//   over()                Whether the run ended or looprail left.
//   gone()                Whether looprail stopped serving the page: its
//                         events, which stay open after the run ended,
//                         dropped once it was over, or a post or a read
//                         failed to reach it then. The page never
//                         reconnects, and the scripts grey out what
//                         would post.
//   following()           Whether Follow live is on.
//   onPaint(fn)           Registers fn(paths, all), called once per animation
//                         frame after any change, with the set of paths that
//                         changed, and all true after a snapshot or a run or
//                         limits change. A request with no path changes no
//                         path, so a painter of requests reads requests().
//   answer(id, body)      Posts body with the id to reply as an answer, as
//                         JSON, and resolves to { status, body }. It never
//                         throws. A post of any kind that cannot reach
//                         looprail once the run is over marks the page
//                         gone, and resolves to status 0 with body.gone
//                         set.
//   control(action)       Posts { action } to reply as a control, as pause,
//                         resume or kill, and resolves to { status, body }.
//                         It never throws.
//   ask(question, signal) Posts { question } to reply as the operator's ask,
//                         and resolves to { status, body }, body.answer the
//                         operator's.
//   reflect(signal)       Posts the operator's reflect to reply, and
//                         resolves to { status, body }, body.reflection the
//                         operator's. With signal, an
//                         AbortSignal, aborting either cancels its turn on
//                         the server and resolves to status 0 with
//                         body.aborted set.
//   note(step)            Gets the operator's whole note on step, the run's
//                         for '', and resolves to { status, body }, with
//                         body.note and body.issues. None of the three
//                         throws.
//   answerAt(path, item)  Dispatches the cancellable looprail-answer on
//                         document with { path, item }, for the script that
//                         shows requests. Returns whether one took it.
//   says(status)          The words the page shows for a status.
//   again(v)              Whether the step view v ran before the run it is
//                         on, as the server heard: a run it keeps, one it
//                         no longer keeps, or one a send-back cut short. A
//                         run the engine began that never started, as one
//                         that waited for a slot or was skipped, is none.
//   elapsed(from, to)     The time the page shows between two times, to now
//                         without to.
//   records()             The newest log records the page holds, at most
//                         RECORDS, oldest first: the snapshot's and each
//                         record event's, as the server sent them.
//   onRecord(fn)          Registers fn(record), called once per record in
//                         the order they arrive, from now on. A snapshot
//                         after a reconnect hands on only the records it
//                         did not hand on before, by their id. A record
//                         repaints nothing: a listener paints what it needs.
//   work()                What the run's operator does now, null while the
//                         page heard of no operator: running, every turn
//                         it takes at once, oldest first, each with the
//                         lines it has so far; current, the oldest of
//                         them or null; and queue, the turns waiting
//                         behind them. A turn has id, n, kind (note,
//                         stuck_check, investigation, answer or
//                         reflection), step, item, steps (the steps of a
//                         note turn that writes a note on several), ask,
//                         queued and started; a line n, kind and text.
//   turns()               The operator's turns that ended, oldest first,
//                         with ended, outcome (done, stopped, cancelled,
//                         ran_out or failed), verdict, result and error.
//   onOperator(fn)        Registers fn(), called once per animation frame
//                         after the operator's work or turns changed, and
//                         after a snapshot or a run change.
//   keepTurn(t)           Keeps the turn t that ended as turns() does, for
//                         a turn an ask or a reflect answered with once
//                         the run's events ended.
//   stop(id)              Posts { id } to reply as the operator's stop, to
//                         end or drop the operator's turn id, and resolves
//                         to { status, body }.
//   transcript(n)         Gets the transcript of the operator's turn n,
//                         and resolves to { status, body }, with
//                         body.transcript. Neither throws.
//   output(step, item)    Gets the whole output.log of a shell step, or of
//                         its item, and resolves to { status, body }, with
//                         body.output. It never throws.
//   brief(path)           Gets the brief the design names at path, and
//                         resolves to { status, body }, with body.brief.
//                         It never throws.
//   content(of, params)   Gets the content of a kind from content, with
//                         params, and resolves to { status, body }. It
//                         never throws.
//   states()              The state view of every run that keeps a state,
//                         in the order they first came: the snapshot's
//                         states and each state message's, by key. A view
//                         is { key, prefix, values, changes, entries,
//                         units }: key the loop path of the run, '' for
//                         the run itself, as ticket@1[1]/checks@2/; prefix
//                         the prefix its steps show under, as
//                         ticket[1]/checks/; values the whole state now;
//                         changes how many since the run started; entries
//                         the entries a step changed, each { changes,
//                         writers, last: { step, loop, item, op, at } };
//                         units one row per run of a step, or of an item,
//                         that changed it: { step, loop, item, changes:
//                         { <entry>: n } }. A reconnect's snapshot
//                         replaces them. A step view, its attempts and its
//                         items name in start_state the state that run saw
//                         at its start, which content('state', { path })
//                         reads.
//   state(key)            The state view of the run key, or null.
//   onState(fn)           Registers fn(view, fresh), called once per state
//                         view that came or changed, fresh when the page
//                         held none of its key, from now on. A snapshot
//                         calls it for the views it changed. A state view
//                         also repaints the paths of its looprail step and
//                         of the steps that wrote it.
//   since()               When the page began to hold every record the run
//                         writes: 0 when it saw the run from its start, as
//                         when the first snapshot held fewer records than
//                         the server keeps, else the time of the oldest
//                         record of the snapshot that began it, again after
//                         a reconnect that may have lost some.
//
// After the painters ran it dispatches looprail-update on document.
(function () {
  'use strict';
  var steps = new Map(), byPath = new Map(), open = new Map(), painters = [];
  var run = { state: 'starting' }, limits = {}, over = false, gone = false, follow = true;
  var seen = false, connected = false, lost = false, lastEvent = 0, src = null;
  var dirty = new Set(), all = false, queued = false;
  var bar = null, pill = null, text = null, clock = null, freshness = null;
  // favicon is the tab's icon link and bot the icon it was served with;
  // ran is whether a run event came.
  var favicon = null, bot = '', ran = false;
  // RECORDS is how many records the page holds, KEPT how many the server's
  // snapshot carries, and IDS how many ids it remembers to seed again.
  var RECORDS = 50, KEPT = 10, IDS = 500;
  var tail = [], handed = new Set(), hearers = [], begun = null;
  // OPLINES is how many lines of the operator's current turn the page
  // keeps, as the server does.
  var work = null, turns = [], opPainters = [], opDirty = false, OPLINES = 200;
  // drawn is the design the page drew, started whether the page's scripts
  // started.
  var drawn = null, kinds = {}, drawers = [], started = false;
  // states are the state views by key, and stateHearers the listeners of
  // onState.
  var states = new Map(), stateHearers = [];

  // GONE is what the page says once looprail stopped serving it.
  var GONE = 'looprail stopped serving this page.';

  var label = { asking:'needs input', pending: 'waiting', running: 'running', passed: 'passed', failed: 'failed', skipped: 'skipped' };
  var order = ['running', 'failed', 'pending', 'passed', 'skipped'];
  function says(status) { return label[status] || status; }
  function again(v) { return !!v && ((v.attempts || []).length > 0 || !!v.dropped || (v.cut || []).length > 0); }

  function elapsed(from, to) {
    if (!from) return '';
    var s = Math.max(0, Math.round(((to ? new Date(to) : new Date()).getTime() - new Date(from).getTime()) / 1000));
    if (s < 60) return s + 's';
    var m = Math.floor(s / 60);
    if (m < 60) return m + 'm ' + (s % 60) + 's';
    return Math.floor(m / 60) + 'h ' + (m % 60) + 'm';
  }

  function count(n) {
    if (n < 1000) return String(n);
    if (n < 1e6) return (n / 1000).toFixed(1) + 'k';
    return (n / 1e6).toFixed(2) + 'M';
  }

  function tokens(t) {
    var parts = [];
    if (t.in || t.out) parts.push(count(t.in) + ' in / ' + count(t.out) + ' out');
    if (t.context) parts.push(count(t.context) + ' context');
    return parts.join(', ');
  }

  function changes(c) {
    if (!c) return '';
    var edited = c.files_edited ? c.files_edited + (c.files_edited === 1 ? ' file edited, ' : ' files edited, ') : '';
    return '+' + c.added + ' -' + c.removed + ', ' + edited + c.files_read + (c.files_read === 1 ? ' file read' : ' files read');
  }

  function executions(path) {
    return Array.from(byPath.get(path) || []).map(function (n) { return steps.get(n); });
  }

  function status(path) {
    var asking = false;
    open.forEach(function (r) { if (r.path === path) asking = true; });
    if (asking) return 'asking';
    var states = executions(path).map(function (v) { return v.status; });
    for (var i = 0; i < order.length; i++) if (states.indexOf(order[i]) >= 0) return order[i];
    return null;
  }

  function queue() {
    if (queued) return;
    queued = true;
    requestAnimationFrame(flush);
  }

  function touch(path) {
    if (path) dirty.add(path);
    queue();
  }

  function repaint() {
    all = true;
    queue();
  }

  function flush() {
    queued = false;
    if (!bar || !started) return;
    var paths = new Set(dirty), full = all;
    dirty.clear();
    all = false;
    paintBar();
    paintIcon();
    paintWhere();
    painters.forEach(function (fn) {
      try { fn(paths, full); } catch (e) { setTimeout(function () { throw e; }); }
    });
    if (opDirty || full) {
      opDirty = false;
      opPainters.forEach(function (fn) {
        try { fn(); } catch (e) { setTimeout(function () { throw e; }); }
      });
    }
    document.dispatchEvent(new Event('looprail-update'));
  }

  // keep takes a step view as the server sent it. Its item lines are the
  // server's whole record of them: a view with none has none, as after a
  // reset cut a loop short, so the page never keeps an earlier loop's.
  // A view of an earlier loop of a looprail step above it is named by its
  // loop path and drawn at no page path: looprailLoops draws it.
  function keep(v) {
    var old = steps.get(v.name);
    if (old && !v.recent) v.recent = old.recent;
    if (old && old.tools && !v.tools) v.tools = old.tools;
    steps.set(v.name, v);
    if (!v.earlier) {
      if (!byPath.has(v.path)) byPath.set(v.path, new Set());
      byPath.get(v.path).add(v.name);
    }
    touch(v.path);
  }

  // moved drops the view of a step whose looprail step went on to its
  // next loop: the server sends it again under its loop path, to, and the
  // loop that runs now starts the step afresh. The records held are its
  // new name's, and looprail-moved tells the page's other scripts.
  function moved(from, to) {
    var v = steps.get(from);
    steps.delete(from);
    if (v && byPath.has(v.path)) byPath.get(v.path).delete(from);
    tail.forEach(function (r) { if (r.step === from) r.step = to; });
    if (v) touch(v.path);
    document.dispatchEvent(new CustomEvent('looprail-moved', { detail: { from: from, to: to } }));
  }

  // join adds a line to lines, keeping the last most: a thought or message
  // arrives in chunks, which join the line before them.
  function join(r, line, most) {
    var last = r[r.length - 1];
    var chunk = line.kind === 'thought' || line.kind === 'message';
    if (chunk && last && last.kind === line.kind && last.item === line.item) last.text = (last.text + line.text).slice(-4000);
    else r.push({ item: line.item, kind: line.kind, text: line.text });
    if (r.length > most) r.splice(0, r.length - most);
  }

  // live joins a line to its step's recent lines and, for an item of a
  // for_each step, to the item's own lines, as the server keeps them.
  function live(name, line) {
    var v = steps.get(name);
    if (!v || !line) return;
    if (line.kind === 'tool' && line.text.indexOf('call: ') === 0) v.tools = (v.tools || 0) + 1;
    join(v.recent || (v.recent = []), line, 80);
    if (line.item !== undefined && line.item !== null) {
      var by = v.lines || (v.lines = {});
      join(by[line.item] || (by[line.item] = []), line, 40);
    }
    touch(v.path);
  }

  // noted puts the operator's latest note on a step on its view.
  function noted(name, note) {
    var v = steps.get(name);
    if (!v) return;
    v.note = note;
    touch(v.path);
  }

  function opTouch() {
    opDirty = true;
    queue();
  }

  // working takes the operator's work: each running turn keeps the lines it
  // has while it stays the same turn. An older runner names only current.
  function working(w) {
    w = w || {};
    var had = new Map();
    if (work) work.running.forEach(function (t) { had.set(t.id, t); });
    var running = (w.running && w.running.length ? w.running : w.current ? [w.current] : []).map(function (t) {
      if (!t.lines) t.lines = had.has(t.id) ? had.get(t.id).lines : [];
      return t;
    });
    work = { current: running[0] || null, running: running, queue: w.queue || [] };
    opTouch();
  }

  // opLine replaces line n of the running turn id, or adds it.
  function opLine(id, line) {
    var cur = work && work.running.filter(function (t) { return t.id === id; })[0];
    if (!cur || !line) return;
    var at = -1;
    for (var i = cur.lines.length - 1; i >= 0; i--) if (cur.lines[i].n === line.n) { at = i; break; }
    if (at >= 0) cur.lines[at] = line;
    else {
      cur.lines.push(line);
      if (cur.lines.length > OPLINES) cur.lines.splice(0, cur.lines.length - OPLINES);
    }
    opTouch();
  }

  // turned keeps a turn that ended, in place of the one of its number.
  function turned(t) {
    if (!t) return;
    if (t.n) turns = turns.filter(function (x) { return x.n !== t.n; });
    turns.push(t);
    if (!work) work = { current: null, running: [], queue: [] };
    opTouch();
  }

  function addRequest(r) {
    var had = open.get(r.id);
    open.set(r.id, r);
    if (had && had.path) touch(had.path);
    touch(r.path);
  }

  function closeRequest(id) {
    var r = open.get(id);
    open.delete(id);
    touch(r && r.path);
  }

  // idOf is a record's identity: its id, else, from a server that sends
  // none, its prefixed step and seq.
  function idOf(r) { return r.id ? String(r.id) : r.step + '#' + r.seq; }

  // record keeps r among the newest records and hands it on, unless it was
  // handed on before.
  function record(r) {
    if (!r) return;
    var id = idOf(r);
    if (handed.has(id)) return;
    handed.add(id);
    if (handed.size > IDS) handed.delete(handed.values().next().value);
    tail.push(r);
    if (tail.length > RECORDS) tail.splice(0, tail.length - RECORDS);
    hearers.forEach(function (fn) {
      try { fn(r); } catch (e) { setTimeout(function () { throw e; }); }
    });
  }

  // seed hands on a snapshot's records. A snapshot that shares no record
  // with what the page held, and is as full as the server keeps, may follow
  // a gap, so the page holds every record only from its oldest.
  function seed(list) {
    var full = list.length >= KEPT, met = list.some(function (r) { return handed.has(idOf(r)); });
    if (begun === null) begun = full ? Date.parse(list[0].at) || 0 : 0;
    else if (full && !met) begun = Date.parse(list[0].at) || begun;
    list.forEach(record);
  }

  // pathOf is the page path of a step or prefix, as ticket/checks for
  // ticket@1[1]/checks@2/.
  function pathOf(name) { return String(name || '').replace(/@\d+/g, '').replace(/\[\d+\]/g, '').replace(/\/$/, ''); }

  // stated keeps a run's state view, touches the paths of its looprail
  // step and of the steps that wrote it, and tells the listeners, unless
  // held says the page held the same view.
  function stated(s, held) {
    if (!s || typeof s.key !== 'string') return;
    var had = held ? held.get(s.key) : states.get(s.key);
    states.set(s.key, s);
    if (had && JSON.stringify(had) === JSON.stringify(s)) return;
    touch(pathOf(s.prefix));
    Object.keys(s.entries || {}).forEach(function (e) {
      (s.entries[e].writers || []).forEach(function (w) { touch(pathOf(w)); });
    });
    stateHearers.forEach(function (fn) {
      try { fn(s, !had); } catch (e) { setTimeout(function () { throw e; }); }
    });
  }

  // designed draws the run's design, once, and then starts the page's
  // scripts.
  function designed(d) {
    if (drawn || !d) return;
    drawn = d;
    var held = drawers.map(function (fn) {
      try { return fn(d); } catch (e) { setTimeout(function () { throw e; }); return null; }
    });
    Promise.all(held).catch(function () { return null; }).then(begin);
  }

  function begin() {
    if (started) return;
    started = true;
    window.LooprailKit.start();
    repaint();
    opTouch();
  }

  function snapshot(m) {
    if (m.kinds) kinds = m.kinds;
    designed(m.design);
    steps.forEach(function (v) { dirty.add(v.path); });
    open.forEach(function (r) { if (r.path) dirty.add(r.path); });
    steps.clear();
    byPath.clear();
    open.clear();
    run = m.run || { state: 'starting' };
    ran = !!m.run;
    limits = m.limits || {};
    (m.steps || []).forEach(keep);
    (m.requests || []).forEach(addRequest);
    var held = new Map(states);
    states.clear();
    (m.states || []).forEach(function (s) { stated(s, held); });
    seed(m.records || []);
    turns = m.turns || [];
    work = null;
    if (m.work) working(m.work);
    ended();
    repaint();
  }

  function ended() {
    if (run.state !== 'done') return;
    over = true;
    if (!drawn) begin();
    Array.from(open.keys()).forEach(closeRequest);
    document.body.classList.add('over');
  }

  // unserved marks the page as no longer served: once the run is over, its
  // events dropping, or a post failing to reach looprail, says the process
  // is gone. The page does not reconnect.
  function unserved() {
    if (gone) return;
    gone = true;
    connected = false;
    if (src) src.close();
    document.body.classList.add('gone');
    paintIcon();
    repaint();
    opTouch();
  }

  function receive(m) {
    switch (m.type) {
      case 'snapshot': snapshot(m); break;
      case 'design': designed(m.design); break;
      case 'step': if (m.step) keep(m.step); break;
      case 'moved': moved(m.name, m.to); break;
      case 'live': live(m.name, m.line); break;
      case 'note': noted(m.name, m.note); break;
      case 'request': if (m.request) addRequest(m.request); break;
      case 'closed': closeRequest(m.id); break;
      case 'limits': limits = m.limits || {}; repaint(); break;
      case 'run': if (m.run) { run = m.run; ran = true; } ended(); repaint(); break;
      case 'record': record(m.record); break;
      case 'state': stated(m.state, null); queue(); break;
      case 'op_work': working(m.work); break;
      case 'op_line': opLine(m.id, m.op_line); break;
      case 'op_turn': turned(m.turn); break;
    }
  }

  function connect() {
    src = new EventSource('events');
    src.onmessage = function (e) {
      var m;
      try { m = JSON.parse(e.data); } catch (err) { return; }
      // A design message comes after the snapshot, which says the page is
      // connected; on its own it says nothing of the run.
      if (m.type !== 'design') {
        seen = connected = true;
        lost = false;
        lastEvent = Date.now();
      }
      receive(m);
      // The tab's icon is painted at once, not on the next frame: a
      // hidden tab runs no animation frame, and it is the tab the icon is
      // for.
      paintIcon();
    };
    // The events stay open after the run ended, while looprail serves the
    // page, so an error once it is over says looprail is gone.
    src.onerror = function () {
      if (over) { unserved(); return; }
      connected = false;
      lost = src.readyState === EventSource.CLOSED;
      paintIcon();
      queue();
    };
  }

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  // runTime is how long the run has gone: from its first step's start to
  // now, or to its last step's end once it is over.
  function runTime() {
    var from = Infinity, to = -Infinity;
    steps.forEach(function (v) {
      if (v.started) from = Math.min(from, new Date(v.started).getTime());
      if (v.finished) to = Math.max(to, new Date(v.finished).getTime());
    });
    if (from === Infinity) return '';
    return elapsed(from, over ? Math.max(from, to) : null);
  }

  // paintWhere shows the run folder and checkpoint in the header, and the
  // run's title, once a person or its operator set one, above the
  // looprail's name and in the tab in place of it.
  function paintWhere() {
    if (window.looprailTabTitle) window.looprailTabTitle(run.title || '');
    document.querySelectorAll('.runtitle').forEach(function (e) {
      e.textContent = run.title || '';
      e.toggleAttribute('hidden', !run.title);
      e.parentElement.classList.toggle('titled', !!run.title);
    });
    document.querySelectorAll('.rundir').forEach(function (e) { e.textContent = run.dir || ''; e.parentElement.hidden = !run.dir; });
    document.querySelectorAll('.runcheckpoint').forEach(function (e) { e.textContent = run.checkpoint || ''; e.parentElement.hidden = !run.checkpoint; });
  }

  function paintBar() {
    clock.textContent = runTime();
    clock.hidden = !clock.textContent;
    freshness.textContent = gone ? 'Run ended · looprail stopped' : over ? 'Run ended' : connected ? 'Connected' : seen ? 'Disconnected · reconnecting' : 'Connecting';
    freshness.dataset.connected = connected ? 'yes' : 'no';
    if (!connected && !over) {
      pill.className = 'runstate st-pending';
      pill.textContent = seen ? 'reconnecting' : 'connecting';
      text.textContent = lost ? 'Lost the run: looprail may have stopped. Reload to try again.' : seen ? 'Lost the connection to the run. Reconnecting.' : 'Connecting to the run.';
      return;
    }
    var left = over && run.exit == null;
    var state = left ? 'pending' : over ? (run.exit === 0 ? 'passed' : 'failed') : run.state === 'running' ? 'running' : 'pending';
    pill.className = 'runstate st-' + state;
    if (over) {
      pill.textContent = left ? 'not followed' : 'run over';
      text.textContent = left ? (run.verdict || 'looprail stopped following the run') + '.' : 'The run is over: exit ' + run.exit + ', ' + run.verdict + '.';
      if (run.changes) text.append(' Changes: ' + changes(run.changes) + '.');
      if (run.resume) text.append(' To continue it, run ', el('code', '', run.resume));
      if (gone) text.append(' ' + GONE);
      return;
    }
    if (run.pause) pill.className = 'runstate st-asking';
    pill.textContent = run.pause || run.state;
    var n = { running: 0, passed: 0, failed: 0, skipped: 0 }, t = null, parts = [];
    steps.forEach(function (v) {
      if (n[v.status] !== undefined) n[v.status]++;
      if (v.tokens) t = { in: (t ? t.in : 0) + (v.tokens.in || 0), out: (t ? t.out : 0) + (v.tokens.out || 0), context: (t ? t.context : 0) + (v.tokens.context || 0) };
    });
    Object.keys(n).forEach(function (k) { if (n[k]) parts.push(n[k] + ' ' + k); });
    if (t && tokens(t)) parts.push(tokens(t));
    if (run.changes) parts.push(changes(run.changes));
    Object.keys(limits).sort().forEach(function (k) {
      var l = limits[k];
      if (l.max) parts.push(k + ' ' + l.in_use + '/' + l.max + (l.waiting ? ', ' + l.waiting + ' waiting' : ''));
    });
    if (open.size) parts.push(open.size === 1 ? 'the run waits for an answer' : 'the run waits for ' + open.size + ' answers');
    if (run.pause === 'pausing') parts.unshift('pausing: the running steps finish, and no new step starts');
    else if (run.pause === 'paused') parts.unshift('paused: no step runs until the run is resumed');
    text.textContent = parts.length ? parts.join(' · ') : 'The run is starting.';
  }

  // runIcon names the tab's icon for the run: passed or failed once it
  // ended with an exit, '' for the bot while the page is not connected,
  // looprail stopped following it or no run event came, waiting while a
  // request is open or a person has it pausing or paused, else running.
  function runIcon() {
    if (over && run.exit != null) return run.exit === 0 ? 'passed' : 'failed';
    if (over || !connected || !ran) return '';
    return open.size || run.pause ? 'waiting' : 'running';
  }

  // paintIcon sets the tab's icon, only when it changes, so the browser
  // loads it again only then. It runs on each event and lost connection,
  // as well as on each paint, so a hidden tab's icon follows the run.
  function paintIcon() {
    if (!favicon) return;
    var icons = window.looprailIcons || {}, name = runIcon();
    var href = (name && icons[name]) || bot;
    if (favicon.getAttribute('href') !== href) favicon.setAttribute('href', href);
  }

  // post sends body to url as JSON and resolves to { status, body }. With
  // signal aborted it resolves to status 0 with body.aborted set.
  function post(url, body, what, signal) {
    var init = { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
    if (signal) init.signal = signal;
    return Promise.resolve()
      .then(function () { return fetch(url, init); })
      .then(function (res) {
        return res.json().then(function (j) { return { status: res.status, body: j }; }, function () { return { status: res.status, body: {} }; });
      })
      .catch(function (e) {
        if (signal && signal.aborted) return { status: 0, body: { error: 'stopped by you', aborted: true } };
        // fetch fails only when it reaches no server: once the run is
        // over, looprail is gone.
        if (over) { unserved(); return { status: 0, body: { error: GONE, gone: true } }; }
        return { status: 0, body: { error: 'Could not post the ' + what + ': ' + e } };
      });
  }

  function answer(id, body) { return post('reply', Object.assign({}, body, { reply: 'answer', id: id }), 'answer'); }

  function control(action) { return post('reply', { reply: 'control', action: action }, action); }

  function ask(question, signal) { return post('reply', { reply: 'operator', operator: 'ask', question: question }, 'question', signal); }

  function reflect(signal) { return post('reply', { reply: 'operator', operator: 'reflect' }, 'Self-reflect', signal); }

  function stop(id) { return post('reply', { reply: 'operator', operator: 'stop', id: id }, 'stop'); }

  // title sets the run's title a person gives, or with an empty one hands
  // it back to the operator.
  function title(text) { return post('reply', { reply: 'title', title: text }, 'title'); }

  // get reads url as JSON and resolves to { status, body }.
  function get(url, what) {
    return Promise.resolve()
      .then(function () { return fetch(url); })
      .then(function (res) {
        return res.json().then(function (j) { return { status: res.status, body: j }; }, function () { return { status: res.status, body: {} }; });
      })
      .catch(function (e) {
        if (over) unserved();
        return { status: 0, body: { error: 'Could not read the ' + what + ': ' + e } };
      });
  }

  // content reads what the events point to, of a kind, with params.
  function content(of, params, what) {
    var q = new URLSearchParams({ of: of });
    Object.keys(params).forEach(function (k) {
      if (params[k] !== undefined && params[k] !== null) q.set(k, String(params[k]));
    });
    return get('content?' + q.toString(), what);
  }

  function note(step) { return content('note', { step: step }, 'note'); }

  function transcript(n) { return content('transcript', { n: n }, 'transcript'); }

  function output(step, item) { return content('output', { step: step, item: item }, 'output'); }

  function brief(path) { return content('brief', { path: path }, 'brief'); }

  function answerAt(path, item) {
    return !document.dispatchEvent(new CustomEvent('looprail-answer', { cancelable: true, detail: { path: path, item: item } }));
  }

  window.looprailLive = {
    run: function () { return run; },
    step: function (name) { return steps.get(name) || null; },
    all: function () { return Array.from(steps.values()); },
    executions: executions,
    status: status,
    requests: function () { return Array.from(open.values()); },
    limits: function () { return limits; },
    over: function () { return over; },
    gone: function () { return gone; },
    following: function () { return follow; },
    onPaint: function (fn) { painters.push(fn); if (seen) repaint(); },
    answer: answer,
    control: control,
    ask: ask,
    reflect: reflect,
    note: note,
    answerAt: answerAt,
    says: says,
    again: again,
    elapsed: elapsed,
    records: function () { return tail.slice(); },
    onRecord: function (fn) { hearers.push(fn); },
    work: function () { return work; },
    turns: function () { return turns.slice(); },
    keepTurn: turned,
    onOperator: function (fn) { opPainters.push(fn); if (seen) opTouch(); },
    stop: stop,
    title: title,
    transcript: transcript,
    output: output,
    brief: brief,
    content: content,
    design: function () { return drawn; },
    kinds: function () { return kinds; },
    onDesign: function (fn) { drawers.push(fn); },
    states: function () { return Array.from(states.values()); },
    state: function (key) { return states.get(key) || null; },
    onState: function (fn) { stateHearers.push(fn); },
    since: function () { return begun || 0; }
  };

  document.addEventListener('DOMContentLoaded', function () {
    var b = document.getElementById('runbar');
    if (!b) return;
    favicon = document.querySelector('link[rel="icon"]');
    bot = favicon ? favicon.getAttribute('href') || '' : '';
    pill = b.querySelector('.runstate');
    text = b.querySelector('.runtext');
    clock = el('span', 'runclock');
    clock.hidden = true;
    freshness = el('span', 'freshness', 'Connecting');
    var box = el('input');
    box.type = 'checkbox';
    box.checked = true;
    box.addEventListener('change', function () { follow = box.checked; if (follow) repaint(); else queue(); });
    var followLabel = el('label', 'follow');
    followLabel.append(box, ' Follow live');
    b.append(clock, freshness, followLabel);
    bar = b;
    setInterval(function () { if (!over && bar) { clock.textContent = runTime(); clock.hidden = !clock.textContent; } }, 1000);
    connect();
  });
})();
