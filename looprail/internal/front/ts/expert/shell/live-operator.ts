// live-operator.js shows the run's operator's notes on the live page.
// Under each stop of the Line view whose step the operator wrote a note
// on, a line (.rl-op) holds the note as the run sent it, cut to 300
// characters; a tap opens the whole note and the issues it saw, read from
// the run folder through looprailLive.note. Everything the operator wrote
// is marked as its. live-opview.js shows the rest of what it does.
namespace looprail.liveOperator {
  // Noted is a step view with a note.
  type Noted = LooprailStepView & { note: string };

  // Whole is a note whole, its issues, and why the page has only the note
  // the run sent, when it could not read the rest.
  interface Whole {
    note: string;
    issues: string[];
    error?: string;
  }

  const live = window.looprailLive;
  const opened = new Map<string, boolean>();
  const full = new Map<string, Whole>();

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, words?: string | null): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function mark(): HTMLElement {
    return el('span', 'op-mark', 'operator');
  }

  // noted is the step view at path whose note shows: the newest execution
  // with one.
  function noted(path: string): Noted | null {
    const x = live.executions(path).filter((v): v is Noted => !!v.note);
    return x.length ? x[x.length - 1] : null;
  }

  // sig names a note of a step, which a body shows and the notes read are
  // kept by.
  function sig(v: Noted): string {
    return v.name + '\n' + v.note;
  }

  // whole draws the whole note of v in into, read once per note.
  function whole(v: Noted, into: HTMLElement): void {
    const key = sig(v);
    const had = full.get(key);
    if (had) {
      fillWhole(into, had);
      return;
    }
    into.replaceChildren(el('p', 'lv-more', 'Reading the note.'));
    void live.note(v.name || '').then((res) => {
      const b = res.body || {};
      const got: Whole = res.status === 200 ? { note: b.note || v.note, issues: b.issues || [] } : { note: v.note, issues: [], error: b.error };
      if (res.status === 200) full.set(key, got);
      if (into.isConnected) fillWhole(into, got);
    });
  }

  function fillWhole(into: HTMLElement, got: Whole): void {
    into.replaceChildren(window.looprailMarkdown(got.note, { cls: 'rl-opall' }));
    if (got.issues.length) {
      const ul = el('ul', 'rl-opissues');
      got.issues.forEach((t) => {
        ul.append(el('li', '', t));
      });
      into.append(el('p', 'rl-opsub', 'Issues seen'), ul);
    } else if (!got.error) into.append(el('p', 'rl-opsub', 'Issues seen: none.'));
    if (got.error) into.append(el('p', 'lv-more', 'The page has only this much of it: ' + got.error));
  }

  function paintNotes(): void {
    const root = document.querySelector('.railhost .line');
    if (!root) return;
    root.querySelectorAll<HTMLElement>('.rl-item[data-path]').forEach((it) => {
      const path = it.dataset.path ?? '';
      const v = noted(path);
      let line = it.querySelector<HTMLElement>(':scope > .rl-op');
      if (!v) {
        if (line) line.remove();
        return;
      }
      if (!line) {
        line = el('div', 'rl-op');
        line.dataset.el = 'notes';
        const b = el('button', 'rl-opnote');
        b.type = 'button';
        b.title = "The operator's note on this step: open it whole";
        b.append(mark(), el('span', 'rl-optext'));
        line.append(b);
        const row = it.querySelector(':scope > .rl-row');
        if (row) row.after(line);
      }
      const btn = line.querySelector('.rl-opnote');
      const text = line.querySelector('.rl-optext');
      const open = !!opened.get(path);
      if (text) text.textContent = v.note;
      if (btn) btn.setAttribute('aria-expanded', String(open));
      let body = line.querySelector<HTMLElement>('.rl-opbody');
      if (!open) {
        if (body) body.remove();
        return;
      }
      if (body && body.dataset.sig === sig(v)) return;
      if (!body) {
        body = el('div', 'rl-opbody');
        line.append(body);
      }
      body.dataset.sig = sig(v);
      whole(v, body);
    });
  }

  if (live) {
    document.addEventListener('click', (e) => {
      const b = e.target instanceof Element && e.target.closest('.rl-opnote');
      if (!b) return;
      const it = b.closest<HTMLElement>('.rl-item[data-path]');
      if (!it) return;
      e.preventDefault();
      const path = it.dataset.path ?? '';
      opened.set(path, !opened.get(path));
      paintNotes();
    });

    window.LooprailKit.ready(() => {
      live.onPaint(paintNotes);
      document.addEventListener('looprail-line-drawn', paintNotes);
      document.addEventListener('looprail-rows', paintNotes);
    });
  }
}
