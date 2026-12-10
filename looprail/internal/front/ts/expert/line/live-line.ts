// live-line paints the run on the Line view of the live page. Each
// stop gets its state, st-*, in its small shape and in a chip with the time
// it ran; the stop the run is at is marked, and kept in view while Follow
// live is on; a stop says the loop or retry it is on, how a looprail step's
// steps stand (a for_each step's rows, from live-rows, show its items),
// or how many executions it stands for; and a stop the run asks about, a question or a failure, has an Answer
// button, or Show the question for one answered where the run was started. A gate that sent the run back gets is-back. line.ts draws the
// track from these classes.
namespace looprail.liveLine {
  looprail.kit.ready(() => {
    const L = looprail.live;
    const hasLine = looprail.line;
    const hasRoot = document.querySelector('.railhost .line');
    if (!hasLine || !hasRoot) return;
    const line: LooprailLine = hasLine;
    const root: Element = hasRoot;
    const reduced: { matches: boolean } = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : { matches: false };
    let followed: string | null = null;
    let wasFollowing = false;
    let revealed: { it: HTMLElement; until: number } | null = null;

    function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string): HTMLElementTagNameMap[K] {
      const e = document.createElement(tag);
      if (cls) e.className = cls;
      if (words !== undefined) e.textContent = words;
      return e;
    }
    function count(n: number, one: string): string {
      return n + ' ' + one + (n === 1 ? '' : 's');
    }
    function latest(path: string): LooprailStepView | null {
      const x = L.executions(path);
      return x[x.length - 1] || null;
    }
    function request(path: string): LooprailRequestView | null {
      return L.requests().filter((r) => r.path === path)[0] || null;
    }
    function tally(states: string[]): Record<string, number> {
      const n: Record<string, number> = {};
      states.forEach((s) => {
        n[s] = (n[s] || 0) + 1;
      });
      return n;
    }

    // sentBack is whether a gate sent the run back and has not run again: the
    // run reset it to waiting, and its last attempt failed.
    function sentBack(v: LooprailStepView | null): boolean {
      const a = (v && v.attempts) || [];
      return !!v && v.status === 'pending' && (v.loops || 0) > 0 && a.length > 0 && a[a.length - 1].status === 'failed';
    }

    // notes are what a stop says of its run beyond its state: the loop or
    // retry it is on, unless its switch of runs (live-runs) says it, then its items or its executions. A for_each step's
    // rows (live-rows) count its items instead; elsewhere a count of
    // items has a total only when the run reported its list.
    function notes(path: string, rows: boolean): string[] {
      const x = L.executions(path);
      const v = x[x.length - 1];
      const out: string[] = [];
      if (!v) return out;
      if (v.wait) out.push(L.waitLine(v.wait));
      if (v.retry) out.push('retry ' + v.retry);
      else if ((v.loops || 0) > 1 && L.again(v) && !(x.length === 1 && v.attempts && v.attempts.length)) out.push('run ' + v.loops);
      const items = v.items || [];
      if (x.length > 1) out.push(x.length + ' executions');
      else if (items.length && !rows) {
        const n = tally(items.map((it) => it.status));
        const total = v.labels ? ' of ' + count(v.labels.length, 'item') : ' ' + (n.passed === 1 ? 'item' : 'items');
        out.push((n.passed || 0) + total + ' passed' + (n.running ? ', ' + n.running + ' running' : '') + (n.failed ? ', ' + n.failed + ' failed' : ''));
      }
      return out;
    }

    // inside sums up the steps inside a looprail step: how many finished,
    // and whether one asks, runs, waits or failed.
    function inside(path: string): string {
      const ps = line.inside(path);
      if (!ps.length || (!L.status(path) && !ps.some((p) => L.status(p)))) return '';
      const n = tally(ps.map((p) => L.status(p) || 'pending'));
      const parts = [(n.passed || 0) + (n.skipped || 0) + ' of ' + count(ps.length, 'step') + ' done'];
      if (n.asking) parts.push(n.asking + (n.asking === 1 ? ' needs' : ' need') + ' input');
      if (n.running) parts.push(n.running + ' running');
      if (n.waiting) parts.push(n.waiting + ' waiting for ' + (n.waiting === 1 ? 'its' : 'their') + ' condition');
      if (n.failed) parts.push(n.failed + ' failed');
      return parts.join(', ');
    }

    // answerable is whether a stop has an Answer button: an open request, a
    // question or a failure, names it. A step that failed while the run goes
    // on by itself, as a gate that loops back, has none. A request marked
    // elsewhere, as status --web shows one, is answered where the run was
    // started, so its button only shows the question.
    function answerable(path: string): boolean {
      return !L.over() && !!request(path);
    }
    function answerLabel(path: string): string {
      const r = request(path);
      return r && r.elsewhere ? 'Show the question' : 'Answer';
    }

    // paintItem draws a stop's state. A step the run has not reached yet, as
    // while it waits for its confirmation, waits, as the TUI says, until the
    // run is over.
    function paintItem(it: HTMLElement): boolean {
      const path = it.dataset.path as string;
      const st = L.status(path) || (L.over() ? null : 'pending');
      const v = latest(path);
      const back = !!it.dataset.fail && sentBack(v);
      const cls =
        it.className.replace(/\s*\b(st-[a-z]+|is-active|is-back)\b/g, '') + (st ? ' st-' + st : '') + (st === 'running' || st === 'asking' ? ' is-active' : '') + (back ? ' is-back' : '');
      const time = v && v.started ? looprail.format.elapsed(v.started, v.finished) : '';
      const rows = it.hasAttribute('data-foreach');
      const note = (back ? ['sent the run back'] : []).concat(notes(path, rows), rows ? [] : inside(path) || []).join(' · ');
      const can = answerable(path);
      const label = can ? answerLabel(path) : '';
      const said = st ? L.says(st, L.executions(path).map(L.until).filter(Boolean)[0]) : '';
      const sig = cls + '|' + said + '|' + time + '|' + note + '|' + label;
      if (it.dataset.live === sig) return false;
      it.dataset.live = sig;
      it.className = cls;
      // Every stop line.ts draws has its row, its first line and its text.
      const row = it.querySelector(':scope > .rl-row') as HTMLElement;
      const l1 = row.querySelector('.rl-l1') as HTMLElement;
      const tx = row.querySelector('.rl-tx') as HTMLElement;
      let chip = l1.querySelector(':scope > .rl-st');
      if (chip) chip.remove();
      if (st) {
        chip = el('span', 'rl-st');
        const t = el('span', 'rl-time', time);
        if (v && v.started && !v.finished) t.dataset.started = v.started;
        t.hidden = !time;
        chip.append(el('span', 'rl-stw', said), t);
        (l1.querySelector('.rl-name') as HTMLElement).after(chip);
      }
      let p = tx.querySelector<HTMLElement>(':scope > .rl-live');
      if (note && !p) {
        p = el('p', 'rl-live');
        l1.after(p);
      }
      if (p) {
        p.textContent = note;
        p.hidden = !note;
      }
      let acts = tx.querySelector<HTMLElement>(':scope > .rl-acts');
      let b = acts && acts.querySelector<HTMLElement>('.rl-answer');
      if (can && !b) {
        if (!acts) {
          acts = el('div', 'rl-acts');
          tx.append(acts);
        }
        const bt = el('button', 'btn rl-act rl-answer', label);
        bt.type = 'button';
        bt.dataset.act = 'answer';
        b = bt;
        // After a lane stop's summary of its items (live-rows), before
        // the other actions.
        acts.insertBefore(b, acts.querySelector(':scope > .btn'));
      } else if (can && b) {
        b.textContent = label;
      } else if (!can && b && acts) {
        b.remove();
        if (!acts.firstChild) acts.remove();
      }
      return true;
    }

    // paintCrumb marks a level of the crumbs with the state of its looprail
    // step: a dot, and the state in words for a screen reader.
    function paintCrumb(c: HTMLElement): void {
      const st = L.status(c.dataset.path as string);
      c.className = c.className.replace(/\s*\bst-[a-z]+\b/g, '') + (st ? ' st-' + st : '');
      let w = c.querySelector('.rl-cst');
      if (!st) {
        if (w) w.remove();
        return;
      }
      if (!w) {
        w = el('span', 'rl-cst');
        c.append(w);
      }
      w.textContent = ', ' + L.says(st);
    }

    // follow keeps the stop the run is at in view: the lowest that asks, else
    // the lowest that runs. It scrolls only when that stop changes, never
    // while the person reads a detail or a brief.
    function follow(): void {
      const on = L.following();
      if (on && !wasFollowing) followed = null;
      wasFollowing = on;
      if (!on || line.busy()) return;
      const shown = Array.from(root.querySelectorAll<HTMLElement>('.rl-item.is-active[data-path]')).filter((it) => it.getClientRects().length > 0);
      const asking = shown.filter((it) => it.classList.contains('st-asking'));
      const at = (asking.length ? asking : shown).pop();
      if (!at || at.dataset.path === followed) return;
      followed = at.dataset.path as string;
      revealed = { it: at, until: Date.now() + 1000 };
      line.reveal(at, reduced.matches);
    }

    // refollow brings the stop just followed into view once more when margin
    // notes (live-notes.js) put in above it moved it while it glided there.
    function refollow(): void {
      if (!revealed || Date.now() > revealed.until || !revealed.it.isConnected || !L.following() || line.busy()) return;
      line.reveal(revealed.it, true);
    }

    function paint(): void {
      let changed = false;
      root.querySelectorAll<HTMLElement>('.rl-item[data-path]').forEach((it) => {
        if (paintItem(it)) changed = true;
      });
      root.querySelectorAll<HTMLElement>('.rl-crumb[data-path]').forEach(paintCrumb);
      if (changed) line.draw();
      follow();
    }

    L.onPaint(paint);
    document.addEventListener('looprail-line-drawn', paint);
    document.addEventListener('looprail-notes', refollow);
    document.addEventListener('click', (e) => {
      const t = e.target as HTMLElement;
      const b = t.closest ? t.closest('.rl-answer') : null;
      const it = b ? b.closest<HTMLElement>('[data-path]') : null;
      if (!it) return;
      const path = it.dataset.path as string;
      const r = request(path);
      L.answerAt(path, r && r.item != null ? r.item : null);
    });
    setInterval(() => {
      root.querySelectorAll<HTMLElement>('.rl-time[data-started]').forEach((t) => {
        t.textContent = looprail.format.elapsed(t.dataset.started);
      });
    }, 1000);
    paint();
  });
}
