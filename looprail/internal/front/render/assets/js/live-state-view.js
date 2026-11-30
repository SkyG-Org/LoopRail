// live-state-view.js draws the State view of the live page, which the
// header's State link opens (page.js routes #<view>~state~<key> to it). The
// link shows only when the looprail, or one it runs, declares [state], and
// counts the changes the run made to it. The view (.stview) holds, on the
// left, Runs with state: the run, each run of a looprail step under the run
// it ran in, and each for_each item by its label, the runs of one step
// under one line that says how many; and on the right, for the run chosen,
// its path, what declares its state and what it hands back, a picker of
// the runs of its step when it ran more than once, and a table of its
// entries in file order: each with its type, description, the steps seen
// writing it and those that reference it, its value now drawn by its type,
// and its changes, with History, which opens the default and every change
// under the row, and Show on the line, which asks for its trace. A value
// updates as its change arrives and its row flashes once. Everything it
// shows comes from window.looprailState, read only once the page started,
// for live-state.js is carried after this file. A page looprail render
// wrote carries it too, under its header, for a looprail that keeps state:
// every run there is one that changed none of it.
(function () {
  'use strict';
  var L = window.looprailLive || window.looprailStateFile, K = window.LooprailKit;
  if (!L || !K) return;
  var NS = 'http://www.w3.org/2000/svg';
  // FLASH is how long a changed row stays lit, in milliseconds.
  var FLASH = 1600;
  var view = null, side = null, list = null, main = null, head = null, body = null;
  var due = false, lineSig = '', headSig = '';
  // rows are the drawn rows of the run shown, by entry: { sig, els }.
  var rows = new Map(), rowsOf = null;
  // opened are the histories open and lists the lists open, by key|entry;
  // stories the histories read, by key|entry: { n, res }.
  var opened = new Set(), lists = new Set(), stories = new Map();
  // seen are the values each run held when last heard, by key, and lit the
  // entries of a run whose row flashes on the next paint, as key|entry.
  var seen = new Map(), lit = new Set(), aim = null;

  function S() { return window.looprailState; }
  function given(x) { return x !== undefined && x !== null; }

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (given(words)) e.textContent = words;
    return e;
  }
  function code(words) { return el('code', '', words); }
  function button(cls, words, focus) {
    var b = el('button', 'btn ' + cls, words);
    b.type = 'button';
    b.dataset.focus = focus;
    return b;
  }
  function plural(n, one, many) { return n + ' ' + (n === 1 ? one : many || one + 's'); }
  function local(path) { var s = String(path || ''); return s.slice(s.lastIndexOf('/') + 1); }
  function base(file) { return String(file || '').replace(/^.*[\\/]/, ''); }
  // codes puts names in into as code, as a, b and c.
  function codes(into, names) {
    names.forEach(function (n, i) {
      if (i) into.append(i === names.length - 1 ? ' and ' : ', ');
      into.append(code(n));
    });
    return into;
  }

  // ---- what the list shows ----

  // lines folds the tree of the runs into the lines of the list: the runs
  // of one looprail step, of one item, under the same line, oldest first,
  // each line before the lines of the runs under it.
  function lines(nodes, depth, out, up) {
    var byId = new Map(), here = [];
    nodes.forEach(function (n) {
      var id = (up ? up + '>' : '') + n.path + '|' + (given(n.item) ? n.item : '');
      var g = byId.get(id);
      if (!g) { g = { id: id, runs: [], depth: depth, changes: 0 }; byId.set(id, g); here.push(g); }
      g.runs.push(n);
      g.changes += n.changes || 0;
    });
    here.forEach(function (g) {
      out.push(g);
      lines([].concat.apply([], g.runs.map(function (n) { return n.children; })), depth + 1, out, g.id);
    });
    return out;
  }

  // find is the node of the run key in tree, or null.
  function find(tree, key) {
    var found = null;
    (function walk(list) { list.forEach(function (n) { if (n.key === key) found = n; else if (!found) walk(n.children); }); })(tree);
    return found;
  }

  function lineOf(all, node) { return all.filter(function (g) { return g.runs.indexOf(node) >= 0; })[0] || null; }

  // ---- the times a change shows ----

  function pad(n) { return (n < 10 ? '0' : '') + n; }
  function clock(at) {
    var d = new Date(at);
    return isNaN(d.getTime()) ? '' : pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
  }
  // began is when the run's first step started, or null.
  function began() {
    var from = Infinity;
    L.all().forEach(function (v) {
      [v].concat(v.attempts || []).forEach(function (r) { var t = Date.parse(r.started); if (t < from) from = t; });
    });
    return from === Infinity ? null : from;
  }
  function when(at, from) {
    var t = el('time', 'stv-when');
    t.dateTime = at || '';
    t.append(el('span', 'stv-clock', clock(at)));
    if (from !== null && given(at)) t.append(' ', el('span', 'stv-since', '+' + L.elapsed(from, at)));
    return t;
  }

  // itemOf names item i of a run of the step a change names, by its label.
  function itemOf(step, loop, i) {
    var v = L.step(step), raw = null, M = window.looprailItems;
    if (v) {
      var runs = (v.attempts || []).filter(function (a) { return a.loop === loop; });
      if (!v.loops || v.loops === loop) runs.unshift(v);
      runs.concat([v]).some(function (r) {
        if (r.labels && given(r.labels[i])) raw = r.labels[i];
        else (r.items || []).forEach(function (it) { if (it.index === i && it.label) raw = it.label; });
        return raw !== null;
      });
    }
    return M && M.label ? M.label(raw, i) : raw === null ? 'item ' + i : raw;
  }

  // who is the step a change names, with its run when it ran more than
  // once and its item.
  function who(c) {
    var out = el('span', 'stv-who');
    out.append(code(local(c.step)));
    if (c.loop > 1) out.append(' ', el('span', 'stv-tag', 'run ' + c.loop));
    if (given(c.item)) {
      var t = el('span', 'stv-tag', itemOf(c.step, c.loop || 1, c.item));
      t.title = 'item ' + c.item;
      out.append(' ', t);
    }
    return out;
  }

  // ---- a value ----

  function cell(v) { return !given(v) ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v); }
  function oneLine(v) {
    return v && typeof v === 'object' && !Array.isArray(v) ? Object.keys(v).map(function (k) { return cell(v[k]); }).join(' · ') : cell(v);
  }

  // listed is a list's entries: a table of the properties its items' schema
  // names, as the design carries it, or JSON when it names none.
  function listed(v, decl) {
    var fields = decl ? K.schema.columns(decl.schema) : [], keys = fields.map(function (f) { return f.name; });
    if (!keys.length) return el('pre', 'stv-json', JSON.stringify(v, null, 2));
    var t = el('table', 'stv-items'), hr = el('tr');
    fields.forEach(function (f) {
      var th = el('th', '', f.name);
      th.scope = 'col';
      th.title = f.words + (f.description ? ': ' + f.description : '');
      hr.append(th);
    });
    var tb = el('tbody');
    v.forEach(function (it) {
      var tr = el('tr');
      keys.forEach(function (k) { tr.append(el('td', '', cell(it && typeof it === 'object' ? it[k] : k === keys[0] ? it : ''))); });
      tb.append(tr);
    });
    var th = el('thead');
    th.append(hr);
    t.append(th, tb);
    return t;
  }

  // spark is the step line of a number's values, oldest first.
  function spark(nums) {
    if (nums.length < 2) return null;
    var max = Math.max.apply(null, nums), min = Math.min.apply(null, nums), w = 64, h = 18, dx = w / (nums.length - 1);
    var y = function (n) { return (max === min ? h / 2 : h - 2 - (n - min) / (max - min) * (h - 4)).toFixed(1); };
    var d = 'M0 ' + y(nums[0]);
    nums.forEach(function (n, i) { if (i) d += 'H' + (i * dx).toFixed(1) + 'V' + y(n); });
    var svg = document.createElementNS(NS, 'svg'), p = document.createElementNS(NS, 'path');
    svg.setAttribute('class', 'stv-spark');
    svg.setAttribute('viewBox', '0 0 ' + w + ' ' + h);
    svg.setAttribute('width', String(w));
    svg.setAttribute('height', String(h));
    svg.setAttribute('aria-hidden', 'true');
    p.setAttribute('d', d);
    svg.append(p);
    return svg;
  }

  function valueOf(id, v, decl, story) {
    var s = S(), box = el('div', 'stv-value');
    if (K.schema.only(decl.schema, 'array') && Array.isArray(v) && v.length) {
      var d = /** @type {HTMLDetailsElement} */ (el('details', 'stv-list'));
      var sum = el('summary', '');
      sum.dataset.focus = 'list|' + id;
      sum.append(s.value(v, decl));
      d.append(sum, listed(v, decl));
      d.open = lists.has(id);
      d.addEventListener('toggle', function () { if (d.open) lists.add(id); else lists.delete(id); });
      box.append(d);
      return box;
    }
    box.append(s.value(v, decl));
    if (K.schema.numeric(decl.schema) && story && story.res && story.res.status === 200) {
      var line = spark([story.res.start].concat(story.res.changes.map(function (c) { return c.after; })).filter(function (n) { return typeof n === 'number'; }));
      if (line) box.append(line);
    }
    return box;
  }

  // ---- an entry ----

  // story is the history of an entry of a run, read again once it changed
  // since: null while it is read.
  function story(key, name, n) {
    var id = key + '|' + name, had = stories.get(id);
    if (had && had.n === n) return had;
    var got = { n: n, res: null };
    stories.set(id, got);
    S().history(key, name).then(function (res) {
      if (stories.get(id) !== got) return;
      got.res = res;
      later();
    });
    return got;
  }

  function touchList(t) {
    var refs = t.refs.map(local), file = t.file.map(local).filter(function (n) { return refs.indexOf(n) < 0; });
    return { wrote: t.wrote.map(local), refs: refs, file: file, back: t.back, takes: t.takes.map(local) };
  }

  function touchRows(name, t) {
    var dl = el('dl', 'stv-touch'), any = false;
    function row(term, fill) { var dd = el('dd'); fill(dd); dl.append(el('dt', '', term), dd); any = true; }
    if (t.wrote.length) row('Written by', function (dd) { codes(dd, t.wrote); });
    if (t.refs.length || t.file.length) {
      row('Referenced by', function (dd) {
        codes(dd, t.refs);
        t.file.forEach(function (n, i) {
          if (t.refs.length || i) dd.append(i === t.file.length - 1 ? ' and ' : ', ');
          var f = el('span', 'stv-file');
          f.title = 'Reads the whole state through $LOOPRAIL_STATE, ' + name + ' with it';
          f.append(code(n), ' (the whole state file)');
          dd.append(f);
        });
      });
    }
    if (t.back.length) {
      row('Handed back as', function (dd) {
        codes(dd, t.back.map(function (o) { return 'outputs.' + o; }));
        if (t.takes.length) { dd.append(', taken by '); codes(dd, t.takes); }
      });
    }
    return any ? dl : null;
  }

  function changeWords(c, decl) {
    var s = S(), out = el('div', 'stv-diff');
    if (Array.isArray(c.after)) {
      var was = Array.isArray(c.before) ? c.before : [], now = c.after;
      var a = was.map(function (x) { return JSON.stringify(x); }), b = now.map(function (x) { return JSON.stringify(x); });
      out.append(el('span', 'stv-arrow', s.words(was, decl) + ' → ' + s.words(now, decl)));
      was.forEach(function (x, i) { if (b.indexOf(a[i]) < 0) out.append(el('span', 'stv-del', '− ' + oneLine(x))); });
      now.forEach(function (x, i) { if (a.indexOf(b[i]) < 0) out.append(el('span', 'stv-add', '+ ' + oneLine(x))); });
      return out;
    }
    var arrow = el('span', 'stv-arrow');
    arrow.append(code(s.words(c.before, decl)), ' → ', code(s.words(c.after, decl)));
    out.append(arrow);
    return out;
  }

  function history(id, decl, got, from) {
    var tr = el('tr', 'stv-hist'), td = el('td');
    tr.id = 'stv-h-' + id.replace(/[^A-Za-z0-9_-]/g, '_');
    td.colSpan = 3;
    tr.append(td);
    if (!got.res) { td.append(el('p', 'stv-wait', 'Reading the history…')); return tr; }
    if (got.res.status !== 200) { td.append(el('p', 'stv-err', got.res.error || 'Could not read the history.')); return tr; }
    var t = el('table', 'stv-story'), hr = el('tr'), tb = el('tbody');
    t.setAttribute('aria-label', 'The history of ' + decl.name);
    ['When', 'Step', 'Did', 'Change'].forEach(function (h) { var th = el('th', '', h); th.scope = 'col'; hr.append(th); });
    var start = el('tr', 'stv-start'), sv = el('td');
    sv.append(code(S().words(got.res.start, decl)));
    start.append(el('td', '', 'start'), el('td'), el('td', '', 'default'), sv);
    tb.append(start);
    got.res.changes.forEach(function (c) {
      var r = el('tr', 'stv-change'), w = el('td'), st = el('td'), op = el('td'), ch = el('td');
      w.append(when(c.at, from));
      st.append(who(c));
      op.append(el('span', 'stv-op stv-op-' + c.op, c.op));
      ch.append(changeWords(c, decl));
      r.append(w, st, op, ch);
      tb.append(r);
    });
    var th = el('thead');
    th.append(hr);
    t.append(th, tb);
    td.append(t);
    if (!got.res.changes.length) td.append(el('p', 'stv-never', 'No step changed it.'));
    return tr;
  }

  // entryRows are the row of an entry of the run key, and its history
  // when it is open.
  function entryRows(node, decl, values, from) {
    var key = node.key, name = decl.name, id = key + '|' + name, v = node.view, e = v && v.entries ? v.entries[name] : null;
    var n = e ? e.changes || 0 : 0, open = opened.has(id), t = touchList(S().touches(key, name));
    var num = K.schema.numeric(decl.schema);
    var got = open || (num && n) ? story(key, name, n) : null;
    var sig = JSON.stringify([values[name], n, e && e.last, open, lists.has(id), got && got.res ? got.res.changes.length + ':' + got.res.status : got ? 'wait' : '', t]);
    var had = rows.get(name);
    if (had && had.sig === sig) return had.els;

    var tr = el('tr', 'stv-row');
    tr.dataset.entry = name;
    tr.dataset.run = key;
    var who1 = el('td', 'stv-entry'), nm = el('p', 'stv-nm');
    nm.append(code(name), el('span', 'pill stv-type', K.schema.typeWord(decl.schema)));
    if (!n) {
      var tag = el('span', 'stv-default', 'default');
      tag.title = 'No step changed it: it holds the value the run started with';
      nm.append(tag);
    }
    who1.append(nm);
    if (decl.description) who1.append(el('p', 'stv-ds', decl.description));
    var touch = touchRows(name, t);
    if (touch) who1.append(touch);

    var val = el('td', 'stv-val');
    val.append(valueOf(id, values[name], decl, got));

    var chg = el('td', 'stv-chg');
    if (n) {
      chg.append(el('p', 'stv-count', plural(n, 'change')));
      if (e.last) {
        var last = el('p', 'stv-last');
        last.append('last by ', who(e.last), ' at ', when(e.last.at, null));
        chg.append(last);
      }
    } else chg.append(el('p', 'stv-never', 'Never changed'));
    var acts = el('p', 'stv-acts'), hb = button('stv-histbtn', open ? 'Hide history' : 'History', 'history|' + name);
    hb.dataset.act = 'history';
    hb.setAttribute('aria-expanded', String(open));
    hb.title = 'The default and every change of ' + name + ', oldest first';
    var lb = button('stv-trace', 'Show on the line', 'trace|' + name);
    lb.dataset.act = 'trace';
    lb.title = 'Trace ' + name + ' on the Line: the steps that write, read and hand it back';
    acts.append(hb, lb);
    chg.append(acts);
    tr.append(who1, val, chg);

    var els = [tr];
    if (open) {
      var h = history(id, decl, got, from);
      hb.setAttribute('aria-controls', h.id);
      els.push(h);
    }
    rows.set(name, { sig: sig, els: els });
    return els;
  }

  // ---- the parts of the view ----

  function build() {
    var at = document.getElementById('requests') || document.querySelector('body > header.top');
    if (!at) return;
    view = el('section', 'stview');
    view.dataset.el = 'state-view';
    view.setAttribute('aria-label', 'The state of the run and of each looprail it runs');
    view.hidden = true;
    side = el('nav', 'stv-side');
    side.setAttribute('aria-label', 'Runs with state');
    list = el('ul', 'stv-lines');
    side.append(el('h2', 'stv-sub', 'Runs with state'), list,
      el('p', 'stv-foot', 'Every looprail keeps a state of its own. A looprail a step runs reads none of its parent\'s, and hands values back only through its [outputs].'));
    main = el('div', 'stv-main');
    head = el('div', 'stv-head');
    var t = el('table', 'stv-tab'), th = el('thead'), hr = el('tr');
    ['Entry', 'Value now', 'Changes'].forEach(function (h) { var c = el('th', '', h); c.scope = 'col'; hr.append(c); });
    th.append(hr);
    body = el('tbody');
    t.append(th, body);
    main.append(head, t);
    view.append(side, main);
    at.after(view);
    view.addEventListener('click', clicked);
  }

  function clicked(e) {
    var b = /** @type {HTMLElement} */ (e.target).closest('button');
    if (!b || !view.contains(b)) return;
    var s = S();
    if (b.dataset.key !== undefined) { s.open(b.dataset.key); return; }
    var row = /** @type {HTMLElement} */ (b.closest('.stv-row'));
    if (!row) return;
    var at = row.dataset.run || '', name = row.dataset.entry, id = at + '|' + name;
    if (b.dataset.act === 'history') {
      if (opened.has(id)) opened.delete(id); else opened.add(id);
      paint();
    } else if (b.dataset.act === 'trace') {
      s.trace(at, name);
      location.hash = '#' + s.here() + '~line';
    }
  }

  // count puts how many changes the run made in the State link.
  function count() {
    var n = 0;
    S().views().forEach(function (v) { n += v.changes || 0; });
    document.querySelectorAll('.modes .stmode').forEach(function (a) {
      var c = a.querySelector('.stcount');
      if (c && c.textContent !== String(n)) c.textContent = String(n);
      a.setAttribute('aria-label', 'State, ' + plural(n, 'change'));
    });
  }

  // shown is the node of the run the view shows, null while it is shut.
  var shown = null;

  // focusOf and refocus keep the focus on the same control across a paint
  // that draws it anew.
  function focusOf() {
    var a = document.activeElement;
    return a && view.contains(a) ? /** @type {HTMLElement} */ (a).dataset.focus || null : null;
  }
  function refocus(f) {
    if (!f || (document.activeElement && view.contains(document.activeElement) && document.activeElement !== document.body)) return;
    var to = /** @type {HTMLElement} */ (view.querySelector('[data-focus="' + f.replace(/["\\]/g, '\\$&') + '"]'));
    if (to) to.focus({ preventScroll: true });
  }

  function paintLines(all, node) {
    var cur = lineOf(all, node);
    var sig = JSON.stringify(all.map(function (g) {
      var n = g.runs[g.runs.length - 1];
      return [g.id, g.depth, n.name, n.file, g.changes, g.runs.length, g === cur, n.key];
    }));
    if (sig === lineSig) return;
    lineSig = sig;
    list.replaceChildren.apply(list, all.map(function (g) {
      var on = g === cur, n = on ? node : g.runs[g.runs.length - 1], li = el('li');
      var b = el('button', 'stv-line' + (on ? ' is-on' : ''));
      b.type = 'button';
      b.dataset.key = n.key;
      b.dataset.focus = 'line|' + g.id;
      b.style.setProperty('--depth', String(g.depth));
      if (on) b.setAttribute('aria-current', 'true');
      var nm = el('span', 'stv-line-n');
      var ic = el('span', 'stv-ic k-looprail');
      ic.innerHTML = K.icon('looprail');
      ic.setAttribute('aria-hidden', 'true');
      nm.append(ic, el('span', '', n.name));
      var says = [base(n.file), plural(g.changes, 'change')];
      if (g.runs.length > 1) says.push(plural(g.runs.length, 'run'));
      b.append(nm, el('span', 'stv-line-s', says.join(' · ')));
      b.title = n.file;
      li.append(b);
      return li;
    }));
  }

  function chain(node) {
    var out = [];
    for (var n = node; n; n = n.parent) out.unshift(n);
    return out;
  }

  function paintHead(node, line) {
    var s = S(), dc = s.declared(node.key) || { state: [], outputs: {}, path: '' };
    var outs = Object.keys(dc.outputs || {}), runs = line ? line.runs : [node];
    var sig = JSON.stringify([node.key, chain(node).map(function (n) { return n.name; }), node.file, outs, runs.map(function (n) { return n.key; })]);
    if (sig === headSig) return;
    headSig = sig;
    var crumb = el('p', 'stv-crumb');
    crumb.setAttribute('aria-label', 'Where this run is');
    chain(node).forEach(function (n, i) {
      if (i) { var sep = el('span', 'stv-sep', '›'); sep.setAttribute('aria-hidden', 'true'); crumb.append(' ', sep, ' '); }
      crumb.append(el('span', '', n.name));
    });
    var h2 = el('h2', 'stv-title');
    h2.append('State of ', code(node.name));
    var lead = el('p', 'stv-lead');
    var file = code(base(node.file || dc.path));
    file.title = node.file || dc.path || '';
    lead.append('Declared by ', file);
    if (!node.key) lead.append(', it is kept for the whole run.');
    else {
      lead.append(': this run has its own copy, reads none of ' + (node.parent ? node.parent.name : 'the run') + '\'s, and ');
      if (outs.length) {
        lead.append('hands back ');
        codes(lead, outs);
        lead.append(' through its [outputs].');
      } else lead.append('hands none of it back.');
    }
    var parts = [crumb, h2, lead];
    if (runs.length > 1) {
      var pick = el('div', 'stv-pick');
      pick.setAttribute('role', 'group');
      pick.setAttribute('aria-label', 'The runs of ' + node.step);
      var say = el('p', 'stv-pick-s');
      say.append('The step ', code(node.step), ' ran ' + runs.length + ' times, and each run started from the defaults:');
      pick.append(say);
      runs.forEach(function (n, i) {
        var b = button('stv-run' + (n === node ? ' primary' : ''), 'run ' + (i + 1), 'run|' + i);
        b.dataset.key = n.key;
        b.setAttribute('aria-pressed', String(n === node));
        b.title = plural(n.changes || 0, 'change') + ' in this run';
        pick.append(b);
      });
      parts.push(pick);
    }
    head.replaceChildren.apply(head, parts);
  }

  function paintRows(node) {
    var s = S(), dc = s.declared(node.key);
    // A folder's page looprail render wrote shows the state of each of its
    // looprails, so a run is its key in the file that declares it.
    var of = node.file + '\n' + node.key;
    if (rowsOf !== of) { rows.clear(); rowsOf = of; }
    var values = s.values(node.key), from = began(), out = [];
    (dc ? dc.state : []).forEach(function (decl) { out = out.concat(entryRows(node, decl, values, from)); });
    var same = out.length === body.children.length && out.every(function (e, i) { return body.children[i] === e; });
    if (!same) body.replaceChildren.apply(body, out);
  }

  // flash lights the rows of the run shown whose value changed, once.
  function flash(node) {
    lit.forEach(function (id) {
      var i = id.lastIndexOf('|');
      if (id.slice(0, i) !== node.key) return;
      lit.delete(id);
      var had = rows.get(id.slice(i + 1));
      if (!had) return;
      var tr = had.els[0];
      tr.classList.remove('is-flash');
      void tr.offsetWidth;
      tr.classList.add('is-flash');
      setTimeout(function () { tr.classList.remove('is-flash'); }, FLASH);
    });
  }

  function paint() {
    due = false;
    var s = S();
    if (!view || !s) return;
    if (!s.any()) { view.hidden = true; return; }
    count();
    view.hidden = false;
    if (document.body.dataset.mode !== 'state') { shown = null; return; }
    var tree = s.tree(), all = lines(tree, 0, [], '');
    if (!all.length) {
      shown = null;
      lineSig = headSig = '';
      list.replaceChildren();
      head.replaceChildren(el('p', 'stv-lead', 'No run that keeps a state has started yet.'));
      body.replaceChildren();
      rows.clear();
      return;
    }
    var t = s.target(), node = (t && find(tree, t.key)) || tree[0];
    var f = focusOf();
    if (!shown || shown.key !== node.key) lit.clear();
    shown = node;
    paintLines(all, node);
    paintHead(node, lineOf(all, node));
    paintRows(node);
    flash(node);
    refocus(f);
    if (aim && aim.key === node.key) {
      var row = aim.entry ? rows.get(aim.entry) : null;
      aim = null;
      if (row) {
        row.els[0].scrollIntoView({ block: 'center' });
        lit.add(node.key + '|' + row.els[0].dataset.entry);
        flash(node);
      }
    }
  }

  function later() {
    if (due) return;
    due = true;
    requestAnimationFrame(paint);
  }

  // heard notes which entries of a run changed, for their rows to flash.
  function heard(v) {
    var was = seen.get(v.key), now = v.values || {};
    seen.set(v.key, now);
    if (was) {
      Object.keys(now).forEach(function (name) {
        if (JSON.stringify(was[name]) !== JSON.stringify(now[name])) lit.add(v.key + '|' + name);
      });
    }
    later();
  }

  K.ready(function () {
    var s = S();
    build();
    if (!s || !view) return;
    s.views().forEach(function (v) { seen.set(v.key, v.values || {}); });
    s.onChange(heard);
    L.onPaint(function () { if (shown || document.body.dataset.mode === 'state') later(); else count(); });
    document.addEventListener('looprail-navigation', later);
    document.addEventListener('looprail-state-open', function (e) {
      var d = /** @type {CustomEvent} */ (e).detail || {};
      aim = { key: d.key || '', entry: d.entry || '' };
      later();
    });
    paint();
  });
})();
