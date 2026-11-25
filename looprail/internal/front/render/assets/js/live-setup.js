// live-setup.js paints the run's slots on the Setup view's Limits table:
// each key's units in use and waiting, from the limits message. A key the
// table does not hold, or holds with another max_parallel, was set by the
// run's --limit, as a page that follows a run it did not start finds out.
// It also shows the home's kind limits, when the server names them.
(function () {
  'use strict';
  var L = window.looprailLive;
  if (!L) return;

  function cell(tr, cls, words) {
    var td = tr.querySelector('td.' + cls);
    if (td && td.textContent !== words) td.textContent = words;
  }

  function addRow(body, key) {
    var tr = document.createElement('tr');
    tr.dataset.limit = key;
    // No max yet, so paint words the row's max and where it comes from.
    tr.dataset.max = '';
    var name = document.createElement('td'), code = document.createElement('code');
    code.textContent = key;
    name.append(code);
    tr.append(name);
    ['lmax', 'lsrc', 'luse', 'lwait'].forEach(function (cls) {
      var td = document.createElement('td');
      td.className = cls;
      tr.append(td);
    });
    var after = Array.prototype.filter.call(body.children, function (r) { return r.dataset.limit > key; })[0];
    body.insertBefore(tr, after || null);
    return tr;
  }

  // kindLimits shows the home's kind limits below the Limits of each Setup.
  function kindLimits() {
    var kinds = L.kinds() || {}, keys = Object.keys(kinds).sort();
    if (!keys.length) return;
    document.querySelectorAll('.setup').forEach(function (setup) {
      if (setup.querySelector('.skinds')) return;
      var g = document.createElement('div'), E = window.LooprailKit.esc;
      g.className = 'group skinds';
      g.innerHTML = '<h3>Kind limits of the home</h3><div class="stable"><table><thead><tr><th>Kind</th><th>At once, across every run in the home</th></tr></thead><tbody>' +
        keys.map(function (k) { return '<tr><td><code>' + E(k) + '</code></td><td>' + E(kinds[k]) + '</td></tr>'; }).join('') + '</tbody></table></div>';
      setup.append(g);
    });
  }

  function paint() {
    kindLimits();
    var limits = L.limits() || {};
    document.querySelectorAll('.setup table.limits tbody').forEach(function (body) {
      Object.keys(limits).forEach(function (key) {
        var tr = Array.prototype.filter.call(body.children, function (r) { return r.dataset.limit === key; })[0] || addRow(body, key);
        var max = limits[key].max || 0;
        if (String(max) !== tr.dataset.max) {
          cell(tr, 'lmax', max ? String(max) : 'no cap');
          cell(tr, 'lsrc', max ? 'from --limit' : 'nothing sets it: no cap');
        }
      });
      Array.prototype.forEach.call(body.children, function (tr) {
        var l = limits[tr.dataset.limit] || {};
        cell(tr, 'luse', String(l.in_use || 0));
        cell(tr, 'lwait', String(l.waiting || 0));
        tr.classList.toggle('busy', (l.in_use || 0) > 0);
        tr.classList.toggle('waits', (l.waiting || 0) > 0);
      });
    });
  }

  L.onPaint(function (paths, all) { if (all) paint(); });
})();
