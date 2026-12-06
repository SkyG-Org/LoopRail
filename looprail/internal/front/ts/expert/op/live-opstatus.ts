// live-opstatus.js says where the run's operator is with a failure on the
// live page, as looprail.opStatus, for the failure bar and the
// failure modal:
//
//   state(r)            Where the operator is with the failure r: working,
//                       starting (its turn left the queue and waits for the
//                       operator's slot), queued, answer, gaveup, stopped,
//                       or none when it has no investigation of r.
//   working(r)          The investigation of r among the turns the
//                       operator takes, starts or has queued, as
//                       { t, ahead }, ahead the running turn a queued one
//                       waits behind; null with none.
//   chip(r, label)      The bar's chip for r's state: a spinner, what it
//                       does now and its clock while it works, queued,
//                       starting, the choice it recommends, named by
//                       label(choice, r), that it found no answer or that
//                       it was stopped. Null for none.
//   column(into, r, how) Fills into, the modal's operator column, for r:
//                       while it works what it does now, its steps so far,
//                       its clock, Watch it work and Stop investigating;
//                       once it answered its diagnosis, likely cause,
//                       recommendation, fix in a field (how.fix is the
//                       person's edit, how.edit whether the field may be
//                       edited) and what it checked, folded; once it gave
//                       up what would help first, open; once stopped that
//                       a person stopped it. A column filled again for the
//                       same turn updates in place, and keeps its folds
//                       open. Returns false for none, drawing nothing,
//                       unless how.had says a column was drawn for r,
//                       when it says the operator's turn ended.
namespace looprail.opStatus {
  const live = looprail.live;

  // Working is the investigation of a failure the operator takes, starts or
  // has queued, with the running turn a queued one waits behind.
  export interface Working {
    t: LooprailOpTurn;
    ahead: LooprailOpTurn | null;
  }

  // Label names a choice of the failure r.
  export type Label = (choice: string, r: LooprailRequestView) => string;

  // ColumnHow is how column fills the modal's operator column: label names
  // a choice, fix is the person's edit of the fix, edit whether the field
  // may be edited, and had whether a column was drawn for the failure.
  export interface ColumnHow {
    label: Label;
    fix?: { orig: string; value: string } | null;
    edit?: boolean;
    had?: boolean;
  }

  // md is what the operator wrote, as Markdown in a box of the class cls.
  function md(text: string, cls: string): HTMLElement {
    return looprail.markdown.container(text, { cls: cls });
  }

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string | null): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function sameItem(a: number | null | undefined, b: number | null | undefined): boolean {
    return a === undefined || a === null ? b === undefined || b === null : a === b;
  }
  function about(t: LooprailTurn, r: LooprailRequestView): boolean {
    return t.kind === 'investigation' && t.step === r.step && sameItem(t.item, r.item);
  }
  function responseOf(r: LooprailRequestView): LooprailOperatorResponse | null {
    const o = r.failure && r.failure.operator;
    return o && typeof o === 'object' ? o : null;
  }
  function cap(text: string): string {
    const s = String(text || '');
    return s.charAt(0).toUpperCase() + s.slice(1);
  }

  export function working(r: LooprailRequestView): Working | null {
    const w = live.work();
    if (!w) return null;
    const running = w.running || [];
    const t = running.filter((x) => about(x, r))[0];
    if (t) return { t: t, ahead: null };
    const q = (w.queue || []).filter((x) => about(x, r))[0];
    return q ? { t: q, ahead: aheadOf(running, q) } : null;
  }

  // aheadOf is the running turn the queued turn q waits behind: the newest
  // running turn of its kind, as the operator takes each kind in a lane of
  // its own, else the oldest running turn, null with none.
  function aheadOf(running: LooprailOpTurn[], q: LooprailTurn): LooprailOpTurn | null {
    for (let i = running.length - 1; i >= 0; i--) if (running[i].kind === q.kind) return running[i];
    return running[0] || null;
  }

  // investigated is the newest investigation of r's step that ended with a
  // transcript, null when there is none.
  function investigated(r: LooprailRequestView): LooprailTurn | null {
    const ts = live.turns();
    for (let i = ts.length - 1; i >= 0; i--) if (ts[i].n && about(ts[i], r)) return ts[i];
    return null;
  }

  export function state(r: LooprailRequestView): string {
    const o = responseOf(r);
    if (o) return o.verdict === 'stopped' ? 'stopped' : o.verdict === 'give_up' ? 'gaveup' : 'answer';
    const w = working(r);
    if (!w) return 'none';
    if (w.ahead) return 'queued';
    return w.t.started ? 'working' : 'starting';
  }

  // clockOf is a clock that counts from since, which the interval below
  // ticks.
  function clockOf(since: string | undefined): HTMLElement {
    const k = el('span', 'lrq-clock', looprail.format.elapsed(since));
    k.dataset.since = since;
    return k;
  }
  function spin(): HTMLElement {
    const s = el('span', 'lrq-spin');
    s.setAttribute('aria-hidden', 'true');
    return s;
  }
  function ring(): HTMLElement {
    const s = el('span', 'lrq-ring');
    s.setAttribute('aria-hidden', 'true');
    return s;
  }

  export function chip(r: LooprailRequestView, label: Label): HTMLElement | null {
    const s = state(r);
    const c = el('span', 'lrq-chip is-' + s);
    const w = working(r);
    const o = responseOf(r);
    switch (s) {
      case 'working':
        if (!w) return null;
        c.append(spin(), el('span', 'lrq-chipt', 'operator · ' + looprail.op.doing(w.t)), clockOf(w.t.started));
        break;
      case 'starting':
        c.append(ring(), el('span', 'lrq-chipt', 'operator · starting'));
        break;
      case 'queued':
        c.append(ring(), el('span', 'lrq-chipt', 'operator · queued'));
        break;
      case 'answer': {
        const rec = o && o.recommended && o.recommended.choice;
        c.append(el('span', 'lrq-star', '★'), el('span', 'lrq-chipt', rec ? 'operator recommends ' + label(rec, r) : 'operator answered'));
        break;
      }
      case 'gaveup':
        c.append(el('span', 'lrq-chipt', 'operator found no answer'));
        break;
      case 'stopped':
        c.append(el('span', 'lrq-chipt', 'operator stopped'));
        break;
      default:
        return null;
    }
    return c;
  }

  // took is how long the investigation t took, as " in 14s", or nothing.
  function took(t: LooprailTurn | null): string {
    return t && t.started && t.ended ? ' in ' + looprail.format.elapsed(t.started, t.ended) : '';
  }

  function list(items: unknown[]): HTMLElement {
    const ul = el('ul', 'lrq-ul');
    items.forEach((t) => {
      ul.append(el('li', '', String(t)));
    });
    return ul;
  }
  function nonEmpty<T>(a: T[] | undefined): T[] {
    return Array.isArray(a) ? a.filter((x) => x !== null && x !== undefined && String(x) !== '') : [];
  }
  function access(o: LooprailOperatorResponse): string[] {
    return nonEmpty(o.access_missing).map((a) => a.what + (a.why ? ': ' + a.why : ''));
  }

  // A line of the operator's turn, in plain words: a tool call as what it
  // does, else the line's text.
  function stepWords(l: LooprailOpLine, r: LooprailRequestView): string {
    if (l.kind === 'tool') return cap(looprail.op.doing({ lines: [l], step: r.step, item: r.item }));
    return String(l.text || '').trim();
  }
  function stepMark(l: LooprailOpLine, last: boolean): string {
    if (l.kind !== 'tool') return '“';
    if (/^failed: /.test(String(l.text))) return '✕';
    return /^done: /.test(String(l.text)) || !last ? '✓' : '…';
  }

  // nowText is what the operator does now, as a sentence: its latest
  // thought's first sentence, or its latest tool call in plain words.
  function nowText(t: LooprailOpTurn, r: LooprailRequestView): string {
    const ls = t.lines || [];
    const l = ls[ls.length - 1];
    if (!l) return 'Starting the investigation';
    if (l.kind === 'tool') return stepWords(l, r);
    const first = String(l.text || '')
      .replace(/[*_`#>]/g, '')
      .trim()
      .split(/(?<=[.!?])\s|\n/)[0];
    return cap(first.length > 160 ? first.slice(0, 159).replace(/\s+\S*$/, '') + '…' : first) || cap(looprail.op.doing(t));
  }

  // viewLink is where the switch's Ask Operator link goes.
  function viewLink(): string {
    const a = document.querySelector('.modes .opmode');
    return a ? String(a.getAttribute('href')) : '#';
  }

  function top(into: HTMLElement, words: string, mark?: Node): HTMLElement {
    const h = el('div', 'lrq-optop');
    const s = el('p', 'lrq-opstate');
    if (mark) s.append(mark);
    s.append(words);
    h.append(looprail.op.mark(), s);
    into.append(h);
    return s;
  }

  // paintSteps fills the list with the turn's lines, reusing each line's
  // item by its number, so a tool call that ends changes in place.
  function paintSteps(ol: HTMLElement, t: LooprailOpTurn, r: LooprailRequestView): void {
    const lines = t.lines || [];
    const had = new Map<string | undefined, HTMLElement>();
    const stuck = ol.scrollTop + ol.clientHeight >= ol.scrollHeight - 4;
    Array.from(ol.children as HTMLCollectionOf<HTMLElement>).forEach((li) => {
      had.set(li.dataset.n, li);
    });
    const out = lines.map((l, i) => {
      const last = i === lines.length - 1;
      const cls = 'lrq-st is-' + l.kind + (last ? ' is-now' : '');
      const words = stepWords(l, r);
      const mark = stepMark(l, last);
      let li = had.get(String(l.n));
      if (li && li.dataset.sig === cls + '|' + mark + '|' + words) return li;
      li = li || el('li');
      li.className = cls;
      li.dataset.n = String(l.n);
      li.dataset.sig = cls + '|' + mark + '|' + words;
      const m = el('span', 'lrq-stm', mark);
      m.setAttribute('aria-hidden', 'true');
      li.replaceChildren(m, el('span', 'lrq-stt', words));
      return li;
    });
    if (out.length !== ol.children.length || out.some((e, i) => ol.children[i] !== e)) ol.replaceChildren(...out);
    if (stuck) ol.scrollTop = ol.scrollHeight;
  }

  function drawWorking(into: HTMLElement, r: LooprailRequestView, s: string, w: Working, how: { stop: boolean }): void {
    const line =
      s === 'working'
        ? top(into, 'Investigating', spin())
        : top(into, s === 'queued' ? 'Queued behind ' + (w.ahead ? looprail.op.purpose(w.ahead) : 'another turn') : 'Starting to investigate', ring());
    if (s === 'working') line.append(clockOf(w.t.started));
    if (s === 'working') {
      const now = el('p', 'lrq-now', nowText(w.t, r));
      const ol = el('ol', 'lrq-steps');
      ol.setAttribute('aria-label', 'What the operator did so far');
      into.append(now, ol);
      paintSteps(ol, w.t, r);
    }
    into.append(el('p', 'lrq-hint', 'You do not have to wait: answer below whenever you are ready. Its findings land here when it is done.'));
    const acts = el('div', 'lrq-opacts');
    const a = el('a', 'lrq-mini', 'Watch it work');
    a.href = viewLink();
    a.dataset.lrqWatch = '1';
    acts.append(a);
    if (how.stop) {
      const b = el('button', 'lrq-mini', 'Stop investigating');
      b.type = 'button';
      b.dataset.opStop = w.t.id;
      b.title = "Stop the operator's investigation: it stops without an answer, and the failure stays as it is";
      acts.append(b);
    }
    into.append(acts);
  }

  function drawFix(into: HTMLElement, fix: NonNullable<LooprailOperatorResponse['fix']>, how: ColumnHow): void {
    const orig = Array.isArray(fix.commands) && fix.commands.length ? fix.commands.join('\n') : String(fix.brief || '');
    const box = el('div', 'lrq-fixbox');
    const head = el('div', 'lrq-fixh');
    head.append(el('code', 'lrq-fixn', 'fix-' + fix.number), el('span', 'lrq-kind', (fix.kind || 'shell') + ' step'));
    if (fix.description) head.append(el('span', 'lrq-fixd', fix.description));
    box.append(head);
    const what = fix.kind === 'agent' ? 'brief' : fix.script ? 'script, run as one command' : 'commands';
    if (!how.edit) {
      if (fix.script) box.append(el('p', 'lrq-fixl', 'One script, run as one command.'));
      box.append(el('pre', 'lrq-pre', orig));
      fixMore(box, fix);
      into.append(box);
      return;
    }
    const mine = how.fix;
    const edited = !!mine && mine.orig === orig && mine.value !== orig;
    const undo = el('button', 'lrq-mini lrq-undo', 'Undo my edit');
    undo.type = 'button';
    undo.dataset.lrqUndo = '1';
    undo.hidden = !edited;
    head.append(undo);
    const lab = el('label', 'lrq-fixl', 'Its ' + what + '. Edit them before you run it, if they need to.');
    const ta = el('textarea', 'lrq-fix');
    ta.id = lab.htmlFor = 'lrq-fix';
    ta.spellcheck = false;
    ta.dataset.orig = orig;
    ta.value = mine && edited ? mine.value : orig;
    ta.rows = Math.min(9, ta.value.split('\n').reduce((n, l) => n + Math.max(1, Math.ceil(l.length / 60)), 0) + 1);
    box.append(lab, ta);
    fixMore(box, fix);
    box.append(el('p', 'lrq-hint', 'Run fix runs this as one step of this run, in the same folder. The looprail file does not change, and nothing retries on its own.'));
    into.append(box);
  }

  // fixMore draws what a fix step shows beside its commands or brief: the
  // verify commands it runs after them in the same step, how to revert it,
  // and what the operator checked before it proposed it.
  function fixMore(box: HTMLElement, fix: NonNullable<LooprailOperatorResponse['fix']>): void {
    const verify = nonEmpty(fix.verify);
    if (verify.length) box.append(el('p', 'lrq-fixl', 'Then it verifies, in the same step:'), el('pre', 'lrq-pre', verify.join('\n')));
    if (fix.reverts) box.append(el('p', 'lrq-fixl', 'To revert it:'), md(fix.reverts, 'lrq-optext'));
    const checked = nonEmpty(fix.checked);
    if (checked.length) {
      const ul = el('ul', 'lrq-ul');
      checked.forEach((c) => ul.append(el('li', '', c)));
      box.append(el('p', 'lrq-fixl', 'What it checked before proposing it:'), ul);
    }
  }

  function drawAnswer(into: HTMLElement, r: LooprailRequestView, o: LooprailOperatorResponse, t: LooprailTurn | null, how: ColumnHow): void {
    top(into, 'Looked into it' + took(t));
    if (o.what_happened) into.append(md(o.what_happened, 'lrq-diag'));
    if (o.likely_cause) {
      const h = el('h4', 'lrq-h4', 'Likely cause');
      if (o.confidence) h.append(el('span', 'lrq-conf is-' + o.confidence, o.confidence + ' confidence'));
      into.append(h, md(o.likely_cause, 'lrq-optext'));
    }
    if (o.recommended && o.recommended.choice) {
      const rec = el('div', 'lrq-recbox');
      const rh = el('p', 'lrq-rech');
      rh.append(el('span', 'lrq-star', '★'), ' Recommends ', el('strong', '', how.label(o.recommended.choice, r)));
      rec.append(rh);
      if (o.recommended.text) rec.append(md(o.recommended.text, 'lrq-optext'));
      if (o.recommended.evidence) rec.append(md('Evidence: ' + o.recommended.evidence, 'lrq-evid'));
      into.append(rec);
    }
    if (o.fix) drawFix(into, o.fix, how);
    const more = [
      { t: 'Looked at', items: nonEmpty(o.looked_at) },
      { t: 'Ruled out', items: nonEmpty(o.ruled_out) },
      { t: 'Access it did not have', items: access(o) },
      { t: 'What else would help', items: nonEmpty(o.would_help) },
    ].filter((m) => m.items.length);
    if (more.length) {
      const d = el('details', 'lrq-more');
      const sum = el('summary', '', 'What it checked');
      sum.append(el('span', 'lrq-moren', more.map((m) => m.items.length + ' ' + m.t.toLowerCase()).join(' · ')));
      d.append(sum);
      more.forEach((m) => {
        d.append(el('h4', 'lrq-h4', m.t), list(m.items));
      });
      into.append(d);
    }
  }

  function drawGaveUp(into: HTMLElement, o: LooprailOperatorResponse, t: LooprailTurn | null): void {
    top(into, 'Found no answer' + took(t));
    if (o.what_happened) into.append(md(o.what_happened, 'lrq-diag'));
    const help = nonEmpty(o.would_help);
    if (help.length) {
      const box = el('div', 'lrq-help');
      box.append(el('h4', 'lrq-h4', 'What would help'), list(help));
      into.append(box);
    }
    [
      { t: 'Access it did not have', items: access(o) },
      { t: 'Ruled out', items: nonEmpty(o.ruled_out) },
      { t: 'Looked at', items: nonEmpty(o.looked_at) },
    ].forEach((m) => {
      if (m.items.length) into.append(el('h4', 'lrq-h4', m.t), list(m.items));
    });
  }

  export function column(into: HTMLElement, r: LooprailRequestView, how: ColumnHow): boolean {
    const s = state(r);
    const w = working(r);
    const o = responseOf(r);
    const t = o ? investigated(r) : null;
    if (s === 'none' && !how.had) {
      into.replaceChildren();
      into.dataset.sig = '';
      return false;
    }
    const operator = live.run().operator;
    const stops = !!(operator && operator.stop);
    if (s === 'working' && w && into.dataset.req === r.id && into.dataset.state === 'working' && into.dataset.turn === w.t.id) {
      const now = into.querySelector('.lrq-now');
      const words = nowText(w.t, r);
      if (now && now.textContent !== words) now.textContent = words;
      const ol = into.querySelector<HTMLElement>('.lrq-steps');
      if (ol) paintSteps(ol, w.t, r);
      return true;
    }
    const sig = [r.id, s, w ? w.t.id + (w.ahead ? '~' + w.ahead.id : '') : '', JSON.stringify(o), t ? t.n : '', how.edit, stops].join('|');
    if (into.dataset.sig === sig) return true;
    const same = into.dataset.req === r.id;
    const moreOpen = same && !!into.querySelector('.lrq-more[open]');
    const howOpen = same && !!into.querySelector('.lop-how[open]');
    const wasWaiting = same && /^(working|starting|queued|ended)$/.test(into.dataset.state || '');
    into.replaceChildren();
    into.dataset.sig = sig;
    into.dataset.req = r.id;
    into.dataset.state = s;
    into.dataset.turn = w ? w.t.id : '';
    switch (s) {
      case 'working':
      case 'starting':
      case 'queued':
        if (w) drawWorking(into, r, s, w, { stop: stops });
        break;
      case 'answer':
        if (o) drawAnswer(into, r, o, t, how);
        break;
      case 'gaveup':
        if (o) drawGaveUp(into, o, t);
        break;
      case 'stopped':
        top(into, 'You stopped it');
        into.append(el('p', 'lrq-hint', 'The failure stands as it would with no operator: answer it below. You can still ask the operator about it from the Ask Operator view.'));
        break;
      default:
        top(into, 'Its turn ended');
        into.append(el('p', 'lrq-hint', "The operator's findings have not reached this failure. Answer it below as you would with no operator."));
    }
    if ((s === 'answer' || s === 'gaveup') && t && t.n) {
      const f = looprail.op.howFold(t.n);
      into.append(f);
      if (howOpen) f.open = true;
    }
    const more = into.querySelector<HTMLDetailsElement>('.lrq-more');
    if (more && moreOpen) more.open = true;
    into.classList.toggle('is-new', wasWaiting && (s === 'answer' || s === 'gaveup'));
    return true;
  }

  function start(): void {
    if (!live) return;

    setInterval(() => {
      document.querySelectorAll<HTMLElement>('.lrq-clock[data-since]').forEach((k) => {
        k.textContent = looprail.format.elapsed(k.dataset.since);
      });
    }, 1000);
  }

  start();
}
