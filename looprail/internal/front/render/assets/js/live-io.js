// live-io.js is the one way the Line view of the live page shows a node's
// details: the In and out button on every stop, row and nested stop, and a
// mini-stop of a track, opens them in a modal, a sheet up from the bottom
// on a phone and centred on a desktop. Nothing opens under a node. The
// modal holds, top to bottom, what the node does in the run (its state,
// stream, outputs, files, items and attempts, as live-detail.js draws
// them, and for an item its stream), what it took (the inputs a step
// reads with the values the run was given; for an item the each value,
// and what it wrote or its run gave back), then what its step is, read
// from the step's card and the Setup of its looprail: what it reads and
// writes, its flow, the looprail it runs, its brief, its scripts, its
// agent and decision model with the files that define them, every one,
// and their llm rows, and the rest of its
// configuration. For a looprail that keeps a [state], a State part after
// what it took and gave, from live-state-io.js, which hangs on
// window.looprailIO as state. While it is open the run's parts follow the
// run, and it closes once its node is gone.
// The modal is a pink one of the shell window.looprailModal, data-el
// detail, size bottom: the shell keeps the page behind inert and still,
// focus inside it and given back, and closes it on Esc and the scrim. Its
// foot holds Close, always in view, and its head a close button too. An
// Answer in it closes it before the looprail-answer it sends is heard.
// live-modal.js loads after this script, so window.looprailModal is read
// at ready time or later, never as it loads.
// live-rows.js and live-track.js draw the buttons of the rows with
// window.looprailIO, and live-nodes.js opens the modal of a node with it:
//   open(key)    Shows the node key, and answers the modal's body, or null
//                when no node drawn has the key or another modal of the
//                shell is open.
//   close(back)  Closes it; back gives focus back to the node's button.
//   isOpen()     Whether it is open.
window.looprailIO = (function () {
  'use strict';
  var L = window.looprailLive;

  function E(s) { return window.LooprailKit.esc(s); }

  // values lists names and values; a long or many-line value, or one that
  // is not text, shows whole in a block, as the detail's list does.
  function values(obj) {
    var keys = Object.keys(obj || {}).sort();
    if (!keys.length) return '';
    return '<dl class="lv-vals">' + keys.map(function (k) {
      var v = obj[k], text = typeof v === 'string' ? v : JSON.stringify(v, null, 2);
      var block = text.length > 80 || text.indexOf('\n') >= 0 || typeof v === 'object' && v !== null;
      return '<dt>' + E(k) + '</dt><dd>' + (block ? '<pre class="lv-block">' + E(text) + '</pre>' : '<code>' + E(text) + '</code>') + '</dd>';
    }).join('') + '</dl>';
  }

  function part(title, body, none) { return '<div class="rl-io-part"><h4>' + E(title) + '</h4>' + (body || '<p class="lv-more">' + E(none) + '</p>') + '</div>'; }

  function pretty(raw) {
    try { return JSON.stringify(JSON.parse(raw), null, 2); } catch (e) { return String(raw); }
  }

  // prefixOf is the run a step's event name sits in, as run().inputs names
  // it: rollout[0]/ for rollout[0]/zones, empty for a step of the run.
  function prefixOf(name) { var i = name.lastIndexOf('/'); return i < 0 ? '' : name.slice(0, i + 1); }

  // given is the values of the inputs of its run that a step reads, all of
  // them when the looprail does not say what it reads, as the run's design.
  function given(s, name) {
    var all = (L.run().inputs || {})[prefixOf(name)] || {}, out = {};
    if (!s.reads) return Object.assign(out, all);
    s.reads.forEach(function (r) {
      var m = /^inputs\.([\w-]+)/.exec(r);
      if (m && Object.prototype.hasOwnProperty.call(all, m[1])) out[m[1]] = all[m[1]];
    });
    return out;
  }

  function txt(e) { return e ? e.textContent.replace(/\s+/g, ' ').trim() : ''; }
  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  // took is what a step read in its run: the values the run was given for
  // the inputs it reads.
  function took(s, name) {
    var v = values(given(s, name));
    return v ? '<div class="rl-io">' + part('Given in this run', v, '') + '</div>' : '';
  }

  // A view is what the modal shows of a node: { step, title, sub, html,
  // live, state }. html is what it took and gave, live what it does in the
  // run and state what it did with the run's state, each of the last two
  // { sig, make }, drawn again by make when sig changed, or null.

  // stated asks live-state-io.js for the State part of a view, by the name
  // of the view, or null when the page has none.
  function stated(what, args) {
    var st = api.state;
    return st && st[what] ? st[what].apply(null, args) : null;
  }

  // stop is the view of the stop of the step s at the page path path: every
  // execution of it, with its attempts.
  function stop(s, path) {
    var x = s.path ? L.executions(path) : [], last = x[x.length - 1];
    return {
      step: s, title: s.name, sub: '', html: took(s, last ? last.name : path), state: s.path ? stated('stop', [s, path]) : null,
      live: !s.path ? null : {
        sig: JSON.stringify(x) + '|' + L.status(path) + '|' + L.requests().length,
        make: function () { return window.looprailDetail.section(path) || el('p', 'lv-more', 'It has not run in this run yet.'); }
      }
    };
  }

  // step is the view of the step s, run as name, in the run rec of it that
  // a row or a track shows.
  function step(s, name, rec) {
    var v = !rec ? null : rec.cur ? rec.v : Object.assign({}, rec.src, { name: rec.v.name, path: rec.v.path, kind: rec.v.kind });
    return {
      step: s, title: s.name, sub: name === s.name ? '' : name, html: took(s, name), state: stated('step', [s, name, rec]),
      live: {
        sig: JSON.stringify(v) + '|' + (rec ? window.looprailItems.state(rec, name) : ''),
        make: function () { return v ? window.looprailDetail.body(v, rec.v.path) : el('p', 'lv-more', s.name + ' has not run in this run.'); }
      }
    };
  }

  // item is the view of item it of the run rec of the for_each step s;
  // rail when the step runs a looprail. key names its stream.
  function item(s, rec, it, rail, key) {
    var h = part('Ran with each', it.raw !== undefined && it.raw !== null ? '<pre class="lv-block">' + E(pretty(it.raw)) + '</pre>' : '', 'The run did not report its value.');
    // The run event holds the inputs of each looprail step's latest loop.
    if (rail && rec.base) h += part('Its run got', '', 'The run shows the inputs of the latest loop only.');
    else if (rail) h += part('Its run got', values((L.run().inputs || {})[rec.v.name + '[' + it.index + ']/']), 'Its run has not started.');
    h += part(rail ? 'Gave back' : 'Wrote', values(it.outputs), window.looprailItems.settled(it.status) ? 'Nothing.' : 'Nothing yet.');
    var lines = it.lines || [], lastLine = lines[lines.length - 1];
    return {
      step: s, title: s.name + ' · ' + it.label, sub: rec.v.name + '[' + it.index + ']', html: '<div class="rl-io">' + h + '</div>',
      state: stated('item', [s, rec, it, rail]),
      live: rail ? null : {
        sig: it.status + '|' + (it.error || '') + '|' + (it.retries || 0) + '|' + lines.length + ':' + (lastLine ? lastLine.kind + lastLine.text.length : ''),
        make: function () {
          var x = el('div', 'lv');
          x.append(el('h3', 'lv-title', 'In this run · ' + L.says(it.status)));
          if (it.error) x.append(el('pre', 'lv-err', it.error));
          if (it.retries) x.append(el('p', 'lv-more', it.retries + (it.retries === 1 ? ' earlier try' : ' earlier tries') + ' of this item.'));
          if (lines.length) x.append(window.looprailDetail.feed(lines, key, L.over() || window.looprailItems.settled(it.status)));
          else x.append(el('p', 'lv-more', it.status === 'pending' ? 'It has not started.' : 'The page has no lines of it.'));
          return x;
        }
      }
    };
  }

  // ---- what the step is, from its card and the Setup of its looprail

  function section(title) { var s = el('section', 'lio-sec'); s.append(el('h3', '', title)); return s; }
  // copy is a copy of a part of the page for the modal: without its
  // buttons, and its links to other steps as plain names, as the modal is
  // the one place a step's details show.
  function copy(e) {
    var c = /** @type {HTMLElement} */ (e.cloneNode(true));
    c.querySelectorAll('button, .open, .lv').forEach(function (b) { b.remove(); });
    c.querySelectorAll('a[href^="#"]').forEach(function (a) { a.replaceWith.apply(a, Array.from(a.childNodes)); });
    c.removeAttribute('id');
    return c;
  }

  function list(rs) {
    var dl = el('dl', 'lio-rows');
    rs.forEach(function (r) { dl.append(el('dt', '', r.label), copy(r.dd)); });
    return dl;
  }
  function named(card, attr, name) {
    var view = card.closest('.view'), all = view ? view.querySelectorAll('.setup .sitem[data-' + attr + ']') : [];
    return Array.prototype.filter.call(all, function (e) { return e.dataset[attr] === name; })[0] || null;
  }

  // MODEL are the rows of a card's Configuration that say who decides, and
  // SCRIPT those that are what the step runs or sends, whatever its kind.
  var MODEL = { agent: 1, 'decision-model': 1 }, SCRIPT = { run: 1, state: 1, accept: 1, ask: 1, command: 1, url: 1, body: 1, arguments: 1 };

  function brief(sec, out, path) {
    var s = section('Brief'), text = sec.querySelector('.brieftext');
    s.append(el('p', 'lio-path', txt(sec.querySelector('.path'))));
    if (text) {
      var md = window.looprailMarkdown.brief(text.textContent, path);
      md.classList.add('lio-brief');
      if (window.looprailMarkdown.hasPlaceholder(text.textContent, path)) s.append(el('p', 'lv-more', 'The run fills in each {{ reference }} when the step starts.'));
      s.append(md);
    } else s.append(el('p', 'lv-more', 'The brief file is empty.'));
    out.append(s);
  }

  function config(card, sec, out) {
    var rs = [];
    sec.querySelectorAll(':scope > dl > dt').forEach(function (dt) { rs.push({ label: txt(dt), dd: dt.nextElementSibling }); });
    var scripts = rs.filter(function (r) { return SCRIPT[r.label]; }), rest = rs.filter(function (r) { return !SCRIPT[r.label] && !MODEL[r.label]; });
    if (scripts.length) { var sc = section(scripts.length > 1 ? 'Scripts' : 'Script'); sc.append(list(scripts)); out.append(sc); }
    rs.filter(function (r) { return MODEL[r.label]; }).forEach(function (r) {
      var agent = r.label === 'agent', m = section(agent ? 'Agent' : 'Decision model'), name = txt(r.dd.querySelector('code'));
      m.append(list([r]));
      var def = (!agent || /a named agent/.test(r.dd.textContent)) && named(card, agent ? 'agent' : 'model', name);
      if (def) def.querySelectorAll(':scope > .inhead, :scope > .from, :scope > .ssrc, :scope > ol.llm, :scope > .sllm, :scope > dl').forEach(function (e) {
        var c = copy(e);
        c.querySelectorAll('.schips > li[hidden]').forEach(function (li) { li.removeAttribute('hidden'); });
        m.append(c);
      });
      out.append(m);
    });
    if (rest.length) { var c = section('Configuration'); c.append(list(rest)); out.append(c); }
  }

  // defined is what the step s is, the same for every run of it: each
  // section of its card.
  function defined(s) {
    var out = document.createDocumentFragment(), card = s && s.id ? document.getElementById(s.id) : null;
    if (!card) return out;
    card.querySelectorAll(':scope > .secs > *').forEach(function (sec) {
      var h = txt(sec.querySelector(':scope > h3'));
      if (sec.classList.contains('brief')) brief(sec, out, s.path);
      else if (h === 'Configuration') config(card, sec, out);
      else { var c = copy(sec); c.classList.add('lio-sec'); out.append(c); }
    });
    return out;
  }

  // ---- the modal

  var makers = new Map(), modal = null, title = null, sub = null, livePart = null, runPart = null, statePart = null, defPart = null, shown = null;

  // offer names the view of the node key, which make gives each time the
  // modal draws it; button is its In and out button.
  function offer(key, make) { makers.set(key, make); }
  function button(key, make) {
    offer(key, make);
    return '<button type="button" class="btn rl-iob" data-io="' + E(key) + '" aria-haspopup="dialog" title="What it does in the run, its inputs and outputs, brief, scripts and models">In and out</button>';
  }

  // build makes the modal on the shell, once. It reads window.looprailModal
  // at ready time or later, never as this script loads: live-modal.js
  // loads after it.
  function build() {
    if (modal || !window.looprailModal) return modal;
    modal = window.looprailModal.make({
      el: 'detail', size: 'bottom', tint: 'io', label: 'lio-title', close: '.lio-x',
      cls: { ov: 'lio-ov', scrim: 'lio-scrim', sheet: 'lio-sheet', head: 'lio-head', body: 'lio-body', foot: 'lio-foot' },
      fallback: opener,
      // It shows before it is drawn, so a stream opens at its newest line,
      // and a view that cannot be drawn never leaves a half-drawn modal up.
      onOpen: function () {
        var ok = false;
        try { ok = draw(true); } finally { if (!ok) modal.close(true); }
        if (ok) modal.body.scrollTop = 0;
      },
      onClose: function () { shown = null; }
    });
    if (!modal) return null;
    var names = el('div', 'lio-names'), x = el('button', 'btn lio-x'), shut = el('button', 'btn lio-close', 'Close');
    title = el('h2', '');
    title.id = 'lio-title';
    sub = el('p', 'lio-sub');
    names.append(title, sub);
    x.type = 'button';
    x.title = 'Close';
    x.setAttribute('aria-label', 'Close');
    x.innerHTML = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 3l10 10M13 3L3 13"/></svg>';
    modal.head.append(names, x);
    livePart = el('div', 'lio-live');
    runPart = el('div', 'lio-run');
    statePart = el('div', 'lio-stpart');
    defPart = el('div', 'lio-def');
    modal.body.append(livePart, runPart, statePart, defPart);
    shut.type = 'button';
    modal.foot.append(shut);
    modal.ov.addEventListener('click', function (e) {
      var t = /** @type {Element} */ (e.target);
      if (t.closest('.lio-x, .lio-close')) close(true);
      // An Answer in the modal gives way to the question it calls up: it
      // closes before the looprail-answer it sends is heard.
      else if (t.closest('.lv-answer')) close(false);
    });
    return modal;
  }

  // draw fills the modal with the view of the node shown; whole when it
  // just opened, else only what the run changed.
  function draw(whole) {
    var make = shown && makers.get(shown), v = make && make();
    if (!v) return false;
    if (whole) {
      var K = window.LooprailKit, s = v.step;
      title.innerHTML = K.mini(s.kind, 28) + '<span class="lio-name">' + E(v.title) + '</span><span class="pill k-' + E(s.kind) + '">' + K.icon(s.kind) + E(s.kind) + '</span>';
      defPart.replaceChildren(defined(s));
      livePart.replaceChildren();
      delete livePart.dataset.sig;
      statePart.replaceChildren();
      delete statePart.dataset.sig;
    }
    sub.textContent = [v.sub, v.step.desc].filter(Boolean).join(' · ');
    if (!v.live) livePart.replaceChildren();
    else if (livePart.dataset.sig !== v.live.sig) {
      livePart.dataset.sig = v.live.sig;
      window.looprailDetail.put(livePart, v.live.make());
    }
    if (runPart.dataset.sig !== v.html) { runPart.dataset.sig = v.html; runPart.innerHTML = v.html; }
    if (!v.state) { statePart.replaceChildren(); delete statePart.dataset.sig; }
    else if (statePart.dataset.sig !== v.state.sig) {
      statePart.dataset.sig = v.state.sig;
      swap(statePart, v.state.make());
    }
    return true;
  }

  // swap puts the part p in host, and keeps the focus on the button it
  // was on.
  function swap(host, p) {
    var a = /** @type {HTMLElement} */ (document.activeElement), on = a && host.contains(a) && a.dataset.key ? a.dataset.key : null;
    host.replaceChildren(p);
    if (on === null) return;
    var to = Array.prototype.filter.call(host.querySelectorAll('button[data-key]'), function (b) { return b.dataset.key === on; })[0];
    if (to) to.focus({ preventScroll: true });
  }

  function opener() {
    return Array.prototype.filter.call(document.querySelectorAll('.railhost .line [data-io]'), function (b) { return b.dataset.io === shown; })[0] || null;
  }

  // open shows the modal of the node key, and answers its body, or null
  // when no node drawn has the key or another modal of the shell is open.
  // Open already, it shows the node key instead, or stays as it was.
  function open(key) {
    if (!build()) return null;
    if (modal.isOpen()) {
      var was = shown, ok = false;
      shown = key;
      try { ok = draw(true); } finally { if (!ok) shown = was; }
      if (!ok) { draw(true); return null; }
      modal.body.scrollTop = 0;
    } else {
      if (window.looprailModal.open()) return null;
      shown = key;
      if (!modal.open(null)) { shown = null; return null; }
    }
    /** @type {HTMLElement} */ (modal.sheet.querySelector('.lio-x')).focus({ preventScroll: true });
    return modal.body;
  }

  // close shuts the modal: back gives focus back to the node's In and out
  // button, else focus goes nowhere.
  function close(back) {
    if (!isOpen()) return;
    var a = /** @type {HTMLElement} */ (document.activeElement);
    if (!back && a && modal.sheet.contains(a)) a.blur();
    modal.close(!back);
  }

  function isOpen() { return !!modal && modal.isOpen(); }

  // An In and out button opens the modal, and nothing else on the line
  // hears the click.
  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = /** @type {HTMLElement} */ (t.closest && t.closest('.railhost .line [data-io]'));
    if (!b) return;
    e.stopPropagation();
    e.preventDefault();
    open(b.dataset.io);
  }, true);

  // The stops: an In and out button among the actions of every stop, the
  // looprail's inputs too.
  window.LooprailKit.ready(function () {
    build();
    var root = document.querySelector('.railhost .line'), line = window.looprailLine;
    if (!root || !line) return;
    function paint() {
      root.querySelectorAll('.rl-item[data-id]').forEach(function (/** @type {HTMLElement} */ it) {
        var path = it.dataset.path || '', id = it.dataset.id, tx = it.querySelector(':scope > .rl-row .rl-tx');
        if (tx.querySelector('.rl-iob') || !line.step(id)) return;
        var acts = tx.querySelector(':scope > .rl-acts');
        if (!acts) { acts = document.createElement('div'); acts.className = 'rl-acts'; tx.append(acts); }
        acts.insertAdjacentHTML('beforeend', button('io|' + (path || '#' + id), function () { var s = line.step(id); return s ? stop(s, path) : null; }));
      });
      // The rows painted after this named their views anew.
      Promise.resolve().then(function () { if (isOpen() && !draw(false)) close(false); });
    }
    L.onPaint(paint);
    document.addEventListener('looprail-line-drawn', paint);
    document.addEventListener('looprail-rows', paint);
  });

  var api = { step: step, item: item, button: button, offer: offer, values: values, open: open, close: close, isOpen: isOpen, state: null };
  return api;
})();
