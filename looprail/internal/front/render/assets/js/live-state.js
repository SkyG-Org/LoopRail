// live-state.js holds what the live page knows of the run's [state] and
// answers the State view, the state chips of the Line and the State part
// of In and out the same way, as window.looprailState. It reads the
// design event and the state views live.js keeps, and draws nothing on
// the page itself: it hands the others the pieces they draw. On a page
// looprail render wrote, state-file.js answers in place of live.js, with
// the looprail's design and a run that changed none of its state.
//
// A run that keeps a state is named by its key, the loop path of the run
// as the state views name it: '' for the run itself, ticket@1[1]/ for the
// run of item 1 of the looprail step ticket in its first loop, and
// ticket@1[1]/checks@2/ for the second run of checks inside it. Its prefix
// is what its steps show under, as ticket[1]/checks/, and its page path
// the looprail step's, as ticket/checks ('' for the run itself). A step of
// the design is named by its page path, as ticket/checks/lint.
//
//   any()                 Whether the run, or a looprail it runs, declares
//                         state. With none, every other piece shows
//                         nothing.
//   declared(run)         What the run of a key, prefix or page path
//                         declares: { looprail, path, step, state, outputs },
//                         step its looprail step's page path, state its
//                         entries in file order, as the design has them,
//                         and outputs each of its [outputs] taken from its
//                         state, by name, to the entry. Null when it
//                         declares no state.
//   entry(run, name)      One entry of what the run declares, or null.
//   initial(decl)         The value an entry starts from: its default, or
//                         its type's empty value.
//   views()               The state views, as live.js keeps them.
//   view(key)             The state view of a run, or null.
//   values(key)           The whole state of a run now: its view's
//                         values, or the defaults while no view came.
//   tree()                The runs with state, as a tree: the run itself
//                         when it declares state, then each run of a
//                         looprail step under the run it ran in, nested as
//                         the steps are. A node is { key, prefix, path,
//                         step, item, loop, name, label, looprail, file,
//                         changes, view, parent, children, runs, depth }:
//                         step the looprail step's own name and item its
//                         for_each item, name what the page calls it (the
//                         looprail's name for the run, else the step, and
//                         the item's label after a middle dot, as
//                         ticket · 415), runs every run of its step under
//                         the same run and item, oldest first, when it ran
//                         more than once, and none otherwise. A run whose
//                         parent keeps no state hangs under the nearest
//                         that does.
//   node(key)             The node of a run, or null.
//   step(path)            What a step of the design does with state:
//                         { run, refs, file, takes, back, wrote }: run the
//                         page path of the run it is a step of, refs the
//                         entries its text references, file whether its
//                         run reads the state's file, takes the outputs of
//                         a looprail step it takes that are handed back
//                         from a state ({ step, output, looprail, entry,
//                         run }), back for a looprail step the outputs it
//                         hands back ({ output, entry }), and wrote the
//                         entries any run of it was seen to write, in file
//                         order. Null for a step the design lacks.
//   wrote(path, key)      The entries the step was seen to write, in the
//                         run key or, without key, in any run.
//   touches(run, entry)   The steps of the run, by page path, that touch
//                         an entry: { wrote, refs, file, back, takes },
//                         back the run's outputs that hand it back and
//                         takes the steps of the run above that take them.
//   made(name, loop, item, key)  The changes one run of a step, or of an
//                         item, made, by entry, as { errors: 2 }: name a
//                         step view's name, loop its loop and item its
//                         item. The run's key comes from the step view's
//                         loop path when key is left out. Null when it
//                         made none.
//   keyOf(name)           The key of the run a step view's step runs in.
//   history(key, entry)   Reads the changes of one entry of one run from
//                         the records search and resolves to { status,
//                         error, start, changes }: start the value it
//                         started from, and changes oldest first, each
//                         { id, at, step, loop, item, op, value, before,
//                         after }, folded from start. It never throws.
//   saw(of)               Reads what a run of a step saw of the state at
//                         its start, from a step view, attempt or item
//                         with start_state, or the pointer itself, and
//                         resolves to { status, error, state }. It never
//                         throws.
//   words(v, decl)        A value in a few words: a list as its count,
//                         empty and empty list in words.
//   value(v, decl)        A value drawn by its type: an enum with the
//                         current value lit, a bool as a switch, a number,
//                         a list as its count, a string, a URL as a link,
//                         empty and empty list in words.
//   chip(c)               A chip of what a step does with an entry, as a
//                         button: c is { kind, entry, key, label, title },
//                         kind write, read, file (reads the state file)
//                         or back (handed back as an output), key the key,
//                         prefix or page path of the run whose entry it
//                         is. A click on one that names an entry asks for
//                         its trace, or clears it, unless a listener
//                         prevented it; it is pressed while any run of
//                         that looprail step has the entry traced.
//   open(key, entry)      Opens the State view at a run and entry, through
//                         the address #<view>~state~<key>, and dispatches
//                         looprail-state-open on document with { key,
//                         entry }.
//   target()              The run and entry the address opens the State
//                         view at, { key, entry }, or null.
//   trace(key, entry)     Asks for the trace of an entry of a run on the
//                         Line: dispatches looprail-state-trace on
//                         document with { key, entry, path, touches }, or
//                         with null detail when entry is empty, which
//                         clears it. The chips of that entry are pressed.
//   tracing()             The trace asked for, or null.
//   onChange(fn)          Registers fn(view, fresh), called once per state
//                         view that came or changed, as live.js's onState.
//   here()                The id of the view the page shows: the live
//                         page's one, or the looprail of a folder's page
//                         looprail render wrote.
window.looprailState = (function () {
  'use strict';
  var L = window.looprailLive || window.looprailStateFile;
  // PAGE is how many records one page of the search reads, and PAGES the
  // most pages a history reads.
  var PAGE = 1000, PAGES = 50;
  var trail = null, hearers = [], wanted = null;
  var NS = 'http://www.w3.org/2000/svg';
  var ICONS = {
    write: 'M2.5 13.5l.6-3L10.6 3l2.4 2.4-7.5 7.5zM9.2 4.4l2.4 2.4',
    read: 'M1.5 8S4 3.5 8 3.5 14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8zM9.8 8a1.8 1.8 0 1 1-3.6 0 1.8 1.8 0 0 1 3.6 0z',
    file: 'M4 1.5h5.5L12.5 4.5v10H4zM9.5 1.5v3h3M6 8h4.5M6 10.5h4.5',
    back: 'M13 12V8a3 3 0 0 0-3-3H3M6 2L3 5l3 3'
  };
  var SAYS = { write: 'Writes', read: 'Reads', file: 'Reads the whole state through $LOOPRAIL_STATE', back: 'Hands back' };

  function given(x) { return x !== undefined && x !== null; }
  function design() { return (L && L.design()) || { steps: [] }; }
  function steps() { return design().steps || []; }
  function designStep(path) { return steps().filter(function (s) { return s.step === path; })[0] || null; }

  // pathOf is the page path of a key, prefix or step name, as ticket/checks
  // for ticket@1[1]/checks@2/.
  function pathOf(name) { return String(name || '').replace(/@\d+/g, '').replace(/\[\d+\]/g, '').replace(/\/$/, ''); }
  // parentPath is the page path of the run a step of the design is in.
  function parentPath(path) { var i = path.lastIndexOf('/'); return i < 0 ? '' : path.slice(0, i); }
  function local(path) { return path.slice(path.lastIndexOf('/') + 1); }
  function noLoops(name) { return String(name || '').replace(/@\d+/g, ''); }

  // segments are the looprail steps of a key, from the top: { name, loop,
  // item }.
  function segments(key) {
    return String(key || '').split('/').filter(Boolean).map(function (s) {
      var m = /^(.*?)(?:@(\d+))?(?:\[(\d+)\])?$/.exec(s);
      return { name: m[1], loop: given(m[2]) ? +m[2] : 0, item: given(m[3]) ? +m[3] : null };
    });
  }
  function parentKey(key) {
    var segs = String(key || '').split('/').filter(Boolean);
    return segs.length ? segs.slice(0, -1).map(function (s) { return s + '/'; }).join('') : null;
  }
  function prefixOf(key) {
    return segments(key).map(function (s) { return s.name + (given(s.item) ? '[' + s.item + ']' : '') + '/'; }).join('');
  }

  // ---- what the design declares ----

  function declared(run) {
    var path = pathOf(run), d = design();
    if (!path) return d.state && d.state.length ? { looprail: d.looprail || '', path: d.path || '', step: '', state: d.state, outputs: {} } : null;
    var s = designStep(path);
    if (!s || !s.runs || !s.runs.state || !s.runs.state.length) return null;
    return { looprail: s.runs.looprail || '', path: s.runs.path || '', step: path, state: s.runs.state, outputs: s.runs.state_outputs || {} };
  }

  function entry(run, name) {
    var dc = declared(run);
    return dc ? dc.state.filter(function (e) { return e.name === name; })[0] || null : null;
  }

  function copy(v) { return given(v) ? JSON.parse(JSON.stringify(v)) : v; }

  // initial is as the runner's: the default, else false, 0, an empty list
  // or an empty string.
  function initial(decl) {
    if (!decl) return null;
    if (given(decl.default)) return copy(decl.default);
    return window.LooprailKit.schema.empty(decl.schema);
  }

  function any() {
    var d = design();
    return !!(d.state && d.state.length) || steps().some(function (s) { return !!(s.runs && s.runs.state && s.runs.state.length); });
  }

  // ---- the runs ----

  function views() { return L ? L.states() : []; }
  function view(key) { return L ? L.state(key) : null; }

  function values(key) {
    var v = view(key);
    if (v) return v.values || {};
    var dc = declared(key), out = {};
    if (dc) dc.state.forEach(function (e) { out[e.name] = initial(e); });
    return out;
  }

  // labelOf names item i of the looprail step name, in its loop, from its
  // step view's labels or items.
  // The run of that loop goes first, then any other, for an item keeps its
  // value across the loops of its step.
  function labelOf(name, loopName, loop, i) {
    var v = L.step(name) || L.step(loopName), raw = null;
    var runs = v ? (v.attempts || []).filter(function (a) { return a.loop === loop; }) : [];
    if (v && (!v.loops || v.loops === loop)) runs.unshift(v);
    if (v) runs = runs.concat([v], v.attempts || []);
    runs.forEach(function (r) {
      if (raw !== null) return;
      if (r.labels && given(r.labels[i])) raw = r.labels[i];
      else (r.items || []).forEach(function (it) { if (it.index === i && it.label) raw = it.label; });
    });
    var M = window.looprailItems;
    return M && M.label ? M.label(raw, i) : raw === null ? 'item ' + i : raw;
  }

  // order is where a node sorts among its siblings: its step's place in
  // the design, then its item, then its loop.
  function order(n) {
    var i = steps().map(function (s) { return s.step; }).indexOf(n.path);
    return [i, given(n.item) ? n.item : -1, n.loop];
  }
  function before(a, b) {
    var x = order(a), y = order(b);
    for (var i = 0; i < x.length; i++) if (x[i] !== y[i]) return x[i] - y[i];
    return a.key < b.key ? -1 : a.key > b.key ? 1 : 0;
  }

  function makeNode(key, v) {
    var segs = segments(key), last = segs[segs.length - 1], path = pathOf(key), dc = declared(key);
    var pk = parentKey(key), pp = prefixOf(pk || '');
    var n = {
      key: key, prefix: v && typeof v.prefix === 'string' ? v.prefix : prefixOf(key), path: path, step: last ? last.name : '',
      item: last ? last.item : null, loop: last ? last.loop : 0, name: '', label: null,
      looprail: dc ? dc.looprail : '', file: dc ? dc.path : '', changes: v ? v.changes || 0 : 0, view: v || null,
      parent: null, children: [], runs: [], depth: 0
    };
    if (!last) n.name = n.looprail || design().looprail || '';
    else {
      if (given(last.item)) n.label = labelOf(pp + last.name, (pk || '') + last.name, last.loop, last.item);
      n.name = last.name + (n.label !== null ? ' · ' + n.label : '');
    }
    return n;
  }

  function tree() {
    var byKey = new Map();
    if (declared('')) byKey.set('', makeNode('', view('')));
    views().forEach(function (v) { if (!byKey.has(v.key)) byKey.set(v.key, makeNode(v.key, v)); });
    var roots = [];
    byKey.forEach(function (n) {
      var up = n.key ? parentKey(n.key) : null;
      while (up !== null && !byKey.has(up)) up = up ? parentKey(up) : null;
      n.parent = up !== null ? byKey.get(up) : null;
      (n.parent ? n.parent.children : roots).push(n);
    });
    function settle(list, depth) {
      list.sort(before);
      list.forEach(function (n) {
        n.depth = depth;
        var same = list.filter(function (o) { return o.path === n.path && o.item === n.item && parentKey(o.key) === parentKey(n.key); });
        n.runs = same.length > 1 ? same : [];
        settle(n.children, depth + 1);
      });
    }
    settle(roots, 0);
    return roots;
  }

  function node(key) {
    var found = null;
    (function walk(list) { list.forEach(function (n) { if (n.key === key) found = n; else walk(n.children); }); })(tree());
    return found;
  }

  // keyOf is the key of the run a step view's step runs in: from its loop
  // path, else from its name, which names the run's latest loop.
  function keyOf(name) {
    var v = L.step(name), lp = v && v.loop_path ? v.loop_path : name.indexOf('@') >= 0 ? name : '';
    if (lp) return lp.slice(0, lp.lastIndexOf('/') + 1);
    var i = name.lastIndexOf('/');
    if (i < 0) return '';
    var prefix = name.slice(0, i + 1), best = null;
    views().forEach(function (x) {
      if (x.prefix !== prefix) return;
      var segs = segments(x.key), at = segs.length ? segs[segs.length - 1].loop : 0;
      if (!best || at > best.at) best = { key: x.key, at: at };
    });
    return best ? best.key : null;
  }

  // ---- what each step does with state ----

  function writes(path, v) {
    var out = [];
    Object.keys((v && v.entries) || {}).forEach(function (e) {
      if ((v.entries[e].writers || []).some(function (w) { return pathOf(w) === path; })) out.push(e);
    });
    return out;
  }

  // inFileOrder sorts entries of the run of a page path as it declares
  // them.
  function inFileOrder(run, names) {
    var dc = declared(run), all = dc ? dc.state.map(function (e) { return e.name; }) : [];
    return all.filter(function (n) { return names.indexOf(n) >= 0; }).concat(names.filter(function (n) { return all.indexOf(n) < 0; }));
  }

  function wrote(path, key) {
    var seen = [];
    (given(key) ? [view(key)] : views()).forEach(function (v) {
      if (!v) return;
      writes(path, v).forEach(function (e) { if (seen.indexOf(e) < 0) seen.push(e); });
    });
    return inFileOrder(parentPath(path), seen);
  }

  function takesOf(s) {
    return (s.takes || []).map(function (t) {
      var src = designStep(t.step), outs = src && src.runs && src.runs.state_outputs;
      return outs && outs[t.output] ? { step: t.step, output: t.output, looprail: src.runs.looprail || '', entry: outs[t.output], run: t.step } : null;
    }).filter(Boolean);
  }

  function backOf(s) {
    var outs = (s.runs && s.runs.state_outputs) || {};
    return Object.keys(outs).map(function (o) { return { output: o, entry: outs[o] }; });
  }

  function step(path) {
    var s = designStep(path);
    if (!s) return null;
    return { run: parentPath(path), refs: (s.state || []).slice(), file: !!s.state_file, takes: takesOf(s), back: backOf(s), wrote: wrote(path) };
  }

  // stepsOf are the steps of the design that are steps of the run at the
  // page path run.
  function stepsOf(run) {
    return steps().filter(function (s) { return parentPath(s.step) === run; });
  }

  function touches(run, name) {
    var path = pathOf(run), out = { wrote: [], refs: [], file: [], back: [], takes: [] };
    stepsOf(path).forEach(function (s) {
      if (wrote(s.step).indexOf(name) >= 0) out.wrote.push(s.step);
      if ((s.state || []).indexOf(name) >= 0) out.refs.push(s.step);
      if (s.state_file) out.file.push(s.step);
    });
    var dc = declared(path);
    if (dc && path) {
      out.back = Object.keys(dc.outputs).filter(function (o) { return dc.outputs[o] === name; });
      stepsOf(parentPath(path)).forEach(function (s) {
        if (takesOf(s).some(function (t) { return t.step === path && t.entry === name; })) out.takes.push(s.step);
      });
    }
    return out;
  }

  function made(name, loop, item, key) {
    var k = given(key) ? key : keyOf(name), v = given(k) ? view(k) : null;
    if (!v) return null;
    var me = noLoops(name), it = given(item) ? item : null;
    var u = (v.units || []).filter(function (x) { return noLoops(x.step) === me && (x.loop || 0) === (loop || 0) && (given(x.item) ? x.item : null) === it; })[0];
    return u && u.changes && Object.keys(u.changes).length ? u.changes : null;
  }

  // ---- what the records and content say ----

  // recordKey is the key of the run a record of a step is of.
  function recordKey(r) {
    var lp = r.loop_path || '';
    return lp ? lp.slice(0, lp.lastIndexOf('/') + 1) : '';
  }

  function history(key, name) {
    var decl = entry(key, name), start = initial(decl);
    var params = { kind: 'state', limit: PAGE, step: key ? key.replace(/\/$/, '') : undefined };
    var got = [];
    function page(at, n) {
      return L.content('search', Object.assign({}, params, { before: at })).then(function (res) {
        if (res.status !== 200) return res;
        var body = res.body || {};
        got = got.concat(body.records || []);
        return body.before && n + 1 < PAGES ? page(body.before, n + 1) : res;
      });
    }
    return page(undefined, 0).then(function (res) {
      if (res.status !== 200) return { status: res.status, error: (res.body && res.body.error) || 'Could not read the history', start: start, changes: [] };
      var now = copy(start), changes = got.slice().reverse().filter(function (r) {
        return r.kind === 'state' && r.data && r.data.name === name && recordKey(r) === (key || '');
      }).map(function (r) {
        var d = r.data, was = now;
        now = d.op === 'append' ? (Array.isArray(was) ? was : []).concat(d.value || []) : copy(d.value);
        return { id: r.id, at: r.at, step: r.step, loop: r.loop, item: given(r.item) ? r.item : null, op: d.op, value: d.value, before: was, after: now };
      });
      return { status: 200, error: '', start: start, changes: changes };
    });
  }

  function saw(of) {
    var at = typeof of === 'string' ? of : of && of.start_state;
    if (!at) return Promise.resolve({ status: 0, error: 'No state was kept for this run', state: null });
    return L.content('state', { path: at }).then(function (res) {
      var b = res.body || {};
      return { status: res.status, error: res.status === 200 ? '' : b.error || 'Could not read the state', state: res.status === 200 ? b.state || {} : null };
    });
  }

  // ---- drawing ----

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (given(words)) e.textContent = words;
    return e;
  }

  function words(v, decl) {
    if (Array.isArray(v)) return v.length === 0 ? 'empty list' : v.length + (v.length === 1 ? ' item' : ' items');
    if (!given(v) || v === '') return decl && window.LooprailKit.schema.only(decl.schema, 'array') ? 'empty list' : 'empty';
    return typeof v === 'string' ? v : JSON.stringify(v);
  }

  // value draws a value as its entry's schema says: the values of an enum with
  // the one it holds on, a boolean as a switch, a number, a list by its size,
  // and anything else as text. Without a schema it goes by what the value is.
  function value(v, decl) {
    var K = window.LooprailKit.schema, sch = decl ? decl.schema : null, out;
    var choices = K.choices(sch), isBool = sch ? K.only(sch, 'boolean') : typeof v === 'boolean';
    var isNum = sch ? K.numeric(sch) : typeof v === 'number', isList = sch ? K.only(sch, 'array') : Array.isArray(v);
    if (choices) {
      out = el('span', 'lst-val lst-enum');
      choices.forEach(function (x) {
        var on = given(v) && K.word(v) === x, s = el('span', on ? 'is-on' : '', x);
        if (on) s.title = 'The value now';
        out.append(s);
      });
      out.setAttribute('aria-label', given(v) && v !== '' ? K.word(v) + ', of ' + choices.join(', ') : 'empty, of ' + choices.join(', '));
      return out;
    }
    if (isBool) {
      out = el('span', 'lst-val lst-bool' + (v ? ' is-on' : ''));
      out.append(el('span', 'lst-sw'), v ? 'true' : 'false');
      out.firstChild.setAttribute('aria-hidden', 'true');
      return out;
    }
    if (isNum && typeof v === 'number') return el('span', 'lst-val lst-num', String(v));
    if (isList || Array.isArray(v)) return el('span', 'lst-val ' + (Array.isArray(v) && v.length ? 'lst-list' : 'lst-none'), words(Array.isArray(v) ? v : [], decl));
    if (!given(v) || v === '') return el('span', 'lst-val lst-none', 'empty');
    if (typeof v === 'string' && /^https?:\/\/\S+$/.test(v)) {
      out = el('a', 'lst-val lst-str lst-url', v);
      out.href = v;
      out.rel = 'noreferrer';
      out.target = '_blank';
      return out;
    }
    return el('span', 'lst-val lst-str', typeof v === 'string' ? v : JSON.stringify(v));
  }

  function icon(kind) {
    var svg = document.createElementNS(NS, 'svg'), p = document.createElementNS(NS, 'path');
    svg.setAttribute('class', 'lst-icon');
    svg.setAttribute('viewBox', '0 0 16 16');
    svg.setAttribute('aria-hidden', 'true');
    p.setAttribute('d', ICONS[kind] || ICONS.read);
    svg.append(p);
    return svg;
  }

  // pressed is whether a chip names the entry traced, of a run of the same
  // looprail step: the Line draws each step once for all its runs.
  function pressed(b) {
    return !!trail && b.dataset.entry === trail.entry && pathOf(b.dataset.key) === trail.path;
  }

  function chip(c) {
    var kind = ICONS[c.kind] ? c.kind : 'read';
    var b = el('button', 'lst-chip lst-chip-' + kind);
    b.type = 'button';
    b.dataset.kind = kind;
    if (c.entry) b.dataset.entry = c.entry;
    b.dataset.key = c.key || '';
    b.title = c.title || (kind === 'file' ? SAYS.file : SAYS[kind] + ' ' + (c.entry || c.label || '') + '. Show it on the line');
    b.append(icon(kind), el('span', '', c.label || c.entry || (kind === 'file' ? 'state file' : '')));
    if (c.entry && kind !== 'file') {
      b.setAttribute('aria-pressed', String(pressed(b)));
      b.classList.toggle('is-on', pressed(b));
    }
    return b;
  }

  // lit presses the chips of the entry traced, and unpresses the others.
  function lit() {
    document.querySelectorAll('.lst-chip[aria-pressed]').forEach(function (b) {
      var on = pressed(/** @type {HTMLElement} */ (b));
      b.setAttribute('aria-pressed', String(on));
      b.classList.toggle('is-on', on);
    });
  }

  // ---- what it asks of the other scripts ----

  function viewId() {
    var lr = document.body.dataset.lr, v = document.querySelector('.view[data-view]');
    if (lr && lr !== 'index') return lr;
    return v ? /** @type {HTMLElement} */ (v).dataset.view : 'overview';
  }

  function open(key, name) {
    key = key || '';
    wanted = { key: key, entry: name || '' };
    var hash = '#' + viewId() + '~state~' + encodeURIComponent(key);
    if (location.hash !== hash) location.hash = hash;
    document.dispatchEvent(new CustomEvent('looprail-state-open', { detail: { key: key, entry: name || '' } }));
  }

  function target() {
    var h = window.looprailHash ? window.looprailHash() : null;
    if (!h || h.mode !== 'state') return null;
    return { key: h.target, entry: wanted && wanted.key === h.target ? wanted.entry : '' };
  }

  function trace(key, name) {
    trail = name ? { key: key || '', entry: name, path: pathOf(key), touches: touches(key || '', name) } : null;
    document.dispatchEvent(new CustomEvent('looprail-state-trace', { detail: trail }));
    lit();
  }

  document.addEventListener('click', function (e) {
    var t = /** @type {Element} */ (e.target), b = t && t.closest ? /** @type {HTMLElement} */ (t.closest('.lst-chip[aria-pressed]')) : null;
    if (!b || e.defaultPrevented) return;
    if (pressed(b)) trace(null, '');
    else trace(b.dataset.key || '', b.dataset.entry);
  });

  if (L && L.onState) L.onState(function (v, fresh) {
    hearers.forEach(function (fn) {
      try { fn(v, fresh); } catch (err) { setTimeout(function () { throw err; }); }
    });
  });

  return {
    any: any, declared: declared, entry: entry, initial: initial, views: views, view: view, values: values,
    tree: tree, node: node, step: step, wrote: wrote, touches: touches, made: made, keyOf: keyOf,
    history: history, saw: saw, words: words, value: value, chip: chip,
    open: open, target: target, trace: trace, tracing: function () { return trail; },
    onChange: function (fn) { hearers.push(fn); }, here: viewId
  };
})();
