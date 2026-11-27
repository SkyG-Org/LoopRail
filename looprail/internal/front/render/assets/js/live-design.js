// live-design.js draws the looprail of the live page from the run's design
// event, before the page's other scripts start: the identity line, the
// description and the views' links in the header, and one view as
// looprail render draws a file, with its overview, the outline of its
// steps, the detail, Setup, a card for each step and the step data. The
// page's scripts read them as they read a rendered page, and the Line view
// gets its steps straight from the design through looprailDesign. What the design does not say, such as what a step
// reads and writes, its scripts or its looprail's inputs, the page does not
// show. Each brief the design names is read from content before the page
// starts, so a step's details show its text.
(function () {
  'use strict';
  var L = window.looprailLive, K = window.LooprailKit;
  if (!L) return;
  var E = K.esc, VIEW = 'overview';
  // The ids the page's own elements take, which no step may.
  var TAKEN = ['index', VIEW, 'prev', 'next', 'counter', 'picker', 'arrow', 'arrow-fail', 'arrow-hot', 'runbar', 'requests', 'theme-toggle', 'lrpick'];

  function slug(text) {
    var s = String(text).replace(/[^A-Za-z0-9._-]/g, '_');
    return s || '_';
  }
  function last(path) { var i = path.lastIndexOf('/'); return i < 0 ? path : path.slice(i + 1); }
  function up(path) { var i = path.lastIndexOf('/'); return i < 0 ? '' : path.slice(0, i); }
  function count(n, one) { return n + ' ' + one + (n === 1 ? '' : 's'); }

  // model is the design as the page draws it: each step with its id, its
  // parent, the steps it needs and its on_fail by id, its layer among the
  // steps beside it, and the steps of a looprail step inside it, every
  // level in the order its steps run.
  function model(d) {
    var ids = new Set(TAKEN.concat(Array.from(document.querySelectorAll('[id]')).map(function (e) { return e.id; })));
    var byPath = new Map(), all = [];
    (d.steps || []).forEach(function (ds, i) {
      var base = 'step-' + ds.step.split('/').map(slug).join('.'), id = base;
      for (var n = 2; ids.has(id); n++) id = base + '-' + n;
      ids.add(id);
      var s = { d: ds, id: id, path: ds.step, name: last(ds.step), kind: ds.kind, at: i, kids: [], layer: 0, parent: null };
      byPath.set(ds.step, s);
      all.push(s);
    });
    var top = [];
    all.forEach(function (s) {
      var p = byPath.get(up(s.path));
      if (p) { s.parent = p; p.kids.push(s); } else top.push(s);
    });
    function level(steps) {
      var here = new Set(steps.map(function (s) { return s.path; })), memo = new Map();
      function layer(s, seen) {
        if (memo.has(s.path)) return memo.get(s.path);
        if (seen.has(s.path)) return 0;
        seen.add(s.path);
        var l = 0;
        (s.d.needs || []).forEach(function (n) { if (here.has(n)) l = Math.max(l, layer(byPath.get(n), seen) + 1); });
        memo.set(s.path, l);
        return l;
      }
      steps.forEach(function (s) { s.layer = layer(s, new Set()); });
      // As render orders a level: by layer, then near the steps each needs.
      var out = steps.slice().sort(function (a, b) { return a.layer - b.layer || a.at - b.at; }), at = new Map();
      for (var i = 0; i < out.length;) {
        var j = i;
        while (j < out.length && out[j].layer === out[i].layer) j++;
        var rank = function (s) {
          var ns = (s.d.needs || []).filter(function (n) { return at.has(n); });
          return ns.reduce(function (sum, n) { return sum + at.get(n); }, 0) / Math.max(1, ns.length) | 0;
        };
        var group = out.slice(i, j).map(function (s, k) { return { s: s, k: k, r: rank(s) }; });
        group.sort(function (a, b) { return a.r - b.r || a.k - b.k; });
        group.forEach(function (g, k) { out[i + k] = g.s; at.set(g.s.path, k); });
        i = j;
      }
      out.forEach(function (s) { s.kids = level(s.kids); });
      return out;
    }
    var steps = level(top), order = [];
    (function walk(list) { list.forEach(function (s) { order.push(s); walk(s.kids); }); })(steps);
    return { d: d, top: steps, order: order, byPath: byPath };
  }

  function ref(m, path) { var s = m.byPath.get(path); return s ? '<a href="#' + E(s.id) + '"><code>' + E(s.name) + '</code></a>' : '<code>' + E(last(path)) + '</code>'; }
  function refs(m, paths) { return paths.map(function (p) { return ref(m, p); }).join(', '); }
  function dl(rows) { return '<dl>' + rows.map(function (r) { return '<dt>' + E(r[0]) + '</dt>\n<dd>' + r[1] + '</dd>'; }).join('\n') + '</dl>'; }
  function pill(kind) { return '<span class="pill k-' + E(kind) + '">' + K.icon(kind) + E(kind) + '</span>'; }

  // ahead is whether a gate's on_fail goes on to a step after it.
  function ahead(m, s) { var to = m.byPath.get(s.d.on_fail); return !!to && to.at > s.at; }

  function flowRows(m, s) {
    var rows = [], sibs = s.parent ? s.parent.kids : m.top;
    if ((s.d.needs || []).length) rows.push(['needs', refs(m, s.d.needs)]);
    var then = sibs.filter(function (t) { return (t.d.needs || []).indexOf(s.path) >= 0; }).sort(function (a, b) { return a.at - b.at; });
    if (then.length) rows.push(['then', refs(m, then.map(function (t) { return t.path; }))]);
    if (s.d.for_each) rows.push(['for_each', '<code>' + E(s.d.for_each) + '</code>']);
    if (s.d.on_fail) {
      var note = ahead(m, s) ? 'a rejection goes on to this step, and the run then returns to the gate' : 'a failure sends the run back to this step';
      rows.push(['on_fail', ref(m, s.d.on_fail) + ' <span class="note">' + note + '</span>']);
    }
    return rows;
  }

  function crumbs(s) {
    var out = [{ id: VIEW, name: L.design().looprail }], chain = [];
    for (var p = s.parent; p; p = p.parent) chain.unshift(p);
    chain.forEach(function (p) { out.push({ id: p.id, name: p.name + ' (' + (p.d.runs ? p.d.runs.looprail : p.name) + ')' }); });
    return out.map(function (c, i) { return (i ? '<span class="sep" aria-hidden="true">&rsaquo;</span>' : '') + '<a href="#' + E(c.id) + '">' + E(c.name) + '</a>'; }).join('');
  }

  function card(m, s, briefs) {
    var d = s.d, h = '<article class="card k-' + E(s.kind) + '" id="' + E(s.id) + '" data-path="' + E(s.path) + '">\n';
    h += '<nav class="crumbs" aria-label="Looprails this step sits in">' + crumbs(s) + '</nav>\n';
    h += '<div class="chead"><h2 class="name">' + E(s.name) + '</h2>' + pill(s.kind);
    if (d.for_each) h += '<span class="pill foreach" title="for_each ' + E(d.for_each) + '"><svg class="ic" viewBox="0 0 16 16" aria-hidden="true" focusable="false"><use href="#icon-foreach"/></svg>for_each</span>';
    h += '</div>\n';
    if (d.description) h += '<p class="desc">' + E(d.description) + '</p>\n';
    h += '<div class="secs">\n';
    var flow = flowRows(m, s);
    if (flow.length) h += '<section class="sec">\n<h3>Flow</h3>\n' + dl(flow) + '\n</section>\n';
    if (d.runs) {
      h += '<section class="sec run">\n<h3>Runs a looprail</h3>\n<div class="runhead"><code class="inname">' + E(d.runs.looprail) + '</code>';
      if (d.runs.path) h += '<span class="path">' + E(d.runs.path) + '</span>';
      h += '<span class="type">' + count(s.kids.length, 'step') + '</span></div>\n';
      if (d.for_each) h += '<p class="idesc">Once for each item of <code>' + E(d.for_each) + '</code>, all at the same time.</p>\n';
      if (s.kids.length) h += '<p class="open"><a class="btn" href="#' + E(s.kids[0].id) + '">Open its first step &rarr;</a></p>\n';
      h += '</section>\n';
    }
    if (d.brief) {
      var b = briefs.get(d.brief) || { error: 'it was not read' };
      h += '<section class="sec brief">\n<h3>Brief</h3>\n<p class="path">' + E(d.brief) + '</p>\n';
      if (b.error) h += '<p class="empty">The page could not read the brief: ' + E(b.error) + '</p>\n';
      else if (b.text.trim()) h += '<pre class="brieftext">' + E(b.text) + '</pre>\n';
      else h += '<p class="empty">The brief file is empty.</p>\n';
      h += '</section>\n';
    }
    if ((d.agents || []).length) {
      h += '<section class="sec">\n<h3>Configuration</h3>\n' + dl(d.agents.map(function (a) { return ['agent', '<code>' + E(a) + '</code> <span class="note">a named agent</span>']; })) + '\n</section>\n';
    }
    return h + '</div>\n</article>';
  }

  function outline(list) {
    return list.map(function (s) {
      var text = (s.name + ' ' + (s.d.description || '')).toLowerCase();
      var a = '<a class="entry k-' + E(s.kind) + '" href="#' + E(s.id) + '" title="' + E(s.d.description || '') + '">' + K.icon(s.kind) + '<span class="nm">' + E(s.name) + '</span><span class="kd">' + E(s.kind) + '</span></a>';
      var at = ' data-id="' + E(s.id) + '" data-path="' + E(s.path) + '" data-text="' + E(text) + '" data-reads=""';
      if (s.kids.length) return '<li class="group"' + at + '>\n<details><summary>' + a + '</summary>\n<ul>' + outline(s.kids) + '\n</ul></details></li>';
      return '<li' + at + '>' + a + '</li>';
    }).join('\n');
  }

  function stepdata(m, list) {
    return list.map(function (s) {
      var h = '<li data-id="' + E(s.id) + '" data-name="' + E(s.name) + '" data-kind="' + E(s.kind) + '" data-layer="' + s.layer + '" data-path="' + E(s.path) + '"';
      var note = [s.d.runs ? 'runs ' + s.d.runs.looprail : '', s.d.for_each ? 'for_each' : ''].filter(Boolean).join(', ');
      if (note) h += ' data-note="' + E(note) + '"';
      var needs = (s.d.needs || []).map(function (n) { return m.byPath.get(n); }).filter(Boolean);
      if (needs.length) h += ' data-needs="' + needs.map(function (n) { return E(n.id) + ' '; }).join('') + '"';
      var fail = s.d.on_fail && m.byPath.get(s.d.on_fail);
      if (fail) h += ' data-fail="' + E(fail.id) + '" data-fail-label="on_fail"';
      if (s.d.for_each) h += ' data-foreach';
      return h + '>' + (s.kids.length ? '<ol>' + stepdata(m, s.kids) + '\n</ol>' : '') + '</li>';
    }).join('\n');
  }

  // SHOWN is how many of an agent's files show before its +N more chip.
  var SHOWN = 5;

  // badge is the agent's steps in its header: unused, or a button that
  // shows the links to the steps that name it.
  function badge(m, name) {
    var on = m.order.filter(function (s) { return (s.d.agents || []).indexOf(name) >= 0; });
    if (!on.length) return { head: '<span class="sbadge">unused</span>', list: '' };
    return {
      head: '<button class="sbadge on" type="button" aria-expanded="false" title="' + E(on.map(function (s) { return s.path; }).join(', ')) + '">' + count(on.length, 'step') + '</button>',
      list: '<p class="used" hidden>Used by ' + on.map(function (s) { return '<a href="#' + E(s.id) + '"><code>' + E(s.path) + '</code></a>'; }).join(', ') + '</p>\n'
    };
  }

  // shared is the folder every path sits in, with its last slash.
  function shared(paths) {
    if (!paths.length) return '';
    var dir = up(paths[0]) + '/';
    paths.forEach(function (p) { while (dir && p.indexOf(dir) !== 0) dir = dir.length > 1 ? up(dir.slice(0, -1)) + '/' : ''; });
    return dir;
  }

  // sources are the files that define the agent: their folder once, cut in
  // the middle when it does not fit, then a chip for each file below it,
  // .toml dropped, the first SHOWN and a +N more chip for the rest. Files
  // that share no folder draw no folder line.
  function sources(d, files) {
    if (!files.length) return '';
    var dir = shared(files), cut = Math.max(0, dir.length - 28), h = '<div class="ssrc">\n';
    if (dir) h += '<p class="sdir" title="' + E(dir) + '"><span class="sdir-a">' + E(dir.slice(0, cut)) + '</span><span class="sdir-b">' + E(dir.slice(cut)) + '</span></p>\n';
    h += '<ul class="schips">';
    h += files.map(function (f, i) {
      var own = f === d.path, rest = f.slice(dir.length).replace(/\.toml$/, '');
      return '<li' + (i >= SHOWN ? ' hidden' : '') + '><code class="schip' + (own ? ' own' : '') + '" title="' + E(own ? f + ': this looprail' : f) + '">' + E(rest) + '</code></li>';
    }).join('');
    if (files.length > SHOWN) h += '<li><button class="schip more" type="button">+' + (files.length - SHOWN) + ' more</button></li>';
    return h + '</ul>\n</div>\n';
  }

  // models are the agent's llm rows on one line, in the order a session
  // tries them.
  function models(llm) {
    if (!llm.length) return '';
    return '<p class="sllm">' + llm.map(function (l) {
      var who = l.command ? '<code>' + E(l.command.join(' ')) + '</code>' : E(l.provider || '');
      return who + ' / ' + (l.model ? '<code>' + E(l.model) + '</code>' : '<span class="note">the harness\'s default</span>');
    }).join('<span class="sarrow" aria-hidden="true">→</span>') + '</p>\n';
  }

  // The buttons of the agents' cards: +N more shows the rest of the files,
  // and a steps badge the links to the steps.
  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = t && t.closest ? t.closest('.setup .schip.more, .setup .sbadge.on') : null;
    if (!b) return;
    var item = b.closest('.sitem');
    if (!item) return;
    if (b.classList.contains('more')) {
      item.querySelectorAll('.schips > li[hidden]').forEach(function (li) { li.removeAttribute('hidden'); });
      var li = b.closest('li');
      if (li) li.remove();
      return;
    }
    var used = item.querySelector('.used'), open = b.getAttribute('aria-expanded') !== 'true';
    b.setAttribute('aria-expanded', String(open));
    if (used) used.toggleAttribute('hidden', !open);
  });

  function setup(m) {
    var d = m.d, h = '<section class="setup" data-el="setup" aria-label="How the looprail is set up to run">\n<h2>Setup</h2>\n';
    h += '<p class="desc">Agents and concurrency limits this run is designed with.</p>\n';
    h += '<div class="group sagents">\n<h3>Named agents</h3>\n';
    if ((d.agents || []).length) {
      h += '<ul class="list">\n' + d.agents.map(function (a) {
        var u = badge(m, a.name);
        return '<li class="sitem" data-agent="' + E(a.name) + '">\n<div class="inhead"><code class="inname">' + E(a.name) + '</code><span class="stag">lifetime ' + E(a.lifetime) + '</span>' + u.head + '</div>\n' +
          sources(d, a.files || []) + models(a.llm || []) + u.list + '</li>';
      }).join('\n') + '\n</ul>\n';
    } else h += '<p class="empty">Defines no named agent.</p>\n';
    h += '</div>\n<div class="group slimits">\n<h3>Limits</h3>\n<div class="stable"><table class="limits">\n';
    h += '<thead><tr><th>Key</th><th>max_parallel</th><th>Where it comes from</th><th>In use</th><th>Waiting</th></tr></thead>\n<tbody>';
    Object.keys(d.limits || {}).sort().forEach(function (k) {
      var n = d.limits[k];
      h += '\n<tr data-limit="' + E(k) + '" data-max="' + n + '"><td><code>' + E(k) + '</code></td><td class="lmax">' + n + '</td><td class="lsrc">from the looprail\'s files</td><td class="luse">0</td><td class="lwait">0</td></tr>';
    });
    h += '\n</tbody>\n</table></div>\n<p class="from">A key with no cap lets every step that counts against it run at once.</p>\n</div>\n</section>';
    return h;
  }

  function kindCounts(m) {
    var counts = [], at = new Map();
    m.order.forEach(function (s) {
      if (!at.has(s.kind)) { at.set(s.kind, counts.length); counts.push({ kind: s.kind, n: 0 }); }
      counts[at.get(s.kind)].n++;
    });
    return counts.map(function (c) { return ' <span class="pill k-' + E(c.kind) + '">' + K.icon(c.kind) + E(c.kind) + ' <b>' + c.n + '</b></span>'; }).join('');
  }

  // stateLink is the State link of the header, for a run whose looprail,
  // or one it runs, declares state: live-state-view.js counts the changes
  // into it.
  function stateLink() {
    var S = window.looprailState;
    if (!S || !S.any()) return '';
    return '<a class="stmode" href="#' + VIEW + '~state" data-to="state" title="The values the run keeps across its steps, for the run and each looprail it runs">State<span class="stcount">0</span></a>';
  }

  // chip is a path chip of the header: a button live-where.js copies the
  // path of, and live.js fills and shows once the path is known.
  function chip(name, what) {
    return '<button type="button" class="pathchip" data-chip="' + name + '" data-what="' + E(what) + '" hidden>' + name + '</button>';
  }

  // head is the header of the looprail: its identity line, the looprail's
  // name, the short run id and the run's title, with the path chips of the
  // looprail file, the run folder and the checkpoint, then the
  // description on one line, which a click opens in full.
  function head(d) {
    var h = '<div class="title vtitle" data-view="' + VIEW + '">\n<div class="idline">';
    h += '<h1><a href="#' + VIEW + '~line" title="Show the line">' + E(d.looprail) + '</a></h1>';
    h += '<span class="runid" hidden><span class="runsep" aria-hidden="true">/</span> <code></code></span>';
    h += '<p class="runtitle" hidden></p>';
    h += '<span class="runchips" role="group" aria-label="Where the run is" hidden>' + chip('toml', 'the looprail file') + chip('run', 'the run folder') + chip('checkpoint', 'the checkpoint');
    h += '<span class="chiptip" role="tooltip" hidden></span><span class="chipsaid" role="status"></span></span>';
    h += '</div>';
    if (d.description) h += '\n<p class="lead" title="' + E(d.description) + '" tabindex="0" role="button" aria-expanded="false">' + E(d.description) + '</p>';
    h += '\n</div>\n<nav class="modes js-only" data-view="' + VIEW + '" aria-label="Views of ' + E(d.looprail) + '"><a href="#' + VIEW + '~line" data-to="line">Line</a><a href="#' + VIEW + '~setup" data-to="setup">Setup</a>' + stateLink();
    return h + '<a class="opmode" href="#' + VIEW + '~operator" data-to="operator" hidden><span class="opdot" aria-hidden="true"></span>Ask Operator<span class="opdoing"></span></a></nav>';
  }

  function view(m, briefs) {
    var d = m.d, name = E(d.looprail), n = m.order.length;
    var h = '<div class="view" data-view="' + VIEW + '" data-name="' + name + '">\n<section class="overview" id="' + VIEW + '" aria-label="Overview of ' + name + '">\n<h2>Overview</h2>\n';
    if (d.description) h += '<p class="desc">' + E(d.description) + '</p>\n';
    if (d.path) h += '<p class="path">' + E(d.path) + '</p>\n';
    h += '<p class="counts"><span class="total">' + count(n, 'step') + '</span>' + kindCounts(m) + '</p>\n';
    if (n) h += '<p class="start js-only"><a class="btn primary" href="#' + E(m.order[0].id) + '">Start stepping &rarr;</a></p>\n';
    h += '<div class="inputs"></div>\n</section>\n<div class="app">\n';
    h += '<nav class="outline js-only" data-el="outline" aria-label="Outline of the steps of ' + name + '">\n';
    h += '<button class="btn panebtn js-only" type="button" data-pane="left" aria-pressed="true" title="Hide Steps" aria-label="Hide Steps"><svg class="paneic" viewBox="0 0 16 16" aria-hidden="true"><rect x="2" y="3" width="12" height="10" rx="1.5"/><path d="M6 3v10"/></svg></button>\n';
    h += '<div class="filterbar"><input type="search" class="filter" placeholder="Filter steps" aria-label="Filter the steps by name, description or brief" autocomplete="off"></div>\n';
    h += '<ul class="tree">\n' + outline(m.top) + '\n</ul>\n<p class="empty nomatch" hidden>No step matches.</p>\n</nav>\n';
    h += '<aside class="detail js-only" data-el="detail" aria-label="Selected step">\n<div class="detail-tools"><button class="btn detail-back" type="button">‹ Back</button><button class="btn" type="button" data-panel aria-expanded="false">Show steps</button></div><div class="panel"></div>\n';
    h += '<p class="keys"><kbd>&larr;</kbd> <kbd>&rarr;</kbd> or <kbd>k</kbd> <kbd>j</kbd> step through, <kbd>Esc</kbd> goes back to the list, <kbd>/</kbd> filters the steps.</p>\n</aside>\n</div>\n';
    h += setup(m) + '\n<section class="cards" aria-label="Every step of ' + name + '">\n<h2 class="cardshead">Steps</h2>\n';
    h += m.order.map(function (s) { return card(m, s, briefs); }).join('\n') + '\n</section>\n';
    return h + '<ol class="stepdata" hidden>\n' + stepdata(m, m.top) + '\n</ol>\n</div>';
  }

  // line is the looprail as the Line view draws it.
  function line(m, briefs) {
    var at = 0, steps = [];
    m.order.forEach(function (s) {
      var d = s.d, b = d.brief && briefs.get(d.brief), fail = d.on_fail && m.byPath.get(d.on_fail);
      var t = {
        id: s.id, name: s.name, kind: s.kind, parent: s.parent ? s.parent.id : null, layer: s.layer, at: at++, desc: d.description || '', path: s.path,
        needs: (d.needs || []).map(function (n) { return m.byPath.get(n); }).filter(Boolean).map(function (n) { return n.id; }),
        note: d.runs ? 'runs ' + d.runs.looprail : '', forEach: !!d.for_each
      };
      if (fail) t.onFail = { to: fail.id, loops: undefined };
      if (d.runs) t.runs = d.runs.looprail;
      if (d.brief) t.brief = { path: d.brief, text: b && !b.error ? b.text : '' };
      steps.push(t);
    });
    steps.sort(function (a, b) { return a.layer - b.layer || a.at - b.at; });
    return { id: VIEW, name: m.d.looprail, summary: m.d.description || '', steps: steps };
  }

  // briefsOf reads every brief the design names.
  function briefsOf(d) {
    var paths = Array.from(new Set((d.steps || []).map(function (s) { return s.brief; }).filter(Boolean))), out = new Map();
    return Promise.all(paths.map(function (p) {
      return L.brief(p).then(function (res) {
        var text = res.body && typeof res.body.brief === 'string' ? res.body.brief : null;
        out.set(p, text === null ? { error: (res.body && res.body.error) || 'status ' + res.status } : { text: text });
      });
    })).then(function () { return out; });
  }

  function draw(d, briefs) {
    var m = model(d);
    if (window.looprailTabName) window.looprailTabName(d.looprail);
    var top = document.querySelector('header.top');
    if (top) top.insertAdjacentHTML('afterbegin', head(d));
    var at = document.querySelector('.railhost');
    if (at) at.insertAdjacentHTML('beforebegin', view(m, briefs));
    var foot = document.querySelector('.foot');
    if (foot && d.path) foot.textContent = 'Served by looprail run --web from ' + d.path + '.';
    window.looprailDesign.put(VIEW, line(m, briefs));
  }

  L.onDesign(function (d) { return briefsOf(d).then(function (briefs) { draw(d, briefs); }); });
})();
