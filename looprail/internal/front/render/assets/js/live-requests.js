// live-requests.js lets the live page answer the run. It fills
// #requests, in the order they arrived, with the failure bar, one slim row
// per failed step that the run waits on (its step, its error on one line,
// a chip for where the run's operator is with it, and Open), a slim row
// for each request the request modal shows, and a card per other open
// request: a step's question (a button per choice it offers, and a
// question a step's agent asks as live-ask.js draws it), a checkpoint to
// continue from, or a run to proceed with. Only a question that carries
// its failure is a failure. A row opens the failure modal of
// live-failure.js, which also opens on its own when a failure arrives that
// the page has not seen and no modal is open, neither one of the shell
// window.looprailModal nor another dialog; while failures are open the
// tab's title starts with "(<n>) failed ·". The request modal is the
// shell's smaller, amber one with the data-el requests, which this script
// makes once at ready time, never as it loads. It shows the review of a
// new run, a request of the confirm kind, and the inputs a run asks for,
// one of the inputs kind, as live-confirm.js draws them. Such a request
// that can be answered goes into the shell's queue as it arrives and opens
// by itself once per page: at once when no modal is open, else when the
// queue reaches it. Closing the modal without an answer sends nothing, and
// the run keeps waiting; its row, "The run waits for you to start it" or
// "The run needs its inputs" with Open, brings it back as it was left.
// Once the run took an answer the modal closes and the shell's toast says
// what was sent. looprail-answer for the path of a failure opens its
// modal, and for the path of any other request brings its card into view.
// A request marked elsewhere, as status --web shows one, is drawn with no
// way to answer it: a question's card says where to answer it, a failure's
// modal shows read-only, and the request modal never opens by itself but
// shows read-only from its row's Show. Every answer goes through
// looprailLive.answer, and clicks bind by delegation on document.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var cards = new Map(), rows = new Map(), seen = new Set(), auto = new Set(), seq = 0;
  var box = null, bar = null, lead = null, rowList = null, heading = null, list = null;
  // modal is the request modal, and openId the request it shows.
  var modal = null, openId = null;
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

  // askedBy names who asks a question: the operator, or the step.
  function askedBy(r, said) { return isOperatorQueue(r) ? el('p', 'lrq-from', 'The run ended, and its operator ' + said) : stepLink(r, said); }
  function answerable(r) { return !r.elsewhere; }
  function asks() { var a = window.looprailAsk; return a || null; }
  function confirms() { return window.looprailConfirm || null; }
  // inModal is whether the request modal shows r: the review of a new run
  // and the inputs a run asks for.
  function inModal(r) { return (r.kind === 'confirm' || r.kind === 'inputs') && !!confirms(); }
  function queueKey(id) { return 'request:' + id; }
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

  // otherModal is whether a modal other than the failure modal is open: one
  // of the shell, as window.looprailModal says, or a visible dialog that is
  // not the shell's. It reads window.looprailModal when it is called, never
  // as the script loads.
  function otherModal() {
    var m = window.looprailModal;
    return !!m && (m.openName() !== '' && m.openName() !== 'failure' || m.other());
  }

  // The cards.

  // fill draws a request's card, or the slim row of one the request modal
  // shows.
  function fill(c) {
    var r = c.r, e = c.el, acts = el('div', 'lrq-acts');
    e.replaceChildren();
    e.className = 'lrq lrq-' + r.kind + (answerable(r) ? '' : ' is-elsewhere');
    if (inModal(r)) { slim(c); return; }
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
    } else {
      e.append(el('p', 'lrq-from', 'The run asks something this page cannot answer.'));
    }
    e.append(acts, message());
    if (c.busy) busy(c, true);
  }

  // The request modal.

  // slim draws the row of a request the request modal shows: what asks,
  // and Open, or Show when it is answered elsewhere.
  function slim(c) {
    var r = c.r, ro = !answerable(r);
    var words = r.kind === 'inputs' ? 'The run needs its inputs' : ro ? 'The run waits to be started' : 'The run waits for you to start it';
    var open = button(c.busy ? 'Sending…' : ro ? 'Show' : 'Open', 'lrq-slimopen', 'review');
    open.setAttribute('aria-label', (ro ? 'Show: ' : 'Open: ') + words);
    c.el.classList.add('lrq-slim');
    c.el.replaceChildren(el('span', 'lrq-slimt', words), open);
  }

  // mount puts the parts of the request the modal shows in its head, body
  // and foot.
  function mount() {
    var c = openId === null ? null : cards.get(openId);
    if (!modal || !c || !c.view) return;
    modal.head.replaceChildren(c.view.head);
    modal.body.replaceChildren(c.view.body);
    modal.foot.replaceChildren(c.view.foot);
    if (c.busy) modal.busy(true);
  }

  // openRequest shows the request id in the modal, giving focus back to
  // from once it closes; false when id is not the modal's or another modal
  // is open. It takes id out of the queue.
  function openRequest(id, from) {
    var c = cards.get(id);
    if (!modal || !c || !inModal(c.r)) return false;
    window.looprailModal.queue.remove(queueKey(id));
    var was = openId;
    openId = id;
    if (modal.isOpen()) { mount(); modal.focusIn(); return true; }
    if (modal.open(from)) return true;
    openId = was;
    return false;
  }

  // modalSide gives c what live-confirm.js asks of the request it draws.
  function modalSide(c) {
    c.modal = modal;
    c.shows = function () { return !!modal && modal.isOpen() && openId === c.r.id && cards.get(c.r.id) === c; };
    c.busyChanged = function () { if (c.alive()) slim(c); };
    c.close = function () { if (c.shows()) modal.close(); };
    c.sent = function (what) {
      window.looprailModal.toast('Sent: ' + what + '.');
      if (c.shows()) modal.close();
    };
  }

  // queued puts each request of the modal that can be answered, and that
  // the page has not seen, in the shell's queue: it opens once, when no
  // modal is open.
  function queued(open) {
    var m = window.looprailModal;
    if (!modal || !m) return;
    open.forEach(function (r) {
      if (!inModal(r) || !answerable(r) || auto.has(r.id)) return;
      auto.add(r.id);
      var id = r.id;
      m.queue.add(queueKey(id), function () {
        var c = cards.get(id);
        if (c && !c.busy && answerable(c.r)) openRequest(id, document.activeElement);
      });
    });
  }

  // The cards.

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
      say(c, b.error || 'The run refused the answer (' + res.status + ').');
      if (from && from.isConnected && document.activeElement === document.body) from.focus();
    });
  }

  function textIn(holder) {
    var ta = holder.querySelector('textarea.lrq-box');
    return ta ? ta.value : '';
  }

  function submit(c) {
    if (isAgent(c.r)) {
      asks().submit(c);
    } else if (c.r.kind === 'question' && answerable(c.r) && !choicesOf(c.r).length) {
      post(c, { text: textIn(c.el) }, c.el.querySelector('button[type="submit"]'));
    }
  }

  function build(r) {
    var tag = answerable(r) && r.kind === 'question' && !isOperatorQueue(r) ? 'form' : 'article';
    var c = { r: r, el: el(tag), busy: false, alive: function () { return cards.get(r.id) === c; } };
    c.el.dataset.lrqId = r.id;
    c.el.dataset.kind = r.kind;
    if (r.about) c.el.dataset.about = r.about;
    if (r.path) c.el.dataset.path = r.path;
    if (tag === 'form') c.el.noValidate = true;
    c.el.setAttribute('aria-label', isOperatorQueue(r) ? 'The operator asks' : r.kind === 'question' ? 'Step ' + nameOf(r) + ' asks' : r.kind === 'inputs' ? 'The run needs its inputs' : r.kind === 'confirm' ? 'Review the run before it starts' : 'The checkpoint');
    if (inModal(r)) { modalSide(c); confirms().fill(c); }
    fill(c);
    return c;
  }

  // update takes a request that came again: one of the request modal keeps
  // what was typed and shows the errors it carries; another card is drawn
  // again and keeps the text in its box.
  function update(c, r) {
    var old = c.r, kindWas = c.r.kind, answerableWas = answerable(c.r);
    c.r = r;
    if (r.kind !== kindWas || answerable(r) !== answerableWas || isAgent(r) !== isAgent(old)) return true;
    if (inModal(r) && c.view) { confirms().update(c, r); slim(c); return false; }
    if (isAgent(r)) { c.r = old; asks().update(c, r); return false; }
    var text = textIn(c.el);
    fill(c);
    var ta = c.el.querySelector('textarea.lrq-box');
    if (ta) ta.value = text;
    return false;
  }

  // drop takes the card of a request that closed, or that is drawn again,
  // off the page, and out of the queue and the modal.
  function drop(c, id) {
    c.el.remove();
    cards.delete(id);
    if (window.looprailModal) window.looprailModal.queue.remove(queueKey(id));
  }

  function paint() {
    if (!box) return;
    var open = live.requests(), fs = open.filter(isFailure), others = open.filter(function (r) { return !isFailure(r); }), ids = new Set(), again = false;
    others.forEach(function (r) {
      ids.add(r.id);
      var c = cards.get(r.id);
      if (c && c.r !== r && update(c, r)) { drop(c, r.id); c = null; }
      if (!c) { c = build(r); cards.set(r.id, c); list.append(c.el); if (openId === r.id) again = true; }
    });
    cards.forEach(function (c, id) { if (!ids.has(id)) drop(c, id); });
    var order = others.map(function (r) { return cards.get(r.id).el; });
    if (order.some(function (e, i) { return list.children[i] !== e; })) order.forEach(function (e) { list.append(e); });
    heading.textContent = others.length === 1 ? 'The run asks' : 'The run asks ' + others.length + ' things';
    heading.hidden = list.hidden = !others.length;
    paintBar(fs);
    box.hidden = open.length === 0;
    // The modal closes once its request does, and shows a request drawn
    // again anew.
    if (modal && modal.isOpen() && openId !== null) {
      var shown = cards.get(openId);
      if (!shown || !inModal(shown.r)) modal.close(true);
      else if (again) { mount(); modal.focusIn(); }
    }
    queued(others);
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
    else if (b.dataset.lrq === 'review') openRequest(c.r.id, b);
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
  // or the request modal of its request, and brings any other request there
  // into view in #requests.
  document.addEventListener('looprail-answer', function (e) {
    var d = e.detail || {}, f = requestAt(d.path, d.item, isFailure);
    if (f) { if (failing() && failing().open(f.id, document.activeElement)) e.preventDefault(); return; }
    var r = requestAt(d.path, d.item, function () { return true; }), c = r && cards.get(r.id);
    if (c && (inModal(c.r) ? openRequest(c.r.id, document.activeElement) : showCard(c))) e.preventDefault();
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
    if (confirms()) confirms().use(function (id) { return cards.get(id); });
    if (asks()) asks().use(function (id) { return cards.get(id); }, stepLink);
    // This script loads before live-modal.js, so it makes the request modal
    // at ready time, never as it loads.
    if (confirms() && window.looprailModal) {
      modal = window.looprailModal.make({
        el: 'requests', tint: 'ask', label: 'lrc-title', describe: 'lrc-sub',
        cls: { ov: 'lrc-ov', sheet: 'lrc-sheet', head: 'lrc-mhead', body: 'lrc-main', foot: 'lrc-foot' },
        close: '.lrc-x',
        first: function () { var c = openId === null ? null : cards.get(openId); return c ? confirms().first(c) : null; },
        fallback: function () { var c = openId === null ? null : cards.get(openId); return c ? c.el.querySelector('[data-lrq="review"]') : null; },
        onKey: function (e) { var c = openId === null ? null : cards.get(openId); return !!c && confirms().key(c, e); },
        onOpen: mount,
        onClose: function () { openId = null; }
      });
    }
    live.onPaint(paint);
    live.onOperator(paint);
    if (failing()) failing().onChange(paint);
  });
})();
