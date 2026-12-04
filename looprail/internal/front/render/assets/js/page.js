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
// looprailTab holds the base of the tab's text, what comes after the step
// or mode: the run's title once the live page has one, else the page's
// name, the template's title until the live page names its looprail. text
// is the tab's text for the base, the one place the page adds - looprail,
// and paint, which page.js sets once it routes, puts the step or mode
// before it. lead, how the run ended once the live page knows it, comes
// first of all, which whole adds.
window.looprailTab = (function () {
  var SUFFIX = ' - looprail', t = document.title;
  var tab = {
    name: t.slice(-SUFFIX.length) === SUFFIX ? t.slice(0, -SUFFIX.length) : t,
    title: '',
    lead: '',
    text: function (base) { return base + SUFFIX; },
    whole: function (text) { return tab.lead ? tab.lead + ' · ' + text : text; },
    base: function () { return tab.title || tab.name; },
    paint: function () { document.title = tab.whole(tab.text(tab.base())); }
  };
  return tab;
})();
// looprailTabTitle(title) sets the run's title as the base of the tab's
// text, and an empty title brings back the page's name. looprailTabName
// (name) sets that name, as the live page does with its looprail's. Each
// takes the bare text, keeping what comes before it.
window.looprailTabTitle = function (title) {
  var T = window.looprailTab;
  if ((title || '') === T.title) return;
  T.title = title || '';
  T.paint();
};
window.looprailTabName = function (name) {
  var T = window.looprailTab;
  if (!name || name === T.name) return;
  T.name = name;
  T.paint();
};
// looprailTabLead(lead) sets what leads the tab's text, as how the run
// ended, and an empty lead drops it.
window.looprailTabLead = function (lead) {
  var T = window.looprailTab;
  if ((lead || '') === T.lead) return;
  T.lead = lead || '';
  T.paint();
};
// page.js routes between the views of a looprail: its Line, the detail of
// one step beside the list of its steps, its Setup, its State when it
// keeps state and, on a live page, its Ask Operator.
window.LooprailKit.ready(function () {
  'use strict';
  var $ = function (sel, root) { return (root || document).querySelector(sel); };
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };

  var index = document.getElementById('index');
  var line = window.looprailLine;
  var mode = 'line';
  // depth is how many history entries the detail is past the line it was
  // opened from, kept in each entry's state so the in-page Back can return
  // there rather than add an entry; 0 when it was not opened from the line.
  var depth = 0, routed = false;
  var titles = $$('.top .title, .top .modes');
  var narrow = window.matchMedia('(max-width: 899px)');
  var calm = window.matchMedia('(prefers-reduced-motion: reduce)');
  // Every lookup by an id from the page or the address is a Map, so an id
  // such as constructor or __proto__ finds nothing rather than a built-in.
  var views = new Map(), owner = new Map();
  var cur = { view: null, id: null, input: null };
  // The step list beside a step's details: shown or hidden on a desktop, as
  // the person last left it, and a drawer over the details on a phone that
  // starts closed.
  var panelKey = 'looprail-step-panel', scrim = document.createElement('div');
  scrim.className = 'scrim';
  scrim.hidden = true;
  document.body.append(scrim);
  function storedPanel() { try { return localStorage.getItem(panelKey) !== 'hidden'; } catch (e) { return true; } }
  function setPanel(open, remember) {
    document.body.dataset.panel = open ? 'shown' : 'hidden';
    document.body.dataset.hide = open ? '' : 'left';
    scrim.hidden = !(open && narrow.matches && mode === 'detail');
    $$('button[data-panel]').forEach(function (b) { b.setAttribute('aria-expanded', open ? 'true' : 'false'); b.textContent = open ? 'Hide steps' : 'Show steps'; });
    $$('button[data-pane]').forEach(function (b) {
      b.setAttribute('aria-pressed', open ? 'true' : 'false');
      b.title = b.ariaLabel = (open ? 'Hide' : 'Show') + ' Steps';
    });
    if (remember && !narrow.matches) { try { localStorage.setItem(panelKey, open ? 'shown' : 'hidden'); } catch (e) { /* the choice lasts until the page reloads */ } }
  }
  function panelOpen() { return document.body.dataset.panel === 'shown'; }
  setPanel(!narrow.matches && storedPanel(), false);
  narrow.addEventListener('change', function () { setPanel(!narrow.matches && storedPanel(), false); });
  scrim.addEventListener('click', function () { setPanel(false, false); });
  $$('button[data-panel], button[data-pane]').forEach(function (b) { b.addEventListener('click', function () { setPanel(!panelOpen(), true); }); });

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
      cards: $$('.cards > .card', el), order: new Map(), items: new Map(), entries: new Map(), edges: [],
      outline: $('.outline', el), detail: $('.detail', el), panel: $('.panel', el), filter: $('.filter', el),
      tree: $('.tree', el), nomatch: $('.nomatch', el), text: new Map()
    };
    v.cards.forEach(function (c, i) { v.order.set(c.id, i); });
    // The steps a step is joined to, by needs or on_fail, from the steps
    // the Line view reads.
    $$('.stepdata li[data-id]', el).forEach(function (s) {
      (s.dataset.needs || '').split(' ').filter(Boolean).forEach(function (n) { v.edges.push({ from: n, to: s.dataset.id }); });
      if (s.dataset.fail) v.edges.push({ from: s.dataset.id, to: s.dataset.fail });
    });
    // The filter searches a step's brief as well as its name and description.
    $$('li', v.tree).forEach(function (li) {
      var card = document.getElementById(li.dataset.id), brief = card && $('.brieftext', card);
      v.items.set(li.dataset.id, li);
      v.entries.set(li.dataset.id, $('a.entry', li));
      v.text.set(li.dataset.id, li.dataset.text + (brief ? '\n' + brief.textContent.toLowerCase() : ''));
    });
    wire(v);
    return v;
  }

  function show(v, id, user) {
    cur.view = v;
    cur.id = v && id && v.order.has(id) ? id : null;
    cur.input = null;
    views.forEach(function (o) { o.el.hidden = o !== v; });
    if (index) index.hidden = !!v;
    var key = v ? v.id : 'index';
    titles.forEach(function (t) { t.hidden = t.dataset.view !== key; });
    paint(user);
  }

  // The modes an address can name. Graph, and Steps before it folded into
  // Graph, were views of their own, and Overview came before the Line view:
  // an address that names one of them opens the Line. Setup opens the
  // agents, decision models and limits the looprail runs with, State, where
  // the view offers it, the state the run keeps or the looprail declares,
  // and, on a live page that offers it, Operator the Ask Operator view.
  var modes = ['line', 'setup', 'state', 'operator', 'graph', 'steps', 'overview'];

  // offers is whether the header of the view v has a link to its view of
  // mode, shown or not yet: on a live page, or on a page looprail render
  // wrote, State for a looprail that keeps state.
  function offers(v, mode) {
    return $$('.modes[data-view]').some(function (n) { return n.dataset.view === v.id && !!$('[data-to="' + mode + '"]', n); });
  }

  function route(user) {
    var parts = window.looprailHash(), id = parts.id, whole = parts.id + '~' + parts.mode;
    // A folder's step ids hold a ~ themselves, as checks~list, so an
    // address that is not a view's mode names a step when the whole of it is one.
    if (parts.mode && modes.indexOf(parts.mode) < 0 && owner.has(whole)) id = whole;
    var v = owner.get(id) || only;
    var prevMode = mode, prevView = cur.view, prevDepth = depth;
    mode = v && v.order.has(id) ? 'detail' : v && parts.mode === 'setup' ? 'setup' : v && (parts.mode === 'state' || parts.mode === 'operator') && offers(v, parts.mode) ? parts.mode : 'line';
    depth = 0;
    if (mode === 'detail') {
      var st = history.state;
      if (!st || typeof st.depth !== 'number') {
        var fromLine = routed && prevView === v;
        st = { depth: !fromLine ? 0 : prevMode !== 'detail' ? 1 : prevDepth > 0 ? prevDepth + 1 : 0 };
        history.replaceState(st, '', location.href);
      }
      depth = st.depth;
    }
    routed = true;
    show(v, v && id !== v.id ? id : null, user);
    document.dispatchEvent(new Event('looprail-navigation'));
  }

  // go selects through the address, so the selection is a link and survives
  // a reload. Stepping replaces the entry rather than adding one.
  function go(id, replace) {
    if (replace) {
      history.replaceState(mode === 'detail' ? history.state : { depth: 0 }, '', '#' + id);
      route(true);
    } else if (location.hash === '#' + id) {
      route(true);
    } else {
      location.hash = id;
    }
  }

  // back returns to the line the detail was opened from, so the browser's
  // Back from there leaves the line rather than reopening the detail. A
  // detail opened from a link has no line behind it and opens the line.
  function back() {
    if (!cur.view) return;
    if (mode === 'detail' && depth > 0) history.go(-depth);
    else go(cur.view.id + '~line', mode === 'detail');
  }

  function paint(user) {
    var v = cur.view;
    if (!v) {
      document.body.dataset.mode = 'index';
      if (line) line.sync(null, 'index');
      tab();
      return;
    }
    var id = cur.id, i = id ? v.order.get(id) : -1;
    var copy = cardCopy(id ? v.cards[i] : v.overview);
    v.panel.replaceChildren(copy);
    cardShown(copy);
    v.el.dataset.mode = mode;
    if (narrow.matches && panelOpen()) setPanel(false, false);
    document.body.dataset.mode = mode;
    if (line) line.sync(mode === 'line' ? v.id : null, v.id);
    if (user && narrow.matches && mode === 'detail') window.scrollTo(0, v.detail.getBoundingClientRect().top + window.scrollY);
    if (user && mode === 'detail') { var h = $('h2', v.panel); if (h) { h.tabIndex = -1; h.focus({preventScroll:true}); } }
    tab();
    $$('.modes a').forEach(function (a) { if (a.dataset.to === mode) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current'); });
    mark(v);
    if (id) reveal(v, id, user ? motion() : 'auto');
  }

  // tab sets the tab's text: the step, Setup, State or Ask Operator, then the
  // view's name when the page has several, before looprailTab's base.
  function tab() {
    var v = cur.view, T = window.looprailTab, base = T.base();
    if (!v) { document.title = T.whole(T.text(base)); return; }
    var wf = T.text(only ? base : v.name + ' - ' + base);
    document.title = T.whole(cur.id ? $('.name', v.cards[v.order.get(cur.id)]).textContent + ' - ' + wf : mode === 'setup' ? 'Setup - ' + wf : mode === 'state' ? 'State - ' + wf : mode === 'operator' ? 'Ask Operator - ' + wf : wf);
  }
  window.looprailTab.paint = tab;

  function motion() { return calm.matches ? 'auto' : 'smooth'; }

  function reads(el, key) {
    return (el.dataset.reads || '').split(' ').indexOf(key) >= 0;
  }

  // lit is what stays clear in the step list: the selected step, the steps
  // it is joined to and, for a looprail step, the steps inside it; or the
  // steps that read the highlighted input.
  function lit(v) {
    var id = cur.id, key = cur.input, on = new Set();
    if (key) {
      v.items.forEach(function (li, k) { if (reads(li, key)) on.add(k); });
      return on;
    }
    if (!id) return null;
    on.add(id);
    v.edges.forEach(function (e) {
      if (e.from === id) on.add(e.to);
      if (e.to === id) on.add(e.from);
    });
    $$('li[data-id]', v.items.get(id)).forEach(function (li) { on.add(li.dataset.id); });
    return on;
  }

  function mark(v) {
    var id = cur.id, key = cur.input, on = lit(v);
    v.items.forEach(function (item, k) {
      // An entry that holds a clear entry stays clear, so the clear one reads.
      var dim = !!on && !on.has(k) && !$$('li[data-id]', item).some(function (d) { return on.has(d.dataset.id); });
      var hl = !!key && on.has(k), entry = v.entries.get(k);
      item.classList.toggle('dim', dim);
      item.classList.toggle('hl', hl);
      if (k === id) entry.setAttribute('aria-current', 'step'); else entry.removeAttribute('aria-current');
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

  // reveal opens the looprail steps in the step list that hold the step id,
  // and scrolls the list to its entry.
  function reveal(v, id, behavior) {
    for (var p = v.items.get(id).parentNode; p && p !== v.tree; p = p.parentNode) {
      if (p.tagName === 'DETAILS') p.open = true;
    }
    within(v.outline, v.entries.get(id), 56, behavior);
  }

  function showReaders(v) {
    $$('.readers', v.panel).forEach(function (r) { r.remove(); });
    var key = cur.input;
    var btn = key && $$('.chip', v.panel).filter(function (b) { return b.dataset.input === key; })[0];
    if (!btn) return;
    var ids = [];
    v.items.forEach(function (li, k) { if (reads(li, key)) ids.push(k); });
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
    if (brief) { var md = window.looprailMarkdown.brief(brief.textContent, copy.dataset.path); md.classList.add('brieftext'); brief.replaceWith(md); briefScreen(copy); }
    return copy;
  }

  // cardShown tells the live page a copy of a card is showing, to paint it.
  function cardShown(el) { document.dispatchEvent(new CustomEvent('looprail-card-shown', { detail: { el: el } })); }

  function wire(v) {
    $('.detail-back', v.el).addEventListener('click', back);
    // A step picked from the list on a phone closes the drawer it is in.
    v.tree.addEventListener('click', function (e) { if (narrow.matches && e.target.closest('a.entry')) setPanel(false, false); });
    v.panel.addEventListener('click', function (e) {
      var b = e.target.closest('.chip');
      if (!b) return;
      cur.input = cur.input === b.dataset.input ? null : b.dataset.input;
      mark(v);
    });
    v.filter.addEventListener('input', function () { applyFilter(v); });
    v.filter.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && v.filter.value) {
        v.filter.value = '';
        applyFilter(v);
        e.stopPropagation();
      } else if (e.key === 'Enter') {
        var q = query(v);
        var first = $$('li', v.tree).filter(function (li) { return !li.hidden && v.text.get(li.dataset.id).indexOf(q) >= 0; })[0];
        if (first) go(first.dataset.id);
      }
    });
  }

  function query(v) { return v.filter.value.trim().toLowerCase(); }

  // On the live page a step's state, as its entry words it, matches too.
  function walk(v, ul, q, all) {
    var any = false;
    Array.prototype.forEach.call(ul.children, function (li) {
      var own = all || v.text.get(li.dataset.id).indexOf(q) >= 0 || (li.dataset.state || '').indexOf(q) >= 0;
      var sub = $(':scope > details > ul', li);
      var kids = sub ? walk(v, sub, q, own) : false;
      li.hidden = !(own || kids);
      if (sub && q && kids) sub.parentNode.open = true;
      any = any || own || kids;
    });
    return any;
  }

  function applyFilter(v) {
    var q = query(v);
    v.nomatch.hidden = walk(v, v.tree, q, !q) || !q;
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
    // The Line view has keys of its own.
    if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || keeps(e.target) || mode === 'line') return;
    var v = cur.view;
    if ((mode === 'setup' || mode === 'state' || mode === 'operator') && e.key !== 'Escape') return;
    if (!e.shiftKey && (e.key === 'ArrowRight' || e.key === 'j')) step(1);
    else if (!e.shiftKey && (e.key === 'ArrowLeft' || e.key === 'k')) step(-1);
    else if (e.key === 'Escape' && narrow.matches && panelOpen()) setPanel(false, false);
    else if (e.key === 'Escape' && v) back();
    else if (e.key === '/' && v) { setPanel(true, false); v.filter.focus(); }
    else return;
    e.preventDefault();
  });

  // A state the live page painted can change what the filter matches.
  document.addEventListener('looprail-update', function () { views.forEach(applyFilter); });
  window.addEventListener('hashchange', function () { route(true); });
  route(false);
});
