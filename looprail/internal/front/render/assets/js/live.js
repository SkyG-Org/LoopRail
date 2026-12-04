// live.js is the core of the live page: it follows the run's events from
// events, beside the page, holds the run's state, paints the run bar, its
// meters of the limits and its stat groups, the tab's icon and the
// header's identity line, and posts what a person does to reply:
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
//                         its operator set), dir, checkpoint, root (the
//                         folder the run started in), exit, end (passed,
//                         failed, cancelled or interrupted, once it is done
//                         with an exit), verdict, resume, changes, outputs
//                         (the looprail's, by name, once the run is over),
//                         inputs, pause (pausing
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
//   end()                 How the run ended once it is over with an exit:
//                         passed, failed, cancelled or interrupted, else ''.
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
//                         Painters run only once the page's scripts started.
//   onBefore(fn)          Registers fn(), called on each paint before the
//                         page's scripts start as well as after, for what the
//                         run asks before its design came: the offer to
//                         update its file, which comes before the file loads.
//   answer(id, body)     Posts body with the id to reply as an answer, as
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
//   upload(id, file)      Posts the File file to upload for the open
//                         agent's question id, and resolves to { status,
//                         body }, body.files the names of every file the
//                         answer gives. It never throws.
//   answerAt(path, item)  Dispatches the cancellable looprail-answer on
//                         document with { path, item }, for the script that
//                         shows requests. Returns whether one took it.
//   says(status)          The words the page shows for a status: once the
//                         run ended, not run for pending and stopped for
//                         running.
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
  // gauges are the run bar's meters of the limits in use, and stats its
  // stat groups.
  var bar = null, pill = null, text = null, clock = null, freshness = null, gauges = null, stats = null;
  // favicon is the tab's icon link and bot the icon it was served with;
  // ran is whether a run event came, and watched whether one said the run
  // was not done yet, so the page sees it end. playing names what the icon
  // steps through, from when, with the timer that steps it next and when
  // that is due.
  var favicon = null, bot = '', ran = false, watched = false;
  var playing = '', playFrom = 0, playTimer = 0, playDue = 0;
  // PLAYS is how the animated icons step while the tab shows, in frames a
  // second, and the frames a hidden tab steps through at 1 a second, made
  // to read at that rate: the pupil a quarter turn at a time, the bot
  // shrinking every other second.
  var PLAYS = { running: { fps: 4, hidden: [0, 2, 4, 6] }, waiting: { fps: 4, hidden: [0, 1] } };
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
  // early are the painters onBefore registered.
  var early = [];
  // states are the state views by key, and stateHearers the listeners of
  // onState.
  var states = new Map(), stateHearers = [];

  // GONE is what the page says once looprail stopped serving it.
  var GONE = 'looprail stopped serving this page.';

  var label = { asking:'needs input', pending: 'waiting', running: 'running', passed: 'passed', failed: 'failed', skipped: 'skipped' };
  var order = ['running', 'failed', 'pending', 'passed', 'skipped'];

  // ENDS are the ways a run ends: the mark that leads the tab's text, the
  // words that start the run bar's, and the shape inside its icon's ring,
  // one of its own for each, so no end rests on its colour.
  var ENDS = {
    passed: { mark: '✓', head: 'The run passed', shape: '<path d="M7 12.5l3.2 3.2L17 9"/>' },
    failed: { mark: '✗', head: 'The run failed', shape: '<path d="M8 8l8 8M16 8l-8 8"/>' },
    cancelled: { mark: '■', head: 'The run was cancelled', shape: '<rect x="8.5" y="8.5" width="7" height="7" rx="1" fill="currentColor" stroke="none"/>' },
    interrupted: { mark: '!', head: 'The run was interrupted', shape: '<path d="M12 6.5v6.5M12 16.9v.2"/>' }
  };

  // endOf is how the run ended, once it is over with an exit: the run
  // view's end, else, from a server that sends none, passed for exit 0 and
  // failed otherwise. It is '' while the run goes, and once looprail
  // stopped following it with no exit.
  function endOf() {
    if (!over || run.exit == null) return '';
    if (Object.prototype.hasOwnProperty.call(ENDS, run.end)) return run.end;
    return run.exit === 0 ? 'passed' : 'failed';
  }

  function says(status) {
    if (endOf()) {
      if (status === 'pending') return 'not run';
      if (status === 'running') return 'stopped';
    }
    return label[status] || status;
  }
  function again(v) { return !!v && ((v.attempts || []).length > 0 || !!v.dropped || (v.cut || []).length > 0); }

  function elapsed(from, to) {
    if (!from) return '';
    var s = Math.max(0, Math.round(((to ? new Date(to) : new Date()).getTime() - new Date(from).getTime()) / 1000));
    if (s < 60) return s + 's';
    var m = Math.floor(s / 60);
    if (m < 60) return m + 'm ' + (s % 60) + 's';
    return Math.floor(m / 60) + 'h ' + (m % 60) + 'm';
  }

  var count = window.LooprailKit.count;

  // A stat group of the run bar is { label, parts, seg }: parts each a
  // list of [text, class] pieces, and seg, for the steps, the counts of
  // the bar under them. part is one value and its word.
  function part(n, word) { return [[n, 'sn'], [' ' + word, 'sw']]; }

  function tokens(t) {
    if (!t) return [];
    var parts = [];
    if (t.in || t.out) parts.push(part(count(t.in), 'in'), part(count(t.out), 'out'));
    if (t.context) parts.push(part(count(t.context), 'ctx'));
    return parts;
  }

  // code is what the agents changed and read, as the CODE group shows it.
  function code(c) {
    if (!c) return [];
    var parts = [[['+' + (c.added || 0), 'add'], [' −' + (c.removed || 0), 'del']]];
    if (c.files_edited) parts.push(part(String(c.files_edited), 'edited'));
    parts.push(part(String(c.files_read || 0), 'read'));
    return parts;
  }

  // STEPS are the states the run bar counts while the run goes, and ENDED
  // those it counts once the run ended, each with its word, in the order
  // it shows them.
  var STEPS = [['running', 'running'], ['passed', 'passed'], ['failed', 'failed'], ['skipped', 'skipped']];
  var ENDED = [['passed', 'passed'], ['failed', 'failed'], ['skipped', 'skipped'], ['stopped', 'stopped'], ['notrun', 'not run']];

  // groups are the run bar's stat groups: the steps by state, counted in n
  // as keys says, the tokens and what the agents changed, each left out
  // when it has nothing.
  function groups(n, t, c, keys) {
    var out = [], counted = keys.filter(function (k) { return n[k[0]] > 0; });
    if (counted.length) out.push({ label: 'steps', parts: counted.map(function (k) { return part(String(n[k[0]]), k[1]); }), seg: counted.map(function (k) { return [k[0], n[k[0]]]; }) });
    var tk = tokens(t), cd = code(c);
    if (tk.length) out.push({ label: 'tokens', parts: tk });
    if (cd.length) out.push({ label: 'code', parts: cd });
    return out;
  }

  // meters are the limits that cap, as the run bar's meters: each with its
  // key, its name without the agent. prefix, its slots in use and waiting,
  // whether it is saturated (full, or with a step waiting) or idle; the
  // saturated first, then by name, so the order holds still while nothing
  // fills or empties.
  function meters(ls) {
    return Object.keys(ls || {}).filter(function (k) { return ls[k] && ls[k].max > 0; }).map(function (k) {
      var l = ls[k], used = l.in_use || 0, waiting = l.waiting || 0;
      return { key: k, name: k.indexOf('agent.') === 0 ? k.slice(6) : k, used: used, max: l.max, waiting: waiting, full: used >= l.max || waiting > 0, idle: used === 0 && waiting === 0 };
    }).sort(function (a, b) {
      return (b.full ? 1 : 0) - (a.full ? 1 : 0) || (a.name < b.name ? -1 : a.name > b.name ? 1 : a.key < b.key ? -1 : a.key > b.key ? 1 : 0);
    });
  }

  function changes(c) {
    if (!c) return '';
    var edited = c.files_edited ? c.files_edited + (c.files_edited === 1 ? ' file edited, ' : ' files edited, ') : '';
    return '+' + c.added + ' -' + c.removed + ', ' + edited + c.files_read + (c.files_read === 1 ? ' file read' : ' files read');
  }

  function executions(path) {
    return Array.from(byPath.get(path) || []).map(function (n) { return steps.get(n); });
  }

  // refs looks up a reference in the brief of the step at path, as its
  // latest execution reads it: an input of its looprail's run, or an
  // output of a step beside it. It gives undefined for a value the run has
  // not got yet, and refs is null when the step's looprail has not run.
  function refs(path) {
    var x = executions(path), last = x[x.length - 1];
    var pre = last ? last.name.slice(0, last.name.lastIndexOf('/') + 1) : path.indexOf('/') < 0 ? '' : null;
    if (pre === null) return null;
    return function (ref) {
      var p = refParts(ref), from = null;
      if (p[0] === 'inputs' && p.length === 2) from = (run.inputs || {})[pre];
      else if (p[0] === 'steps' && p[2] === 'outputs' && p.length === 4) {
        var v = beside(pre, p[1]);
        from = v && v.outputs;
      }
      var key = p[p.length - 1];
      if (!from || !Object.prototype.hasOwnProperty.call(from, key)) return undefined;
      return typeof from[key] === 'string' ? from[key] : JSON.stringify(from[key]);
    };
  }

  // refParts are the names of a reference, as steps."a b".outputs.x.
  function refParts(ref) {
    var out = [], re = /"((?:[^"\\]|\\.)*)"|[^."\s]+/g, m;
    while ((m = re.exec(ref))) out.push(m[1] !== undefined ? m[1].replace(/\\(.)/g, '$1') : m[0]);
    return out;
  }

  // beside is the latest execution of the step name in the run of the
  // looprail prefix pre names.
  function beside(pre, name) {
    var x = executions(pathOf(pre + name)).filter(function (v) { return v.name.indexOf(pre) === 0 && v.name.indexOf('/', pre.length) < 0; });
    return x[x.length - 1] || null;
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

  // flush paints what changed. Before the page's scripts start, as while
  // the run offers to update its file and has no design yet, it paints
  // only the run bar and what onBefore registered.
  function flush() {
    queued = false;
    if (!bar) return;
    if (!started) {
      paintBar();
      paintIcon();
      early.forEach(function (fn) {
        try { fn(); } catch (e) { setTimeout(function () { throw e; }); }
      });
      document.dispatchEvent(new Event('looprail-update'));
      return;
    }
    early.forEach(function (fn) {
      try { fn(); } catch (e) { setTimeout(function () { throw e; }); }
    });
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

  // ended marks the run over once its state is done. A run that ended
  // with an exit names its end on the body as data-end, which the header
  // takes the colour of, leads the tab's text with it and, when the page
  // saw the run go, marks the moment with ending, which the entrance hangs
  // on.
  function ended() {
    if (run.state !== 'done') {
      if (ran) watched = true;
      return;
    }
    over = true;
    if (!drawn) begin();
    Array.from(open.keys()).forEach(closeRequest);
    document.body.classList.add('over');
    var end = endOf();
    if ((document.body.dataset.end || '') === end) return;
    if (end) document.body.dataset.end = end;
    else delete document.body.dataset.end;
    if (end && watched) document.body.classList.add('ending');
    if (window.looprailTabLead) window.looprailTabLead(end ? ENDS[end].mark + ' ' + end : '');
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

  // put sets e's text only when it changes, so a screen reader in the run
  // bar's live region hears nothing of a paint that changed nothing.
  function put(e, words) {
    if (e.textContent !== words) e.textContent = words;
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

  // runId is the run's id, from its folder: the hash a run folder's name
  // ends with, else the whole name.
  function runId(dir) {
    var name = String(dir || '').replace(/[\\/]+$/, '').split(/[\\/]/).pop() || '';
    var m = /-([0-9a-f]{12})$/.exec(name);
    return m ? m[1] : name;
  }

  // relative is a path as the header shows it: relative to root, the
  // folder the run started in, or short, as LooprailKit.short says, when it
  // lies outside root or the page was not told it.
  function relative(path, root) {
    var p = String(path || '');
    if (root) {
      var r = String(root).replace(/[\\/]+$/, '');
      if (p === r) return '.';
      if (p.indexOf(r) === 0 && /[\\/]/.test(p.charAt(r.length))) return p.slice(r.length + 1);
    }
    return window.LooprailKit.short(p);
  }

  // paintWhere paints the header's identity line: the short run id beside
  // the looprail's name, the run's title, once a person or its operator
  // set one, after them and in the tab in place of the name, and the path
  // chips of the looprail file, the run folder and the checkpoint, each
  // shown once its path is known, with the path relative to the folder
  // the run started in and the absolute one it copies.
  function paintWhere() {
    if (window.looprailTabTitle) window.looprailTabTitle(run.title || '');
    var id = runId(run.dir), paths = { toml: drawn ? drawn.path : '', run: run.dir, checkpoint: run.checkpoint };
    document.querySelectorAll('.vtitle').forEach(function (head) {
      var t = head.querySelector('.runtitle');
      if (!t) return;
      t.textContent = run.title || '';
      t.toggleAttribute('hidden', !run.title);
      head.classList.toggle('titled', !!run.title);
      var shown = /** @type {HTMLElement | null} */ (head.querySelector('.runid'));
      if (shown) {
        shown.querySelector('code').textContent = id.slice(0, 7);
        shown.title = 'run ' + id;
        shown.hidden = !id;
      }
      var any = false;
      head.querySelectorAll('.pathchip').forEach(function (e) {
        var c = /** @type {HTMLElement} */ (e), p = paths[c.dataset.chip] || '', rel = relative(p, run.root);
        c.hidden = !p;
        any = any || !!p;
        c.dataset.path = p;
        c.dataset.rel = rel;
        c.setAttribute('aria-label', c.dataset.chip + ': copy the absolute path of ' + c.dataset.what + ', ' + rel);
      });
      var chips = /** @type {HTMLElement | null} */ (head.querySelector('.runchips'));
      if (chips) chips.hidden = !any;
    });
  }

  // meterEl is one meter of the run bar: its name, a thin bar of its slots
  // in use, used/max and a +N badge while steps wait. A screen reader
  // reads the name and the words after it, in place of the bar, the
  // numbers and the badge.
  function meterEl(m) {
    var e = el('span', 'meter' + (m.full ? ' full' : m.idle ? ' idle' : ''));
    e.setAttribute('role', 'listitem');
    e.title = m.key;
    e.dataset.limit = m.key;
    var bar = el('span', 'mbar'), fill = el('span', 'mfill');
    fill.style.width = Math.min(100, Math.round(m.used / m.max * 100)) + '%';
    bar.append(fill);
    var used = el('span', 'mcount', m.used + '/' + m.max);
    bar.setAttribute('aria-hidden', 'true');
    used.setAttribute('aria-hidden', 'true');
    e.append(el('span', 'mname', m.name), bar, used);
    if (m.waiting) {
      var badge = el('span', 'mwait', '+' + m.waiting);
      badge.setAttribute('aria-hidden', 'true');
      e.append(badge);
    }
    e.append(el('span', 'sronly', ', ' + m.used + ' of ' + m.max + ' in use, ' + m.waiting + ' waiting'));
    return e;
  }

  // groupEl is one stat group of the run bar: its label, the segmented bar
  // of the steps by state, and its parts between dots.
  function groupEl(g) {
    var e = el('span', 'stat s-' + g.label);
    e.dataset.stat = g.label;
    e.append(el('span', 'slabel', g.label), ' ');
    if (g.seg) {
      var seg = el('span', 'seg');
      seg.setAttribute('aria-hidden', 'true');
      g.seg.forEach(function (s) {
        var piece = el('span', 'st-' + s[0]);
        piece.style.flexGrow = String(s[1]);
        seg.append(piece);
      });
      e.append(seg);
    }
    g.parts.forEach(function (p, i) {
      if (i) e.append(el('span', 'sdot', ' · '));
      var at = el('span', 'spart');
      p.forEach(function (piece) { at.append(el('span', piece[1], piece[0])); });
      e.append(at);
    });
    return e;
  }

  // shownParts is what the meters and stat groups were last painted from,
  // so a paint that changes neither leaves them, and what a screen reader
  // hears of them, as they are.
  var shownParts = '';

  function paintParts(ms, gs) {
    var key = JSON.stringify([ms, gs]);
    if (key === shownParts) return;
    shownParts = key;
    gauges.replaceChildren.apply(gauges, ms.map(meterEl));
    gauges.hidden = !ms.length;
    stats.replaceChildren.apply(stats, gs.map(groupEl));
    stats.hidden = !gs.length;
  }

  // tally counts the steps by state, and adds up their tokens. Once the
  // run ended, a step still running counts as stopped and one still
  // pending as notrun.
  function tally(end) {
    var n = {}, t = null;
    steps.forEach(function (v) {
      var st = end && v.status === 'running' ? 'stopped' : end && v.status === 'pending' ? 'notrun' : v.status;
      n[st] = (n[st] || 0) + 1;
      if (v.tokens) t = { in: (t ? t.in : 0) + (v.tokens.in || 0), out: (t ? t.out : 0) + (v.tokens.out || 0), context: (t ? t.context : 0) + (v.tokens.context || 0) };
    });
    return { n: n, t: t };
  }

  // named are the steps of the latest loops in status, by name, as a
  // phrase: step a, steps a and b, or the first three and how many more.
  function named(status) {
    var ns = [];
    steps.forEach(function (v) { if (!v.earlier && v.status === status) ns.push(v.name); });
    if (!ns.length) return '';
    if (ns.length === 1) return 'step ' + ns[0];
    var shown = ns.length > 3 ? ns.slice(0, 3).concat([(ns.length - 3) + ' more']) : ns;
    return 'steps ' + shown.slice(0, -1).join(', ') + ' and ' + shown[shown.length - 1];
  }

  // endIcon is the icon of the end: a ring with the end's own shape in it.
  function endIcon(end) {
    var s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    s.setAttribute('class', 'endicon');
    s.setAttribute('viewBox', '0 0 24 24');
    s.setAttribute('aria-hidden', 'true');
    s.setAttribute('focusable', 'false');
    s.innerHTML = '<circle cx="12" cy="12" r="10"/>' + ENDS[end].shape;
    return s;
  }

  // copyButton copies words, and says on itself whether it did.
  function copyButton(words) {
    var b = el('button', 'btn runcopy', 'Copy');
    b.type = 'button';
    b.title = 'Copy the command that continues the run';
    b.setAttribute('aria-label', b.title);
    b.addEventListener('click', function () {
      window.LooprailKit.copy(words).then(function (ok) {
        b.textContent = ok ? 'Copied' : 'Select and copy';
        setTimeout(function () { b.textContent = 'Copy'; }, 1500);
      });
    });
    return b;
  }

  // shownEnd is what the words of an ended run were last drawn from.
  var shownEnd = '';

  // paintEnd paints the run bar of a run that ended: the pill grows into
  // the badge that names the end, with its icon; the words say how it
  // ended, the step that failed or was stopped and how to continue it,
  // with a Copy button; and the stat groups stay, with the steps counted
  // as they ended and the changes. The badge and the words are drawn again
  // only when they change, so a screen reader hears the end once.
  function paintEnd(end) {
    var tl = tally(true);
    paintParts([], groups(tl.n, tl.t, run.changes, ENDED));
    var badge = 'runstate is-end end-' + end;
    if (pill.className !== badge || pill.textContent !== end) {
      pill.className = badge;
      pill.replaceChildren(endIcon(end), document.createTextNode(end));
    }
    var failed = named('failed'), stopped = named('running');
    var key = JSON.stringify([end, run.exit, run.verdict || '', failed, stopped, run.resume || '', gone]);
    if (key === shownEnd) return;
    shownEnd = key;
    var why = run.verdict || '';
    if (end === 'failed' && failed) why = failed + ' failed';
    else if (end !== 'passed' && stopped) why += (why ? ' ' : '') + 'while ' + stopped + ' ran';
    text.replaceChildren(ENDS[end].head + ', exit ' + run.exit + (why ? ': ' + why : '') + '.');
    if (run.resume) text.append(' To continue it, run ', el('code', '', run.resume), ' ', copyButton(run.resume));
    if (gone) text.append(' ' + GONE);
  }

  function paintBar() {
    var end = endOf(), took = runTime();
    put(clock, end && took ? 'took ' + took : took);
    clock.hidden = !clock.textContent;
    put(freshness, gone ? 'Run ended · looprail stopped' : over ? 'Run ended' : connected ? 'Connected' : seen ? 'Disconnected · reconnecting' : 'Connecting');
    freshness.dataset.connected = connected ? 'yes' : 'no';
    text.hidden = false;
    if (end) {
      paintEnd(end);
      return;
    }
    if (!connected && !over) {
      pill.className = 'runstate st-pending';
      pill.textContent = seen ? 'reconnecting' : 'connecting';
      text.textContent = lost ? 'Lost the run: looprail may have stopped. Reload to try again.' : seen ? 'Lost the connection to the run. Reconnecting.' : 'Connecting to the run.';
      paintParts([], []);
      return;
    }
    // A run looprail stopped following, with no exit, did not end as far
    // as the page knows: it keeps its quiet look.
    if (over) {
      pill.className = 'runstate st-pending';
      pill.textContent = 'not followed';
      text.textContent = (run.verdict || 'looprail stopped following the run') + '.';
      if (run.changes) text.append(' Changes: ' + changes(run.changes) + '.');
      if (run.resume) text.append(' To continue it, run ', el('code', '', run.resume));
      if (gone) text.append(' ' + GONE);
      paintParts([], []);
      return;
    }
    pill.className = 'runstate st-' + (run.pause ? 'asking' : run.state === 'running' ? 'running' : 'pending');
    pill.textContent = run.pause || run.state;
    var tl = tally(false), notes = [];
    var ms = meters(limits), gs = groups(tl.n, tl.t, run.changes, STEPS);
    if (run.pause === 'pausing') notes.push('pausing: the running steps finish, and no new step starts');
    else if (run.pause === 'paused') notes.push('paused: no step runs until the run is resumed');
    if (open.size) notes.push(open.size === 1 ? 'the run waits for an answer' : 'the run waits for ' + open.size + ' answers');
    if (!notes.length && !ms.length && !gs.length) notes.push('The run is starting.');
    text.textContent = notes.join(' · ');
    text.hidden = !notes.length;
    paintParts(ms, gs);
  }

  // runIcon names the tab's icon for the run: its end, passed, failed,
  // cancelled or interrupted, once it ended with an exit, '' for the bot
  // while the page is not connected, looprail stopped following it or no
  // run event came, waiting while a request is open or a person has it
  // pausing or paused, else running.
  function runIcon() {
    var end = endOf();
    if (end) return end;
    if (over || !connected || !ran) return '';
    return open.size || run.pause ? 'waiting' : 'running';
  }

  // play is how the tab's icon named name steps, or null when it holds
  // still: running steps while the run goes, waiting only while a request
  // is open, not while a person has the run paused. Both step also when
  // the system asks for reduced motion: the icon sits outside the page, is
  // 16 px and moves at most 4 times a second. A hidden tab steps through
  // its own frames at 1 a second.
  function play(name) {
    var frames = (window.looprailFrames || {})[name], p = PLAYS[name];
    if (!p || !frames || !frames.length || (name === 'waiting' && !open.size)) return null;
    if (document.hidden) return { key: name + ' hidden', frames: frames, seq: p.hidden, fps: 1 };
    return { key: name, frames: frames, seq: frames.map(function (f, i) { return i; }), fps: p.fps };
  }

  // paintIcon sets the tab's icon, only when it changes, so the browser
  // loads it again only then. It runs on each event and lost connection,
  // as well as on each paint, so a hidden tab's icon follows the run. An
  // animated icon starts at its first frame and picks each frame from the
  // clock, so a late timer skips frames and never falls behind; its timer
  // calls it again when the next frame is due, and stops when the icon
  // holds still.
  function paintIcon() {
    if (!favicon) return;
    var icons = window.looprailIcons || {}, name = runIcon();
    var href = (name && icons[name]) || bot, p = play(name), now = performance.now();
    if (p) {
      if (p.key !== playing) { playing = p.key; playFrom = now; }
      var k = Math.floor((now - playFrom) * p.fps / 1000), due = playFrom + (k + 1) * 1000 / p.fps;
      href = p.frames[p.seq[k % p.seq.length]];
      if (!playTimer || due !== playDue) {
        clearTimeout(playTimer);
        playDue = due;
        playTimer = setTimeout(stepIcon, Math.max(1, due - now));
      }
    } else {
      playing = '';
      clearTimeout(playTimer);
      playTimer = 0;
    }
    if (favicon.getAttribute('href') !== href) favicon.setAttribute('href', href);
  }

  // stepIcon is the icon's timer.
  function stepIcon() {
    playTimer = 0;
    paintIcon();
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

  // upload sends a file as itself, as application/octet-stream, which only
  // the page's own origin may post.
  function upload(id, file) {
    var q = new URLSearchParams({ id: id, name: file.name || 'upload' });
    return Promise.resolve()
      .then(function () { return fetch('upload?' + q.toString(), { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file }); })
      .then(function (res) {
        return res.json().then(function (j) { return { status: res.status, body: j }; }, function () { return { status: res.status, body: {} }; });
      })
      .catch(function (e) {
        if (over) { unserved(); return { status: 0, body: { error: GONE, gone: true } }; }
        return { status: 0, body: { error: 'Could not send ' + (file.name || 'the file') + ': ' + e } };
      });
  }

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
    refs: refs,
    status: status,
    requests: function () { return Array.from(open.values()); },
    limits: function () { return limits; },
    over: function () { return over; },
    end: endOf,
    gone: function () { return gone; },
    following: function () { return follow; },
    onPaint: function (fn) { painters.push(fn); if (seen) repaint(); },
    onBefore: function (fn) { early.push(fn); if (seen) queue(); },
    answer: answer,
    upload: upload,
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
    // The icon follows a change of whether the tab shows, at once.
    document.addEventListener('visibilitychange', paintIcon);
    pill = b.querySelector('.runstate');
    text = b.querySelector('.runtext');
    gauges = el('span', 'runmeters');
    gauges.setAttribute('role', 'list');
    gauges.setAttribute('aria-label', 'Limits in use');
    gauges.hidden = true;
    pill.after(gauges);
    stats = el('span', 'runstats');
    stats.hidden = true;
    clock = el('span', 'runclock');
    clock.hidden = true;
    freshness = el('span', 'freshness', 'Connecting');
    var box = el('input');
    box.type = 'checkbox';
    box.checked = true;
    box.addEventListener('change', function () { follow = box.checked; if (follow) repaint(); else queue(); });
    var followLabel = el('label', 'follow');
    followLabel.append(box, ' Follow live');
    b.append(clock, freshness, followLabel, stats);
    bar = b;
    setInterval(function () { if (!over && bar) { clock.textContent = runTime(); clock.hidden = !clock.textContent; } }, 1000);
    connect();
  });
})();
