// live-trail-flat is the flat view of the trail (live-trail): the rows
// the trail chose, oldest first, as one table with the Ledger's seven
// columns: the time, the type, the step's kind, name and id, its inputs, and
// the text with how it ended. A call and its result, or a block, is one row.
// From 640 px of panel all seven show; narrower, the time, the type, a short
// step and the text, and the selected row opens to the rest; on a phone each
// row is two lines. A folded episode, a for_each's quiet group, a gap of
// rows not drawn and a send-back are a row each, and the step events are
// rows of their own once "hide step events" is off. It keeps the reader's
// view in localStorage. It draws only what the trail chose; the trail
// handles every data-act.
namespace looprail.trailFlat {
  type Episode = looprail.trail.Episode;

  // Line is what line draws a row of the table with.
  interface Line {
    at?: string | null;
    type: string;
    text: string;
    tail?: looprail.trail.Tail | null;
    cls?: string;
    marks?: string;
    title?: string;
    open?: boolean;
  }

  // Entry is a line of the table, with when it happened, its rank among
  // lines of the same moment and its place.
  interface Entry {
    t: number;
    rank: number;
    i: number;
    html: string;
  }

  looprail.kit.ready(() => {
    const T = looprail.trail;
    const L = looprail.live;
    const R = looprail.records;
    const E = looprail.escape.esc;
    const F = looprail.format;
    const WIDE = 640;
    const VIEW_KEY = 'looprail-trail-view';
    const STEPS_KEY = 'looprail-trail-steps';
    const ACTS: Record<string, string> = { earlier: 'earlier rows', later: 'later rows', show: 'show', more: 'show', quiet: 'show' };
    let hide = stored(STEPS_KEY) !== 'shown';
    let view = stored(VIEW_KEY) || 'episodes';
    let watched: Element | null = null;

    function stored(key: string): string | null {
      try {
        return localStorage.getItem(key);
      } catch {
        return null;
      }
    }
    function store(key: string, value: string): void {
      try {
        localStorage.setItem(key, value);
      } catch {
        /* the choice lasts until the page reloads */
      }
    }
    // real is the time t unless it is missing or Go's zero time, as a
    // skipped item's start is.
    function real(t: string | null | undefined): string | null {
      return t && Date.parse(t) > 0 ? t : null;
    }
    function time(t: string | null | undefined): number {
      const r = real(t);
      return r ? Date.parse(r) : Infinity;
    }
    function at(e: Episode): string {
      return ' data-key="' + E(e.key) + '" data-loop="' + e.loop + '"';
    }
    function count(n: number, one: string): string {
      return n + ' ' + one + (n === 1 ? '' : 's');
    }

    function nameOf(e: Episode): string {
      if (e.design) return e.design.name;
      const k = e.key.replace(/\[\d+\]$/, '');
      return k.slice(k.lastIndexOf('/') + 1);
    }

    // id is the episode's step id from its crumbs, an item as [its label],
    // each part a button that scopes the trail to it; short keeps the last
    // step and its item.
    function id(e: Episode, short: boolean): string {
      const c = e.crumbs || [];
      let from = 0;
      let h = '';
      if (short) {
        for (from = c.length - 1; from > 0 && /\]$/.test(c[from].key); from--);
        if (from > 0) h = '…/';
      }
      c.slice(from).forEach((x, i) => {
        const item = /\]$/.test(x.key);
        const label = item ? '[' + x.label + ']' : x.label;
        h += (i && !item ? '/' : '') + '<button type="button" class="tr-cr" data-act="scope" data-scope="' + E(x.key) + '" title="Show only ' + E(x.label) + '">' + E(label) + '</button>';
      });
      return h + (e.many ? ' <span class="fl-run">r' + e.loop + '</span>' : '');
    }

    function chip(source: string, kind: string, cls?: string): string {
      return '<span class="fl-chip s-' + E(source || 'looprail') + (cls ? ' ' + cls : '') + '">' + E((source || 'looprail') + ' ' + kind) + '</span>';
    }

    // more is what a narrow table leaves out of a row, shown under it when
    // it is selected.
    function more(e: Episode): string {
      return (
        '<div class="fl-more"><span class="fl-mk">' +
        T.shape(e.kind, 18) +
        E(e.kind || '') +
        '</span><b>' +
        E(nameOf(e)) +
        '</b>' +
        '<span class="fl-mid">' +
        id(e, false) +
        '</span>' +
        (e.input ? '<span class="fl-min">' + looprail.json.value(e.given, { label: 'what ' + e.title + ' was given' }) + '</span>' : '') +
        '</div>'
      );
    }

    // line is one row of the table: its marks, its type and its text, with
    // the step's columns from the episode e.
    function line(e: Episode, o: Line): string {
      const when = real(o.at);
      return (
        '<div class="fl-r' +
        (o.cls ? ' ' + o.cls : '') +
        '" role="row"' +
        at(e) +
        (o.marks || '') +
        (o.title ? ' title="' + E(o.title) + '"' : '') +
        '>' +
        '<span class="fl-t" role="cell">' +
        (when ? E(F.timeOfDay(when)) : '') +
        '</span><span class="fl-ty" role="cell">' +
        o.type +
        '</span>' +
        '<span class="fl-k" role="cell">' +
        T.shape(e.kind, 18) +
        '</span><span class="fl-n" role="cell">' +
        E(nameOf(e)) +
        '</span>' +
        '<span class="fl-id" role="cell">' +
        id(e, false) +
        '</span><span class="fl-s" role="cell">' +
        id(e, true) +
        '</span>' +
        '<span class="fl-in" role="cell">' +
        (e.input ? looprail.json.value(e.given, { label: 'what ' + e.title + ' was given' }) : '') +
        '</span>' +
        '<span class="fl-x" role="cell"><span class="fl-xt">' +
        o.text +
        '</span>' +
        (o.tail ? ' <span class="tr-tail ' + o.tail.cls + '">' + E(o.tail.text) + '</span>' : '') +
        '</span>' +
        (o.open ? more(e) : '') +
        '</div>'
      );
    }

    function row(e: Episode, w: looprail.records.Row, sel: string | null): string {
      const tail = T.tail(w);
      let text = T.text(w).replace(/\s*\n\s*/g, ' ⏎ ');
      if (w.kind === 'thought' || w.kind === 'message') text = '"' + text.trim() + '"';
      return line(e, {
        at: w.began,
        type: chip(w.source, w.kind, w.failed ? 'is-bad' : ''),
        text: E(text),
        tail: tail.text ? tail : null,
        cls: (w.failed ? 'is-bad' : '') + (w.kind === 'thought' ? ' is-think' : ''),
        marks: ' data-id="' + E(w.id) + '"',
        title: w.type,
        open: sel === w.id,
      });
    }

    function gap(e: Episode, words: string, act?: string | null, cls?: string): string {
      return (
        '<div class="fl-gap' +
        (cls ? ' ' + cls : '') +
        '">' +
        words +
        (act ? ' <button type="button" class="tr-more" data-act="' + act + '" data-ep="' + E(e.id) + '">' + ACTS[act] + '</button>' : '') +
        ' <span class="fl-of">' +
        E(nameOf(e)) +
        (e.many ? ' r' + e.loop : '') +
        '</span></div>'
      );
    }

    // entries is every line of the table with when it happened and its rank
    // among lines of the same moment.
    function entries(model: looprail.trail.Model, selRow: string | null, selEp: string | null): Entry[] {
      const out: Entry[] = [];
      function put(t: string | null | undefined, rank: number, html: string): void {
        out.push({ t: time(t), rank, i: out.length, html });
      }
      model.list.forEach((e) => {
        const started = real(e.started) || real(e.finished);
        const finished = real(e.finished);
        const first = e.rows.length ? e.rows[0].began : started;
        const last = e.rows.length ? e.rows[e.rows.length - 1].began : started;
        const head = ' data-ep="' + E(e.id) + '"' + (e.record ? ' data-id="' + E(e.record) + '"' : '');
        if (!hide && real(e.started)) put(started, 0, line(e, { at: started, type: chip('looprail', 'step'), text: 'running', cls: 'is-step', marks: head, open: selEp === e.id }));
        if (!e.open) {
          put(
            started,
            1,
            line(e, {
              at: started,
              type: '<button type="button" class="tr-tw" data-act="fold" aria-expanded="false" aria-label="Open ' + E(e.title) + '">▸</button><span class="fl-chip is-fold">folded</span>',
              text: E(e.summary || L.says(e.state)),
              cls: 'is-folded st-' + E(e.state) + (e.old ? ' is-old' : ''),
              marks: hide ? head : '',
              title: 'Folded: open it to list its rows',
              open: hide && selEp === e.id,
            }),
          );
        } else {
          e.folds.forEach((g) => {
            const words = '<b>' + g.n + ' ' + E(g.words) + '</b>' + (g.calls !== null && g.eps ? ' (' + count(g.calls, 'call') + ')' : '');
            put(
              started,
              2,
              '<div class="fl-gap is-fold st-' +
                E(g.group === 'notrun' ? 'pending' : g.group) +
                '">' +
                (g.eps ? '<button type="button" class="tr-more" data-act="quiet" data-ep="' + E(e.id) + '">▸ ' + words + ' · show</button>' : words) +
                ' <span class="fl-of">' +
                E(nameOf(e)) +
                '</span></div>',
            );
          });
          if (e.refold)
            put(
              started,
              2,
              '<div class="fl-gap is-fold"><button type="button" class="tr-more" data-act="quiet" data-ep="' + E(e.id) + '">▴ fold ' + e.refold + ' again</button> <span class="fl-of">' + E(nameOf(e)) + '</span></div>',
            );
          if (e.more) put(started, 2, gap(e, count(e.more, 'more item') + ' not drawn.', 'more'));
          if (e.earlier || e.older) put(first, 3, gap(e, e.earlier ? count(e.earlier, 'earlier row') : 'Earlier rows are in the logs.', e.loading ? null : 'earlier'));
          if (e.starved) put(first, 3, gap(e, count(e.starved, e.rows.length ? 'more row' : 'row') + ' not drawn.', 'show'));
          e.rows.forEach((w) => {
            put(w.began, 4, row(e, w, selRow));
          });
          if (e.later) put(last, 5, gap(e, 'Later rows are in the logs.', e.loading ? null : 'later'));
          if (e.loading && !e.rows.length) put(started, 3, gap(e, 'Fetching its rows…'));
          else if (e.error) put(started, 3, gap(e, E(e.error), null, 'is-bad'));
        }
        const st = R.status(e.key, e.loop);
        if (!hide && finished && !e.live)
          put(
            finished,
            6,
            line(e, {
              at: finished,
              type: chip('looprail', 'step'),
              text: E(L.says(e.state) + (st && st.error ? ': ' + st.error : '')),
              cls: 'is-step',
              marks: e.record ? ' data-id="' + E(e.record) + '"' : '',
            }),
          );
        if (e.back) {
          put(
            finished,
            7,
            '<div class="fl-back"' +
              at(e) +
              ' data-back="' +
              E(e.id) +
              '~back">↩ ' +
              E(nameOf(e)) +
              (e.many ? ' r' + e.loop : '') +
              ' sent the run back to ' +
              E(e.back.to) +
              ' (' +
              e.back.n +
              (e.back.max !== null && e.back.max !== undefined ? ' of ' + e.back.max : '') +
              ')</div>',
          );
        }
      });
      return out.sort((a, b) => a.t - b.t || a.rank - b.rank || a.i - b.i);
    }

    // fit marks the table wide when the panel is: the panel, not the window,
    // is what its columns share.
    function fit(host: HTMLElement): void {
      const lp = host.closest('.lp') || host;
      const wide = lp.getBoundingClientRect().width >= WIDE;
      host.classList.toggle('is-wide', wide);
      if (watched !== lp && typeof ResizeObserver !== 'undefined') {
        watched = lp;
        new ResizeObserver(() => {
          const h = document.querySelector<HTMLElement>('.lp .tr-host.fl');
          if (h) fit(h);
        }).observe(lp);
      }
    }

    function skeleton(host: HTMLElement): void {
      host.classList.add('fl');
      looprail.markup.put(
        host,
        '<div class="fl-top"><div class="fl-bar"><label class="fl-steps"><input type="checkbox" data-fl="steps"> hide step events</label>' +
        '<span class="fl-hint">Drag the trail to 640 px or wider for every column.</span></div>' +
        '<div class="fl-r fl-hd" role="row"><span role="columnheader">time</span><span role="columnheader">type</span><span class="fl-k" role="columnheader">kind</span>' +
        '<span class="fl-n" role="columnheader">name</span><span class="fl-id" role="columnheader">step.id</span><span class="fl-s" role="columnheader">step</span>' +
        '<span class="fl-in" role="columnheader">inputs</span><span role="columnheader">text</span></div></div><div class="fl-rows" role="rowgroup"></div>',
      );
      host.setAttribute('role', 'table');
      host.setAttribute('aria-label', 'The rows of the run, oldest first');
    }

    T.view('flat', {
      label: 'flat',
      draw: (host, model) => {
        if (!host.classList.contains('fl')) skeleton(host);
        fit(host);
        const steps = host.querySelector<HTMLInputElement>('[data-fl="steps"]');
        if (steps) steps.checked = hide;
        const sel = T.selected();
        const selRow = sel && !sel.header ? sel.id : null;
        const selEp = sel && sel.header ? sel.key + '~' + sel.loop : null;
        const html =
          entries(model, selRow, selEp)
            .map((x) => x.html)
            .join('') || '<p class="tr-empty">' + (L.all().length ? 'No step has started yet.' : 'The run is starting.') + '</p>';
        const list = host.querySelector<HTMLElement>('.fl-rows');
        if (list && list.dataset.sig !== html) {
          looprail.markup.put(list, html);
          list.dataset.sig = html;
        }
      },
    });

    document.addEventListener('change', (e) => {
      const t = e.target as HTMLInputElement;
      if (!t.matches || !t.matches('.lp [data-fl="steps"]')) return;
      hide = t.checked;
      store(STEPS_KEY, hide ? '' : 'shown');
      T.repaint();
    });
    document.addEventListener('looprail-trail', (e) => {
      const d = e.detail as looprail.trail.Detail;
      if (d.view !== view) {
        view = d.view;
        store(VIEW_KEY, view);
      }
    });
    if (view === 'flat') T.show('flat');
  });
}
