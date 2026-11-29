// live-requests.js lets the live page answer the run. #requests holds one
// slim row per open request, in the order they arrived, and nothing that
// answers: the failure bar, a row per failed step the run waits on (its
// step, its error on one line, a chip for where the run's operator is with
// it, and Open), and under "The run asks" a row per other request: a step's
// question, the operator's queue at the end of a run, the review of a new
// run, the inputs the run needs, a checkpoint to continue from, or a run to
// proceed with (what asks, one line of the ask, and Open). A row opens its
// request in a modal of the shell, live-modal.js: a failure in the failure
// modal of live-failure.js, any other request in the one request modal this
// script holds, in the shell's smaller size with the amber tint of an ask,
// the ask and the form or the text box in the body and the buttons in the
// foot, always in view. A request opens its modal by itself when it arrives;
// one that arrives while another modal is open waits as its row and opens
// once the shell is free. Once a request is answered the modal moves on to
// the next open one, else it closes, and a toast says what was sent. A modal
// closed with no answer (Esc, the scrim, the close button) sends nothing:
// the run still waits, the row brings the modal back, and what was typed,
// the text of a question's box and each edited field of a review, stays by
// the request's id. A refused answer gives the buttons back and shows its
// error in the modal. A review and the inputs request are drawn by
// live-confirm.js. A request marked elsewhere, as status --web shows one,
// does not open by itself: its row, which says Show, opens it read-only,
// with no way to answer it, as it is answered where the run was started.
// While failures are open the tab's title starts with "(<n>) failed ·".
// looprail-answer for the path of a failure opens its modal, and for the
// path of any other request opens its modal, or has it wait as its row while
// another modal is open. Every answer goes through looprailLive.answer, and
// clicks bind by delegation on document.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var states = new Map(), rows = new Map(), seen = new Set(), waiting = [];
  var box = null, bar = null, lead = null, rowList = null, heading = null, list = null;
  var modal = null, sheet = null, head = null, foot = null, openId = null;
  var TITLED = /^\(\d+\) failed · /;
  var KINDS = ['question', 'confirm', 'inputs', 'checkpoint', 'proceed'];

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, how, value) {
    var b = /** @type {HTMLButtonElement} */ (el('button', 'btn' + (cls ? ' ' + cls : ''), words));
    b.type = how === 'submit' ? 'submit' : 'button';
    if (how && how !== 'submit') b.dataset.lrq = how;
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  function nameOf(r) { return (r.step || '') + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : ''); }
  function failing() { return window.looprailFailure; }
  function opStatus() { return window.looprailOpStatus; }
  function confirming() { return window.looprailConfirm; }

  // A failure is a question that carries its failure or its choices; the
  // wording of ask never decides it. A question about no step, such as the
  // operator's once the run ended with turns queued, is none.
  function isFailure(r) { return r.kind === 'question' && !r.about && (!!r.failure || Array.isArray(r.choices)); }
  function isOperatorQueue(r) { return r.kind === 'question' && r.about === 'operator_queue'; }
  function answerable(r) { return !r.elsewhere; }
  function known(r) { return KINDS.indexOf(r.kind) >= 0; }
  function reviewing(r) { return r.kind === 'confirm' || r.kind === 'inputs'; }
  // opens is whether a request opens its modal by itself.
  function opens(r) { return !isFailure(r) && known(r) && answerable(r); }
  function asking() { return live.requests().filter(function (r) { return !isFailure(r); }); }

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
        row.dataset.kind = 'failure';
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

  // held is whether a modal is open: one of the shell, or a dialog that is
  // not the shell's.
  function held() {
    var shell = window.looprailModal;
    if (shell && shell.busy()) return true;
    return Array.from(document.querySelectorAll('[aria-modal="true"]')).some(function (e) { return !e.closest('.lm-ov') && e.getClientRects().length > 0; });
  }

  // The rows of the other requests.

  // who says what asks, as the words of a row and of a modal's title.
  function who(r) {
    if (isOperatorQueue(r)) return 'The run ended and its operator asks';
    if (r.kind === 'question') return nameOf(r) + ' asks';
    if (r.kind === 'confirm') return 'Review the run before it starts';
    if (r.kind === 'inputs') return 'The run needs its inputs';
    if (r.kind === 'checkpoint') return 'A checkpoint was found';
    if (r.kind === 'proceed') return 'The checkpoint does not match the looprail';
    return 'The run asks something this page cannot answer';
  }

  // lineOf is the one line of what the request asks.
  function lineOf(r) {
    if (r.kind === 'confirm') return 'The run waits for you to start it';
    if (r.kind === 'inputs') return 'The run waits for its inputs';
    if (r.kind === 'checkpoint') return 'In ' + (r.dir || 'the run folder') + ': continue, or start over';
    if (r.kind === 'proceed') return r.why || 'The checkpoint does not match the looprail';
    return r.ask || 'The request has no words';
  }

  // drawAsk fills a request's row, again only when what it shows changed.
  function drawAsk(c) {
    var r = c.r, row = c.row, key = [r.id, r.kind, r.about, nameOf(r), r.ask, r.why, r.dir, r.elsewhere, c.sent].join('|');
    if (row.dataset.sig === key) return;
    row.dataset.sig = key;
    row.dataset.kind = r.kind;
    if (r.about) row.dataset.about = r.about; else delete row.dataset.about;
    row.classList.toggle('is-sending', !!c.sent);
    var q = el('span', 'lrq-rowq', '?'), t = el('span', 'lrq-rowt');
    q.setAttribute('aria-hidden', 'true');
    if (r.kind === 'question' && !isOperatorQueue(r)) t.append(el('code', 'lrq-rowstep', nameOf(r)), ' asks');
    else t.append(who(r));
    var line = lineOf(r);
    row.replaceChildren(q, t, el('span', 'lrq-rowerr', line), el('span', 'lrq-rowopen', c.sent ? 'Sending…' : r.elsewhere ? 'Show' : 'Open'));
    row.setAttribute('aria-label', who(r) + ': ' + line + (r.elsewhere ? '. Show it.' : '. Open it to answer.'));
  }

  // The request modal.

  function stateOf(id) { return states.get(id) || null; }
  function current() { return openId ? stateOf(openId) : null; }

  function say(c, words) {
    c.msg = words;
    var m = foot && foot.querySelector('.lrq-msg');
    if (m && openId === c.r.id) m.textContent = words;
  }

  // lock disables the buttons while an answer is on its way, until its
  // request closes or the run refuses it.
  function lock(c, on) {
    c.busy = on;
    if (openId !== c.r.id) return;
    if (on) sheet.setAttribute('aria-busy', 'true'); else sheet.removeAttribute('aria-busy');
    modal.body.querySelectorAll('button').forEach(function (b) { /** @type {HTMLButtonElement} */ (b).disabled = on; });
    foot.querySelectorAll('button').forEach(function (b) { /** @type {HTMLButtonElement} */ (b).disabled = on; });
  }

  function drawHead(c) {
    var r = c.r, row = el('div', 'lrr-titlerow'), tt = el('div', 'lrr-tt'), h = el('h2', '');
    h.id = 'lrr-title';
    if (r.kind === 'question' && !isOperatorQueue(r)) h.append(el('code', '', nameOf(r)), ' asks');
    else h.append(who(r));
    var sub = [];
    if (r.kind === 'confirm' && r.confirm && r.confirm.file) sub.push(r.confirm.file === '-' ? 'the looprail on stdin' : r.confirm.file);
    if (r.kind === 'question' && !isOperatorQueue(r)) { var v = live.step(r.step); if (v && v.kind) sub.push(v.kind + ' step'); }
    sub.push(r.elsewhere ? 'answered where the run was started' : r.kind === 'confirm' ? 'nothing runs until you start' : 'the run waits for your answer');
    tt.append(h, el('p', 'lrr-sub', sub.join(' · ')));
    var shut = button('', 'lrr-x', 'dismiss');
    shut.className = 'lrr-x';
    shut.title = r.elsewhere ? 'Close' : 'Close without answering: the run keeps waiting, and the request stays in the page';
    shut.append(el('span', 'lrr-xt', r.elsewhere ? 'Close' : 'Answer later'));
    shut.insertAdjacentHTML('beforeend', '<svg viewBox="0 0 18 18" aria-hidden="true"><path d="M4 4l10 10M14 4L4 14"/></svg>');
    row.append(el('span', 'lrr-badge', r.kind === 'confirm' || r.kind === 'inputs' ? 'Start' : 'Asks'), tt, shut);
    head.replaceChildren(row);
  }

  function textBox(c, holder) {
    var lab = el('label', 'lrq-label', 'Your answer'), ta = /** @type {HTMLTextAreaElement} */ (el('textarea', 'lrq-box lrr-text'));
    ta.id = 'lrr-text';
    ta.rows = 3;
    ta.value = c.text || '';
    lab.htmlFor = ta.id;
    holder.append(lab, ta);
  }

  function checkpointBody(r, holder) {
    var from = el('p', 'lrq-from', 'A checkpoint is in ');
    from.append(el('code', '', r.dir || ''));
    var saved = r.saved ? new Date(r.saved) : null;
    var when = saved && !isNaN(saved.getTime()) ? saved.toLocaleString() : r.saved || 'at an unknown time';
    var done = r.finished && r.finished.length ? 'Finished: ' + r.finished.join(', ') + '.' : 'No step had finished.';
    holder.append(from, el('p', 'lrq-text', 'It was saved ' + when + '. ' + done));
  }

  function proceedBody(r, holder) {
    var from = el('p', 'lrq-from', 'The checkpoint in ');
    from.append(el('code', '', r.dir || ''), ' does not match the looprail');
    var why = el('pre', 'lrq-ask', r.why || '');
    why.id = 'lrr-ask';
    holder.append(from, why, el('p', 'lrq-text', 'Finished steps are not run again, even if they changed.'));
  }

  // The buttons of the foot, each with what a toast says of it.
  function acts(c, list) {
    var a = el('div', 'lrq-acts');
    list.forEach(function (x) { a.append(x); });
    var msg = el('p', 'lrq-msg', c.msg || '');
    msg.setAttribute('role', 'alert');
    foot.append(a, msg);
  }

  function draw(c) {
    var r = c.r, read = !answerable(r) || !known(r) || reviewing(r) && !confirming(), holder;
    sheet.dataset.lrqId = r.id;
    sheet.dataset.kind = r.kind;
    sheet.removeAttribute('aria-describedby');
    drawHead(c);
    modal.body.replaceChildren();
    foot.replaceChildren();
    var form = !read && (reviewing(r) || r.kind === 'question' && !isOperatorQueue(r));
    holder = el(form ? 'form' : 'div', 'lrr-form');
    holder.id = 'lrr-form';
    if (form) /** @type {HTMLFormElement} */ (holder).noValidate = true;
    modal.body.append(holder);
    c.body = holder;
    c.foot = foot;
    if (!known(r)) {
      holder.append(el('p', 'lrq-text', 'The run asks something this page cannot answer.'));
    } else if (read) {
      if (r.kind === 'checkpoint') checkpointBody(r, holder);
      else if (r.kind === 'proceed') proceedBody(r, holder);
      else if (reviewing(r)) holder.append(el('p', 'lrq-text', who(r) + '.'));
      else { var ask = el('pre', 'lrq-ask', r.ask || ''); ask.id = 'lrr-ask'; holder.append(ask); }
      foot.append(el('p', 'lrq-where', 'Answer it where the run was started: this page only follows the run.'));
    } else if (reviewing(r) && confirming()) {
      confirming().fill(c, holder, foot);
    } else if (isOperatorQueue(r)) {
      var q = el('pre', 'lrq-ask', r.ask || '');
      q.id = 'lrr-ask';
      holder.append(q);
      acts(c, (r.choices || []).map(function (ch, i) { return button(ch === 'finish' ? 'Finish the turns' : ch === 'close' ? 'Close the run' : ch, i === 0 ? 'primary' : '', 'action', ch); }));
    } else if (r.kind === 'question') {
      var p = el('p', 'lrq-from');
      p.append(el('code', 'lrq-step', nameOf(r)), ' asks');
      var a = el('pre', 'lrq-ask', r.ask || '');
      a.id = 'lrr-ask';
      holder.append(p, a);
      textBox(c, holder);
      var send = button('Send the answer', 'primary', 'submit');
      send.setAttribute('form', holder.id);
      acts(c, [send]);
    } else if (r.kind === 'checkpoint') {
      checkpointBody(r, holder);
      acts(c, [button('Continue', 'primary', 'continue', true), button('Start over', '', 'continue', false)]);
    } else {
      proceedBody(r, holder);
      acts(c, [button('Proceed', 'primary', 'continue', true), button('Stop', '', 'continue', false)]);
    }
    if (holder.querySelector('.lrq-ask')) sheet.setAttribute('aria-describedby', 'lrr-ask');
    c.drawn = sigOf(r);
    if (c.busy) lock(c, true);
  }

  // sigOf is what a drawn modal shows of a request that is not a review:
  // the modal is drawn again when it changes. A review keeps its fields.
  function sigOf(r) {
    if (reviewing(r)) return [r.kind, r.elsewhere].join('|');
    return [r.kind, r.about, nameOf(r), r.ask, r.why, r.dir, r.saved, JSON.stringify(r.finished || null), JSON.stringify(r.choices || null), r.elsewhere].join('|');
  }

  // first is where focus goes when the modal opens: Start of a review, the
  // box of a question, else the first button, else the close button.
  function first() {
    var c = current();
    if (c && c.cf && reviewing(c.r) && confirming() && c.cf.start.isConnected) return c.cf.start;
    return /** @type {HTMLElement} */ (sheet.querySelector('.lrr-text') || sheet.querySelector('.lrr-foot .btn.primary:not([disabled])') || sheet.querySelector('.lrr-x'));
  }

  // show opens the modal on request id, or moves it there when it is open;
  // false when the id is no request, or another modal holds the page.
  function show(id, from) {
    var c = stateOf(id);
    if (!c || !modal) return false;
    var was = modal.isOpen();
    if (!was && held()) return false;
    openId = id;
    waiting = waiting.filter(function (w) { return w !== id; });
    draw(c);
    if (!was) {
      if (modal.open(from || c.row)) return true;
      openId = null;
      return false;
    }
    modal.focus();
    return true;
  }

  // pump opens the request that waits, once nothing holds the page.
  function pump() {
    if (!modal || held()) return;
    while (waiting.length) {
      var id = waiting.shift(), c = stateOf(id);
      if (c && !c.sent && opens(c.r) && show(id, c.row)) return;
    }
  }

  // next is the next open request the modal moves on to.
  function next(not) {
    var found = null;
    states.forEach(function (c, id) { if (!found && id !== not && !c.sent && opens(c.r)) found = c; });
    return found;
  }

  function moveOn(quiet) {
    var n = next(openId);
    if (n) show(n.r.id); else modal.close(quiet);
  }

  // post sends an answer. The buttons stay disabled until the request
  // closes, or until the run refuses the answer, whose error shows.
  function post(c, body, from, what) {
    if (c.busy) return;
    lock(c, true);
    say(c, '');
    live.answer(c.r.id, body).then(function (res) {
      if (states.get(c.r.id) !== c) return;
      if (res.status >= 200 && res.status < 300) {
        c.sent = true;
        delete c.text;
        drawAsk(c);
        window.looprailModal.toast('Sent: ' + what + '.');
        if (openId === c.r.id) moveOn(false);
        return;
      }
      lock(c, false);
      var b = res.body || {};
      if (c.cf && Array.isArray(b.errors) && b.errors.length && confirming()) { confirming().errors(c, b.errors, openId === c.r.id); return; }
      say(c, b.error || (b.errors && b.errors.length ? b.errors.map(function (e) { return (e.field ? e.field + ': ' : '') + e.msg; }).join('\n') : 'The run refused the answer (' + res.status + ').'));
      if (openId === c.r.id && from && from.isConnected && !sheet.contains(document.activeElement)) from.focus();
    });
  }

  function submit(c) {
    if (c.busy) return;
    if (reviewing(c.r) && confirming() && c.cf) {
      var body = confirming().start(c);
      if (body) post(c, body, c.cf.start, 'Start');
    } else if (c.r.kind === 'question' && answerable(c.r)) {
      var ta = /** @type {HTMLTextAreaElement} */ (sheet.querySelector('textarea.lrr-text'));
      post(c, { text: ta ? ta.value : c.text || '' }, foot.querySelector('button[type="submit"]'), 'your answer');
    }
  }

  function onKey(e) {
    var c = current();
    if (c && e.key === 'Enter' && (e.ctrlKey || e.metaKey) && e.target instanceof HTMLTextAreaElement && e.target.closest('form')) {
      e.preventDefault();
      submit(c);
      return true;
    }
    return false;
  }

  // The rows and the cards of the other requests.

  function make(r) {
    var row = el('button', 'lrq-row is-ask');
    row.type = 'button';
    row.dataset.lrqOpen = r.id;
    var c = { r: r, row: row, busy: false, sent: false, text: '', msg: '', cf: null, drawn: '' };
    return c;
  }

  // take takes a request that came again: a review keeps what was edited
  // and shows the errors it carries; another request is drawn again, with
  // the text in its box, when what it shows changed.
  function take(c, r) {
    var was = c.r;
    c.r = r;
    if (reviewing(r) && was.kind === r.kind && confirming() && c.cf) confirming().update(c, r);
    if (c.cf && was.kind !== r.kind) c.cf = null;
    if (openId === r.id && c.drawn !== sigOf(r)) {
      var ta = /** @type {HTMLTextAreaElement} */ (sheet.querySelector('textarea.lrr-text'));
      if (ta) c.text = ta.value;
      draw(c);
    }
  }

  function paint() {
    if (!box) return;
    var open = live.requests(), fs = open.filter(isFailure), others = open.filter(function (r) { return !isFailure(r); }), ids = new Set();
    others.forEach(function (r) {
      ids.add(r.id);
      var c = states.get(r.id);
      if (!c) { c = make(r); states.set(r.id, c); }
      else if (c.r !== r) take(c, r);
      drawAsk(c);
    });
    states.forEach(function (c, id) { if (!ids.has(id)) { c.row.remove(); states.delete(id); seen.delete(id); } });
    var order = others.map(function (r) { return states.get(r.id).row; });
    if (order.length !== list.children.length || order.some(function (e, i) { return list.children[i] !== e; })) list.replaceChildren.apply(list, order);
    heading.textContent = others.length === 1 ? 'The run asks' : 'The run asks ' + others.length + ' things';
    heading.hidden = list.hidden = !others.length;
    paintBar(fs);
    box.hidden = open.length === 0;
    // The modal's request closed: it moves on, or closes.
    if (openId && !states.has(openId)) moveOn(true);
    // A request the page has not seen opens its modal, unless a modal is
    // open, in which case it waits as its row; a failure that arrives while
    // a modal is open waits in the failure bar.
    var f = failing();
    open.forEach(function (r) {
      if (seen.has(r.id)) return;
      seen.add(r.id);
      if (isFailure(r)) {
        if (f && !r.elsewhere && !held()) f.open(r.id, document.activeElement);
      } else if (opens(r)) {
        waiting.push(r.id);
        pump();
      }
    });
    pump();
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    var row = /** @type {HTMLElement} */ (t && t.closest('[data-lrq-open]'));
    if (row) {
      e.preventDefault();
      var id = row.dataset.lrqOpen, c = stateOf(id);
      if (c) show(id, row); else if (failing()) failing().open(id, row);
      return;
    }
    var b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lrq]'));
    if (!b || !sheet || !sheet.contains(b)) return;
    var cur = current();
    if (!cur || b.disabled) return;
    e.preventDefault();
    var how = b.dataset.lrq, value = b.dataset.value;
    if (how === 'dismiss') modal.close();
    else if (how === 'cancel' && confirming()) post(cur, confirming().cancel(cur), b, 'Cancel');
    else if (how === 'continue') post(cur, { continue: value === 'true' }, b, b.textContent);
    else if (how === 'action') post(cur, { action: value }, b, b.textContent);
  });

  document.addEventListener('submit', function (e) {
    var form = e.target instanceof HTMLFormElement && e.target.id === 'lrr-form' && sheet && sheet.contains(e.target) ? e.target : null, c = form && current();
    if (!c) return;
    e.preventDefault();
    submit(c);
  });

  // What was typed in a question's box stays with its request.
  document.addEventListener('input', function (e) {
    var t = e.target, c = current();
    if (c && t instanceof HTMLTextAreaElement && t.classList.contains('lrr-text') && sheet.contains(t)) c.text = t.value;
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

  // looprail-answer for a path opens the failure modal of a failure there,
  // and the request modal of any other request there; with another modal
  // open, that request waits as its row and opens next.
  document.addEventListener('looprail-answer', function (e) {
    var d = e.detail || {}, f = requestAt(d.path, d.item, isFailure);
    if (f) { if (failing() && failing().open(f.id, document.activeElement)) e.preventDefault(); return; }
    var r = requestAt(d.path, d.item, function () { return true; }), c = r && stateOf(r.id);
    if (!c || !box || box.hidden) return;
    if (!show(c.r.id, document.activeElement) && opens(c.r) && waiting.indexOf(c.r.id) < 0) waiting.push(c.r.id);
    e.preventDefault();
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
    if (window.looprailModal) {
      modal = window.looprailModal.make({
        kind: 'ask', title: 'lrr-title',
        cls: { ov: 'lrr-ov', scrim: 'lrr-scrim', sheet: 'lrr-sheet', head: 'lrr-mhead', body: 'lrr-body', foot: 'lrr-foot' },
        first: first,
        fallback: function () { return /** @type {HTMLElement} */ (document.querySelector('#requests .lrq-row')); },
        onKey: onKey,
        onClose: function () { openId = null; }
      });
      sheet = modal.sheet;
      head = modal.head;
      foot = modal.foot;
      window.looprailModal.onFree(pump);
    }
    if (confirming()) confirming().use(stateOf);
    live.onPaint(paint);
    live.onOperator(paint);
    if (failing()) failing().onChange(paint);
  });
})();
