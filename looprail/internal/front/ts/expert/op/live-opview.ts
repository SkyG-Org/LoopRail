// live-opview.js draws the Ask Operator view of the live page, which
// the header's Ask Operator control opens (page.js routes
// #<view>~operator to it). The control is the Simple page's, which the
// server draws for a run with an operator as the header's op part, and
// live-opctl.js keeps its badge and its label; on this page a click on it
// opens this view, and on it again, Close Operator, returns to the mode
// the view was opened from, as looprail.opctl.closeTo says. The page
// switch's Expert leaves this view for the Expert page's other views.
// The Simple page shows this view too, at #operator, and keeps its
// control itself, in simple/page.ts. The view (.opview) holds, top
// to bottom, the operator's state and its note on the run; its latest
// status update, with its headline, detail, worries and estimate, and the
// earlier updates folded under it, newest first, none before the first;
// Now, every turn it takes at once, oldest first, each with its live
// trail, its Stop and, for a note turn on several steps, those steps, or
// that it is idle;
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
// greyed out, with a note that names looprail runs reflect and looprail runs ask.
namespace looprail.opView {
  const live = looprail.live;

  // A turn this page asked for itself, marked page, or one the operator
  // runs or has queued.
  interface PageTurn extends LooprailOpTurn {
    page?: boolean;
  }

  // The kinds of turn a person asks for.
  type Asked = 'answer' | 'reflection';

  // view is null until build made the view; build makes every part below
  // with it, and nothing reads them before.
  let view: HTMLElement | null = null;
  let state!: HTMLElement;
  let runNote!: HTMLElement;
  let update!: HTMLElement;
  let updateSig = '';
  let nowBody!: HTMLElement;
  let queueBox!: HTMLElement;
  let queueList!: HTMLElement;
  let form!: HTMLFormElement;
  let box!: HTMLTextAreaElement;
  let send!: HTMLButtonElement;
  let said!: HTMLElement;
  let pending!: HTMLElement;
  let reflectBox!: HTMLElement;
  let reflectBtn!: HTMLButtonElement;
  let reflectSaid!: HTMLElement;
  let reflectWait!: HTMLElement;
  let reflection!: HTMLElement;
  let pastBox!: HTMLElement;
  let pastList!: HTMLElement;
  let histBox!: HTMLElement;
  let histList!: HTMLElement;
  let goneNote!: HTMLElement;
  let goneSig = '';
  const REFLECT_TIP = 'Have the operator look back at the run and say how the looprail could be faster or more reliable';
  let asking = false;
  let reflecting = false;
  let nowSig = '';
  let reflectSig = '';
  // posted are the turns this page asked for whose reply has not come,
  // shown as waiting once the run's events ended, by kind.
  const posted: Record<Asked, PageTurn | null> = { answer: null, reflection: null };
  let seq = 0;
  const STATES: Record<string, string> = { running: 'watches the run', stopped: 'stopped with the run', failed: 'failed', reflected: 'reflected on the run' };
  // ASKED are the turns a person asked for, shown under the ask box and
  // Self-reflect while they wait or run, never in Queued.
  const ASKED: Record<string, boolean> = { answer: true, reflection: true };

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string | null): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function markdown(text: string): HTMLElement {
    return looprail.markdown.container(text);
  }

  // clockOf is a clock that counts from from, which live-opfeed.js ticks.
  function clockOf(from: string | undefined): HTMLElement {
    const c = el('span', 'lop-clock', looprail.format.elapsed(from));
    c.dataset.since = from || '';
    return c;
  }

  function stopButton(t: LooprailTurn): HTMLElement {
    const b = el('button', 'btn lop-stop', '✕ stop');
    b.type = 'button';
    b.dataset.opStop = t.id;
    b.title = 'Stop this turn of the operator: it ends without an answer, and the operator goes on';
    return b;
  }

  // at is when the turn t ended, else started, else was queued, as the
  // reader's locale writes a time.
  function at(t: LooprailTurn): string {
    const d = new Date(t.ended || t.started || t.queued);
    return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString();
  }

  function section(cls: string, title: string): HTMLElement {
    const s = el('section', 'lop-part ' + cls);
    s.append(el('h3', 'lop-sub', title));
    return s;
  }

  // post marks a turn of kind the page asked for as waiting, and returns
  // the signal that stops it. Its stop aborts the page's own post, which
  // ends the turn on the server: once the run ended the page hears no
  // events, so it never learns the turn's id to stop it by.
  function post(kind: Asked, q: string): AbortSignal {
    const now = new Date().toISOString();
    const halt = new AbortController();
    const t: PageTurn = { id: 'page-' + ++seq, kind: kind, ask: q, queued: now, started: now, lines: [], page: true };
    posted[kind] = t;
    looprail.op.onStop(t.id as string, () => {
      halt.abort();
    });
    return halt.signal;
  }

  // replied keeps the turn a reply of kind names. With none, once the
  // run's events ended, it keeps what the reply holds as the turn, or a
  // stopped turn when a person stopped it.
  function replied(kind: Asked, res: LooprailReply, text: string | undefined): void {
    const asked = posted[kind];
    const b = res.body || {};
    posted[kind] = null;
    if (asked) looprail.op.onStop(asked.id as string, null);
    let t = b.turn;
    if (!t && live.over() && asked && (res.status === 200 || b.aborted)) {
      t = {
        kind: kind,
        ask: asked.ask,
        queued: asked.queued,
        started: asked.started,
        ended: new Date().toISOString(),
        outcome: b.aborted ? 'stopped' : 'done',
        result: b.aborted ? '' : text,
      };
    }
    if (t) live.keepTurn(t);
  }

  // gone says looprail stopped serving the page, so nothing here posts.
  function gone(): boolean {
    return !!(live.gone && live.gone());
  }

  // folder is the run folder the commands of the gone note name.
  function folder(): string {
    return live.run().dir || '<run folder>';
  }

  function goneTip(cmd: string): string {
    return 'looprail stopped serving this page: run looprail runs ' + cmd + ' ' + folder() + ' instead';
  }

  function ask(): void {
    const q = box.value;
    if (asking || gone() || !q.trim()) return;
    asking = true;
    said.textContent = '';
    const signal = post('answer', q);
    paint();
    void live.ask(q, signal).then((res) => {
      asking = false;
      const b = res.body || {};
      replied('answer', res, b.answer);
      if (res.status === 200) box.value = '';
      else if (!b.gone && !/stopped by you/.test(b.error || '')) said.textContent = b.error || 'The operator did not answer (' + res.status + ').';
      paint();
    });
  }

  function reflect(): void {
    if (reflecting || reflectBtn.disabled) return;
    reflecting = true;
    reflectSaid.textContent = '';
    const signal = post('reflection', '');
    paint();
    void live.reflect(signal).then((res) => {
      const b = res.body || {};
      reflecting = false;
      replied('reflection', res, b.reflection);
      if (res.status !== 200 && !b.gone && !/stopped by you/.test(b.error || '')) reflectSaid.textContent = b.error || 'The operator did not reflect (' + res.status + ').';
      paint();
    });
  }

  function build(): void {
    const requests = document.getElementById('requests');
    if (!requests) return;
    const v = el('section', 'opview');
    v.dataset.el = 'operator';
    v.setAttribute('aria-label', "The run's operator");
    v.hidden = true;
    const head = el('h2', 'lop-head');
    state = el('span', 'lop-state');
    head.append(looprail.op.mark(), ' ', state);
    runNote = el('p', 'lop-note');
    update = el('section', 'lop-update');
    update.dataset.el = 'operator-update';
    update.setAttribute('aria-label', "The operator's latest status update");
    update.hidden = true;
    const now = section('lop-nowpart', 'Now');
    nowBody = el('div', 'lop-nowbody');
    now.append(nowBody);
    queueBox = section('lop-queue', 'Queued');
    queueList = el('ul', 'lop-queued');
    queueBox.append(queueList);
    form = el('form', 'lop-ask');
    form.noValidate = true;
    const lab = el('label', 'lrq-label', 'Ask the operator about the run');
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
    v.append(head, runNote, update, now, queueBox, goneNote, form, reflectBox, pastBox, histBox);
    requests.after(v);
    view = v;
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      ask();
    });
    box.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
        e.preventDefault();
        ask();
      }
    });
    reflectBtn.addEventListener('click', reflect);
  }

  // turnSig is what paintNow redraws a running turn on: a tool line ends
  // in place, as done: or failed: in place of call:.
  function turnSig(t: LooprailOpTurn): string {
    const lines = t.lines || [];
    const last = lines.length ? lines[lines.length - 1] : null;
    return t.id + '|' + (t.started ? 's' : '') + '|' + lines.length + '|' + (last ? last.n + ':' + String(last.text).slice(0, 6) + String(last.text).length : '');
  }

  // paintNow draws every running turn, oldest first, each with its live
  // trail and its own Stop. A turn whose signature did not change keeps
  // its block, and its feed where it was scrolled.
  function paintNow(o: LooprailOperatorView, running: LooprailOpTurn[]): void {
    const stops = !!o.stop;
    const sig = running.length ? running.map(turnSig).join('/') + '|' + stops : 'idle|' + o.state;
    if (sig === nowSig) return;
    nowSig = sig;
    if (!running.length) {
      nowBody.replaceChildren(el('p', 'lop-idle', o.state === 'running' ? "The operator is idle: it waits for the run's next event." : 'The operator ' + (STATES[o.state || ''] || o.state) + '.'));
      return;
    }
    const had = new Map<string | undefined, HTMLElement>();
    nowBody.querySelectorAll<HTMLElement>(':scope > .lop-run').forEach((e) => {
      had.set(e.dataset.turn, e);
    });
    const scroll: HTMLElement[] = [];
    const out = running.map((cur) => {
      const lines = cur.lines || [];
      const s = turnSig(cur) + '|' + stops;
      let e = had.get(cur.id);
      if (e && e.dataset.sig === s) return e;
      const old = e && e.querySelector('.lv-feed');
      const stuck = !old || old.scrollTop + old.clientHeight >= old.scrollHeight - 4;
      e = el('div', 'lop-run');
      e.dataset.turn = cur.id;
      e.dataset.sig = s;
      const line = el('p', 'lop-turn');
      line.append(el('strong', '', looprail.op.purpose(cur)), ' · ', clockOf(cur.started || cur.queued));
      if (stops) line.append(' ', stopButton(cur));
      e.append(line);
      if (cur.kind === 'answer' && cur.ask) e.append(el('p', 'lop-q', cur.ask));
      if (cur.steps && cur.steps.length > 1) {
        const on = el('ul', 'lop-steps');
        on.setAttribute('aria-label', 'The steps it writes a note on');
        cur.steps.forEach((step) => {
          on.append(el('li', '', step));
        });
        e.append(on);
      }
      const feed = looprail.op.trail(lines, 'op|' + cur.id, !!cur.ended);
      feed.classList.add('lop-feed');
      feed.setAttribute('aria-label', 'What the operator does');
      e.append(lines.length ? feed : el('p', 'lv-more', 'It is starting the turn.'));
      if (stuck && lines.length) scroll.push(feed);
      return e;
    });
    nowBody.replaceChildren(...out);
    scroll.forEach((f) => {
      f.scrollTop = f.scrollHeight;
    });
  }

  function paintQueue(o: LooprailOperatorView, queued: LooprailTurn[]): void {
    queueBox.hidden = !queued.length;
    queueList.replaceChildren(
      ...queued.map((t) => {
        const li = el('li', 'lop-qd');
        li.append(el('span', '', looprail.op.purpose(t)), ' · queued ', clockOf(t.queued));
        if (o.stop) li.append(' ', stopButton(t));
        return li;
      }),
    );
  }

  // keepStatus fills into with a status line per turn of list, kept by its
  // id, so a line that changes crossfades in place.
  function keepStatus(into: HTMLElement, list: PageTurn[], o: LooprailOperatorView, words: (t: PageTurn) => string): void {
    const had = new Map<string | undefined, HTMLElement>();
    into.querySelectorAll<HTMLElement>(':scope > .lop-wait').forEach((e) => {
      had.set(e.dataset.turn, e);
    });
    const out = list.map((t) => {
      let e = had.get(t.id);
      const stops = !!o.stop || !!t.page;
      const status = e && e.querySelector<HTMLElement>('.lop-status');
      if (e && status && !!e.querySelector('.lop-stop') === stops) {
        looprail.op.paint(status, t);
        return e;
      }
      e = el('div', 'lop-wait');
      e.dataset.turn = t.id;
      if (words(t)) e.append(el('p', 'lop-q', words(t)));
      e.append(looprail.op.status(t, { stop: stops }));
      return e;
    });
    into.replaceChildren(...out);
  }

  // fold is the fold of a finished turn t, made once and kept by key: its
  // line says what it was, and it opens to what it gave and its transcript.
  function fold(list: HTMLElement, key: string, t: LooprailTurn, title: string): HTMLDetailsElement {
    const sig = t.outcome + '|' + t.verdict + '|' + (t.result || '').length + '|' + (t.error || '');
    let d = list.querySelector<HTMLDetailsElement>(':scope > [data-key="' + key + '"]');
    if (d && d.dataset.sig === sig) return d;
    const open = !!(d && d.open);
    d = el('details', 'lop-done is-' + (t.outcome || 'ended'));
    d.dataset.key = key;
    d.dataset.sig = sig;
    d.open = open;
    const sum = el('summary');
    sum.append(el('span', 'lop-what', title), el('span', 'lop-out', looprail.op.outcome(t)), el('span', 'lop-at', at(t)));
    const body = el('div', 'lop-donebody');
    if (t.result) {
      const a = el('div', 'lop-a');
      a.append(looprail.op.mark(), markdown(t.result));
      body.append(a);
    } else if (t.outcome === 'stopped') body.append(el('p', 'lv-more', 'Stopped by you before it answered.'));
    else if (t.error) body.append(el('p', 'lrq-msg', t.error));
    else body.append(el('p', 'lv-more', 'It left nothing to show.'));
    if (t.n) body.append(looprail.op.howFold(t.n));
    d.append(sum, body);
    return d;
  }

  function title(t: LooprailTurn): string {
    const on = looprail.op.nameOf(t);
    switch (t.kind) {
      case 'note':
        return on ? 'note on ' + on : 'note on the run';
      case 'investigation':
        return 'investigation of ' + (on || 'a failure');
      case 'stuck_check':
        return 'stuck check on ' + (on || 'a step');
      case 'reflection':
        return 'reflection on the run';
      case 'status':
        return 'status update';
    }
    return t.kind;
  }

  function paintFolds(list: HTMLElement, turns: LooprailTurn[], keyOf: (t: LooprailTurn) => string, titleOf: (t: LooprailTurn) => string): void {
    const out = turns
      .slice()
      .reverse()
      .map((t) => fold(list, keyOf(t), t, titleOf(t)));
    if (out.length !== list.children.length || out.some((e, i) => list.children[i] !== e)) list.replaceChildren(...out);
  }

  function paintReflection(o: LooprailOperatorView, waiting: PageTurn[], done: LooprailTurn[]): void {
    keepStatus(reflectWait, waiting, o, () => '');
    const last = done.length ? done[done.length - 1] : null;
    const sig = last ? (last.n || last.id) + '|' + (last.result || '').length : '';
    if (sig !== reflectSig) {
      reflectSig = sig;
      if (last && last.result) {
        reflection.replaceChildren(looprail.op.mark(), markdown(last.result));
        if (last.n) reflection.append(looprail.op.howFold(last.n));
      }
      reflection.hidden = !(last && last.result);
    }
    const ended = live.over() && runEnded();
    const off = gone();
    reflectBtn.hidden = !(o.ask && ended);
    reflectBtn.disabled = off || reflecting || waiting.length > 0 || !!o.reflecting;
    reflectBtn.title = off ? goneTip('reflect') : REFLECT_TIP;
    reflectBox.hidden = reflectBtn.hidden && reflection.hidden && !waiting.length;
  }

  // paintGone greys out the ask box once looprail stopped serving the
  // page, and says what to run instead in a note above it.
  function paintGone(o: LooprailOperatorView): void {
    const off = gone() && !!o.ask;
    box.disabled = off;
    send.title = off ? goneTip('ask') : '';
    form.classList.toggle('is-gone', off);
    goneNote.hidden = !off;
    const sig = off ? folder() : '';
    if (sig === goneSig) return;
    goneSig = sig;
    goneNote.replaceChildren();
    if (off) goneNote.append('looprail stopped serving this page. Run ', el('code', '', 'looprail runs reflect ' + folder()), ' (or ', el('code', '', 'looprail runs ask'), ') instead.');
  }

  // runEnded says the run ended: its record holds an exit code, as the Go
  // fronts read it, so its estimate no longer says when the work ends.
  function runEnded(): boolean {
    const exit = live.run().exit;
    return exit !== undefined && exit !== null;
  }

  // etaLine is the estimate of the status update s, with its confidence,
  // who made it, what it rests on and, on the operator's own, looprail's
  // check of it. The latest says the time left as of now, which the ticker
  // below keeps, and an earlier one the times it gave. The latest's
  // estimate shows as none once its latest time passed, and as finished
  // once the run ended, as etaLive and etaWords say.
  function etaLine(s: LooprailOperatorStatus, latest: boolean): HTMLElement {
    const p = el('p', 'lop-eta');
    p.append(el('span', 'lop-etal', 'Estimate'), ' ');
    const words = el('span', 'lop-etaw');
    const ended = latest && runEnded();
    const eta = latest && !looprail.format.etaLive(s.eta, ended) ? null : s.eta;
    if (!eta) words.textContent = ended ? looprail.format.etaEnded : 'unknown';
    else if (latest) {
      words.dataset.from = eta.from;
      words.dataset.to = eta.to;
      words.textContent = looprail.format.etaWords(eta, false);
    } else words.textContent = 'ends ' + looprail.format.timeOfDay(eta.from, false) + ' to ' + looprail.format.timeOfDay(eta.to, false);
    p.append(words);
    if (s.confidence) p.append(' ', el('span', 'lop-conf is-' + s.confidence.replace(/[^a-z]/g, ''), s.confidence + ' confidence'));
    if (!eta) return p;
    // what the ticker hides once the latest's estimate ran out
    const more = el('span', 'lop-etamore');
    const by = looprail.format.etaSource(eta);
    if (by) more.append(' ', el('span', 'lop-by', by));
    if (eta.basis) more.append(' ', el('span', 'lop-basis', eta.basis));
    if (eta.check) more.append(' ', el('span', 'lop-basis lop-check', 'Check: ' + eta.check));
    p.append(more);
    return p;
  }

  // updateBody is the status update s: its headline, its detail as
  // Markdown, each worry and its estimate, all as text the operator wrote.
  function updateBody(s: LooprailOperatorStatus, latest: boolean): HTMLElement {
    const e = el('div', latest ? 'lop-upnow' : 'lop-upold');
    const h = el('p', 'lop-uphead');
    if (latest) h.append(looprail.op.mark(), ' ');
    h.append(el('strong', 'lop-headline', s.headline || 'Status update'));
    e.append(h);
    if (s.detail) e.append(looprail.markdown.container(s.detail, { cls: 'lop-detail' }));
    const worries = (s.worries || []).filter((w) => !!w);
    if (worries.length) {
      const box = el('div', 'lop-worries');
      const ul = el('ul');
      worries.forEach((w) => ul.append(el('li', '', w)));
      box.append(el('p', 'lop-upsub', 'What worries it'), ul);
      e.append(box);
    }
    e.append(etaLine(s, latest));
    return e;
  }

  // paintUpdate draws the operator's latest status update, and the earlier
  // ones folded under it, newest first; nothing before its first.
  function paintUpdate(o: LooprailOperatorView): void {
    const s = o.status;
    const earlier = o.statuses || [];
    const sig = s ? JSON.stringify([s, earlier, runEnded()]) : '';
    if (sig === updateSig) return;
    updateSig = sig;
    const had = update.querySelector<HTMLDetailsElement>('.lop-earlier');
    const open = !!(had && had.open);
    update.replaceChildren();
    update.hidden = !s;
    if (!s) return;
    update.append(updateBody(s, true));
    if (!earlier.length) return;
    const d = el('details', 'lop-earlier');
    d.open = open;
    const sum = el('summary', '', 'Earlier updates');
    sum.append(' ', el('span', 'lop-upn', String(earlier.length)));
    d.append(sum);
    const list = el('div', 'lop-uplist');
    earlier
      .slice()
      .reverse()
      .forEach((u) => list.append(updateBody(u, false)));
    d.append(list);
    update.append(d);
  }

  function paint(): void {
    if (!view) return;
    const run = live.run();
    const o = run.operator;
    const w: LooprailWork = live.work() || { current: null, running: [], queue: [] };
    const running = w.running || [];
    view.hidden = !o;
    paintControl();
    if (!o) return;
    let words = STATES[o.state || ''] || o.state || '';
    if (o.reflecting) words = 'reflects on the run';
    state.textContent = words + (o.state === 'failed' && o.error ? ': ' + o.error : '');
    view.classList.toggle('is-failed', o.state === 'failed');
    runNote.textContent = o.note || '';
    runNote.hidden = !o.note;
    paintUpdate(o);
    paintNow(o, running);
    let all: PageTurn[] = [...running, ...(w.queue || [])];
    // With the run's events ended, the page's own posts are all it knows
    // of what waits.
    if (live.over()) all = all.concat([posted.answer, posted.reflection].filter((t): t is PageTurn => !!t));
    paintQueue(
      o,
      (w.queue || []).filter((t) => !ASKED[t.kind]),
    );
    form.hidden = !o.ask;
    send.disabled = asking || gone();
    paintGone(o);
    keepStatus(
      pending,
      all.filter((t) => t.kind === 'answer'),
      o,
      (t) => t.ask || '',
    );
    const turns = live.turns();
    paintReflection(
      o,
      all.filter((t) => t.kind === 'reflection'),
      turns.filter((t) => t.kind === 'reflection'),
    );
    const asked = turns.filter((t) => t.kind === 'answer');
    const rest = turns.filter((t) => t.kind !== 'answer');
    pastBox.hidden = !asked.length;
    paintFolds(
      pastList,
      asked,
      (t) => 'a' + (t.n || t.id),
      (t) => t.ask || 'A question',
    );
    histBox.hidden = !rest.length;
    paintFolds(histList, rest, (t) => 'h' + (t.n || t.id), title);
  }

  // simple says the view is the Simple page's, which shows it at
  // #operator and keeps the header's control itself.
  function simple(): boolean {
    return document.body.dataset.page === 'simple';
  }

  // link is the address of the view, which page.js routes to it, or the
  // Simple page shows it at.
  export function link(): string {
    if (simple()) return '#operator';
    const modes = document.querySelector<HTMLElement>('.modes[data-view]');
    return '#' + (modes?.dataset.view || 'overview') + '~operator';
  }

  // showing says this page shows this view.
  function showing(): boolean {
    return document.body.dataset.mode === 'operator' && !!view && !view.hidden;
  }

  // paintControl readies the header's Ask Operator control, which the
  // server draws as it draws the Simple page's, and draws again as the run
  // goes, as looprail.opctl.paint says: while this view shows, it reads
  // Close Operator and is the page current, and the page switch's Expert
  // is not; what the view shows of the operator's updates is seen.
  function paintControl(): void {
    if (simple()) return;
    looprail.opctl.paint(showing(), 'expert');
  }

  // back is the address of the view this page showed last other than this
  // one, which Close Operator returns to; null while it showed none since
  // it loaded, as at an address that names this view.
  let back: string | null = null;

  // noted keeps the view this page shows, but for this one, as the one
  // Close Operator returns to, and Expert as the mode last used.
  function noted(): void {
    const mode = document.body.dataset.mode;
    if (simple() || !mode || mode === 'operator') return;
    back = location.hash;
    looprail.opctl.used('expert');
  }

  // line is the address of the Line of the view shown.
  function line(): string {
    const modes = document.querySelector<HTMLElement>('.modes[data-view]');
    return '#' + (modes?.dataset.view || 'overview') + '~line';
  }

  // close leaves this view for the mode it was opened from, as
  // looprail.opctl.closeTo says: the view this page showed before, or the
  // Simple page.
  function close(): void {
    const to = looprail.opctl.closeTo(back !== null ? 'expert' : null, looprail.opctl.lastUsed(), 'expert');
    const simplePage = looprail.opctl.switchLink('simple');
    if (to === 'simple' && simplePage) location.assign(simplePage.href);
    else location.hash = back || line();
  }

  function start(): void {
    if (!live) return;
    document.addEventListener('click', (e) => {
      if (simple() || !(e.target instanceof Element)) return;
      if (e.target.closest('[data-op-open]')) {
        e.preventDefault();
        if (showing()) {
          close();
          return;
        }
        noted();
        location.hash = link();
        return;
      }
      // The page switch's Expert is this page: from this view it shows
      // the view shown before, or the Line, and else it stays as it is.
      const me = e.target.closest('.pageswitch a[data-switch="expert"]');
      if (!me || !(e instanceof MouseEvent) || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      if (showing()) location.hash = back || line();
    });
    document.addEventListener('looprail-navigation', () => {
      noted();
      paintControl();
    });
    document.addEventListener('looprail-header', paintControl);
    looprail.kit.ready(() => {
      build();
      live.onOperator(paint);
      live.onPaint((_paths, all) => {
        if (all) paint();
      });
    });
    // The latest estimate says the time left as of now, once it ran out
    // shows as none, and once the run ended as finished.
    setInterval(() => {
      const ended = runEnded();
      document.querySelectorAll<HTMLElement>('.lop-etaw[data-to]').forEach((e) => {
        const eta = { from: e.dataset.from || '', to: e.dataset.to || '' };
        const words = looprail.format.etaWords(eta, ended);
        if (e.textContent !== words) e.textContent = words;
        const more = e.parentElement && e.parentElement.querySelector<HTMLElement>('.lop-etamore');
        if (more) more.hidden = !looprail.format.etaLive(eta, ended);
      });
    }, 15000);
  }

  start();
}
