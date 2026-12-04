// live-detail.js shows what each step of the run does on the live page:
// its state and time, its live output, what it wrote, its tokens, the files
// it touched, its attempts and its items. A section of class lv goes under
// the head of every card with a data-path and the copies page.js puts in a
// panel among them; the modal of the Line view (live-io.js) borrows the
// section and its parts through looprailDetail.
// A repaint keeps the details a reader opened, the scroll of the
// panel and of each output box, and the focus; a running step's time ticks
// once a second without one.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;

  // CAP is how many entries a list of files shows, as the server keeps.
  var CAP = 200;
  // opened holds the details a reader opened or closed, by data-k; feeds
  // holds where each output box was scrolled, -1 at its newest line.
  var opened = new Map(), feeds = new Map();
  // wholes holds the whole output.log a reader read, by step and file, as
  // { text } or { error }, and pending while it is read.
  var wholes = new Map();

  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  var count = window.LooprailKit.count;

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

  // ended says a step or an item with status st streams no more, as does
  // every step of a run that is over.
  function ended(st) { return live.over() || st === 'passed' || st === 'failed' || st === 'skipped' || st === 'stopped'; }

  // output is what a step gave back: an agent's text as Markdown, and
  // data, a log or a shell step's output as it is.
  function output(v, text) {
    var md = window.looprailMarkdown;
    if (/^agent/.test(v.kind || '') && md.prose(text)) return md(text, { cls: 'lv-prose' });
    return el('pre', 'lv-block', text);
  }

  function row(dl, name, value) {
    if (!value) return;
    dl.append(el('dt', '', name), el('dd', '', value));
  }

  // feed lays out what a step streamed, oldest first: talk and thinking as
  // Markdown once a line after it, or done, says it is whole, and as text
  // while it streams, so a fence still open does not reflow the box; a
  // tool call as one line that says when it ends, a command, a decision
  // told apart from output, and each file as a fold with its text.
  function feed(lines, key, done) {
    var box = el('div', 'lv-feed'), calls = new Map(), files = {};
    box.dataset.k = key;
    box.tabIndex = 0;
    box.setAttribute('role', 'log');
    box.setAttribute('aria-label', 'Output');
    lines.forEach(function (l, i) {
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
      if ((l.kind === 'message' || l.kind === 'thought') && (done || i < lines.length - 1)) {
        if (who) p.append(el('span', 'lv-who', who));
        p.append(window.looprailMarkdown(text));
      } else p.append(el('span', '', who + (asks ? text.slice(6) : text)));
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
      if (it.output) u.append(output(v, it.output));
      var lines = (v.recent || []).filter(function (l) { return l.item === it.index; });
      if (lines.length) u.append(feed(lines, v.name + '|item|' + it.index, ended(it.status)));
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
      if (a.output) d.append(output(v, a.output));
      if (a.outputs && Object.keys(a.outputs).length) d.append(values(a.outputs));
      if (!current && a.recent && a.recent.length) d.append(feed(a.recent, v.name + '|attempt|' + n + '|out', true));
      if (current && d.children.length === 1) d.append(el('p', 'lv-more', 'The attempt shown above.'));
      s.append(d);
    });
    into.append(s);
  }

  // whole is the part that reads a shell step's whole output.log, which
  // the step's lines show the end of, live and once it settled.
  function whole(v) {
    var k = v.name + '|' + v.output_log, got = wholes.get(k), part = el('div', 'lv-part lv-whole');
    if (got && got.text !== undefined) {
      part.append(el('h4', '', 'Whole output'));
      part.append(got.text ? el('pre', 'lv-block', got.text) : el('p', 'lv-more', 'The output.log is empty.'));
      return part;
    }
    var b = el('button', 'btn lv-readall', got === 'pending' ? 'Reading the output…' : 'Read the whole output');
    b.type = 'button';
    b.disabled = got === 'pending';
    b.addEventListener('click', function () {
      wholes.set(k, 'pending');
      b.disabled = true;
      b.textContent = 'Reading the output…';
      live.output(v.name).then(function (res) {
        var text = res.body && typeof res.body.output === 'string' ? res.body.output : null;
        wholes.set(k, text === null ? { error: (res.body && res.body.error) || 'status ' + res.status } : { text: text });
        paintAll();
      });
    });
    part.append(b);
    if (got && got.error) part.append(el('p', 'lv-more', 'The page could not read the output: ' + got.error));
    return part;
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
      out.append(el('h4', '', 'Output'), feed(v.recent, v.name + '|out', ended(v.status)));
      x.append(out);
    }
    if (v.output_log) x.append(whole(v));
    var hasOutputs = v.outputs && Object.keys(v.outputs).length;
    if (v.output || hasOutputs) {
      var o = el('div', 'lv-part lv-outputs');
      o.append(el('h4', '', 'Outputs'));
      if (v.output) o.append(output(v, v.output));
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

  function paintCard(c, fresh) {
    if (c.dataset.path) paintIn(c, c.dataset.path, cardHead, fresh);
  }

  function sel(path) { return '[data-path="' + (window.CSS && CSS.escape ? CSS.escape(path) : path.replace(/"/g, '\\"')) + '"]'; }

  function paintAll() {
    $$('.card[data-path]').forEach(function (c) { paintCard(c, false); });
  }

  live.onPaint(function (paths, all) {
    if (all) { paintAll(); return; }
    paths.forEach(function (path) {
      $$('.card' + sel(path)).forEach(function (c) { paintCard(c, false); });
    });
  });

  document.addEventListener('looprail-card-shown', function (e) {
    var c = e.detail && e.detail.el;
    if (c && c.classList && c.classList.contains('card')) paintCard(c, true);
  });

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

  // looprailDetail lends the modal of the Line view the parts a detail is
  // made of: section(path) is the live section of a page path, body(v,
  // path) what one execution shows, feed(lines, key) a stream of lines,
  // values(obj) a list of names and values. put(host, fresh) makes fresh
  // the one child of host, keeping the scroll of each output box and the
  // focus. fold(d) opens the fold d, as a file of a stream, and keeps it
  // open across repaints.
  window.looprailDetail = {
    section: section,
    body: function (v, path) { var x = el('div', 'lv'); x.append(body(v, path, false)); return x; },
    put: function (host, fresh) {
      var old = host.firstElementChild;
      if (old) { swap(old, fresh); return; }
      host.append(fresh);
      restoreFeeds(fresh);
    },
    feed: feed,
    values: values,
    fold: function (d) { if (d.dataset.k) opened.set(d.dataset.k, true); d.open = true; }
  };
})();
