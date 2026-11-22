// live-detail.js shows what each step of the run does on the live V2 page:
// its state and time, its live output, what it wrote, its tokens, the files
// it touched, its attempts and its items. A section of class lv goes under
// the head of every card with a data-path, the copies page.js puts in a
// panel among them, and in the .rl-det of an open stop of the Line view;
// the rows of the Line view borrow its parts through looprailDetail.
// The card of a looprail's inputs shows the value the run was given for
// each. A repaint keeps the details a reader opened, the scroll of the
// panel and of each output box, and the focus; a running step's time ticks
// once a second without one.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;

  // CAP is how many entries a list of files shows, as the server keeps.
  var CAP = 200, CLIP = 200;
  // opened holds the details a reader opened or closed, by data-k; feeds
  // holds where each output box was scrolled, -1 at its newest line.
  var opened = new Map(), feeds = new Map();

  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function count(n) {
    if (n < 1000) return String(n);
    if (n < 1e6) return (n / 1000).toFixed(1) + 'k';
    return (n / 1e6).toFixed(2) + 'M';
  }

  function tokens(t) {
    if (!t) return '';
    var parts = [];
    if (t.in || t.out) parts.push(count(t.in || 0) + ' in / ' + count(t.out || 0) + ' out');
    if (t.context) parts.push(count(t.context) + ' context');
    return parts.join(', ');
  }

  function changes(c) {
    if (!c) return '';
    var edited = c.files_edited ? c.files_edited + (c.files_edited === 1 ? ' file edited, ' : ' files edited, ') : '';
    return '+' + (c.added || 0) + ' -' + (c.removed || 0) + ', ' + edited + (c.files_read || 0) + (c.files_read === 1 ? ' file read' : ' files read');
  }

  function clip(text, n) {
    var chars = Array.from(String(text));
    return chars.length > n ? chars.slice(0, n - 1).join('') + '…' : chars.join('');
  }

  function shown(v) { return typeof v === 'string' ? v : JSON.stringify(v); }

  // attemptNumber counts the attempts the server no longer keeps, which
  // come after the first.
  function attemptNumber(i, dropped) { return i === 0 ? 1 : i + 1 + (dropped || 0); }

  function itemName(it) { return it.label || 'item ' + it.index; }

  function requestFor(v) {
    return live.requests().filter(function (r) { return r.step === v.name; })[0] || null;
  }

  function state(v) { return requestFor(v) ? 'asking' : v.status; }

  // details is closed until a reader opens it, unless open says otherwise,
  // and stays as the reader left it across repaints.
  function details(cls, key, summary, open) {
    var d = el('details', cls);
    d.dataset.k = key;
    d.open = opened.has(key) ? opened.get(key) : !!open;
    var s = el('summary');
    if (typeof summary === 'string') s.textContent = summary; else s.append.apply(s, summary);
    d.append(s);
    return d;
  }

  function stateWords(st) { return el('span', 'lv-st st-' + st, live.says(st)); }

  function time(from, to) {
    var t = el('span', 'lv-time', live.elapsed(from, to));
    if (from && !to) t.dataset.started = from;
    return t;
  }

  // values lists name and value pairs; a long or many-line value, or one
  // that is not text, shows whole in a block of its own.
  function values(obj) {
    var dl = el('dl', 'lv-vals');
    Object.keys(obj).sort().forEach(function (k) {
      var text = typeof obj[k] === 'string' ? obj[k] : JSON.stringify(obj[k], null, 2);
      dl.append(el('dt', '', k));
      var dd = el('dd');
      dd.append(text.length > 80 || text.indexOf('\n') >= 0 || typeof obj[k] === 'object' && obj[k] !== null ? el('pre', 'lv-block', text) : el('code', '', text));
      dl.append(dd);
    });
    return dl;
  }

  function row(dl, name, value) {
    if (!value) return;
    dl.append(el('dt', '', name), el('dd', '', value));
  }

  // feed lays out what a step streamed, oldest first: talk and thinking as
  // text, a tool call as one line that says when it ends, a command, a
  // decision told apart from output, and each file as a fold with its text.
  function feed(lines, key) {
    var box = el('div', 'lv-feed'), calls = new Map(), files = {};
    box.dataset.k = key;
    box.tabIndex = 0;
    box.setAttribute('role', 'log');
    box.setAttribute('aria-label', 'Output');
    lines.forEach(function (l) {
      var who = l.item !== undefined && l.item !== null ? '[' + l.item + '] ' : '';
      var text = String(l.text || '');
      if (l.kind === 'file') {
        var nl = text.indexOf('\n'), first = nl < 0 ? text : text.slice(0, nl);
        files[first] = (files[first] || 0) + 1;
        var d = details('lv-file', key + '|file|' + first + '|' + files[first], [el('span', 'lv-tag', 'file'), who + first]);
        d.append(el('pre', '', nl < 0 ? '' : text.slice(nl + 1)));
        box.append(d);
        return;
      }
      var m = l.kind === 'tool' && /^(call|done|failed): /.exec(text);
      if (m) {
        text = text.slice(m[0].length);
        var title = m[1] === 'done' ? text.replace(/ \(\+\d+ -\d+\)$/, '') : text, call = calls.get(who + title);
        if (m[1] !== 'call' && call) {
          call.className = 'lv-l lv-tool lv-' + m[1];
          call.lastChild.textContent = who + text;
          calls.delete(who + title);
          return;
        }
      }
      var asks = l.kind === 'log' && text.indexOf('asks: ') === 0;
      var p = el('div', 'lv-l lv-' + (asks ? 'asks' : l.kind) + (m ? ' lv-' + m[1] : ''));
      var tag = { thought: 'thinking', tool: 'tool', decision: 'decision', command: '$' }[l.kind] || (asks ? 'asks' : '');
      if (tag) p.append(el('span', 'lv-tag', tag));
      p.append(el('span', '', who + (asks ? text.slice(6) : text)));
      if (m && m[1] === 'call') calls.set(who + text, p);
      box.append(p);
    });
    return box;
  }

  // fileList adds a titled list of the paths or commands an execution
  // touched, with how many it has and how many it left out.
  function fileList(out, title, list, dropped) {
    list = list || [];
    dropped = dropped || 0;
    if (!list.length && !dropped) return;
    var ul = el('ul', 'lv-files'), keep = list.slice(0, CAP), left = list.length - keep.length + dropped;
    keep.forEach(function (p) { ul.append(el('li', '', p)); });
    if (left) ul.append(el('li', 'lv-more', left + ' more not listed'));
    out.append(el('p', 'lv-sub', title + ' · ' + (list.length + dropped)), ul);
  }

  // files is the Files section, from the step view's files alone: with
  // none, there is no section, and no count from the output lines.
  function files(v) {
    var f = v.files;
    if (!f) return null;
    var s = el('div', 'lv-part lv-touched');
    fileList(s, 'Read', f.read, f.read_dropped);
    fileList(s, 'Edited', f.edited, f.edited_dropped);
    fileList(s, 'Ran', f.commands, f.commands_dropped);
    if (!s.children.length) return null;
    s.prepend(el('h4', '', 'Files'));
    return s;
  }

  function head(v, st, name) {
    var line = el('div', 'lv-head');
    line.append(stateWords(st));
    if (name) line.append(el('strong', 'lv-name', name));
    line.append(time(v.started, v.finished));
    if (v.model) line.append(el('code', 'lv-model', v.model));
    if (st === 'asking') line.append(el('span', 'lv-note', 'waits for an answer'));
    else if (v.waiting) line.append(el('span', 'lv-note', 'waiting for ' + v.waiting));
    if (v.loops > 1 && live.again(v)) line.append(el('span', 'lv-note', 'run ' + v.loops));
    if (v.kind && v.kind.indexOf('gate') >= 0 && v.status === 'passed') line.append(el('span', 'lv-note lv-verdict', v.accepted ? 'accepted' : 'rejected'));
    if (v.status === 'skipped' && v.outcome) line.append(el('span', 'lv-note', 'skipped: ' + v.outcome));
    return line;
  }

  function ask(r, path) {
    var p = el('p', 'lv-ask');
    p.append(el('span', 'lv-tag', 'asks'), el('span', '', r.ask || (r.kind === 'question' ? 'A question' : 'An answer')));
    var b = el('button', 'btn primary lv-answer', r.elsewhere ? 'Show the question' : 'Answer');
    b.type = 'button';
    b.dataset.path = path;
    b.dataset.k = 'answer|' + r.id;
    if (r.item !== undefined && r.item !== null) b.dataset.item = r.item;
    p.append(b);
    return p;
  }

  function items(v, into) {
    if (!v.items || !v.items.length) return;
    var s = el('div', 'lv-part lv-items');
    s.append(el('h4', '', 'Items · ' + v.items.length));
    v.items.forEach(function (it) {
      var u = el('div', 'lv-item st-' + it.status), line = el('div', 'lv-head');
      // An item is timed from its first line to its end, as the page heard
      // them; the engine reports neither.
      var from = (v.begun || {})[it.index];
      line.append(stateWords(it.status), el('strong', 'lv-name', clip(itemName(it), 60)));
      if (from) line.append(time(from, it.ended || (it.status === 'pending' || it.status === 'running' ? null : from)));
      if (it.model) line.append(el('code', 'lv-model', it.model));
      if (it.outcome) line.append(el('span', 'lv-note', it.outcome));
      if (tokens(it.tokens)) line.append(el('span', 'lv-note', tokens(it.tokens)));
      u.dataset.item = it.index;
      u.append(line);
      if (it.error) u.append(el('pre', 'lv-err', it.error));
      if (it.output) u.append(el('pre', 'lv-block', it.output));
      var lines = (v.recent || []).filter(function (l) { return l.item === it.index; });
      if (lines.length) u.append(feed(lines, v.name + '|item|' + it.index));
      s.append(u);
    });
    into.append(s);
  }

  function attempts(v, into) {
    var before = v.attempts || [];
    if (!before.length) return;
    var all = before.concat([v]), s = el('div', 'lv-part lv-attempts');
    s.append(el('h4', '', 'Attempts · ' + (all.length + (v.dropped || 0))));
    all.forEach(function (a, i) {
      var n = attemptNumber(i, v.dropped), current = a === v;
      if (i === 1 && v.dropped) s.append(el('p', 'lv-more', v.dropped + (v.dropped === 1 ? ' earlier attempt is' : ' earlier attempts are') + ' not kept'));
      var kind = current ? 'current' : a.kind === 'retry' ? 'retried' : 'loop iteration';
      var sum = [el('span', 'lv-name', 'Attempt ' + n), el('span', 'lv-note', kind + (a.retry ? ' · person’s retry ' + a.retry : '')), stateWords(a.status), time(a.started, a.finished)];
      var d = details('lv-att st-' + a.status, v.name + '|attempt|' + n, sum);
      d.dataset.attempt = n;
      if (a.retry) d.append(el('p', 'lv-feedback', a.feedback ? 'A person retried it, saying: ' + a.feedback : 'A person retried it, with no feedback.'));
      if (a.error) d.append(el('pre', 'lv-err', a.error));
      if (a.output) d.append(el('pre', 'lv-block', a.output));
      if (a.outputs && Object.keys(a.outputs).length) d.append(values(a.outputs));
      if (!current && a.recent && a.recent.length) d.append(feed(a.recent, v.name + '|attempt|' + n + '|out'));
      if (current && d.children.length === 1) d.append(el('p', 'lv-more', 'The attempt shown above.'));
      s.append(d);
    });
    into.append(s);
  }

  // body is what one execution shows.
  function body(v, path, named) {
    var st = state(v), x = el('div', 'lv-x st-' + st);
    x.dataset.name = v.name;
    x.append(head(v, st, named ? v.name : ''));
    var r = requestFor(v);
    if (r) x.append(ask(r, path));
    if (v.error) x.append(el('pre', 'lv-err', v.error));
    if (v.recent && v.recent.length) {
      var out = el('div', 'lv-part lv-output');
      out.append(el('h4', '', 'Output'), feed(v.recent, v.name + '|out'));
      x.append(out);
    }
    var hasOutputs = v.outputs && Object.keys(v.outputs).length;
    if (v.output || hasOutputs) {
      var o = el('div', 'lv-part lv-outputs');
      o.append(el('h4', '', 'Outputs'));
      if (v.output) o.append(el('pre', 'lv-block', v.output));
      if (hasOutputs) o.append(values(v.outputs));
      x.append(o);
    }
    var spent = el('dl', 'lv-meta');
    row(spent, 'Tokens', tokens(v.tokens));
    row(spent, 'Changes', changes(v.changes));
    row(spent, 'Tool calls', v.tools ? String(v.tools) : '');
    if (spent.children.length) x.append(spent);
    var f = files(v);
    if (f) x.append(f);
    items(v, x);
    attempts(v, x);
    return x;
  }

  // section is the live section of a page path, or null when nothing ran
  // there yet.
  function section(path) {
    var runs = live.executions(path), st = live.status(path);
    if (!runs.length || !st) return null;
    var s = el('section', 'lv st-' + st);
    s.dataset.path = path;
    s.setAttribute('aria-label', 'What it does in this run');
    var h = el('h3', 'lv-title');
    h.append('In this run ', stateWords(st));
    s.append(h);
    if (runs.length === 1) {
      s.append(body(runs[0], path, runs[0].name !== path));
      return s;
    }
    s.append(el('p', 'lv-sub', runs.length + ' executions'));
    runs.forEach(function (v, i) {
      var vs = state(v), d = details('lv-exec st-' + vs, v.name + '|exec', [stateWords(vs), el('strong', 'lv-name', v.name), time(v.started, v.finished)], i === runs.length - 1);
      d.append(body(v, path, false));
      s.append(d);
    });
    return s;
  }

  function visible(e) { return e.getClientRects().length > 0; }

  // swap replaces old with fresh, keeping the scroll of what holds it and
  // of each output box, and the focus.
  function swap(old, fresh) {
    var held = [];
    for (var p = old.parentElement; p; p = p.parentElement) if (p.scrollTop) held.push([p, p.scrollTop]);
    var x = window.scrollX, y = window.scrollY, a = /** @type {HTMLElement} */ (document.activeElement), focus = null;
    $$('.lv-feed', old).forEach(saveFeed);
    if (a && old.contains(a)) focus = a.tagName === 'SUMMARY' ? 'S' + a.parentElement.dataset.k : a.dataset && a.dataset.k ? 'E' + a.dataset.k : null;
    old.replaceWith(fresh);
    restoreFeeds(fresh);
    held.forEach(function (h) { h[0].scrollTop = h[1]; });
    if (window.scrollX !== x || window.scrollY !== y) window.scrollTo(x, y);
    if (focus) {
      var k = focus.slice(1), to = $$('[data-k]', fresh).filter(function (e) { return e.dataset.k === k; })[0];
      if (to && focus[0] === 'S') to = to.querySelector(':scope > summary');
      if (to) to.focus({ preventScroll: true });
    }
  }

  function saveFeed(f) {
    if (!visible(f) || !f.clientHeight) return;
    feeds.set(f.dataset.k, f.scrollHeight - f.scrollTop - f.clientHeight < 8 ? -1 : f.scrollTop);
  }

  function restoreFeeds(root) {
    $$('.lv-feed', root).forEach(function (f) {
      var at = feeds.has(f.dataset.k) ? feeds.get(f.dataset.k) : -1;
      f.scrollTop = at < 0 ? f.scrollHeight : at;
    });
  }

  // paintIn puts the section of path in host, after the element after
  // finds; fresh drops a section that came with a copy of a card.
  function paintIn(host, path, after, fresh) {
    var old = host.querySelector(':scope > .lv'), next = section(path);
    if (old && fresh) { old.remove(); old = null; }
    if (!next) { if (old) old.remove(); return; }
    if (old) { swap(old, next); return; }
    var at = after(host);
    if (at) at.after(next); else host.prepend(next);
    restoreFeeds(next);
  }

  function cardHead(c) { return c.querySelector(':scope > .chead'); }
  function detHead(d) { return d.querySelector(':scope > p'); }

  function paintCard(c, fresh) {
    if (c.classList.contains('k-inputs')) { paintInputs(c); return; }
    if (c.dataset.path) paintIn(c, c.dataset.path, cardHead, fresh);
  }

  function paintDet(d) {
    var it = d.parentElement;
    if (it && it.dataset.path) paintIn(d, it.dataset.path, detHead, false);
  }

  function sel(path) { return '[data-path="' + (window.CSS && CSS.escape ? CSS.escape(path) : path.replace(/"/g, '\\"')) + '"]'; }

  // prefixOf is the run of a looprail that an inputs card stands for, as
  // run().inputs names it: the path of the looprail step its last crumb
  // links to, or the top run.
  function prefixOf(card) {
    var links = $$('.crumbs a', card), last = links[links.length - 1];
    var id = last && last.getAttribute('href').replace(/^#/, ''), step = id && document.getElementById(id);
    return step && step.dataset.path ? step.dataset.path + '/' : '';
  }

  // paintInputs shows under each input of an inputs card what the run was
  // given for it; the runs of a for_each step's items each give their own.
  function paintInputs(card) {
    var prefix = prefixOf(card), all = live.run().inputs || {}, runs = [];
    Object.keys(all).sort(function (a, b) { return a.localeCompare(b, undefined, { numeric: true }); }).forEach(function (k) {
      if (k.replace(/\[\d+\]/g, '') === prefix) runs.push([k, all[k] || {}]);
    });
    $$('.inputs li', card).forEach(function (li) {
      $$(':scope > .lv-given', li).forEach(function (g) { g.remove(); });
      var name = li.querySelector('.inname'), given = [];
      if (!name) return;
      runs.forEach(function (r) { if (Object.prototype.hasOwnProperty.call(r[1], name.textContent)) given.push([r[0], shown(r[1][name.textContent])]); });
      if (!given.length) return;
      var p = el('p', 'lv-given');
      p.append(el('span', 'lv-sub', 'given'));
      given.forEach(function (g) {
        if (given.length > 1) p.append(el('span', 'lv-run', g[0].slice(0, -1)));
        var c = el('code', '', clip(g[1], CLIP));
        if (g[1].length > CLIP) c.title = g[1];
        p.append(c);
      });
      li.append(p);
    });
  }

  function paintAll() {
    $$('.card[data-path], .card.k-inputs').forEach(function (c) { paintCard(c, false); });
    $$('.rl-item[data-path] > .rl-det').forEach(paintDet);
  }

  live.onPaint(function (paths, all) {
    if (all) { paintAll(); return; }
    paths.forEach(function (path) {
      $$('.card' + sel(path)).forEach(function (c) { paintCard(c, false); });
      $$('.rl-item' + sel(path) + ' > .rl-det').forEach(paintDet);
    });
  });

  document.addEventListener('looprail-card-shown', function (e) {
    var c = e.detail && e.detail.el;
    if (c && c.classList && c.classList.contains('card')) paintCard(c, true);
  });
  document.addEventListener('looprail-line-drawn', function () { $$('.rl-item[data-path] > .rl-det').forEach(paintDet); });

  // A reader's opening or closing a fold holds for every copy of it.
  document.addEventListener('toggle', function (e) {
    var d = /** @type {HTMLDetailsElement} */ (e.target);
    if (d && d.tagName === 'DETAILS' && d.dataset.k && d.closest('.lv')) opened.set(d.dataset.k, d.open);
  }, true);
  document.addEventListener('scroll', function (e) {
    var f = /** @type {HTMLElement} */ (e.target);
    if (f && f.classList && f.classList.contains('lv-feed')) saveFeed(f);
  }, true);

  document.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), b = /** @type {HTMLElement} */ (t.closest && t.closest('.lv-answer'));
    if (!b) return;
    e.preventDefault();
    live.answerAt(b.dataset.path, b.dataset.item === undefined ? undefined : Number(b.dataset.item));
  });

  setInterval(function () {
    if (live.over()) return;
    $$('.lv [data-started]').forEach(function (t) { t.textContent = live.elapsed(t.dataset.started); });
  }, 1000);

  // looprailDetail lends the rows of the Line view the parts a detail is
  // made of: body(v, path) is what one execution shows, feed(lines, key)
  // a stream of lines, values(obj) a list of names and values. fold(d)
  // opens the fold d, as a file of a stream, and keeps it open across
  // repaints.
  window.looprailDetail = {
    body: function (v, path) { var x = el('div', 'lv'); x.append(body(v, path, false)); return x; },
    feed: feed,
    values: values,
    fold: function (d) { if (d.dataset.k) opened.set(d.dataset.k, true); d.open = true; }
  };
})();
