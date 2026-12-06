// live-runs shows the runs of each stop of the Line view that ran more
// than once. Such a stop gets a switch of its runs, each with how it
// ended; choosing an earlier one shows that run's items, rows and log as
// they ended, where live-rows draws them for a for_each step and in a
// panel under the stop for any other. Each run has the engine's number for
// it. The server keeps a stop's first runs and its latest only, and the
// switch says how many it no longer keeps; a run a send-back cut short is
// not kept either, and the stop says so. A gate that sent its run back says so once, with what failed and
// where the run went back to, and how often against its max_loops; its
// on_fail path in the gutter is marked taken (data-taken, which line.ts
// draws), apart from one never used. Each stop carries the node key of the
// step it stands for and the loop of the run it shows (data-node,
// data-loop), or, standing for several executions, every one of their
// keys (data-nodes), for live-nodes.
namespace looprail.liveRuns {
  looprail.kit.ready(() => {
    const L = looprail.live;
    const D = looprail.detail;
    const M = looprail.items;
    const hasLine = looprail.line;
    const hasRoot = document.querySelector('.railhost .line');
    if (!hasLine || !hasRoot) return;
    const line: LooprailLine = hasLine;
    const root: Element = hasRoot;
    const E = looprail.escape.esc;
    const MARK: Record<string, string> = { passed: '✓', failed: '✗', skipped: '–' };

    function count(n: number, one: string): string {
      return n + ' ' + one + (n === 1 ? '' : 's');
    }
    function firstLine(t: string | null | undefined): string {
      return String(t || '').split('\n')[0];
    }
    function cap(t: string): string {
      return t.charAt(0).toUpperCase() + t.slice(1);
    }
    function and(ns: number[]): string {
      return ns.length === 1 ? String(ns[0]) : ns.slice(0, -1).join(', ') + ' and ' + ns[ns.length - 1];
    }
    function clip(t: string, n: number): string {
      const c = Array.from(t);
      return c.length > n ? c.slice(0, n - 1).join('') + '…' : t;
    }
    // runOf is the run of runs(v) that sel is; every kept run is one.
    function runOf(v: LooprailStepView, sel: number | null): looprail.items.RunRef {
      return M.runs(v).filter((r) => r.sel === sel)[0] as looprail.items.RunRef;
    }

    // reason is what failed in the run of a gate that sent its run back: its
    // failed items by name, else the first line of its error.
    function reason(run: LooprailAttemptView): string {
      const bad = (run.items || []).filter((it) => it.status === 'failed' && !/context canceled/.test(it.error || ''));
      if (bad.length) {
        return (
          count(bad.length, 'item') +
          ' failed: ' +
          bad.map((it) => M.label(run.labels ? run.labels[it.index] : it.label, it.index) + (it.error ? ' (' + clip(firstLine(it.error).replace(/^run\[\d+\] \(.*?\) /, ''), 60) + ')' : '')).join(', ')
        );
      }
      if (run.outcome === 'rejected') return 'it was rejected';
      const e = firstLine(run.error).replace(/^item (\d+):/, (_m, i: string) => M.label(run.labels && run.labels[+i], +i) + ':');
      return e ? 'it failed: ' + clip(e, 80) : 'it failed';
    }

    function why(x: LooprailStepView[], s: LooprailDesignStep | null): string {
      if (!s || !s.onFail || !x.length) return '';
      // A looprail drawn from the run's design does not say its max_loops.
      const to = line.step(s.onFail.to);
      const where = to ? to.name : s.onFail.to;
      const loops = s.onFail.loops;
      const max = loops === undefined ? '' : ' (' + (loops === null ? 'no cap' : 'max_loops ' + loops) + ')';
      if (x.length > 1) {
        const sent = x.filter((v) => M.backs(v).n);
        return sent.length ? count(sent.length, 'execution') + ' of ' + x.length + ' sent their run back to ' + where + '.' : '';
      }
      const b = M.backs(x[0]);
      // A gate that sent its run back has its last such run.
      const last = b.last;
      if (!b.n || !last) return '';
      const r = runOf(x[0], last.sel);
      return cap(M.said(r)) + ' sent the run back to ' + where + ': ' + reason(last.run) + '. Sent back ' + (b.more ? 'at least ' : '') + count(b.n, 'time') + max + '.';
    }

    // switcher is the switch of the runs of v, and a note of the runs the
    // server heard start that a send-back cut short, by their numbers.
    function switcher(v: LooprailStepView, chosen: number | null): string {
      const r = M.runs(v);
      const cut = v.cut || [];
      const note = cut.length
        ? '<p class="rl-run-note">' + (cut.length === 1 ? 'Run ' + E(cut[0]) + ' is not kept: it was' : 'Runs ' + E(and(cut)) + ' are not kept: they were') + ' cut short when the run went back.</p>'
        : '';
      if (!r.length) return note;
      let h = '<div class="rl-runs" role="group" aria-label="Runs of ' + E(v.name) + '">';
      r.forEach((x, i) => {
        if (i === 1 && v.dropped) h += '<span class="rl-run-gap" title="The server keeps a step\'s first run and its latest only">' + E(v.dropped) + ' not kept</span>';
        const on = x.sel === chosen;
        // The server sends every run with its status.
        const st = x.status as string;
        h +=
          '<button type="button" class="rl-run st-' +
          E(st) +
          (on ? ' is-on' : '') +
          '" data-run="' +
          (x.sel === null ? '' : x.sel) +
          '" aria-pressed="' +
          on +
          '" title="' +
          E(cap(M.said(x))) +
          ', ' +
          E(L.says(st)) +
          (x.sel === null ? ', the latest' : '') +
          '">' +
          E(M.said(x)) +
          (MARK[st] ? ' ' + MARK[st] : st === 'running' ? ' …' : '') +
          '</button>';
      });
      return h + '</div>' + note;
    }

    function was(it: HTMLElement, v: LooprailStepView, chosen: number | null, s: LooprailDesignStep): void {
      let p = it.querySelector<HTMLElement>(':scope > .rl-was');
      if (chosen === null || s.forEach || !v.attempts || !v.attempts[chosen]) {
        if (p) p.remove();
        return;
      }
      const a = v.attempts[chosen];
      const sig = v.name + '|' + chosen + '|' + JSON.stringify(a);
      if (p && p.dataset.sig === sig) return;
      if (!p) {
        p = document.createElement('div');
        p.className = 'rl-was';
        it.insertBefore(p, it.querySelector(':scope > .rl-fes, :scope > .rl-sub'));
      }
      p.dataset.sig = sig;
      const said = document.createElement('p');
      said.className = 'rl-fe-was';
      said.textContent = cap(M.said(runOf(v, chosen))) + ', an earlier run, as it ended.';
      // The server sends every step view with its path.
      p.replaceChildren(said, D.body(Object.assign({}, a, { name: v.name, path: v.path, kind: v.kind }), v.path as string));
    }

    // repeats is whether a looprail step above the step s runs per item, so
    // that the step has no one name before it ran.
    function repeats(s: LooprailDesignStep | null): boolean {
      for (let p = s && s.parent ? line.step(s.parent) : null; p; p = p.parent ? line.step(p.parent) : null) if (p.forEach) return true;
      return false;
    }

    function set(it: HTMLElement, attr: string, value: string | number | null | undefined): void {
      if (value === null || value === undefined) {
        if (it.hasAttribute(attr)) it.removeAttribute(attr);
      } else if (it.getAttribute(attr) !== String(value)) it.setAttribute(attr, String(value));
    }

    // mark gives the stop it its node key: the name of its one execution and
    // the loop of the run shown, the names of all its executions, or its path
    // before it ran, when that is the name it will run as.
    function mark(it: HTMLElement, x: LooprailStepView[], s: LooprailDesignStep | null, chosen: number | null): void {
      const one = x.length === 1 ? x[0] : null;
      set(it, 'data-node', one ? one.name : !x.length && !repeats(s) ? it.dataset.path : null);
      set(it, 'data-loop', one ? M.loop(M.record(one, chosen)) : null);
      set(it, 'data-nodes', x.length > 1 ? x.map((v) => v.name).join(' ') : null);
    }

    function paint(): void {
      let redraw = false;
      root.querySelectorAll<HTMLElement>('.rl-item[data-path]').forEach((it) => {
        const x = L.executions(it.dataset.path as string);
        const s = line.step(it.dataset.id as string);
        // Every stop line.ts draws has its row and its text.
        const tx = it.querySelector(':scope > .rl-row .rl-tx') as HTMLElement;
        const taken = s && s.onFail ? x.reduce((n, v) => n + M.backs(v).n, 0) : 0;
        if (String(taken || '') !== (it.dataset.taken || '')) {
          if (taken) it.dataset.taken = String(taken);
          else delete it.dataset.taken;
          redraw = true;
        }
        const v = x.length === 1 ? x[0] : null;
        let chosen = v ? M.sel.get(v.name as string) : null;
        if (v && chosen !== undefined && chosen !== null && !(v.attempts && v.attempts[chosen])) {
          M.sel.delete(v.name as string);
          chosen = null;
        }
        const pick = chosen === undefined ? null : chosen;
        const w = why(x, s);
        const html = (v ? switcher(v, pick) : '') + (w ? '<p class="rl-why">' + E(w) + '</p>' : '');
        let box = tx.querySelector<HTMLElement>(':scope > .rl-runbox');
        if (!html) {
          if (box) {
            box.remove();
            redraw = true;
          }
        } else {
          if (!box) {
            box = document.createElement('div');
            box.className = 'rl-runbox';
            box.dataset.el = 'run-switcher';
            (tx.querySelector('.rl-l1') as HTMLElement).after(box);
          }
          if (box.dataset.sig !== html) {
            box.dataset.sig = html;
            box.innerHTML = html;
            redraw = true;
          }
        }
        if (v && s) was(it, v, pick, s);
        mark(it, x, s, pick);
      });
      if (redraw) line.draw();
    }

    L.onPaint(paint);
    document.addEventListener('looprail-line-drawn', paint);
    document.addEventListener('looprail-rows', paint);
    document.addEventListener(
      'click',
      (e) => {
        const t = e.target as HTMLElement;
        const b = t.closest ? t.closest<HTMLElement>('.railhost .line .rl-run') : null;
        if (!b) return;
        e.stopPropagation();
        const it = b.closest('.rl-item') as HTMLElement;
        const x = L.executions(it.dataset.path as string);
        if (x.length !== 1) return;
        const name = x[0].name as string;
        if (b.dataset.run === '') M.sel.delete(name);
        else M.sel.set(name, Number(b.dataset.run));
        document.dispatchEvent(new Event('looprail-rows'));
      },
      true,
    );
    paint();
  });
}
