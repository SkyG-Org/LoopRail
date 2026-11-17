document.documentElement.classList.add('js');
// looprailHash reads the address as id~mode~target. Only the first two ~
// split it, so a target such as an execution of a step named a~b keeps its
// own, and a part that does not decode is kept as typed rather than
// stopping the page.
window.looprailHash = function () {
  var h = location.hash.slice(1), i = h.indexOf('~'), j = i < 0 ? -1 : h.indexOf('~', i + 1);
  var decode = function (t) { try { return decodeURIComponent(t); } catch (e) { return t; } };
  return { id: decode(i < 0 ? h : h.slice(0, i)), mode: i < 0 ? '' : h.slice(i + 1, j < 0 ? undefined : j), target: j < 0 ? '' : decode(h.slice(j + 1)) };
};
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var $ = function (sel, root) { return (root || document).querySelector(sel); };
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };

  var index = document.getElementById('index');
  var picker = document.getElementById('picker');
  var mode = 'overview', lastMode = 'graph', listY = 0, selectedID = null;
  // depth is how many history entries the detail is past the list it was
  // opened from, kept in each entry's state so the in-page Back can return
  // there rather than add an entry; 0 when it was not opened from a list.
  var depth = 0, routed = false;
  var nav = $('.workspace-nav');
  var titles = $$('.top .title');
  var narrow = window.matchMedia('(max-width: 899px)');
  var calm = window.matchMedia('(prefers-reduced-motion: reduce)');
  var pageTitle = document.title;
  // Every lookup by an id from the page or the address is a Map, so an id
  // such as constructor or __proto__ finds nothing rather than a built-in.
  var views = new Map(), owner = new Map();
  var cur = { view: null, id: null, input: null };
  var drag = null, moved = false;
  // The step list beside the graph: shown or hidden on a desktop, as the
  // person last left it, and a drawer over the graph on a phone that starts
  // closed.
  var panelKey = 'looprail-step-panel', scrim = document.createElement('div');
  scrim.className = 'scrim';
  scrim.hidden = true;
  document.body.append(scrim);
  function storedPanel() { try { return localStorage.getItem(panelKey) !== 'hidden'; } catch (e) { return true; } }
  function setPanel(open, remember) {
    document.body.dataset.panel = open ? 'shown' : 'hidden';
    scrim.hidden = !(open && narrow.matches && graphish());
    $$('button[data-panel]').forEach(function (b) { b.setAttribute('aria-expanded', open ? 'true' : 'false'); b.textContent = open ? 'Hide steps' : 'Show steps'; });
    if (remember && !narrow.matches) { try { localStorage.setItem(panelKey, open ? 'shown' : 'hidden'); } catch (e) { /* the choice lasts until the page reloads */ } }
    layoutPanes();
  }
  function panelOpen() { return document.body.dataset.panel === 'shown'; }

  // The step list, the graph and the right panel each hide with the button
  // at their top, and a hidden one shrinks to a strip with its Show button.
  var paneKey = 'looprail-panes', hiddenPanes = new Set(), paneNames = { left: 'Steps', graph: 'Graph', right: 'Details' }, strip = '2.75rem';
  try { (localStorage.getItem(paneKey) || '').split(' ').forEach(function (p) { if (p === 'graph') hiddenPanes.add(p); }); } catch (e) { /* the choice lasts until the page reloads */ }
  var staticPage = !document.getElementById('runbar');
  if (staticPage) hiddenPanes.add('right');
  function paneShown(p) { return p === 'left' ? panelOpen() : p === 'right' && mode === 'detail' || !hiddenPanes.has(p); }
  function showDetails(on) {
    if (!staticPage) return;
    if (on) hiddenPanes.delete('right');
    else if (paneShown('left') || paneShown('graph')) hiddenPanes.add('right');
    layoutPanes();
  }
  function layoutPanes() {
    // One pane always shows: a stored hidden graph comes back when nothing
    // else would.
    if (!paneShown('left') && !paneShown('right')) hiddenPanes.delete('graph');
    var detail = mode === 'detail', left = paneShown('left'), graph = paneShown('graph'), right = paneShown('right');
    var shown = [left, graph, right].filter(Boolean).length;
    document.body.dataset.hide = Object.keys(paneNames).filter(function (p) { return !paneShown(p); }).join(' ');
    $$('button[data-pane]').forEach(function (b) {
      var on = paneShown(b.dataset.pane);
      b.setAttribute('aria-pressed', on ? 'true' : 'false');
      b.title = b.ariaLabel = (on ? 'Hide ' : 'Show ') + paneNames[b.dataset.pane];
      b.disabled = on && shown === 1;
    });
    var cols = [left ? '15rem' : strip, strip, strip];
    if (graph) cols[1] = right ? (detail ? 'minmax(0,1.4fr)' : 'minmax(0,3fr)') : 'minmax(0,1fr)';
    if (right) cols[2] = graph ? (detail ? 'minmax(22rem,1fr)' : 'minmax(18rem,1fr)') : 'minmax(0,1fr)';
    var areas = '"outline stage right"';
    // A hidden graph's strip stacks under the strip of the step list or of
    // the details beside it, and the pane left showing takes the room.
    if (!graph && !left) { cols = [strip, cols[2]]; areas = '"outline right"'; }
    else if (!graph && !right) { cols = ['minmax(0,1fr)', strip]; areas = '"outline right"'; }
    $$('.app').forEach(function (app) {
      app.style.gridTemplateColumns = narrow.matches ? '' : cols.join(' ');
      app.style.gridTemplateAreas = narrow.matches ? '' : areas;
    });
  }
  $$('button[data-pane]').forEach(function (b) {
    b.addEventListener('click', function () {
      var p = b.dataset.pane;
      if (p === 'left') { setPanel(!panelOpen(), true); return; }
      if (hiddenPanes.has(p)) hiddenPanes.delete(p); else hiddenPanes.add(p);
      try { localStorage.setItem(paneKey, Array.from(hiddenPanes).filter(function (p) { return p === 'graph'; }).join(' ')); } catch (e) { /* the choice lasts until the page reloads */ }
      layoutPanes();
    });
  });
  function graphish() { return mode === 'graph' || mode === 'detail'; }
  setPanel(!narrow.matches && storedPanel(), false);
  narrow.addEventListener('change', function () { setPanel(!narrow.matches && storedPanel(), false); });
  scrim.addEventListener('click', function () { setPanel(false, false); });
  $$('button[data-panel]').forEach(function (b) { b.addEventListener('click', function () { setPanel(!panelOpen(), true); }); });

  $$('.view').forEach(function (el) {
    var v = makeView(el);
    views.set(v.id, v);
    owner.set(v.id, v);
    v.cards.forEach(function (c) { owner.set(c.id, v); });
  });
  var only = views.size === 1 && !index ? views.values().next().value : null;

  function makeView(el) {
    var v = {
      el: el, id: el.dataset.view, name: el.dataset.name, overview: document.getElementById(el.dataset.view),
      cards: $$('.cards > .card', el), order: new Map(), nodes: new Map(), items: new Map(), entries: new Map(),
      edges: $$('.flow .e', el), graph: $('.graph', el), outline: $('.outline', el), detail: $('.detail', el),
      panel: $('.panel', el), filter: $('.filter', el), tree: $('.tree', el), nomatch: $('.nomatch', el)
    };
    v.cards.forEach(function (c, i) { v.order.set(c.id, i); });
    $$('.flow .node', el).forEach(function (n) { v.nodes.set(n.dataset.id, n); });
    $$('li', v.tree).forEach(function (li) {
      v.items.set(li.dataset.id, li);
      v.entries.set(li.dataset.id, $('a.entry', li));
    });
    v.statusFilter = $('.status-filter', el);
    wire(v);
    return v;
  }

  function show(v, id, user) {
    cur.view = v;
    cur.id = v && id && v.order.has(id) ? id : null;
    cur.input = null;
    if (cur.id) selectedID = cur.id;
    views.forEach(function (o) { o.el.hidden = o !== v; });
    if (index) index.hidden = !!v;
    var key = v ? v.id : 'index';
    titles.forEach(function (t) { t.hidden = t.dataset.view !== key; });
    if (picker) picker.value = key;
    paint(user);
  }

  function route(user) {
    var parts = window.looprailHash(), id = parts.id;
    // Steps was a view of its own before it folded into Graph.
    var requestedMode = parts.mode === 'steps' ? 'graph' : parts.mode;
    if (['overview', 'graph'].indexOf(requestedMode) >= 0) mode = requestedMode;
    var v = owner.get(id) || only;
    var prevMode = mode, prevView = cur.view, prevDepth = depth;
    if (v && v.order.has(id)) { if (mode !== 'detail') lastMode = mode === 'overview' ? 'overview' : mode; mode = 'detail'; }
    else if (!requestedMode) mode = 'overview';
    depth = 0;
    if (mode === 'detail') {
      var st = history.state;
      if (!st || typeof st.depth !== 'number') {
        var fromList = routed && prevView === v;
        st = { depth: !fromList ? 0 : prevMode !== 'detail' ? 1 : prevDepth > 0 ? prevDepth + 1 : 0 };
        history.replaceState(st, '', location.href);
      }
      depth = st.depth;
    }
    routed = true;
    show(v, v && id !== v.id ? id : null, user);
    document.dispatchEvent(new Event('looprail-navigation'));
    if (parts.target && v) { var target = Array.from(v.panel.querySelectorAll('[id]')).find(function (e) { return e.id === parts.target; }); if (target) { target.open = true; if (user && target.tagName === 'DETAILS') target.scrollIntoView({block:'nearest'}); } }
  }

  // go selects through the address, so the selection is a link and survives
  // a reload. Stepping replaces the entry rather than adding one.
  function go(id, replace) {
    if (mode !== 'detail') listY = window.scrollY;
    if (replace) {
      history.replaceState(mode === 'detail' ? history.state : { depth: 0 }, '', '#' + id);
      route(true);
    } else if (location.hash === '#' + id) {
      route(true);
    } else {
      location.hash = id;
    }
  }

  // back returns to the list the detail was opened from, so the browser's
  // Back from there leaves the list rather than reopening the detail. A
  // detail opened from a link has no list behind it and becomes the list.
  function back() {
    if (!cur.view) return;
    if (mode === 'detail' && depth > 0) history.go(-depth);
    else go(cur.view.id + '~' + lastMode, mode === 'detail');
  }

  $$('[data-mode]').forEach(function (b) {
    b.addEventListener('click', function () {
      if (!cur.view) return;
      if (index && b.dataset.mode === 'overview') { go('index'); return; }
      lastMode = b.dataset.mode;
      go(cur.view.id + '~' + b.dataset.mode);
    });
  });

  function paint(user) {
    var v = cur.view;
    nav.hidden = !v;
    if (!v) {
      document.title = pageTitle;
      return;
    }
    var id = cur.id, i = id ? v.order.get(id) : -1, n = v.cards.length;
    v.panel.replaceChildren(cardCopy(id ? v.cards[i] : v.overview));
    v.el.dataset.mode = mode;
    if (narrow.matches && panelOpen()) setPanel(false, false);
    if (graphish() && v.fitGraph) v.fitGraph();
    if (mode === 'overview' && !$('#runbar')) { var activity = $('.activity-list', v.el); if (!activity.children.length) activity.append(v.overview.cloneNode(true)); }
    $$('[data-mode]', nav).forEach(function (b) { b.setAttribute('aria-current', b.dataset.mode === mode ? 'page' : 'false'); });
    document.body.dataset.mode = mode;
    if (mode === 'graph' && staticPage) { if (cur.id) sideCard(v, cur.id); showDetails(!!cur.id); }
    layoutPanes();
    document.body.dataset.stepPath = id ? v.cards[i].dataset.path || '' : '';
    var requestBox = $('#requests');
    if (requestBox) {
      if (mode === 'detail') v.detail.insertBefore(requestBox, v.panel);
      else if (mode === 'graph') $('.side > .panebtn', v.el).after(requestBox);
      else $('.activity', v.el).prepend(requestBox);
      var target = window.looprailHash().target;
      $$('.request', requestBox).forEach(function (form) {
        form.hidden = mode === 'detail' && (form.dataset.path !== document.body.dataset.stepPath || target && target.indexOf('execution-' + encodeURIComponent(form.dataset.step)) !== 0); });
    }
    // On a phone the detail sits under the graph, so opening one scrolls
    // to it, and leaving it goes back to where the page was.
    if (user && narrow.matches) { window.scrollTo(0, mode === 'detail' ? v.detail.getBoundingClientRect().top + window.scrollY : listY); }
    if (user && mode === 'detail') { var h = $('h2', v.panel); if (h) { h.tabIndex = -1; h.focus({preventScroll:true}); } }
    var wf = only ? pageTitle : v.name + ' - ' + pageTitle;
    document.title = id ? $('.name', v.cards[i]).textContent + ' - ' + wf : wf;
    mark(v);
    if (id) reveal(v, id, user ? motion() : 'auto');

  }

  function motion() { return calm.matches ? 'auto' : 'smooth'; }

  function reads(el, key) {
    return (el.dataset.reads || '').split(' ').indexOf(key) >= 0;
  }

  // lit is what stays clear: the selected step, the steps it is joined to
  // by an edge and, for a looprail step, the steps inside it; or the steps that
  // read the highlighted input.
  function lit(v) {
    var id = cur.id, key = cur.input, on = new Set();
    if (key) {
      v.nodes.forEach(function (n, k) { if (reads(n, key)) on.add(k); });
      return on;
    }
    if (!id) return null;
    on.add(id);
    v.edges.forEach(function (e) {
      if (e.dataset.from === id) on.add(e.dataset.to);
      if (e.dataset.to === id) on.add(e.dataset.from);
    });
    $$('.node', v.nodes.get(id)).forEach(function (n) { on.add(n.dataset.id); });
    return on;
  }

  function mark(v) {
    var id = cur.id, key = cur.input, on = lit(v);
    v.nodes.forEach(function (n, k) {
      // A box that holds a clear box stays clear, so the clear one reads.
      var dim = !!on && !on.has(k) && !$$('.node', n).some(function (d) { return on.has(d.dataset.id); });
      var hl = !!key && on.has(k);
      var item = v.items.get(k), entry = v.entries.get(k);
      n.classList.toggle('sel', k === id);
      n.classList.toggle('dim', dim);
      n.classList.toggle('hl', hl);
      n.setAttribute('aria-pressed', k === id ? 'true' : 'false');
      item.classList.toggle('dim', dim);
      item.classList.toggle('hl', hl);
      if (k === id) entry.setAttribute('aria-current', 'step'); else entry.removeAttribute('aria-current');
    });
    v.edges.forEach(function (e) {
      var hot = !key && !!id && (e.dataset.from === id || e.dataset.to === id);
      var fail = e.classList.contains('fail');
      e.classList.toggle('hot', hot);
      e.classList.toggle('dim', !!on && !hot && !(on.has(e.dataset.from) && on.has(e.dataset.to)));
      e.setAttribute('marker-end', 'url(#arrow' + (fail ? '-fail' : hot ? '-hot' : '') + ')');
    });
    $$('.chip', v.panel).forEach(function (b) {
      b.setAttribute('aria-pressed', b.dataset.input === key ? 'true' : 'false');
    });
    showReaders(v);
  }

  // within scrolls box, and nothing around it, until el is in view.
  function within(box, el, pad, behavior) {
    var b = box.getBoundingClientRect(), r = el.getBoundingClientRect();
    var top = 0, left = 0;
    if (r.top < b.top + pad || r.bottom > b.bottom - pad) {
      top = r.top - b.top - Math.max(pad, (b.height - Math.min(r.height, b.height)) / 2);
    }
    if (r.left < b.left + pad || r.right > b.right - pad) {
      left = r.left - b.left - Math.max(pad, (b.width - Math.min(r.width, b.width)) / 2);
    }
    if (top || left) box.scrollBy({ top: top, left: left, behavior: behavior });
  }

  function reveal(v, id, behavior) {
    var up = v.nodes.get(id).parentNode.closest('.node');
    if (up && !up.classList.contains('expanded')) { openTo(up); if (v.refit) v.refit(); }
    for (var p = v.items.get(id).parentNode; p && p !== v.tree; p = p.parentNode) {
      if (p.tagName === 'DETAILS') p.open = true;
    }
    within(v.graph, v.nodes.get(id), 24, behavior);
    within(v.outline, v.entries.get(id), 56, behavior);
  }

  function showReaders(v) {
    $$('.readers', v.panel).forEach(function (r) { r.remove(); });
    var key = cur.input;
    var btn = key && $$('.chip', v.panel).filter(function (b) { return b.dataset.input === key; })[0];
    if (!btn) return;
    var ids = [];
    v.nodes.forEach(function (n, k) { if (reads(n, key)) ids.push(k); });
    ids.sort(function (a, b) { return v.order.get(a) - v.order.get(b); });
    var box = document.createElement('p');
    box.className = 'readers';
    box.setAttribute('role', 'status');
    box.append(ids.length ? 'Read by ' : 'No step reads it.');
    ids.forEach(function (k, i) {
      if (i) box.append(', ');
      var a = document.createElement('a');
      a.href = '#' + k;
      a.textContent = $('.nm', v.entries.get(k)).textContent;
      box.append(a);
    });
    btn.closest('li').append(box);
  }

  // step does nothing at the overview going back, as the disabled Prev.
  function step(delta) {
    var v = cur.view;
    if (!v) return;
    var i = cur.id ? v.order.get(cur.id) : -1;
    var to = i < 0 ? (delta > 0 ? 0 : -1) : i + delta;
    if (to >= 0 && to < v.cards.length) go(v.cards[to].id, true);
  }


  function mdInline(parent, text) {
    var re = /`([^`]+)`|\*\*([^*]+)\*\*|\*([^*\s][^*]*)\*|\[([^\]]+)\]\(([^)\s]+)\)/g, last = 0, m;
    function add(tag, t) { var e = document.createElement(tag); e.textContent = t; parent.append(e); }
    while ((m = re.exec(text))) {
      if (m.index > last) parent.append(text.slice(last, m.index));
      if (m[1] !== undefined) add('code', m[1]);
      else if (m[2] !== undefined) add('strong', m[2]);
      else if (m[3] !== undefined) add('em', m[3]);
      else if (/^(https?:|#|[^:]*$)/.test(m[5])) { var a = document.createElement('a'); a.textContent = m[4]; a.href = m[5]; parent.append(a); }
      else parent.append(m[0]);
      last = re.lastIndex;
    }
    if (last < text.length) parent.append(text.slice(last));
  }

  // markdown renders a brief's text as headings, lists, quotes, code and
  // paragraphs, building elements from text so nothing in it runs.
  function markdown(text) {
    var root = document.createElement('div'), lines = text.replace(/\r\n?/g, '\n').split('\n'), i = 0;
    function el(tag, inline) { var e = document.createElement(tag); if (inline !== undefined) mdInline(e, inline); root.append(e); return e; }
    while (i < lines.length) {
      var line = lines[i], m;
      if (!line.trim()) { i++; continue; }
      if ((m = /^(```|~~~)/.exec(line))) {
        var code = [];
        for (i++; i < lines.length && lines[i].indexOf(m[1]) !== 0; i++) code.push(lines[i]);
        i++;
        el('pre').textContent = code.join('\n');
      } else if ((m = /^(#{1,6})\s+(.*)$/.exec(line))) { el('h' + Math.min(m[1].length + 3, 6), m[2]); i++; }
      else if (/^(-{3,}|\*{3,})\s*$/.test(line)) { el('hr'); i++; }
      else if (/^>/.test(line)) {
        var quote = [];
        for (; i < lines.length && /^>/.test(lines[i]); i++) quote.push(lines[i].replace(/^>\s?/, ''));
        el('blockquote').append(markdown(quote.join('\n')));
      } else if (/^\s*([-*+]|\d+[.)])\s+/.test(line)) {
        var list = el(/^\s*\d/.test(line) ? 'ol' : 'ul'), li = null;
        for (; i < lines.length && lines[i].trim(); i++) {
          var item = /^\s*(?:[-*+]|\d+[.)])\s+(.*)$/.exec(lines[i]);
          if (item) { li = document.createElement('li'); list.append(li); mdInline(li, item[1]); }
          else if (li) li.append(' ' + lines[i].trim());
          else break;
        }
      } else {
        var para = [];
        for (; i < lines.length && lines[i].trim() && !/^(```|~~~|#{1,6}\s|>|\s*([-*+]|\d+[.)])\s)/.test(lines[i]); i++) para.push(lines[i].trim());
        el('p', para.join(' '));
      }
    }
    return root;
  }

  function briefScreen(copy) {
    var sec = $('.sec.brief', copy);
    if (!sec || !sec.requestFullscreen) return;
    var b = document.createElement('button');
    b.type = 'button'; b.className = 'btn briefscreen'; b.textContent = 'Full screen';
    b.addEventListener('click', function () {
      if (document.fullscreenElement === sec) document.exitFullscreen(); else sec.requestFullscreen();
    });
    sec.addEventListener('fullscreenchange', function () { b.textContent = document.fullscreenElement === sec ? 'Exit full screen' : 'Full screen'; });
    $('h3', sec).after(b);
  }

  function cardCopy(src) {
    var copy = src.cloneNode(true);
    copy.removeAttribute('id');
    var brief = $('.brieftext', copy);
    if (brief) { var md = markdown(brief.textContent); md.className = 'brieftext md'; brief.replaceWith(md); briefScreen(copy); }
    return copy;
  }

  // sideCard shows the picked step's card beside the graph, with the same
  // detail as its own view.
  function sideCard(v, id) {
    var box = $('.sidecard', v.el);
    if (!box) { box = document.createElement('div'); box.className = 'sidecard'; $('.side > .panebtn', v.el).after(box); }
    var copy = cardCopy(v.cards[v.order.get(id)]);
    $$('[id]', copy).forEach(function (e) { e.removeAttribute('id'); });
    box.replaceChildren(copy);
  }

  // pick selects box n in the graph, and Step view opens it; with a step's
  // detail open it opens the box's detail instead. The live page may take
  // the pick, to deal the step's executions or open its failure.
  function pick(n) {
    var v = cur.view, item = n.dataset.item, id = item === undefined ? n.dataset.id : n.dataset.parent;
    if (!v || !v.order.has(id)) return;
    selectedID = cur.id = id;
    mark(v);
    v.stepButton();
    var e = new CustomEvent('looprail-pick', { cancelable: true, detail: { id: id, path: n.dataset.path || n.dataset.of || '', item: item === undefined ? null : +item, mode: mode } });
    if (!document.dispatchEvent(e)) return;
    if (mode === 'detail') go(id, true);
    else if (mode === 'graph') { sideCard(v, id); showDetails(true); }
  }

  function deselect(v) {
    selectedID = cur.id = null;
    mark(v);
    v.stepButton();
    showDetails(false);
  }

  // looprailGraph is what the live page drives the graph by. unwrapped lays
  // it out in one row, as Go draws it, for the test that compares the two.
  window.looprailGraph = {
    reveal: function (ids, focus) { if (cur.view && cur.view.reveal) cur.view.reveal(ids, focus); },
    unwrapped: function () { if (cur.view) layoutGraph($('svg.flow', cur.view.graph), 0, 0); },
    // resized lays the graph out again after the live page changed the
    // size of a box.
    resized: function () { views.forEach(function (v) { if (v.refit) v.refit(); }); }
  };

  function toggleOf(n) { return $(':scope > .toggle', n); }

  function setOpen(n, open) {
    var t = toggleOf(n);
    n.classList.toggle('expanded', open);
    var group = $$('.tree li.group', n.closest('.view')).filter(function (li) { return li.dataset.id === n.dataset.id; })[0];
    if (group) $(':scope > details', group).open = open;
    t.setAttribute('aria-expanded', open ? 'true' : 'false');
    t.setAttribute('aria-label', (open ? 'Close' : 'Open') + ' the looprail ' + $(':scope > a .nname', n).textContent + ' runs');
  }

  // openTo opens every looprail step that holds n, and n when it is one.
  function openTo(n) {
    for (var p = n; p; p = p.parentNode.closest('.node')) if (toggleOf(p)) setOpen(p, true);
  }

  // layoutGraph lays the graph out for a box cw by ch: in one row when it
  // fits, and otherwise wrapped into the rows that show it largest. With
  // no box it keeps one row, as Go draws it.
  function layoutGraph(svg, cw, ch) {
    var K = JSON.parse(svg.dataset.layout), fl = $('.fl', svg), best = Infinity;
    var score = function (f) { return Math.min(cw / (f.w + 2 * K.framePad), ch / (f.h + 2 * K.framePad), 1.5); };
    if (cw > 0 && ch > 0) {
      var one = relayout(fl, K, Infinity), top = score(one);
      for (var k = 2; k <= 8; k++) {
        var f = relayout(fl, K, one.w / k), s = score(f);
        if (s > top * 1.08) { top = s; best = one.w / k; }
      }
    }
    var size = relayout(fl, K, best);
    var vw = size.w + 2 * K.framePad, vh = size.h + 2 * K.framePad;
    svg.setAttribute('viewBox', '0 0 ' + vw + ' ' + vh);
    svg.setAttribute('width', vw);
    svg.setAttribute('height', vh);
    return [vw, vh];
  }

  // relayout lays the boxes of the picture fl out as layout in graph.go
  // does, with each looprail step open or closed as it is now, and returns its
  // size. Columns that would pass maxW wrap into another row below, read
  // left to right like text: a needs edge to the next row runs through the
  // gap between the rows, and an on_fail edge to another row runs down the
  // left of the picture. With nothing wrapped it draws what Go drew, which
  // navigation.js checks, so a change to one is a change to both.
  function relayout(fl, K, maxW) {
    var trunc = Math.trunc, max = Math.max, min = Math.min;
    var recs = $$(':scope > .node', fl).map(function (n) {
      var r = { el: n, id: n.dataset.id, layer: +n.dataset.layer, w: +n.dataset.w, h: +n.dataset.h, x: 0, y: 0,
        needs: (n.dataset.needs || '').split(' ').filter(Boolean), fail: n.dataset.fail || '', label: n.dataset.failLabel || '' };
      var sub = $(':scope > .sub', n);
      if (sub && n.classList.contains('expanded')) {
        var inner = relayout($(':scope > .fl', sub), K, maxW - 2 * K.runInset);
        r.w = max(r.w, inner.w + 2 * K.runInset);
        sub.setAttribute('transform', 'translate(' + trunc((r.w - inner.w) / 2) + ',' + r.h + ')');
        r.h += inner.h + K.runInset;
      }
      return r;
    });
    if (!recs.length) { fl.setAttribute('transform', 'translate(0,0)'); return { w: 0, h: 0 }; }
    var widths = [], band = [], bands = 1, run = -K.colGap;
    recs.forEach(function (r) { widths[r.layer] = max(widths[r.layer] || 0, r.w); });
    for (var l = 0; l < widths.length; l++) {
      widths[l] = widths[l] || 0;
      if (l > 0 && run + K.colGap + widths[l] > maxW) { bands++; run = -K.colGap; }
      run += K.colGap + widths[l];
      band[l] = bands - 1;
    }
    var byId = new Map(), slots = new Map(), cols = [], chains = [];
    function add(s) { while (cols.length <= s.layer) cols.push([]); cols[s.layer].push(s); return s; }
    function mid(s) { return s.y + trunc(s.h / 2); }
    recs.forEach(function (r) { byId.set(r.id, r); slots.set(r.id, add({ n: r, layer: r.layer, h: r.h, y: 0, preds: [] })); });
    recs.forEach(function (r) {
      var to = slots.get(r.id);
      r.needs.forEach(function (id) {
        var from = slots.get(id);
        if (!from) return;
        var c = [from];
        if (band[from.layer] === band[to.layer]) for (var l = from.layer + 1; l < to.layer; l++) c.push(add({ layer: l, h: K.passH, y: 0, preds: [] }));
        c.push(to);
        for (var k = 1; k < c.length; k++) c[k].preds.push(c[k - 1]);
        chains.push(c);
      });
    });
    var heights = [], bandH = [], bandW = [], colX = [], colW = [], x = 0;
    for (var b = 0; b < bands; b++) { bandH[b] = 0; bandW[b] = 0; }
    cols.forEach(function (col, l) {
      heights[l] = -K.rowGap;
      col.forEach(function (s) { heights[l] += s.h + K.rowGap; });
      bandH[band[l]] = max(bandH[band[l]], heights[l]);
    });
    cols.forEach(function (col, l) {
      if (l > 0 && band[l] !== band[l - 1]) x = 0;
      if (l > 0) {
        var at = new Map();
        col.forEach(function (s) { var sum = 0; s.preds.forEach(function (p) { sum += mid(p); }); at.set(s, trunc(sum / max(s.preds.length, 1))); });
        col.sort(function (a, b) { return at.get(a) - at.get(b); });
      }
      var w = 0;
      col.forEach(function (s) { if (s.n) w = max(w, s.n.w); });
      var y = trunc((bandH[band[l]] - heights[l]) / 2);
      col.forEach(function (s) { s.y = y; if (s.n) { s.n.x = x + trunc((w - s.n.w) / 2); s.n.y = y; } y += s.h + K.rowGap; });
      colX.push(x); colW.push(w); x += w + K.colGap;
      bandW[band[l]] = colX[l] + w;
    });
    // Each on_fail edge takes a lane above or below its row, or, to another
    // row, one below its own row and one above the other; the gap between
    // two rows holds their lanes and the passage of the needs edges.
    var loops = [], lanes = [], cross = 0;
    for (b = 0; b < bands; b++) lanes.push([0, 0]);
    recs.forEach(function (src) {
      var dst = src.fail && byId.get(src.fail);
      if (!dst) return;
      var sb = band[src.layer], db = band[dst.layer];
      if (sb === db) {
        var above = 2 * (src.y + trunc(src.h / 2)) < bandH[sb], side = above ? 0 : 1;
        loops.push({ src: src, dst: dst, above: above, lane: lanes[sb][side]++ });
      } else loops.push({ src: src, dst: dst, below: lanes[sb][1]++, over: lanes[db][0]++, left: cross++ });
    });
    var tops = [0], passes = [];
    for (b = 0; b < bands; b++) {
      var bottom = tops[b] + bandH[b];
      passes[b] = bottom + K.failGap + lanes[b][1] * K.laneGap;
      if (b + 1 < bands) tops[b + 1] = passes[b] + K.failGap + lanes[b + 1][0] * K.laneGap + K.failGap;
    }
    cols.forEach(function (col, l) { col.forEach(function (s) { s.y += tops[band[l]]; if (s.n) s.n.y = s.y; }); });
    var W = max.apply(null, bandW), H = tops[bands - 1] + bandH[bands - 1], ds = [], labels = [];
    function bez(x1, y1, x2, y2) { var dx = trunc((x2 - x1) / 2); return ' C ' + (x1 + dx) + ' ' + y1 + ' ' + (x2 - dx) + ' ' + y2 + ' ' + x2 + ' ' + y2; }
    function dist(a, b) { return max(a[0] - b[0], b[0] - a[0], a[1] - b[1], b[1] - a[1]); }
    function toward(f, t, r) { var st = function (a, b) { return b > a ? a + r : b < a ? a - r : a; }; return [st(f[0], t[0]), st(f[1], t[1])]; }
    function orth(pts) {
      var d = 'M ' + pts[0][0] + ' ' + pts[0][1];
      for (var i = 1; i < pts.length - 1; i++) {
        var p = pts[i - 1], c = pts[i], n = pts[i + 1], r = min(K.corner, trunc(dist(p, c) / 2), trunc(dist(c, n) / 2));
        var a = toward(c, p, r), z = toward(c, n, r);
        d += ' L ' + a[0] + ' ' + a[1] + ' Q ' + c[0] + ' ' + c[1] + ' ' + z[0] + ' ' + z[1];
      }
      var last = pts[pts.length - 1];
      return d + ' L ' + last[0] + ' ' + last[1];
    }
    var into = new Map();
    chains.forEach(function (c, k) { var d = c[c.length - 1]; if (!into.has(d)) into.set(d, []); into.get(d).push(k); });
    function before(k) { return mid(chains[k][chains[k].length - 2]); }
    into.forEach(function (list) { list.sort(function (a, b) { return before(a) - before(b); }); });
    var minX = 0, maxX = W, minY = 0, maxY = H;
    chains.forEach(function (c, k) {
      var dst = c[c.length - 1], list = into.get(dst), i = list.indexOf(k);
      var spread = min(dst.h - 16, 14 * (list.length - 1)), ty = mid(dst);
      if (list.length > 1) ty = mid(dst) - trunc(spread / 2) + trunc(spread * i / (list.length - 1));
      var src = c[0].n, px = src.x + src.w, py = mid(c[0]), d = 'M ' + px + ' ' + py;
      if (band[src.layer] !== band[dst.layer]) {
        var gx = colX[src.layer] + colW[src.layer] + trunc(K.colGap / 2), hx = colX[dst.layer] - trunc(K.colGap / 2), pass = passes[band[src.layer]];
        ds.push(orth([[px, py], [gx, py], [gx, pass], [hx, pass], [hx, ty], [dst.n.x, ty]]));
        minX = min(minX, hx - 2);
        return;
      }
      c.slice(1, -1).forEach(function (s) { var sx = colX[s.layer]; d += bez(px, py, sx, mid(s)); px = sx + colW[s.layer]; py = mid(s); d += ' L ' + px + ' ' + py; });
      ds.push(d + bez(px, py, dst.n.x, ty));
    });
    var tracks = new Map();
    function track(tx, dir) { var t = (tracks.get(tx) || 0) + 1; tracks.set(tx, t); return tx + dir * K.gapStep * t; }
    loops.forEach(function (o) {
      var src = o.src, dst = o.dst, sb = band[src.layer], db = band[dst.layer], text = trunc(Array.from(src.label).length * K.kindSize * 3 / 5);
      var out = track(colX[src.layer] + colW[src.layer], 1), back = track(colX[dst.layer], -1), lx, ly;
      if (o.left === undefined) {
        var lane = o.above ? tops[sb] - K.failGap - o.lane * K.laneGap : tops[sb] + bandH[sb] + K.failGap + o.lane * K.laneGap;
        var sy = o.above ? src.y + trunc(src.h / 4) : src.y + trunc(src.h * 3 / 4), ty = o.above ? dst.y + trunc(dst.h / 4) : dst.y + trunc(dst.h * 3 / 4);
        ds.push(orth([[src.x + src.w, sy], [out, sy], [out, lane], [back, lane], [back, ty], [dst.x, ty]]));
        lx = min(back, out) + K.corner + 4; ly = o.above ? lane - 5 : lane + 13;
        minX = min(minX, back - 2);
        minY = min(minY, lane - K.laneGap + 4); maxY = max(maxY, lane + K.laneGap - 4);
      } else {
        var down = tops[sb] + bandH[sb] + K.failGap + o.below * K.laneGap, up = tops[db] - K.failGap - o.over * K.laneGap;
        var left = -K.failGap - o.left * K.laneGap;
        ds.push(orth([[src.x + src.w, src.y + trunc(src.h * 3 / 4)], [out, src.y + trunc(src.h * 3 / 4)], [out, down], [left, down], [left, up], [back, up], [back, dst.y + trunc(dst.h / 4)], [dst.x, dst.y + trunc(dst.h / 4)]]));
        lx = left + K.corner + 4; ly = down + 13;
        minX = min(minX, left - 2);
        minY = min(minY, up - K.laneGap + 4); maxY = max(maxY, down + K.laneGap - 4);
      }
      labels.push([lx, ly]);
      maxX = max(maxX, out + 2, lx + text);
    });
    recs.forEach(function (r) {
      r.el.setAttribute('transform', 'translate(' + r.x + ',' + r.y + ')');
      var box = $(':scope > .box', r.el), t = toggleOf(r.el), st = $(':scope > .nstat', r.el), many = $(':scope > .ncount', r.el);
      box.setAttribute('width', r.w);
      box.setAttribute('height', r.h);
      if (t) t.setAttribute('transform', 'translate(' + (r.w - K.nodePadX - 20) + ',7)');
      if (st) st.setAttribute('x', r.w - 10);
      if (many) many.setAttribute('x', r.w);
    });
    $$(':scope > .e', fl).forEach(function (e, i) { e.setAttribute('d', ds[i]); });
    $$(':scope > .elabel', fl).forEach(function (t, i) { t.setAttribute('x', labels[i][0]); t.setAttribute('y', labels[i][1]); });
    fl.setAttribute('transform', 'translate(' + -minX + ',' + -minY + ')');
    return { w: maxX - minX, h: maxY - minY };
  }

  if (picker) picker.addEventListener('change', function () { go(picker.value === 'index' ? 'index' : picker.value + '~graph'); });

  function wire(v) {
    $('.detail-back', v.el).addEventListener('click', back);
    // In Graph a step picked from the list is picked as its box is, so its
    // card opens in the details beside the graph.
    v.tree.addEventListener('click', function (e) {
      var a = e.target.closest('a.entry'), li = a && a.closest('li'), n = li && v.nodes.get(li.dataset.id);
      if (!n || mode !== 'graph' || !staticPage || e.button || e.metaKey || e.ctrlKey || e.shiftKey) return;
      e.preventDefault();
      pick(n);
      reveal(v, n.dataset.id, motion());
      if (narrow.matches) setPanel(false, false);
      if (paneShown('graph')) $('[data-graph="focus"]', v.el).click();
    });
    v.statusFilter.addEventListener('change', function () { applyFilter(v); });
    var svg = $('svg.flow', v.graph), graphGroup = null, zoom = 1;
    $$('.node.nest', v.graph).forEach(function (n) { if (toggleOf(n)) setOpen(n, false); });
    layoutGraph(svg);
    // graphView lays the graph out, fits the whole of it, or of the group
    // drilled into, in the box at zoom 1, and centres it there; keep holds
    // the point at the middle of the box where it was.
    function graphView(keep) {
      if (graphGroup) openTo(graphGroup);
      var size = layoutGraph(svg, v.graph.clientWidth - 28, v.graph.clientHeight - 28), vb = [0, 0, size[0], size[1]];
      if (graphGroup) {
        var bounds = graphGroup.getBBox(), matrix = svg.getCTM().inverse().multiply(graphGroup.getCTM());
        var point = new DOMPoint(bounds.x, bounds.y).matrixTransform(matrix);
        vb = [point.x - 20, point.y - 20, bounds.width + 40, bounds.height + 40];
      }
      svg.setAttribute('viewBox', vb.join(' '));
      var g = v.graph, cx = .5, cy = .5;
      if (keep) { cx = (g.scrollLeft + g.clientWidth / 2) / (g.scrollWidth || 1); cy = (g.scrollTop + g.clientHeight / 2) / (g.scrollHeight || 1); }
      var cw = g.clientWidth - 28, ch = g.clientHeight - 28;
      var fit = Math.min(cw / vb[2], ch > 0 ? ch / vb[3] : Infinity, 1.5);
      svg.style.width = vb[2] * fit * zoom + 'px';
      svg.style.height = vb[3] * fit * zoom + 'px';
      g.scrollLeft = cx * g.scrollWidth - g.clientWidth / 2;
      g.scrollTop = cy * g.scrollHeight - g.clientHeight / 2;
    }
    v.fitGraph = function () { graphView(false); v.stepButton(); };
    v.refit = function () { if (graphish() && cur.view === v) graphView(true); else layoutGraph(svg); };
    var stepButton = $('[data-graph="step"]', v.el);
    v.stepButton = function () {
      var c = selectedID && v.order.has(selectedID) && v.cards[v.order.get(selectedID)];
      stepButton.disabled = !c;
      stepButton.textContent = c ? 'Step view: ' + $('.name', c).textContent : 'Step view';
    };
    // The box changes size with the window, and on the live page with what
    // runs under it; the graph keeps the point it centred.
    // Refitting can add or drop scrollbars, which resizes the box again, so
    // it waits a frame and skips a size it already fitted.
    var fitted = '';
    if (window.ResizeObserver) new ResizeObserver(function (entries) {
      var r = entries[0].contentRect, size = Math.round(r.width) + 'x' + Math.round(r.height);
      if (size === fitted || !graphish() || cur.view !== v) return;
      fitted = size;
      requestAnimationFrame(function () { graphView(true); });
    }).observe(v.graph);
    // reveal opens the looprail steps that hold the boxes ids, and fits the
    // graph again when that opened any. With focus it zooms until those
    // boxes fill the view, as far as the graph's own fit allows, and
    // centres them, so following a run shows what runs rather than all of it.
    v.reveal = function (ids, focus) {
      var shut = $$('.node.nest:not(.expanded)', v.graph).length;
      var boxes = ids.map(function (id) { return v.nodes.get(id); }).filter(Boolean);
      boxes.forEach(function (n) { var up = n.parentNode.closest('.node'); if (up) openTo(up); });
      if (!focus || !boxes.length || !graphish()) {
        if ($$('.node.nest:not(.expanded)', v.graph).length !== shut) graphView(zoom !== 1);
        return;
      }
      graphGroup = null; zoom = 1; graphView(false);
      var g = v.graph, r = union(boxes), scale = svg.getBoundingClientRect().width / svg.viewBox.baseVal.width;
      var most = 1 / scale;
      zoom = Math.max(1, Math.min(most, (g.clientWidth - 60) / (r.width + 1), (g.clientHeight - 60) / (r.height + 1)));
      graphView(false);
      r = union(boxes);
      var b = g.getBoundingClientRect();
      g.scrollLeft += r.left + r.width / 2 - (b.left + b.width / 2);
      g.scrollTop += r.top + r.height / 2 - (b.top + b.height / 2);
    };
    function union(boxes) {
      var l = Infinity, t = Infinity, r = -Infinity, btm = -Infinity;
      boxes.forEach(function (n) { var x = n.getBoundingClientRect(); l = Math.min(l, x.left); t = Math.min(t, x.top); r = Math.max(r, x.right); btm = Math.max(btm, x.bottom); });
      return { left: l, top: t, width: r - l, height: btm - t };
    }
    function toggle(n) {
      var open = !n.classList.contains('expanded');
      setOpen(n, open);
      if (!open && graphGroup && n.contains(graphGroup)) graphGroup = n === graphGroup ? n.parentNode.closest('.node') : n;
      graphView(zoom !== 1);
      if (zoom !== 1) within(v.graph, n, 24, 'auto');
    }
    v.tree.addEventListener('toggle', function (e) {
      var li = e.target.closest('li.group'), n = li && v.nodes.get(li.dataset.id);
      if (n && toggleOf(n) && n.classList.contains('expanded') !== e.target.open) toggle(n);
    }, true);
    var drill = document.createElement('select'); drill.setAttribute('aria-label', 'Drill into a run group');
    var rootOption = document.createElement('option'); rootOption.value = ''; rootOption.textContent = 'Whole graph'; drill.append(rootOption);
    v.nodes.forEach(function (n, id) { if (!n.classList.contains('nest')) return;
      var option = document.createElement('option'); option.value = id; option.textContent = n.dataset.path || n.getAttribute('aria-label'); drill.append(option);
    });
    $('.graph-tools', v.el).append(drill);
    drill.addEventListener('change', function () { graphGroup = v.nodes.get(drill.value) || null; zoom = 1; graphView(); });
    $$('[data-graph]', v.el).forEach(function (b) { b.addEventListener('click', function () {
      var keep = b.dataset.graph === 'in' || b.dataset.graph === 'out';
      if (b.dataset.graph === 'in') zoom *= 1.25;
      if (b.dataset.graph === 'out') zoom /= 1.25;
      if (b.dataset.graph === 'fit') zoom = 1;
      if (b.dataset.graph === 'focus') graphGroup = v.nodes.get(selectedID) || graphGroup;
      if (b.dataset.graph === 'parent') { graphGroup = graphGroup && graphGroup.parentNode.closest('.node'); }
      if (b.dataset.graph === 'step') { if (selectedID && v.order.has(selectedID)) go(selectedID); return; }
      graphView(keep);
    }); });
    v.graph.addEventListener('dblclick', function (e) { var n = !e.target.closest('.toggle') && e.target.closest('.node.nest'); if (n) { graphGroup = n; zoom = 1; graphView(); } });
    v.panel.addEventListener('click', function (e) {
      var b = e.target.closest('.chip');
      if (!b) return;
      cur.input = cur.input === b.dataset.input ? null : b.dataset.input;
      mark(v);
    });
    v.graph.addEventListener('click', function (e) {
      var n = e.target.closest('.node'), t = e.target.closest('.toggle');
      if (!n && !moved && mode === 'graph' && cur.id && !e.target.closest('.toggle')) { deselect(v); return; }
      if (!n || moved) return;
      e.preventDefault();
      e.stopPropagation();
      if (t) toggle(t.parentNode); else pick(n);
    });
    v.graph.addEventListener('keydown', function (e) {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      var n = e.target.closest('.node'), t = e.target.closest('.toggle');
      if (t && t === e.target) { e.preventDefault(); toggle(t.parentNode); }
      else if (n && n === e.target) { e.preventDefault(); pick(n); }
    });
    v.graph.addEventListener('pointerdown', function (e) {
      if (e.button !== 0 || e.pointerType !== 'mouse') return;
      drag = { graph: v.graph, x: e.clientX, y: e.clientY, left: v.graph.scrollLeft, top: v.graph.scrollTop };
      moved = false;
    });
    v.filter.addEventListener('input', function () { applyFilter(v); });
    v.filter.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && v.filter.value) {
        v.filter.value = '';
        applyFilter(v);
        e.stopPropagation();
      } else if (e.key === 'Enter') {
        var q = query(v);
        var first = $$('li', v.tree).filter(function (li) { return !li.hidden && li.dataset.text.indexOf(q) >= 0; })[0];
        if (first) go(first.dataset.id);
      }
    });
  }

  window.addEventListener('pointermove', function (e) {
    if (!drag) return;
    var dx = e.clientX - drag.x, dy = e.clientY - drag.y;
    if (!moved && Math.abs(dx) + Math.abs(dy) < 5) return;
    moved = true;
    drag.graph.classList.add('drag');
    drag.graph.scrollLeft = drag.left - dx;
    drag.graph.scrollTop = drag.top - dy;
  });
  window.addEventListener('pointerup', function () {
    if (drag) drag.graph.classList.remove('drag');
    drag = null;
    setTimeout(function () { moved = false; }, 0);
  });

  function query(v) { return v.filter.value.trim().toLowerCase(); }

  function walk(ul, q, all, st) {
    var any = false;
    Array.prototype.forEach.call(ul.children, function (li) {
      var own = (all || li.dataset.text.indexOf(q) >= 0) && (!st || li.dataset.status === st);
      var sub = $(':scope > details > ul', li);
      var kids = sub ? walk(sub, q, own, st) : false;
      li.hidden = !(own || kids);
      if (sub && q && kids) sub.parentNode.open = true;
      any = any || own || kids;
    });
    return any;
  }

  function applyFilter(v) {
    var q = query(v), matched = walk(v.tree, q, !q, v.statusFilter.value);
    // The live page's execution list replaces the tree and says itself when nothing matches.
    if (!$('.execution-tree', v.outline)) v.nomatch.hidden = matched || !q;
  }

  // keeps is where a key belongs to the element: typing, a summary that
  // toggles, a pre to read, or anything that scrolls sideways.
  function keeps(t) {
    if (!(t instanceof Element) || t === document.body) return false;
    if (t.closest('input, textarea, select, summary, pre, [contenteditable]:not([contenteditable="false"])')) return true;
    var s = getComputedStyle(t);
    return /auto|scroll/.test(s.overflowX) && t.scrollWidth > t.clientWidth;
  }

  document.addEventListener('keydown', function (e) {
    if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || keeps(e.target)) return;
    var v = cur.view;
    if (!e.shiftKey && (e.key === 'ArrowRight' || e.key === 'j')) step(1);
    else if (!e.shiftKey && (e.key === 'ArrowLeft' || e.key === 'k')) step(-1);
    else if (e.key === 'Escape' && narrow.matches && panelOpen()) setPanel(false, false);
    else if (e.key === 'Escape' && v) back();
    else if (e.key === '/' && v) { if (mode === 'overview') go(v.id + '~graph'); setPanel(true, false); v.filter.focus(); }
    else return;
    e.preventDefault();
  });

  document.addEventListener('looprail-update', function () { views.forEach(applyFilter); });
  document.addEventListener('click', function (e) { if (mode !== 'detail' && e.target.closest('a[href^="#step-"]')) listY = window.scrollY; }, true);
  window.addEventListener('hashchange', function () { route(true); });
  route(false);
});
