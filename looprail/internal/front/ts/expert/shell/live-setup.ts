// live-setup.js paints the run's slots on the Setup view's Limits table:
// each key's units in use and waiting, from the limits message. A key the
// table does not hold, or holds with another max_parallel, was set by the
// run's --limit, as a page that follows a run it did not start finds out.
// It also shows the home's kind limits, when the server names them.
namespace looprail.liveSetup {
  const L = window.looprailLive;

  function cell(tr: HTMLElement, cls: string, words: string): void {
    const td = tr.querySelector('td.' + cls);
    if (td && td.textContent !== words) td.textContent = words;
  }

  function addRow(body: HTMLTableSectionElement, key: string): HTMLTableRowElement {
    const tr = document.createElement('tr');
    tr.dataset.limit = key;
    // No max yet, so paint words the row's max and where it comes from.
    tr.dataset.max = '';
    const name = document.createElement('td');
    const code = document.createElement('code');
    code.textContent = key;
    name.append(code);
    tr.append(name);
    ['lmax', 'lsrc', 'luse', 'lwait'].forEach((cls) => {
      const td = document.createElement('td');
      td.className = cls;
      tr.append(td);
    });
    const after = Array.from(body.rows).find((r) => r.dataset.limit !== undefined && r.dataset.limit > key);
    body.insertBefore(tr, after || null);
    return tr;
  }

  // kindLimits shows the home's kind limits below the Limits of each Setup.
  function kindLimits(): void {
    const kinds = L.kinds() || {};
    const keys = Object.keys(kinds).sort();
    if (!keys.length) return;
    document.querySelectorAll('.setup').forEach((setup) => {
      if (setup.querySelector('.skinds')) return;
      const g = document.createElement('div');
      g.className = 'group skinds';
      g.innerHTML =
        '<h3>Kind limits of the home</h3><div class="stable"><table><thead><tr><th>Kind</th><th>At once, across every run in the home</th></tr></thead><tbody></tbody></table></div>';
      const body = g.querySelector('tbody');
      keys.forEach((k) => {
        const tr = document.createElement('tr');
        const name = document.createElement('td');
        const code = document.createElement('code');
        const max = document.createElement('td');
        code.textContent = k;
        max.textContent = String(kinds[k]);
        name.append(code);
        tr.append(name, max);
        if (body) body.append(tr);
      });
      setup.append(g);
    });
  }

  function paint(): void {
    kindLimits();
    const limits = L.limits() || {};
    document.querySelectorAll<HTMLTableSectionElement>('.setup table.limits tbody').forEach((body) => {
      Object.keys(limits).forEach((key) => {
        const tr = Array.from(body.rows).find((r) => r.dataset.limit === key) || addRow(body, key);
        const max = limits[key].max || 0;
        if (String(max) !== tr.dataset.max) {
          cell(tr, 'lmax', max ? String(max) : 'no cap');
          cell(tr, 'lsrc', max ? 'from --limit' : 'nothing sets it: no cap');
        }
      });
      Array.from(body.rows).forEach((tr) => {
        const l: LooprailLimitView = limits[tr.dataset.limit ?? ''] || {};
        cell(tr, 'luse', String(l.in_use || 0));
        cell(tr, 'lwait', String(l.waiting || 0));
        tr.classList.toggle('busy', (l.in_use || 0) > 0);
        tr.classList.toggle('waits', (l.waiting || 0) > 0);
      });
    });
  }

  if (L)
    L.onPaint((_paths, all) => {
      if (all) paint();
    });
}
