// live-state-line.js shows on the Line view what each step does with the
// run's [state], from what window.looprailState answers:
//
//   chips      A row of chips after the description of each stop, on the
//              main line and on a line opened with Go inside: a pencil
//              per entry it was seen to write, an eye per entry it
//              references, a dashed eye when it reads $LOOPRAIL_STATE, on
//              a looprail step a return arrow per output it hands back
//              from its child's state, and on a step that takes such an
//              output a return arrow naming it. A step that has not run
//              shows only what it references; its write chips come as
//              its changes do.
//   pips       A pip on each small node of an item row: filled with the
//              number of changes when that run of the step changed the
//              state, a ring when the step only reads it.
//   Its state  A button on a looprail stop whose looprail keeps a state,
//              and on each item row of one, that opens the State view at
//              that run.
//   trace      A chip, or the store's looprail-state-trace, traces one
//              entry: the stops and small nodes that write it, reference
//              it, read the whole state file of its looprail, take it,
//              hand it back or hold the looprail that keeps it stay lit
//              and the rest fade, and a bar says so in one sentence, with
//              Open in State and Clear. The same chip, Clear or Esc ends
//              it, but not while a modal of window.looprailModal, In and
//              out among them, is open. A trace asked for from
//              another view shows the Line.
//
// A looprail whose run, and every looprail it runs, declares no state
// shows none of it. A page looprail render wrote shows the same for a
// looprail that keeps state, as for a run that changed none of it: no
// write chip and no pip. live-state.js is carried after this script, so
// looprailState is read inside the functions, never as the script loads,
// and so is looprailModal.
namespace looprail.stateLine {
  looprail.kit.ready(() => {
    const L = looprail.state.source();
    const drawn = looprail.line;
    const host = document.querySelector<HTMLElement>('.railhost .line');
    if (!L || !drawn || !host) return;
    // line and root keep their types in the functions below, which a
    // narrowing does not reach.
    const line: LooprailLine = drawn;
    const root: HTMLElement = host;
    const S = looprail.state;
    let bar: HTMLElement | null = null;

    function on(): boolean {
      return S.any();
    }
    function given<T>(x: T | null | undefined): x is T {
      return x !== undefined && x !== null;
    }
    function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, words?: string | null): HTMLElementTagNameMap[K] {
      const e = document.createElement(tag);
      if (cls) e.className = cls;
      if (given(words)) e.textContent = words;
      return e;
    }
    function local(path: string): string {
      return path.slice(path.lastIndexOf('/') + 1);
    }
    function parentPath(path: string): string {
      const i = path.lastIndexOf('/');
      return i < 0 ? '' : path.slice(0, i);
    }
    // pathOf is the page path of a node key or prefix, as ticket/checks for
    // ticket@1[1]/checks.
    function pathOf(name: string | null | undefined): string {
      return String(name || '')
        .replace(/@\d+/g, '')
        .replace(/\[\d+\]/g, '')
        .replace(/\/$/, '');
    }
    function noLoops(name: string | null | undefined): string {
      return String(name || '').replace(/@\d+/g, '');
    }
    function looprailOf(run: string): string {
      const d = S.declared(run);
      return d ? d.looprail || 'the run' : 'the run';
    }

    // ---- what each stop shows ----

    // chipsOf are the chips of the stop of the step at a page path, as
    // looprailState.chip takes them.
    function chipsOf(path: string): looprail.state.ChipSpec[] {
      const st = S.step(path);
      const out: looprail.state.ChipSpec[] = [];
      if (!st) return out;
      const mine = looprailOf(st.run);
      st.wrote.forEach((e) => {
        out.push({ kind: 'write', entry: e, key: st.run, title: 'Wrote ' + e + ' of ' + mine + '’s state. Show it on the line' });
      });
      st.refs.forEach((e) => {
        out.push({ kind: 'read', entry: e, key: st.run, title: 'References ' + e + ' of ' + mine + '’s state. Show it on the line' });
      });
      if (st.file) out.push({ kind: 'file', key: st.run, title: 'Reads the whole state of ' + mine + ' through $LOOPRAIL_STATE' });
      const child = S.declared(path);
      st.back.forEach((b) => {
        out.push({ kind: 'back', entry: b.entry, key: path, label: b.output, title: 'Hands back outputs.' + b.output + ', from ' + (child ? child.looprail : path) + '’s state entry ' + b.entry + '. Show it on the line' });
      });
      st.takes.forEach((t) => {
        out.push({ kind: 'back', entry: t.entry, key: t.run, label: local(t.step) + '.' + t.output, title: 'Takes steps.' + local(t.step) + '.outputs.' + t.output + ', from ' + t.looprail + '’s state entry ' + t.entry + '. Show it on the line' });
      });
      return out;
    }

    // runFor is the key the State view opens at for the looprail step at a
    // page path: its first run in the tree, the first item's, or the latest
    // run of it when it ran more than once there; else its prefix while none
    // ran.
    function runFor(path: string): string {
      function walk(nodes: looprail.state.Node[]): looprail.state.Node | null {
        for (const n of nodes) {
          if (n.key && n.path === path) return n.runs.length ? n.runs[n.runs.length - 1] : n;
          const got = walk(n.children);
          if (got) return got;
        }
        return null;
      }
      const found = walk(S.tree());
      return found ? found.key : path + '/';
    }

    // rowKey is the key of the run an item row of a looprail step stands
    // for, by its node and loop, or null while its run keeps no state.
    function rowKey(node: string, loop: number | null): string | null {
      const prefix = noLoops(node) + '/';
      let found: { key: string; at: number } | null = null;
      for (const v of S.views()) {
        if (v.key !== node + '/' && v.prefix !== prefix) continue;
        const segs = v.key.split('/').filter(Boolean);
        const m = /@(\d+)/.exec(segs[segs.length - 1] || '');
        const at = m ? +m[1] : 0;
        if (given(loop) && at !== loop && v.key !== node + '/') continue;
        if (!found || at > found.at) found = { key: v.key, at: at };
      }
      return found ? found.key : null;
    }

    function openButton(key: string, title: string): HTMLButtonElement {
      const b = el('button', 'btn lsl-open', 'Its state');
      b.type = 'button';
      b.dataset.key = key;
      b.title = title;
      return b;
    }

    // paintStop draws the chips and the Its state button of one stop.
    function paintStop(it: HTMLElement): boolean {
      const path = it.dataset.path || '';
      const tx = it.querySelector<HTMLElement>(':scope > .rl-row .rl-tx');
      let changed = false;
      if (!tx) return false;
      const cs = chipsOf(path);
      const sig = JSON.stringify(cs);
      let row = tx.querySelector<HTMLElement>(':scope > .lsl-chips');
      if (!cs.length && row) {
        row.remove();
        changed = true;
      }
      if (cs.length && (!row || row.dataset.sig !== sig)) {
        if (!row) {
          row = el('div', 'lsl-chips');
          row.setAttribute('role', 'group');
          row.setAttribute('aria-label', 'What it does with the state');
          const after = tx.querySelector(':scope > .rl-ds') || tx.querySelector(':scope > .rl-l1');
          if (after) after.after(row);
          else tx.prepend(row);
        }
        row.dataset.sig = sig;
        row.replaceChildren(el('span', 'lsl-lab', 'state'));
        const into = row;
        cs.forEach((c) => {
          into.append(S.chip(c));
        });
        changed = true;
      }
      const own = S.declared(path);
      let acts = tx.querySelector<HTMLElement>(':scope > .rl-acts');
      let btn = tx.querySelector<HTMLElement>('.lsl-open');
      const key = own && path ? runFor(path) : null;
      if (!own || !key) {
        if (btn) {
          btn.remove();
          changed = true;
        }
        return changed;
      }
      if (!acts) {
        acts = el('div', 'rl-acts');
        tx.append(acts);
        changed = true;
      }
      if (!btn) {
        btn = openButton(key, 'The state ' + own.looprail + ' keeps, in the State view');
        acts.append(btn);
        changed = true;
      }
      btn.dataset.key = key;
      return changed;
    }

    // changesOf are the changes one run of a step, by its node and loop,
    // made, by entry: of every item, for a for_each step.
    function changesOf(name: string, loop: number | null): Record<string, number> {
      const key = S.keyOf(name);
      const v = given(key) ? S.view(key) : null;
      const me = noLoops(name);
      const out: Record<string, number> = {};
      if (!v || !given(loop)) return out;
      (v.units || []).forEach((u) => {
        if (noLoops(u.step) !== me || (u.loop || 0) !== loop) return;
        const changes = u.changes || {};
        Object.keys(changes).forEach((e) => {
          out[e] = (out[e] || 0) + changes[e];
        });
      });
      return out;
    }

    // paintPip draws the pip of one small node of an item row.
    function paintPip(b: HTMLElement): void {
      const at = b.querySelector('.rl-ms-at');
      if (!at) return;
      const name = b.dataset.node || '';
      const loop = b.dataset.loop ? +b.dataset.loop : null;
      const st = S.step(pathOf(name));
      const made = changesOf(name, loop);
      const names = Object.keys(made);
      const n = names.reduce((a, e) => a + made[e], 0);
      const reads = st ? st.refs.concat(st.takes.map((t) => local(t.step) + '.' + t.output)) : [];
      const title = n
        ? 'Changed the state ' + n + (n === 1 ? ' time: ' : ' times: ') + names.join(', ')
        : st && (reads.length || st.file)
          ? 'Reads the state: ' + (st.file ? reads.concat(['the whole state file']) : reads).join(', ')
          : '';
      let pip = at.querySelector<HTMLElement>('.lsl-pip');
      if (!b.dataset.lslSaid) b.dataset.lslSaid = b.getAttribute('aria-label') || '';
      if (!title) {
        if (pip) pip.remove();
        b.setAttribute('aria-label', b.dataset.lslSaid);
        return;
      }
      if (!pip) {
        pip = el('span', 'lsl-pip');
        pip.setAttribute('aria-hidden', 'true');
        at.append(pip);
      }
      pip.classList.toggle('is-w', !!n);
      pip.textContent = n ? String(n) : '';
      pip.title = title;
      b.setAttribute('aria-label', b.dataset.lslSaid + ', ' + title.charAt(0).toLowerCase() + title.slice(1));
    }

    // paintRow draws the Its state button of an item row of a looprail step.
    function paintRow(r: HTMLElement): void {
      const side = r.querySelector<HTMLElement>(':scope > .rl-r-side');
      const key = rowKey(r.dataset.node || '', r.dataset.loop ? +r.dataset.loop : null);
      let btn = side && side.querySelector<HTMLElement>(':scope > .lsl-open');
      if (!side) return;
      if (!key) {
        if (btn) btn.remove();
        return;
      }
      if (!btn) {
        btn = openButton(key, 'The state this run keeps, in the State view');
        side.append(btn);
      }
      btn.dataset.key = key;
    }

    // ---- the trace ----

    // lit are the page paths that stay lit in the trace t: the steps that
    // write the entry, reference it, read the whole state, take it, and the
    // looprail step that keeps it with those above it.
    function lit(t: looprail.state.Trace): Set<string> {
      const x = S.touches(t.key, t.entry);
      const out = new Set<string>();
      [x.wrote, x.refs, x.file, x.takes].forEach((a) => {
        a.forEach((p) => out.add(p));
      });
      for (let p = t.path; p; p = parentPath(p)) out.add(p);
      return out;
    }

    function code(words: string): HTMLElement {
      return el('code', '', words);
    }
    // names puts a list of steps, by their own names, in a sentence.
    function names(into: HTMLElement, paths: string[]): void {
      paths.forEach((p, i) => {
        if (i) into.append(i === paths.length - 1 ? ' and ' : ', ');
        into.append(code(local(p)));
      });
    }

    // say is the one sentence of the bar.
    function say(p: HTMLElement, t: looprail.state.Trace): void {
      const x = S.touches(t.key, t.entry);
      const lead = el('b', '', 'Tracing ');
      lead.append(code(t.entry));
      p.replaceChildren(lead);
      p.append(' of ' + looprailOf(t.path) + '’s state: ');
      if (x.wrote.length) {
        p.append('written by ');
        names(p, x.wrote);
      } else p.append('written by no step yet');
      p.append(', ');
      if (x.refs.length) {
        p.append('referenced by ');
        names(p, x.refs);
      } else p.append('referenced by no step');
      if (x.file.length) {
        p.append(', ');
        names(p, x.file);
        p.append((x.file.length === 1 ? ' reads' : ' read') + ' the whole state through ');
        p.append(code('$LOOPRAIL_STATE'));
      }
      if (x.back.length) {
        p.append(', and it is handed back as ');
        x.back.forEach((o, i) => {
          if (i) p.append(i === x.back.length - 1 ? ' and ' : ', ');
          p.append(code('outputs.' + o));
        });
        if (x.takes.length) {
          p.append(' to ');
          names(p, x.takes);
        }
      }
      p.append('.');
    }

    function makeBar(): HTMLElement {
      const b = el('div', 'lsl-bar');
      b.setAttribute('role', 'region');
      b.setAttribute('aria-label', 'The trace of a state entry');
      b.hidden = true;
      const p = el('p', 'lsl-say');
      p.setAttribute('aria-live', 'polite');
      const acts = el('span', 'lsl-bar-acts');
      const open = el('button', 'btn lsl-bar-open', 'Open in State');
      const clear = el('button', 'btn primary lsl-bar-clear', 'Clear');
      open.type = clear.type = 'button';
      acts.append(open, clear);
      b.append(p, acts);
      root.append(b);
      return b;
    }

    function paintTrace(): void {
      const t = S.tracing();
      root.classList.toggle('lsl-tracing', !!t);
      if (!t) {
        if (bar) bar.hidden = true;
      }
      const keep = t ? lit(t) : null;
      root.querySelectorAll<HTMLElement>('.rl-item[data-path]').forEach((it) => {
        it.classList.toggle('lsl-hit', !!keep && keep.has(it.dataset.path || ''));
      });
      root.querySelectorAll<HTMLElement>('.rl-ms[data-node], .rl-ns[data-node]').forEach((n) => {
        n.classList.toggle('lsl-hit', !!keep && keep.has(pathOf(n.dataset.node)));
      });
      if (!t) return;
      if (!bar) bar = makeBar();
      const p = bar.querySelector<HTMLElement>('.lsl-say');
      if (p) say(p, t);
      bar.hidden = false;
    }

    // ---- painting ----

    function clean(): void {
      root.querySelectorAll('.lsl-chips, .lsl-pip, .lsl-open').forEach((e) => e.remove());
      root.querySelectorAll('.lsl-hit').forEach((e) => e.classList.remove('lsl-hit'));
      root.classList.remove('lsl-tracing');
      if (bar) bar.hidden = true;
    }

    let painting = false;
    function paint(): void {
      if (painting) return;
      if (!on()) {
        clean();
        return;
      }
      painting = true;
      try {
        let moved = false;
        root.querySelectorAll<HTMLElement>('.rl-item[data-path]').forEach((it) => {
          if (paintStop(it)) moved = true;
        });
        root.querySelectorAll<HTMLElement>('.rl-ms[data-node]').forEach(paintPip);
        root.querySelectorAll<HTMLElement>('.rl-r.is-rail[data-node]').forEach(paintRow);
        paintTrace();
        if (moved) line.draw();
      } finally {
        painting = false;
      }
    }

    // showLine leaves another view for the Line, when a trace asks for it.
    function showLine(): void {
      const h = looprail.page.hash();
      if (document.body.dataset.mode === 'line' && (!h || h.mode !== 'state')) return;
      location.hash = '#' + S.here() + '~line';
    }

    function onTrace(e: CustomEvent): void {
      if (!on()) return;
      if (e.detail) showLine();
      paint();
      if (!e.detail) return;
      const first = root.querySelector<HTMLElement>('.rl-item.lsl-hit > .rl-row, .rl-ms.lsl-hit');
      if (first && line.reveal) line.reveal(first.closest('.rl-item') || first, false);
    }

    document.addEventListener('click', (e) => {
      const t = e.target as HTMLElement | null;
      const b = t && t.closest ? t.closest<HTMLElement>('.lsl-open, .lsl-bar-open, .lsl-bar-clear') : null;
      if (!b) return;
      e.preventDefault();
      if (b.classList.contains('lsl-bar-clear')) {
        S.trace(null, '');
        return;
      }
      if (b.classList.contains('lsl-bar-open')) {
        const tr = S.tracing();
        if (tr) S.open(tr.key === '' || /@/.test(tr.key) ? tr.key : runFor(tr.path), tr.entry);
        return;
      }
      S.open(b.dataset.key || '', '');
    });
    // Esc ends the trace, unless a modal or a brief took it: a modal of
    // looprail.modal, In and out among them, read as the key comes.
    window.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape' || e.defaultPrevented || !S.tracing()) return;
      // looprail.modal is the live page's: a page looprail render wrote
      // carries none, so it is a check at run time.
      const M = (looprail as { modal?: typeof looprail.modal }).modal;
      if (M && M.openName()) return;
      e.preventDefault();
      S.trace(null, '');
    });
    document.addEventListener('looprail-state-trace', onTrace);
    document.addEventListener('looprail-line-drawn', paint);
    document.addEventListener('looprail-rows', paint);
    document.addEventListener('looprail-rows-drawn', paint);
    L.onPaint(paint);
    S.onChange(paint);
    paint();
  });
}
