// live-requests.js lets the live page answer the run. It fills
// #requests, in the order they arrived, with the failure bar, one slim row
// per failed step that the run waits on (its step, its error on one line,
// a chip for where the run's operator is with it, and Open), and a card per
// other open request but the offer to update the files, which
// live-migrate.js draws in the same panel: the review of a new run, which
// live-confirm.js draws, the inputs form, a step's question (a button per choice it
// offers, and a question a step's agent asks as live-ask.js draws it), a
// checkpoint to continue from, or a run to proceed with. Only a question
// that carries its failure is a failure. A row opens the failure modal
// of live-failure.js, which also opens on its own when a failure arrives
// that the page has not seen and no modal is open; while failures are open
// the tab's title starts with "(<n>) failed ·". looprail-answer for the path
// of a failure opens its modal, and for the path of any other request
// brings its card into view. A question marked elsewhere, as status --web
// shows one, is drawn with no way to answer it, and its failure modal
// shows read-only: it is answered where the run was started. Every answer
// goes through looprailLive.answer, and clicks bind by delegation on
// document.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var cards = new Map(), rows = new Map(), seen = new Set(), seq = 0;
  var box = null, bar = null, lead = null, rowList = null, heading = null, list = null;
  var TITLED = /^\(\d+\) failed · /;

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, how, value) {
    var b = el('button', 'btn' + (cls ? ' ' + cls : ''), words);
    b.type = how === 'submit' ? 'submit' : 'button';
    if (how && how !== 'submit') b.dataset.lrq = how;
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  function nameOf(r) { return (r.step || '') + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : ''); }
  function failing() { return window.looprailFailure; }
  function opStatus() { return window.looprailOpStatus; }

  function cardOf(path) {
    if (!path) return null;
    var esc = window.CSS && CSS.escape ? CSS.escape(path) : path.replace(/"/g, '\\"');
    return document.querySelector('article.card[id][data-path="' + esc + '"]');
  }

  // stepLink names the step a request comes from, as a link that opens it.
  function stepLink(r, said) {
    var card = cardOf(r.path), a;
    if (card) { a = el('a', 'lrq-step', nameOf(r)); a.href = '#' + card.id; }
    else a = el('code', 'lrq-step', nameOf(r));
    var p = el('p', 'lrq-from');
    p.append(a, ' ' + said);
    return p;
  }

  // A failure is a question that carries its failure, as the TUI has it;
  // its choices and the wording of ask never decide it. A question about no
  // step, such as the operator's once the run ended with turns queued, is
  // none.
  function isFailure(r) { return r.kind === 'question' && !r.about && !!r.failure; }
  function isOperatorQueue(r) { return r.kind === 'question' && r.about === 'operator_queue'; }
  // The offer to update the files is live-migrate.js's to draw.
  function isMigrate(r) { return r.kind === 'migrate'; }
  function migrates() { return window.looprailMigrate || null; }

  // askedBy names who asks a question: the operator, or the step.
  function askedBy(r, said) { return isOperatorQueue(r) ? el('p', 'lrq-from', 'The run ended, and its operator ' + said) : stepLink(r, said); }
  function answerable(r) { return !r.elsewhere; }
  function asks() { var a = window.looprailAsk; return a || null; }
  function isAgent(r) { return !!asks() && asks().is(r); }
  // choicesOf are a step's question's usable choices.
  function choicesOf(r) { return (Array.isArray(r.choices) ? r.choices : []).filter(function (c) { return typeof c === 'string' && c !== ''; }); }
  function capital(s) { return s.charAt(0).toUpperCase() + s.slice(1); }

  function textBox(label, holder) {
    var id = 'lrq-box-' + (++seq), lab = el('label', 'lrq-label', label), ta = el('textarea', 'lrq-box');
    ta.id = id;
    ta.rows = 3;
    lab.htmlFor = id;
    holder.append(lab, ta);
    return ta;
  }

  function message() {
    var p = el('p', 'lrq-msg');
    p.setAttribute('role', 'alert');
    return p;
  }

  // The failure bar.

  // drawRow fills a failure's row, again only when what it shows changed.
  function drawRow(row, r) {
    var f = failing(), s = opStatus(), w = s && s.working(r), sent = !!(f && f.sending(r.id));
    var state = s ? s.state(r) : 'none', error = r.failure && typeof r.failure.error === 'string' && r.failure.error ? r.failure.error : r.ask || '';
    var key = [r.id, nameOf(r), error, state, sent, r.elsewhere, w && w.t.started ? window.looprailOp.doing(w.t) : '', JSON.stringify(r.failure && r.failure.operator && r.failure.operator.recommended || null)].join('|');
    if (row.dataset.sig === key) return;
    row.dataset.sig = key;
    row.classList.toggle('is-sending', sent);
    var x = el('span', 'lrq-rowx', '✕'), t = el('span', 'lrq-rowt');
    x.setAttribute('aria-hidden', 'true');
    t.append(el('code', 'lrq-rowstep', nameOf(r)), ' failed');
    var parts = [x, t, el('span', 'lrq-rowerr', error || 'The step left no error.')];
    var c = s && f && s.chip(r, f.label);
    if (c) parts.push(c);
    parts.push(el('span', 'lrq-rowopen', sent ? 'Sending…' : r.elsewhere ? 'Show' : 'Open'));
    row.replaceChildren.apply(row, parts);
    row.setAttribute('aria-label', 'Step ' + nameOf(r) + ' failed: ' + error + (r.elsewhere ? '. Show it.' : '. Open it to answer.'));
  }

  function paintBar(fs) {
    var ids = new Set();
    fs.forEach(function (r) {
      ids.add(r.id);
      var row = rows.get(r.id);
      if (!row) {
        row = el('button', 'lrq-row');
        row.type = 'button';
        row.dataset.lrqOpen = r.id;
        rows.set(r.id, row);
      }
      drawRow(row, r);
    });
    rows.forEach(function (row, id) { if (!ids.has(id)) { row.remove(); rows.delete(id); } });
    var order = fs.map(function (r) { return rows.get(r.id); });
    if (order.length !== rowList.children.length || order.some(function (e, i) { return rowList.children[i] !== e; })) rowList.replaceChildren.apply(rowList, order);
    var elsewhere = fs.length && fs.every(function (r) { return r.elsewhere; });
    lead.textContent = elsewhere ? (fs.length === 1 ? 'A step failed: it is answered where the run was started' : fs.length + ' steps failed: they are answered where the run was started')
      : fs.length === 1 ? 'A step failed and the run waits for you' : fs.length + ' steps failed and the run waits for you';
    bar.hidden = !fs.length;
  }

  // title starts the tab's title with how many failures are open.
  function title() {
    var n = box ? rows.size : 0, plain = document.title.replace(TITLED, ''), want = n ? '(' + n + ') failed · ' + plain : plain;
    if (document.title !== want) document.title = want;
  }

  // otherModal is whether a modal other than the failure modal is open.
  function otherModal() {
    return Array.from(document.querySelectorAll('[aria-modal="true"]')).some(function (e) { return !e.closest('.lrq-ov') && e.getClientRects().length > 0; });
  }

  // The cards.

  // fill draws a request's card, all but the inputs form's fields.
  function fill(c) {
    var r = c.r, e = c.el, acts = el('div', 'lrq-acts');
    e.replaceChildren();
    e.className = 'lrq lrq-' + r.kind + (answerable(r) ? '' : ' is-elsewhere');
    if (r.kind === 'confirm' && answerable(r) && window.looprailConfirm) { window.looprailConfirm.fill(c); return; }
    if (!answerable(r)) {
      e.append(askedBy(r, 'asks'), el('pre', 'lrq-ask', r.ask || ''));
      e.append(el('p', 'lrq-text lrq-where', 'Answer it where the run was started: this page only follows the run.'));
      return;
    }
    if (isAgent(r)) { asks().fill(c); return; }
    if (isOperatorQueue(r)) {
      e.append(askedBy(r, 'asks'), el('pre', 'lrq-ask', r.ask || ''));
      (r.choices || []).forEach(function (c, i) { acts.append(button(c === 'finish' ? 'Finish the turns' : c === 'close' ? 'Close the run' : c, i === 0 ? 'primary' : '', 'action', c)); });
    } else if (r.kind === 'question') {
      e.append(stepLink(r, 'asks'), el('pre', 'lrq-ask', r.ask || ''));
      var picks = choicesOf(r);
      if (picks.length) {
        textBox('A note with your choice (optional)', e);
        picks.forEach(function (p, i) { acts.append(button(capital(p), i === 0 ? 'primary' : '', 'action', p)); });
      } else {
        textBox('Your answer', e);
        acts.append(button('Send the answer', 'primary', 'submit'));
      }
    } else if (r.kind === 'checkpoint') {
      var from = el('p', 'lrq-from', 'A checkpoint is in ');
      from.append(el('code', '', r.dir || ''));
      var saved = r.saved ? new Date(r.saved) : null;
      var when = saved && !isNaN(saved.getTime()) ? saved.toLocaleString() : r.saved || 'at an unknown time';
      var done = r.finished && r.finished.length ? 'Finished: ' + r.finished.join(', ') + '.' : 'No step had finished.';
      e.append(from, el('p', 'lrq-text', 'It was saved ' + when + '. ' + done));
      acts.append(button('Continue', 'primary', 'continue', true), button('Start over', '', 'continue', false));
    } else if (r.kind === 'proceed') {
      var head = el('p', 'lrq-from', 'The checkpoint in ');
      head.append(el('code', '', r.dir || ''), ' does not match the looprail');
      e.append(head, el('pre', 'lrq-ask', r.why || ''), el('p', 'lrq-text', 'Finished steps are not run again, even if they changed.'));
      acts.append(button('Proceed', 'primary', 'continue', true), button('Stop', '', 'continue', false));
    } else if (r.kind === 'inputs') {
      e.append(el('p', 'lrq-from', 'The run needs its inputs'));
      c.fields = (r.fields || []).map(function (f) { return field(f, e); });
      acts.append(button('Start the run', 'primary', 'submit'));
    } else {
      e.append(el('p', 'lrq-from', 'The run asks something this page cannot answer.'));
    }
    e.append(acts, message());
    if (c.busy) busy(c, true);
  }

  function field(f, form) {
    var id = 'lrq-in-' + (++seq), wrap = el('div', 'lrq-field'), lab = el('label', 'lrq-flabel'), described = [];
    lab.htmlFor = id;
    lab.append(el('code', 'lrq-name', f.name), ' ', el('span', 'lrq-type', f.describe || ''));
    if (f.required) lab.append(' ', el('span', 'lrq-req', 'required'));
    wrap.append(lab);
    if (f.description) { var d = el('p', 'lrq-desc', f.description); d.id = id + '-d'; described.push(d.id); wrap.append(d); }
    var input, given = f.given !== undefined && f.given !== null ? String(f.given) : '';
    var ctl = window.LooprailKit.schema.control(f.schema), values = ctl.kind === 'select' ? ctl.values : null;
    if (values && values.length) {
      input = el('select');
      var none = el('option', '', f.default ? 'Default: ' + f.default : 'Choose a value');
      none.value = '';
      input.append(none);
      values.forEach(function (v) { var o = el('option', '', v); o.value = v; input.append(o); });
      if (given && values.indexOf(given) < 0) { var o = el('option', '', given); o.value = given; input.append(o); }
    } else if (ctl.kind === 'string' || ctl.kind === 'json') {
      input = el('textarea');
      input.rows = 3;
      if (ctl.kind === 'json') input.spellcheck = false;
    } else {
      input = el('input');
      input.type = 'text';
      if (ctl.mode) input.inputMode = ctl.mode;
    }
    if (f.default && input.tagName !== 'SELECT') {
      input.placeholder = f.default;
      var h = el('p', 'lrq-hint', 'Default: ' + f.default);
      h.id = id + '-h';
      described.push(h.id);
      wrap.append(h);
    }
    input.id = id;
    input.name = f.name;
    input.className = 'lrq-input';
    input.value = given;
    if (f.required) input.setAttribute('aria-required', 'true');
    var err = el('p', 'lrq-ferr');
    err.id = id + '-e';
    described.push(err.id);
    input.setAttribute('aria-describedby', described.join(' '));
    wrap.insertBefore(input, wrap.querySelector('.lrq-hint'));
    wrap.append(err);
    form.append(wrap);
    return { f: f, input: input, err: err };
  }

  // showErrors puts each error under its field, and what names no field in
  // the card's message. With focus it moves to the first field in error.
  function showErrors(c, errs, focus) {
    var general = [], first = null, byName = new Map();
    (c.fields || []).forEach(function (x) { x.err.textContent = ''; x.input.removeAttribute('aria-invalid'); byName.set(x.f.name, x); });
    (errs || []).forEach(function (e) {
      var x = e && byName.get(e.field);
      if (x) { x.err.textContent = x.err.textContent ? x.err.textContent + ' ' + e.msg : e.msg; x.input.setAttribute('aria-invalid', 'true'); }
      else if (e) general.push((e.field ? e.field + ': ' : '') + e.msg);
    });
    (c.fields || []).forEach(function (x) { if (!first && x.input.getAttribute('aria-invalid')) first = x.input; });
    say(c, general.join('\n'));
    if (focus && first) first.focus();
  }

  function say(c, words) { var m = c.el.querySelector('.lrq-msg'); if (m) m.textContent = words; }

  function busy(c, on) {
    c.busy = on;
    if (on) c.el.setAttribute('aria-busy', 'true'); else c.el.removeAttribute('aria-busy');
    c.el.querySelectorAll('button[data-lrq], button[type="submit"]').forEach(function (b) { b.disabled = on; });
  }

  // post sends an answer. The buttons stay disabled until the request
  // closes, or until the server refuses the answer, whose error shows.
  function post(c, body, from) {
    if (c.busy) return;
    busy(c, true);
    say(c, '');
    live.answer(c.r.id, body).then(function (res) {
      if (cards.get(c.r.id) !== c) return;
      if (res.status >= 200 && res.status < 300) return;
      busy(c, false);
      var b = res.body || {};
      if (c.r.kind === 'inputs' && Array.isArray(b.errors) && b.errors.length) { showErrors(c, b.errors, true); return; }
      say(c, b.error || 'The run refused the answer (' + res.status + ').');
      if (from && from.isConnected && document.activeElement === document.body) from.focus();
    });
  }

  function textIn(holder) {
    var ta = holder.querySelector('textarea.lrq-box');
    return ta ? ta.value : '';
  }

  function submit(c) {
    if (c.r.kind === 'inputs') {
      var values = {};
      (c.fields || []).forEach(function (x) { values[x.f.name] = x.input.value; });
      post(c, { values: values }, c.el.querySelector('button[type="submit"]'));
    } else if (isAgent(c.r)) {
      asks().submit(c);
    } else if (c.r.kind === 'question' && answerable(c.r) && !choicesOf(c.r).length) {
      post(c, { text: textIn(c.el) }, c.el.querySelector('button[type="submit"]'));
    }
  }

  function build(r) {
    var tag = answerable(r) && (r.kind === 'inputs' || r.kind === 'question' || r.kind === 'confirm') && !isOperatorQueue(r) ? 'form' : 'article';
    var c = { r: r, el: el(tag), busy: false, fields: null, alive: function () { return cards.get(r.id) === c; } };
    c.el.dataset.lrqId = r.id;
    c.el.dataset.kind = r.kind;
    if (r.about) c.el.dataset.about = r.about;
    if (r.path) c.el.dataset.path = r.path;
    if (tag === 'form') c.el.noValidate = true;
    c.el.setAttribute('aria-label', isOperatorQueue(r) ? 'The operator asks' : r.kind === 'question' ? 'Step ' + nameOf(r) + ' asks' : r.kind === 'inputs' ? 'The run needs its inputs' : r.kind === 'confirm' ? 'Review the run before it starts' : 'The checkpoint');
    fill(c);
    if (r.kind === 'inputs' && r.errors) showErrors(c, r.errors, false);
    return c;
  }

  // update takes a request that came again: the inputs form keeps what was
  // typed and shows the errors it carries; another card is drawn again and
  // keeps the text in its box.
  function update(c, r) {
    var old = c.r, kindWas = c.r.kind, answerableWas = answerable(c.r);
    c.r = r;
    if (r.kind === 'inputs' && kindWas === 'inputs') { showErrors(c, r.errors, false); return false; }
    if (r.kind === 'confirm' && kindWas === 'confirm' && window.looprailConfirm && c.cf) { window.looprailConfirm.update(c, r); return false; }
    if (r.kind !== kindWas || answerable(r) !== answerableWas || isAgent(r) !== isAgent(old)) return true;
    if (isAgent(r)) { c.r = old; asks().update(c, r); return false; }
    var text = textIn(c.el);
    fill(c);
    var ta = c.el.querySelector('textarea.lrq-box');
    if (ta) ta.value = text;
    return false;
  }

  function paint() {
    if (!box) return;
    var open = live.requests(), fs = open.filter(isFailure), others = open.filter(function (r) { return !isFailure(r) && !isMigrate(r); }), ids = new Set(), fresh = null;
    others.forEach(function (r) {
      ids.add(r.id);
      var c = cards.get(r.id);
      if (c && c.r !== r && update(c, r)) { c.el.remove(); cards.delete(r.id); c = null; }
      if (!c) { c = build(r); cards.set(r.id, c); list.append(c.el); if (r.kind === 'confirm') fresh = c; }
    });
    cards.forEach(function (c, id) { if (!ids.has(id)) { c.el.remove(); cards.delete(id); } });
    var order = others.map(function (r) { return cards.get(r.id).el; });
    if (order.some(function (e, i) { return list.children[i] !== e; })) order.forEach(function (e) { list.append(e); });
    heading.textContent = others.length === 1 ? 'The run asks' : 'The run asks ' + others.length + ' things';
    heading.hidden = list.hidden = !others.length;
    paintBar(fs);
    box.hidden = open.length === 0 && !(migrates() && migrates().shows());
    if (fresh && window.looprailConfirm && document.activeElement === document.body) window.looprailConfirm.focusStart(fresh);
    // A failure the page has not seen opens the modal, unless a modal is open.
    var f = failing();
    fs.forEach(function (r) {
      if (seen.has(r.id) || r.elsewhere) return;
      seen.add(r.id);
      if (f && !f.openId() && !otherModal()) f.open(r.id, document.activeElement);
    });
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    var row = /** @type {HTMLElement} */ (t && t.closest('[data-lrq-open]'));
    if (row) { e.preventDefault(); if (failing()) failing().open(row.dataset.lrqOpen, row); return; }
    var b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lrq]'));
    if (!b) return;
    var holder = /** @type {HTMLElement} */ (b.closest('[data-lrq-id]')), c = holder && cards.get(holder.dataset.lrqId);
    if (!c || b.disabled) return;
    e.preventDefault();
    if (b.dataset.lrq === 'continue') post(c, { continue: b.dataset.value === 'true' }, b);
    else if (b.dataset.lrq === 'action') {
      var note = textIn(c.el).trim();
      post(c, note ? { action: b.dataset.value, text: note } : { action: b.dataset.value }, b);
    }
  });

  document.addEventListener('submit', function (e) {
    var form = /** @type {HTMLFormElement} */ (e.target instanceof Element && e.target.closest('form[data-lrq-id]')), c = form && cards.get(form.dataset.lrqId);
    if (!c) return;
    e.preventDefault();
    submit(c);
  });

  // Ctrl or Cmd with Enter sends a form from a text box.
  document.addEventListener('keydown', function (e) {
    if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey) || !(e.target instanceof Element)) return;
    var form = /** @type {HTMLFormElement} */ (e.target.closest('form[data-lrq-id]'));
    if (!form || e.target.tagName !== 'TEXTAREA') return;
    e.preventDefault();
    if (form.requestSubmit) form.requestSubmit(); else submit(cards.get(form.dataset.lrqId));
  });

  // requestAt is the open request at a path that which holds, the one for
  // item first.
  function requestAt(path, item, which) {
    var found = live.requests().filter(function (r) { return r.path === path && which(r); });
    if (item !== undefined && item !== null) {
      var same = found.filter(function (r) { return r.item === item; });
      if (same.length) return same[0];
    }
    return found[0] || null;
  }

  // showCard brings a request's card into view, marks it for a moment and
  // moves focus to the first thing that answers it.
  function showCard(c) {
    if (!box || box.hidden || !c.el.isConnected) return false;
    var still = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    c.el.scrollIntoView({ block: 'nearest', behavior: still ? 'auto' : 'smooth' });
    c.el.classList.remove('is-called');
    void c.el.offsetWidth;
    c.el.classList.add('is-called');
    clearTimeout(c.called);
    c.called = setTimeout(function () { c.el.classList.remove('is-called'); }, 1600);
    var first = c.el.querySelector('input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled])');
    (first || c.el).focus({ preventScroll: true });
    return true;
  }

  // looprail-answer for a path opens the failure modal of a failure there,
  // and brings any other request there into view in #requests.
  document.addEventListener('looprail-answer', function (e) {
    var d = e.detail || {}, f = requestAt(d.path, d.item, isFailure);
    if (f) { if (failing() && failing().open(f.id, document.activeElement)) e.preventDefault(); return; }
    var r = requestAt(d.path, d.item, function () { return true; }), c = r && cards.get(r.id);
    if (c && showCard(c)) e.preventDefault();
  });

  // page.js sets the tab's text again on each navigation, so the count goes
  // back before it then as well as after each change.
  document.addEventListener('looprail-update', title);
  document.addEventListener('looprail-navigation', title);

  window.LooprailKit.ready(function () {
    box = document.getElementById('requests');
    if (!box) return;
    bar = el('section', 'lrq-bar');
    bar.setAttribute('aria-label', 'Failed steps');
    bar.hidden = true;
    lead = el('h2', 'lrq-lead');
    rowList = el('div', 'lrq-rows');
    bar.append(lead, rowList);
    heading = el('h2', 'lrq-heading', 'The run asks');
    list = el('div', 'lrq-list');
    box.append(bar, heading, list);
    if (window.looprailConfirm) window.looprailConfirm.use(function (id) { return cards.get(id); });
    if (asks()) asks().use(function (id) { return cards.get(id); }, stepLink);
    live.onPaint(paint);
    live.onOperator(paint);
    if (failing()) failing().onChange(paint);
  });
})();
