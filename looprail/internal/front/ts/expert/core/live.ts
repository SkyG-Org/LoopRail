// live is the core of the live page: it follows the run's events from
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
// card: the other live scripts do, through looprail.live, which is
// defined as this file is read, so they can register at once.
//
// Store is the part that turns the run's messages into its views, with no
// page under it, so Node tests it (live.test.js): it tells the page what
// changed through the Hooks it is made with.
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
//   run()                 The run view: state, idle (whether the running
//                         run waits only on wait steps, which the bar
//                         shows as waiting), loop, title (the run's title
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
//                         once the run ended, have it reflect),
//                         reflecting, stop, status (its latest status
//                         update) and statuses (the earlier ones, oldest
//                         first).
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
//   status(path)          asking when a request names the path, waiting
//                         when an execution is a wait step waiting and none
//                         is at work, else the first of running, failed,
//                         pending, passed, skipped any execution is in, else
//                         null.
//   waiting(v)            Whether the step view v is a wait step waiting on
//                         its condition, it or each of its items that runs,
//                         which is neither at work nor asking (LRP-0041).
//   waitWords(w)          A wait in words: waiting for: its description,
//                         and since when.
//   until(v)              The condition the step view v, or an item of it,
//                         waits on while it waits, as file, else empty.
//   waitFacts(w)          What the details say of the wait w, each a short
//                         phrase: its condition, how long it waited and the
//                         facts the server words as every front end does.
//   waitLine(w)           The wait w on one line: its words, how long it
//                         waited and its facts.
//   waitEnd(kind, status, outcome, error)
//                         How a wait step that settled ended: its condition
//                         held, it timed out, or its condition failed and
//                         why; empty for any other step. The words are
//                         model.WaitEnd's, which the Go front ends say;
//                         TestTheExpertPageSaysHowAWaitEndedAsTheModelDoes
//                         holds the two to one wording.
//   requests()            The open requests, in the order they arrived.
//   limits()              The limits in use.
//   over()                Whether the run ended or looprail left.
//   watched()             Whether a snapshot or run event that carried the
//                         run said it was not done yet, so the page sees
//                         it end. It is set as each message arrives, not
//                         as the page paints, and stays false on a page
//                         opened on a run that was already over.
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
//   says(status, on)      The words the page shows for a status: once the
//                         run ended, not run for pending and stopped for
//                         running; waits on <on> for a wait step waiting on
//                         the condition on.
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
//   signal(place, fail, message)
//                         Posts a release of the wait step place, or with
//                         fail its failure with message, to reply as a
//                         signal, and resolves to { status, body }, with
//                         body.outcome and body.said, or body.error.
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
//
// The Simple page, whose body is data-page="simple", carries this script
// too, headless: it follows the run's events and starts the page's
// scripts that draw the Expert page's requests, modals, controls, outputs
// and Ask Operator view, but paints no run bar, title, chip or tab icon,
// which the Simple page's server draws.
namespace looprail.live {
  // Message is a message of the run's events, as internal/front/web sends
  // it: its type, and the fields of that type.
  export interface Message {
    type: string;
    design?: LooprailDesignEvent | null;
    kinds?: Record<string, number> | null;
    run?: LooprailRunView | null;
    limits?: Record<string, LooprailLimitView> | null;
    steps?: LooprailStepView[] | null;
    requests?: LooprailRequestView[] | null;
    states?: LooprailStateView[] | null;
    records?: LooprailRecord[] | null;
    turns?: LooprailTurn[] | null;
    work?: LooprailWork | null;
    step?: LooprailStepView | null;
    name?: string;
    to?: string;
    line?: LooprailLiveLine | null;
    note?: string;
    request?: LooprailRequestView | null;
    id?: string;
    record?: LooprailRecord | null;
    state?: LooprailStateView | null;
    op_line?: LooprailOpLine | null;
    turn?: LooprailTurn | null;
  }

  // Hooks are how a Store tells the page what changed.
  export interface Hooks {
    // touch says the step at path changed, and with no path that something
    // with no path did.
    touch(path?: string | null): void;
    // repaint says everything changed: a snapshot, the run or the limits.
    repaint(): void;
    // opTouch says the operator's work or turns changed.
    opTouch(): void;
    // moved says the view from went under its loop path, to.
    moved(from: string, to: string): void;
    // record hands on a record the store had not heard.
    record(r: LooprailRecord): void;
    // state hands on a state view that came or changed, fresh when the
    // store held none of its key.
    state(view: LooprailStateView, fresh: boolean): void;
    // design hands on the run's design, once.
    design(d: LooprailDesignEvent): void;
    // over says the run is done, once over() is true and before its open
    // requests close. It is called for each message that says so.
    over(): void;
  }

  // Work is the operator's work as the store holds it.
  interface Work extends LooprailWork {
    current: LooprailOpTurn | null;
    running: LooprailOpTurn[];
    queue: LooprailTurn[];
  }

  // RECORDS is how many records the page holds, KEPT how many the server's
  // snapshot carries, and IDS how many ids it remembers to seed again.
  const RECORDS = 50,
    KEPT = 10,
    IDS = 500;
  // OPLINES is how many lines of the operator's current turn the page
  // keeps, as the server does.
  const OPLINES = 200;

  const label: Record<string, string> = {
    asking: 'needs input',
    waiting: 'waiting for its condition',
    pending: 'waiting',
    running: 'running',
    passed: 'passed',
    failed: 'failed',
    skipped: 'skipped',
  };
  const order = ['running', 'failed', 'pending', 'passed', 'skipped'];

  // An End is a way a run ends: the mark that leads the tab's text, the
  // words that start the run bar's, and the shape inside its icon's ring,
  // one of its own for each, so no end rests on its colour. A shape is an
  // SVG element and its attributes.
  interface End {
    mark: string;
    head: string;
    shape: [string, Record<string, string>];
  }

  const ENDS: Record<string, End> = {
    passed: { mark: '✓', head: 'The run passed', shape: ['path', { d: 'M7 12.5l3.2 3.2L17 9' }] },
    failed: { mark: '✗', head: 'The run failed', shape: ['path', { d: 'M8 8l8 8M16 8l-8 8' }] },
    cancelled: {
      mark: '■',
      head: 'The run was cancelled',
      shape: ['rect', { x: '8.5', y: '8.5', width: '7', height: '7', rx: '1', fill: 'currentColor', stroke: 'none' }],
    },
    interrupted: { mark: '!', head: 'The run was interrupted', shape: ['path', { d: 'M12 6.5v6.5M12 16.9v.2' }] },
  };

  // again says whether the step view v ran before the run it is on.
  export function again(v: { attempts?: unknown[]; dropped?: number; cut?: number[] } | null | undefined): boolean {
    return !!v && ((v.attempts || []).length > 0 || !!v.dropped || (v.cut || []).length > 0);
  }

  export function waiting(v: LooprailStepView | null | undefined): boolean {
    if (!v || v.status !== 'running') return false;
    const items = v.items || [];
    if (!items.length) return !!v.wait;
    const running = items.filter((it) => it.status === 'running');
    return running.length > 0 && running.every((it) => !!it.wait);
  }

  export function waitWords(w: LooprailWaitView): string {
    const since = w.since ? looprail.format.dayTime(w.since) : '';
    return 'waiting for: ' + w.description + (since ? ', since ' + since : '');
  }

  export function until(v: LooprailStepView | null | undefined): string {
    if (!v || !waiting(v)) return '';
    if (v.wait) return v.wait.until || '';
    const it = (v.items || []).filter((x) => x.status === 'running' && x.wait)[0];
    return (it && it.wait && it.wait.until) || '';
  }

  export function waitFacts(w: LooprailWaitView): string[] {
    return (w.until ? ['until.' + w.until] : []).concat(w.waited ? ['waited ' + w.waited] : [], w.facts || []);
  }

  export function waitLine(w: LooprailWaitView): string {
    return [waitWords(w)].concat(w.waited ? ['waited ' + w.waited] : [], w.facts || []).join(' · ');
  }

  export function waitEnd(kind: string | undefined, status: string | undefined, outcome: string | undefined, error: string | undefined): string {
    if (kind !== 'wait') return '';
    if (status === 'passed') return 'its condition held';
    if (status !== 'failed') return '';
    if (outcome === 'timed_out') return 'it timed out';
    if (outcome) return '';
    const first = (error || '').trim().split('\n')[0];
    return 'its condition failed' + (first ? ': ' + first : '');
  }

  // elapsed is looprail.format's, for the scripts that call it here.
  export function elapsed(from?: string | number | Date | null, to?: string | number | Date | null): string {
    return looprail.format.elapsed(from, to);
  }

  // pathOf is the page path of a step or prefix, as ticket/checks for
  // ticket@1[1]/checks@2/.
  function pathOf(name: string | null | undefined): string {
    return String(name || '')
      .replace(/@\d+/g, '')
      .replace(/\[\d+\]/g, '')
      .replace(/\/$/, '');
  }

  // refParts are the names of a reference, as steps."a b".outputs.x.
  function refParts(ref: string): string[] {
    const out: string[] = [],
      re = /"((?:[^"\\]|\\.)*)"|[^."\s]+/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(ref))) out.push(m[1] !== undefined ? m[1].replace(/\\(.)/g, '$1') : m[0]);
    return out;
  }

  // join adds a line to lines, keeping the last most: a thought or message
  // arrives in chunks, which join the line before them.
  function join(r: LooprailLiveLine[], line: LooprailLiveLine, most: number): void {
    const last = r[r.length - 1];
    const chunk = line.kind === 'thought' || line.kind === 'message';
    if (chunk && last && last.kind === line.kind && last.item === line.item) last.text = (last.text + line.text).slice(-4000);
    else r.push({ item: line.item, kind: line.kind, text: line.text });
    if (r.length > most) r.splice(0, r.length - most);
  }

  // idOf is a record's identity: its id, else, from a server that sends
  // none, its prefixed step and seq.
  function idOf(r: LooprailRecord): string {
    return r.id ? String(r.id) : r.step + '#' + r.seq;
  }

  // Store holds the run's views as its messages make them, with no page
  // under it. Each message goes to receive, and the hooks hear what changed.
  export class Store {
    steps = new Map<string, LooprailStepView>();
    byPath = new Map<string, Set<string>>();
    open = new Map<string, LooprailRequestView>();
    run: LooprailRunView = { state: 'starting' };
    limits: Record<string, LooprailLimitView> = {};
    over = false;
    // ran is whether a run event came, and watched whether one said the
    // run was not done yet, so the page sees it end.
    ran = false;
    watched = false;
    tail: LooprailRecord[] = [];
    handed = new Set<string>();
    begun: number | null = null;
    work: Work | null = null;
    turns: LooprailTurn[] = [];
    // drawn is the design the page drew.
    drawn: LooprailDesignEvent | null = null;
    kinds: Record<string, number> = {};
    // states are the state views by key.
    states = new Map<string, LooprailStateView>();

    constructor(private hooks: Hooks) {}

    receive(m: Message): void {
      switch (m.type) {
        case 'snapshot':
          this.snapshot(m);
          break;
        case 'design':
          this.designed(m.design);
          break;
        case 'step':
          if (m.step) this.keep(m.step);
          break;
        case 'moved':
          this.moved(m.name ?? '', m.to ?? '');
          break;
        case 'live':
          this.live(m.name ?? '', m.line);
          break;
        case 'note':
          this.noted(m.name ?? '', m.note);
          break;
        case 'request':
          if (m.request) this.addRequest(m.request);
          break;
        case 'closed':
          this.closeRequest(m.id ?? '');
          break;
        case 'limits':
          this.limits = m.limits || {};
          this.hooks.repaint();
          break;
        case 'run':
          if (m.run) {
            this.run = m.run;
            this.ran = true;
          }
          this.ended();
          this.hooks.repaint();
          break;
        case 'record':
          this.record(m.record);
          break;
        case 'state':
          this.stated(m.state, null);
          this.hooks.touch();
          break;
        case 'op_work':
          this.working(m.work);
          break;
        case 'op_line':
          this.opLine(m.id ?? '', m.op_line);
          break;
        case 'op_turn':
          this.turned(m.turn);
          break;
      }
    }

    // end is how the run ended, once it is over with an exit: the run
    // view's end, else, from a server that sends none, passed for exit 0
    // and failed otherwise. It is '' while the run goes, and once looprail
    // stopped following it with no exit.
    end(): string {
      if (!this.over || this.run.exit == null) return '';
      if (this.run.end && Object.prototype.hasOwnProperty.call(ENDS, this.run.end)) return this.run.end;
      return this.run.exit === 0 ? 'passed' : 'failed';
    }

    says(status: string, on?: string): string {
      if (this.end()) {
        if (status === 'pending') return 'not run';
        if (status === 'running') return 'stopped';
      }
      if (status === 'waiting' && on) return 'waits on ' + on;
      return label[status] || status;
    }

    executions(path: string): LooprailStepView[] {
      const out: LooprailStepView[] = [];
      for (const n of this.byPath.get(path) || []) {
        const v = this.steps.get(n);
        if (v) out.push(v);
      }
      return out;
    }

    // refs looks up a reference in the brief of the step at path, as its
    // latest execution reads it: an input of its looprail's run, or an
    // output of a step beside it. It gives undefined for a value the run
    // has not got yet, and refs is null when the step's looprail has not
    // run.
    refs(path: string): ((ref: string) => string | undefined) | null {
      const x = this.executions(path),
        last = x[x.length - 1];
      const name = last ? last.name || '' : '';
      const pre = last ? name.slice(0, name.lastIndexOf('/') + 1) : path.indexOf('/') < 0 ? '' : null;
      if (pre === null) return null;
      return (ref: string) => {
        const p = refParts(ref);
        let from: Record<string, unknown> | null | undefined = null;
        if (p[0] === 'inputs' && p.length === 2) from = (this.run.inputs || {})[pre];
        else if (p[0] === 'steps' && p[2] === 'outputs' && p.length === 4) {
          const v = this.beside(pre, p[1]);
          from = v && v.outputs;
        }
        const key = p[p.length - 1];
        if (!from || !Object.prototype.hasOwnProperty.call(from, key)) return undefined;
        const value = from[key];
        return typeof value === 'string' ? value : JSON.stringify(value);
      };
    }

    // beside is the latest execution of the step name in the run of the
    // looprail prefix pre names.
    private beside(pre: string, name: string): LooprailStepView | null {
      const x = this.executions(pathOf(pre + name)).filter((v) => {
        const n = v.name || '';
        return n.indexOf(pre) === 0 && n.indexOf('/', pre.length) < 0;
      });
      return x[x.length - 1] || null;
    }

    status(path: string): string | null {
      let asking = false;
      this.open.forEach((r) => {
        if (r.path === path) asking = true;
      });
      if (asking) return 'asking';
      const execs = this.executions(path);
      if (execs.some(waiting) && !execs.some((v) => v.status === 'running' && !waiting(v))) return 'waiting';
      const states = execs.map((v) => v.status);
      for (const st of order) if (states.indexOf(st) >= 0) return st;
      return null;
    }

    // keep takes a step view as the server sent it. Its item lines are the
    // server's whole record of them: a view with none has none, as after a
    // reset cut a loop short, so the page never keeps an earlier loop's.
    // A view of an earlier loop of a looprail step above it is named by
    // its loop path and drawn at no page path: live-rows.js draws it, with
    // looprail.items.loops.
    private keep(v: LooprailStepView): void {
      const name = v.name ?? '',
        path = v.path ?? '';
      const old = this.steps.get(name);
      if (old && !v.recent) v.recent = old.recent;
      if (old && old.tools && !v.tools) v.tools = old.tools;
      this.steps.set(name, v);
      if (!v.earlier) {
        let at = this.byPath.get(path);
        if (!at) this.byPath.set(path, (at = new Set()));
        at.add(name);
      }
      this.hooks.touch(v.path);
    }

    // moved drops the view of a step whose looprail step went on to its
    // next loop: the server sends it again under its loop path, to, and
    // the loop that runs now starts the step afresh. The records held are
    // its new name's, and the hooks tell the page's other scripts.
    private moved(from: string, to: string): void {
      const v = this.steps.get(from);
      this.steps.delete(from);
      if (v) this.byPath.get(v.path ?? '')?.delete(from);
      this.tail.forEach((r) => {
        if (r.step === from) r.step = to;
      });
      if (v) this.hooks.touch(v.path);
      this.hooks.moved(from, to);
    }

    // live joins a line to its step's recent lines and, for an item of a
    // for_each step, to the item's own lines, as the server keeps them.
    private live(name: string, line: LooprailLiveLine | null | undefined): void {
      const v = this.steps.get(name);
      if (!v || !line) return;
      if (line.kind === 'tool' && line.text.indexOf('call: ') === 0) v.tools = (v.tools || 0) + 1;
      join(v.recent || (v.recent = []), line, 80);
      if (line.item !== undefined && line.item !== null) {
        const by = v.lines || (v.lines = {});
        join(by[line.item] || (by[line.item] = []), line, 40);
      }
      this.hooks.touch(v.path);
    }

    // noted puts the operator's latest note on a step on its view.
    private noted(name: string, note: string | undefined): void {
      const v = this.steps.get(name);
      if (!v) return;
      v.note = note;
      this.hooks.touch(v.path);
    }

    // working takes the operator's work: each running turn keeps the lines
    // it has while it stays the same turn. An older runner names only
    // current.
    private working(w: LooprailWork | null | undefined): void {
      w = w || {};
      const had = new Map<string | undefined, LooprailOpTurn>();
      if (this.work) this.work.running.forEach((t) => had.set(t.id, t));
      const running = (w.running && w.running.length ? w.running : w.current ? [w.current] : []).map((t) => {
        if (!t.lines) t.lines = had.get(t.id)?.lines ?? [];
        return t;
      });
      this.work = { current: running[0] || null, running, queue: w.queue || [] };
      this.hooks.opTouch();
    }

    // opLine replaces line n of the running turn id, or adds it.
    private opLine(id: string, line: LooprailOpLine | null | undefined): void {
      const cur = this.work && this.work.running.filter((t) => t.id === id)[0];
      if (!cur || !line) return;
      const lines = cur.lines || (cur.lines = []);
      let at = -1;
      for (let i = lines.length - 1; i >= 0; i--)
        if (lines[i].n === line.n) {
          at = i;
          break;
        }
      if (at >= 0) lines[at] = line;
      else {
        lines.push(line);
        if (lines.length > OPLINES) lines.splice(0, lines.length - OPLINES);
      }
      this.hooks.opTouch();
    }

    // turned keeps a turn that ended, in place of the one of its number.
    turned(t: LooprailTurn | null | undefined): void {
      if (!t) return;
      if (t.n) this.turns = this.turns.filter((x) => x.n !== t.n);
      this.turns.push(t);
      if (!this.work) this.work = { current: null, running: [], queue: [] };
      this.hooks.opTouch();
    }

    private addRequest(r: LooprailRequestView): void {
      const had = this.open.get(r.id);
      this.open.set(r.id, r);
      if (had && had.path) this.hooks.touch(had.path);
      this.hooks.touch(r.path);
    }

    private closeRequest(id: string): void {
      const r = this.open.get(id);
      this.open.delete(id);
      this.hooks.touch(r && r.path);
    }

    // record keeps r among the newest records and hands it on, unless it
    // was handed on before.
    private record(r: LooprailRecord | null | undefined): void {
      if (!r) return;
      const id = idOf(r);
      if (this.handed.has(id)) return;
      this.handed.add(id);
      if (this.handed.size > IDS) {
        const first = this.handed.values().next();
        if (!first.done) this.handed.delete(first.value);
      }
      this.tail.push(r);
      if (this.tail.length > RECORDS) this.tail.splice(0, this.tail.length - RECORDS);
      this.hooks.record(r);
    }

    // seed hands on a snapshot's records. A snapshot that shares no record
    // with what the page held, and is as full as the server keeps, may
    // follow a gap, so the page holds every record only from its oldest.
    private seed(list: LooprailRecord[]): void {
      const full = list.length >= KEPT,
        met = list.some((r) => this.handed.has(idOf(r)));
      if (this.begun === null) this.begun = full ? Date.parse(list[0].at) || 0 : 0;
      else if (full && !met) this.begun = Date.parse(list[0].at) || this.begun;
      list.forEach((r) => this.record(r));
    }

    // stated keeps a run's state view, touches the paths of its looprail
    // step and of the steps that wrote it, and tells the hooks, unless held
    // says the page held the same view.
    private stated(s: LooprailStateView | null | undefined, held: Map<string, LooprailStateView> | null): void {
      if (!s || typeof s.key !== 'string') return;
      const had = held ? held.get(s.key) : this.states.get(s.key);
      this.states.set(s.key, s);
      if (had && JSON.stringify(had) === JSON.stringify(s)) return;
      this.hooks.touch(pathOf(s.prefix));
      const entries = s.entries || {};
      Object.keys(entries).forEach((e) => {
        (entries[e].writers || []).forEach((w) => this.hooks.touch(pathOf(w)));
      });
      this.hooks.state(s, !had);
    }

    // designed keeps the run's design, once, and hands it on.
    private designed(d: LooprailDesignEvent | null | undefined): void {
      if (this.drawn || !d) return;
      this.drawn = d;
      this.hooks.design(d);
    }

    private snapshot(m: Message): void {
      if (m.kinds) this.kinds = m.kinds;
      this.designed(m.design);
      this.steps.forEach((v) => this.hooks.touch(v.path));
      this.open.forEach((r) => {
        if (r.path) this.hooks.touch(r.path);
      });
      this.steps.clear();
      this.byPath.clear();
      this.open.clear();
      this.run = m.run || { state: 'starting' };
      this.ran = !!m.run;
      this.limits = m.limits || {};
      (m.steps || []).forEach((v) => this.keep(v));
      (m.requests || []).forEach((r) => this.addRequest(r));
      const held = new Map(this.states);
      this.states.clear();
      (m.states || []).forEach((s) => this.stated(s, held));
      this.seed(m.records || []);
      this.turns = m.turns || [];
      this.work = null;
      if (m.work) this.working(m.work);
      this.ended();
      this.hooks.repaint();
    }

    // ended marks the run over once its state is done, and closes its open
    // requests.
    private ended(): void {
      if (this.run.state !== 'done') {
        if (this.ran) this.watched = true;
        return;
      }
      this.over = true;
      this.hooks.over();
      Array.from(this.open.keys()).forEach((id) => this.closeRequest(id));
    }
  }

  // safely calls fn, and throws what it throws later, so one listener that
  // fails stops none after it.
  function safely(fn: () => void): void {
    try {
      fn();
    } catch (e) {
      setTimeout(() => {
        throw e;
      });
    }
  }

  // The page's own state: the listeners the scripts register, what to
  // paint on the next frame, and the connection.
  const painters: ((paths: Set<string>, all: boolean) => void)[] = [];
  const early: (() => void)[] = [];
  const opPainters: (() => void)[] = [];
  const hearers: ((record: LooprailRecord) => void)[] = [];
  const stateHearers: ((view: LooprailStateView, fresh: boolean) => void)[] = [];
  const drawers: ((design: LooprailDesignEvent) => void | Promise<unknown>)[] = [];
  const dirty = new Set<string>();
  let wholly = false,
    queued = false,
    opDirty = false,
    started = false;
  let isGone = false,
    follow = true,
    seen = false,
    connected = false,
    lost = false,
    src: EventSource | null = null;

  // GONE is what the page says once looprail stopped serving it.
  const GONE = 'looprail stopped serving this page.';

  function queue(): void {
    if (queued) return;
    queued = true;
    requestAnimationFrame(flush);
  }

  function touch(path?: string | null): void {
    if (path) dirty.add(path);
    queue();
  }

  function repaint(): void {
    wholly = true;
    queue();
  }

  function opTouch(): void {
    opDirty = true;
    queue();
  }

  // store is the page's run. Its hooks paint on the next frame and tell
  // the page's other scripts.
  const store = new Store({
    touch,
    repaint,
    opTouch,
    moved(from, to) {
      document.dispatchEvent(new CustomEvent('looprail-moved', { detail: { from, to } }));
    },
    record(r) {
      hearers.forEach((fn) => safely(() => fn(r)));
    },
    state(s, fresh) {
      stateHearers.forEach((fn) => safely(() => fn(s, fresh)));
    },
    design: designed,
    over: ended,
  });

  // designed draws the run's design, and then starts the page's scripts.
  function designed(d: LooprailDesignEvent): void {
    const held = drawers.map((fn) => {
      try {
        return fn(d);
      } catch (e) {
        setTimeout(() => {
          throw e;
        });
        return null;
      }
    });
    void Promise.all(held)
      .catch(() => null)
      .then(begin);
  }

  function begin(): void {
    if (started) return;
    started = true;
    looprail.kit.start();
    repaint();
    opTouch();
  }

  // ended starts the page's scripts when no design came. A run that ended
  // with an exit names its end on the body as data-end, which the header
  // takes the colour of, leads the tab's text with it and, when the page
  // saw the run go, marks the moment with ending, which the entrance hangs
  // on.
  function ended(): void {
    if (!store.drawn) begin();
    document.body.classList.add('over');
    const end = store.end();
    if ((document.body.dataset.end || '') === end) return;
    if (end) document.body.dataset.end = end;
    else delete document.body.dataset.end;
    if (end && store.watched) document.body.classList.add('ending');
    if (looprail.page) looprail.page.tabLead(end ? ENDS[end].mark + ' ' + end : '');
  }

  // Bar is the run bar and the parts of it the page paints.
  interface Bar {
    pill: HTMLElement;
    text: HTMLElement;
    clock: HTMLElement;
    freshness: HTMLElement;
    // gauges are the run bar's meters of the limits in use, and stats its
    // stat groups, which fold, by fold, to the line sum.
    gauges: HTMLElement;
    stats: HTMLElement;
    fold: HTMLElement;
    sum: HTMLElement;
  }

  let bar: Bar | null = null;
  // headless says the page draws its own run bar, as the Simple page does:
  // the store paints none of it.
  let headless = false;
  // favicon is the tab's icon link and bot the icon it was served with.
  // playing names what the icon steps through, from when, with the timer
  // that steps it next and when that is due.
  let favicon: Element | null = null,
    bot = '';
  let playing = '',
    playFrom = 0,
    playTimer = 0,
    playDue = 0;
  // PLAYS is how the animated icons step while the tab shows, in frames a
  // second, and the frames a hidden tab steps through at 1 a second, made
  // to read at that rate: the pupil a quarter turn at a time, the bot
  // shrinking every other second.
  const PLAYS: Record<string, { fps: number; hidden: number[] }> = { running: { fps: 4, hidden: [0, 2, 4, 6] }, waiting: { fps: 4, hidden: [0, 1] } };

  // flush paints what changed. Before the page's scripts start, as while
  // the run offers to update its file and has no design yet, it paints
  // only the run bar and what onBefore registered.
  function flush(): void {
    queued = false;
    if (!bar && !headless) return;
    if (!started) {
      if (bar) {
        paintBar(bar);
        paintIcon();
      }
      early.forEach(safely);
      document.dispatchEvent(new Event('looprail-update'));
      return;
    }
    early.forEach(safely);
    const paths = new Set(dirty),
      full = wholly;
    dirty.clear();
    wholly = false;
    if (bar) {
      paintBar(bar);
      paintIcon();
      paintWhere();
    }
    painters.forEach((fn) => safely(() => fn(paths, full)));
    if (opDirty || full) {
      opDirty = false;
      opPainters.forEach(safely);
    }
    document.dispatchEvent(new Event('looprail-update'));
  }

  // unserved marks the page as no longer served: once the run is over, its
  // events dropping, or a post failing to reach looprail, says the process
  // is gone. The page does not reconnect.
  function unserved(): void {
    if (isGone) return;
    isGone = true;
    connected = false;
    if (src) src.close();
    document.body.classList.add('gone');
    paintIcon();
    repaint();
    opTouch();
  }

  function connect(): void {
    const events = new EventSource('events');
    src = events;
    events.onmessage = (e: MessageEvent) => {
      let m: Message;
      try {
        m = JSON.parse(e.data);
      } catch {
        return;
      }
      // A design message comes after the snapshot, which says the page is
      // connected; on its own it says nothing of the run.
      if (m.type !== 'design') {
        seen = connected = true;
        lost = false;
      }
      store.receive(m);
      // The tab's icon is painted at once, not on the next frame: a
      // hidden tab runs no animation frame, and it is the tab the icon is
      // for.
      paintIcon();
    };
    // The events stay open after the run ended, while looprail serves the
    // page, so an error once it is over says looprail is gone.
    events.onerror = () => {
      if (store.over) {
        unserved();
        return;
      }
      connected = false;
      lost = events.readyState === EventSource.CLOSED;
      paintIcon();
      queue();
    };
  }

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  // put sets e's text only when it changes, so a screen reader in the run
  // bar's live region hears nothing of a paint that changed nothing.
  function put(e: HTMLElement, words: string): void {
    if (e.textContent !== words) e.textContent = words;
  }

  // runTime is how long the run has gone: from its first step's start to
  // now, or to its last step's end once it is over.
  function runTime(): string {
    let from = Infinity,
      to = -Infinity;
    store.steps.forEach((v) => {
      if (v.started) from = Math.min(from, new Date(v.started).getTime());
      if (v.finished) to = Math.max(to, new Date(v.finished).getTime());
    });
    if (from === Infinity) return '';
    return looprail.format.elapsed(from, store.over ? Math.max(from, to) : null);
  }

  // paintWhere paints the header's identity: the run's title, once a
  // person or its operator set one, in the title row and in the tab, in
  // place of the looprail's name, which the title row shows until then;
  // the short run id beside the looprail's name under it; and the path
  // chips of the looprail file, the run folder and the checkpoint, each
  // shown once its path is known, with the path relative to the folder
  // the run started in and the absolute one it copies.
  function paintWhere(): void {
    const run = store.run;
    if (looprail.page) looprail.page.tabTitle(run.title || '');
    const id = looprail.chips.runId(run.dir);
    const paths: Record<string, string | undefined> = { toml: store.drawn ? store.drawn.path : '', run: run.dir, checkpoint: run.checkpoint };
    document.querySelectorAll<HTMLElement>('.top .runid').forEach((shown) => {
      const code = shown.querySelector('code');
      if (code) code.textContent = id.slice(0, 7);
      shown.title = 'run ' + id;
      shown.hidden = !id;
    });
    document.querySelectorAll('.vtitle').forEach((head) => {
      const t = head.querySelector<HTMLElement>('.runtitle');
      if (!t) return;
      t.textContent = run.title || (store.drawn ? store.drawn.looprail : '') || 'looprail';
      t.classList.toggle('untitled', !run.title);
      head.classList.toggle('titled', !!run.title);
      let any = false;
      head.querySelectorAll<HTMLElement>('.pathchip').forEach((c) => {
        const p = paths[c.dataset.chip ?? ''] || '',
          rel = looprail.chips.relative(p, run.root);
        c.hidden = !p;
        any = any || !!p;
        c.dataset.path = p;
        c.dataset.rel = rel;
        c.setAttribute('aria-label', c.dataset.chip + ': copy the absolute path of ' + c.dataset.what + ', ' + rel);
      });
      const chips = head.querySelector<HTMLElement>('.runchips');
      if (chips) chips.hidden = !any;
    });
  }

  // A Meter is a limit that caps, as the run bar shows it: its key, its
  // name without the agent. prefix, its slots in use and waiting, and
  // whether it is saturated (full, or with a step waiting) or idle.
  interface Meter {
    key: string;
    name: string;
    used: number;
    max: number;
    waiting: number;
    full: boolean;
    idle: boolean;
  }

  // meters are the limits that cap, as the run bar's meters: the saturated
  // first, then by name, so the order holds still while nothing fills or
  // empties.
  function meters(ls: Record<string, LooprailLimitView>): Meter[] {
    return Object.keys(ls || {})
      .filter((k) => ls[k] && (ls[k].max || 0) > 0)
      .map((k) => {
        const l = ls[k],
          max = l.max || 0,
          used = l.in_use || 0,
          waiting = l.waiting || 0;
        return { key: k, name: k.indexOf('agent.') === 0 ? k.slice(6) : k, used, max, waiting, full: used >= max || waiting > 0, idle: used === 0 && waiting === 0 };
      })
      .sort((a, b) => (b.full ? 1 : 0) - (a.full ? 1 : 0) || (a.name < b.name ? -1 : a.name > b.name ? 1 : a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
  }

  // A stat group of the run bar is { label, parts }: parts each a list of
  // [text, class] pieces. part is one value and its word.
  type Piece = [string, string];
  interface Group {
    label: string;
    parts: Piece[][];
  }

  function part(n: string, word: string): Piece[] {
    return [
      [n, 'sn'],
      [' ' + word, 'sw'],
    ];
  }

  function tokens(t: LooprailTokens | null): Piece[][] {
    if (!t) return [];
    const count = looprail.kit.count;
    const parts: Piece[][] = [];
    if (t.in || t.out) parts.push(part(count(t.in), 'in'), part(count(t.out), 'out'));
    // A cut-off turn's harness reported no spend, which the counts leave out.
    if (t.unknown) parts.push(t.in || t.out ? part('+', 'unknown') : part('unknown', '(cut off)'));
    if (t.context) parts.push(part(count(t.context), 'ctx'));
    return parts;
  }

  // code is what the agents changed and read, as the CODE group shows it.
  function code(c: LooprailChanges | undefined): Piece[][] {
    if (!c) return [];
    const parts: Piece[][] = [
      [
        ['+' + (c.added || 0), 'add'],
        [' −' + (c.removed || 0), 'del'],
      ],
    ];
    if (c.files_edited) parts.push(part(String(c.files_edited), 'edited'));
    parts.push(part(String(c.files_read || 0), 'read'));
    return parts;
  }

  // groups are the stat groups of the run bar's Slots & totals: the tokens
  // and what the agents changed, each left out when it has nothing. The
  // status bar's progress bar shows the steps.
  function groups(t: LooprailTokens | null, c: LooprailChanges | undefined): Group[] {
    const out: Group[] = [];
    const tk = tokens(t),
      cd = code(c);
    if (tk.length) out.push({ label: 'tokens', parts: tk });
    if (cd.length) out.push({ label: 'code', parts: cd });
    return out;
  }

  // summed is what Slots & totals says on one line while it is folded:
  // the slots in use of those there are, the context, or else the tokens
  // in and out, and the code added and removed.
  function summed(ms: Meter[], t: LooprailTokens | null, c: LooprailChanges | undefined): Piece[] {
    const out: Piece[] = [];
    const used = ms.reduce((n, m) => n + m.used, 0),
      max = ms.reduce((n, m) => n + m.max, 0);
    if (max) out.push([String(used), 'sn'], ['/' + max + ' busy', 'sw']);
    const count = looprail.kit.count;
    if (t && (t.context || t.in || t.out)) {
      if (out.length) out.push([' · ', 'sw']);
      out.push(t.context ? [count(t.context), 'sn'] : [count(t.in + t.out), 'sn'], [t.context ? ' ctx' : ' tok', 'sw']);
    }
    if (c) {
      if (out.length) out.push([' · ', 'sw']);
      out.push(['+' + (c.added || 0), 'add'], [' −' + (c.removed || 0), 'del']);
    }
    return out;
  }

  function changes(c: LooprailChanges | undefined): string {
    if (!c) return '';
    const edited = c.files_edited ? c.files_edited + (c.files_edited === 1 ? ' file edited, ' : ' files edited, ') : '';
    return '+' + c.added + ' -' + c.removed + ', ' + edited + c.files_read + (c.files_read === 1 ? ' file read' : ' files read');
  }

  // meterEl is one meter of the run bar: its name, a thin bar of its slots
  // in use, used/max and a +N badge while steps wait. A screen reader
  // reads the name and the words after it, in place of the bar, the
  // numbers and the badge.
  function meterEl(m: Meter): HTMLElement {
    const e = el('span', 'meter' + (m.full ? ' full' : m.idle ? ' idle' : ''));
    e.setAttribute('role', 'listitem');
    e.title = m.key;
    e.dataset.limit = m.key;
    const track = el('span', 'mbar'),
      fill = el('span', 'mfill');
    fill.style.width = Math.min(100, Math.round((m.used / m.max) * 100)) + '%';
    track.append(fill);
    const used = el('span', 'mcount', m.used + '/' + m.max);
    track.setAttribute('aria-hidden', 'true');
    used.setAttribute('aria-hidden', 'true');
    e.append(el('span', 'mname', m.name), track, used);
    if (m.waiting) {
      const badge = el('span', 'mwait', '+' + m.waiting);
      badge.setAttribute('aria-hidden', 'true');
      e.append(badge);
    }
    e.append(el('span', 'sronly', ', ' + m.used + ' of ' + m.max + ' in use, ' + m.waiting + ' waiting'));
    return e;
  }

  // groupEl is one stat group of the run bar: its label, the segmented bar
  // of the steps by state, and its parts between dots.
  function groupEl(g: Group): HTMLElement {
    const e = el('span', 'stat s-' + g.label);
    e.dataset.stat = g.label;
    e.append(el('span', 'slabel', g.label), ' ');
    g.parts.forEach((p, i) => {
      if (i) e.append(el('span', 'sdot', ' · '));
      const at = el('span', 'spart');
      p.forEach((piece) => at.append(el('span', piece[1], piece[0])));
      e.append(at);
    });
    return e;
  }

  // shownParts is what the meters and stat groups were last painted from,
  // so a paint that changes neither leaves them, and what a screen reader
  // hears of them, as they are.
  let shownParts = '';

  function paintParts(b: Bar, ms: Meter[], gs: Group[], sum: Piece[]): void {
    const key = JSON.stringify([ms, gs, sum]);
    if (key === shownParts) return;
    shownParts = key;
    b.fold.hidden = !ms.length && !gs.length;
    b.sum.replaceChildren(...sum.map((p) => el('span', p[1], p[0])));
    b.gauges.replaceChildren(...ms.map(meterEl));
    b.gauges.hidden = !ms.length;
    b.stats.replaceChildren(...gs.map(groupEl));
    b.stats.hidden = !gs.length;
  }

  // tally counts the steps by state, and adds up their tokens. Once the
  // run ended, a step still running counts as stopped and one still
  // pending as notrun.
  function tally(end: boolean): { n: Record<string, number>; t: LooprailTokens | null } {
    const n: Record<string, number> = {};
    let t: LooprailTokens | null = null;
    store.steps.forEach((v) => {
      const st = (end && v.status === 'running' ? 'stopped' : end && v.status === 'pending' ? 'notrun' : v.status) ?? 'undefined';
      n[st] = (n[st] || 0) + 1;
      if (v.tokens)
        t = {
          in: (t ? t.in : 0) + (v.tokens.in || 0),
          out: (t ? t.out : 0) + (v.tokens.out || 0),
          context: (t ? t.context || 0 : 0) + (v.tokens.context || 0),
          unknown: (t ? !!t.unknown : false) || !!v.tokens.unknown,
        };
    });
    return { n, t };
  }

  // waits are the wait steps, and items, of the latest loops that wait on
  // their condition, each in words with the time left of its timeout,
  // apart from the answers the run waits for: no person answers them.
  function waits(): string[] {
    const out: string[] = [];
    const said = (w: LooprailWaitView) => waitWords(w) + (w.left ? ', ' + w.left + ' left' : '');
    store.steps.forEach((v) => {
      if (v.earlier) return;
      if (v.wait) out.push((v.shown || v.name) + ' ' + said(v.wait));
      for (const it of v.items || []) if (it.wait) out.push((v.shown || v.name) + ' item ' + (it.index + 1) + ' ' + said(it.wait));
    });
    return out;
  }

  // named are the steps of the latest loops in status, by name, as a
  // phrase: step a, steps a and b, or the first three and how many more.
  function named(status: string): string {
    const ns: string[] = [];
    store.steps.forEach((v) => {
      if (!v.earlier && v.status === status) ns.push(v.shown || v.name || '');
    });
    if (!ns.length) return '';
    if (ns.length === 1) return 'step ' + ns[0];
    const shown = ns.length > 3 ? ns.slice(0, 3).concat([ns.length - 3 + ' more']) : ns;
    return 'steps ' + shown.slice(0, -1).join(', ') + ' and ' + shown[shown.length - 1];
  }

  const SVG = 'http://www.w3.org/2000/svg';

  function svgEl(tag: string, attrs: Record<string, string>): SVGElement {
    const e = document.createElementNS(SVG, tag);
    Object.keys(attrs).forEach((k) => e.setAttribute(k, attrs[k]));
    return e;
  }

  // endIcon is the icon of the end: a ring with the end's own shape in it.
  function endIcon(end: string): SVGElement {
    const s = svgEl('svg', { class: 'endicon', viewBox: '0 0 24 24', 'aria-hidden': 'true', focusable: 'false' });
    s.append(svgEl('circle', { cx: '12', cy: '12', r: '10' }), svgEl(...ENDS[end].shape));
    return s;
  }

  // copyButton copies words, and says on itself whether it did.
  function copyButton(words: string): HTMLButtonElement {
    const b = el('button', 'btn runcopy', 'Copy');
    b.type = 'button';
    b.title = 'Copy the command that continues the run';
    b.setAttribute('aria-label', b.title);
    b.addEventListener('click', () => {
      void looprail.kit.copy(words).then((ok) => {
        b.textContent = ok ? 'Copied' : 'Select and copy';
        setTimeout(() => {
          b.textContent = 'Copy';
        }, 1500);
      });
    });
    return b;
  }

  // shownEnd is what the words of an ended run were last drawn from.
  let shownEnd = '';

  // paintEnd paints the run bar of a run that ended: the pill grows into
  // the badge that names the end, with its icon; the words say how it
  // ended, the step that failed or was stopped and how to continue it,
  // with a Copy button; and the stat groups stay, with the steps counted
  // as they ended and the changes. The badge and the words are drawn again
  // only when they change, so a screen reader hears the end once.
  function paintEnd(b: Bar, end: string): void {
    const run = store.run,
      tl = tally(true);
    paintParts(b, [], groups(tl.t, run.changes), summed([], tl.t, run.changes));
    const badge = 'runstate is-end end-' + end;
    if (b.pill.className !== badge || b.pill.textContent !== end) {
      b.pill.className = badge;
      b.pill.replaceChildren(endIcon(end), document.createTextNode(end));
    }
    const failed = named('failed'),
      stopped = named('running');
    const key = JSON.stringify([end, run.exit, run.verdict || '', failed, stopped, run.resume || '', run.kept || '', isGone]);
    if (key === shownEnd) return;
    shownEnd = key;
    let why = run.verdict || '';
    if (end === 'failed' && failed) why = failed + ' failed';
    else if (end !== 'passed' && stopped) why += (why ? ' ' : '') + 'while ' + stopped + ' ran';
    b.text.replaceChildren(ENDS[end].head + ', exit ' + run.exit + (why ? ': ' + why : '') + '.');
    if (run.resume) b.text.append(' To continue it, run ', el('code', '', run.resume), ' ', copyButton(run.resume));
    if (run.kept) b.text.append(' ' + run.kept);
    if (isGone) b.text.append(' ' + GONE);
  }

  function paintBar(b: Bar): void {
    const run = store.run,
      over = store.over,
      end = store.end(),
      took = runTime();
    put(b.clock, end && took ? 'took ' + took : took);
    b.clock.hidden = !b.clock.textContent;
    put(b.freshness, isGone ? 'Run ended · looprail stopped' : over ? 'Run ended' : connected ? 'Connected' : seen ? 'Disconnected · reconnecting' : 'Connecting');
    b.freshness.dataset.connected = connected ? 'yes' : 'no';
    b.text.hidden = false;
    if (end) {
      paintEnd(b, end);
      return;
    }
    if (!connected && !over) {
      b.pill.className = 'runstate st-pending';
      b.pill.textContent = seen ? 'reconnecting' : 'connecting';
      b.text.textContent = lost
        ? 'Lost the run: looprail may have stopped. Reload to try again.'
        : seen
          ? 'Lost the connection to the run. Reconnecting.'
          : 'Connecting to the run.';
      paintParts(b, [], [], []);
      return;
    }
    // A run looprail stopped following, with no exit, did not end as far
    // as the page knows: it keeps its quiet look.
    if (over) {
      b.pill.className = 'runstate st-pending';
      b.pill.textContent = 'not followed';
      b.text.textContent = (run.verdict || 'looprail stopped following the run') + '.';
      if (run.changes) b.text.append(' Changes: ' + changes(run.changes) + '.');
      if (run.resume) b.text.append(' To continue it, run ', el('code', '', run.resume));
      if (isGone) b.text.append(' ' + GONE);
      paintParts(b, [], [], []);
      return;
    }
    const idle = run.state === 'running' && !!run.idle;
    b.pill.className = 'runstate st-' + (run.pause ? 'asking' : idle ? 'waiting' : run.state === 'running' ? 'running' : 'pending');
    b.pill.textContent = run.pause || (idle ? 'waiting' : run.state);
    const tl = tally(false),
      notes: string[] = [],
      waiting = store.open.size;
    const ms = meters(store.limits),
      gs = groups(tl.t, run.changes);
    if (run.pause === 'pausing') notes.push('pausing: the running steps finish, and no new step starts');
    else if (run.pause === 'paused') notes.push('paused: no step runs until the run is resumed');
    if (waiting) notes.push(waiting === 1 ? 'the run waits for an answer' : 'the run waits for ' + waiting + ' answers');
    notes.push(...waits());
    if (!notes.length && !ms.length && !gs.length) notes.push('The run is starting.');
    b.text.textContent = notes.join(' · ');
    b.text.hidden = !notes.length;
    paintParts(b, ms, gs, summed(ms, tl.t, run.changes));
  }

  // runIcon names the tab's icon for the run: its end, passed, failed,
  // cancelled or interrupted, once it ended with an exit, '' for the bot
  // while the page is not connected, looprail stopped following it or no
  // run event came, waiting while a request is open, a person has it
  // pausing or paused or it waits only on wait steps, else running.
  function runIcon(): string {
    const end = store.end();
    if (end) return end;
    if (store.over || !connected || !store.ran) return '';
    return store.open.size || store.run.pause || store.run.idle ? 'waiting' : 'running';
  }

  // play is how the tab's icon named name steps, or null when it holds
  // still: running steps while the run goes, waiting only while a request
  // is open, not while a person has the run paused. Both step also when
  // the system asks for reduced motion: the icon sits outside the page, is
  // 16 px and moves at most 4 times a second. A hidden tab steps through
  // its own frames at 1 a second.
  function play(name: string): { key: string; frames: string[]; seq: number[]; fps: number } | null {
    const frames = (looprail.frames || {})[name],
      p = PLAYS[name];
    if (!p || !frames || !frames.length || (name === 'waiting' && !store.open.size)) return null;
    if (document.hidden) return { key: name + ' hidden', frames, seq: p.hidden, fps: 1 };
    return { key: name, frames, seq: frames.map((_f, i) => i), fps: p.fps };
  }

  // paintIcon sets the tab's icon, only when it changes, so the browser
  // loads it again only then. It runs on each event and lost connection,
  // as well as on each paint, so a hidden tab's icon follows the run. An
  // animated icon starts at its first frame and picks each frame from the
  // clock, so a late timer skips frames and never falls behind; its timer
  // calls it again when the next frame is due, and stops when the icon
  // holds still.
  function paintIcon(): void {
    if (!favicon) return;
    const icons = looprail.icons || {},
      name = runIcon();
    const p = play(name),
      now = performance.now();
    let href = (name && icons[name]) || bot;
    if (p) {
      if (p.key !== playing) {
        playing = p.key;
        playFrom = now;
      }
      const k = Math.floor(((now - playFrom) * p.fps) / 1000),
        due = playFrom + ((k + 1) * 1000) / p.fps;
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
  function stepIcon(): void {
    playTimer = 0;
    paintIcon();
  }

  // replied is the reply res answers with, its body {} when it is no JSON.
  function replied(res: Response): Promise<LooprailReply> {
    return res.json().then(
      (j: LooprailReplyBody) => ({ status: res.status, body: j }),
      () => ({ status: res.status, body: {} }),
    );
  }

  // send fetches url with init and resolves to { status, body }. With
  // signal aborted it resolves to status 0 with body.aborted set; when it
  // reaches no server, its error starts with failed.
  function send(url: string, init: RequestInit, failed: string, signal?: AbortSignal): Promise<LooprailReply> {
    if (signal) init.signal = signal;
    return Promise.resolve()
      .then(() => fetch(url, init))
      .then(replied)
      .catch((e: unknown) => {
        if (signal && signal.aborted) return { status: 0, body: { error: 'stopped by you', aborted: true } };
        // fetch fails only when it reaches no server: once the run is
        // over, looprail is gone.
        if (store.over) {
          unserved();
          return { status: 0, body: { error: GONE, gone: true } };
        }
        return { status: 0, body: { error: failed + ': ' + String(e) } };
      });
  }

  // post sends body to url as JSON, as send does.
  function post(url: string, body: object, what: string, signal?: AbortSignal): Promise<LooprailReply> {
    const init: RequestInit = { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
    return send(url, init, 'Could not post the ' + what, signal);
  }

  export function answer(id: string, body: object): Promise<LooprailReply> {
    return post('reply', Object.assign({}, body, { reply: 'answer', id }), 'answer');
  }

  // upload sends a file as itself, as application/octet-stream, which only
  // the page's own origin may post.
  export function upload(id: string, file: File): Promise<LooprailReply> {
    const q = new URLSearchParams({ id, name: file.name || 'upload' });
    const init: RequestInit = { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file };
    return send('upload?' + q.toString(), init, 'Could not send ' + (file.name || 'the file'));
  }

  export function control(action: string): Promise<LooprailReply> {
    return post('reply', { reply: 'control', action }, action);
  }

  export function ask(question: string, signal?: AbortSignal): Promise<LooprailReply> {
    return post('reply', { reply: 'operator', operator: 'ask', question }, 'question', signal);
  }

  export function reflect(signal?: AbortSignal): Promise<LooprailReply> {
    return post('reply', { reply: 'operator', operator: 'reflect' }, 'Self-reflect', signal);
  }

  export function stop(id: string): Promise<LooprailReply> {
    return post('reply', { reply: 'operator', operator: 'stop', id }, 'stop');
  }

  export function signal(place: string, fail: boolean, message: string): Promise<LooprailReply> {
    return post('reply', { reply: 'signal', signal: place, fail, message }, fail ? 'failure' : 'release');
  }

  // title sets the run's title a person gives, or with an empty one hands
  // it back to the operator.
  export function title(text: string): Promise<LooprailReply> {
    return post('reply', { reply: 'title', title: text }, 'title');
  }

  // get reads url as JSON and resolves to { status, body }.
  function get(url: string, what: string | undefined): Promise<LooprailReply> {
    return Promise.resolve()
      .then(() => fetch(url))
      .then(replied)
      .catch((e: unknown) => {
        if (store.over) unserved();
        return { status: 0, body: { error: 'Could not read the ' + what + ': ' + String(e) } };
      });
  }

  // content reads what the events point to, of a kind, with params.
  export function content(of: string, params: Record<string, unknown>, what?: string): Promise<LooprailReply> {
    return get(looprail.content.url(of, params), what);
  }

  export function note(step: string): Promise<LooprailReply> {
    return content('note', { step }, 'note');
  }

  export function transcript(n: number): Promise<LooprailReply> {
    return content('transcript', { n }, 'transcript');
  }

  export function output(step: string, item?: number | null): Promise<LooprailReply> {
    return content('output', { step, item }, 'output');
  }

  export function brief(path: string): Promise<LooprailReply> {
    return content('brief', { path }, 'brief');
  }

  export function answerAt(path: string, item?: number | null): boolean {
    return !document.dispatchEvent(new CustomEvent('looprail-answer', { cancelable: true, detail: { path, item } }));
  }

  export function run(): LooprailRunView {
    return store.run;
  }
  export function step(name: string): LooprailStepView | null {
    return store.steps.get(name) || null;
  }
  export function all(): LooprailStepView[] {
    return Array.from(store.steps.values());
  }
  export function executions(path: string): LooprailStepView[] {
    return store.executions(path);
  }
  export function refs(path: string): ((ref: string) => string | undefined) | null {
    return store.refs(path);
  }
  export function status(path: string): string | null {
    return store.status(path);
  }
  export function requests(): LooprailRequestView[] {
    return Array.from(store.open.values());
  }
  export function limits(): Record<string, LooprailLimitView> {
    return store.limits;
  }
  export function over(): boolean {
    return store.over;
  }
  export function watched(): boolean {
    return store.watched;
  }
  export function end(): string {
    return store.end();
  }
  export function gone(): boolean {
    return isGone;
  }
  export function following(): boolean {
    return follow;
  }
  export function onPaint(fn: (paths: Set<string>, all: boolean) => void): void {
    painters.push(fn);
    if (seen) repaint();
  }
  export function onBefore(fn: () => void): void {
    early.push(fn);
    if (seen) queue();
  }
  export function says(status: string, on?: string): string {
    return store.says(status, on);
  }
  export function records(): LooprailRecord[] {
    return store.tail.slice();
  }
  export function onRecord(fn: (record: LooprailRecord) => void): void {
    hearers.push(fn);
  }
  export function work(): LooprailWork | null {
    return store.work;
  }
  export function turns(): LooprailTurn[] {
    return store.turns.slice();
  }
  export function keepTurn(t: LooprailTurn): void {
    store.turned(t);
  }
  export function onOperator(fn: () => void): void {
    opPainters.push(fn);
    if (seen) opTouch();
  }
  export function design(): LooprailDesignEvent | null {
    return store.drawn;
  }
  export function kinds(): Record<string, number> {
    return store.kinds;
  }
  export function onDesign(fn: (design: LooprailDesignEvent) => void | Promise<unknown>): void {
    drawers.push(fn);
  }
  export function states(): LooprailStateView[] {
    return Array.from(store.states.values());
  }
  export function state(key: string): LooprailStateView | null {
    return store.states.get(key) || null;
  }
  export function onState(fn: (view: LooprailStateView, fresh: boolean) => void): void {
    stateHearers.push(fn);
  }
  export function since(): number {
    return store.begun || 0;
  }

  // setup builds the run bar's parts once the page loaded, and follows the
  // run's events: the meters and the stat groups of Slots & totals after
  // its chevron and its folded line, then the run time, Connected and
  // Follow live at its end.
  function setup(): void {
    if (document.body.dataset.page === 'simple') {
      headless = true;
      connect();
      return;
    }
    const b = document.getElementById('runbar');
    if (!b) return;
    const pill = b.querySelector<HTMLElement>('.runstate'),
      text = b.querySelector<HTMLElement>('.runtext');
    if (!pill || !text) return;
    favicon = document.querySelector('link[rel="icon"]');
    bot = favicon ? favicon.getAttribute('href') || '' : '';
    // The icon follows a change of whether the tab shows, at once.
    document.addEventListener('visibilitychange', paintIcon);
    const fold = b.querySelector<HTMLElement>('.fold[data-fold="slots"]') || el('span', 'fold');
    const sum = b.querySelector<HTMLElement>('.foldsum.slots') || el('span', 'foldsum slots');
    if (!sum.isConnected) pill.after(sum);
    fold.hidden = true;
    let end = b.querySelector<HTMLElement>('.runend');
    if (!end) {
      end = el('span', 'runend');
      b.append(end);
    }
    const gauges = el('span', 'runmeters');
    gauges.setAttribute('role', 'list');
    gauges.setAttribute('aria-label', 'Limits in use');
    gauges.hidden = true;
    const stats = el('span', 'runstats');
    stats.hidden = true;
    sum.after(gauges, stats);
    const clock = el('span', 'runclock');
    clock.hidden = true;
    const freshness = el('span', 'freshness', 'Connecting');
    const box = el('input');
    box.type = 'checkbox';
    box.checked = true;
    box.addEventListener('change', () => {
      follow = box.checked;
      if (follow) repaint();
      else queue();
    });
    const followLabel = el('label', 'follow');
    followLabel.append(box, ' Follow live');
    end.append(clock, freshness, followLabel);
    bar = { pill, text, clock, freshness, gauges, stats, fold, sum };
    setInterval(() => {
      if (!store.over && bar) {
        clock.textContent = runTime();
        clock.hidden = !clock.textContent;
      }
    }, 1000);
    connect();
  }

  if (typeof document !== 'undefined') document.addEventListener('DOMContentLoaded', setup);
}
