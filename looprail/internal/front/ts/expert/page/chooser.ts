// The looprail chooser: in a folder's page, the looprail's name in the
// header opens a sheet that lists every looprail, with a search box. While
// searching, names that match come first, then descriptions that match,
// then looprails whose steps or briefs match.
namespace looprail.chooser {
  // An item is one looprail the chooser lists. text is what its steps say,
  // read the first time a search needs it.
  interface Item {
    id: string;
    name: string;
    sum: string;
    steps: string;
    by: string[];
    text: string | null;
  }

  window.LooprailKit.ready(() => {
    const found = document.getElementById('lrpick');
    if (!found || !window.LooprailKit) return;
    const sheet: HTMLElement = found;
    const E = window.LooprailKit.esc;
    const list = sheet.querySelector('.lrpick-list') as HTMLElement;
    const q = sheet.querySelector('.lrpick-q') as HTMLInputElement;
    let opener: HTMLElement | null = null;
    function txt(el: Element | null): string {
      return el ? (el.textContent ?? '').replace(/\s+/g, ' ').trim() : '';
    }

    // stepsText is what a looprail's steps say: their names, descriptions
    // and briefs, as the outline filter searches them.
    function stepsText(id: string): string {
      const view = Array.from(document.querySelectorAll<HTMLElement>('.view[data-view]')).filter((v) => v.dataset.view === id)[0];
      if (!view) return '';
      const parts = Array.from(view.querySelectorAll<HTMLElement>('.tree li[data-text]')).map((li) => li.dataset.text ?? '');
      view.querySelectorAll('.cards .brieftext').forEach((b) => {
        parts.push((b.textContent ?? '').toLowerCase());
      });
      return parts.join('\n');
    }

    const items: Item[] = Array.from(document.querySelectorAll('#index a.wf')).map((a) => {
      const by: string[] = [];
      const id = (a.getAttribute('href') ?? '').slice(1).split('~')[0];
      a.querySelectorAll('.wfrunby code').forEach((c) => {
        const t = txt(c);
        if (by.indexOf(t) < 0) by.push(t);
      });
      return { id, name: txt(a.querySelector('.wfname')), sum: txt(a.querySelector('.wfdesc')), steps: txt(a.querySelector('.counts .total')), by, text: null };
    });

    function rank(it: Item, f: string): number {
      const n = it.name.toLowerCase();
      if (n.indexOf(f) === 0) return 0;
      if (n.indexOf(f) > 0) return 1;
      if (it.sum.toLowerCase().indexOf(f) >= 0) return 2;
      if (it.text === null) it.text = stepsText(it.id);
      return it.text.indexOf(f) >= 0 ? 3 : -1;
    }

    function row(it: Item, here: boolean): string {
      return (
        '<a class="lrpick-row' +
        (here ? ' is-here' : '') +
        '" href="#' +
        encodeURIComponent(it.id) +
        '~line"' +
        (here ? ' aria-current="page"' : '') +
        '>' +
        '<span class="lrpick-l1"><span class="lrpick-name">' +
        E(it.name) +
        '</span>' +
        (here ? '<span class="lrpick-here">showing</span>' : '') +
        '<span class="lrpick-n">' +
        E(it.steps) +
        '</span></span>' +
        (it.sum ? '<span class="lrpick-sum">' + E(it.sum) + '</span>' : '') +
        (it.by.length ? '<span class="lrpick-by">Used by ' + it.by.map((b) => '<b>' + E(b) + '</b>').join(', ') + '</span>' : '') +
        '</a>'
      );
    }

    function show(): void {
      const f = q.value.trim().toLowerCase();
      const here = document.body.dataset.lr;
      let h: string;
      const rows = (a: Item[]): string => a.map((it) => row(it, it.id === here)).join('');
      if (f) {
        const hits = items
          .map((it) => ({ it, r: rank(it, f) }))
          .filter((x) => x.r >= 0)
          .sort((x, y) => x.r - y.r || x.it.name.localeCompare(y.it.name))
          .map((x) => x.it);
        h = hits.length ? rows(hits) : '<p class="lrpick-none">No looprail matches.</p>';
      } else {
        const top = items.filter((it) => !it.by.length);
        const used = items.filter((it) => it.by.length);
        h = '<a class="lrpick-row lrpick-home" href="#index">‹ All looprails, as cards</a>';
        if (top.length) h += '<h3>Top level</h3>' + rows(top);
        if (used.length) h += '<h3>Used inside other looprails</h3>' + rows(used);
      }
      list.innerHTML = h;
    }

    function open(from: HTMLElement | null): void {
      opener = from || null;
      q.value = '';
      show();
      sheet.hidden = false;
      list.scrollTop = 0;
      const here = list.querySelector('.is-here');
      if (here) here.scrollIntoView({ block: 'nearest' });
      if (window.matchMedia('(hover: hover) and (pointer: fine)').matches) q.focus();
      else (sheet.querySelector('.lrpick-x') as HTMLElement).focus({ preventScroll: true });
    }
    function close(back: boolean): void {
      if (sheet.hidden) return;
      sheet.hidden = true;
      if (back && opener) opener.focus({ preventScroll: true });
      opener = null;
    }

    document.addEventListener('click', (e) => {
      const t = e.target as HTMLElement;
      const o = t.closest<HTMLElement>('.lrpick-open');
      if (o) {
        e.preventDefault();
        open(o);
        return;
      }
      if (sheet.hidden) return;
      if (t.closest('.lrpick-x') || t.classList.contains('lrpick-scrim')) close(true);
      else if (t.closest('.lrpick-row')) close(false);
    });
    q.addEventListener('input', show);
    q.addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      const r = list.querySelector<HTMLElement>('.lrpick-row:not(.lrpick-home)');
      if (r) r.click();
    });
    document.addEventListener(
      'keydown',
      (e) => {
        if (e.key === 'Escape' && !sheet.hidden) {
          e.preventDefault();
          e.stopPropagation();
          close(true);
        }
      },
      true,
    );
    window.addEventListener('hashchange', () => {
      close(false);
    });
  });
}
