// live-trail-episodes is the Episodes view of the trail (live-trail):
// each episode a header that says once what ran, its shape, name, step id
// as crumbs, run, inputs, state and time, or its summary once it settled,
// with its rows under it as short lines, the time, the type, the text and
// how it ended, and the episodes inside it nested under it. The top three
// levels of headers stick. A for_each's quiet items fold into one line per
// group, a send-back is a divider after the run that sent it, and a failed
// output shows open, at most twelve lines. It draws only what the trail
// chose; the trail handles every data-act.
namespace looprail.trailEpisodes {
  type Episode = looprail.trail.Episode;

  looprail.kit.ready(() => {
    const T = looprail.trail;
    const L = looprail.live;
    const E = looprail.escape.esc;
    const F = looprail.format;
    const STICK = 3;
    const HEAD = 31;

    function count(n: number, one: string, many?: string): string {
      return n + ' ' + (n === 1 ? one : many || one + 's');
    }
    function at(e: Episode): string {
      return ' data-key="' + E(e.key) + '" data-loop="' + e.loop + '"';
    }
    // indent is the style that sets a line's depth.
    function indent(d: number): string {
      return ' style="--d:' + d + '"';
    }

    function chip(e: Episode, timed: boolean): string {
      let t = '';
      if (timed && e.started) t = '<span class="rl-time"' + (e.finished || !e.live ? '>' + E(F.elapsed(e.started, e.finished)) : ' data-started="' + E(e.started) + '">') + '</span>';
      const word = e.item && e.item.stopped ? 'stopped' : e.item && e.item.retries ? L.says(e.state) + ', try ' + (e.item.retries + 1) : L.says(e.state);
      return '<span class="rl-st st-' + E(e.state) + '"><span class="rl-stw">' + E(word) + '</span>' + t + '</span>';
    }

    // name is the crumbs above the episode, the nearest one only below the
    // top, then its own name, which never gives way to them.
    function name(e: Episode): string {
      const c = e.crumbs.slice(0, -1);
      let h = '';
      if (e.depth && c.length > 1)
        h +=
          '<button type="button" class="tr-cr" data-act="scope" data-scope="' +
          E(c[c.length - 2].key) +
          '" title="Show ' +
          E(
            c
              .slice(0, -1)
              .map((x) => x.label)
              .join(' ▸ '),
          ) +
          '">…</button><span class="tr-sep">▸</span>';
      (e.depth ? c.slice(-1) : c).forEach((x) => {
        h += '<button type="button" class="tr-cr" data-act="scope" data-scope="' + E(x.key) + '" title="Show only ' + E(x.label) + '">' + E(x.label) + '</button><span class="tr-sep">▸</span>';
      });
      return (h ? '<span class="tr-crumbs">' + h + '</span>' : '') + '<b class="tr-name">' + E(e.title) + '</b>';
    }

    function header(e: Episode): string {
      const d = e.depth;
      const style = d < STICK ? 'top:' + d * HEAD + 'px;z-index:' + (20 - d) + ';' : 'position:relative;';
      const tw =
        !e.open || e.kids.length || e.rows.length || e.older || e.earlier || e.forEach || e.loading
          ? '<button type="button" class="tr-tw" data-act="fold" aria-expanded="' + e.open + '" aria-label="' + (e.open ? 'Fold' : 'Open') + ' ' + E(e.title) + '">' + (e.open ? '▾' : '▸') + '</button>'
          : '<span class="tr-tw"></span>';
      let said =
        (e.input ? '<span class="tr-in">' + looprail.json.value(e.given, { label: 'what ' + e.title + ' was given', press: true }) + '</span>' : '') +
        (e.summary ? '<span class="tr-sum" title="' + E(e.summary) + '">' + E(e.summary) + '</span>' : '');
      if (!said) said = '<span class="tr-in"></span>';
      return (
        '<div class="tr-h st-' +
        E(e.state) +
        (e.old ? ' is-old' : '') +
        (e.item && e.item.stopped ? ' is-stopped' : '') +
        (e.summary ? ' is-settled' : '') +
        '"' +
        at(e) +
        ' data-ep="' +
        E(e.id) +
        '"' +
        (e.record ? ' data-id="' + E(e.record) + '"' : '') +
        ' style="--d:' +
        d +
        ';' +
        style +
        '" title="' +
        E(e.crumbs.map((x) => x.label).join(' ▸ ') + (e.many ? ', run ' + e.loop : '') + (e.old ? ': an earlier run, click to show it on the Line' : '')) +
        '">' +
        tw +
        T.shape(e.kind, 20) +
        name(e) +
        (e.many ? '<span class="tr-run">run ' + e.loop + '</span>' : '') +
        said +
        chip(e, !e.summary) +
        '</div>'
      );
    }

    function row(e: Episode, w: looprail.records.Row, d: number): string {
      const t = T.tail(w);
      const tag = T.tag(w);
      let cls = 'tr-r' + (w.failed ? ' is-bad' : '') + (w.kind === 'thought' ? ' is-think' : '');
      let x: string;
      const head = ' data-id="' + E(w.id) + '"' + at(e) + indent(d) + ' title="' + E(w.type) + '"';
      if (w.kind === 'output') {
        const all = T.whole(w.id);
        const out = w.lines || [];
        const lines = all ? out : out.slice(0, T.lines);
        return (
          '<div class="' +
          cls +
          '"' +
          head +
          '><span class="tr-t">' +
          E(F.timeOfDay(w.began)) +
          '</span><span class="lv-tag t-out">out</span><span class="tr-x">' +
          E(T.text(w)) +
          '</span><span class="tr-tail bad">✗</span>' +
          '<pre class="tr-pre">' +
          E(lines.join('\n')) +
          '</pre>' +
          (out.length > T.lines ? '<button type="button" class="tr-more" data-act="all" data-row="' + E(w.id) + '">' + (all ? 'show ' + T.lines : 'show all ' + out.length) + '</button>' : '') +
          '</div>'
        );
      }
      if (w.kind === 'thought' || w.kind === 'message') {
        const open = T.expanded(w.id);
        cls += open ? ' is-open' : '';
        x =
          '<button type="button" class="tr-op" data-act="expand" data-row="' +
          E(w.id) +
          '" aria-expanded="' +
          open +
          '" aria-label="' +
          (open ? 'Fold' : 'Open') +
          ' the ' +
          E(w.kind) +
          '">' +
          (open ? '▾' : '▸') +
          '</button>' +
          (open ? looprail.markdown.container(w.text).outerHTML : E('"' + w.text.trim().replace(/\s+/g, ' ') + '"'));
      } else x = E(w.text.replace(/\n/g, ' ⏎ '));
      return (
        '<div class="' +
        cls +
        '"' +
        head +
        '><span class="tr-t">' +
        E(F.timeOfDay(w.began)) +
        '</span><span class="lv-tag t-' +
        E(tag === '$' ? 'sh' : tag) +
        '">' +
        E(tag) +
        '</span>' +
        '<span class="tr-x">' +
        x +
        '</span><span class="tr-tail ' +
        t.cls +
        '">' +
        E(t.text) +
        '</span></div>'
      );
    }

    const ACTS: Record<string, string> = { earlier: 'earlier rows', later: 'later rows', show: 'show', more: 'show', quiet: 'show' };

    function line(cls: string, d: number, inner: string, ep?: Episode, act?: string | null): string {
      return (
        '<div class="' +
        cls +
        '"' +
        indent(d) +
        '>' +
        inner +
        (act && ep ? ' <button type="button" class="tr-more" data-act="' + act + '" data-ep="' + E(ep.id) + '">' + (ACTS[act] || act) + '</button>' : '') +
        '</div>'
      );
    }

    function rows(e: Episode): string {
      const d = e.depth + 1;
      let h = '';
      if (e.earlier || e.older) h += line('tr-gap', d, e.earlier ? count(e.earlier, 'earlier row') : 'Earlier rows are in the logs.', e, e.loading ? null : 'earlier');
      if (e.starved && !e.rows.length) h += line('tr-gap', d, count(e.starved, 'row') + ' not drawn.', e, 'show');
      else if (e.starved) h += line('tr-gap', d, count(e.starved, 'more row') + ' not drawn.', e, 'show');
      e.rows.forEach((w) => {
        h += row(e, w, d);
      });
      if (e.later) h += line('tr-gap', d, 'Later rows are in the logs.', e, e.loading ? null : 'later');
      if (e.loading && !e.rows.length) h += line('tr-gap', d, 'Fetching its rows…');
      else if (e.error) h += line('tr-gap is-bad', d, E(e.error));
      else if (!e.rows.length && !e.older && !e.earlier && !e.kids.length && !e.forEach && e.kind !== 'looprail') h += line('tr-gap', d, e.live ? 'No rows yet.' : 'It wrote no rows.');
      return h;
    }

    function folds(e: Episode): string {
      const d = e.depth + 1;
      let h = '';
      e.folds.forEach((g) => {
        const words = '<b>' + g.n + ' ' + E(g.words) + '</b>' + (g.calls !== null && g.eps ? ' (' + count(g.calls, 'call') + ')' : '');
        h +=
          '<div class="tr-fold st-' +
          E(g.group === 'notrun' ? 'pending' : g.group) +
          '"' +
          indent(d) +
          '>' +
          (g.eps ? '<button type="button" class="tr-more" data-act="quiet" data-ep="' + E(e.id) + '">▸ ' + words + ' · show</button>' : words) +
          '</div>';
      });
      if (e.refold) h += '<div class="tr-fold"' + indent(d) + '><button type="button" class="tr-more" data-act="quiet" data-ep="' + E(e.id) + '">▴ fold ' + e.refold + ' again</button></div>';
      return h;
    }

    function episode(e: Episode): string {
      let h = '<section class="tr-ep' + (e.open ? ' is-open' : '') + '">' + header(e);
      if (e.open) {
        const kids = folds(e) + (e.more ? line('tr-gap', e.depth + 1, count(e.more, 'more item') + ' not drawn.', e, 'more') : '') + e.shown.map(episode).join('');
        h += e.forEach ? kids + rows(e) : rows(e) + kids;
      }
      h += '</section>';
      if (e.back) {
        h +=
          '<div class="tr-back" data-key="' +
          E(e.key) +
          '" data-loop="' +
          e.loop +
          '" data-back="' +
          E(e.id) +
          '~back"' +
          indent(e.depth) +
          '>↩ sent back to ' +
          E(e.back.to) +
          ' (' +
          e.back.n +
          (e.back.max !== null && e.back.max !== undefined ? ' of ' + e.back.max : '') +
          ') · the next run is a new episode</div>';
      }
      return h;
    }

    T.view('episodes', {
      label: 'episodes',
      draw: (host, model) => {
        host.classList.add('tr-eps');
        const html = model.roots.map(episode).join('') || '<p class="tr-empty">' + (L.all().length ? 'No step has started yet.' : 'The run is starting.') + '</p>';
        if (host.dataset.sig !== html) {
          host.innerHTML = html;
          host.dataset.sig = html;
        }
      },
    });
  });
}
