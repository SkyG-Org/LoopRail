// live-detail.js shows what each step of the run does on the live page:
// its state and time, its live output, what it wrote, its tokens, the files
// it touched, its attempts and its items; for a wait step, what it waits
// on, Release… and Fail… while it takes a signal, its settings and how it
// ended. A section of class lv goes under
// the head of every card with a data-path and the copies page.js puts in a
// panel among them; the modal of the Line view (live-io.js) borrows the
// section and its parts through looprail.detail.
// A repaint keeps the details a reader opened, the scroll of the
// panel and of each output box, and the focus; a running step's time ticks
// once a second without one.
namespace looprail.detail {
  const live = looprail.live;

  // CAP is how many entries a list of files shows, as the server keeps.
  const CAP = 200;
  // opened holds the details a reader opened or closed, by data-k; feeds
  // holds where each output box was scrolled, -1 at its newest line.
  const opened = new Map<string, boolean>();
  const feeds = new Map<string | undefined, number>();
  // wholes holds the whole output.log a reader read, by step and file, as
  // { text } or { error }, and pending while it is read.
  type Whole = 'pending' | { text: string } | { error: string };
  const wholes = new Map<string, Whole>();

  // A line of a feed: a step's output line, or one the operator's trail
  // hands on, which names no item.
  type FeedLine = Pick<LooprailLiveLine, 'kind' | 'text'> & { item?: number | null };

  function $$(sel: string, root?: ParentNode): HTMLElement[] {
    return Array.from((root || document).querySelectorAll<HTMLElement>(sel));
  }

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string | null): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function count(n: number): string {
    return looprail.kit.count(n);
  }

  function tokens(t: LooprailTokens | undefined): string {
    if (!t) return '';
    const parts: string[] = [];
    if (t.in || t.out) parts.push(count(t.in || 0) + ' in / ' + count(t.out || 0) + ' out' + (t.unknown ? ' + unknown' : ''));
    else if (t.unknown) parts.push('unknown (cut off)');
    if (t.context) parts.push(count(t.context) + ' context');
    return parts.join(', ');
  }

  function changes(c: LooprailChanges | undefined): string {
    if (!c) return '';
    const edited = c.files_edited ? c.files_edited + (c.files_edited === 1 ? ' file edited, ' : ' files edited, ') : '';
    return '+' + (c.added || 0) + ' -' + (c.removed || 0) + ', ' + edited + (c.files_read || 0) + (c.files_read === 1 ? ' file read' : ' files read');
  }

  // attemptNumber counts the attempts the server no longer keeps, which
  // come after the first.
  function attemptNumber(i: number, dropped: number | undefined): number {
    return i === 0 ? 1 : i + 1 + (dropped || 0);
  }

  // itemName names an item as the other rows do: by the step's label of
  // it, else its own, never by JSON the run cut short.
  function itemName(v: LooprailStepView, it: LooprailItemView): string {
    const l = v.labels ? v.labels[it.index] : undefined;
    return looprail.items.label(l || it.label || null, it.index);
  }

  function requestFor(v: LooprailStepView): LooprailRequestView | null {
    return live.requests().filter((r) => r.step === v.name)[0] || null;
  }

  function state(v: LooprailStepView): string {
    return requestFor(v) ? 'asking' : live.waiting(v) ? 'waiting' : (v.status ?? '');
  }

  // details is closed until a reader opens it, unless open says otherwise,
  // and stays as the reader left it across repaints.
  function details(cls: string, key: string, summary: string | (Node | string)[], open?: boolean): HTMLDetailsElement {
    const d = el('details', cls);
    d.dataset.k = key;
    d.open = opened.get(key) ?? !!open;
    const s = el('summary');
    if (typeof summary === 'string') s.textContent = summary;
    else s.append(...summary);
    d.append(s);
    return d;
  }

  function stateWords(st: string | undefined, on?: string): HTMLElement {
    return el('span', 'lv-st st-' + st, st === undefined ? '' : live.says(st, on));
  }

  function time(from: string | undefined, to: string | null | undefined): HTMLElement {
    const t = el('span', 'lv-time', looprail.format.elapsed(from, to));
    if (from && !to) t.dataset.started = from;
    return t;
  }

  // values lists name and value pairs, by name, each value as
  // looprail.json.value draws it: its line, or a chip that opens it whole
  // in the viewer, a secret's masked. live-io.js lists a node's values with
  // it too.
  export function values(obj: Record<string, unknown>): HTMLElement {
    const dl = el('dl', 'lv-vals');
    Object.keys(obj)
      .sort()
      .forEach((k) => {
        const dd = el('dd');
        dd.append(looprail.json.valueEl(obj[k], { name: k }));
        dl.append(el('dt', '', k), dd);
      });
    return dl;
  }

  // ended says a step or an item with status st streams no more, as does
  // every step of a run that is over.
  function ended(st: string | undefined): boolean {
    return live.over() || st === 'passed' || st === 'failed' || st === 'skipped' || st === 'stopped';
  }

  // output is what a step gave back: an agent's text as Markdown, and
  // data, a log or a shell step's output as it is.
  function output(v: LooprailStepView, text: string): HTMLElement {
    const md = looprail.markdown;
    if (/^agent/.test(v.kind || '') && md.prose(text)) return md.container(text, { cls: 'lv-prose' });
    return el('pre', 'lv-block', text);
  }

  function row(dl: HTMLElement, name: string, value: string): void {
    if (!value) return;
    dl.append(el('dt', '', name), el('dd', '', value));
  }

  // The tag a line of each kind shows before its text.
  const TAGS: Record<string, string> = { thought: 'thinking', tool: 'tool', decision: 'decision', command: '$' };

  // feed lays out what a step streamed, oldest first: talk and thinking as
  // Markdown once a line after it, or done, says it is whole, and as text
  // while it streams, so a fence still open does not reflow the box; a
  // tool call as one line that says when it ends, a command, a decision
  // told apart from output, and each file as a fold with its text.
  export function feed(lines: FeedLine[], key: string, done: boolean): HTMLElement {
    const box = el('div', 'lv-feed');
    const calls = new Map<string, HTMLElement>();
    const files: Record<string, number> = {};
    box.dataset.k = key;
    box.tabIndex = 0;
    box.setAttribute('role', 'log');
    box.setAttribute('aria-label', 'Output');
    lines.forEach((l, i) => {
      const who = l.item !== undefined && l.item !== null ? '[' + l.item + '] ' : '';
      let text = String(l.text || '');
      if (l.kind === 'file') {
        const nl = text.indexOf('\n');
        const first = nl < 0 ? text : text.slice(0, nl);
        files[first] = (files[first] || 0) + 1;
        const d = details('lv-file', key + '|file|' + first + '|' + files[first], [el('span', 'lv-tag', 'file'), who + first]);
        d.append(el('pre', '', nl < 0 ? '' : text.slice(nl + 1)));
        box.append(d);
        return;
      }
      const m = l.kind === 'tool' ? /^(call|done|failed): /.exec(text) : null;
      if (m) {
        text = text.slice(m[0].length);
        const title = m[1] === 'done' ? text.replace(/ \(\+\d+ -\d+\)$/, '') : text;
        const call = calls.get(who + title);
        if (m[1] !== 'call' && call) {
          call.className = 'lv-l lv-tool lv-' + m[1];
          if (call.lastChild) call.lastChild.textContent = who + text;
          calls.delete(who + title);
          return;
        }
      }
      const asks = l.kind === 'log' && text.indexOf('asks: ') === 0;
      const p = el('div', 'lv-l lv-' + (asks ? 'asks' : l.kind) + (m ? ' lv-' + m[1] : ''));
      const tag = TAGS[l.kind] || (asks ? 'asks' : '');
      if (tag) p.append(el('span', 'lv-tag', tag));
      if ((l.kind === 'message' || l.kind === 'thought') && (done || i < lines.length - 1)) {
        if (who) p.append(el('span', 'lv-who', who));
        p.append(looprail.markdown.container(text));
      } else p.append(el('span', '', who + (asks ? text.slice(6) : text)));
      if (m && m[1] === 'call') calls.set(who + text, p);
      box.append(p);
    });
    return box;
  }

  // fileList adds a titled list of the paths or commands an execution
  // touched, with how many it has and how many it left out.
  function fileList(out: HTMLElement, title: string, list: string[] | undefined, dropped: number | undefined): void {
    const all = list || [];
    const gone = dropped || 0;
    if (!all.length && !gone) return;
    const ul = el('ul', 'lv-files');
    const keep = all.slice(0, CAP);
    const left = all.length - keep.length + gone;
    keep.forEach((p) => {
      ul.append(el('li', '', p));
    });
    if (left) ul.append(el('li', 'lv-more', left + ' more not listed'));
    out.append(el('p', 'lv-sub', title + ' · ' + (all.length + gone)), ul);
  }

  // files is the Files section, from the step view's files alone: with
  // none, there is no section, and no count from the output lines.
  function files(v: LooprailStepView): HTMLElement | null {
    const f = v.files;
    if (!f) return null;
    const s = el('div', 'lv-part lv-touched');
    fileList(s, 'Read', f.read, f.read_dropped);
    fileList(s, 'Edited', f.edited, f.edited_dropped);
    fileList(s, 'Ran', f.commands, f.commands_dropped);
    if (!s.children.length) return null;
    s.prepend(el('h4', '', 'Files'));
    return s;
  }

  function head(v: LooprailStepView, st: string, name: string | undefined): HTMLElement {
    const line = el('div', 'lv-head');
    line.append(stateWords(st, live.until(v)));
    if (name) line.append(el('strong', 'lv-name', name));
    line.append(time(v.started, v.finished));
    if (v.model) line.append(el('code', 'lv-model', v.model));
    if (st === 'asking') line.append(el('span', 'lv-note', 'waits for an answer'));
    else if (st === 'waiting' && v.wait) line.append(el('span', 'lv-note', live.waitWords(v.wait)));
    else if (v.waiting) line.append(el('span', 'lv-note', 'waiting for ' + v.waiting));
    if ((v.loops ?? 0) > 1 && live.again(v)) line.append(el('span', 'lv-note', 'run ' + v.loops));
    if (v.kind && v.kind.indexOf('gate') >= 0 && v.status === 'passed') line.append(el('span', 'lv-note lv-verdict', v.accepted ? 'accepted' : 'rejected'));
    if (v.status === 'skipped' && v.outcome) line.append(el('span', 'lv-note', 'skipped: ' + v.outcome));
    return line;
  }

  // ask is the line of a step's open request: its question as Markdown, as
  // the request modal shows it, from the agent's own prompt, without the
  // option ids the answer's buttons stand for.
  function ask(r: LooprailRequestView, path: string): HTMLElement {
    const p = el('div', 'lv-ask');
    const q = r.prompt || r.ask || (r.kind === 'question' ? 'A question' : 'An answer');
    p.append(el('span', 'lv-tag', 'asks'), looprail.markdown.container(q, { cls: 'lv-q' }));
    const b = el('button', 'btn primary lv-answer', r.elsewhere ? 'Show the question' : 'Answer');
    b.type = 'button';
    b.dataset.path = path;
    b.dataset.k = 'answer|' + r.id;
    if (r.item !== undefined && r.item !== null) b.dataset.item = String(r.item);
    p.append(b);
    return p;
  }

  function items(v: LooprailStepView, into: HTMLElement): void {
    if (!v.items || !v.items.length) return;
    const s = el('div', 'lv-part lv-items');
    s.append(el('h4', '', 'Items · ' + v.items.length));
    v.items.forEach((it) => {
      const ist = it.wait && it.status === 'running' ? 'waiting' : it.status;
      const u = el('div', 'lv-item st-' + ist);
      const line = el('div', 'lv-head');
      // An item is timed from its first line to its end, as the page heard
      // them; the engine reports neither.
      const from = v.begun ? v.begun[it.index] : undefined;
      line.append(stateWords(ist, ist === 'waiting' && it.wait ? it.wait.until : ''), el('strong', 'lv-name', itemName(v, it)));
      if (from) line.append(time(from, it.ended || (it.status === 'pending' || it.status === 'running' ? null : from)));
      if (it.model) line.append(el('code', 'lv-model', it.model));
      if (ist === 'waiting' && it.wait) line.append(el('span', 'lv-note', live.waitWords(it.wait)));
      if (it.outcome) line.append(el('span', 'lv-note', it.outcome));
      if (tokens(it.tokens)) line.append(el('span', 'lv-note', tokens(it.tokens)));
      u.dataset.item = String(it.index);
      u.append(line);
      if (ist === 'waiting' && it.wait) u.append(waitPart(it.wait, false));
      const end = live.waitEnd(v.kind, it.status, it.outcome, it.error);
      if (end) u.append(el('p', 'lv-more lv-waitend', 'How it ended: ' + end));
      if (it.error) u.append(el('pre', 'lv-err', it.error));
      if (it.output) u.append(output(v, it.output));
      const lines = (v.recent || []).filter((l) => l.item === it.index);
      if (lines.length) u.append(feed(lines, v.name + '|item|' + it.index, ended(it.status)));
      s.append(u);
    });
    into.append(s);
  }

  function attempts(v: LooprailStepView, into: HTMLElement): void {
    const before = v.attempts || [];
    if (!before.length) return;
    const all: LooprailAttemptView[] = [...before, v];
    const s = el('div', 'lv-part lv-attempts');
    const dropped = v.dropped || 0;
    s.append(el('h4', '', 'Attempts · ' + (all.length + dropped)));
    all.forEach((a, i) => {
      const n = attemptNumber(i, v.dropped);
      const current = a === v;
      if (i === 1 && dropped) s.append(el('p', 'lv-more', dropped + (dropped === 1 ? ' earlier attempt is' : ' earlier attempts are') + ' not kept'));
      const kind = current ? 'current' : a.kind === 'retry' ? 'retried' : 'loop iteration';
      const sum = [el('span', 'lv-name', 'Attempt ' + n), el('span', 'lv-note', kind + (a.retry ? ' · person’s retry ' + a.retry : '')), stateWords(a.status), time(a.started, a.finished)];
      const d = details('lv-att st-' + a.status, v.name + '|attempt|' + n, sum);
      d.dataset.attempt = String(n);
      if (a.retry) d.append(el('p', 'lv-feedback', a.feedback ? 'A person retried it, saying: ' + a.feedback : 'A person retried it, with no feedback.'));
      if (a.error) d.append(el('pre', 'lv-err', a.error));
      if (a.output) d.append(output(v, a.output));
      if (a.outputs && Object.keys(a.outputs).length) d.append(values(a.outputs));
      if (!current && a.recent && a.recent.length) d.append(feed(a.recent, v.name + '|attempt|' + n + '|out', true));
      if (current && d.children.length === 1) d.append(el('p', 'lv-more', 'The attempt shown above.'));
      s.append(d);
    });
    into.append(s);
  }

  // whole is the part that reads a shell step's whole output.log, which
  // the step's lines show the end of, live and once it settled.
  function whole(v: LooprailStepView): HTMLElement {
    const k = v.name + '|' + v.output_log;
    const got = wholes.get(k);
    const part = el('div', 'lv-part lv-whole');
    if (typeof got === 'object' && 'text' in got) {
      part.append(el('h4', '', 'Whole output'));
      part.append(got.text ? el('pre', 'lv-block', got.text) : el('p', 'lv-more', 'The output.log is empty.'));
      return part;
    }
    const b = el('button', 'btn lv-readall', got === 'pending' ? 'Reading the output…' : 'Read the whole output');
    b.type = 'button';
    b.disabled = got === 'pending';
    b.addEventListener('click', () => {
      wholes.set(k, 'pending');
      b.disabled = true;
      b.textContent = 'Reading the output…';
      void live.output(v.name ?? '').then((res) => {
        const text = res.body && typeof res.body.output === 'string' ? res.body.output : null;
        wholes.set(k, text === null ? { error: (res.body && res.body.error) || 'status ' + res.status } : { text: text });
        paintAll();
      });
    });
    part.append(b);
    if (typeof got === 'object' && got.error) part.append(el('p', 'lv-more', 'The page could not read the output: ' + got.error));
    return part;
  }

  // execution is what one execution shows.
  function execution(v: LooprailStepView, path: string, named: boolean): HTMLElement {
    const st = state(v);
    const x = el('div', 'lv-x st-' + st);
    x.dataset.name = v.name;
    x.append(head(v, st, named ? v.shown || v.name : ''));
    const r = requestFor(v);
    if (r) x.append(ask(r, path));
    if (st === 'waiting' && v.wait) x.append(waitPart(v.wait, true));
    if (v.error) x.append(el('pre', 'lv-err', v.error));
    if (v.recent && v.recent.length) {
      const out = el('div', 'lv-part lv-output');
      out.append(el('h4', '', 'Output'), feed(v.recent, v.name + '|out', ended(v.status)));
      x.append(out);
    }
    if (v.output_log) x.append(whole(v));
    const outs = v.outputs && Object.keys(v.outputs).length ? v.outputs : null;
    if (v.output || outs) {
      const o = el('div', 'lv-part lv-outputs');
      o.append(el('h4', '', 'Outputs'));
      if (v.output) o.append(output(v, v.output));
      if (outs) o.append(values(outs));
      x.append(o);
    }
    const spent = el('dl', 'lv-meta');
    row(spent, 'Tokens', tokens(v.tokens));
    row(spent, 'Changes', changes(v.changes));
    row(spent, 'Tool calls', v.tools ? String(v.tools) : '');
    row(spent, 'How it ended', live.waitEnd(v.kind, v.status, v.outcome, v.error));
    if (spent.children.length) x.append(spent);
    const f = files(v);
    if (f) x.append(f);
    items(v, x);
    attempts(v, x);
    const set = waitSettings(v.path);
    if (set) x.append(set);
    return x;
  }

  // waitPart is what a wait that waits says: its facts, and Release… and
  // Fail… while it takes a signal. headed gives it its heading, as a
  // step's own part, not an item's.
  function waitPart(w: LooprailWaitView, headed: boolean): HTMLElement {
    const part = el('div', 'lv-part lv-wait');
    if (headed) part.append(el('h4', '', 'Waiting'));
    const ul = el('ul', 'lv-waitfacts');
    live.waitFacts(w).forEach((f) => {
      ul.append(el('li', '', f));
    });
    part.append(ul);
    if (w.signal && !live.over()) part.append(looprail.signal.buttons(w.signal));
    return part;
  }

  // waitSettings is a wait step's condition and settings, as the design
  // writes them, each template as its text; null for any other step. The
  // rows are model.WaitSettings's, which the Go front ends show.
  function waitSettings(path: string | undefined): HTMLElement | null {
    const d = live.design();
    const s = d ? d.steps.filter((x) => x.step === path)[0] : null;
    const w = s && s.wait;
    if (!w) return null;
    const dl = el('dl', 'lv-meta');
    const ints = (ns: number[] | undefined) => (ns || []).join(', ');
    row(dl, 'until', w.until);
    row(dl, 'timeout', w.timeout || '');
    row(dl, 'retries', w.retries ? String(w.retries) : '');
    row(dl, 'retry_delay', w.retry_delay || '');
    row(dl, 'path', w.path || '');
    row(dl, 'delete_file', (w.delete_file || []).join(', '));
    row(dl, 'command', (w.command || []).join('\n'));
    if (w.api) {
      row(dl, 'api.url', w.api.url);
      row(dl, 'api.method', w.api.method);
      row(dl, 'api.poll', w.api.poll);
      row(dl, 'api.wait_status', ints(w.api.wait_status));
      row(dl, 'api.fail_status', ints(w.api.fail_status));
      row(dl, 'api.max_unanswered', String(w.api.max_unanswered));
    }
    const part = el('div', 'lv-part lv-waitset');
    part.append(el('h4', '', 'Wait settings'), dl);
    return part;
  }

  // section is the live section of a page path, or null when nothing ran
  // there yet.
  export function section(path: string): HTMLElement | null {
    const runs = live.executions(path);
    const st = live.status(path);
    if (!runs.length || !st) return null;
    const s = el('section', 'lv st-' + st);
    s.dataset.path = path;
    s.setAttribute('aria-label', 'What it does in this run');
    const h = el('h3', 'lv-title');
    h.append('In this run ', stateWords(st, runs.map(live.until).filter(Boolean)[0]));
    s.append(h);
    if (runs.length === 1) {
      s.append(execution(runs[0], path, runs[0].name !== path));
      return s;
    }
    s.append(el('p', 'lv-sub', runs.length + ' executions'));
    runs.forEach((v, i) => {
      const vs = state(v);
      const d = details('lv-exec st-' + vs, v.name + '|exec', [stateWords(vs, live.until(v)), el('strong', 'lv-name', v.shown || v.name), time(v.started, v.finished)], i === runs.length - 1);
      d.append(execution(v, path, false));
      s.append(d);
    });
    return s;
  }

  function visible(e: Element): boolean {
    return e.getClientRects().length > 0;
  }

  // swap replaces old with fresh, keeping the scroll of what holds it and
  // of each output box, and the focus.
  function swap(old: Element, fresh: HTMLElement): void {
    const held: [HTMLElement, number][] = [];
    for (let p = old.parentElement; p; p = p.parentElement) if (p.scrollTop) held.push([p, p.scrollTop]);
    const x = window.scrollX;
    const y = window.scrollY;
    const a = document.activeElement as HTMLElement | null;
    let focus: string | null = null;
    $$('.lv-feed', old).forEach(saveFeed);
    const tree = looprail.json.held(old);
    if (a && old.contains(a)) focus = a.tagName === 'SUMMARY' ? 'S' + a.parentElement?.dataset.k : a.dataset && a.dataset.k ? 'E' + a.dataset.k : null;
    old.replaceWith(fresh);
    tree(fresh);
    restoreFeeds(fresh);
    held.forEach((h) => {
      h[0].scrollTop = h[1];
    });
    if (window.scrollX !== x || window.scrollY !== y) window.scrollTo(x, y);
    if (focus) {
      const k = focus.slice(1);
      let to: HTMLElement | null | undefined = $$('[data-k]', fresh).filter((e) => e.dataset.k === k)[0];
      if (to && focus[0] === 'S') to = to.querySelector<HTMLElement>(':scope > summary');
      if (to) to.focus({ preventScroll: true });
    }
  }

  function saveFeed(f: HTMLElement): void {
    if (!visible(f) || !f.clientHeight) return;
    feeds.set(f.dataset.k, f.scrollHeight - f.scrollTop - f.clientHeight < 8 ? -1 : f.scrollTop);
  }

  function restoreFeeds(root: ParentNode): void {
    $$('.lv-feed', root).forEach((f) => {
      const at = feeds.get(f.dataset.k) ?? -1;
      f.scrollTop = at < 0 ? f.scrollHeight : at;
    });
  }

  // paintIn puts the section of path in host, after the element after
  // finds; fresh drops a section that came with a copy of a card.
  function paintIn(host: HTMLElement, path: string, after: (host: HTMLElement) => Element | null, fresh: boolean): void {
    let old = host.querySelector(':scope > .lv');
    const next = section(path);
    if (old && fresh) {
      old.remove();
      old = null;
    }
    if (!next) {
      if (old) old.remove();
      return;
    }
    if (old) {
      swap(old, next);
      return;
    }
    const at = after(host);
    if (at) at.after(next);
    else host.prepend(next);
    restoreFeeds(next);
  }

  function cardHead(c: HTMLElement): Element | null {
    return c.querySelector(':scope > .chead');
  }

  function paintCard(c: HTMLElement, fresh: boolean): void {
    if (c.dataset.path) paintIn(c, c.dataset.path, cardHead, fresh);
  }

  function sel(path: string): string {
    return '[data-path="' + (window.CSS && CSS.escape ? CSS.escape(path) : path.replace(/"/g, '\\"')) + '"]';
  }

  function paintAll(): void {
    $$('.card[data-path]').forEach((c) => {
      paintCard(c, false);
    });
  }

  // body is what one execution v of the page path shows, in a section of
  // its own.
  export function body(v: LooprailStepView, path: string): HTMLElement {
    const x = el('div', 'lv');
    x.append(execution(v, path, false));
    return x;
  }

  // put makes fresh the one child of host, keeping the scroll of each
  // output box and the focus.
  export function put(host: HTMLElement, fresh: HTMLElement): void {
    const old = host.firstElementChild;
    if (old) {
      swap(old, fresh);
      return;
    }
    host.append(fresh);
    restoreFeeds(fresh);
  }

  // fold opens the fold d, as a file of a stream, and keeps it open across
  // repaints.
  export function fold(d: HTMLDetailsElement): void {
    if (d.dataset.k) opened.set(d.dataset.k, true);
    d.open = true;
  }

  function start(): void {
    if (!live) return;

    live.onPaint((paths, all) => {
      if (all) {
        paintAll();
        return;
      }
      paths.forEach((path) => {
        $$('.card' + sel(path)).forEach((c) => {
          paintCard(c, false);
        });
      });
    });

    document.addEventListener('looprail-card-shown', (e) => {
      const c = e.detail && (e.detail.el as HTMLElement | undefined);
      if (c && c.classList && c.classList.contains('card')) paintCard(c, true);
    });

    // A reader's opening or closing a fold holds for every copy of it.
    document.addEventListener(
      'toggle',
      (e) => {
        const d = e.target as HTMLDetailsElement | null;
        if (d && d.tagName === 'DETAILS' && d.dataset.k && d.closest('.lv')) opened.set(d.dataset.k, d.open);
      },
      true,
    );
    document.addEventListener(
      'scroll',
      (e) => {
        const f = e.target as HTMLElement | null;
        if (f && f.classList && f.classList.contains('lv-feed')) saveFeed(f);
      },
      true,
    );

    document.addEventListener('click', (e) => {
      const t = e.target as HTMLElement;
      const b = t.closest ? t.closest<HTMLElement>('.lv-answer') : null;
      if (!b) return;
      e.preventDefault();
      live.answerAt(b.dataset.path ?? '', b.dataset.item === undefined ? undefined : Number(b.dataset.item));
    });

    setInterval(() => {
      if (live.over()) return;
      $$('.lv [data-started]').forEach((t) => {
        t.textContent = looprail.format.elapsed(t.dataset.started);
      });
    }, 1000);
  }

  start();
}
