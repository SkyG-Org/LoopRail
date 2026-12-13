// The Line view draws a looprail top to bottom as a rail. A clean split
// runs as lanes stacked top to bottom beside the rail, each a card the
// full width of the list, on a spur off the rail: two or more steps that
// each need only the same step, or that start a level needing nothing in
// it, each going on with the steps that need only the one above, and
// joined again by the very next step, if there is one; none of its stops
// has an on_fail path. A caption above the lanes says how many run at
// once, and one under them that the next step joins them. A stop in a
// lane is one line that wraps when it is narrow. Anything else stays a
// list. on_fail paths run in a gutter on the left,
// one lane each, the shortest innermost. A looprail step opens in place or
// is gone into, and an agent's brief opens in a sheet. The steps come from design.js: on a
// page looprail render wrote, from its step data and cards, so the line
// always shows what a step's details show, and on the live page from the
// run's design event. On the live page a stop opens nothing: live-io.js
// gives it one In and out button, whose modal holds all of it.
namespace looprail {
  // line is how page.js shows the line of a looprail, or hides it in the
  // other views, and how the live page paints the run on it. It is
  // undefined on a page with no Line, and until looprail.kit is ready.
  export let line: LooprailLine | undefined;

  // A Level is one looprail level drawn: its HTML, the width of its gutter,
  // the on_fail paths the gutter holds, and the left of its rows.
  interface Level {
    html: string;
    gp: number;
    n: number;
    ll: number;
  }

  // A Model is a stop of a level, with the steps it also waits for, or a
  // clean split of lanes.
  interface Model {
    step?: LooprailDesignStep;
    lanes?: LooprailDesignStep[][];
    also?: string[];
  }

  // ItemOptions are what item draws one stop with.
  interface ItemOptions {
    compact?: boolean;
    lane?: boolean;
    each?: boolean;
    ll: number;
    d: number;
    also?: string[];
    ahead?: boolean;
  }

  // A Box is an element's place in the body, and a Stop that of a stop's
  // shape, with its centre.
  interface Box {
    x: number;
    y: number;
    w: number;
    h: number;
  }
  interface Stop extends Box {
    cx: number;
    cy: number;
  }

  looprail.kit.ready(() => {
    const found = document.querySelector<HTMLElement>('.railhost .line');
    const Kit = looprail.kit;
    if (!found) return;
    const root: HTMLElement = found;
    // page is the root as the Line reads it: only the live page carries
    // looprail.live, and looprail.io, In and out, so both are checks at run
    // time.
    const page: { live?: unknown; io?: typeof looprail.io } = looprail;
    const E = Kit.esc;
    // $ is the element the Line's template always puts there.
    const $ = (sel: string, el?: ParentNode | null): HTMLElement => (el || root).querySelector(sel) as HTMLElement;
    const $$ = (sel: string, el?: ParentNode | null): HTMLElement[] => Array.from((el || document).querySelectorAll<HTMLElement>(sel));
    const TEXT_W = 46;
    const PAD = 8;
    const MIN_TEXT_W = 200;
    const LANE_W = 11;
    const scroller = $('.rl-scroll');
    const head = $('.rl-head');
    const body = $('.rl-body');
    const list = $('.rl-list');
    const svg = $('.rl-svg');
    const trail = $('.rl-trail');
    const sum = $('.rl-sum');
    const cache = new Map<string, LooprailDesignLooprail | null>();
    let cur: LooprailDesignLooprail | null = null;
    let path: string[] = [];
    let openId: string | null = null;
    let W = 0;
    let fitted = 0;

    function count(n: number, one: string): string {
      return n + ' ' + one + (n === 1 ? '' : 's');
    }
    function first(t: string): string {
      const m = /^[\s\S]*?[.!?](?=\s|$)/.exec(t || '');
      return m ? m[0] : t || '';
    }

    // load is one looprail's steps, in the order they run.
    function load(id: string): LooprailDesignLooprail | null {
      if (!cache.has(id)) cache.set(id, looprail.design.of(id));
      return cache.get(id) ?? null;
    }

    // shown is the looprail shown, which every caller below has one of.
    function shown(): LooprailDesignLooprail {
      return cur as LooprailDesignLooprail;
    }
    function step(id: string): LooprailDesignStep | undefined {
      return shown().byId?.get(id);
    }
    // known is the step with the id, which the caller holds from the page.
    function known(id: string): LooprailDesignStep {
      return step(id) as LooprailDesignStep;
    }
    function kids(pid: string | null): LooprailDesignStep[] {
      return shown().steps.filter((s) => s.parent === pid);
    }
    function inner(s: LooprailDesignStep): LooprailDesignStep[] {
      return kids(s.id).filter((t) => t.kind !== 'inputs');
    }
    function chain(id: string): string[] {
      const out: string[] = [];
      for (let s = step(id); s; s = s.parent ? step(s.parent) : undefined) out.unshift(s.id);
      return out;
    }

    // model turns one level of steps into items and clean splits. Only the
    // needs inside the level count: a level's first steps need nothing in it.
    function model(level: LooprailDesignStep[]): Model[] {
      const out: Model[] = [];
      let i = 0;
      const ids = new Set(level.map((s) => s.id));
      function within(t: LooprailDesignStep): string[] {
        return t.needs.filter((n) => ids.has(n));
      }
      // split is the lanes of a clean split that starts at level[i], and the
      // number of steps in them, or null: its heads are the steps that need
      // only fork, or nothing in the level when fork is null. Each lane goes
      // on with the steps that need only the one above, and the step after
      // the lanes, if any, joins them all.
      function split(fork: string | null): { lanes: LooprailDesignStep[][]; n: number } | null {
        const rest = level.slice(i);
        const want = fork === null ? 0 : 1;
        const next = rest.filter((t) => {
          const w = within(t);
          return fork === null ? !w.length : w.indexOf(fork) >= 0;
        });
        if (next.length < 2 || !next.every((t) => within(t).length === want)) return null;
        const lanes = next.map((t) => [t]);
        const used = new Set(next.map((t) => t.id));
        let n = 0;
        rest.forEach((t) => {
          if (used.has(t.id)) return;
          const w = within(t);
          lanes.forEach((l) => {
            if (!used.has(t.id) && w.length === 1 && w[0] === l[l.length - 1].id) {
              l.push(t);
              used.add(t.id);
            }
          });
        });
        lanes.forEach((l) => {
          n += l.length;
        });
        if (!level.slice(i, i + n).every((t) => used.has(t.id))) return null;
        const join = level[i + n];
        if (join && !lanes.every((l) => join.needs.indexOf(l[l.length - 1].id) >= 0)) return null;
        // A stop whose on_fail path needs the gutter stays on the main line.
        if (lanes.some((l) => l.some((t) => t.onFail))) return null;
        return { lanes, n };
      }
      function take(fork: string | null): void {
        const sp = split(fork);
        if (sp) {
          out.push({ lanes: sp.lanes });
          i += sp.n;
        }
      }
      take(null);
      while (i < level.length) {
        const s = level[i];
        out.push({ step: s });
        i++;
        take(s.id);
      }
      out.forEach((m, k) => {
        if (!m.step) return;
        const p = out[k - 1];
        const before = !p ? [] : p.step ? [p.step.id] : (p.lanes ?? []).map((l) => l[l.length - 1].id);
        m.also = m.step.needs.filter((n) => ids.has(n) && before.indexOf(n) < 0).map((n) => known(n).name);
      });
      return out;
    }

    function pill(kind: string): string {
      return '<span class="pill k-' + E(kind) + '">' + Kit.icon(kind) + E(kind) + '</span>';
    }

    // failText says where a failure sends the run: back up the line, or, for
    // a gate whose on_fail step comes after it, on to that step.
    function failText(fail: NonNullable<LooprailDesignStep['onFail']>, ahead: boolean | undefined): string {
      // A looprail that does not say its cap, as a run's design, says none.
      const loops = fail.loops;
      const to = E(known(fail.to).name);
      const cap = loops === undefined ? '' : loops === null ? ', with no cap' : ', up to ' + count(loops, 'time');
      return ahead ? 'If it is rejected: on to ' + to + ', then back here' + cap : 'If it fails: back to ' + to + cap;
    }

    // item draws one stop. o: { compact, lane, each (its split's caption
    // says every lane repeats per item), ll (left of the rows), d (depth
    // opened in place), also, ahead }.
    function item(s: LooprailDesignStep, o: ItemOptions): string {
      const n = s.kind === 'looprail' ? inner(s).length : 0;
      let h = '<div class="rl-item" data-id="' + E(s.id) + '"' + (s.path ? ' data-path="' + E(s.path) + '"' : '') + (s.onFail ? ' data-fail="' + E(s.onFail.to) + '"' : '') + (s.forEach ? ' data-foreach' : '') + '>';
      // On the live page a stop opens nothing under it: its In and out
      // button (live-io.js) opens its details in a modal.
      h += '<div class="rl-row k-' + E(s.kind) + '"' + (page.live ? '' : ' role="button" tabindex="0" aria-expanded="false"') + '>' + Kit.mini(s.kind, o.lane ? 30 : 36);
      h += '<div class="rl-tx"><div class="rl-l1"><span class="rl-name">' + E(s.name) + '</span>' + pill(s.kind) + '</div>';
      if (!o.compact && s.desc) h += '<p class="rl-ds">' + E(first(s.desc)) + '</p>';
      const tags = (s.when ? '<span class="rl-tag">may be skipped</span>' : '') + (s.forEach && !o.each ? '<span class="rl-tag">repeats per item</span>' : '');
      if (tags) h += '<div class="rl-tags">' + tags + '</div>';
      if (o.also && o.also.length) h += '<p class="rl-also">also waits for ' + E(o.also.join(', ')) + '</p>';
      if (n && !o.lane) h += '<p class="rl-inner">runs ' + E(s.runs || s.name) + ', ' + count(n, 'step') + ' inside</p>';
      if (s.onFail && step(s.onFail.to)) h += '<p class="rl-fail">' + failText(s.onFail, o.ahead) + '</p>';
      let acts = '';
      if (n) {
        const here = !o.lane && W - (o.ll + 12) - TEXT_W - 6 * (o.d + 1) - PAD >= MIN_TEXT_W;
        // The live page shows a run's steps by going inside, never in place.
        if (here && !page.live) acts += '<button type="button" class="btn rl-act" data-act="here" aria-expanded="false">Show ' + count(n, 'step') + ' here</button>';
        acts += '<button type="button" class="btn rl-act" data-act="in">Go inside ›</button>';
      }
      // On the live page the brief is in the modal of In and out.
      if (s.brief && !page.live) acts += '<button type="button" class="btn rl-act rl-brief" data-act="brief">Show brief</button>';
      if (acts) h += '<div class="rl-acts">' + acts + '</div>';
      h += '</div></div>';
      if (n && !o.lane) h += '<div class="rl-sub" hidden></div>';
      return h + '</div>';
    }

    // level draws the stops of one looprail level, and the gutter its on_fail
    // paths need when fits says there is room for it.
    function level(pid: string | null, ll0: number, d: number, fits: (nf: number) => boolean): Level {
      const steps = kids(pid);
      const m = model(steps);
      const order = steps.map((s) => s.id);
      const nf = steps.filter((s) => s.onFail).length;
      const gp = nf && fits(nf) ? 14 + nf * LANE_W : 0;
      const ll = ll0 + gp;
      const html = m
        .map((x, k) => {
          if (x.step) return item(x.step, { compact: d >= 2, ll, d, also: x.also, ahead: !!x.step.onFail && order.indexOf(x.step.onFail.to) > order.indexOf(x.step.id) });
          const lanes = x.lanes ?? [];
          // A split that ends its level has no step after it to join it.
          const last = k === m.length - 1;
          const n = lanes.length;
          const each = lanes.every((l) => l.every((s) => s.forEach));
          return (
            '<div class="rl-split' +
            (k === 0 ? ' is-first' : '') +
            (last ? ' is-last' : '') +
            '">' +
            '<p class="rl-cap">' +
            n +
            ' at once' +
            (each ? ' · each repeats per item' : '') +
            '</p>' +
            lanes.map((l) => '<div class="rl-lane">' + l.map((s) => item(s, { compact: true, lane: true, each, ll, d })).join('') + '</div>').join('') +
            (last ? '' : '<p class="rl-cap rl-joins">all ' + n + ' join</p>') +
            '</div>'
          );
        })
        .join('');
      return { html, gp, n: gp ? nf : 0, ll };
    }

    function fill(el: HTMLElement, r: Level, d: number): void {
      el.dataset.gp = String(r.gp);
      el.dataset.n = String(r.n);
      el.dataset.ll = String(r.ll);
      el.dataset.d = String(d);
      el.style.paddingLeft = r.gp + 'px';
      looprail.markup.put(el, r.html);
    }

    function render(dir: 'in' | 'back' | null, flashId?: string): void {
      const now = cur;
      if (!now) return;
      W = body.clientWidth || Math.min(root.clientWidth || 390, 720) - 20;
      fitted = W;
      const pid = path.length ? path[path.length - 1] : null;
      sum.textContent = pid ? known(pid).desc + ' · ' + count(inner(known(pid)).length, 'step') : '';
      sum.hidden = !pid;
      trail.hidden = !path.length;
      if (path.length) {
        let h = '<button type="button" class="btn rl-back" data-k="' + (path.length - 1) + '">‹ Back</button><div class="rl-crumbs">';
        ([null] as (string | null)[]).concat(path).forEach((id, k) => {
          const s = id ? step(id) : undefined;
          const name = s ? s.name : now.name;
          const at = s && s.path ? ' data-path="' + E(s.path) + '"' : '';
          h +=
            (k ? '<span class="rl-sep">›</span>' : '') +
            (k === path.length ? '<span class="rl-crumb is-here" aria-current="page"' + at + '>' + E(name) + '</span>' : '<button type="button" class="rl-crumb" data-k="' + k + '"' + at + '>' + E(name) + '</button>');
        });
        looprail.markup.put(trail, h + '</div>');
        $('.rl-crumbs').scrollLeft = 9999;
      }
      closeBrief(false);
      openId = null;
      fill(list, level(pid, 0, 0, () => true), 0);
      scroller.scrollTop = 0;
      if (dir) {
        body.classList.remove('is-in-r', 'is-in-l');
        void body.offsetWidth;
        body.classList.add(dir === 'in' ? 'is-in-r' : 'is-in-l');
      }
      draw();
      const it = flashId && $$('.rl-item', list).filter((e) => e.dataset.id === flashId)[0];
      if (it) {
        const row = $(':scope > .rl-row', it);
        scroller.scrollTop = Math.max(0, it.getBoundingClientRect().top - scroller.getBoundingClientRect().top - head.offsetHeight - 24);
        row.classList.add('is-flash');
        setTimeout(() => {
          row.classList.remove('is-flash');
        }, 1300);
      }
      drawn();
    }
    // drawn tells the live page the line's rows changed, to paint them again.
    function drawn(): void {
      document.dispatchEvent(new Event('looprail-line-drawn'));
    }
    function goTo(k: number): void {
      const id = path[k];
      path = path.slice(0, k);
      render('back', id);
    }

    function labelled(label: string, content: string): string {
      return '<div class="rl-lab">' + label + '</div>' + content;
    }
    function chips(a: string[]): string {
      return '<div class="rl-chips">' + a.map((n) => '<span class="rl-chip">' + E(n) + '</span>').join('') + '</div>';
    }
    function inputList(a: NonNullable<LooprailDesignStep['inputs']>): string {
      if (!a.length) return '<p class="empty">Takes no inputs.</p>';
      return (
        '<ul class="rl-inp">' +
        a.map((i) => '<li><b>' + E(i.name) + '</b><span class="t">' + E(i.type) + '</span>' + (i.required ? '<span class="rq">required</span>' : '') + '<div>' + E(i.desc) + '</div></li>').join('') +
        '</ul>'
      );
    }
    function detail(s: LooprailDesignStep): string {
      let h = '<div class="rl-det"><p>' + E(s.desc) + '</p>';
      if (s.inputs) h += inputList(s.inputs);
      if (s.kind === 'looprail') {
        const door = kids(s.id).filter((t) => t.kind === 'inputs')[0];
        if (door) h += labelled('Inputs inside', inputList(door.inputs ?? []));
        if (s.view && s.view !== shown().id) h += labelled('Runs the looprail ' + E(s.runs), '<a class="btn rl-own" href="#' + encodeURIComponent(s.view) + '~line">Open ' + E(s.runs) + ' on its own ›</a>');
      }
      if (s.reads && s.reads.length) h += labelled('Takes', chips(s.reads));
      if (s.writes && s.writes.length) h += labelled('Makes', chips(s.writes));
      if (s.run) h += labelled('Command', '<code class="rl-code">' + E(s.run) + '</code>');
      if (s.when) h += labelled('Runs only when', '<code class="rl-code">' + E(s.when) + '</code>');
      return h + '<a class="rl-card" href="#' + encodeURIComponent(s.id) + '">Every detail of ' + E(s.name) + ' ›</a></div>';
    }

    function closeDetail(): void {
      const o = root.querySelector('.rl-row.is-open');
      if (o) {
        o.classList.remove('is-open');
        o.setAttribute('aria-expanded', 'false');
      }
      const d = root.querySelector('.rl-det');
      if (d) d.remove();
    }
    function openDetail(it: HTMLElement): void {
      const row = $(':scope > .rl-row', it);
      const id = it.dataset.id ?? '';
      looprail.markup.add(row, 'afterend', detail(known(id)));
      row.classList.add('is-open');
      row.setAttribute('aria-expanded', 'true');
      openId = id;
    }
    function toggleDetail(it: HTMLElement): void {
      const was = openId === it.dataset.id;
      closeDetail();
      openId = null;
      if (!was) openDetail(it);
      keepInView(it);
      drawn();
    }
    function toggleHere(it: HTMLElement, btn: HTMLElement): void {
      const sub = $(':scope > .rl-sub', it);
      const lst = it.closest<HTMLElement>('.rl-list') as HTMLElement;
      const id = it.dataset.id ?? '';
      if (!sub.firstChild) {
        const d = Number(lst.dataset.d) + 1;
        const ll0 = Number(lst.dataset.ll) + 12;
        const el = document.createElement('div');
        el.className = 'rl-list';
        fill(el, level(id, ll0, d, (nf) => W - (ll0 + 14 + nf * LANE_W) - TEXT_W - 6 * d - PAD >= MIN_TEXT_W), d);
        sub.appendChild(el);
      }
      sub.hidden = !sub.hidden;
      btn.setAttribute('aria-expanded', sub.hidden ? 'false' : 'true');
      btn.textContent = sub.hidden ? 'Show ' + count(inner(known(id)).length, 'step') + ' here' : 'Hide steps';
      keepInView(it);
      drawn();
    }
    // keepInView draws again, then keeps the changed stop under the header.
    function keepInView(it: HTMLElement): void {
      draw();
      reveal(it, false);
    }
    // reveal scrolls the line to bring a stop under the header: at once when
    // instant, else gliding over a quarter second, frame by frame, until
    // anything else scrolls the line.
    let glides = 0;
    function reveal(it: Element, instant: boolean): void {
      const sr = scroller.getBoundingClientRect();
      const ir = it.getBoundingClientRect();
      const hh = head.offsetHeight;
      const top = ir.top - sr.top - hh - 8;
      const bottom = ir.bottom - sr.top - scroller.clientHeight + 12;
      let dy = 0;
      if (top < 0) dy = top;
      else if (bottom > 0) dy = Math.min(bottom, top);
      const from = scroller.scrollTop;
      let last = from;
      const start = performance.now();
      const id = ++glides;
      if (!dy) return;
      if (instant) {
        scroller.scrollTop = from + dy;
        return;
      }
      requestAnimationFrame(function glide(now) {
        if (id !== glides || Math.abs(scroller.scrollTop - last) > 1) return;
        const t = Math.min(1, Math.max(0, now - start) / 250);
        scroller.scrollTop = from + dy * (1 - Math.pow(1 - t, 3));
        last = scroller.scrollTop;
        if (t < 1) requestAnimationFrame(glide);
      });
    }

    // The live page marks each stop with its state, st-*, and a gate that
    // sent the run back with is-back: the track is drawn as travelled to the
    // last stop that finished, each lane of a split and its spur in the
    // state of the stop it is at, and the return path of a gate that sent
    // the run back hot.
    function stateOf(it: Element): string {
      const m = /(?:^|\s)st-([a-z]+)/.exec(it.className);
      return m ? m[1] : '';
    }
    function done(it: Element): boolean {
      return ['passed', 'failed', 'skipped'].indexOf(stateOf(it)) >= 0;
    }
    function laneState(lane: HTMLElement): string {
      const its = $$('.rl-item', lane).filter((it) => it.parentNode === lane);
      const at = its.filter((it) => !done(it))[0] || its[its.length - 1];
      return at ? stateOf(at) : '';
    }

    function box(el: Element, br: DOMRect): Box {
      const r = el.getBoundingClientRect();
      return { x: r.left - br.left, y: r.top - br.top, w: r.width, h: r.height };
    }
    function stop(it: Element, br: DOMRect): Stop {
      const p = box($(':scope > .rl-row > .mini', it), br);
      return { ...p, cx: p.x + p.w / 2, cy: p.y + p.h / 2 };
    }
    function isSplit(e: Element): boolean {
      return e.classList.contains('rl-split');
    }

    // returns draws the on_fail paths of one level, each from its stop to
    // the stop it sends the run to, one gutter lane each. The shortest runs
    // innermost and, into one stop, the longest arrives highest, so paths
    // that nest never cross.
    function returns(stops: HTMLElement[], br: DOMRect, out: string[]): void {
      const at = new Map<string, HTMLElement>();
      stops.forEach((k) => {
        at.set(k.dataset.id ?? '', k);
      });
      const paths = stops
        .filter((k) => k.dataset.fail && at.has(k.dataset.fail))
        .map((k) => {
          const to = k.dataset.fail ?? '';
          const g = stop(k, br);
          const t = stop(at.get(to) as HTMLElement, br);
          return { g, t, to, span: Math.abs(g.cy - t.cy), hot: k.classList.contains('is-back'), taken: Number(k.dataset.taken) || 0 };
        })
        .sort((p, q) => p.span - q.span);
      const into = new Map<string, number>();
      const seen = new Map<string, number>();
      paths.forEach((p) => {
        into.set(p.to, (into.get(p.to) || 0) + 1);
      });
      paths.forEach((p, lane) => {
        const j = seen.has(p.to) ? (seen.get(p.to) ?? 0) + 1 : 0;
        seen.set(p.to, j);
        const dir = p.t.cy < p.g.cy ? -1 : 1;
        const r = 8;
        const ty = p.t.cy - dir * (((into.get(p.to) ?? 0) - 1) / 2 - j) * 7;
        const lx = p.g.x - 10 - lane * LANE_W;
        const cls = 'e fail' + (p.hot ? ' hot' : '') + (p.taken ? ' taken' : page.live ? ' unused' : '');
        out.push(
          '<path class="' +
            cls +
            '" marker-end="url(#rail-arrow-fail)" d="M' +
            (p.g.x - 1) +
            ' ' +
            p.g.cy +
            'H' +
            (lx + r) +
            'Q' +
            lx +
            ' ' +
            p.g.cy +
            ' ' +
            lx +
            ' ' +
            (p.g.cy + dir * r) +
            'V' +
            (ty - dir * r) +
            'Q' +
            lx +
            ' ' +
            ty +
            ' ' +
            (lx + r) +
            ' ' +
            ty +
            'H' +
            (p.t.x - 2) +
            '"><title>' +
            (p.taken ? 'on_fail taken ' + count(p.taken, 'time') : 'on_fail') +
            '</title></path>',
        );
        if (p.taken)
          out.push(
            '<text class="rl-taken" x="' +
              (lx + 3) +
              '" y="' +
              (p.g.cy + ty) / 2 +
              '" transform="rotate(-90 ' +
              (lx + 3) +
              ' ' +
              (p.g.cy + ty) / 2 +
              ')" text-anchor="middle">taken ×' +
              p.taken +
              '</text>',
          );
      });
    }

    // laneStops is the stops of one lane, top to bottom, and lanes the
    // lanes of a split, top to bottom.
    function laneStops(lane: Element): Element[] {
      return Array.from(lane.children).filter((c) => c.classList.contains('rl-item'));
    }
    function lanes(sp: Element): HTMLElement[] {
      return Array.from(sp.children as HTMLCollectionOf<HTMLElement>).filter((c) => c.classList.contains('rl-lane'));
    }
    // spurY is the height of a lane's spur: the centre of its first shape.
    function spurY(lane: Element, br: DOMRect): number {
      return stop(laneStops(lane)[0], br).cy;
    }

    // drawList draws one level's track, the spurs of its split lanes and its
    // return paths, then the levels opened in place inside it. The rail runs
    // straight down past a split, and each lane hangs off it on a spur. A
    // split that starts the level has no rail above its first spur, and one
    // that ends it none below its last. The track between the stops of a
    // lane is drawn inside its card, by line.css.
    function drawList(lst: HTMLElement, br: DOMRect, out: string[], depth: number): void {
      const ks = Array.from(lst.children as HTMLCollectionOf<HTMLElement>).filter((c) => c.classList.contains('rl-item') || isSplit(c));
      if (!ks.length) return;
      const x0 = box(lst, br).x + (Number(lst.dataset.gp) || 0) + 18;
      const n = ks.length;
      // bottom is where the main line leaves k: below a split, or at its
      // last spur when the split ends the level.
      const bottom = (k: HTMLElement, ki: number): number => {
        if (!isSplit(k)) return stop(k, br).cy;
        if (ki < n - 1) return box(k, br).y + box(k, br).h;
        const ls = lanes(k);
        return spurY(ls[ls.length - 1], br);
      };
      const top = isSplit(ks[0]) ? spurY(lanes(ks[0])[0], br) : stop(ks[0], br).cy;
      out.push('<path class="e" d="M' + x0 + ' ' + top + 'V' + bottom(ks[n - 1], n - 1) + '"/>');
      let far = -1;
      ks.forEach((k, i) => {
        if (isSplit(k) ? $$('.rl-item', k).every(done) : done(k)) far = i;
      });
      if (far >= 0) out.push('<path class="e rl-gone" d="M' + x0 + ' ' + top + 'V' + bottom(ks[far], far) + '"/>');
      ks.forEach((k) => {
        if (!isSplit(k)) return;
        lanes(k).forEach((lane) => {
          // The lane's card takes the state of the stop it is at, for the
          // colour of its left edge.
          const st = laneState(lane);
          const cls = st ? 'e rl-lane st-' + st : 'e';
          const lc = 'rl-lane' + (st ? ' st-' + st : '');
          if (lane.className !== lc) lane.className = lc;
          out.push('<path class="' + cls + '" d="M' + x0 + ' ' + spurY(lane, br) + 'H' + box(lane, br).x + '"/>');
        });
      });
      if (Number(lst.dataset.n)) returns(ks.filter((k) => !isSplit(k)), br, out);
      ks.forEach((k) => {
        const sub = !isSplit(k) && k.querySelector<HTMLElement>(':scope > .rl-sub');
        if (!sub || sub.hidden || !sub.firstChild) return;
        const p = box(sub, br);
        out.push('<rect class="rl-prect p' + (depth % 2) + '" x="' + p.x + '" y="' + p.y + '" width="' + p.w + '" height="' + p.h + '" rx="4"/>');
        out.push('<path class="rl-pedge" d="M' + (p.x + 1.5) + ' ' + (p.y + 12) + 'V' + (p.y + p.h - 12) + '"/>');
        drawList(sub.firstChild as HTMLElement, br, out, depth + 1);
      });
    }
    function draw(): void {
      if (!root.offsetParent || !body.offsetWidth) return;
      const br = body.getBoundingClientRect();
      const out: string[] = [];
      drawList(list, br, out, 0);
      svg.setAttribute('width', String(br.width));
      svg.setAttribute('height', String(br.height));
      svg.setAttribute('viewBox', '0 0 ' + br.width + ' ' + br.height);
      looprail.markup.put(svg, Kit.defs('rail') + out.join(''));
    }

    looprail.markup.add($('.rl-bh'), 'afterbegin', Kit.mini('agent', 28));
    const sheet = $('.rl-ov');
    const sheetBody = $('.rl-bb');
    const closeButton = $('.rl-x');
    let opener: HTMLElement | null = null;
    function openBrief(it: HTMLElement, btn: HTMLElement): void {
      const s = known(it.dataset.id ?? '');
      const brief = s.brief ?? { path: '', text: '' };
      opener = btn;
      looprail.markup.put($('.rl-bt .t'), 'Brief for <b>' + E(s.name) + '</b>');
      $('.rl-bt .p').textContent = brief.path;
      $('.rl-bnote').hidden = !looprail.markdown.hasPlaceholder(brief.text, s.path);
      sheetBody.replaceChildren(looprail.markdown.brief(brief.text, s.path));
      sheetBody.scrollTop = 0;
      sheet.classList.toggle('is-wide', root.clientWidth >= 900);
      sheet.hidden = false;
      scroller.inert = true;
      closeButton.focus({ preventScroll: true });
    }
    function closeBrief(back: boolean): void {
      if (sheet.hidden) return;
      sheet.hidden = true;
      scroller.inert = false;
      if (back && opener && root.contains(opener)) opener.focus({ preventScroll: true });
      opener = null;
    }
    sheet.addEventListener('click', (e) => {
      const t = e.target as Element;
      if (t.closest('.rl-x') || t.classList.contains('rl-scrim')) closeBrief(true);
    });
    window.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && root.offsetParent && !sheet.hidden) {
        e.preventDefault();
        closeBrief(true);
      }
    });

    root.addEventListener('click', (e) => {
      const t = e.target as HTMLElement;
      const act = t.closest<HTMLElement>('.rl-act');
      const crumb = t.closest<HTMLElement>('.rl-crumb[data-k], .rl-back');
      const row = t.closest('.rl-row');
      if (crumb) {
        goTo(Number(crumb.dataset.k));
        return;
      }
      if (act) {
        const it = act.closest<HTMLElement>('.rl-item') as HTMLElement;
        if (act.dataset.act === 'in') {
          path = chain(it.dataset.id ?? '');
          render('in');
        } else if (act.dataset.act === 'brief') openBrief(it, act);
        else if (act.dataset.act === 'here') toggleHere(it, act);
        return;
      }
      // A chip or button of the stop's state does its own thing.
      if (row && !t.closest('a, button') && !page.live) toggleDetail(row.parentNode as HTMLElement);
    });
    root.addEventListener('keydown', (e) => {
      const t = e.target as HTMLElement;
      if ((e.key === 'Enter' || e.key === ' ') && t.classList && t.classList.contains('rl-row') && !page.live) {
        e.preventDefault();
        toggleDetail(t.parentNode as HTMLElement);
      }
    });
    // fit draws the line again for its width, such as when the live page's
    // trail panel shows or is dragged: its rows anew when the width changed
    // by much since the last fit or the last full render, keeping the stop the reader had open and
    // the scroll, else only the track.
    function fit(): void {
      const w = body.clientWidth;
      const again = looprail.lineFit.redraws(w, fitted, W);
      if (w) fitted = w;
      if (!again) {
        draw();
        return;
      }
      const keep = openId;
      const top = scroller.scrollTop;
      render(null);
      const it = keep && $$('.rl-item', list).filter((e) => e.dataset.id === keep)[0];
      if (it) {
        openDetail(it);
        draw();
        drawn();
      }
      scroller.scrollTop = top;
    }
    window.addEventListener('resize', () => {
      if (root.offsetParent) {
        fit();
        sheet.classList.toggle('is-wide', root.clientWidth >= 900);
      }
    });
    // The observer fits the line on the next frame, so redrawing never
    // resizes the body inside the observer's own callback.
    let resizing = false;
    if (window.ResizeObserver)
      new ResizeObserver(() => {
        if (resizing) return;
        resizing = true;
        requestAnimationFrame(() => {
          resizing = false;
          fit();
        });
      }).observe(body);

    const api: LooprailLine = {
      sync: (id, key) => {
        document.body.dataset.lr = key || 'index';
        document.body.dataset.rail = id ? 'on' : 'off';
        if (!id) {
          closeBrief(false);
          return;
        }
        const data = load(id);
        if (data !== cur) {
          cur = data;
          path = [];
          render(null);
        } else fit();
      },
      steps: (id) => (load(id) as LooprailDesignLooprail).steps,
      // draw draws the track again, for the live page after it marked the
      // stops with their states.
      draw,
      // inside is the paths of the steps directly inside the looprail step
      // drawn at path, in the looprail shown.
      inside: (p) => {
        const s = cur && cur.steps.filter((t) => t.path === p)[0];
        return s ? inner(s).map((t) => t.path).filter(Boolean) : [];
      },
      // busy is whether the person has a stop's detail, an item's own
      // line, a brief or the modal of In and out open.
      busy: () => !!root.querySelector('.rl-row.is-open, .rl-fe .is-open') || !sheet.hidden || !!(page.io && page.io.isOpen()),
      // step is the step of the looprail shown with the id, and kids the
      // steps directly inside the looprail step with the id, its inputs
      // left out, as the live page draws the rows of their items.
      step: (id) => (cur ? step(id) || null : null),
      kids: (id) => {
        const s = cur ? step(id) : undefined;
        return s ? inner(s) : [];
      },
      // stepAt is the step of the looprail shown drawn at a page path.
      stepAt: (p) => (cur && cur.steps.filter((t) => t.path === p)[0]) || null,
      reveal,
    };
    line = api;
  });
}
