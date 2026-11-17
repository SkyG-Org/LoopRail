// The live page of looprail run --web: it follows the run's events from
// events, beside the page, shows each step's state on its box, its outline
// entry and its card, and posts the answers to what the run asks to answer.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };
  var bar = document.getElementById('runbar');
  var box = document.getElementById('requests');
  var steps = new Map(), byPath = new Map(), requests = new Map(), shown = new Map();
  var run = { state: 'starting' }, limits = {}, over = false, dirty = new Set(), queued = false;

  // A page opened with no address in it goes to the graph with Follow live
  // on. Until the person ticks the box themselves, following only moves the
  // graph, and never takes the Overview or a step's detail away.
  var follow = true, autoFollow = true, connected = false, lastEvent = Date.now();
  if (!location.hash) {
    history.replaceState(null, '', '#overview~graph');
    window.dispatchEvent(new HashChangeEvent('hashchange'));
  }
  var freshness = el('span', 'freshness', 'Connecting');
  bar.after(freshness);
  var controls = el('div', 'live-controls');
  var jump = el('button', 'btn', 'Jump to active');
  var followLabel = el('label'), followBox = el('input'); followBox.type = 'checkbox'; followBox.checked = true;
  followLabel.append(followBox, 'Follow live'); controls.append(jump, followLabel); bar.after(controls);
  followBox.addEventListener('change', function () { follow = followBox.checked; autoFollow = false; if (follow) jump.click(); });
  jump.addEventListener('click', function () {
    if (inGraph()) { followGraph(true); return; }
    var active = activeUnits()[0], c = active && cardOf.get(active.path);
    if (c) location.hash = detailHash(c.id, outputID(active.name));
  });
  var cardOf = new Map();
  $$('.cards > .card[data-path]').forEach(function (c) { cardOf.set(c.dataset.path, c); });

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = text;
    return e;
  }

  function byAttr(path, attr) {
    return '[' + (attr || 'data-path') + '="' + (window.CSS && CSS.escape ? CSS.escape(path) : path.replace(/["\\]/g, '\\$&')) + '"]';
  }

  var label = { asking: 'needs input', pending: 'waiting', running: 'running', passed: 'passed', failed: 'failed', skipped: 'skipped' };
  function says(status) { return label[status] || status; }

  function elapsed(from, to) {
    if (!from) return '';
    var s = Math.max(0, Math.round(((to ? new Date(to) : new Date()) - new Date(from)) / 1000));
    if (s < 60) return s + 's';
    var m = Math.floor(s / 60);
    if (m < 60) return m + 'm ' + (s % 60) + 's';
    return Math.floor(m / 60) + 'h ' + (m % 60) + 'm';
  }

  function count(n) {
    if (n < 1000) return String(n);
    if (n < 1e6) return (n / 1000).toFixed(1) + 'k';
    return (n / 1e6).toFixed(2) + 'M';
  }

  function tokens(t) {
    if (!t) return '';
    var parts = [];
    if (t.in || t.out) parts.push(count(t.in) + ' in / ' + count(t.out) + ' out');
    if (t.context) parts.push(count(t.context) + ' context');
    return parts.join(', ');
  }

  function changes(c) {
    if (!c) return '';
    var edited = c.files_edited ? c.files_edited + (c.files_edited === 1 ? ' file edited, ' : ' files edited, ') : '';
    return '+' + c.added + ' -' + c.removed + ', ' + edited + c.files_read + (c.files_read === 1 ? ' file read' : ' files read');
  }

  // status is what the page shows for a path: a looprail step's item runs its
  // looprail's steps once each, so a path can stand for many names.
  function status(path) {
    var names = byPath.get(path);
    if (!names) return null;
    var all = [];
    names.forEach(function (n) { all.push(steps.get(n).status); });
    if (asking(path)) return 'asking';
    var order = ['running', 'failed', 'pending', 'passed', 'skipped'];
    for (var i = 0; i < order.length; i++) if (all.indexOf(order[i]) >= 0) return order[i];
    return all[0];
  }

  function askingExecution(v) { return Array.from(requests.values()).some(function (r) { return r.step === v.name; }); }

  function asking(path) {
    var yes = false;
    requests.forEach(function (r) { if (r.path === path) yes = true; });
    return yes;
  }

  function touch(path) {
    dirty.add(path);
    if (queued) return;
    queued = true;
    requestAnimationFrame(flush);
  }

  function flush() {
    queued = false;
    var paths = Array.from(dirty);
    dirty.clear();
    paths.forEach(paint);
    paintBar();
    paintWhere();
    paintOverview();
    document.dispatchEvent(new Event('looprail-update'));
    paintExecutions();
    revealExecution(false);
    paintEdges();
    paintStrip();
    if (deck && (paths.indexOf(deck.path) >= 0 || paths.indexOf('') >= 0)) paintDeck(null);
    if (follow && paths.length) { if (inGraph()) followGraph(false); else if (!autoFollow) jump.click(); }
  }

  function paint(path) {
    var st = status(path);
    if (!st) return;
    var cls = 'st-' + st, names = Array.from(byPath.get(path)), counts = {};
    names.forEach(function (name) { var s = state(steps.get(name)); counts[s] = (counts[s] || 0) + 1; });
    var many = names.length < 2 ? '' : counts.asking ? counts.asking + ' of ' + names.length + ' need input' : counts.running ? counts.running + ' of ' + names.length + ' running' : names.length + ' executions';
    $$('.node' + byAttr(path)).forEach(function (n) {
      n.className.baseVal = n.className.baseVal.replace(/\s*st-[a-z]+/g, '') + ' ' + cls;
      n.classList.toggle('many', names.length > 1);
      var t = n.querySelector(':scope > .nstat');
      if (!t) {
        var rect = n.querySelector(':scope > .box');
        t = document.createElementNS('http://www.w3.org/2000/svg', 'text');
        t.setAttribute('class', 'nstat');
        t.setAttribute('x', String(Number(rect.getAttribute('width')) - 10));
        t.setAttribute('y', '37');
        n.insertBefore(t, rect.nextSibling);
      }
      t.textContent = says(st);
      // How many executions went through the box sits above its deck.
      var c = n.querySelector(':scope > .ncount');
      if (many && !c) {
        c = document.createElementNS('http://www.w3.org/2000/svg', 'text');
        c.setAttribute('class', 'ncount');
        c.setAttribute('y', '-6');
        n.insertBefore(c, t.nextSibling);
      }
      if (c) { c.setAttribute('x', n.querySelector(':scope > .box').getAttribute('width')); c.textContent = many; }
    });
    paintItems(path);
    $$('.tree li' + byAttr(path)).forEach(function (li) {
      var a = li.querySelector('a.entry');
      var b = a.querySelector('.st');
      if (!b) {
        b = el('span', 'st');
        a.insertBefore(b, a.querySelector('.kd'));
      }
      b.className = 'st ' + cls;
      b.textContent = says(st);
      li.dataset.status = st;
    });
    $$('.card' + byAttr(path)).forEach(function (c) {
      var old = c.querySelector(':scope > .live');
      var fresh = section(path, st);
      if (old) {
        var opened = new Set($$('details[open]', old).map(function (d) { return d.id; }));
        $$('details', fresh).forEach(function (d) { d.open = opened.has(d.id); });
        var top = c.closest('.detail'), scroll = top && top.scrollTop, y = window.scrollY;
        var focused = old.contains(document.activeElement) && document.activeElement.closest('[id]');
        var focusID = focused && focused.id;
        old.replaceWith(fresh);
        if (top) { top.scrollTop = scroll; window.scrollTo(0, y); }
        if (focusID) { var replacement = $$('[id]', fresh).find(function (e) { return e.id === focusID; }); if (replacement) { var control = replacement.querySelector('summary, a, button'); if (control) control.focus({preventScroll:true}); } }
      }
      else c.querySelector(':scope > .chead').after(fresh);
    });
  }

  // itemsOf is the items of the latest execution of the step at path, which
  // a for_each step runs once each.
  function itemsOf(path) {
    var names = Array.from(byPath.get(path) || []), v = names.length && steps.get(names[names.length - 1]);
    return v && v.items ? v.items : [];
  }

  // itemName is what an item of a for_each step is called: the value it runs
  // for, as JSON, or its number when the page does not know the value.
  function itemName(it) { return it.label || 'item ' + it.index; }

  var itemW = 172, itemH = 48, svgNS = 'http://www.w3.org/2000/svg';
  function svgEl(tag, attrs, text) {
    var e = document.createElementNS(svgNS, tag);
    Object.keys(attrs || {}).forEach(function (k) { e.setAttribute(k, attrs[k]); });
    if (text !== undefined) e.textContent = text;
    return e;
  }

  // paintItems keeps a box in the nested group of a for_each step for each
  // of its items, as it learns them, with the item's state on it.
  function paintItems(path) {
    var items = itemsOf(path), changed = false;
    $$('.node.nest[data-foreach]' + byAttr(path)).forEach(function (n) {
      var fl = n.querySelector(':scope > .sub > .fl');
      if (!fl || n.classList.contains('k-looprail')) return;
      var have = new Map();
      $$(':scope > .node.item', fl).forEach(function (g) { have.set(g.dataset.item, g); });
      items.forEach(function (it) {
        var g = have.get(String(it.index));
        if (!g) {
          g = svgEl('g', { 'data-id': n.dataset.id + '~' + it.index, 'data-item': it.index, 'data-parent': n.dataset.id, 'data-of': path,
            'data-layer': 0, 'data-w': itemW, 'data-h': itemH, tabindex: 0, role: 'button' });
          g.append(svgEl('title'), svgEl('rect', { class: 'box', width: itemW, height: itemH, rx: 9 }),
            svgEl('text', { class: 'nname', x: 12, y: 21 }),
            svgEl('text', { class: 'nstat', x: itemW - 10, y: 37 }),
            svgEl('use', { class: 'ic kic', href: '#icon-' + (n.dataset.kind || 'foreach'), x: 12, y: 26, width: 13, height: 13 }));
          fl.append(g);
          changed = true;
        }
        var cls = 'node item st-' + it.status + (deck && deck.item === it.index && deck.path === path ? ' picked' : '');
        if (g.getAttribute('class') !== cls) g.setAttribute('class', cls);
        g.querySelector('.nstat').textContent = says(it.status);
        var name = itemName(it), chars = Array.from(name.replace(/\s+/g, ' '));
        if (g.getAttribute('aria-label') !== name) {
          g.setAttribute('aria-label', name);
          g.querySelector('title').textContent = name;
          g.querySelector('.nname').textContent = chars.length > 20 ? chars.slice(0, 19).join('') + '…' : chars.join('');
        }
        have.delete(String(it.index));
      });
      have.forEach(function (g) { g.replaceWith(); changed = true; });
    });
    if (changed && window.looprailGraph) window.looprailGraph.resized();
  }

  // icon draws a step kind's icon from the page's sprite.
  function icon(kind) {
    var ns = 'http://www.w3.org/2000/svg', svg = document.createElementNS(ns, 'svg'), use = document.createElementNS(ns, 'use');
    svg.setAttribute('class', 'ic');
    svg.setAttribute('viewBox', '0 0 16 16');
    svg.setAttribute('aria-hidden', 'true');
    use.setAttribute('href', '#icon-' + kind);
    svg.append(use);
    return svg;
  }

  function row(dl, name, value, code) {
    if (value === undefined || value === null || value === '') return;
    dl.append(el('dt', '', name));
    var dd = el('dd');
    dd.append(code ? el('code', '', value) : document.createTextNode(value));
    dl.append(dd);
  }

  // given is what an execution was given, as groups of rows: the values of
  // the inputs and other steps' outputs it reads, from its own run, and for
  // a looprail step the inputs each of its runs got.
  function given(v) {
    var card = cardOf.get(v.path), prefix = v.name.slice(0, v.name.lastIndexOf('/') + 1), inputs = run.inputs || {}, out = [];
    var reads = [];
    ((card && card.dataset.refs) || '').split(' ').filter(Boolean).forEach(function (ref) {
      var p = ref.split('.'), val;
      if (p[0] === 'inputs') val = (inputs[prefix] || {})[p[1]];
      else if (p[0] === 'steps') {
        var from = steps.get(prefix + p[1]);
        if (!from) return;
        if (p[2] === 'outputs') val = from.outputs && (p.length > 3 ? from.outputs[p[3]] : from.outputs.entries || from.outputs);
        else if (p[2] === 'status' && from.status !== 'pending') val = from.status;
        else if (p[2] === 'loops') val = from.loops;
        else if (p[2] === 'accepted' && from.status === 'passed') val = from.accepted;
      }
      if (val !== undefined) reads.push([ref, val]);
    });
    if (reads.length) out.push({title: 'Reads', rows: reads});
    var own = new RegExp('^' + v.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '(\\[\\d+\\])?/$');
    Object.keys(inputs).filter(function (k) { return own.test(k); }).sort(function (a, b) { return a.localeCompare(b, undefined, {numeric: true}); }).forEach(function (k) {
      var rows = Object.keys(inputs[k]).sort().map(function (n) { return [n, inputs[k][n]]; });
      if (rows.length) out.push({title: 'Inputs of ' + k.slice(0, -1), rows: rows});
    });
    return out;
  }

  function outputRows(v) { return Object.keys(v.outputs).sort().map(function (k) { return [k, v.outputs[k]]; }); }

  // values lists name and value pairs; a long or many-line value, or one
  // that is not text, shows whole in a block of its own.
  function values(rows) {
    var dl = el('dl', 'vals');
    rows.forEach(function (r) {
      var text = typeof r[1] === 'string' ? r[1] : JSON.stringify(r[1], null, 2);
      dl.append(el('dt', '', r[0]));
      var dd = el('dd');
      dd.append(text.length > 80 || text.indexOf('\n') >= 0 ? el('pre', '', text) : el('code', '', text));
      dl.append(dd);
    });
    return dl;
  }

  // statusLine opens an execution's detail and its deck card: its state,
  // its name, its kind, how long it ran and what it waits for.
  function statusLine(v, name) {
    var st = state(v), line = el('div', 'xhead statusline'), time = el('span', 'xtime', elapsed(v.started, v.finished));
    if (v.started && !v.finished) time.dataset.started = v.started;
    line.append(el('span', 'st st-' + st, says(st)), name, icon(v.kind), el('span', 'xkind', v.kind || ''), time);
    var retried = v.attempts && v.attempts.some(function (a) { return a.kind === 'retry'; });
    if (retried) line.append(el('span', 'xnote', v.status === 'passed' ? 'Recovered after retry' : v.status === 'running' ? 'Retry in progress' : 'Previous failed attempt'));
    if (st === 'asking') line.append(el('span', 'xnote', 'Waits for your answer'));
    else if (v.waiting) line.append(el('span', 'xnote', 'Waiting for ' + v.waiting));
    return line;
  }

  function essential(title, body) {
    var s = el('section', 'ess');
    s.append(el('h4', '', title));
    body.forEach(function (b) { s.append(b); });
    return s;
  }

  // fileList adds a titled list of the paths or commands an execution
  // touched, with how many it left out.
  function fileList(out, title, list, dropped) {
    if (!list || !list.length) return;
    var ul = el('ul', 'xfiles');
    list.forEach(function (p) { ul.append(el('li', '', p)); });
    if (dropped) ul.append(el('li', 'quiet', dropped + ' more not listed'));
    out.push(el('p', 'esub', title), ul);
  }

  // essentials are what an execution read, produced, spent and touched,
  // which come right after its status line.
  function essentials(v) {
    var ins = [];
    given(v).forEach(function (g) { if (g.title !== 'Reads') ins.push(el('p', 'esub', g.title)); ins.push(values(g.rows)); });
    var outs = [];
    if (v.output) outs.push(el('p', 'produced', v.output));
    if (v.outputs && Object.keys(v.outputs).length) outs.push(values(outputRows(v)));
    var spent = el('dl', 'xmeta');
    row(spent, 'Tokens', tokens(v.tokens));
    row(spent, 'Model', v.model, true);
    row(spent, 'Tool calls', v.tools ? String(v.tools) : '');
    var files = el('dl', 'xmeta'), c = v.changes, f = v.files || {};
    var ran = f.commands ? f.commands.length + (f.commands_dropped || 0) : (v.recent || []).filter(function (l) { return l.kind === 'command'; }).length;
    if (c) {
      row(files, 'Read', String(c.files_read || 0));
      row(files, 'Written', String(c.files_edited || 0) + (c.added || c.removed ? ' (+' + c.added + ' -' + c.removed + ')' : ''));
    }
    row(files, 'Executed', ran ? String(ran) : '');
    var touched = files.children.length ? [files] : [];
    fileList(touched, 'Read', f.read, f.read_dropped);
    fileList(touched, 'Written', f.edited, f.edited_dropped);
    fileList(touched, 'Executed', f.commands, f.commands_dropped);
    return [
      essential('Inputs', ins.length ? ins : [el('p', 'quiet', 'No values read yet.')]),
      essential('Outputs', outs.length ? outs : [el('p', 'quiet', alive(v) || v.status === 'pending' ? 'None yet.' : 'None.')]),
      essential('Tokens', spent.children.length ? [spent] : [el('p', 'quiet', 'None spent.')]),
      essential('Files', touched.length ? touched : [el('p', 'quiet', 'None touched.')])
    ];
  }

  // technical rows follow the feed and the attempts.
  function technical(v) {
    var dl = el('dl', 'xmeta');
    row(dl, 'Started', v.started ? new Date(v.started).toLocaleString() : '');
    row(dl, 'Runs', v.loops > 1 ? String(v.loops) : '');
    if (v.kind && v.kind.indexOf('gate') >= 0 && v.status === 'passed') row(dl, 'Decision', v.accepted ? 'accepted' : 'rejected');
    row(dl, 'Given', v.input);
    row(dl, 'Outcome', v.outcome);
    return dl;
  }

  function itemUnitID(name, index) { return 'execution-' + encodeURIComponent(name) + '-item-' + index; }

  // itemBody is what an item of a for_each step shows: its state, what it
  // said and what it left, each in its own words rather than the step's.
  function itemBody(v, it, into) {
    var line = el('div', 'xhead statusline'), time = el('span', 'xtime', elapsed(it.started, it.finished));
    if (it.started && !it.finished) time.dataset.started = it.started;
    line.append(el('span', 'st st-' + it.status, says(it.status)), el('strong', 'xname', v.name + ' · ' + clip(itemName(it))), icon(v.kind), el('span', 'xkind', v.kind || ''), time);
    into.append(line);
    if (it.error) into.append(el('pre', 'err', it.error));
    var dl = el('dl', 'xmeta');
    row(dl, 'Model', it.model);
    row(dl, 'Tokens', tokens(it.tokens));
    row(dl, 'Outcome', it.outcome);
    if (dl.children.length) into.append(dl);
    if (it.output) into.append(essential('Output', [el('pre', '', it.output)]));
    var fd = feed((v.recent || []).filter(function (l) { return l.item === it.index; }), v.kind);
    if (!fd.children.length) fd.append(el('p', 'quiet', it.status === 'running' ? 'Nothing streamed yet.' : 'Nothing was streamed.'));
    into.append(fd);
    (it.attempts || []).forEach(function (a, i) {
      var d = el('details', 'execution');
      d.append(el('summary', '', 'Attempt ' + attemptNumber(i, it.dropped) + ' · ' + (a.kind === 'retry' ? 'retried' : 'loop iteration') + ' · ' + says(a.status)));
      if (a.output) d.append(el('pre', '', a.output));
      if (a.error) d.append(el('pre', 'err', a.error));
      into.append(d);
    });
  }

  // itemUnit is an item of a for_each step, open in the step's card the way
  // a looprail step's looprail is.
  function itemUnit(v, it, path) {
    var u = el('div', 'itemunit st-' + it.status);
    u.id = itemUnitID(v.name, it.index);
    itemBody(v, it, u);
    return u;
  }

  function section(path, st) {
    var s = el('section', 'live st-' + st);
    var head = el('div', 'livehead');
    head.append(el('span', 'st st-' + st, says(st)));
    s.append(head);
    var names = Array.from(byPath.get(path));
    names.forEach(function (name) {
      var v = steps.get(name);
      var part = el('div', 'unit');
      part.id = executionID(name);
      part.dataset.status = state(v);
      var self = el('a', 'xname', name); self.href = detailHash(cardOf.get(path).id, part.id);
      part.append(statusLine(v, self));
      if (v.error) part.append(el('pre', 'err', v.error));
      var f = failureRequest(name);
      if (f) part.append(answerButton(f));
      essentials(v).forEach(function (e) { part.append(e); });
      if (v.items && v.items.length) {
        part.append(el('h4', '', 'Items · ' + v.items.length));
        v.items.forEach(function (it) { part.append(itemUnit(v, it, path)); });
      }
      if (v.recent && v.recent.length) {
        var outputDetails = el('details', 'execution'); outputDetails.id = outputID(name);
        outputDetails.append(el('summary', '', 'Output'));
        var lines = feed(v.recent, v.kind);
        lines.classList.add('recent');
        outputDetails.append(lines); part.append(outputDetails);
      }
      part.append(el('h4', '', 'Attempts'));
      var attempts = (v.attempts || []).concat([v]);
      attempts.forEach(function (a, i) {
        var n = attemptNumber(i, v.dropped);
        if (i === 1 && v.dropped) part.append(el('p', '', v.dropped + (v.dropped === 1 ? ' earlier attempt is' : ' earlier attempts are') + ' not kept'));
        var detail = el('details', 'execution'); detail.id = executionID(name) + '-attempt-' + n;
        var kind = a === v ? 'current' : a.kind === 'retry' ? 'retried' : 'loop iteration';
        var summary = el('summary', '', 'Attempt ' + n + ' · ' + kind + (a.retry ? ' · person\'s retry ' + a.retry : '') + ' · ' + says(a.status) + ' · ' + elapsed(a.started, a.finished));
        detail.append(summary);
        var link = el('a', '', 'Link to this attempt'); link.href = detailHash(cardOf.get(path).id, detail.id); detail.append(link);
        if (a.retry) detail.append(el('p', 'feedback', a.feedback ? 'A person retried it, saying: ' + a.feedback : 'A person retried it, with no feedback.'));
        if (a.items) a.items.forEach(function (it) {
          (it.attempts || []).concat([it]).forEach(function (itemAttempt, j) {
            var m = attemptNumber(j, it.dropped);
            var itemDetails = el('details', 'execution');
            itemDetails.id = detail.id + '-item-' + it.index + '-attempt-' + m;
            itemDetails.append(el('summary', '', clip(itemName(it)) + ' · attempt ' + m + (itemAttempt.kind === 'retry' ? ' · retried' : '') + ' · ' + says(itemAttempt.status)));
            var itemLink = el('a', '', 'Link to item attempt'); itemLink.href = detailHash(cardOf.get(path).id, itemDetails.id); itemDetails.append(itemLink);
            if (itemAttempt.output) itemDetails.append(el('pre', '', itemAttempt.output));
            if (itemAttempt.error) itemDetails.append(el('pre', 'err', itemAttempt.error));
            detail.append(itemDetails);
          });
        });
        if (a.output) detail.append(el('pre', '', a.output));
        if (a.error) detail.append(el('pre', 'err', a.error));
        if (a.outputs) detail.append(el('pre', '', JSON.stringify(a.outputs, null, 2)));
        if (a.recent) detail.append(el('pre', '', a.recent.map(function (l) { return l.text; }).join('\n')));
        part.append(detail);
      });
      var tech = technical(v);
      if (tech.children.length) part.append(el('h4', '', 'Details'), tech);
      s.append(part);
    });
    return s;
  }

  // The graph of the live page keeps moving with the run. Under it a strip
  // lists the units that run now, and a box picked on the graph deals a
  // deck with a card for each execution that went through it: a looprail step's
  // items, say, each with its stream and its outputs.
  function inGraph() { return document.body.dataset.mode === 'graph'; }
  function state(v) { return askingExecution(v) ? 'asking' : v.status; }
  function alive(v) { var st = v && state(v); return st === 'running' || st === 'asking'; }
  function activeUnits() {
    return Array.from(steps.values()).filter(function (v) { return alive(v) && v.kind !== 'looprail'; })
      .sort(function (a, b) { return (a.started || '') < (b.started || '') ? -1 : (a.started || '') > (b.started || '') ? 1 : 0; });
  }

  var stage = document.querySelector('.stage'), graphBox = stage && stage.querySelector('.graph');
  var dock = el('section', 'dock'), stripHead = el('h3', 'docktitle'), strip = el('div', 'strip'), deckBox = el('div', 'deck');
  dock.setAttribute('aria-label', 'What the run does now');
  deckBox.hidden = true;
  deckBox.tabIndex = -1;
  dock.append(stripHead, strip, deckBox);
  var side = document.querySelector('.view .side');
  if (side) side.querySelector('.panebtn').after(dock); else if (graphBox) graphBox.after(dock);
  var deck = null, stripCards = new Map(), nodeByID = new Map(), followed = '';
  $$('.flow .node').forEach(function (n) { nodeByID.set(n.dataset.id, n); });

  function paintEdges() {
    $$('.flow .e').forEach(function (e) {
      var n = nodeByID.get(e.dataset.to);
      e.classList.toggle('alive', !!n && (n.classList.contains('st-running') || n.classList.contains('st-asking')));
    });
  }

  function oneLine(t, n) { t = String(t).replace(/\s+/g, ' ').trim(); return t.length > n ? '…' + t.slice(t.length - n) : t; }

  function lastLine(v) {
    var r = v.recent || [], l = r[r.length - 1];
    if (!l) return v.waiting ? 'waiting for ' + v.waiting : 'starting';
    if (l.kind === 'file') return 'file ' + l.text.split('\n')[0];
    var tag = { thought: 'thinking: ', command: '$ ', decision: 'decision: ' }[l.kind] || '';
    return tag + oneLine(l.text, 140);
  }

  function paintStrip() {
    var active = activeUnits(), kept = new Set();
    stripHead.textContent = active.length ? 'Running now · ' + active.length : over ? 'The run is over' : 'Nothing runs right now';
    stripHead.classList.toggle('on', active.length > 0);
    active.forEach(function (v, i) {
      kept.add(v.name);
      var b = stripCards.get(v.name);
      if (!b) {
        b = el('button', 'act');
        b.type = 'button';
        b.addEventListener('click', function () { var x = steps.get(b.dataset.name); if (x) openDeck(x.path, x.name, true); });
        stripCards.set(v.name, b);
      }
      b.dataset.name = v.name;
      b.className = 'act st-' + state(v) + ' k-' + v.kind + (deck && deck.name === v.name ? ' on' : '');
      var head = el('span', 'acthead'), time = el('span', 'acttime', elapsed(v.started));
      if (v.started) time.dataset.started = v.started;
      head.append(icon(v.kind), el('span', 'actkind', v.kind), time);
      var meta = [v.tools ? v.tools + (v.tools === 1 ? ' tool call' : ' tool calls') : '', changes(v.changes), tokens(v.tokens)].filter(Boolean).join(' · ');
      b.replaceChildren(head, el('span', 'actname', v.name), el('span', 'actline', lastLine(v)), el('span', 'actmeta', meta));
      if (strip.children[i] !== b) strip.insertBefore(b, strip.children[i] || null);
    });
    stripCards.forEach(function (b, name) { if (!kept.has(name)) { b.remove(); stripCards.delete(name); } });
  }

  // feed lays out what a unit streamed: thinking and talk as text, shell
  // output as one block, each tool call as one line that says when it
  // ends, decisions, and each file written or read as a fold with its text.
  function feed(lines, kind) {
    var box = el('div', 'feed'), pre = null, calls = new Map();
    // An agent's log is what its harness wrote to stderr: kept, but folded.
    var folded = kind && kind.indexOf('shell') < 0;
    lines.forEach(function (l) {
      var who = l.item !== undefined && l.item !== null ? '[' + l.item + '] ' : '';
      if (l.kind === 'log' || l.kind === 'command') {
        if (!pre) {
          pre = el('pre', 'fl-log');
          if (folded && l.kind === 'log') {
            var fold = el('details', 'fl-stderr'), sum = el('summary', '', 'log');
            fold.append(sum, pre);
            box.append(fold);
          } else box.append(pre);
        }
        pre.append(el('span', l.kind === 'command' ? 'fl-cmd' : '', who + (l.kind === 'command' ? '$ ' : '') + l.text + '\n'));
        var label = pre.parentNode.tagName === 'DETAILS' && pre.parentNode.firstChild;
        if (label) label.textContent = 'log \u00b7 ' + pre.childNodes.length + (pre.childNodes.length === 1 ? ' line' : ' lines');
        return;
      }
      pre = null;
      if (l.kind === 'file') {
        var nl = l.text.indexOf('\n'), d = el('details', 'fl-file'), sum = el('summary');
        sum.append(el('span', 'fl-tag', 'file'), who + (nl < 0 ? l.text : l.text.slice(0, nl)));
        d.append(sum, el('pre', '', nl < 0 ? '' : l.text.slice(nl + 1)));
        box.append(d);
        return;
      }
      var text = l.text, m = l.kind === 'tool' && /^(call|done|failed): /.exec(text);
      if (m) {
        text = text.slice(m[0].length);
        var title = m[1] === 'done' ? text.replace(/ \(\+\d+ -\d+\)$/, '') : text, open = calls.get(who + title);
        if (m[1] !== 'call' && open) {
          open.className = 'fl-tool fl-' + m[1];
          open.lastChild.textContent = who + text;
          calls.delete(who + title);
          return;
        }
      }
      var p = el('div', 'fl-' + l.kind + (m ? ' fl-' + m[1] : ''));
      var tag = { thought: 'thinking', tool: 'tool', decision: 'decision' }[l.kind];
      if (tag) p.append(el('span', 'fl-tag', tag));
      p.append(el('span', '', who + text));
      if (m && m[1] === 'call') calls.set(who + text, p);
      box.append(p);
    });
    return box;
  }

  function execCard(v) {
    var st = state(v), c = el('article', 'xcard st-' + st + ' k-' + v.kind);
    c.append(statusLine(v, el('strong', 'xname', v.name)));
    if (v.error) c.append(el('pre', 'err', v.error));
    var f = failureRequest(v.name);
    if (f) c.append(answerButton(f));
    essentials(v).forEach(function (e) { c.append(e); });
    var fd = feed(v.recent || [], v.kind);
    if (!fd.children.length) fd.append(el('p', 'quiet', alive(v) ? 'Nothing streamed yet.' : 'Nothing was streamed.'));
    c.append(fd);
    var tech = technical(v);
    if (tech.children.length) c.append(tech);
    var card = cardOf.get(v.path);
    if (card) { var a = el('a', 'xlink', 'Open the full details'); a.href = detailHash(card.id, executionID(v.name)); c.append(a); }
    return c;
  }

  function deckNames() { return deck ? Array.from(byPath.get(deck.path) || []) : []; }

  function markPicked() {
    $$('.flow .node.picked').forEach(function (n) { n.classList.remove('picked'); });
    if (!deck) return;
    var sel = deck.item === null ? '.flow .node' + byAttr(deck.path) : '.flow .node.item' + byAttr(deck.path, 'data-of') + '[data-item="' + deck.item + '"]';
    $$(sel).forEach(function (n) { n.classList.add('picked'); });
  }

  function openDeck(path, name, user, item) {
    deck = { path: path, name: name || null, item: item === undefined ? null : item, built: null };
    markPicked();
    paintDeck(null);
    paintStrip();
    if (user) deckBox.focus({ preventScroll: true });
  }

  function closeDeck() {
    deck = null;
    $$('.flow .node.picked').forEach(function (n) { n.classList.remove('picked'); });
    deckBox.hidden = true;
    deckBox.replaceChildren();
    paintStrip();
  }

  function flip(delta) {
    if (deck.item !== null) {
      var list = itemsOf(deck.path), at = list.findIndex(function (it) { return it.index === deck.item; });
      if (list.length < 2) return;
      deck.item = list[(Math.max(0, at) + delta + list.length) % list.length].index;
      markPicked();
      paintDeck(null);
      return;
    }
    var names = deckNames();
    if (names.length < 2) return;
    var i = Math.max(0, names.indexOf(deck.name));
    deck.name = names[(i + delta + names.length) % names.length];
    deck.wasAlive = false;
    paintDeck(delta > 0 ? 'next' : 'prev');
    paintStrip();
  }

  // paintDeck shows the deck's front card. A flip deals the next card with
  // the old one flying off the top or tucked under the deck; an update
  // only refreshes the front card, keeping where its stream was scrolled.
  function paintItemDeck() {
    var list = itemsOf(deck.path), it = list.find(function (x) { return x.index === deck.item; }), card = cardOf.get(deck.path);
    var names = Array.from(byPath.get(deck.path) || []), v = steps.get(names[names.length - 1]);
    deckBox.hidden = false;
    var head = deckBox.querySelector('.deckhead'), stack = deckBox.querySelector('.stack');
    if (!head) { head = el('div', 'deckhead'); stack = el('div', 'stack'); deckBox.append(head, stack); }
    var prev = el('button', 'btn', '‹'), next = el('button', 'btn', '›'), shut = el('button', 'btn', 'Close');
    prev.type = next.type = shut.type = 'button';
    prev.setAttribute('aria-label', 'Previous item');
    next.setAttribute('aria-label', 'Next item');
    prev.disabled = next.disabled = list.length < 2;
    prev.addEventListener('click', function () { flip(-1); });
    next.addEventListener('click', function () { flip(1); });
    shut.addEventListener('click', closeDeck);
    var at = list.indexOf(it);
    head.replaceChildren(el('h3', 'decktitle', (card ? card.querySelector('.name').textContent : deck.path) + ' · ' + (it ? clip(itemName(it)) : 'item ' + deck.item)),
      el('span', 'deckcount', at < 0 ? 'not started' : (at + 1) + ' of ' + list.length + ' items'), prev, next, shut);
    var fresh = el('article', 'xcard item st-' + (it ? it.status : 'pending') + ' k-' + (v ? v.kind : ''));
    if (it && v) {
      itemBody(v, it, fresh);
      if (card) { var a = el('a', 'xlink', 'Open the full details'); a.href = detailHash(card.id, itemUnitID(v.name, it.index)); fresh.append(a); }
    } else fresh.append(el('p', 'quiet', 'This item has not started.'));
    var old = stack.querySelector('.xcard'), oldFeed = old && old.querySelector('.feed');
    var stick = !oldFeed || oldFeed.scrollHeight - oldFeed.scrollTop - oldFeed.clientHeight < 40, top = oldFeed ? oldFeed.scrollTop : 0;
    var opened = new Set(old ? $$('details', old).map(function (d, n) { return d.open ? n : -1; }) : []);
    stack.replaceChildren(fresh);
    $$('details', fresh).forEach(function (d, n) { if (opened.has(n)) d.open = true; });
    var f = fresh.querySelector('.feed');
    if (f) f.scrollTop = stick ? f.scrollHeight : top;
    deck.built = null;
  }

  function paintDeck(dir) {
    if (!deck) return;
    if (deck.item !== null) { paintItemDeck(); return; }
    var names = deckNames();
    if (deck.name && names.indexOf(deck.name) < 0) deck.name = null;
    if (!deck.name && names.length) {
      var live = names.filter(function (n) { return alive(steps.get(n)); });
      deck.name = live[0] || names[names.length - 1];
    }
    var v = deck.name && steps.get(deck.name), card = cardOf.get(deck.path), i = names.indexOf(deck.name);
    deckBox.hidden = false;
    var head = deckBox.querySelector('.deckhead'), stack = deckBox.querySelector('.stack');
    if (!head) {
      head = el('div', 'deckhead');
      stack = el('div', 'stack');
      deckBox.append(head, stack);
      var startX = null;
      stack.addEventListener('pointerdown', function (e) { if (e.pointerType !== 'mouse') startX = e.clientX; });
      stack.addEventListener('pointerup', function (e) { if (startX !== null && Math.abs(e.clientX - startX) > 50) flip(e.clientX < startX ? 1 : -1); startX = null; });
      stack.addEventListener('click', function (e) { if (e.target.closest('.ghost')) flip(1); });
    }
    var prev = el('button', 'btn', '‹'), next = el('button', 'btn', '›'), shut = el('button', 'btn', 'Close');
    prev.type = next.type = shut.type = 'button';
    prev.setAttribute('aria-label', 'Previous execution');
    next.setAttribute('aria-label', 'Next execution');
    prev.disabled = next.disabled = names.length < 2;
    prev.addEventListener('click', function () { flip(-1); });
    next.addEventListener('click', function () { flip(1); });
    shut.addEventListener('click', closeDeck);
    var title = el('h3', 'decktitle', card ? card.querySelector('.name').textContent : deck.path);
    var where = el('span', 'deckcount', names.length ? (i + 1) + ' of ' + names.length + (names.length === 1 ? ' execution' : ' executions') : 'not run yet');
    head.replaceChildren(title, where, prev, next, shut);
    var front = stack.querySelector('.xcard:not(.out-next):not(.out-prev)');
    var fresh = v ? execCard(v) : el('article', 'xcard st-pending');
    if (!v) {
      fresh.append(el('p', 'quiet', 'Nothing has run through this step yet.'));
      if (card) { var a = el('a', 'xlink', 'Open the step'); a.href = '#' + card.id; fresh.append(a); }
    }
    var ghosts = $$('.ghost', stack);
    for (var k = ghosts.length; k < Math.min(2, Math.max(0, names.length - 1)); k++) { var g = el('div', 'ghost'); g.style.setProperty('--d', String(k + 1)); stack.prepend(g); }
    $$('.ghost', stack).forEach(function (g, k) { g.hidden = k >= names.length - 1; });
    if (front && !dir && deck.built === deck.name) {
      var oldFeed = front.querySelector('.feed'), stick = oldFeed && oldFeed.scrollHeight - oldFeed.scrollTop - oldFeed.clientHeight < 40, top = oldFeed ? oldFeed.scrollTop : 0;
      var opened = new Set($$('details', front).map(function (d, n) { return d.open ? n : -1; }));
      front.replaceWith(fresh);
      $$('details', fresh).forEach(function (d, n) { if (opened.has(n)) d.open = true; });
      var newFeed = fresh.querySelector('.feed');
      if (newFeed) newFeed.scrollTop = stick ? newFeed.scrollHeight : top;
      return;
    }
    if (front) {
      front.classList.add(dir === 'prev' ? 'out-prev' : 'out-next');
      setTimeout(function () { front.remove(); }, 450);
    }
    if (dir) fresh.classList.add('in-' + dir);
    stack.append(fresh);
    var f = fresh.querySelector('.feed');
    if (f) f.scrollTop = f.scrollHeight;
    deck.built = deck.name;
  }

  deckBox.addEventListener('keydown', function (e) {
    if (e.target.closest('input, textarea, select, summary')) return;
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') { e.preventDefault(); e.stopPropagation(); flip(e.key === 'ArrowRight' ? 1 : -1); }
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeDeck(); }
  });

  // A box picked on the graph deals its deck; a failed one, or one whose
  // failure the run asks about, opens the failure instead, in Graph over
  // its deck.
  document.addEventListener('looprail-pick', function (e) {
    if (!e.detail.path) return;
    if (e.detail.item !== null && e.detail.item !== undefined) {
      e.preventDefault();
      if (e.detail.mode === 'graph') openDeck(e.detail.path, null, true, e.detail.item);
      else { var parent = cardOf.get(e.detail.path), names = Array.from(byPath.get(e.detail.path) || []); if (parent && names.length) location.hash = detailHash(parent.id, itemUnitID(names[names.length - 1], e.detail.item)); }
      return;
    }
    var f = failureOf(e.detail.path);
    if (f) {
      e.preventDefault();
      if (e.detail.mode === 'graph') openDeck(e.detail.path, f.name, false);
      openFailure(f.request, f.name);
      return;
    }
    if (e.detail.mode !== 'graph') return;
    e.preventDefault();
    openDeck(e.detail.path, null, true);
  });

  // followGraph opens the looprail steps that hold what runs now, and keeps the
  // deck on the first running execution: always when asked, and otherwise
  // once the one it shows has run and stopped, even if nothing runs in
  // between, so a card picked by hand stays.
  function followGraph(now) {
    var active = activeUnits(), ids = [];
    active.forEach(function (v) { $$('.flow .node' + byAttr(v.path)).forEach(function (n) { ids.push(n.dataset.id); }); });
    var shown = deck && deck.name && steps.get(deck.name);
    if (active[0] && (now || !deck || deck.wasAlive && !alive(shown))) openDeck(active[0].path, active[0].name, false);
    if (deck) deck.wasAlive = deck.wasAlive || alive(deck.name && steps.get(deck.name));
    // After the deck, which changes the room the graph has.
    var key = ids.join(' ');
    if ((now || key !== followed) && window.looprailGraph) { followed = key; window.looprailGraph.reveal(ids, true); }
  }
  document.addEventListener('looprail-navigation', function () { if (follow && inGraph()) followGraph(false); });

  // attemptNumber counts the attempts the server no longer keeps, which come
  // after the first.
  function attemptNumber(i, dropped) { return i === 0 ? 1 : i + 1 + (dropped || 0); }
  function executionID(name) { return 'execution-' + encodeURIComponent(name); }
  function outputID(name) { return executionID(name) + '-output'; }
  // detailHash links to a step's detail opened on the part id. A ~ in it,
  // which encodeURIComponent keeps, would split the address.
  function detailHash(cardID, id) { return '#' + cardID + '~detail~' + encodeURIComponent(id).replace(/~/g, '%7E'); }

  // The overview groups the executions by their top looprail step, such as a
  // wave, with the groups that still have work open and the rest collapsed.
  var overviewOpen = new Map();
  function paintOverview() {
    var order = [], byGroup = new Map();
    steps.forEach(function (v, name) {
      var i = name.indexOf('/'), g = i < 0 ? '' : name.slice(0, i);
      if (!byGroup.has(g)) { byGroup.set(g, []); order.push(g); }
      byGroup.get(g).push(v);
    });
    var state = function (v) { return askingExecution(v) ? 'asking' : v.status; };
    var heads = {asking:'Needs your input', running:'Running now', failed:'Unresolved failures', pending:'Waiting', passed:'Completed', skipped:'Skipped'};
    $$('.activity-list').forEach(function (list) {
      var fragment = document.createDocumentFragment();
      order.forEach(function (g) {
        var values = byGroup.get(g), counts = {};
        values.forEach(function (v) { counts[state(v)] = (counts[state(v)] || 0) + 1; });
        var open = ['asking', 'running', 'failed', 'pending'].some(function (k) { return counts[k]; });
        var group = el('details', 'overview-group'), summary = el('summary');
        group.dataset.group = g;
        group.open = overviewOpen.has(g) ? overviewOpen.get(g) : open;
        summary.append(el('strong', '', g || 'Steps'), el('small', '', Object.keys(heads).filter(function (k) { return counts[k]; }).map(function (k) { return counts[k] + ' ' + says(k); }).join(' · ')));
        summary.addEventListener('click', function () { overviewOpen.set(g, !group.open); });
        group.append(summary);
        Object.keys(heads).forEach(function (st) {
          var rows = values.filter(function (v) { return state(v) === st; });
          if (!rows.length) return;
          group.append(el('h4', '', heads[st]));
          rows.forEach(function (v) {
            var c = cardOf.get(v.path); if (!c) return;
            var a = el('a', '', (g ? v.name.slice(g.length + 1) : v.name) + ' · ' + says(st));
            a.href = detailHash(c.id, executionID(v.name));
            if (v.output) a.append(el('small', '', v.output));
            if (v.waiting) a.append(el('small', '', v.waiting));
            group.append(a);
          });
        });
        fragment.append(group);
      });
      if (!fragment.childNodes.length) fragment.append(el('p', '', 'Open Graph to explore this looprail.'));
      list.replaceChildren(fragment);
    });
    $$('.tree li.group').forEach(function (li) {
      var counts = {running:0, pending:0, passed:0, failed:0, asking:0};
      var path = li.dataset.path;
      steps.forEach(function (v) { if (v.path.indexOf(path + '/') === 0) { var st = askingExecution(v) ? 'asking' : v.status; if (counts[st] !== undefined) counts[st]++; } });
      var summary = li.querySelector(':scope > details > summary'), badge = summary.querySelector('.group-counts');
      if (!badge) { badge = el('span', 'group-counts'); summary.append(badge); }
      badge.textContent = counts.running + ' running · ' + counts.pending + ' waiting · ' + counts.passed + ' completed · ' + counts.failed + ' failed · ' + counts.asking + ' needs input';
      var details = summary.parentNode;
      if (!details.dataset.initialized && Object.values(counts).some(Boolean)) {
        details.open = !!(counts.running || counts.asking || counts.failed || counts.pending);
        details.dataset.initialized = 'true';
      }
    });
  }

  function revealExecution(user) {
    var id = window.looprailHash().target; if (!id) return;
    var target = $$('.panel [id]').find(function (e) { return e.id === id; });
    $$('.panel .unit').forEach(function (unit) { var rest = id.slice(unit.id.length); unit.hidden = id.indexOf(unit.id) !== 0 || rest !== '' && rest !== '-output' && rest.indexOf('-attempt-') !== 0; });
    $$('.panel .livehead').forEach(function (head) { head.hidden = true; });
    if (target) for (var ancestor = target; ancestor && !ancestor.classList.contains('panel'); ancestor = ancestor.parentNode) { if (ancestor.tagName === 'DETAILS') ancestor.open = true; }
    executionRows.forEach(function (row) {
      var selected = row.hash === location.hash;
      if (selected) row.setAttribute('aria-current', 'step'); else row.removeAttribute('aria-current');
      if (selected && user) for (var p = row.parentNode; p && p !== document.body; p = p.parentNode) { if (p.tagName === 'DETAILS') p.open = true; }
    });
  }
  document.addEventListener('looprail-navigation', function () { revealExecution(true); paintRequests(); });

  var groups = new Map(), executionRows = new Map();
  function paintExecutions(expand) {
    var outline = document.querySelector('.outline'); if (!outline) return;
    var tree = outline.querySelector('.execution-tree');
    if (!tree) { tree = el('div', 'execution-tree'); outline.append(tree); }
    var q = outline.querySelector('.filter').value.toLowerCase(), st = outline.querySelector('.status-filter').value;
    steps.forEach(function (v, name) {
      var parts = name.split('/'), parent = tree, prefix = '';
      parts.slice(0, -1).forEach(function (part) {
        prefix += (prefix ? '/' : '') + part;
        var group = groups.get(prefix);
        if (!group) {
          group = el('details', 'execution-group'); group.append(el('summary', '', part)); parent.append(group); groups.set(prefix, group);
          group.open = v.status === 'running' || askingExecution(v);
        }
        parent = group;
      });
      var a = executionRows.get(name), card = cardOf.get(v.path); if (!card) return;
      if (!a) { a = el('a', 'execution-row'); parent.append(a); executionRows.set(name, a); }
      var state = askingExecution(v) ? 'asking' : v.status;
      a.dataset.status = state; a.dataset.name = name;
      a.href = detailHash(card.id, executionID(name));
      a.textContent = parts[parts.length - 1] + ' · ' + says(state) + (v.waiting ? ' · ' + v.waiting : '');
      a.hidden = !!(st && st !== state || q && (name + ' ' + (v.input || '') + ' ' + (v.output || '')).toLowerCase().indexOf(q) < 0);
    });
    outline.querySelector('.nomatch').hidden = Array.from(executionRows.values()).some(function (a) { return !a.hidden; });
    Array.from(groups.entries()).reverse().forEach(function (pair) {
      var group = pair[1], rows = $$('.execution-row', group), visible = rows.filter(function (a) { return !a.hidden; });
      group.hidden = !visible.length;
      var counts = {};
      rows.forEach(function (a) { var st = says(a.dataset.status); counts[st] = (counts[st] || 0) + 1; });
      group.querySelector('summary').textContent = pair[0].split('/').pop() + ' · ' + Object.keys(counts).map(function (k) { return counts[k] + ' ' + k; }).join(' · ');
      if (!group.dataset.initialized) { group.open = rows.some(function (a) { return a.dataset.status === 'running' || a.dataset.status === 'asking'; }); group.dataset.initialized = 'true'; }
      if (expand === true && (q || st) && visible.length) group.open = true;
    });
  }
  $$('.filter, .status-filter').forEach(function (e) { e.addEventListener('input', function () { paintExecutions(true); }); e.addEventListener('change', function () { paintExecutions(true); }); });

  function keep(v) {
    var old = steps.get(v.name);
    if (old && !v.recent) v.recent = old.recent;
    steps.set(v.name, v);
    if (!byPath.has(v.path)) byPath.set(v.path, new Set());
    byPath.get(v.path).add(v.name);
    touch(v.path);
  }

  function live(name, line) {
    var v = steps.get(name);
    if (!v) return;
    if (line.kind === 'tool' && line.text.indexOf('call: ') === 0) v.tools = (v.tools || 0) + 1;
    var r = v.recent || (v.recent = []);
    var last = r[r.length - 1];
    var chunk = line.kind === 'thought' || line.kind === 'message';
    if (chunk && last && last.kind === line.kind && last.item === line.item) last.text = (last.text + line.text).slice(-4000);
    else r.push(line);
    if (r.length > 80) r.splice(0, r.length - 80);
    keepTrail(name, line);
    touch(v.path);
  }

  // The trail is the run's last lines from every step, newest at the bottom,
  // kept as the server keeps them so a reconnect starts from the same lines.
  var trail = [], trailQueued = false;
  var trailBox = document.getElementById('trail'), trailList = trailBox.querySelector('.trail-lines');
  if (localStorage.getItem('looprail-trail') === 'closed') trailBox.open = false;
  trailBox.addEventListener('toggle', function () { localStorage.setItem('looprail-trail', trailBox.open ? 'open' : 'closed'); });

  function keepTrail(name, line) {
    var last = trail[trail.length - 1];
    var chunk = line.kind === 'thought' || line.kind === 'message';
    if (chunk && last && last.step === name && last.kind === line.kind && last.item === line.item) last.text = (last.text + line.text).slice(-4000);
    else trail.push({ step: name, item: line.item, kind: line.kind, text: line.text });
    if (trail.length > 10) trail.splice(0, trail.length - 10);
    queueTrail();
  }

  function queueTrail() {
    if (trailQueued) return;
    trailQueued = true;
    requestAnimationFrame(function () { trailQueued = false; paintTrail(); });
  }

  function trailRows() {
    var rows = [];
    trail.forEach(function (l) {
      var lines = l.kind === 'file' ? [l.text.split('\n')[0]] : l.text.split('\n').filter(function (t) { return t.trim(); });
      lines.forEach(function (t) { rows.push({ step: l.step, item: l.item, kind: l.kind, text: t }); });
    });
    return rows.slice(-10);
  }

  function paintTrail() {
    var tags = { thought: 'thinking', message: 'says', log: 'log', command: '$', tool: 'tool', decision: 'decision', file: 'file' };
    var rows = trailRows().map(function (r) {
      var li = el('li', 'fl-' + r.kind), who = el('button', 'trail-step', r.step + (r.item !== undefined && r.item !== null ? ' [' + r.item + ']' : ''));
      who.type = 'button';
      who.addEventListener('click', function () { var v = steps.get(r.step); if (v) openDeck(v.path, v.name, true, r.item); });
      li.append(who, el('span', 'fl-tag', tags[r.kind] || r.kind), el('span', 'trail-text', r.text));
      li.title = r.text;
      return li;
    });
    if (!rows.length) rows.push(el('li', 'trail-empty', 'Nothing has run yet.'));
    trailList.replaceChildren.apply(trailList, rows);
  }

  // paintWhere shows, beside the title, the run folder and its checkpoint.
  function paintWhere() {
    $$('.rundir').forEach(function (e) { e.textContent = run.dir || ''; e.parentNode.hidden = !run.dir; });
    $$('.runcheckpoint').forEach(function (e) { e.textContent = run.checkpoint || ''; e.parentNode.hidden = !run.checkpoint; });
  }

  function paintBar() {
    var pill = bar.querySelector('.runstate'), text = bar.querySelector('.runtext');
    var n = { passed: 0, failed: 0, running: 0, skipped: 0 }, total = 0;
    steps.forEach(function (v) { total++; if (n[v.status] !== undefined) n[v.status]++; });
    var left = over && run.exit == null;
    var state = left ? 'pending' : over ? (run.exit === 0 ? 'passed' : 'failed') : run.state === 'running' ? 'running' : 'pending';
    pill.className = 'runstate st-' + state;
    if (over) {
      pill.textContent = left ? 'not followed' : 'run over';
      text.textContent = left ? run.verdict + '.' : 'The run is over: exit ' + run.exit + ', ' + run.verdict + '.';
      if (run.changes) text.append(' Changes: ' + changes(run.changes) + '.');
      if (run.resume) {
        text.append(' To continue it, run ');
        text.append(el('code', '', run.resume));
      }
      return;
    }
    pill.textContent = run.state === 'running' ? 'running' : run.state;
    var parts = [];
    if (n.running) parts.push(n.running + ' running');
    if (n.passed) parts.push(n.passed + ' passed');
    if (n.failed) parts.push(n.failed + ' failed');
    if (n.skipped) parts.push(n.skipped + ' skipped');
    var t = null;
    steps.forEach(function (v) {
      if (v.tokens) t = { in: (t ? t.in : 0) + v.tokens.in, out: (t ? t.out : 0) + v.tokens.out, context: (t ? t.context || 0 : 0) + (v.tokens.context || 0) };
    });
    if (t) parts.push(tokens(t));
    if (run.changes) parts.push(changes(run.changes));
    Object.keys(limits).sort().forEach(function (k) {
      var l = limits[k];
      if (l.max) parts.push(k + ' ' + l.in_use + '/' + l.max + (l.waiting ? ', ' + l.waiting + ' waiting' : ''));
    });
    if (requests.size) parts.push(requests.size === 1 ? 'the run waits for an answer' : 'the run waits for ' + requests.size + ' answers');
    text.textContent = parts.length ? parts.join(' · ') : 'The run is starting.';
  }

  function stepLink(r) {
    var p = el('p', 'asker');
    if (r.kind === 'inputs') { p.textContent = 'The run needs its inputs'; return p; }
    if (r.kind === 'checkpoint') { p.textContent = 'A checkpoint is in ' + r.dir; return p; }
    if (r.kind === 'proceed') { p.textContent = 'The checkpoint in ' + r.dir + ' does not match'; return p; }
    var name = r.step + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : '');
    var card = cardOf.get(r.path);
    if (card) {
      var a = el('a', '', name);
      a.href = '#' + card.id;
      p.append(a);
    } else p.append(el('code', '', name));
    p.append(' asks');
    return p;
  }

  function post(r, body, form, done) {
    var btns = $$('button', form), msg = form.querySelector('.msg');
    btns.forEach(function (b) { b.disabled = true; });
    msg.textContent = '';
    body.id = r.id;
    fetch('answer', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
      .then(function (res) { return res.json().then(function (j) { return { ok: res.ok, body: j }; }); })
      .then(function (res) {
        if (res.ok) { if (done) done(); return; }
        btns.forEach(function (b) { b.disabled = false; });
        if (res.body.errors) showErrors(form, res.body.errors);
        else msg.textContent = res.body.error || 'The answer was refused.';
      })
      .catch(function (e) {
        btns.forEach(function (b) { b.disabled = false; });
        msg.textContent = 'Could not post the answer: ' + e;
      });
  }

  function showErrors(form, errs) {
    $$('.ferr', form).forEach(function (e) { e.textContent = ''; });
    var general = [];
    (errs || []).forEach(function (e) {
      var slot = form.querySelector('.ferr[data-field="' + (window.CSS && CSS.escape ? CSS.escape(e.field) : e.field) + '"]');
      if (e.field && slot) slot.textContent = e.msg;
      else general.push((e.field ? e.field + ': ' : '') + e.msg);
    });
    form.querySelector('.msg').textContent = general.join('\n');
  }

  function choice(form, r, yes, no) {
    var p = el('p', 'actions');
    var a = el('button', 'btn primary', yes), b = el('button', 'btn', no);
    a.type = b.type = 'button';
    a.addEventListener('click', function () { post(r, { continue: true }, form); });
    b.addEventListener('click', function () { post(r, { continue: false }, form); });
    p.append(a, ' ', b);
    form.append(p);
  }

  function requestEl(r) {
    var form = el('form', 'request');
    form.dataset.id = r.id;
    form.dataset.path = r.path || '';
    form.dataset.step = r.step || '';
    form.noValidate = true;
    form.append(stepLink(r));
    if (isFailure(r)) {
      form.classList.add('failure');
      form.append(el('p', 'failline', oneLine(failureText(r, steps.get(r.step)), 160)));
      var p0 = el('p', 'actions');
      p0.append(answerButton(r));
      form.append(p0);
    } else if (r.kind === 'question') {
      form.append(el('pre', 'ask', r.ask));
      var ta = el('textarea');
      ta.rows = 3;
      ta.setAttribute('aria-label', 'Your answer');
      form.append(ta);
      var p = el('p', 'actions'), send = el('button', 'btn primary', 'Send the answer');
      send.type = 'submit';
      p.append(send);
      form.append(p);
      ta.addEventListener('keydown', function (e) {
        if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); form.requestSubmit(); }
      });
      form.addEventListener('submit', function (e) { e.preventDefault(); post(r, { text: ta.value }, form); });
    } else if (r.kind === 'checkpoint') {
      var saved = r.saved ? new Date(r.saved).toLocaleString() : '';
      form.append(el('p', '', 'It was saved ' + saved + '. Finished: ' + (r.finished && r.finished.length ? r.finished.join(', ') : 'nothing yet') + '.'));
      choice(form, r, 'Continue from the checkpoint', 'Start from the first step');
    } else if (r.kind === 'proceed') {
      form.append(el('pre', 'ask', r.why));
      form.append(el('p', '', 'Finished steps are not run again, even if they changed.'));
      choice(form, r, 'Proceed anyway', 'Stop');
    } else if (r.kind === 'inputs') {
      r.fields.forEach(function (f) {
        var wrap = el('div', 'field'), id = 'in-' + r.id + '-' + f.name;
        var lab = el('label');
        lab.htmlFor = id;
        lab.append(el('code', 'inname', f.name), ' ', el('span', 'type', f.describe));
        if (f.required) lab.append(' ', el('span', 'req', 'required'));
        wrap.append(lab);
        if (f.description) wrap.append(el('p', 'idesc', f.description));
        var input;
        if (f.type === 'enum' || f.type === 'bool') {
          input = el('select');
          var opts = f.type === 'bool' ? ['true', 'false'] : f.values || [];
          input.append(el('option', '', f.default ? 'default: ' + f.default : 'choose'));
          input.options[0].value = '';
          opts.forEach(function (o) { var op = el('option', '', o); op.value = o; input.append(op); });
        } else if (f.type === 'string') {
          input = el('textarea');
          input.rows = 4;
          if (f.default) input.placeholder = 'default: ' + f.default;
          input.addEventListener('keydown', function (e) {
            if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); form.requestSubmit(); }
          });
        } else {
          input = el('input');
          input.type = 'text';
          if (f.type === 'int' || f.type === 'float') input.inputMode = 'decimal';
          if (f.default) input.placeholder = 'default: ' + f.default;
        }
        input.id = id;
        input.name = f.name;
        if (f.given) input.value = f.given;
        wrap.append(input);
        var err = el('p', 'ferr');
        err.dataset.field = f.name;
        err.setAttribute('role', 'alert');
        wrap.append(err);
        form.append(wrap);
      });
      var pp = el('p', 'actions'), go = el('button', 'btn primary', 'Start the run');
      go.type = 'submit';
      pp.append(go);
      form.append(pp);
      form.addEventListener('submit', function (e) {
        e.preventDefault();
        var values = {};
        r.fields.forEach(function (f) { values[f.name] = form.elements.namedItem(f.name).value; });
        post(r, { values: values }, form);
      });
    }
    form.append(el('p', 'msg'));
    if (r.kind === 'question' && !isFailure(r)) {
      var disclosure = el('details'), summary = el('summary', '', r.ask); disclosure.append(summary);
      Array.from(form.children).slice(1).forEach(function (child) { disclosure.append(child); });
      form.append(disclosure);
    }
    box.append(form);
    return form;
  }

  function addRequest(r) {
    var had = requests.get(r.id);
    requests.set(r.id, r);
    var form = shown.get(r.id);
    if (!form) {
      form = requestEl(r);
      shown.set(r.id, form);
    }
    if (r.kind === 'inputs') showErrors(form, r.errors);
    if (had && had.path) touch(had.path);
    if (r.path) touch(r.path);
    box.hidden = false;
    paintRequests();
  }

  function closeRequest(id) {
    var r = requests.get(id);
    requests.delete(id);
    var form = shown.get(id);
    if (form) form.remove();
    shown.delete(id);
    if (failing && failing.id === id) closeFailure();
    if (r && r.path) touch(r.path);
    paintRequests();
  }

  function paintRequests() {
    box.hidden = requests.size === 0;
    var detail = document.body.dataset.mode === 'detail', target = window.looprailHash().target;
    shown.forEach(function (form) { form.hidden = detail && (form.dataset.path !== document.body.dataset.stepPath || target && target.indexOf(executionID(form.dataset.step)) !== 0); });
    var h = box.querySelector(':scope > h2');
    if (!h) { h = el('h2'); box.prepend(h); }
    h.textContent = requests.size === 1 ? 'The run asks' : 'The run asks ' + requests.size + ' things';
    paintOthers(h);
    touch('');
  }

  // paintOthers lists the questions the detail view hides, so one waiting
  // elsewhere in the run is a tap away rather than out of sight.
  function paintOthers(h) {
    var others = box.querySelector(':scope > .others');
    if (!others) { others = el('nav', 'others'); others.setAttribute('aria-label', 'Other open questions'); }
    h.after(others);
    var hidden = Array.from(shown.values()).filter(function (form) { return form.hidden; });
    others.hidden = !hidden.length;
    if (!hidden.length) { others.replaceChildren(); return; }
    var view = document.querySelector('.view');
    others.replaceChildren(el('p', '', hidden.length === 1 ? 'One more question waits elsewhere in the run:' : hidden.length + ' more questions wait elsewhere in the run:'));
    hidden.forEach(function (form) {
      var r = requests.get(form.dataset.id), card = r && cardOf.get(r.path);
      if (!r) return;
      var name = r.step ? r.step + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : '') : stepLink(r).textContent;
      var a = el('a', '', name + (r.ask ? ': ' + r.ask : ''));
      a.href = card && r.step ? detailHash(card.id, executionID(r.step)) : '#' + (view ? view.dataset.view : '') + '~overview';
      others.append(a);
    });
  }

  // A failure the run asks about is a question named after the failed step
  // until requests carry their choices.
  function isFailure(r) { return r.kind === 'question' && (!!r.failure || Array.isArray(r.choices) || /^Step .+ failed: /.test(r.ask || '')); }
  function failureRequest(name) { return Array.from(requests.values()).find(function (r) { return r.step === name && isFailure(r); }) || null; }

  // failureOf finds what the failure modal shows for a box: the failure the
  // run asks about, else an execution that failed.
  function failureOf(path) {
    var r = Array.from(requests.values()).find(function (q) { return q.path === path && isFailure(q); });
    if (r) return { request: r, name: r.step };
    var failed = Array.from(byPath.get(path) || []).find(function (n) { return steps.get(n).status === 'failed'; });
    return failed ? { request: null, name: failed } : null;
  }

  function failureText(r, v) {
    if (r && r.failure && r.failure.error) return r.failure.error;
    if (v && v.error) return v.error;
    return r ? r.ask.replace(/^Step .+? failed: /, '').replace(/\. Continue, or stop\?$/, '') : '';
  }

  // choicesOf is what the modal offers: the request's own choices, each
  // posted as an action, or Continue and Stop posted as the text answer the
  // question takes. An entry with no action is left out.
  var choiceLabels = { retry: 'Retry Step', skip: 'Skip', stop: 'Stop', feedback: 'Feedback', ask: 'Ask' };
  function choicesOf(r) {
    var offered = Array.isArray(r.choices) ? r.choices.filter(function (c) { return typeof c === 'string' && c; }) : [];
    if (!offered.length) return [{ label: 'Continue', text: 'continue', primary: true }, { label: 'Stop the run', text: 'stop' }];
    return offered.map(function (c, i) {
      return { action: c, label: choiceLabels[c] || c.charAt(0).toUpperCase() + c.slice(1), primary: i === 0 };
    });
  }

  // Feedback and ask send the box's text to the agent that did the work;
  // every other choice sends none.
  function takesText(c) { return c.action === 'feedback' || c.action === 'ask'; }

  function answerButton(r) {
    var b = el('button', 'btn primary', 'Answer the failure');
    b.type = 'button';
    b.addEventListener('click', function () { openFailure(r, r.step); });
    return b;
  }

  var modal = el('dialog', 'failmodal'), failBox = el('div', 'failbox'), failing = null;
  modal.setAttribute('aria-labelledby', 'failmodal-title');
  modal.append(failBox);
  document.body.append(modal);
  // The page's own keys, such as Esc going back or the arrows stepping,
  // stay out of the modal; the dialog closes itself on Esc.
  modal.addEventListener('keydown', function (e) { e.stopPropagation(); });
  modal.addEventListener('close', function () { failing = null; });
  modal.addEventListener('click', function (e) { if (e.target === modal || e.target.closest('.xlink')) closeFailure(); });

  function openFailure(r, name) {
    var v = steps.get(name), card = v && cardOf.get(v.path) || r && cardOf.get(r.path);
    failing = { id: r ? r.id : null };
    var title = el('h2', '', 'Step ' + (r && r.step ? r.step + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : '') : name) + ' failed');
    title.id = 'failmodal-title';
    var shut = el('button', 'btn', 'Close');
    shut.type = 'button';
    shut.addEventListener('click', closeFailure);
    var head = el('header', 'failhead');
    head.append(title, shut);
    var body = [head];
    if (v) body.push(statusLine(v, el('strong', 'xname', v.name)));
    body.push(el('h3', '', 'Error'), el('pre', 'err', failureText(r, v) || 'The step left no error.'));
    var f = r && r.failure;
    if (f && f.summary) body.push(el('h3', '', 'Explanation'), el('pre', 'summary', f.summary));
    if (f && f.reply) body.push(el('h3', '', 'The agent replied'), el('pre', 'summary', f.reply));
    if (f && f.session_error) body.push(el('h3', '', 'The agent\'s session failed'), el('pre', 'err', f.session_error));
    if (r) {
      var form = el('form', 'failform'), choices = choicesOf(r), feedback = null;
      form.noValidate = true;
      if (choices.some(takesText)) {
        var lab = el('label', '', 'To the agent that did the work: Feedback runs the step again with it, Ask gets its reply here');
        feedback = el('textarea');
        feedback.rows = 3;
        feedback.id = 'failmodal-feedback';
        lab.htmlFor = feedback.id;
        form.append(lab, feedback);
      }
      var actions = el('p', 'actions');
      choices.forEach(function (c) {
        var b = el('button', 'btn' + (c.primary ? ' primary' : ''), c.label);
        b.type = 'button';
        b.dataset.action = c.action || c.text;
        b.addEventListener('click', function () {
          var answer = c.action ? { action: c.action } : { text: c.text };
          if (takesText(c) && feedback && feedback.value.trim()) answer.text = feedback.value;
          post(r, answer, form, closeFailure);
        });
        actions.append(b);
      });
      form.append(actions, el('p', 'msg'));
      body.push(form);
    } else body.push(el('p', 'quiet', 'The run did not ask about this failure, so there is nothing to answer.'));
    if (card && v) { var a = el('a', 'xlink', 'Open the step'); a.href = detailHash(card.id, executionID(v.name)); body.push(a); }
    failBox.replaceChildren.apply(failBox, body);
    if (!modal.open) modal.showModal();
    var first = modal.querySelector('.actions .btn') || shut;
    first.focus();
  }

  function closeFailure() {
    failing = null;
    if (modal.open) modal.close();
  }

  function snapshot(m) {
    steps.forEach(function (v) { touch(v.path); });
    steps.clear();
    byPath.clear();
    var ids = new Set((m.requests || []).map(function (r) { return r.id; }));
    Array.from(requests.keys()).forEach(function (id) { if (!ids.has(id)) closeRequest(id); });
    run = m.run;
    limits = m.limits || {};
    (m.steps || []).forEach(keep);
    (m.requests || []).forEach(addRequest);
    trail = m.trail || [];
    queueTrail();
    paintInputs();
    ended();
  }

  // paintInputs puts a line on each box for every input its step reads,
  // with the value its run was given. The runs of a for_each step's items
  // share one picture, so a value they do not agree on shows how many
  // there are, and all of them on hover.
  var shownInputs = '';
  function paintInputs() {
    var text = JSON.stringify(run.inputs || {});
    if (text === shownInputs) return;
    shownInputs = text;
    var byRun = new Map();
    Object.keys(run.inputs || {}).forEach(function (prefix) {
      var key = prefix.replace(/\[\d+\]/g, '');
      if (!byRun.has(key)) byRun.set(key, []);
      byRun.get(key).push(run.inputs[prefix]);
    });
    var svgNS = 'http://www.w3.org/2000/svg', changed = false;
    $$('.node[data-inputs][data-path]').forEach(function (n) {
      var path = n.dataset.path, runs = byRun.get(path.slice(0, path.lastIndexOf('/') + 1)) || [];
      if (!n.dataset.w0) { n.dataset.w0 = n.dataset.w; n.dataset.h0 = n.dataset.h; }
      $$(':scope > .nin', n).forEach(function (t) { n.removeChild(t); });
      var w = +n.dataset.w0, h = +n.dataset.h0, before = n.querySelector(':scope > .toggle, :scope > .sub');
      n.dataset.inputs.split(' ').filter(Boolean).forEach(function (name) {
        var values = [];
        runs.forEach(function (r) { if (name in r) { var v = shownValue(r[name]); if (values.indexOf(v) < 0) values.push(v); } });
        if (!values.length) return;
        var line = name + ': ' + (values.length > 1 ? values.length + ' values' : clip(values[0]));
        var t = document.createElementNS(svgNS, 'text'), tip = document.createElementNS(svgNS, 'title');
        t.setAttribute('class', 'nin');
        t.setAttribute('x', '12');
        t.setAttribute('y', String(h + 4));
        tip.textContent = name + ': ' + values.join('\n');
        t.append(tip, line);
        n.insertBefore(t, before);
        w = Math.max(w, Math.trunc(Array.from(line).length * 11 * 3 / 5) + 24);
        h += 15;
      });
      if (String(w) !== n.dataset.w || String(h) !== n.dataset.h) changed = true;
      n.dataset.w = w; n.dataset.h = h;
    });
    if (changed && window.looprailGraph) window.looprailGraph.resized();
    byPath.forEach(function (_, path) { touch(path); });
  }

  function shownValue(v) { return typeof v === 'string' ? v : JSON.stringify(v); }

  function clip(text) {
    var chars = Array.from(text.replace(/\s+/g, ' '));
    return chars.length > 40 ? chars.slice(0, 39).join('') + '…' : chars.join('');
  }

  function ended() {
    if (run.state !== 'done') return;
    over = true;
    Array.from(requests.keys()).forEach(closeRequest);
    document.body.classList.add('over');
    if (src) src.close();
    touch('');
  }

  var src = null;
  function connect() {
    src = new EventSource('events');
    src.onmessage = function (e) {
      connected = true; lastEvent = Date.now();
      var m;
      try { m = JSON.parse(e.data); } catch (err) { return; }
      switch (m.type) {
        case 'snapshot': snapshot(m); break;
        case 'step': keep(m.step); break;
        case 'live': live(m.name, m.line); break;
        case 'request': addRequest(m.request); break;
        case 'closed': closeRequest(m.id); break;
        case 'limits': limits = m.limits || {}; touch(''); break;
        case 'run': run = m.run; paintInputs(); ended(); touch(''); break;
      }
    };
    src.onerror = function () {
      if (over) return;
      connected = false; freshness.textContent = 'Disconnected · reconnecting';
      bar.querySelector('.runstate').className = 'runstate st-pending';
      bar.querySelector('.runstate').textContent = 'reconnecting';
      if (src.readyState === EventSource.CLOSED) {
        bar.querySelector('.runtext').textContent = 'Lost the run: looprail may have stopped. Reload to try again.';
      }
    };
  }

  setInterval(function () {
    freshness.textContent = over ? 'Run ended' : !connected ? 'Disconnected · reconnecting' : 'Connected · updated ' + Math.round((Date.now() - lastEvent) / 1000) + 's ago';
    if (over) return;
    $$('[data-started]').forEach(function (e) { e.textContent = elapsed(e.dataset.started); });
  }, 1000);
  connect();
});
