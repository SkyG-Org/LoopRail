// live-setup.js paints the run's slots on the Setup view's Limits table:
// each key's units in use and waiting, from the limits message. A key the
// table does not hold, or holds with another max_parallel, was set by the
// run's --limit, as a page that follows a run it did not start finds out.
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
    tr.dataset.max = '0';
    var name = document.createElement('td'), code = document.createElement('code');
    code.textContent = key;
    name.append(code);
    tr.append(name);
    ['lmax', 'lsrc', '', 'luse', 'lwait'].forEach(function (cls) {
      var td = document.createElement('td');
      if (cls) td.className = cls;
      tr.append(td);
    });
    tr.children[3].innerHTML = '<span class="note">none</span>';
    var after = Array.prototype.filter.call(body.children, function (r) { return r.dataset.limit > key; })[0];
    body.insertBefore(tr, after || null);
    return tr;
  }

  function paint() {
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
