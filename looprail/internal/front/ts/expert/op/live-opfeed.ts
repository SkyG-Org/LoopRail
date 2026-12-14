// live-opfeed.js lends the scripts that show the run's operator at work on
// the live page what they share, as looprail.op, from the turns
// looprail.live.work() and turns() hold:
//
//   purpose(t)        What the turn t is for, in a few words.
//   doing(t)          What it does now: its latest tool call as plain
//                     words, else the first clause of its latest thought or
//                     message, else what it is for.
//   outcome(t)        How a turn that ended ended, in a word or two.
//   trail(lines, key, done)
//                     Its lines drawn as an agent step's feed is, done
//                     when the turn ended.
//   status(t, how)    A one-line status of the turn t: a spinner, operator,
//                     what it does, how long it has gone, and stop when
//                     how.stop is set, with a popover of its last 5 lines.
//                     paint(e, t) updates one.
//   stopping(b, id)   Posts the stop of turn id from the button b, or,
//                     for a turn the page asked for itself, calls what
//                     onStop gave for it.
//   onStop(id, fn)    Makes stopping turn id call fn instead of posting,
//                     for a turn whose id the server never gave the page;
//                     fn null forgets it.
//   how(n, into)      Reads the transcript of turn n into into, once.
//   howFold(n)        A closed fold, How the operator got there, that
//                     reads the transcript of turn n when it opens.
//   mark()            The mark on what the operator wrote.
//   nameOf(t)         The step a turn is about, with its item, or the
//                     steps of a note turn that writes a note on several.
//
// A stop button carries data-op-stop with the turn's id, and binds by
// delegation on document.
namespace looprail.op {
  const live = looprail.live;
  const LAST = 5;

  // A turn as these read it: live-opstatus.js asks what a line of a turn
  // does with no more of the turn than its step and its item.
  type TurnLike = Partial<LooprailOpTurn>;

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string | null): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  export function mark(): HTMLElement {
    return el('span', 'op-mark', 'operator');
  }

  export function nameOf(t: TurnLike): string {
    if (t.steps && t.steps.length > 1) return t.steps.join(', ');
    return (t.step || '') + (t.item !== undefined && t.item !== null ? '[' + t.item + ']' : '');
  }

  export function purpose(t: TurnLike): string {
    const on = nameOf(t);
    switch (t.kind) {
      case 'investigation':
        return 'investigating ' + (on || 'a failure');
      case 'note':
        return on ? 'writing a note on ' + on : 'writing a note on the run';
      case 'stuck_check':
        return 'checking on ' + (on || 'a step');
      case 'answer':
        return 'answering a question';
      case 'reflection':
        return 'reflecting on the run';
      case 'status':
        return 'writing a status update';
      case 'report':
        return 'writing a progress report';
    }
    return 'taking a turn';
  }

  // The operator's tools, as its tool server names them, in plain words.
  const TOOLS: Record<string, string> = {
    run_status: "reading the run's state",
    run_events: "reading the run's events",
    run_question: 'reading the question',
    run_capacity: "checking the run's capacity",
    run_inputs: 'reading the inputs',
    run_outputs: 'reading the outputs',
    run_file: 'reading the looprail',
    run_brief: 'reading a brief',
    log_read: 'reading the log',
    log_search: 'searching the logs',
    log_summary: 'summing up the log',
    log_fix: "reading a fix step's log",
    fs_glob: 'finding files',
    fs_grep: 'searching files',
    fs_tree: 'listing files',
    fs_stat: 'looking at a file',
    fs_read: 'reading a file',
    os_processes: 'listing processes',
    os_resources: "checking the machine's resources",
    os_which: 'finding a program',
    os_env_names: 'listing environment variables',
    git_status: 'looking at git status',
    git_log: 'reading the git log',
    git_diff: 'reading the git diff',
    git_show: 'reading a commit',
    git_blame: 'reading git blame',
    git_grep: 'searching with git grep',
    git_ls_files: 'listing tracked files',
    git_branches: 'listing branches',
    git_worktrees: 'listing worktrees',
    git_state: "checking the repository's state",
    session_transcript: "reading an agent's transcript",
    notes_read: 'reading its notes',
    notes_write: 'writing a note',
    script_write: 'writing a script',
    script_run: 'running a script',
    script_list: 'listing its scripts',
    propose_answer: 'proposing an answer',
    propose_fix_step: 'proposing a fix step',
    propose_loop_change: 'proposing a loop change',
    request_access: 'asking for access',
    give_up: 'giving up',
    respond: 'writing its answer',
  };
  const TOOL = new RegExp(
    '(?:^|__|[^a-z_])(' +
      Object.keys(TOOLS)
        .sort((a, b) => b.length - a.length)
        .join('|') +
      ')(?![a-z_])',
  );

  function toolWords(title: string, t: TurnLike): string {
    const m = TOOL.exec(title);
    if (!m) return 'calling ' + title;
    let words = TOOLS[m[1]];
    const on = nameOf(t);
    if (on && /^log_/.test(m[1])) words += ' of ' + on;
    return words;
  }

  // clause is the start of a thought or message, up to its first stop.
  function clause(text: string): string {
    let s = String(text || '')
      .replace(/[*_`#>]/g, '')
      .trim()
      .split(/[.;:!?\n]/)[0]
      .trim();
    if (s.length > 60) s = s.slice(0, 59).replace(/\s+\S*$/, '') + '…';
    return s.charAt(0).toLowerCase() + s.slice(1);
  }

  export function doing(t: TurnLike | null | undefined): string {
    const lines = (t && t.lines) || [];
    for (let i = lines.length - 1; i >= 0; i--) {
      const l = lines[i];
      const text = String(l.text || '');
      const m = l.kind === 'tool' ? /^(call|done|failed): ([\s\S]*)$/.exec(text) : null;
      if (m) return toolWords(m[2], t as TurnLike);
      if ((l.kind === 'thought' || l.kind === 'message') && clause(text)) return clause(text);
    }
    return t && t.started ? purpose(t) : 'queued';
  }

  // The words of an investigation's verdict.
  const VERDICTS: Record<string, string> = { answer: 'answered', give_up: 'no answer', stopped: 'stopped' };

  export function outcome(t: LooprailTurn): string {
    if (t.kind === 'investigation' && t.verdict) return VERDICTS[t.verdict] || t.verdict;
    switch (t.outcome) {
      case 'done':
        return t.kind === 'answer' ? 'answered' : 'done';
      case 'stopped':
        return 'stopped';
      case 'cancelled':
        return 'cancelled';
      case 'ran_out':
        return 'ran out';
      case 'failed':
        return 'error';
    }
    return t.ended ? 'ended' : 'interrupted';
  }

  export function trail(lines: LooprailOpLine[] | null | undefined, key: string, done: boolean): HTMLElement {
    const feed = (lines || []).map((l) => ({ kind: l.kind === 'looprail' ? 'log' : l.kind, text: l.text }));
    return looprail.detail.feed(feed, key, done);
  }

  function since(t: LooprailTurn): string {
    return t.started || t.queued || '';
  }

  export function status(t: LooprailOpTurn, how?: { stop?: boolean }): HTMLElement {
    const e = el('div', 'lop-status');
    e.tabIndex = 0;
    e.setAttribute('role', 'status');
    const spin = el('span', 'lop-spin');
    spin.setAttribute('aria-hidden', 'true');
    const words = el('span', 'lop-doing');
    words.append(el('span', 'lop-now'));
    const clock = el('span', 'lop-clock');
    e.append(spin, mark(), el('span', 'lop-dot', '·'), words, clock);
    if (how && how.stop) {
      const b = el('button', 'btn lop-stop', '✕ stop');
      b.type = 'button';
      b.title = "Stop the operator's turn: it stops without an answer";
      e.append(b);
    }
    e.append(el('div', 'lop-pop'));
    paint(e, t);
    return e;
  }

  // paint updates the status e, which status made, to the turn t.
  export function paint(e: HTMLElement, t: LooprailOpTurn): void {
    e.dataset.turn = t.id;
    e.classList.toggle('is-queued', !t.started);
    const now = e.querySelector<HTMLElement>('.lop-now');
    const words = t.started ? doing(t) : 'queued';
    if (now && now.textContent !== words) {
      const next = el('span', 'lop-now', words);
      now.replaceWith(next);
    }
    const clock = e.querySelector<HTMLElement>('.lop-clock');
    if (clock) {
      clock.dataset.since = since(t);
      clock.textContent = looprail.format.elapsed(since(t));
    }
    const b = e.querySelector<HTMLElement>('.lop-stop');
    if (b) b.dataset.opStop = t.id;
    const pop = e.querySelector<HTMLElement>('.lop-pop');
    if (!pop) return;
    const last = (t.lines || []).slice(-LAST);
    const sig = t.id + '|' + (t.ended ? 'ended|' : '') + last.map((l) => l.n + ':' + String(l.text).slice(0, 6) + String(l.text).length).join(',');
    if (pop.dataset.sig === sig) return;
    pop.dataset.sig = sig;
    pop.replaceChildren(last.length ? trail(last, 'pop|' + t.id, !!t.ended) : el('p', 'lv-more', t.started ? 'Nothing yet.' : 'It waits for the turn before it.'));
  }

  const local = new Map<string, () => void>();
  export function onStop(id: string, fn: (() => void) | null): void {
    if (fn) local.set(id, fn);
    else local.delete(id);
  }

  export function stopping(b: HTMLButtonElement, id: string): void {
    if (b.disabled) return;
    b.disabled = true;
    const fn = local.get(id);
    if (fn) {
      local.delete(id);
      fn();
      return;
    }
    void live.stop(id).then((res) => {
      if (res.status === 200) return;
      b.disabled = false;
      b.title = (res.body && res.body.error) || 'The operator did not stop (' + res.status + ').';
    });
  }

  // A transcript read, or why it could not be.
  interface Read {
    text?: string;
    error?: string;
  }

  const read = new Map<number, Read>();
  export function how(n: number, into: HTMLElement): void {
    const had = read.get(n);
    if (had) {
      fillHow(into, had);
      return;
    }
    into.replaceChildren(el('p', 'lv-more', 'Reading the transcript.'));
    void live.transcript(n).then((res) => {
      const b = res.body || {};
      const got: Read = res.status === 200 ? { text: b.transcript || '' } : { error: b.error || 'The transcript could not be read (' + res.status + ').' };
      if (res.status === 200) read.set(n, got);
      if (into.isConnected) fillHow(into, got);
    });
  }

  function fillHow(into: HTMLElement, got: Read): void {
    if (got.error) {
      into.replaceChildren(el('p', 'lv-more', got.error));
      return;
    }
    into.replaceChildren(looprail.markdown.container(got.text || 'The transcript is empty.'));
  }

  export function howFold(n: number): HTMLDetailsElement {
    const d = el('details', 'lop-how');
    const body = el('div', 'lop-howbody');
    d.append(el('summary', '', 'How the operator got there'), body);
    d.addEventListener('toggle', () => {
      if (d.open) how(n, body);
    });
    return d;
  }

  function start(): void {
    if (!live) return;

    document.addEventListener('click', (e) => {
      const t = e.target instanceof Element ? e.target : null;
      const b = t && t.closest<HTMLButtonElement>('[data-op-stop]');
      if (b) {
        e.preventDefault();
        stopping(b, b.dataset.opStop ?? '');
        return;
      }
      const s = t && t.closest<HTMLElement>('.lop-status');
      if (s && t && !t.closest('a, button')) s.classList.toggle('is-open');
    });

    setInterval(() => {
      document.querySelectorAll<HTMLElement>('.lop-clock[data-since]').forEach((c) => {
        c.textContent = looprail.format.elapsed(c.dataset.since);
      });
    }, 1000);
  }

  start();
}
